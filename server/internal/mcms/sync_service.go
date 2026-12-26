package mcms

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"gorm.io/gorm"
)

// SyncService manages MCMS V5 FixedAsset configuration (SecretKey encrypted with AES-256-GCM),
// connectivity testing, idempotent asset reconciliation, and hardware pushback.
type SyncService struct {
	db        *gorm.DB
	protector *security.KeyProtector
}

func NewSyncService(db *gorm.DB, protector *security.KeyProtector) *SyncService {
	return &SyncService{
		db:        db,
		protector: protector,
	}
}

func (s *SyncService) getConfigRaw() Config {
	cfg := Config{
		Enabled:             false,
		SyncIntervalMinutes: 30,
		AutoBindAssetCode:   true,
	}
	var row model.McmsSyncConfig
	if err := s.db.Order("id ASC").First(&row).Error; err == nil {
		cfg.Enabled = row.Enabled
		cfg.BaseURL = row.BaseURL
		cfg.AccessKey = row.AccessKey
		cfg.SyncIntervalMinutes = row.SyncIntervalMinutes
		cfg.PushBackHardware = row.PushBackHardware
		cfg.AutoBindAssetCode = row.AutoBindAssetCode
		if row.SecretKeyEnc != "" && s.protector != nil {
			if plain, err := s.protector.Unprotect(row.SecretKeyEnc); err == nil {
				cfg.SecretKey = plain
			}
		}
	}
	if cfg.SyncIntervalMinutes <= 0 {
		cfg.SyncIntervalMinutes = 30
	}
	cfg.HasSecretKey = strings.TrimSpace(cfg.SecretKey) != ""
	return cfg
}

// GetConfig returns the persisted MCMS V5 configuration with SecretKey masked for API responses.
func (s *SyncService) GetConfig() Config {
	cfg := s.getConfigRaw()
	cfg.HasSecretKey = strings.TrimSpace(cfg.SecretKey) != ""
	cfg.SecretKey = ""
	return cfg
}

// SaveConfig encrypts SecretKey with AES-256-GCM ("enc:v1:") and persists the configuration.
func (s *SyncService) SaveConfig(incoming Config) error {
	existing := s.getConfigRaw()
	secretPlain := strings.TrimSpace(incoming.SecretKey)
	if secretPlain == "" || secretPlain == "********" {
		secretPlain = existing.SecretKey
	}
	secretEnc := ""
	if secretPlain != "" {
		var err error
		secretEnc, err = s.protector.Protect(secretPlain)
		if err != nil {
			return fmt.Errorf("encrypt mcms secret: %w", err)
		}
	}
	interval := incoming.SyncIntervalMinutes
	if interval <= 0 {
		interval = 30
	}

	var row model.McmsSyncConfig
	err := s.db.Order("id ASC").First(&row).Error
	row.Enabled = incoming.Enabled
	row.BaseURL = strings.TrimRight(strings.TrimSpace(incoming.BaseURL), "/")
	row.AccessKey = strings.TrimSpace(incoming.AccessKey)
	row.SecretKeyEnc = secretEnc
	row.SyncIntervalMinutes = interval
	row.PushBackHardware = incoming.PushBackHardware
	row.AutoBindAssetCode = incoming.AutoBindAssetCode
	row.UpdatedAt = time.Now().UTC()

	if err != nil {
		return s.db.Create(&row).Error
	}
	return s.db.Save(&row).Error
}

// TestConnection tests MCMS V5 connectivity using supplied override credentials or saved config.
func (s *SyncService) TestConnection(ctx context.Context, override *Config) (int, error) {
	cfg := s.getConfigRaw()
	if override != nil {
		if strings.TrimSpace(override.BaseURL) != "" {
			cfg.BaseURL = strings.TrimSpace(override.BaseURL)
		}
		if strings.TrimSpace(override.AccessKey) != "" {
			cfg.AccessKey = strings.TrimSpace(override.AccessKey)
		}
		if strings.TrimSpace(override.SecretKey) != "" && override.SecretKey != "********" {
			cfg.SecretKey = strings.TrimSpace(override.SecretKey)
		}
	}
	return NewClient(cfg).TestConnection(ctx)
}

func normID(v string) string {
	return strings.ToUpper(strings.TrimSpace(v))
}

// SyncNow reconciles all active PCManager devices against MCMS V5 /api/open/fixed-asset
// using strict matching order: ExternalId(HardwareUUID) -> SerialNumber(SN) -> Hostname.
func (s *SyncService) SyncNow(ctx context.Context, triggerType string) (*model.McmsSyncLog, error) {
	if triggerType == "" {
		triggerType = "manual"
	}
	start := time.Now()
	cfg := s.getConfigRaw()

	logEntry := &model.McmsSyncLog{
		TriggerType: triggerType,
		Status:      "success",
		CreatedAt:   time.Now().UTC(),
	}

	if strings.TrimSpace(cfg.BaseURL) == "" {
		logEntry.Status = "failed"
		logEntry.Summary = "MCMS V5 接口地址未配置"
		logEntry.DurationMs = time.Since(start).Milliseconds()
		_ = s.db.Create(logEntry).Error
		return logEntry, fmt.Errorf("%s", logEntry.Summary)
	}

	client := NewClient(cfg)
	remoteAssets, err := client.ListFixedAssets(ctx)
	if err != nil {
		logEntry.Status = "failed"
		logEntry.Summary = "拉取 MCMS 固定资产台账失败: " + err.Error()
		logEntry.DurationMs = time.Since(start).Milliseconds()
		_ = s.db.Create(logEntry).Error
		return logEntry, err
	}
	logEntry.TotalRemote = len(remoteAssets)

	// Index remote MCMS FixedAssets by ExternalId, SerialNumber, and Hostname/Name
	byExtID := make(map[string]FixedAssetDTO, len(remoteAssets))
	bySN := make(map[string]FixedAssetDTO, len(remoteAssets))
	byHost := make(map[string]FixedAssetDTO, len(remoteAssets))

	for _, a := range remoteAssets {
		if k := normID(a.ExternalID); k != "" {
			// Prefer pc-mgmt entries when multiple systems exist
			if prev, exists := byExtID[k]; !exists || (!strings.EqualFold(prev.ExternalSystem, "pc-mgmt") && strings.EqualFold(a.ExternalSystem, "pc-mgmt")) {
				byExtID[k] = a
			}
		}
		if k := normID(a.SerialNumber); k != "" {
			bySN[k] = a
		}
		if k := normID(a.Hostname); k != "" {
			byHost[k] = a
		}
		if k := normID(a.Name); k != "" {
			if _, exists := byHost[k]; !exists {
				byHost[k] = a
			}
		}
	}

	var devices []model.Device
	s.db.Where("status >= 0").Find(&devices)

	now := time.Now().UTC()
	var detailLines []string

	for _, dev := range devices {
		var matched *FixedAssetDTO
		matchBy := ""

		// Priority 1: ExternalId (HardwareUUID)
		if k := normID(dev.HardwareUUID); k != "" {
			if a, ok := byExtID[k]; ok {
				cp := a
				matched = &cp
				matchBy = "ExternalId"
			}
		}
		// Priority 2: SerialNumber (SN)
		if matched == nil {
			if k := normID(dev.SerialNumber); k != "" {
				if a, ok := bySN[k]; ok {
					cp := a
					matched = &cp
					matchBy = "SN"
				}
			}
		}
		// Priority 3: Hostname / MachineName
		if matched == nil {
			for _, candidate := range []string{dev.Hostname, dev.MachineName} {
				if k := normID(candidate); k != "" {
					if a, ok := byHost[k]; ok {
						cp := a
						matched = &cp
						matchBy = "Hostname"
						break
					}
				}
			}
		}

		if matched == nil {
			logEntry.UnmatchedCount++
			continue
		}

		logEntry.MatchedCount++
		custodian := matched.EffectiveCustodian()
		assetStatus := matched.EffectiveStatus()

		updates := map[string]any{
			"mcms_asset_id":       matched.ID,
			"mcms_asset_code":     matched.Code,
			"mcms_custodian_name": custodian,
			"mcms_location":       matched.Location,
			"mcms_asset_status":   assetStatus,
			"mcms_synced_at":      now,
		}
		if err := s.db.Model(&model.Device{}).Where("id = ?", dev.ID).Updates(updates).Error; err == nil {
			logEntry.UpdatedCount++
			detailLines = append(detailLines, fmt.Sprintf("Device#%d(%s) <=[%s]=> %s (%s / %s)",
				dev.ID, dev.MachineName, matchBy, matched.Code, custodian, assetStatus))
		}

		// Optional pushback of empty hardware / external linkage fields to MCMS V5
		if cfg.PushBackHardware {
			patch := make(map[string]any)
			if strings.TrimSpace(matched.ExternalID) == "" && dev.HardwareUUID != "" {
				patch["externalSystem"] = "pc-mgmt"
				patch["externalId"] = dev.HardwareUUID
			}
			if strings.TrimSpace(matched.SerialNumber) == "" && dev.SerialNumber != "" {
				patch["serialNumber"] = dev.SerialNumber
			}
			if strings.TrimSpace(matched.Hostname) == "" && dev.Hostname != "" {
				patch["hostname"] = dev.Hostname
			}
			if strings.TrimSpace(matched.Specs) == "" && (dev.CPU != "" || dev.Memory != "") {
				specs := strings.TrimSpace(strings.Trim(dev.CPU+" / "+dev.Memory, " /"))
				if specs != "" {
					patch["specs"] = specs
				}
			}
			if len(patch) > 0 {
				if err := client.UpdateFixedAsset(ctx, matched.ID, patch); err == nil {
					logEntry.PushedBackCount++
				} else {
					logEntry.Status = "partial"
					detailLines = append(detailLines, fmt.Sprintf("PushBack failed for %s: %v", matched.Code, err))
				}
			}
		}
	}

	logEntry.DurationMs = time.Since(start).Milliseconds()
	logEntry.Summary = fmt.Sprintf("远端固定资产 %d 条，匹配 %d 台，更新 %d 台，回补硬件 %d 台，未匹配 %d 台",
		logEntry.TotalRemote, logEntry.MatchedCount, logEntry.UpdatedCount, logEntry.PushedBackCount, logEntry.UnmatchedCount)
	logEntry.Details = strings.Join(detailLines, "\n")

	_ = s.db.Create(logEntry).Error
	return logEntry, nil
}

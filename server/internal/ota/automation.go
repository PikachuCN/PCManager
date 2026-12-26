package ota

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"gorm.io/gorm/clause"
)

const (
	DefaultGitHubRepo       = "PikachuCN/PCManager"
	DefaultGitHubAPIBase    = "https://api.github.com"
	settingKeyOtaAutomation = "ota.automation.config"
)

// AutomationConfig controls scheduled GitHub Release polling, auto-activation,
// channel/group auto-upgrade pushing, and 3-strike failure circuit breaking.
type AutomationConfig struct {
	GitHubRepo             string     `json:"githubRepo"`
	GitHubAPIBase          string     `json:"githubApiBase"`
	GitHubToken            string     `json:"githubToken,omitempty"`
	HasGitHubToken         bool       `json:"hasGithubToken"`
	ClearToken             bool       `json:"clearToken,omitempty"`
	AutoSyncEnabled        bool       `json:"autoSyncEnabled"`
	SyncIntervalMinutes    int        `json:"syncIntervalMinutes"`
	SyncIncludePrerelease  bool       `json:"syncIncludePrerelease"`
	AutoActivateOnSync     bool       `json:"autoActivateOnSync"`
	AutoUpgradeEnabled     bool       `json:"autoUpgradeEnabled"`
	AutoUpgradeChannels    []string   `json:"autoUpgradeChannels"`
	AutoUpgradeGroupIDs    []uint     `json:"autoUpgradeGroupIds"`
	MaxConsecutiveFailures int        `json:"maxConsecutiveFailures"`
	LastSyncAt             *time.Time `json:"lastSyncAt,omitempty"`
	LastSyncTag            string     `json:"lastSyncTag"`
	LastSyncStatus         string     `json:"lastSyncStatus"`
	LastSyncMessage        string     `json:"lastSyncMessage"`
}

func DefaultAutomationConfig(defaultRepo, defaultToken, defaultAPIBase string) AutomationConfig {
	repo := strings.TrimSpace(defaultRepo)
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	apiBase := strings.TrimRight(strings.TrimSpace(defaultAPIBase), "/")
	if apiBase == "" {
		apiBase = DefaultGitHubAPIBase
	}
	return AutomationConfig{
		GitHubRepo:             repo,
		GitHubAPIBase:          apiBase,
		GitHubToken:            strings.TrimSpace(defaultToken),
		HasGitHubToken:         strings.TrimSpace(defaultToken) != "",
		AutoSyncEnabled:        true,
		SyncIntervalMinutes:    30,
		SyncIncludePrerelease:  true,
		AutoActivateOnSync:     true,
		AutoUpgradeEnabled:     true,
		AutoUpgradeChannels:    []string{"stable", "beta"},
		AutoUpgradeGroupIDs:    []uint{},
		MaxConsecutiveFailures: 3,
	}
}

func (s *Service) getAutomationConfigRaw() AutomationConfig {
	cfg := DefaultAutomationConfig(s.defaultRepo, s.defaultToken, s.defaultAPIBase)
	var setting model.SystemSetting
	if err := s.db.Where(model.SystemSetting{Key: settingKeyOtaAutomation}).First(&setting).Error; err == nil && setting.Value != "" {
		_ = json.Unmarshal([]byte(setting.Value), &cfg)
	}
	if strings.TrimSpace(cfg.GitHubRepo) == "" {
		cfg.GitHubRepo = DefaultGitHubRepo
	}
	if strings.TrimSpace(cfg.GitHubAPIBase) == "" {
		cfg.GitHubAPIBase = DefaultGitHubAPIBase
	}
	if cfg.SyncIntervalMinutes < 5 {
		cfg.SyncIntervalMinutes = 5
	}
	if cfg.SyncIntervalMinutes > 1440 {
		cfg.SyncIntervalMinutes = 1440
	}
	if len(cfg.AutoUpgradeChannels) == 0 {
		cfg.AutoUpgradeChannels = []string{"stable", "beta"}
	}
	if cfg.AutoUpgradeGroupIDs == nil {
		cfg.AutoUpgradeGroupIDs = []uint{}
	}
	if cfg.MaxConsecutiveFailures <= 0 {
		cfg.MaxConsecutiveFailures = 3
	}
	cfg.HasGitHubToken = strings.TrimSpace(cfg.GitHubToken) != ""
	cfg.ClearToken = false
	return cfg
}

func (s *Service) GetAutomationConfig() AutomationConfig {
	cfg := s.getAutomationConfigRaw()
	cfg.HasGitHubToken = strings.TrimSpace(cfg.GitHubToken) != ""
	cfg.GitHubToken = ""
	return cfg
}

func (s *Service) SaveAutomationConfig(incoming AutomationConfig) (AutomationConfig, error) {
	existing := s.getAutomationConfigRaw()

	if incoming.ClearToken {
		incoming.GitHubToken = ""
	} else if strings.TrimSpace(incoming.GitHubToken) == "" || incoming.GitHubToken == "********" {
		incoming.GitHubToken = existing.GitHubToken
	} else {
		incoming.GitHubToken = strings.TrimSpace(incoming.GitHubToken)
	}
	incoming.ClearToken = false

	if strings.TrimSpace(incoming.GitHubRepo) == "" {
		incoming.GitHubRepo = DefaultGitHubRepo
	}
	if strings.TrimSpace(incoming.GitHubAPIBase) == "" {
		incoming.GitHubAPIBase = existing.GitHubAPIBase
	} else {
		incoming.GitHubAPIBase = strings.TrimRight(strings.TrimSpace(incoming.GitHubAPIBase), "/")
	}
	if incoming.SyncIntervalMinutes < 5 {
		incoming.SyncIntervalMinutes = 5
	}
	if incoming.SyncIntervalMinutes > 1440 {
		incoming.SyncIntervalMinutes = 1440
	}
	if incoming.AutoUpgradeChannels == nil {
		incoming.AutoUpgradeChannels = existing.AutoUpgradeChannels
	}
	if incoming.AutoUpgradeGroupIDs == nil {
		incoming.AutoUpgradeGroupIDs = []uint{}
	}
	if incoming.MaxConsecutiveFailures <= 0 {
		incoming.MaxConsecutiveFailures = 3
	}

	incoming.LastSyncAt = existing.LastSyncAt
	incoming.LastSyncTag = existing.LastSyncTag
	incoming.LastSyncStatus = existing.LastSyncStatus
	incoming.LastSyncMessage = existing.LastSyncMessage

	if err := s.persistAutomationConfig(incoming); err != nil {
		return s.GetAutomationConfig(), err
	}
	return s.GetAutomationConfig(), nil
}

func (s *Service) persistAutomationConfig(cfg AutomationConfig) error {
	cfg.HasGitHubToken = strings.TrimSpace(cfg.GitHubToken) != ""
	cfg.ClearToken = false
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	setting := model.SystemSetting{
		Key:         settingKeyOtaAutomation,
		Value:       string(raw),
		Description: "GitHub Release 自动同步与全网 OTA 灰度熔断策略",
		UpdatedAt:   time.Now().UTC(),
	}
	return s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "description", "updated_at"}),
	}).Create(&setting).Error
}

func (s *Service) updateLastSyncStatus(tag, status, message string) {
	cfg := s.getAutomationConfigRaw()
	now := time.Now().UTC()
	cfg.LastSyncAt = &now
	if tag != "" {
		cfg.LastSyncTag = tag
	}
	cfg.LastSyncStatus = status
	cfg.LastSyncMessage = message
	_ = s.persistAutomationConfig(cfg)
}

func channelIncluded(channels []string, ch string) bool {
	if ch == "" {
		ch = "stable"
	}
	if strings.EqualFold(ch, "manual") {
		return false
	}
	for _, item := range channels {
		if strings.EqualFold(strings.TrimSpace(item), ch) {
			return true
		}
	}
	return false
}

func groupIncluded(groupIDs []uint, gid uint) bool {
	if len(groupIDs) == 0 {
		return true
	}
	for _, id := range groupIDs {
		if id == gid {
			return true
		}
	}
	return false
}

func (s *Service) consecutiveFailedCount(deviceID uint, targetVersionCode int64) int {
	var recent []model.OtaTask
	q := s.db.Where("device_id = ? AND status IN (2, 3)", deviceID)
	if targetVersionCode > 0 {
		q = q.Where("target_version_code = ?", targetVersionCode)
	}
	q.Order("id DESC").Limit(10).Find(&recent)
	count := 0
	for _, t := range recent {
		if t.Status == 3 {
			count++
		} else {
			break
		}
	}
	return count
}

func (s *Service) tripManualCircuitBreaker(deviceID uint, targetVersionCode int64, reason string) {
	res := s.db.Model(&model.Device{}).
		Where("id = ? AND ota_channel <> ?", deviceID, "manual").
		Update("ota_channel", "manual")
	if res.RowsAffected > 0 {
		_ = s.db.Create(&model.AuditLog{
			UserID:     0,
			Username:   "auto-ota",
			Action:     "ota_circuit_breaker",
			Resource:   "devices",
			ResourceID: fmt.Sprintf("%d", deviceID),
			Method:     "AUTO",
			Path:       "/internal/ota/circuit-breaker",
			StatusCode: 200,
			Detail:     fmt.Sprintf("targetVersionCode=%d consecutive failures tripped otaChannel=manual: %s", targetVersionCode, reason),
			CreatedAt:  time.Now().UTC(),
		}).Error
	}
}

// TriggerAutoUpgradeForRelease enqueues and dispatches upgrades for eligible devices on rel.Channel.
func (s *Service) TriggerAutoUpgradeForRelease(rel *model.AgentRelease, baseURL string) (created int, dispatched int) {
	if rel == nil || !rel.IsActive {
		return 0, 0
	}
	cfg := s.getAutomationConfigRaw()
	if !cfg.AutoUpgradeEnabled || !channelIncluded(cfg.AutoUpgradeChannels, rel.Channel) {
		return 0, 0
	}

	q := s.db.Where("status >= 0 AND ota_channel = ? AND arch = ?", rel.Channel, rel.Arch)
	if len(cfg.AutoUpgradeGroupIDs) > 0 {
		q = q.Where("group_id IN ?", cfg.AutoUpgradeGroupIDs)
	}
	var devices []model.Device
	if err := q.Find(&devices).Error; err != nil {
		return 0, 0
	}

	for i := range devices {
		dev := &devices[i]
		devCode := ParseVersionCode(dev.ClientVersion)
		if devCode > 0 && devCode >= rel.VersionCode {
			continue
		}
		task, ok := s.enqueueAutoUpgradeTask(dev, rel, &cfg)
		if !ok {
			continue
		}
		created++
		if s.dispatchTaskIfOnline(dev, rel, task, baseURL) {
			dispatched++
		}
	}
	return created, dispatched
}

// EnsureAutoUpgradeForDevice evaluates a device on heartbeat and enqueues an upgrade if eligible.
func (s *Service) EnsureAutoUpgradeForDevice(dev *model.Device, baseURL string) (*model.OtaTask, *model.AgentRelease) {
	if s == nil || dev == nil || dev.Status < 0 {
		return nil, nil
	}
	ch := strings.TrimSpace(dev.OtaChannel)
	if ch == "" {
		ch = "stable"
	}
	if strings.EqualFold(ch, "manual") {
		return nil, nil
	}
	cfg := s.getAutomationConfigRaw()
	if !cfg.AutoUpgradeEnabled || !channelIncluded(cfg.AutoUpgradeChannels, ch) || !groupIncluded(cfg.AutoUpgradeGroupIDs, dev.GroupID) {
		return nil, nil
	}
	rel, err := s.PickActiveRelease(ch, dev.Arch)
	if err != nil || rel == nil {
		return nil, nil
	}
	devCode := ParseVersionCode(dev.ClientVersion)
	if devCode > 0 && rel.VersionCode <= devCode {
		return nil, nil
	}
	task, ok := s.enqueueAutoUpgradeTask(dev, rel, &cfg)
	if !ok {
		return nil, nil
	}
	s.dispatchTaskIfOnline(dev, rel, task, baseURL)
	return task, rel
}

func (s *Service) enqueueAutoUpgradeTask(dev *model.Device, rel *model.AgentRelease, cfg *AutomationConfig) (*model.OtaTask, bool) {
	if s.consecutiveFailedCount(dev.ID, rel.VersionCode) >= cfg.MaxConsecutiveFailures {
		s.tripManualCircuitBreaker(dev.ID, rel.VersionCode, "reached maxConsecutiveFailures")
		dev.OtaChannel = "manual"
		return nil, false
	}

	var existingCount int64
	s.db.Model(&model.OtaTask{}).
		Where("device_id = ? AND release_id = ? AND status IN (0, 1, 2)", dev.ID, rel.ID).
		Count(&existingCount)
	if existingCount > 0 {
		return nil, false
	}

	task := &model.OtaTask{
		DeviceID:          dev.ID,
		ReleaseID:         rel.ID,
		TargetVersion:     rel.Version,
		TargetVersionCode: rel.VersionCode,
		Channel:           rel.Channel,
		Phase:             "PENDING",
		Status:            0,
		CommandID:         "auto-ota-" + auth.RandomHex(8),
		CreatedBy:         "auto-ota",
	}
	if err := s.db.Create(task).Error; err != nil {
		return nil, false
	}
	return task, true
}

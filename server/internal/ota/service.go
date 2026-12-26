package ota

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"gorm.io/gorm"
)

var semverRegex = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// Service manages PC Agent releases, GitHub auto-sync, Ed25519/SHA256 verification,
// OTA push tasks, and 3-strike automatic circuit breaking.
type Service struct {
	db             *gorm.DB
	hub            *tunnel.Hub
	releaseDir     string
	defaultRepo    string
	defaultToken   string
	defaultAPIBase string
	publicKey      ed25519.PublicKey
}

func NewService(db *gorm.DB, hub *tunnel.Hub, releaseDir string) *Service {
	if strings.TrimSpace(releaseDir) == "" {
		releaseDir = "./data/releases"
	}
	_ = os.MkdirAll(releaseDir, 0o755)
	return &Service{
		db:             db,
		hub:            hub,
		releaseDir:     releaseDir,
		defaultRepo:    DefaultGitHubRepo,
		defaultAPIBase: DefaultGitHubAPIBase,
	}
}

func (s *Service) SetGitHubDefaults(repo, token, apiBase string) {
	if strings.TrimSpace(repo) != "" {
		s.defaultRepo = strings.TrimSpace(repo)
	}
	s.defaultToken = strings.TrimSpace(token)
	if strings.TrimSpace(apiBase) != "" {
		s.defaultAPIBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	}
}

// SetPublicKey configures an optional Ed25519 public key (64-char hex or base64) for verifying .sig release assets.
func (s *Service) SetPublicKey(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		s.publicKey = nil
		return nil
	}
	pub, err := ParseEd25519PublicKey(trimmed)
	if err != nil {
		return err
	}
	s.publicKey = pub
	return nil
}

// ParseEd25519PublicKey parses a 32-byte Ed25519 public key from hex or base64.
func ParseEd25519PublicKey(raw string) (ed25519.PublicKey, error) {
	raw = strings.TrimSpace(raw)
	if b, err := hex.DecodeString(raw); err == nil && len(b) == ed25519.PublicKeySize {
		return ed25519.PublicKey(b), nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == ed25519.PublicKeySize {
			return ed25519.PublicKey(b), nil
		}
	}
	return nil, errors.New("invalid Ed25519 public key (expected 32-byte hex or base64)")
}

// VerifyEd25519Signature checks an Ed25519 signature (hex or base64) over file bytes (or SHA-256 digest fallback).
func VerifyEd25519Signature(pub ed25519.PublicKey, data []byte, sigText string) bool {
	if len(pub) != ed25519.PublicKeySize {
		return false
	}
	sigText = strings.TrimSpace(sigText)
	var sig []byte
	if b, err := hex.DecodeString(sigText); err == nil && len(b) == ed25519.SignatureSize {
		sig = b
	} else {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding} {
			if b, err := enc.DecodeString(sigText); err == nil && len(b) == ed25519.SignatureSize {
				sig = b
				break
			}
		}
	}
	if len(sig) != ed25519.SignatureSize {
		return false
	}
	if ed25519.Verify(pub, data, sig) {
		return true
	}
	digest := sha256.Sum256(data)
	return ed25519.Verify(pub, digest[:], sig)
}

// ParseVersionCode converts a version string like "v1.2.3" into a comparable integer 1002003.
func ParseVersionCode(v string) int64 {
	m := semverRegex.FindStringSubmatch(strings.TrimSpace(v))
	if len(m) < 4 {
		return 0
	}
	maj, _ := strconv.ParseInt(m[1], 10, 64)
	min, _ := strconv.ParseInt(m[2], 10, 64)
	pat, _ := strconv.ParseInt(m[3], 10, 64)
	return maj*1000000 + min*1000 + pat
}

// InferArchFromFileName extracts amd64 or arm64 from a Windows client release filename.
func InferArchFromFileName(name string) string {
	lower := strings.ToLower(name)
	if strings.Contains(lower, "arm64") || strings.Contains(lower, "aarch64") {
		return "arm64"
	}
	return "amd64"
}

func sanitizeFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	out := b.String()
	if out == "" || out == "." || out == ".." {
		return "pcmanager-agent.exe"
	}
	return out
}

func hashFileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// SaveUploadedRelease stores a manually uploaded Windows agent executable and registers it in DB.
func (s *Service) SaveUploadedRelease(fileName string, r io.Reader, version, channel, arch, releaseNotes, signature, operator string) (*model.AgentRelease, error) {
	if channel == "" {
		channel = "stable"
	}
	if arch == "" {
		arch = InferArchFromFileName(fileName)
	}
	if version == "" {
		if m := semverRegex.FindString(fileName); m != "" {
			version = strings.TrimPrefix(m, "v")
		} else {
			version = time.Now().Format("1.0.20060102")
		}
	}
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")

	if err := os.MkdirAll(s.releaseDir, 0o755); err != nil {
		return nil, err
	}
	tmpPath := filepath.Join(s.releaseDir, fmt.Sprintf("upload-%d-%s", time.Now().UnixNano(), sanitizeFileName(fileName)))
	f, err := os.Create(tmpPath)
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return nil, err
	}
	_ = f.Close()

	sum, size, err := hashFileSHA256(tmpPath)
	if err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	if size == 0 {
		_ = os.Remove(tmpPath)
		return nil, errors.New("上传的文件为空")
	}

	// Mandatory Ed25519 signature verification whenever server OTA public key is configured
	if len(s.publicKey) > 0 {
		if strings.TrimSpace(signature) == "" {
			_ = os.Remove(tmpPath)
			return nil, errors.New("服务端已启用 Ed25519 公钥校验，上传发布包必须提供有效签名 signature")
		}
		raw, rErr := os.ReadFile(tmpPath)
		if rErr != nil || !VerifyEd25519Signature(s.publicKey, raw, signature) {
			_ = os.Remove(tmpPath)
			return nil, errors.New("Ed25519 签名校验失败")
		}
	}

	var existing model.AgentRelease
	if err := s.db.Where("sha256 = ?", sum).First(&existing).Error; err == nil {
		_ = os.Remove(tmpPath)
		return &existing, nil
	}

	finalName := fmt.Sprintf("PCManager-Agent-v%s-windows-%s-%s.exe", version, arch, sum[:8])
	finalPath := filepath.Join(s.releaseDir, sanitizeFileName(finalName))
	if err := os.Rename(tmpPath, finalPath); err != nil {
		finalPath = tmpPath
	}

	rel := &model.AgentRelease{
		Version:      version,
		VersionCode:  ParseVersionCode(version),
		Channel:      channel,
		Arch:         arch,
		FileName:     fileName,
		FilePath:     finalPath,
		FileSize:     size,
		Sha256:       sum,
		Signature:    strings.TrimSpace(signature),
		ReleaseNotes: releaseNotes,
		Source:       "upload",
		IsActive:     false,
		CreatedBy:    operator,
	}
	if err := s.db.Create(rel).Error; err != nil {
		_ = os.Remove(finalPath)
		return nil, err
	}
	return rel, nil
}

// ActivateRelease marks releaseID as the active release for its (Channel, Arch) pair.
func (s *Service) ActivateRelease(releaseID uint) (*model.AgentRelease, error) {
	var rel model.AgentRelease
	if err := s.db.First(&rel, releaseID).Error; err != nil {
		return nil, err
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.AgentRelease{}).
			Where("channel = ? AND arch = ? AND id <> ?", rel.Channel, rel.Arch, rel.ID).
			Update("is_active", false).Error; err != nil {
			return err
		}
		return tx.Model(&model.AgentRelease{}).Where("id = ?", rel.ID).Update("is_active", true).Error
	})
	if err != nil {
		return nil, err
	}
	rel.IsActive = true
	return &rel, nil
}

// PickActiveRelease selects the active release for a given channel and arch (falling back to amd64 / stable).
func (s *Service) PickActiveRelease(channel, arch string) (*model.AgentRelease, error) {
	if strings.TrimSpace(channel) == "" || strings.EqualFold(channel, "manual") {
		channel = "stable"
	}
	if strings.TrimSpace(arch) == "" {
		arch = "amd64"
	}
	var rel model.AgentRelease
	if err := s.db.Where("channel = ? AND arch = ? AND is_active = ?", channel, arch, true).
		Order("version_code DESC, id DESC").First(&rel).Error; err == nil {
		return &rel, nil
	}
	if arch != "amd64" {
		if err := s.db.Where("channel = ? AND arch = ? AND is_active = ?", channel, "amd64", true).
			Order("version_code DESC, id DESC").First(&rel).Error; err == nil {
			return &rel, nil
		}
	}
	if channel != "stable" {
		if err := s.db.Where("channel = ? AND is_active = ?", "stable", true).
			Order("version_code DESC, id DESC").First(&rel).Error; err == nil {
			return &rel, nil
		}
	}
	if err := s.db.Where("is_active = ?", true).Order("version_code DESC, id DESC").First(&rel).Error; err == nil {
		return &rel, nil
	}
	return nil, gorm.ErrRecordNotFound
}

// PushOptions controls manual, group, channel, or fleet-wide OTA upgrade pushing.
type PushOptions struct {
	ReleaseID       uint
	DeviceIDs       []uint
	GroupID         uint
	Channel         string
	Force           bool
	ScopeAll        bool
	AllowedGroupIDs []uint
	BaseURL         string
	Operator        string
}

// PushUpgrade creates OtaTasks for explicit devices, a device group, a channel, or all eligible
// devices (filtered by rel.Arch and excluding manual channel) within the caller's DataScope.
func (s *Service) PushUpgrade(releaseID uint, deviceIDs []uint, groupID uint, baseURL, operator string) ([]model.OtaTask, int, error) {
	return s.PushUpgradeWithOptions(PushOptions{
		ReleaseID: releaseID,
		DeviceIDs: deviceIDs,
		GroupID:   groupID,
		ScopeAll:  true,
		BaseURL:   baseURL,
		Operator:  operator,
	})
}

func (s *Service) PushUpgradeWithOptions(opts PushOptions) ([]model.OtaTask, int, error) {
	var rel model.AgentRelease
	if err := s.db.First(&rel, opts.ReleaseID).Error; err != nil {
		return nil, 0, errors.New("目标版本不存在")
	}

	q := s.db.Where("status >= 0")
	if !opts.ScopeAll {
		if len(opts.AllowedGroupIDs) == 0 {
			return []model.OtaTask{}, 0, nil
		}
		q = q.Where("group_id IN ?", opts.AllowedGroupIDs)
	}

	ch := strings.ToLower(strings.TrimSpace(opts.Channel))
	switch {
	case len(opts.DeviceIDs) > 0:
		q = q.Where("id IN ?", opts.DeviceIDs)
	case opts.GroupID > 0:
		q = q.Where("group_id = ?", opts.GroupID)
		if ch != "" {
			q = q.Where("ota_channel = ?", ch)
		} else {
			q = q.Where("ota_channel <> ?", "manual")
		}
		if rel.Arch != "" {
			q = q.Where("arch = ?", rel.Arch)
		}
	case ch != "":
		q = q.Where("ota_channel = ?", ch)
		if rel.Arch != "" {
			q = q.Where("arch = ?", rel.Arch)
		}
	default:
		// Fleet-wide push to all authorized devices matching release arch (excluding manual circuit-broken channel)
		q = q.Where("ota_channel <> ?", "manual")
		if rel.Arch != "" {
			q = q.Where("arch = ?", rel.Arch)
		}
	}

	var devices []model.Device
	if err := q.Find(&devices).Error; err != nil {
		return nil, 0, err
	}

	tasks := make([]model.OtaTask, 0, len(devices))
	dispatched := 0
	for i := range devices {
		dev := &devices[i]
		if !opts.Force && len(opts.DeviceIDs) == 0 {
			devCode := ParseVersionCode(dev.ClientVersion)
			if devCode > 0 && devCode >= rel.VersionCode {
				continue
			}
		}
		cmdID := "ota-" + auth.RandomHex(8)
		task := model.OtaTask{
			DeviceID:          dev.ID,
			ReleaseID:         rel.ID,
			TargetVersion:     rel.Version,
			TargetVersionCode: rel.VersionCode,
			Channel:           rel.Channel,
			Phase:             "PENDING",
			Status:            0,
			CommandID:         cmdID,
			CreatedBy:         opts.Operator,
		}
		if err := s.db.Create(&task).Error; err != nil {
			continue
		}
		if s.dispatchTaskIfOnline(dev, &rel, &task, opts.BaseURL) {
			dispatched++
		}
		tasks = append(tasks, task)
	}
	return tasks, dispatched, nil
}

func (s *Service) dispatchTaskIfOnline(dev *model.Device, rel *model.AgentRelease, task *model.OtaTask, baseURL string) bool {
	if s.hub == nil || dev == nil || rel == nil || task == nil {
		return false
	}
	if !s.hub.IsDeviceOnline(dev.ID) {
		return false
	}
	dlPath := fmt.Sprintf("/api/v1/agent/releases/%d/download", rel.ID)
	dlURL := dlPath
	if strings.TrimSpace(baseURL) != "" {
		dlURL = strings.TrimRight(baseURL, "/") + dlPath
	}
	payload := map[string]any{
		"taskId":      task.ID,
		"commandId":   task.CommandID,
		"releaseId":   rel.ID,
		"version":     rel.Version,
		"versionCode": rel.VersionCode,
		"channel":     rel.Channel,
		"arch":        rel.Arch,
		"sha256":      rel.Sha256,
		"signature":   rel.Signature,
		"fileSize":    rel.FileSize,
		"downloadUrl": dlURL,
	}
	if err := s.hub.SendEvent(dev.ID, tunnel.ActionOtaUpgrade, payload); err != nil {
		return false
	}
	_ = s.db.Model(task).Updates(map[string]any{
		"phase":  "DOWNLOADING",
		"status": 1,
	}).Error
	task.Phase = "DOWNLOADING"
	task.Status = 1
	return true
}

// ReportTaskStatus processes an ota_status update from an Agent and enforces the 3-strike circuit breaker.
type OtaStatusReport struct {
	TaskID    uint   `json:"taskId"`
	CommandID string `json:"commandId"`
	Phase     string `json:"phase"`
	Status    int    `json:"status"` // optional override; inferred from Phase if 0
	Version   string `json:"version"`
	Error     string `json:"error"`
}

func (s *Service) ReportTaskStatus(deviceID uint, rep OtaStatusReport) (*model.OtaTask, bool, error) {
	var task model.OtaTask
	q := s.db.Where("device_id = ?", deviceID)
	if rep.TaskID > 0 {
		q = q.Where("id = ?", rep.TaskID)
	} else if rep.CommandID != "" {
		q = q.Where("command_id = ?", rep.CommandID)
	} else {
		q = q.Order("id DESC")
	}
	if err := q.First(&task).Error; err != nil {
		return nil, false, err
	}

	phase := strings.ToUpper(strings.TrimSpace(rep.Phase))
	status := rep.Status
	switch phase {
	case "INSTALLED", "SUCCESS":
		phase = "INSTALLED"
		status = 2
	case "FAILED", "ROLLED_BACK", "ERROR":
		if phase == "ERROR" {
			phase = "FAILED"
		}
		status = 3
	case "DOWNLOADING", "VERIFYING", "INSTALLING":
		status = 1
	default:
		if phase == "" {
			phase = task.Phase
		}
		if status == 0 {
			status = task.Status
		}
	}

	now := time.Now().UTC()
	updates := map[string]any{
		"phase":         phase,
		"status":        status,
		"error_message": strings.TrimSpace(rep.Error),
		"updated_at":    now,
	}
	if status == 2 || status == 3 {
		updates["completed_at"] = now
		task.CompletedAt = &now
	}
	if err := s.db.Model(&task).Updates(updates).Error; err != nil {
		return nil, false, err
	}
	task.Phase = phase
	task.Status = status
	task.ErrorMessage = strings.TrimSpace(rep.Error)

	// Update device ClientVersion on success
	if status == 2 && task.TargetVersion != "" {
		_ = s.db.Model(&model.Device{}).Where("id = ?", deviceID).Update("client_version", task.TargetVersion).Error
	}

	// Enforce 3-strike consecutive failure circuit breaker
	tripped := false
	if status == 3 {
		cfg := s.getAutomationConfigRaw()
		if s.consecutiveFailedCount(deviceID, task.TargetVersionCode) >= cfg.MaxConsecutiveFailures {
			s.tripManualCircuitBreaker(deviceID, task.TargetVersionCode, rep.Error)
			tripped = true
		}
	}
	return &task, tripped, nil
}

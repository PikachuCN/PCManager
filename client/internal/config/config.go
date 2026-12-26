package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
)

const (
	// MaxServerHandshakeFailures 切换到新服务器地址后允许的连续握手失败次数，达到后自动回退原已验证服务器。
	MaxServerHandshakeFailures = 5
	// DefaultBackupRetention 备份默认保留份数（保留最新 1 份，自动清理更旧副本）。
	DefaultBackupRetention = 1
	// DefaultBrandNameFallback 未配置定制名称时的默认客户端显示名。
	DefaultBrandNameFallback = "PCManager"
	// MaxBrandNameRunes 企业定制客户端名称最大字符数（Unicode 字符计数）。
	MaxBrandNameRunes = 32
)

// BuildDefaults 保存通过 -ldflags 注入的编译期默认值。
type BuildDefaults struct {
	Version                string
	DefaultServerURL       string
	DefaultEnrollmentToken string
	DefaultBrandName       string
	OtaPublicKey           string
}

// AgentConfig 是 PCManager Windows 客户端持久化配置结构（%ProgramData%\PCManager\agent.json）。
type AgentConfig struct {
	ServerURL       string `json:"serverUrl"`
	EnrollmentToken string `json:"enrollmentToken"`
	DeviceID        string `json:"deviceId"`
	DeviceSecret    string `json:"deviceSecret"`

	// 防失联服务器回退状态机字段
	LastVerifiedServerURL    string `json:"lastVerifiedServerUrl,omitempty"`
	LastVerifiedDeviceID     string `json:"lastVerifiedDeviceId,omitempty"`
	LastVerifiedDeviceSecret string `json:"lastVerifiedDeviceSecret,omitempty"`
	PendingServerURL         string `json:"pendingServerUrl,omitempty"`
	PendingHandshakeFailures int    `json:"pendingHandshakeFailures,omitempty"`

	// 本地运维工具箱口令（PBKDF2-HMAC-SHA256）
	PasswordSalt string `json:"passwordSalt,omitempty"`
	PasswordHash string `json:"passwordHash,omitempty"`

	// 界面与资产元数据
	BrandName          string `json:"brandName,omitempty"`
	Theme              string `json:"theme,omitempty"`
	MCMSAssetCode      string `json:"mcmsAssetCode,omitempty"`
	GroupName          string `json:"groupName,omitempty"`
	ForceControlBanner bool   `json:"forceControlBanner,omitempty"`
	OtaPublicKey       string `json:"otaPublicKey,omitempty"`

	// 编译期注入的默认品牌名回退值（仅内存保留，不覆盖本地已持久化 BrandName）
	defaultBrandName string

	// 本地运维工具记忆参数
	BackupDestination    string            `json:"backupDestination,omitempty"`
	BackupRetention      int               `json:"backupRetention,omitempty"`
	MigrationDestination string            `json:"migrationDestination,omitempty"`
	LastBackupAt         string            `json:"lastBackupAt,omitempty"`
	KMSServer            string            `json:"kmsServer,omitempty"`
	WeChatKeys           map[string]string `json:"wechatKeys,omitempty"`
}

// DefaultConfig 返回带默认值的配置副本。
func DefaultConfig() AgentConfig {
	return AgentConfig{
		Theme:           "dark",
		BackupRetention: DefaultBackupRetention,
		KMSServer:       "kms.03k.org",
		WeChatKeys:      map[string]string{},
	}
}

// Normalize 规范化字段默认值与 URL 尾斜杠。
func (c *AgentConfig) Normalize() {
	c.ServerURL = NormalizeServerURL(c.ServerURL)
	c.LastVerifiedServerURL = NormalizeServerURL(c.LastVerifiedServerURL)
	c.PendingServerURL = NormalizeServerURL(c.PendingServerURL)
	c.EnrollmentToken = strings.TrimSpace(c.EnrollmentToken)
	c.DeviceID = strings.TrimSpace(c.DeviceID)
	c.DeviceSecret = strings.TrimSpace(c.DeviceSecret)
	c.OtaPublicKey = strings.TrimSpace(c.OtaPublicKey)
	c.BrandName = SanitizeBrandName(c.BrandName)
	c.defaultBrandName = SanitizeBrandName(c.defaultBrandName)
	if c.Theme != "light" {
		c.Theme = "dark"
	}
	if c.BackupRetention <= 0 {
		c.BackupRetention = DefaultBackupRetention
	}
	if strings.TrimSpace(c.KMSServer) == "" {
		c.KMSServer = "kms.03k.org"
	}
	if c.WeChatKeys == nil {
		c.WeChatKeys = map[string]string{}
	}
}

// NormalizeServerURL 去除首尾空白与尾部斜杠。
func NormalizeServerURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimRight(s, "/")
	return s
}

// SanitizeBrandName 清除控制字符与换行、裁剪首尾空白并截断至 32 个 Unicode 字符。
func SanitizeBrandName(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	cleaned := strings.TrimSpace(b.String())
	runes := []rune(cleaned)
	if len(runes) > MaxBrandNameRunes {
		cleaned = strings.TrimSpace(string(runes[:MaxBrandNameRunes]))
	}
	return cleaned
}

// EffectiveBrandName 返回当前生效的客户端显示名称。
// 优先级：本地持久化/服务端下发 AgentConfig.BrandName -> 编译期 DefaultBrandName -> "PCManager"。
func (c AgentConfig) EffectiveBrandName() string {
	if v := SanitizeBrandName(c.BrandName); v != "" {
		return v
	}
	if v := SanitizeBrandName(c.defaultBrandName); v != "" {
		return v
	}
	return DefaultBrandNameFallback
}

// MergeBuildDefaults 将编译期注入的默认值合并到已加载配置中。
// 核心防失联不变量：升级通用空地址包时，绝不覆盖本机已绑定的 ServerURL / DeviceID / DeviceSecret / BrandName。
func (c *AgentConfig) MergeBuildDefaults(defaults BuildDefaults) {
	if d := SanitizeBrandName(defaults.DefaultBrandName); d != "" {
		c.defaultBrandName = d
	}
	c.Normalize()
	if c.ServerURL == "" && strings.TrimSpace(defaults.DefaultServerURL) != "" {
		c.ServerURL = NormalizeServerURL(defaults.DefaultServerURL)
	}
	if c.EnrollmentToken == "" && strings.TrimSpace(defaults.DefaultEnrollmentToken) != "" {
		c.EnrollmentToken = strings.TrimSpace(defaults.DefaultEnrollmentToken)
	}
	if c.OtaPublicKey == "" && strings.TrimSpace(defaults.OtaPublicKey) != "" {
		c.OtaPublicKey = strings.TrimSpace(defaults.OtaPublicKey)
	}
}

// BeginServerSwitch 发起服务器地址切换（保留当前已验证服务器作为 5 次连败回退基线）。
func (c *AgentConfig) BeginServerSwitch(newURL, newToken string) error {
	norm := NormalizeServerURL(newURL)
	if norm == "" {
		return errors.New("服务器地址不能为空")
	}
	// 仅在原地址曾验证过或当前存在已绑定凭据时记录回退目标
	if c.ServerURL != "" && !strings.EqualFold(c.ServerURL, norm) {
		if c.LastVerifiedServerURL == "" && c.DeviceID != "" && c.DeviceSecret != "" {
			c.LastVerifiedServerURL = c.ServerURL
			c.LastVerifiedDeviceID = c.DeviceID
			c.LastVerifiedDeviceSecret = c.DeviceSecret
		}
		if c.LastVerifiedServerURL != "" {
			c.PendingServerURL = norm
			c.PendingHandshakeFailures = 0
		}
		// 切换至全新服务器地址后需使用新服凭据重新注册
		c.DeviceID = ""
		c.DeviceSecret = ""
	}
	c.ServerURL = norm
	if strings.TrimSpace(newToken) != "" {
		c.EnrollmentToken = strings.TrimSpace(newToken)
	}
	return nil
}

// MarkServerVerified 在当前服务器成功完成注册与隧道握手后固化为已验证基线。
func (c *AgentConfig) MarkServerVerified() {
	c.Normalize()
	if c.ServerURL == "" {
		return
	}
	c.LastVerifiedServerURL = c.ServerURL
	c.LastVerifiedDeviceID = c.DeviceID
	c.LastVerifiedDeviceSecret = c.DeviceSecret
	c.PendingServerURL = ""
	c.PendingHandshakeFailures = 0
}

// RecordHandshakeFailure 记录一次隧道握手失败；若处于新服务器切换验证期且连续失败达到 5 次，
// 自动回退到上一次已验证连通的服务器地址与设备密钥，并返回 rolledBack=true。
func (c *AgentConfig) RecordHandshakeFailure() (rolledBack bool, restoredURL string) {
	if c.PendingServerURL == "" || c.LastVerifiedServerURL == "" {
		return false, ""
	}
	if !strings.EqualFold(NormalizeServerURL(c.ServerURL), NormalizeServerURL(c.PendingServerURL)) {
		return false, ""
	}
	c.PendingHandshakeFailures++
	if c.PendingHandshakeFailures < MaxServerHandshakeFailures {
		return false, ""
	}
	c.ServerURL = c.LastVerifiedServerURL
	c.DeviceID = c.LastVerifiedDeviceID
	c.DeviceSecret = c.LastVerifiedDeviceSecret
	c.PendingServerURL = ""
	c.PendingHandshakeFailures = 0
	return true, c.ServerURL
}

// DefaultProgramDataPath 返回系统级机器配置路径 %ProgramData%\PCManager\agent.json。
func DefaultProgramDataPath() string {
	base := strings.TrimSpace(os.Getenv("ProgramData"))
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "PCManager", "agent.json")
}

// PortableConfigPath 返回便携模式下的配置文件路径（优先与当前 exe 同目录）。
func PortableConfigPath() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Join(filepath.Dir(exe), "pcmanager-agent.json")
	}
	return "pcmanager-agent.json"
}

// Store 封装线程安全的配置读写与原子持久化。
type Store struct {
	mu   sync.RWMutex
	path string
	cfg  AgentConfig
}

// OpenStore 从 path 加载配置并合并编译期默认值（文件不存在时使用默认值）。
func OpenStore(path string, defaults BuildDefaults) (*Store, error) {
	cfg := DefaultConfig()
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	cfg.MergeBuildDefaults(defaults)
	return &Store{
		path: path,
		cfg:  cfg,
	}, nil
}

// Path 返回当前配置文件路径。
func (s *Store) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

// Get 返回当前配置的深拷贝。
func (s *Store) Get() AgentConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := s.cfg
	if s.cfg.WeChatKeys != nil {
		cp.WeChatKeys = make(map[string]string, len(s.cfg.WeChatKeys))
		for k, v := range s.cfg.WeChatKeys {
			cp.WeChatKeys[k] = v
		}
	}
	return cp
}

// Update 在持有写锁期间修改配置并原子落盘。
func (s *Store) Update(fn func(cfg *AgentConfig) error) (AgentConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.cfg
	if s.cfg.WeChatKeys != nil {
		next.WeChatKeys = make(map[string]string, len(s.cfg.WeChatKeys))
		for k, v := range s.cfg.WeChatKeys {
			next.WeChatKeys[k] = v
		}
	}
	if err := fn(&next); err != nil {
		return s.cfg, err
	}
	next.Normalize()
	if err := writeAtomicJSON(s.path, next); err != nil {
		return s.cfg, err
	}
	s.cfg = next
	return next, nil
}

// Save 持久化当前内存中的配置。
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Normalize()
	return writeAtomicJSON(s.path, s.cfg)
}

func writeAtomicJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("写入临时配置失败: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("原子替换配置失败: %w", err)
	}
	return nil
}

package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// BuildInfo holds version metadata injected via -ldflags at compile time.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
}

// Config is the root configuration structure for PCManager server.
type Config struct {
	Server    ServerConfig    `yaml:"server"`
	Database  DatabaseConfig  `yaml:"database"`
	Auth      AuthConfig      `yaml:"auth"`
	Security  SecurityConfig  `yaml:"security"`
	GitHub    GitHubConfig    `yaml:"github"`
	OTA       OTAConfig       `yaml:"ota"`
	CRM       CRMConfig       `yaml:"crm"`
	AI        AIConfig        `yaml:"ai"`
	Retention RetentionConfig `yaml:"retention"`
}

type ServerConfig struct {
	HttpAddr       string `yaml:"httpAddr"`
	ExternalURL    string `yaml:"externalUrl"`
	GinMode        string `yaml:"ginMode"`
	DataDir        string `yaml:"dataDir"`
	AgentBrandName string `yaml:"agentBrandName"`
}

type DatabaseConfig struct {
	Driver       string `yaml:"driver"` // sqlite | postgres | mysql
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"maxOpenConns"`
	MaxIdleConns int    `yaml:"maxIdleConns"`
}

type AuthConfig struct {
	JWTSecret        string `yaml:"jwtSecret"`
	TokenExpireHours int    `yaml:"tokenExpireHours"`
	RPID             string `yaml:"rpId"`
	RPOrigin         string `yaml:"rpOrigin"`
	RPDisplayName    string `yaml:"rpDisplayName"`
}

type SecurityConfig struct {
	EncryptionKey string `yaml:"encryptionKey"`
}

type GitHubConfig struct {
	Repo    string `yaml:"repo"`
	Token   string `yaml:"token"`
	APIBase string `yaml:"apiBase"`
}

type OTAConfig struct {
	PublicKey string `yaml:"publicKey"` // Optional Ed25519 public key (hex or base64)
}

type CRMConfig struct {
	ApiKey string `yaml:"apiKey"`
}

type AIConfig struct {
	BaseURL string `yaml:"baseUrl"`
	ApiKey  string `yaml:"apiKey"`
	Model   string `yaml:"model"`
}

type RetentionConfig struct {
	AuditShotDays  int `yaml:"auditShotDays"`
	AuditLogDays   int `yaml:"auditLogDays"`
	OpenApiLogDays int `yaml:"openApiLogDays"`
	MediaCacheDays int `yaml:"mediaCacheDays"`
	ActivityDays   int `yaml:"activityDays"`
}

// Default returns a Config populated with production-ready defaults.
func Default() *Config {
	return &Config{
		Server: ServerConfig{
			HttpAddr:       ":5000",
			GinMode:        "release",
			DataDir:        "./data",
			AgentBrandName: "PCManager",
		},
		Database: DatabaseConfig{
			Driver:       "sqlite",
			DSN:          "./data/pcmanager.db",
			MaxOpenConns: 25,
			MaxIdleConns: 5,
		},
		Auth: AuthConfig{
			TokenExpireHours: 72,
			RPID:             "localhost",
			RPOrigin:         "http://localhost:5000",
			RPDisplayName:    "PCManager",
		},
		GitHub: GitHubConfig{
			Repo:    "PikachuCN/PCManager",
			APIBase: "https://api.github.com",
		},
		AI: AIConfig{
			BaseURL: "https://api.openai.com/v1",
			Model:   "gpt-4o-mini",
		},
		Retention: RetentionConfig{
			AuditShotDays:  30,
			AuditLogDays:   90,
			OpenApiLogDays: 30,
			MediaCacheDays: 7,
			ActivityDays:   30,
		},
	}
}

// Load reads configuration from an optional YAML file and applies PCM_* environment overrides.
func Load(configPath string) (*Config, error) {
	cfg := Default()

	if configPath == "" {
		configPath = os.Getenv("PCM_CONFIG")
	}
	if configPath == "" {
		if _, err := os.Stat("config.yaml"); err == nil {
			configPath = "config.yaml"
		}
	}
	if configPath != "" {
		raw, err := os.ReadFile(configPath)
		if err != nil {
			return nil, fmt.Errorf("read config %s: %w", configPath, err)
		}
		if err := yaml.Unmarshal(raw, cfg); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", configPath, err)
		}
	}

	applyEnvOverrides(cfg)

	if strings.TrimSpace(cfg.Server.DataDir) == "" {
		cfg.Server.DataDir = "./data"
	}
	for _, sub := range []string{"", "snapshots", "releases", "audit", "mediacache", "backups", "geo"} {
		dir := filepath.Join(cfg.Server.DataDir, sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create data dir %s: %w", dir, err)
		}
	}

	cfg.Database.Driver = strings.ToLower(strings.TrimSpace(cfg.Database.Driver))
	if cfg.Database.Driver == "" {
		cfg.Database.Driver = "sqlite"
	}
	if cfg.Database.Driver == "sqlite" && cfg.Database.DSN == "./data/pcmanager.db" && cfg.Server.DataDir != "./data" {
		cfg.Database.DSN = filepath.Join(cfg.Server.DataDir, "pcmanager.db")
	}

	if strings.TrimSpace(cfg.Auth.JWTSecret) == "" {
		secret, err := loadOrGenerateSecret(filepath.Join(cfg.Server.DataDir, ".jwt_secret"))
		if err != nil {
			return nil, fmt.Errorf("jwt secret: %w", err)
		}
		cfg.Auth.JWTSecret = secret
	}

	if strings.TrimSpace(cfg.Security.EncryptionKey) == "" {
		encKey, err := loadOrGenerateSecret(filepath.Join(cfg.Server.DataDir, ".enc_key"))
		if err != nil {
			return nil, fmt.Errorf("encryption key: %w", err)
		}
		cfg.Security.EncryptionKey = encKey
	}

	if strings.TrimSpace(cfg.Server.AgentBrandName) == "" {
		cfg.Server.AgentBrandName = "PCManager"
	}
	if cfg.Auth.TokenExpireHours <= 0 {
		cfg.Auth.TokenExpireHours = 72
	}
	if strings.TrimSpace(cfg.GitHub.Repo) == "" {
		cfg.GitHub.Repo = "PikachuCN/PCManager"
	}
	if strings.TrimSpace(cfg.GitHub.APIBase) == "" {
		cfg.GitHub.APIBase = "https://api.github.com"
	}
	if strings.TrimSpace(cfg.AI.BaseURL) == "" {
		cfg.AI.BaseURL = "https://api.openai.com/v1"
	}
	if strings.TrimSpace(cfg.AI.Model) == "" {
		cfg.AI.Model = "gpt-4o-mini"
	}
	if cfg.Retention.MediaCacheDays <= 0 {
		cfg.Retention.MediaCacheDays = 7
	}

	return cfg, nil
}

func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("PCM_HTTP_ADDR"); v != "" {
		cfg.Server.HttpAddr = v
	}
	if v := os.Getenv("PCM_EXTERNAL_URL"); v != "" {
		cfg.Server.ExternalURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("PCM_GIN_MODE"); v != "" {
		cfg.Server.GinMode = v
	}
	if v := os.Getenv("PCM_DATA_DIR"); v != "" {
		cfg.Server.DataDir = v
	}
	if v := os.Getenv("PCM_AGENT_BRAND_NAME"); v != "" {
		cfg.Server.AgentBrandName = strings.TrimSpace(v)
	}

	if v := os.Getenv("PCM_DB_DRIVER"); v != "" {
		cfg.Database.Driver = v
	}
	if v := os.Getenv("PCM_DB_DSN"); v != "" {
		cfg.Database.DSN = v
	}
	if v := envInt("PCM_DB_MAX_OPEN_CONNS"); v > 0 {
		cfg.Database.MaxOpenConns = v
	}
	if v := envInt("PCM_DB_MAX_IDLE_CONNS"); v > 0 {
		cfg.Database.MaxIdleConns = v
	}

	if v := os.Getenv("PCM_JWT_SECRET"); v != "" {
		cfg.Auth.JWTSecret = v
	}
	if v := envInt("PCM_JWT_EXPIRE_HOURS"); v > 0 {
		cfg.Auth.TokenExpireHours = v
	}
	if v := os.Getenv("PCM_WEBAUTHN_RPID"); v != "" {
		cfg.Auth.RPID = v
	}
	if v := os.Getenv("PCM_WEBAUTHN_ORIGIN"); v != "" {
		cfg.Auth.RPOrigin = v
	}
	if v := os.Getenv("PCM_WEBAUTHN_DISPLAY_NAME"); v != "" {
		cfg.Auth.RPDisplayName = v
	}

	if v := os.Getenv("PCM_ENCRYPTION_KEY"); v != "" {
		cfg.Security.EncryptionKey = v
	}

	if v := os.Getenv("PCM_GITHUB_REPO"); v != "" {
		cfg.GitHub.Repo = v
	}
	if v := os.Getenv("PCM_GITHUB_TOKEN"); v != "" {
		cfg.GitHub.Token = v
	}
	if v := os.Getenv("PCM_GITHUB_API_BASE"); v != "" {
		cfg.GitHub.APIBase = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("PCM_OTA_PUBLIC_KEY"); v != "" {
		cfg.OTA.PublicKey = strings.TrimSpace(v)
	}

	if v := os.Getenv("PCM_CRM_API_KEY"); v != "" {
		cfg.CRM.ApiKey = v
	}

	if v := os.Getenv("PCM_AI_BASE_URL"); v != "" {
		cfg.AI.BaseURL = strings.TrimRight(v, "/")
	}
	if v := os.Getenv("PCM_AI_API_KEY"); v != "" {
		cfg.AI.ApiKey = v
	}
	if v := os.Getenv("PCM_AI_MODEL"); v != "" {
		cfg.AI.Model = v
	}
}

func envInt(key string) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0
	}
	return n
}

func loadOrGenerateSecret(path string) (string, error) {
	if raw, err := os.ReadFile(path); err == nil {
		if s := strings.TrimSpace(string(raw)); len(s) >= 32 {
			return s, nil
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate secret: %w", err)
	}
	secret := hex.EncodeToString(buf)
	if err := os.WriteFile(path, []byte(secret), 0o600); err != nil {
		return "", fmt.Errorf("persist secret %s: %w", path, err)
	}
	return secret, nil
}

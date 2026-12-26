package wechat

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// KeyProvider 定义可插拔的离线归档数据库密钥获取接口。
// 实现方严禁修改目标数据库文件；返回的 key 必须为经过首页校验的 32 字节原始密钥。
type KeyProvider interface {
	Name() string
	GetKey(ctx context.Context, accountDir, dbPath string) (key []byte, keyHex string, err error)
}

// ErrKeyNotFound 表示当前 KeyProvider 未能为指定账号目录找到可用密钥。
var ErrKeyNotFound = errors.New("未找到匹配的归档数据库密钥")

// ServerKeyProvider 优先调用服务端 GET /api/v1/agent/wechat/db-key 复用服务端 AES-GCM 托管密钥。
type ServerKeyProvider struct {
	ServerURL    string
	DeviceID     string
	DeviceSecret string
	HTTPClient   *http.Client
}

func (p *ServerKeyProvider) Name() string { return "server-cache" }

func (p *ServerKeyProvider) GetKey(ctx context.Context, accountDir, dbPath string) ([]byte, string, error) {
	base := strings.TrimRight(strings.TrimSpace(p.ServerURL), "/")
	if base == "" {
		return nil, "", ErrKeyNotFound
	}
	client := p.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	endpoint := fmt.Sprintf("%s/api/v1/agent/wechat/db-key?dir=%s", base, url.QueryEscape(accountDir))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	if p.DeviceID != "" {
		req.Header.Set("X-Device-ID", p.DeviceID)
	}
	if p.DeviceSecret != "" {
		req.Header.Set("X-Device-Secret", p.DeviceSecret)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return nil, "", ErrKeyNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("查询服务端托管密钥返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<18))
	if err != nil {
		return nil, "", err
	}

	candidates := extractCandidateKeyHexes(raw)
	for _, keyHex := range candidates {
		if key, normHex, vErr := validateHexKeyAgainstDB(keyHex, dbPath); vErr == nil {
			return key, normHex, nil
		}
	}
	return nil, "", ErrKeyNotFound
}

type keyHexItem struct {
	KeyHex string `json:"keyHex"`
}

// extractCandidateKeyHexes 按优先级提取服务端 GET /api/v1/agent/wechat/db-key 返回的全部候选密钥：
// data.latest.keyHex -> data.items[*].keyHex -> data.keyHex（同时兼容平铺响应）。
func extractCandidateKeyHexes(raw []byte) []string {
	var out []string
	seen := make(map[string]struct{})
	add := func(v string) {
		clean := strings.TrimSpace(v)
		if clean == "" {
			return
		}
		upper := strings.ToUpper(clean)
		if _, exists := seen[upper]; exists {
			return
		}
		seen[upper] = struct{}{}
		out = append(out, clean)
	}

	var envelope struct {
		Code int `json:"code"`
		Data struct {
			OK     bool         `json:"ok"`
			KeyHex string       `json:"keyHex"`
			Latest *keyHexItem  `json:"latest"`
			Items  []keyHexItem `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		if envelope.Data.Latest != nil {
			add(envelope.Data.Latest.KeyHex)
		}
		for _, it := range envelope.Data.Items {
			add(it.KeyHex)
		}
		add(envelope.Data.KeyHex)
	}

	var flat struct {
		OK     bool         `json:"ok"`
		KeyHex string       `json:"keyHex"`
		Latest *keyHexItem  `json:"latest"`
		Items  []keyHexItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &flat); err == nil {
		if flat.Latest != nil {
			add(flat.Latest.KeyHex)
		}
		for _, it := range flat.Items {
			add(it.KeyHex)
		}
		add(flat.KeyHex)
	}
	return out
}

// ConfigKeyProvider 从本地配置文件 map 与环境变量（PCM_WECHAT_DB_KEY / PCM_WECHAT_DB_KEYS）提供离线归档密钥。
type ConfigKeyProvider struct {
	Keys map[string]string
}

func (p *ConfigKeyProvider) Name() string { return "local-config" }

func (p *ConfigKeyProvider) GetKey(_ context.Context, accountDir, dbPath string) ([]byte, string, error) {
	candidates := make([]string, 0, 4)
	if p != nil && len(p.Keys) > 0 {
		if v := strings.TrimSpace(p.Keys[accountDir]); v != "" {
			candidates = append(candidates, v)
		}
		if stripped := StripAccountDirSuffix(accountDir); stripped != "" && stripped != accountDir {
			if v := strings.TrimSpace(p.Keys[stripped]); v != "" {
				candidates = append(candidates, v)
			}
		}
		if v := strings.TrimSpace(p.Keys["*"]); v != "" {
			candidates = append(candidates, v)
		}
	}

	if envMap := parseEnvKeyMap(os.Getenv("PCM_WECHAT_DB_KEYS")); len(envMap) > 0 {
		if v := strings.TrimSpace(envMap[accountDir]); v != "" {
			candidates = append(candidates, v)
		}
		if v := strings.TrimSpace(envMap["*"]); v != "" {
			candidates = append(candidates, v)
		}
	}
	if single := strings.TrimSpace(os.Getenv("PCM_WECHAT_DB_KEY")); single != "" {
		candidates = append(candidates, single)
	}

	for _, cand := range candidates {
		if key, normHex, err := validateHexKeyAgainstDB(cand, dbPath); err == nil {
			return key, normHex, nil
		}
	}
	return nil, "", ErrKeyNotFound
}

func parseEnvKeyMap(raw string) map[string]string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	out := make(map[string]string)
	if strings.HasPrefix(s, "{") {
		_ = json.Unmarshal([]byte(s), &out)
		return out
	}
	for _, pair := range strings.Split(s, ";") {
		kv := strings.SplitN(strings.TrimSpace(pair), "=", 2)
		if len(kv) == 2 {
			k := strings.TrimSpace(kv[0])
			v := strings.TrimSpace(kv[1])
			if k != "" && v != "" {
				out[k] = v
			}
		}
	}
	return out
}

func validateHexKeyAgainstDB(keyHex, dbPath string) ([]byte, string, error) {
	clean := strings.TrimSpace(keyHex)
	key, err := hex.DecodeString(clean)
	if err != nil || len(key) != SQLCipherKeySize {
		return nil, "", errors.New("归档数据库密钥必须为 64 位有效十六进制字符串")
	}
	if dbPath != "" {
		ok, err := VerifyPassphrase(dbPath, key)
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return nil, "", ErrKeyNotFound
		}
	}
	return key, strings.ToUpper(clean), nil
}

// ChainKeyProvider 按优先级依次尝试多个 KeyProvider，并内置本地负缓存避免反复重复查询无密钥历史目录。
type ChainKeyProvider struct {
	Providers       []KeyProvider
	NegativeTTL     time.Duration
	now             func() time.Time
	mu              sync.Mutex
	negativeCacheAt map[string]time.Time
}

// NewChainKeyProvider 创建链式密钥提供者（默认负缓存 10 分钟）。
func NewChainKeyProvider(providers ...KeyProvider) *ChainKeyProvider {
	return &ChainKeyProvider{
		Providers:       providers,
		NegativeTTL:     10 * time.Minute,
		now:             time.Now,
		negativeCacheAt: make(map[string]time.Time),
	}
}

func (c *ChainKeyProvider) Name() string { return "chain" }

func (c *ChainKeyProvider) GetKey(ctx context.Context, accountDir, dbPath string) ([]byte, string, error) {
	nowFn := c.now
	if nowFn == nil {
		nowFn = time.Now
	}
	if c.NegativeTTL > 0 {
		c.mu.Lock()
		if ts, ok := c.negativeCacheAt[accountDir]; ok && nowFn().Sub(ts) < c.NegativeTTL {
			c.mu.Unlock()
			return nil, "", ErrKeyNotFound
		}
		c.mu.Unlock()
	}

	for _, p := range c.Providers {
		if p == nil {
			continue
		}
		key, keyHex, err := p.GetKey(ctx, accountDir, dbPath)
		if err == nil && len(key) == SQLCipherKeySize {
			c.mu.Lock()
			delete(c.negativeCacheAt, accountDir)
			c.mu.Unlock()
			return key, keyHex, nil
		}
	}

	if c.NegativeTTL > 0 {
		c.mu.Lock()
		if c.negativeCacheAt == nil {
			c.negativeCacheAt = make(map[string]time.Time)
		}
		c.negativeCacheAt[accountDir] = nowFn()
		c.mu.Unlock()
	}
	return nil, "", ErrKeyNotFound
}

// StripAccountDirSuffix 剥离微信 4.x 账号目录名末尾的随机哈希后缀（如 wxid_abc_1234 -> wxid_abc）。
func StripAccountDirSuffix(accountDir string) string {
	idx := strings.LastIndex(accountDir, "_")
	if idx <= 0 {
		return accountDir
	}
	return accountDir[:idx]
}

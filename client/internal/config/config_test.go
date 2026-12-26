package config

import (
	"path/filepath"
	"testing"
)

func TestPasswordDefaultAndPBKDF2Update(t *testing.T) {
	cfg := DefaultConfig()
	if !cfg.IsUsingDefaultPassword() {
		t.Fatal("新配置应处于默认口令状态")
	}
	if !cfg.VerifyPassword("admin123") {
		t.Fatal("默认口令回退应匹配 admin123")
	}
	if cfg.VerifyPassword("wrong-pass") {
		t.Fatal("错误口令不应通过校验")
	}

	if err := cfg.SetPassword("CorpOps#2026"); err != nil {
		t.Fatalf("设置 PBKDF2 口令失败: %v", err)
	}
	if cfg.IsUsingDefaultPassword() {
		t.Fatal("修改口令后不应仍为默认口令状态")
	}
	if cfg.VerifyPassword("admin123") {
		t.Fatal("修改口令后旧默认口令不应再有效")
	}
	if !cfg.VerifyPassword("CorpOps#2026") {
		t.Fatal("新 PBKDF2-SHA256 口令验证失败")
	}
	if err := cfg.SetPassword("   "); err == nil {
		t.Fatal("空白新口令应被拒绝")
	}
}

func TestMergeBuildDefaultsPreservesLocalConfigOnGenericOTA(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.json")

	// 1. 首次使用带编译期地址的安装包初始化配置
	st1, err := OpenStore(path, BuildDefaults{
		DefaultServerURL:       "https://corp.pcmanager.local/",
		DefaultEnrollmentToken: "TOK-INIT",
		OtaPublicKey:           "PUBKEY-1",
	})
	if err != nil {
		t.Fatalf("OpenStore 失败: %v", err)
	}
	_, err = st1.Update(func(c *AgentConfig) error {
		c.DeviceID = "42"
		c.DeviceSecret = "pcm_secret_xyz"
		c.MarkServerVerified()
		return nil
	})
	if err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	// 2. 模拟升级通用空地址 OTA 包：绝不覆盖本地 ServerURL / DeviceID / DeviceSecret
	st2, err := OpenStore(path, BuildDefaults{
		DefaultServerURL:       "",
		DefaultEnrollmentToken: "",
		OtaPublicKey:           "",
	})
	if err != nil {
		t.Fatalf("二次加载配置失败: %v", err)
	}
	got := st2.Get()
	if got.ServerURL != "https://corp.pcmanager.local" {
		t.Fatalf("通用包升级丢失了本机 ServerURL: %q", got.ServerURL)
	}
	if got.DeviceID != "42" || got.DeviceSecret != "pcm_secret_xyz" {
		t.Fatalf("通用包升级丢失了本机设备凭据: id=%q secret=%q", got.DeviceID, got.DeviceSecret)
	}
	if got.OtaPublicKey != "PUBKEY-1" {
		t.Fatalf("通用包升级丢失了 OtaPublicKey: %q", got.OtaPublicKey)
	}
}

func TestServerSwitchFiveFailureAutoRollback(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ServerURL = "https://old.example.com"
	cfg.DeviceID = "101"
	cfg.DeviceSecret = "secret_old"
	cfg.MarkServerVerified()

	if err := cfg.BeginServerSwitch("https://new-unreachable.example.com/", "NEW-TOK"); err != nil {
		t.Fatalf("BeginServerSwitch 失败: %v", err)
	}
	if cfg.ServerURL != "https://new-unreachable.example.com" {
		t.Fatalf("未切换到新服地址: %q", cfg.ServerURL)
	}
	if cfg.DeviceID != "" || cfg.DeviceSecret != "" {
		t.Fatal("切换到全新服务器后应清空旧服设备凭据以便重新注册")
	}

	// 前 4 次失败停留在新服务器重试
	for i := 1; i < MaxServerHandshakeFailures; i++ {
		rolled, _ := cfg.RecordHandshakeFailure()
		if rolled {
			t.Fatalf("第 %d 次失败不应提前触发回退", i)
		}
		if cfg.PendingHandshakeFailures != i {
			t.Fatalf("期望失败计数 %d，实际 %d", i, cfg.PendingHandshakeFailures)
		}
	}

	// 第 5 次连败必须自动回退原已验证服务器与原设备密钥
	rolled, restored := cfg.RecordHandshakeFailure()
	if !rolled || restored != "https://old.example.com" {
		t.Fatalf("第 5 次连败未回退原服: rolled=%v restored=%q", rolled, restored)
	}
	if cfg.ServerURL != "https://old.example.com" || cfg.DeviceID != "101" || cfg.DeviceSecret != "secret_old" {
		t.Fatalf("回退后的服务器或凭据不正确: %+v", cfg)
	}
	if cfg.PendingServerURL != "" || cfg.PendingHandshakeFailures != 0 {
		t.Fatalf("回退后未清空待验证状态: %+v", cfg)
	}
}

func TestBrandNameSanitizePriorityAndOTAPreservation(t *testing.T) {
	// 1. 控制字符清洗与 32 字符截断
	if got := SanitizeBrandName("  \t星辰\r\n桌面管家\x00  "); got != "星辰桌面管家" {
		t.Fatalf("控制字符清洗失败: %q", got)
	}
	longName := "一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三四五六"
	if got := SanitizeBrandName(longName); len([]rune(got)) != MaxBrandNameRunes {
		t.Fatalf("超长品牌名未截断至 %d 字符: got=%d (%q)", MaxBrandNameRunes, len([]rune(got)), got)
	}

	// 2. 优先级校验：AgentConfig.BrandName -> DefaultBrandName -> "PCManager"
	dir := t.TempDir()
	path := filepath.Join(dir, "agent.json")

	stDefault, err := OpenStore(path, BuildDefaults{})
	if err != nil {
		t.Fatal(err)
	}
	if got := stDefault.Get().EffectiveBrandName(); got != DefaultBrandNameFallback {
		t.Fatalf("默认回退名应为 PCManager，实际 %q", got)
	}

	stCompiled, err := OpenStore(path, BuildDefaults{DefaultBrandName: "华盾终端管家"})
	if err != nil {
		t.Fatal(err)
	}
	if got := stCompiled.Get().EffectiveBrandName(); got != "华盾终端管家" {
		t.Fatalf("编译期 DefaultBrandName 未生效，实际 %q", got)
	}

	// 服务端下发新品牌名持久化后应覆盖编译期默认值
	if _, err := stCompiled.Update(func(c *AgentConfig) error {
		c.BrandName = "云帆IT助手"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := stCompiled.Get().EffectiveBrandName(); got != "云帆IT助手" {
		t.Fatalf("持久化 BrandName 未覆盖编译期默认值: %q", got)
	}

	// 3. 升级通用 OTA 空地址/空品牌名包时，保留本机已持久化的 BrandName
	stOTA, err := OpenStore(path, BuildDefaults{DefaultBrandName: ""})
	if err != nil {
		t.Fatal(err)
	}
	if got := stOTA.Get().EffectiveBrandName(); got != "云帆IT助手" {
		t.Fatalf("通用包升级丢失了本地 BrandName: %q", got)
	}

	// 4. 服务端下发恢复默认 "PCManager" 时，应覆盖编译期自定义 DefaultBrandName
	stReset, err := OpenStore(path, BuildDefaults{DefaultBrandName: "旧企业名"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stReset.Update(func(c *AgentConfig) error {
		c.BrandName = DefaultBrandNameFallback
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := stReset.Get().EffectiveBrandName(); got != DefaultBrandNameFallback {
		t.Fatalf("下发恢复默认名未覆盖编译期默认名: %q", got)
	}
}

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

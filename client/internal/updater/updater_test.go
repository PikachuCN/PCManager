package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyArtifactSHA256AndEd25519(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("生成 Ed25519 密钥对失败: %v", err)
	}
	data := []byte("PCManager-Agent-Binary-Payload-v2.0.0")
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	sigRaw := ed25519.Sign(priv, data)
	sigB64 := base64.StdEncoding.EncodeToString(sigRaw)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	pubHex := hex.EncodeToString(pub)

	// 仅 SHA-256 校验（未配置公钥）
	if err := VerifyArtifact(data, shaHex, "", ""); err != nil {
		t.Fatalf("纯 SHA-256 校验失败: %v", err)
	}
	// SHA-256 不匹配必须拦截
	if err := VerifyArtifact(data, "0000000000000000000000000000000000000000000000000000000000000000", "", ""); err == nil {
		t.Fatal("SHA-256 不匹配应被拦截")
	}
	// Base64 公钥 + 签名通过
	if err := VerifyArtifact(data, shaHex, sigB64, pubB64); err != nil {
		t.Fatalf("Ed25519 Base64 验签失败: %v", err)
	}
	// Hex 公钥 + 摘要签名也通过
	sigDigest := ed25519.Sign(priv, sum[:])
	if err := VerifyArtifact(data, shaHex, hex.EncodeToString(sigDigest), pubHex); err != nil {
		t.Fatalf("Ed25519 Hex 验签失败: %v", err)
	}
	// 配置公钥但缺少签名必须拦截
	if err := VerifyArtifact(data, shaHex, "", pubB64); err == nil {
		t.Fatal("配置公钥后缺少签名应被拒绝")
	}
	// 篡改签名必须拦截
	badSig := append([]byte(nil), sigRaw...)
	badSig[0] ^= 0xFF
	if err := VerifyArtifact(data, shaHex, base64.StdEncoding.EncodeToString(badSig), pubB64); err == nil {
		t.Fatal("篡改签名应被拦截")
	}
}

func TestApplyAtomicUpdateSuccessAndRollbackOnHealthcheckFailure(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pcmanager-agent.exe")
	newBin := filepath.Join(dir, "downloaded-new.exe")

	originalBytes := []byte("ORIGINAL-STABLE-V1")
	newBytes := []byte("BROKEN-V2-BINARY")

	if err := os.WriteFile(target, originalBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newBin, newBytes, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. 模拟 --healthcheck 失败 -> 自动回滚恢复 .old.exe 并上报符合服务端 OtaStatusReport 契约的 ROLLED_BACK / status=3
	var reports []StatusReport
	err := ApplyAtomicUpdate(
		context.Background(),
		newBin,
		target,
		"v2.0.0",
		101,
		"cmd-ota-101",
		func(ctx context.Context, exePath string) error {
			// 验证自检时目标路径已经是新二进制
			got, _ := os.ReadFile(exePath)
			if string(got) != string(newBytes) {
				t.Fatalf("自检阶段目标文件应为新版本，实际: %q", string(got))
			}
			return errors.New("simulated crash on startup")
		},
		func(rep StatusReport) { reports = append(reports, rep) },
	)
	if err == nil {
		t.Fatal("自检失败时 ApplyAtomicUpdate 必须返回错误")
	}
	afterRollback, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("回滚后目标文件缺失: %v", err)
	}
	if string(afterRollback) != string(originalBytes) {
		t.Fatalf("回滚后文件内容未恢复原版: got=%q want=%q", string(afterRollback), string(originalBytes))
	}
	if len(reports) == 0 {
		t.Fatal("未上报任何 OTA 状态")
	}
	last := reports[len(reports)-1]
	if last.TaskID != 101 || last.CommandID != "cmd-ota-101" || last.Phase != PhaseRolledBack || last.Status != StatusFailed || !last.RolledBack || last.Error == "" {
		t.Fatalf("回滚状态不符合服务端 OtaStatusReport 契约: %+v", last)
	}
	// 验证 JSON 字节级契约可直接反序列化到服务端精确结构体
	rawRep, _ := json.Marshal(last)
	var serverView struct {
		TaskID    uint   `json:"taskId"`
		CommandID string `json:"commandId"`
		Phase     string `json:"phase"`
		Status    int    `json:"status"`
		Version   string `json:"version"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(rawRep, &serverView); err != nil || serverView.TaskID != 101 || serverView.Status != 3 || serverView.Phase != "ROLLED_BACK" {
		t.Fatalf("JSON 无法反序列化为服务端 OtaStatusReport: err=%v view=%+v raw=%s", err, serverView, string(rawRep))
	}

	// 2. 模拟 --healthcheck 通过 -> 原子替换成功，保留 .old.exe 备份，上报 INSTALLED / status=2
	goodBytes := []byte("HEALTHY-V2-BINARY")
	if err := os.WriteFile(newBin, goodBytes, 0o755); err != nil {
		t.Fatal(err)
	}
	reports = nil
	err = ApplyAtomicUpdate(
		context.Background(),
		newBin,
		target,
		"v2.0.1",
		202,
		"cmd-ota-202",
		func(ctx context.Context, exePath string) error { return nil },
		func(rep StatusReport) { reports = append(reports, rep) },
	)
	if err != nil {
		t.Fatalf("健康新版本原子升级失败: %v", err)
	}
	afterSuccess, _ := os.ReadFile(target)
	if string(afterSuccess) != string(goodBytes) {
		t.Fatalf("升级后目标文件不是新版本: %q", string(afterSuccess))
	}
	backupData, err := os.ReadFile(target + ".old.exe")
	if err != nil || string(backupData) != string(originalBytes) {
		t.Fatalf(".old.exe 备份内容异常: err=%v data=%q", err, string(backupData))
	}
	okLast := reports[len(reports)-1]
	if okLast.TaskID != 202 || okLast.CommandID != "cmd-ota-202" || okLast.Phase != PhaseInstalled || okLast.Status != StatusSuccess {
		t.Fatalf("未上报 INSTALLED / status=2 状态: %+v", okLast)
	}
}

func TestCompareVersions(t *testing.T) {
	if CompareVersions("v1.2.0", "1.1.9") <= 0 {
		t.Fatal("v1.2.0 应大于 1.1.9")
	}
	if CompareVersions("1.0", "v1.0.0.0") != 0 {
		t.Fatal("1.0 应等于 v1.0.0.0")
	}
	if CompareVersions("0.9.9", "1.0.0") >= 0 {
		t.Fatal("0.9.9 应小于 1.0.0")
	}
}

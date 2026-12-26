package ops

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestBackupAnalyzeHardlinksRetentionAndNonDestructiveRestore(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src_docs")
	destRoot := filepath.Join(root, "usb_drive")
	restoreDir := filepath.Join(root, "restored_docs")

	if err := os.MkdirAll(filepath.Join(srcDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	firstFile := filepath.Join(srcDir, "sub", "report.bin")
	secondFile := filepath.Join(srcDir, "sub", "report_link.bin")
	if err := os.WriteFile(firstFile, make([]byte, 128), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(firstFile, secondFile); err != nil {
		t.Fatalf("创建测试硬链接失败: %v", err)
	}

	targets := []BackupTarget{{
		Key:         "Documents",
		DisplayName: "我的文档",
		SourcePath:  srcDir,
		Exists:      true,
	}}

	// 1. 预估分析：Windows 下可精准识别硬链接展开体积
	analysis := AnalyzeTargets(context.Background(), targets, nil)
	if analysis.TotalLogicalBytes != 256 {
		t.Fatalf("逻辑总字节数应为 256，实际 %d", analysis.TotalLogicalBytes)
	}
	if runtime.GOOS == "windows" {
		if analysis.HardlinkedFiles != 2 || analysis.UniqueBytes != 128 || analysis.SharedBytes != 128 {
			t.Fatalf("硬链接物理体积分析异常: %+v", analysis)
		}
	}

	// 2. 完整自包含复制备份 + Retention=1 旧份清理
	oldDir := filepath.Join(destRoot, BackupFolderName, sanitizeFileName(hostnameOrDefault())+"_20200101_000000")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	backupDir, manifest, err := BackupTargets(context.Background(), targets, destRoot, 1, nil)
	if err != nil {
		t.Fatalf("BackupTargets 失败: %v", err)
	}
	if manifest.LogicalBytes != 256 || len(manifest.Items) != 1 {
		t.Fatalf("manifest 摘要异常: %+v", manifest)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("Retention=1 应已清理旧备份目录 %s", oldDir)
	}

	// 3. 非破坏还原：不覆盖目标目录已存在文件
	if err := os.MkdirAll(filepath.Join(restoreDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	existingTarget := filepath.Join(restoreDir, "sub", "report.bin")
	if err := os.WriteFile(existingTarget, []byte("KEEP-ME"), 0o644); err != nil {
		t.Fatal(err)
	}
	err = RestoreBackup(
		context.Background(),
		backupDir,
		map[string]bool{"Documents": true},
		map[string]string{"Documents": restoreDir},
		false,
		nil,
	)
	if err != nil {
		t.Fatalf("非破坏还原失败: %v", err)
	}
	gotKeep, _ := os.ReadFile(existingTarget)
	if string(gotKeep) != "KEEP-ME" {
		t.Fatalf("非破坏还原误覆盖了已存在文件: %q", string(gotKeep))
	}
	if _, err := os.Stat(filepath.Join(restoreDir, "sub", "report_link.bin")); err != nil {
		t.Fatalf("非破坏还原未补齐缺失文件: %v", err)
	}
}

func hostnameOrDefault() string {
	h, _ := os.Hostname()
	if h == "" {
		return "PC"
	}
	return h
}

func TestMigrationValidateAndCopyVerify(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "Desktop")
	destBase := filepath.Join(root, "D_Drive")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 禁止原地迁移与迁入自身子目录
	if err := ValidateMigrationPaths(src, src); err == nil {
		t.Fatal("原地迁移应被拦截")
	}
	if err := ValidateMigrationPaths(src, filepath.Join(src, "child")); err == nil {
		t.Fatal("迁移到源目录内部应被拦截")
	}

	configUpdated := false
	newPath, err := MigrateTarget(
		context.Background(),
		MigrationTarget{
			Key:         "Desktop",
			DisplayName: "桌面",
			CurrentPath: src,
			FolderName:  "Desktop",
			Kind:        MigrateDesktop,
			Exists:      true,
		},
		destBase,
		true,
		func(_ MigrationTarget, _, _ string) error {
			configUpdated = true
			return nil
		},
		nil,
	)
	if err != nil {
		t.Fatalf("MigrateTarget 失败: %v", err)
	}
	if !configUpdated {
		t.Fatal("未调用配置更新回调")
	}
	got, err := os.ReadFile(filepath.Join(newPath, "note.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("迁移目标文件校验失败: err=%v content=%q", err, string(got))
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatal("deleteSource=true 应在校验与配置更新成功后删除源目录")
	}
}

func TestActivationElevationGuardAndPingTracker(t *testing.T) {
	if act, err := DecideElevationAction(false, false); err != nil || act != ElevationRequest {
		t.Fatalf("非管理员首次调用应请求一次提权: act=%v err=%v", act, err)
	}
	if act, err := DecideElevationAction(false, true); err != nil || act != ElevationExecute {
		t.Fatalf("管理员应直接执行: act=%v err=%v", act, err)
	}
	if _, err := DecideElevationAction(true, false); err == nil {
		t.Fatal("已尝试提权仍非管理员应报错阻止 UAC 循环")
	}
	if LicenseStatusLabel(1) != "已激活" {
		t.Fatalf("LicenseStatusLabel(1) 异常: %s", LicenseStatusLabel(1))
	}

	tr := NewPingTracker("127.0.0.1", 10)
	tr.Record(true, 10, "")
	tr.Record(true, 20, "")
	tr.Record(false, 0, "timeout")
	tr.Record(true, 30, "")
	st := tr.Stats()
	if st.Sent != 4 || st.Received != 3 || st.LossPercent != 25 || st.MinMs != 10 || st.MaxMs != 30 || st.AvgMs != 20 || st.JitterMs != 10 {
		t.Fatalf("PingTracker 统计异常: %+v", st)
	}

	if runtime.GOOS == "windows" {
		rtt, ip, err := PingICMP("127.0.0.1", time.Second)
		if err != nil || ip != "127.0.0.1" || rtt <= 0 {
			t.Fatalf("Win32 iphlpapi 免提权 Ping 127.0.0.1 失败: rtt=%v ip=%q err=%v", rtt, ip, err)
		}
	}
}

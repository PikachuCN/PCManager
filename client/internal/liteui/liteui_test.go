package liteui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/pcmanager/pcmanager-agent/internal/ops"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
	"github.com/pcmanager/pcmanager-agent/internal/wechat"
)

type fakeBackend struct {
	mu           sync.Mutex
	status       StatusSnapshot
	theme        string
	password     string
	syncCalls    int
	updateCalls  int
	minCalls     int
	savedServer  string
	savedToken   string
	pingSeq      int
	backupCalled bool
	logs         []string
}

func newFakeBackend(portable bool) *fakeBackend {
	return &fakeBackend{
		theme:    "dark",
		password: "admin123",
		status: StatusSnapshot{
			PortableMode:    portable,
			ServiceRunning:  !portable,
			Online:          true,
			Hostname:        "OFFICE-PC-01",
			HardwareUUID:    "aaaaaaaa-bbbb-5ccc-8ddd-eeeeeeeeeeee",
			MCMSAssetCode:   "ZC-2026001",
			GroupName:       "研发中心",
			ServerURL:       "https://pc.example.com",
			EnrollmentToken: "TOK-1",
			RTTMs:           12,
			PublicIP:        "203.0.113.10",
			Version:         "v1.0.0",
			DefaultPassword: true,
			KMSServer:       "kms.03k.org",
			Metrics: sysinfo.Metrics{
				CPUPercent:    24.5,
				MemoryPercent: 52.0,
				MemoryUsedGB:  8.3,
				MemoryTotalGB: 16.0,
				DiskCPercent:  61.0,
				DiskCFreeGB:   180.0,
				DiskCTotalGB:  465.0,
				LocalIP:       "192.168.10.25",
			},
			WeChat: wechat.ArchiveSummary{
				DetectedInstalls: []wechat.Install{{Key: "WeChat4", DisplayName: "微信 4.x", Version: 4}},
				SyncedAccounts:   1,
				SyncedContacts:   128,
				LastSyncAt:       "10:15:00",
			},
		},
		logs: []string{"[10:15:00] [INFO] [tunnel] PC-Tunnel Smux v2 已上线"},
	}
}

func (f *fakeBackend) GetStatus() StatusSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status
}
func (f *fakeBackend) GetTheme() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.theme
}
func (f *fakeBackend) SetTheme(theme string) error {
	f.mu.Lock()
	f.theme = NormalizeTheme(theme)
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) SyncNow(context.Context) (string, error) {
	f.mu.Lock()
	f.syncCalls++
	f.mu.Unlock()
	return "心跳已同步", nil
}
func (f *fakeBackend) CheckUpdate(context.Context) (string, error) {
	f.mu.Lock()
	f.updateCalls++
	f.mu.Unlock()
	return "已是最新版本", nil
}
func (f *fakeBackend) MinimizeToTray() {
	f.mu.Lock()
	f.minCalls++
	f.mu.Unlock()
}
func (f *fakeBackend) VerifyAdminPassword(pwd string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return pwd == f.password
}
func (f *fakeBackend) ChangeAdminPassword(oldPwd, newPwd string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if oldPwd != f.password {
		return context.Canceled
	}
	f.password = newPwd
	f.status.DefaultPassword = false
	return nil
}
func (f *fakeBackend) ListBackupTargets() []ops.BackupTarget {
	return []ops.BackupTarget{{Key: "Desktop", DisplayName: "桌面", SourcePath: `C:\Users\demo\Desktop`, Exists: true}}
}
func (f *fakeBackend) ScanDrives() []ops.DriveCandidate {
	return []ops.DriveCandidate{{Root: `D:\`, DriveType: "固定盘", FreeBytes: 500 << 30, TotalBytes: 1000 << 30}}
}
func (f *fakeBackend) AnalyzeBackupTargets(context.Context, []ops.BackupTarget) ops.AnalysisResult {
	return ops.AnalysisResult{TotalLogicalBytes: 10 << 20, UniqueBytes: 8 << 20, SharedBytes: 2 << 20, HardlinkedFiles: 4}
}
func (f *fakeBackend) RunBackup(context.Context, []ops.BackupTarget, string) (string, error) {
	f.mu.Lock()
	f.backupCalled = true
	f.mu.Unlock()
	return `D:\PCManager_Backup\PC_20260101`, nil
}
func (f *fakeBackend) ListExistingBackups(string) []ops.ExistingBackup { return nil }
func (f *fakeBackend) RunRestore(context.Context, string, bool) error  { return nil }
func (f *fakeBackend) ListMigrationTargets() []ops.MigrationTarget {
	return []ops.MigrationTarget{{Key: "Desktop", DisplayName: "桌面", CurrentPath: `C:\Users\demo\Desktop`, FolderName: "Desktop", Exists: true}}
}
func (f *fakeBackend) RunMigration(context.Context, ops.MigrationTarget, string, bool) (string, error) {
	return `D:\Desktop`, nil
}
func (f *fakeBackend) QueryActivationStatus(context.Context) (*ops.ActivationStatus, error) {
	return &ops.ActivationStatus{Found: true, Activated: true, LicenseStatus: 1, LicenseStatusText: "已激活", OSCaption: "Windows 11 Pro"}, nil
}
func (f *fakeBackend) RunKMSActivation(context.Context, string) (string, error) {
	return "产品已成功激活", nil
}
func (f *fakeBackend) PingHostOnce(string) (float64, string, error) {
	f.mu.Lock()
	f.pingSeq++
	v := float64(10 + f.pingSeq*2)
	f.mu.Unlock()
	return v, "223.5.5.5", nil
}
func (f *fakeBackend) SaveServerConfig(u, tok string) error {
	f.mu.Lock()
	f.savedServer = u
	f.savedToken = tok
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) TestServerConnectivity(context.Context, string) (int64, error) { return 9, nil }
func (f *fakeBackend) RecentLogs(int) []string                                       { return f.logs }

func newSyncController(fb *fakeBackend) *Controller {
	c := NewController(fb)
	c.dispatch = func(fn func()) { fn() }
	return c
}

func TestHeadlessLiteUIHomeToolboxPasswordAndCacheRelease(t *testing.T) {
	fb := newFakeBackend(false) // 安装态（工具箱受口令保护）
	ctrl := newSyncController(fb)
	ctrl.BindWindow(func() {})

	tt := ui.NewTester(ctrl.view, 520, 620)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 10})
	tt.SetDark(true)
	tt.Frame()

	// 1. 主屏快捷操作：立即同步 / 检查更新 / 切换深浅主题
	if err := tt.Click("立即同步"); err != nil {
		t.Fatalf("点击立即同步失败: %v", err)
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("点击检查更新失败: %v", err)
	}
	if err := tt.Click("切换深浅主题"); err != nil {
		t.Fatalf("切换主题失败: %v", err)
	}
	if fb.syncCalls != 1 || fb.updateCalls != 1 || fb.GetTheme() != "light" {
		t.Fatalf("主屏动作未生效: sync=%d upd=%d theme=%s", fb.syncCalls, fb.updateCalls, fb.GetTheme())
	}

	// 2. 进入 IT 运维工具箱 -> 安装态下先展示口令门禁
	if err := tt.Click("IT 运维工具箱"); err != nil {
		t.Fatalf("进入工具箱失败: %v", err)
	}
	tt.Frame()
	if ctrl.snapshot().toolboxUnlocked {
		t.Fatal("安装态未验证口令不应解锁工具箱")
	}

	// 错误口令被拒绝
	ctrl.passwordInput = "wrong"
	if err := tt.Click("解锁工具箱"); err != nil {
		t.Fatalf("点击解锁失败: %v", err)
	}
	if ctrl.snapshot().toolboxUnlocked {
		t.Fatal("错误口令不应解锁")
	}

	// 正确默认口令解锁并依次渲染全部 5 个工具标签页（含原生 GPU 折线图）
	ctrl.passwordInput = "admin123"
	if err := tt.Click("解锁工具箱"); err != nil {
		t.Fatalf("正确口令解锁失败: %v", err)
	}
	if !ctrl.snapshot().toolboxUnlocked {
		t.Fatal("正确口令后工具箱应已解锁")
	}

	tt.Frame()
	if err := tt.Click("空间预估"); err != nil {
		t.Fatalf("点击空间预估失败: %v", err)
	}
	if ctrl.snapshot().backupAnalysis == nil || ctrl.snapshot().backupAnalysis.HardlinkedFiles != 4 {
		t.Fatalf("空间预估结果缺失: %+v", ctrl.snapshot().backupAnalysis)
	}

	for _, tabLabel := range []string{"工具标签-目录迁移", "工具标签-系统激活", "工具标签-网络诊断", "工具标签-服务器配置"} {
		if err := tt.Click(tabLabel); err != nil {
			t.Fatalf("切换标签 %s 失败: %v", tabLabel, err)
		}
		tt.Frame()
	}

	// 填充几组 Ping 样本验证 GPU 折线图无头渲染不 panic
	ctrl.SelectTab(TabNetDiag)
	ctrl.pingTracker.Record(true, 12.5, "")
	ctrl.pingTracker.Record(false, 0, "timeout")
	ctrl.pingTracker.Record(true, 18.2, "")
	tt.Frame()
	if img := tt.Image(); img == nil || img.Bounds().Dx() != 520 || img.Bounds().Dy() != 620 {
		t.Fatalf("无头渲染图像尺寸异常: %v", img)
	}

	// 3. 验证 ClearDetachedCache：窗口绑定态为安全 no-op；解绑后释放缓存并重新锁定安装态工具箱
	ctrl.ClearDetachedCache()
	if ctrl.snapshot().backupAnalysis == nil {
		t.Fatal("窗口仍绑定时 ClearDetachedCache 不应清空缓存")
	}

	ctrl.BindWindow(nil)
	ctrl.ClearDetachedCache()
	snap := ctrl.snapshot()
	if snap.backupAnalysis != nil || len(snap.backupTargets) != 0 || len(snap.logLines) != 0 {
		t.Fatalf("解绑后 ClearDetachedCache 未释放缓存切片: %+v", snap)
	}
	if snap.toolboxUnlocked {
		t.Fatal("安装态关闭窗口释放后应重新锁定工具箱口令保护")
	}
}

func TestZeroEmojiRedlineAcrossLiteUISources(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range string(raw) {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
				t.Fatalf("违反零 Emoji 红线：文件 %s 包含字符 U+%04X", f, r)
			}
		}
	}
}

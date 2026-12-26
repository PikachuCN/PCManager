package liteui

import (
	"context"
	"image/png"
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
	copyCalls    int
	installCalls int
	minCalls     int
	savedServer  string
	savedToken   string
	pingSeq      int
	backupCalled bool
	logs         []string
}

func newFakeBackend(serviceInstalled bool) *fakeBackend {
	return &fakeBackend{
		theme:    "dark",
		password: "admin123",
		status: StatusSnapshot{
			ServiceInstalled: serviceInstalled,
			ServiceRunning:   serviceInstalled,
			Online:           true,
			Hostname:         "OFFICE-PC-01",
			HardwareUUID:     "aaaaaaaa-bbbb-5ccc-8ddd-eeeeeeeeeeee",
			MCMSAssetCode:    "ZC-2026001",
			GroupName:        "研发中心",
			ServerURL:        "https://pc.example.com",
			EnrollmentToken:  "TOK-1",
			RTTMs:            12,
			PublicIP:         "203.0.113.10",
			Version:          "v1.0.0",
			DefaultPassword:  true,
			KMSServer:        "kms.03k.org",
			Profile: sysinfo.HardwareProfile{
				HardwareUUID:   "aaaaaaaa-bbbb-5ccc-8ddd-eeeeeeeeeeee",
				Hostname:       "OFFICE-PC-01",
				Username:       "alice",
				OSVersion:      "Windows 11 Pro 24H2 (Build 26100)",
				Arch:           "amd64",
				Manufacturer:   "DELL",
				ProductModel:   "OptiPlex 7010",
				BoardVendor:    "DELL",
				BoardModel:     "0ABC12",
				BIOSVersion:    "1.14.0",
				CPUModel:       "Intel Core i7-13700",
				CPUCores:       16,
				LogicalCPUs:    24,
				GPUModels:      []string{"Intel UHD Graphics 770"},
				TotalMemoryMB:  16384,
				NetworkAdapter: "Intel Ethernet I219-LM",
				LocalIP:        "192.168.10.25",
				MACAddress:     "AA:BB:CC:DD:EE:FF",
				SerialNumber:   "ST-7010-XYZ",
			},
			Metrics: sysinfo.Metrics{
				CPUPercent:    24.5,
				MemoryPercent: 52.0,
				MemoryUsedGB:  8.3,
				MemoryTotalGB: 16.0,
				DiskCPercent:  61.0,
				DiskCFreeGB:   180.0,
				DiskCTotalGB:  465.0,
				UptimeSeconds: 185400,
				LocalIP:       "192.168.10.25",
				Disks: []sysinfo.DiskVolume{
					{Drive: `C:\`, Label: "系统", FileSystem: "NTFS", TotalGB: 465.0, FreeGB: 180.0, UsedGB: 285.0, UsedPercent: 61.3},
					{Drive: `D:\`, Label: "工作资料", FileSystem: "NTFS", TotalGB: 1000.0, FreeGB: 140.0, UsedGB: 860.0, UsedPercent: 86.0},
				},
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
func (f *fakeBackend) CopyDiagnosticSummary() error {
	f.mu.Lock()
	f.copyCalls++
	f.mu.Unlock()
	return nil
}
func (f *fakeBackend) InstallBackgroundService(context.Context) error {
	f.mu.Lock()
	f.installCalls++
	f.status.ServiceInstalled = true
	f.status.ServiceRunning = true
	f.mu.Unlock()
	return nil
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

func TestHeadlessWidescreenHomeToolboxPasswordAndCacheRelease(t *testing.T) {
	fb := newFakeBackend(true) // 服务守护态（点击 IT 工具需验证口令）
	ctrl := newSyncController(fb)
	ctrl.BindWindow(func() {})

	tt := ui.NewTester(ctrl.view, 950, 550)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 12})
	tt.SetDark(true)
	tt.Frame()
	maybeSavePreview(t, tt, "home_dark_service.png")

	// 1. 宽屏首页快捷操作：一键复制配置单 / 立即同步 / 检查更新 / 切换深浅主题
	if err := tt.Click("一键复制配置单"); err != nil {
		t.Fatalf("点击一键复制配置单失败: %v", err)
	}
	if err := tt.Click("立即同步"); err != nil {
		t.Fatalf("点击立即同步失败: %v", err)
	}
	if err := tt.Click("检查更新"); err != nil {
		t.Fatalf("点击检查更新失败: %v", err)
	}
	if err := tt.Click("切换深浅主题"); err != nil {
		t.Fatalf("切换主题失败: %v", err)
	}
	tt.SetDark(false)
	tt.Frame()
	maybeSavePreview(t, tt, "home_light_service.png")
	tt.SetDark(true)
	if fb.copyCalls != 1 || fb.syncCalls != 1 || fb.updateCalls != 1 || fb.GetTheme() != "light" {
		t.Fatalf("主屏动作未生效: copy=%d sync=%d upd=%d theme=%s", fb.copyCalls, fb.syncCalls, fb.updateCalls, fb.GetTheme())
	}

	// 2. 点击左侧导航进入「备份与还原」-> 服务守护态下先展示口令门禁
	if err := tt.Click("导航-备份与还原"); err != nil {
		t.Fatalf("点击侧边栏导航失败: %v", err)
	}
	tt.Frame()
	if ctrl.snapshot().toolboxUnlocked {
		t.Fatal("服务守护态未验证口令不应解锁工具区")
	}

	// 错误口令被拒绝
	ctrl.passwordInput = "wrong"
	if err := tt.Click("解锁工具箱"); err != nil {
		t.Fatalf("点击解锁失败: %v", err)
	}
	if ctrl.snapshot().toolboxUnlocked {
		t.Fatal("错误口令不应解锁")
	}

	// 正确口令解锁并依次验证全部 5 项工具与原生 GPU 折线图
	ctrl.passwordInput = "admin123"
	if err := tt.Click("解锁工具箱"); err != nil {
		t.Fatalf("正确口令解锁失败: %v", err)
	}
	if !ctrl.snapshot().toolboxUnlocked {
		t.Fatal("正确口令后工具区应已解锁")
	}

	tt.Frame()
	if err := tt.Click("空间预估"); err != nil {
		t.Fatalf("点击空间预估失败: %v", err)
	}
	if ctrl.snapshot().backupAnalysis == nil || ctrl.snapshot().backupAnalysis.HardlinkedFiles != 4 {
		t.Fatalf("空间预估结果缺失: %+v", ctrl.snapshot().backupAnalysis)
	}

	for _, navLabel := range []string{"导航-目录迁移", "导航-系统激活", "导航-网络诊断", "导航-服务器配置"} {
		if err := tt.Click(navLabel); err != nil {
			t.Fatalf("切换左侧导航 %s 失败: %v", navLabel, err)
		}
		tt.Frame()
	}

	// 验证宽幅网络诊断 GPU 折线图无头渲染正常
	ctrl.SelectNav(NavNetDiag)
	ctrl.pingTracker.Record(true, 11.4, "")
	ctrl.pingTracker.Record(true, 14.8, "")
	ctrl.pingTracker.Record(true, 12.5, "")
	ctrl.pingTracker.Record(false, 0, "timeout")
	ctrl.pingTracker.Record(true, 18.2, "")
	ctrl.pingTracker.Record(true, 13.6, "")
	tt.Frame()
	maybeSavePreview(t, tt, "netdiag_light.png")
	if img := tt.Image(); img == nil || img.Bounds().Dx() != 950 || img.Bounds().Dy() != 550 {
		t.Fatalf("950x550 无头渲染图像尺寸异常: %v", img)
	}

	// 3. 验证 ClearDetachedCache：窗口绑定态 no-op；解绑后释放缓存并重新锁定服务守护态工具区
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
		t.Fatal("服务守护态关闭窗口释放后应重新锁定工具口令保护")
	}
}

func TestUninstalledModeOneClickServiceInstall(t *testing.T) {
	fb := newFakeBackend(false) // 未安装服务态
	ctrl := newSyncController(fb)
	ctrl.BindWindow(func() {})

	tt := ui.NewTester(ctrl.view, 950, 550)
	tt.SetTitleBar(ui.TitleBar{Height: 38, Right: 12})
	tt.Frame()

	// 未安装服务态下 IT 工具直接可用，同时侧边栏底部显示「一键安装后台服务」
	maybeSavePreview(t, tt, "home_dark_uninstalled.png")
	if !ctrl.snapshot().toolboxUnlocked {
		t.Fatal("未安装服务态下工具区应免锁直接可用")
	}
	if err := tt.Click("一键安装后台服务"); err != nil {
		t.Fatalf("点击一键安装后台服务失败: %v", err)
	}
	if fb.installCalls != 1 {
		t.Fatalf("未触发 InstallBackgroundService: calls=%d", fb.installCalls)
	}
	if !ctrl.snapshot().status.ServiceInstalled {
		t.Fatal("安装后台服务后状态应实时刷新为 ServiceInstalled=true")
	}

	// 动态品牌名热切换后，LiteUI 快照与无头渲染同步更新不 panic
	fb.mu.Lock()
	fb.status.BrandName = "智维运维终端"
	fb.mu.Unlock()
	ctrl.RefreshSync()
	if got := EffectiveBrandName(ctrl.snapshot().status.BrandName); got != "智维运维终端" {
		t.Fatalf("LiteUI 未同步动态品牌名: %q", got)
	}
	tt.Frame()
	if img := tt.Image(); img == nil || img.Bounds().Dx() != 950 || img.Bounds().Dy() != 550 {
		t.Fatalf("动态品牌名热渲染尺寸异常: %v", img)
	}
}

func TestZeroEmojiAndZeroPortableWordingAcrossLiteUISources(t *testing.T) {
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
		text := string(raw)
		for _, r := range text {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
				t.Fatalf("违反零 Emoji 红线：文件 %s 包含字符 U+%04X", f, r)
			}
		}
		if strings.Contains(text, "便携") {
			t.Fatalf("违反去除便携模式文案要求：文件 %s 仍包含“便携”字样", f)
		}
	}
}

func maybeSavePreview(t *testing.T, tt *ui.Tester, filename string) {
	t.Helper()
	dir := strings.TrimSpace(os.Getenv("PCM_DUMP_SCREENSHOT_DIR"))
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建预览目录失败: %v", err)
	}
	f, err := os.Create(filepath.Join(dir, filename))
	if err != nil {
		t.Fatalf("创建预览文件失败: %v", err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("编码预览 PNG 失败: %v", err)
	}
}

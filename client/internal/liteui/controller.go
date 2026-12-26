package liteui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/pcmanager/pcmanager-agent/internal/ops"
)

const defaultToastDuration = 3000 * time.Millisecond

type viewSnapshot struct {
	status          StatusSnapshot
	theme           string
	activeNav       NavSection
	toolboxUnlocked bool
	busyAction      string

	toastText  string
	toastTone  ToastTone
	toastUntil time.Time

	backupTargets    []ops.BackupTarget
	selectedBackups  map[string]bool
	drives           []ops.DriveCandidate
	backupAnalysis   *ops.AnalysisResult
	existingBackups  []ops.ExistingBackup
	migrationTargets []ops.MigrationTarget
	activationStatus *ops.ActivationStatus
	activationLog    string
	netTab           NetDiagTab
	netTopology      *ops.NetworkTopology
	linkCheck        *ops.LinkCheckResult
	tcpProbe         *ops.TCPProbeResult
	pingStats        ops.PingStats
	pingRunning      bool
	speedMode        string
	speedRunning     bool
	speedStage       string
	speedLiveMbps    float64
	speedSamples     []float64
	speedResult      *ops.SpeedTestResult
	logLines         []string
	connectivityMsg  string
}

// Controller 驱动 PCManager 950x550 原生 GPU 宽屏双栏窗口的状态快照、后台异步任务分发与关闭内存释放。
type Controller struct {
	backend  Backend
	now      func() time.Time
	dispatch func(func())

	mu              sync.RWMutex
	invalidateFn    func()
	status          StatusSnapshot
	theme           string
	activeNav       NavSection
	lastToolNav     NavSection
	toolboxUnlocked bool
	busyAction      string

	toastText  string
	toastTone  ToastTone
	toastUntil time.Time

	// 工具箱按需缓存切片（窗口关闭后由 ClearDetachedCache 一键释放）
	backupTargets    []ops.BackupTarget
	selectedBackups  map[string]bool
	drives           []ops.DriveCandidate
	backupAnalysis   *ops.AnalysisResult
	existingBackups  []ops.ExistingBackup
	migrationTargets []ops.MigrationTarget
	activationStatus *ops.ActivationStatus
	activationLog    string
	netTab           NetDiagTab
	netTopology      *ops.NetworkTopology
	linkCheck        *ops.LinkCheckResult
	tcpProbe         *ops.TCPProbeResult
	pingTracker      *ops.PingTracker
	pingRunning      bool
	pingCancel       context.CancelFunc
	speedMode        string
	speedRunning     bool
	speedCancel      context.CancelFunc
	speedStage       string
	speedLiveMbps    float64
	speedSamples     []float64
	speedResult      *ops.SpeedTestResult
	logLines         []string
	connectivityMsg  string

	// 仅在 UI 线程读写的瞬态输入缓冲（关闭窗口即清空）
	passwordInput    string
	oldPasswordInput string
	newPasswordInput string
	backupDestInput  string
	migrateDestInput string
	migrateDelSource bool
	kmsServerInput   string
	pingHostInput    string
	tcpTargetInput   string
	serverURLInput   string
	enrollTokenInput string
	inputsSeeded     bool
}

// NewController 构造 LiteUI 控制器。
func NewController(backend Backend) *Controller {
	c := &Controller{
		backend:         backend,
		now:             time.Now,
		dispatch:        func(fn func()) { go fn() },
		theme:           "dark",
		activeNav:       NavHome,
		lastToolNav:     NavBackup,
		netTab:          NetTabLinkCheck,
		speedMode:       ops.SpeedModeInternet,
		selectedBackups: make(map[string]bool),
		pingTracker:     ops.NewPingTracker("223.5.5.5", 60),
		pingHostInput:   "223.5.5.5",
		kmsServerInput:  ops.DefaultKMSServer,
	}
	c.RefreshSync()
	return c
}

// Content 返回可供 mygo.NewWindow 直接挂载的原生 GPU 内容（零 WebView2）。
func (c *Controller) Content() mygo.Content {
	return ui.View(c.view)
}

// BindWindow 绑定或解绑原生窗口重绘函数。传入 nil 时停止后台测速/连续 Ping 并清空瞬态输入。
func (c *Controller) BindWindow(invalidate func()) {
	c.mu.Lock()
	c.invalidateFn = invalidate
	cancelPing := c.pingCancel
	cancelSpeed := c.speedCancel
	if invalidate == nil {
		c.pingCancel = nil
		c.pingRunning = false
		c.speedCancel = nil
		c.speedRunning = false
	}
	c.mu.Unlock()

	if invalidate == nil {
		if cancelPing != nil {
			cancelPing()
		}
		if cancelSpeed != nil {
			cancelSpeed()
		}
		c.passwordInput = ""
		c.oldPasswordInput = ""
		c.newPasswordInput = ""
		return
	}
	c.RefreshAsync()
}

// HasBoundWindow 报告当前是否已挂载活跃原生 GPU 窗口。
func (c *Controller) HasBoundWindow() bool {
	c.mu.RLock()
	ok := c.invalidateFn != nil
	c.mu.RUnlock()
	return ok
}

// ClearDetachedCache 在窗口关闭进入托盘常驻后释放全部大体积缓存切片以压低常驻内存。
// 当窗口仍处于绑定状态时安全地作为 no-op 返回。
func (c *Controller) ClearDetachedCache() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.invalidateFn != nil {
		c.mu.Unlock()
		return
	}
	c.backupTargets = nil
	c.drives = nil
	c.backupAnalysis = nil
	c.existingBackups = nil
	c.migrationTargets = nil
	c.activationStatus = nil
	c.activationLog = ""
	c.netTopology = nil
	c.linkCheck = nil
	c.tcpProbe = nil
	c.speedResult = nil
	c.speedSamples = nil
	c.speedStage = ""
	c.speedLiveMbps = 0
	c.logLines = nil
	c.connectivityMsg = ""
	c.toastText = ""
	if c.pingTracker != nil {
		c.pingTracker.Reset(c.pingHostInput, "")
	}
	// 服务守护态下关闭窗口自动重新锁定 IT 运维工具口令保护
	if c.status.ServiceInstalled {
		c.toolboxUnlocked = false
	}
	c.mu.Unlock()
}

// Invalidate 通知已挂载窗口进行一次合并重绘。
func (c *Controller) Invalidate() {
	c.mu.RLock()
	fn := c.invalidateFn
	c.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// RefreshSync 同步拉取运行状态、硬件画像、主题与工具箱输入初值。
func (c *Controller) RefreshSync() {
	if c.backend == nil {
		return
	}
	st := c.backend.GetStatus()
	theme := NormalizeTheme(c.backend.GetTheme())

	c.mu.Lock()
	c.status = st
	c.theme = theme
	if !st.ServiceInstalled {
		c.toolboxUnlocked = true
	}
	c.mu.Unlock()

	if !c.inputsSeeded {
		c.inputsSeeded = true
		c.serverURLInput = st.ServerURL
		c.enrollTokenInput = st.EnrollmentToken
		if st.BackupDest != "" {
			c.backupDestInput = st.BackupDest
		}
		if st.MigrationDest != "" {
			c.migrateDestInput = st.MigrationDest
		}
		if st.KMSServer != "" {
			c.kmsServerInput = st.KMSServer
		}
	}
	c.Invalidate()
}

// RefreshAsync 在后台协程刷新界面快照。
func (c *Controller) RefreshAsync() {
	c.runAsync(func() { c.RefreshSync() })
}

// OpenToolbox 从托盘菜单快速打开 IT 运维工具区（默认定位上次打开的工具或备份还原）。
func (c *Controller) OpenToolbox() {
	c.mu.RLock()
	target := c.lastToolNav
	c.mu.RUnlock()
	if !IsToolNav(target) {
		target = NavBackup
	}
	c.SelectNav(target)
}

// OpenHome 返回「本机概览与配置」首页。
func (c *Controller) OpenHome() {
	c.SelectNav(NavHome)
}

// SelectNav 切换左侧导航栏目标分区，并按需异步加载数据。
func (c *Controller) SelectNav(nav NavSection) {
	if nav != NavNetDiag {
		c.stopPing()
		c.stopSpeedTest()
	}
	c.mu.Lock()
	c.activeNav = nav
	if IsToolNav(nav) {
		c.lastToolNav = nav
	}
	if !c.status.ServiceInstalled {
		c.toolboxUnlocked = true
	}
	unlocked := c.toolboxUnlocked
	c.mu.Unlock()

	if IsToolNav(nav) && unlocked {
		c.loadNavDataAsync(nav)
	}
	c.Invalidate()
}

// SelectNetTab 切换「网络诊断」工作台内的三段式子视图（切走时自动停止后台连续 Ping 或测速流）。
func (c *Controller) SelectNetTab(tab NetDiagTab) {
	if tab != NetTabPing {
		c.stopPing()
	}
	if tab != NetTabSpeedTest {
		c.stopSpeedTest()
	}
	c.mu.Lock()
	c.netTab = tab
	needTopo := c.netTopology == nil
	c.mu.Unlock()
	if needTopo {
		c.loadNavDataAsync(NavNetDiag)
	}
	c.Invalidate()
}

// SelectSpeedMode 切换网速测试模式（"internet" 外网宽带 | "server" 内网服务端）。
func (c *Controller) SelectSpeedMode(mode string) {
	if mode != ops.SpeedModeServer {
		mode = ops.SpeedModeInternet
	}
	c.stopSpeedTest()
	c.mu.Lock()
	c.speedMode = mode
	c.speedStage = ""
	c.speedLiveMbps = 0
	c.speedSamples = nil
	c.speedResult = nil
	c.mu.Unlock()
	c.Invalidate()
}

// ShowToast 显示临时内联提示消息。
func (c *Controller) ShowToast(tone ToastTone, msg string) {
	text := strings.TrimSpace(msg)
	if text == "" {
		return
	}
	c.mu.Lock()
	c.toastText = text
	c.toastTone = tone
	c.toastUntil = c.now().Add(defaultToastDuration)
	inv := c.invalidateFn
	c.mu.Unlock()
	if inv != nil {
		inv()
	}
}

func (c *Controller) snapshot() viewSnapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()

	sel := make(map[string]bool, len(c.selectedBackups))
	for k, v := range c.selectedBackups {
		sel[k] = v
	}
	var analysis *ops.AnalysisResult
	if c.backupAnalysis != nil {
		cp := *c.backupAnalysis
		cp.Paths = append([]ops.TargetAnalysis(nil), c.backupAnalysis.Paths...)
		analysis = &cp
	}
	var act *ops.ActivationStatus
	if c.activationStatus != nil {
		cp := *c.activationStatus
		act = &cp
	}
	var pingStats ops.PingStats
	if c.pingTracker != nil {
		pingStats = c.pingTracker.Stats()
	}
	var topo *ops.NetworkTopology
	if c.netTopology != nil {
		cp := *c.netTopology
		cp.DNSServers = append([]string(nil), c.netTopology.DNSServers...)
		topo = &cp
	}
	var lc *ops.LinkCheckResult
	if c.linkCheck != nil {
		cp := *c.linkCheck
		cp.Hops = append([]ops.HopCheckResult(nil), c.linkCheck.Hops...)
		lc = &cp
	}
	var tp *ops.TCPProbeResult
	if c.tcpProbe != nil {
		cp := *c.tcpProbe
		tp = &cp
	}
	var sp *ops.SpeedTestResult
	if c.speedResult != nil {
		cp := *c.speedResult
		cp.SamplesMbps = append([]float64(nil), c.speedResult.SamplesMbps...)
		sp = &cp
	}

	return viewSnapshot{
		status:           c.status,
		theme:            c.theme,
		activeNav:        c.activeNav,
		toolboxUnlocked:  c.toolboxUnlocked,
		busyAction:       c.busyAction,
		toastText:        c.toastText,
		toastTone:        c.toastTone,
		toastUntil:       c.toastUntil,
		backupTargets:    append([]ops.BackupTarget(nil), c.backupTargets...),
		selectedBackups:  sel,
		drives:           append([]ops.DriveCandidate(nil), c.drives...),
		backupAnalysis:   analysis,
		existingBackups:  append([]ops.ExistingBackup(nil), c.existingBackups...),
		migrationTargets: append([]ops.MigrationTarget(nil), c.migrationTargets...),
		activationStatus: act,
		activationLog:    c.activationLog,
		netTab:           c.netTab,
		netTopology:      topo,
		linkCheck:        lc,
		tcpProbe:         tp,
		pingStats:        pingStats,
		pingRunning:      c.pingRunning,
		speedMode:        c.speedMode,
		speedRunning:     c.speedRunning,
		speedStage:       c.speedStage,
		speedLiveMbps:    c.speedLiveMbps,
		speedSamples:     append([]float64(nil), c.speedSamples...),
		speedResult:      sp,
		logLines:         append([]string(nil), c.logLines...),
		connectivityMsg:  c.connectivityMsg,
	}
}

func (c *Controller) runAsync(fn func()) {
	if fn == nil {
		return
	}
	if c.dispatch != nil {
		c.dispatch(fn)
		return
	}
	go fn()
}

func (c *Controller) beginBusy(action string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.busyAction != "" {
		return false
	}
	c.busyAction = action
	return true
}

func (c *Controller) endBusy(action string) {
	c.mu.Lock()
	if c.busyAction == action {
		c.busyAction = ""
	}
	c.mu.Unlock()
	c.Invalidate()
}

func (c *Controller) triggerToggleTheme() {
	c.mu.Lock()
	next := "light"
	if c.theme == "light" {
		next = "dark"
	}
	c.theme = next
	c.mu.Unlock()
	c.Invalidate()

	if c.backend != nil {
		c.runAsync(func() {
			if err := c.backend.SetTheme(next); err != nil {
				c.ShowToast(ToastError, "保存主题设置失败："+err.Error())
			}
		})
	}
}

func (c *Controller) triggerMinimize() {
	if c.backend == nil {
		return
	}
	c.runAsync(func() { c.backend.MinimizeToTray() })
}

func (c *Controller) triggerCopyDiagnosticSummary() {
	if c.backend == nil {
		return
	}
	c.runAsync(func() {
		if err := c.backend.CopyDiagnosticSummary(); err != nil {
			c.ShowToast(ToastError, "复制配置单失败："+err.Error())
			return
		}
		c.ShowToast(ToastSuccess, "整机硬件与网络配置单已复制到剪贴板")
	})
}

func (c *Controller) triggerInstallService() {
	if c.backend == nil || !c.beginBusy("install-svc") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("install-svc")
		if err := c.backend.InstallBackgroundService(context.Background()); err != nil {
			c.ShowToast(ToastError, "安装后台服务失败："+err.Error())
			return
		}
		c.RefreshSync()
		c.ShowToast(ToastSuccess, "后台守护服务已安装并启动运行")
	})
}

func (c *Controller) triggerSyncNow() {
	if c.backend == nil || !c.beginBusy("sync") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("sync")
		msg, err := c.backend.SyncNow(context.Background())
		if err != nil {
			c.ShowToast(ToastError, "同步失败："+err.Error())
			return
		}
		if msg == "" {
			msg = "状态与硬件心跳已同步"
		}
		c.ShowToast(ToastSuccess, msg)
		c.RefreshSync()
	})
}

func (c *Controller) triggerCheckUpdate() {
	if c.backend == nil || !c.beginBusy("update") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("update")
		msg, err := c.backend.CheckUpdate(context.Background())
		if err != nil {
			c.ShowToast(ToastWarning, "检查更新失败："+err.Error())
			return
		}
		if msg == "" {
			msg = "当前已是最新版本"
		}
		c.ShowToast(ToastInfo, msg)
	})
}

func (c *Controller) triggerUnlockToolbox() {
	if c.backend == nil {
		return
	}
	pwd := c.passwordInput
	if c.backend.VerifyAdminPassword(pwd) {
		c.passwordInput = ""
		c.mu.Lock()
		c.toolboxUnlocked = true
		nav := c.activeNav
		c.mu.Unlock()
		c.ShowToast(ToastSuccess, "IT 运维工具已解锁")
		if IsToolNav(nav) {
			c.loadNavDataAsync(nav)
		}
		c.Invalidate()
		return
	}
	c.ShowToast(ToastError, "管理口令错误，请重试")
}

func (c *Controller) triggerChangePassword() {
	if c.backend == nil || !c.beginBusy("passwd") {
		return
	}
	oldPwd := c.oldPasswordInput
	newPwd := c.newPasswordInput
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("passwd")
		if err := c.backend.ChangeAdminPassword(oldPwd, newPwd); err != nil {
			c.ShowToast(ToastError, err.Error())
			return
		}
		c.oldPasswordInput = ""
		c.newPasswordInput = ""
		c.ShowToast(ToastSuccess, "本地运维管理口令已更新")
		c.RefreshSync()
	})
}

func (c *Controller) loadNavDataAsync(nav NavSection) {
	if c.backend == nil {
		return
	}
	c.runAsync(func() {
		switch nav {
		case NavBackup:
			targets := c.backend.ListBackupTargets()
			drives := c.backend.ScanDrives()
			dest := strings.TrimSpace(c.backupDestInput)
			if dest == "" && len(drives) > 0 {
				dest = drives[0].Root
				c.backupDestInput = dest
			}
			existing := c.backend.ListExistingBackups(dest)
			c.mu.Lock()
			c.backupTargets = targets
			c.drives = drives
			c.existingBackups = existing
			if len(c.selectedBackups) == 0 {
				for _, t := range targets {
					if t.Exists {
						c.selectedBackups[t.Key] = true
					}
				}
			}
			c.mu.Unlock()
		case NavMigration:
			targets := c.backend.ListMigrationTargets()
			drives := c.backend.ScanDrives()
			if strings.TrimSpace(c.migrateDestInput) == "" && len(drives) > 0 {
				c.migrateDestInput = drives[0].Root
			}
			c.mu.Lock()
			c.migrationTargets = targets
			c.drives = drives
			c.mu.Unlock()
		case NavActivation:
			st, err := c.backend.QueryActivationStatus(context.Background())
			c.mu.Lock()
			if err == nil {
				c.activationStatus = st
			}
			c.mu.Unlock()
		case NavNetDiag:
			topo := c.backend.GetNetworkTopology()
			c.mu.Lock()
			c.netTopology = &topo
			c.mu.Unlock()
			if strings.TrimSpace(c.tcpTargetInput) == "" && topo.GatewayIP != "" {
				c.tcpTargetInput = topo.GatewayIP + ":80"
			}
		case NavServer:
			logs := c.backend.RecentLogs(100)
			c.mu.Lock()
			c.logLines = logs
			c.mu.Unlock()
		}
		c.Invalidate()
	})
}

func (c *Controller) toggleBackupTarget(key string) {
	c.mu.Lock()
	c.selectedBackups[key] = !c.selectedBackups[key]
	c.mu.Unlock()
	c.Invalidate()
}

func (c *Controller) selectedBackupList() []ops.BackupTarget {
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []ops.BackupTarget
	for _, t := range c.backupTargets {
		if t.Exists && c.selectedBackups[t.Key] {
			out = append(out, t)
		}
	}
	return out
}

func (c *Controller) triggerAnalyzeBackup() {
	if c.backend == nil || !c.beginBusy("analyze") {
		return
	}
	selected := c.selectedBackupList()
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("analyze")
		if len(selected) == 0 {
			c.ShowToast(ToastWarning, "请先勾选至少一个有效备份目录")
			return
		}
		res := c.backend.AnalyzeBackupTargets(context.Background(), selected)
		c.mu.Lock()
		c.backupAnalysis = &res
		c.mu.Unlock()
		c.ShowToast(ToastInfo, fmt.Sprintf("预估完成：需 %s（硬链接文件 %d 个）", ops.FormatBytes(res.TotalLogicalBytes), res.HardlinkedFiles))
	})
}

func (c *Controller) triggerRunBackup() {
	if c.backend == nil || !c.beginBusy("backup") {
		return
	}
	selected := c.selectedBackupList()
	dest := strings.TrimSpace(c.backupDestInput)
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("backup")
		if len(selected) == 0 {
			c.ShowToast(ToastWarning, "请先勾选至少一个有效备份目录")
			return
		}
		dir, err := c.backend.RunBackup(context.Background(), selected, dest)
		if err != nil {
			c.ShowToast(ToastError, "备份失败："+err.Error())
			return
		}
		existing := c.backend.ListExistingBackups(dest)
		c.mu.Lock()
		c.existingBackups = existing
		c.mu.Unlock()
		c.ShowToast(ToastSuccess, "完整自包含备份完成："+dir)
	})
}

func (c *Controller) triggerRestoreBackup(backupDir string) {
	if c.backend == nil || !c.beginBusy("restore") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("restore")
		if err := c.backend.RunRestore(context.Background(), backupDir, false); err != nil {
			c.ShowToast(ToastError, "非破坏还原失败："+err.Error())
			return
		}
		c.ShowToast(ToastSuccess, "非破坏还原完成（已自动保留目标机现有同名文件）")
	})
}

func (c *Controller) triggerMigrateTarget(target ops.MigrationTarget) {
	if c.backend == nil || !c.beginBusy("migrate") {
		return
	}
	dest := strings.TrimSpace(c.migrateDestInput)
	delSrc := c.migrateDelSource
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("migrate")
		newPath, err := c.backend.RunMigration(context.Background(), target, dest, delSrc)
		if err != nil {
			c.ShowToast(ToastError, "迁移失败："+err.Error())
			return
		}
		c.ShowToast(ToastSuccess, fmt.Sprintf("%s 已安全迁移至 %s", target.DisplayName, newPath))
		c.loadNavDataAsync(NavMigration)
	})
}

func (c *Controller) triggerRefreshActivation() {
	if c.backend == nil || !c.beginBusy("act-query") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("act-query")
		st, err := c.backend.QueryActivationStatus(context.Background())
		if err != nil {
			c.ShowToast(ToastError, err.Error())
			return
		}
		c.mu.Lock()
		c.activationStatus = st
		c.mu.Unlock()
		c.ShowToast(ToastInfo, "激活状态已刷新："+st.LicenseStatusText)
	})
}

func (c *Controller) triggerActivateKMS() {
	if c.backend == nil || !c.beginBusy("act-kms") {
		return
	}
	kms := strings.TrimSpace(c.kmsServerInput)
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("act-kms")
		out, err := c.backend.RunKMSActivation(context.Background(), kms)
		c.mu.Lock()
		c.activationLog = out
		c.mu.Unlock()
		if err != nil {
			c.ShowToast(ToastError, err.Error())
			return
		}
		c.ShowToast(ToastSuccess, "企业 KMS 激活命令执行完成")
		if st, qErr := c.backend.QueryActivationStatus(context.Background()); qErr == nil {
			c.mu.Lock()
			c.activationStatus = st
			c.mu.Unlock()
		}
	})
}

func (c *Controller) triggerTogglePing() {
	c.mu.Lock()
	running := c.pingRunning
	c.mu.Unlock()
	if running {
		c.stopPing()
		return
	}
	c.startPing()
}

func (c *Controller) startPing() {
	if c.backend == nil {
		return
	}
	host := strings.TrimSpace(c.pingHostInput)
	if host == "" {
		c.ShowToast(ToastWarning, "请输入测速目标 IP 或域名")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	if c.pingCancel != nil {
		c.pingCancel()
	}
	c.pingCancel = cancel
	c.pingRunning = true
	c.pingTracker.Reset(host, "")
	c.mu.Unlock()
	c.Invalidate()

	c.runAsync(func() {
		defer func() {
			c.mu.Lock()
			if c.pingRunning {
				c.pingRunning = false
				c.pingCancel = nil
			}
			c.mu.Unlock()
			c.Invalidate()
		}()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()

		runOnce := func() {
			rtt, ip, err := c.backend.PingHostOnce(host)
			c.mu.Lock()
			if ip != "" && c.pingTracker.Stats().ResolvedIP == "" {
				c.pingTracker.Reset(host, ip)
			}
			if err != nil {
				c.pingTracker.Record(false, 0, err.Error())
			} else {
				c.pingTracker.Record(true, rtt, "")
			}
			c.mu.Unlock()
			c.Invalidate()
		}
		runOnce()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				runOnce()
			}
		}
	})
}

func (c *Controller) stopPing() {
	c.mu.Lock()
	cancel := c.pingCancel
	c.pingCancel = nil
	c.pingRunning = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.Invalidate()
}

func (c *Controller) triggerRefreshTopology() {
	if c.backend == nil {
		return
	}
	c.runAsync(func() {
		topo := c.backend.GetNetworkTopology()
		c.mu.Lock()
		c.netTopology = &topo
		c.mu.Unlock()
		if strings.TrimSpace(c.tcpTargetInput) == "" && topo.GatewayIP != "" {
			c.tcpTargetInput = topo.GatewayIP + ":80"
		}
		c.ShowToast(ToastInfo, "已刷新本机网卡、默认网关与 DNS 信息")
		c.Invalidate()
	})
}

func (c *Controller) triggerFlushDNS() {
	if c.backend == nil || !c.beginBusy("flush-dns") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("flush-dns")
		if err := c.backend.FlushDNSCache(); err != nil {
			c.ShowToast(ToastError, "刷新 DNS 缓存失败："+err.Error())
			return
		}
		c.ShowToast(ToastSuccess, "已通过 Win32 原生接口清空本机 DNS 解析缓存")
	})
}

func (c *Controller) triggerRunLinkCheck() {
	if c.backend == nil || !c.beginBusy("link-check") {
		return
	}
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("link-check")
		topo := c.backend.GetNetworkTopology()
		res := c.backend.RunFullLinkCheck(context.Background())
		c.mu.Lock()
		c.netTopology = &topo
		c.linkCheck = &res
		c.mu.Unlock()
		switch res.Verdict {
		case "ok":
			c.ShowToast(ToastSuccess, res.Summary)
		case "warn":
			c.ShowToast(ToastWarning, res.Summary)
		default:
			c.ShowToast(ToastError, res.Summary)
		}
	})
}

func (c *Controller) triggerProbeTCP() {
	if c.backend == nil || !c.beginBusy("tcp-probe") {
		return
	}
	target := strings.TrimSpace(c.tcpTargetInput)
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("tcp-probe")
		res := c.backend.ProbeTCPPort(context.Background(), target)
		c.mu.Lock()
		c.tcpProbe = &res
		c.mu.Unlock()
		if res.Reachable {
			c.ShowToast(ToastSuccess, fmt.Sprintf("端口可达：%s（平均 %.1f ms）", res.Target, res.AvgLatencyMs))
		} else {
			c.ShowToast(ToastWarning, "端口不可达："+nonEmpty(res.Error, res.Target))
		}
	})
}

func (c *Controller) triggerToggleSpeedTest() {
	c.mu.Lock()
	running := c.speedRunning
	c.mu.Unlock()
	if running {
		c.stopSpeedTest()
		return
	}
	c.startSpeedTest()
}

func (c *Controller) startSpeedTest() {
	if c.backend == nil {
		return
	}
	c.stopPing()
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	if c.speedCancel != nil {
		c.speedCancel()
	}
	mode := c.speedMode
	if mode != ops.SpeedModeServer {
		mode = ops.SpeedModeInternet
	}
	c.speedCancel = cancel
	c.speedRunning = true
	c.speedStage = "正在准备流式网速测试..."
	c.speedLiveMbps = 0
	c.speedSamples = nil
	c.speedResult = nil
	c.mu.Unlock()
	c.Invalidate()

	c.runAsync(func() {
		res := c.backend.RunSpeedTest(ctx, mode, func(prog ops.SpeedProgress) {
			c.mu.Lock()
			if !c.speedRunning {
				c.mu.Unlock()
				return
			}
			c.speedStage = prog.StageText
			if prog.CurrentMbps > 0 {
				c.speedLiveMbps = prog.CurrentMbps
				if prog.Phase == "download" {
					c.speedSamples = append(c.speedSamples, prog.CurrentMbps)
				}
			}
			c.mu.Unlock()
			c.Invalidate()
		})

		c.mu.Lock()
		wasRunning := c.speedRunning
		c.speedRunning = false
		c.speedCancel = nil
		if ctx.Err() == nil && wasRunning {
			cp := res
			c.speedResult = &cp
			if len(res.SamplesMbps) > 0 {
				c.speedSamples = append([]float64(nil), res.SamplesMbps...)
			}
			if res.Error != "" {
				c.speedStage = "测速失败：" + res.Error
			} else {
				c.speedStage = "测速完成 · " + nonEmpty(res.Provider, mode)
			}
		} else {
			c.speedStage = "测速已手动停止"
		}
		c.mu.Unlock()
		c.Invalidate()

		if ctx.Err() == nil && wasRunning {
			if res.Error != "" {
				c.ShowToast(ToastError, res.Error)
			} else if res.UploadRestricted {
				c.ShowToast(ToastWarning, fmt.Sprintf("下载 %.1f Mbps（外网上传受限）", res.DownloadMbps))
			} else {
				c.ShowToast(ToastSuccess, fmt.Sprintf("测速完成：下载 %.1f Mbps · 上传 %.1f Mbps", res.DownloadMbps, res.UploadMbps))
			}
		}
	})
}

func (c *Controller) stopSpeedTest() {
	c.mu.Lock()
	cancel := c.speedCancel
	c.speedCancel = nil
	c.speedRunning = false
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	c.Invalidate()
}

func (c *Controller) triggerSaveServerConfig() {
	if c.backend == nil || !c.beginBusy("save-server") {
		return
	}
	u := strings.TrimSpace(c.serverURLInput)
	tok := strings.TrimSpace(c.enrollTokenInput)
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("save-server")
		if err := c.backend.SaveServerConfig(u, tok); err != nil {
			c.ShowToast(ToastError, "保存服务器配置失败："+err.Error())
			return
		}
		c.ShowToast(ToastSuccess, "服务器配置已保存并触发重连（新服连败 5 次自动回退原服）")
		c.RefreshSync()
	})
}

func (c *Controller) triggerTestConnectivity() {
	if c.backend == nil || !c.beginBusy("test-conn") {
		return
	}
	u := strings.TrimSpace(c.serverURLInput)
	c.Invalidate()
	c.runAsync(func() {
		defer c.endBusy("test-conn")
		rtt, err := c.backend.TestServerConnectivity(context.Background(), u)
		c.mu.Lock()
		if err != nil {
			c.connectivityMsg = "连接失败：" + err.Error()
		} else {
			c.connectivityMsg = fmt.Sprintf("连通正常 (%d ms)", rtt)
		}
		c.mu.Unlock()
		if err != nil {
			c.ShowToast(ToastError, "连通性测试失败："+err.Error())
		} else {
			c.ShowToast(ToastSuccess, fmt.Sprintf("服务端可达，延迟 %d ms", rtt))
		}
	})
}

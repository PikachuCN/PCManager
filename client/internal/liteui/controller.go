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
	page            Page
	tab             ToolboxTab
	toolboxUnlocked bool
	busyAction      string

	toastText  string
	toastTone  ToastTone
	toastUntil time.Time

	backupTargets     []ops.BackupTarget
	selectedBackups   map[string]bool
	drives            []ops.DriveCandidate
	backupAnalysis    *ops.AnalysisResult
	existingBackups   []ops.ExistingBackup
	migrationTargets  []ops.MigrationTarget
	activationStatus  *ops.ActivationStatus
	activationLog     string
	pingStats         ops.PingStats
	pingRunning       bool
	logLines          []string
	connectivityMsg   string
}

// Controller 驱动 PCManager 原生 GPU 精简窗口的状态快照、后台异步任务分发与关闭内存释放。
type Controller struct {
	backend  Backend
	now      func() time.Time
	dispatch func(func())

	mu              sync.RWMutex
	invalidateFn    func()
	status          StatusSnapshot
	theme           string
	page            Page
	tab             ToolboxTab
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
	pingTracker      *ops.PingTracker
	pingRunning      bool
	pingCancel       context.CancelFunc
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
		page:            PageHome,
		tab:             TabBackup,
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

// BindWindow 绑定或解绑原生窗口重绘函数。传入 nil 时停止后台测速并清空瞬态输入。
func (c *Controller) BindWindow(invalidate func()) {
	c.mu.Lock()
	c.invalidateFn = invalidate
	cancelPing := c.pingCancel
	if invalidate == nil {
		c.pingCancel = nil
		c.pingRunning = false
	}
	c.mu.Unlock()

	if invalidate == nil {
		if cancelPing != nil {
			cancelPing()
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
	c.logLines = nil
	c.connectivityMsg = ""
	c.toastText = ""
	if c.pingTracker != nil {
		c.pingTracker.Reset(c.pingHostInput, "")
	}
	// 安装态下关闭窗口自动重新锁定 IT 工具箱口令保护
	if !c.status.PortableMode {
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

// RefreshSync 同步拉取运行状态、主题与工具箱输入初值。
func (c *Controller) RefreshSync() {
	if c.backend == nil {
		return
	}
	st := c.backend.GetStatus()
	theme := NormalizeTheme(c.backend.GetTheme())

	c.mu.Lock()
	c.status = st
	c.theme = theme
	if st.PortableMode {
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

// OpenToolbox 切换至 IT 运维工具箱（可从托盘菜单直接拉起）。
func (c *Controller) OpenToolbox() {
	c.mu.Lock()
	c.page = PageToolbox
	if c.status.PortableMode {
		c.toolboxUnlocked = true
	}
	unlocked := c.toolboxUnlocked
	tab := c.tab
	c.mu.Unlock()
	if unlocked {
		c.loadTabDataAsync(tab)
	}
	c.Invalidate()
}

// OpenHome 返回紧凑状态主屏。
func (c *Controller) OpenHome() {
	c.stopPing()
	c.mu.Lock()
	c.page = PageHome
	c.mu.Unlock()
	c.Invalidate()
}

// SelectTab 切换运维工具箱子标签页并按需加载该页数据。
func (c *Controller) SelectTab(tab ToolboxTab) {
	if tab != TabNetDiag {
		c.stopPing()
	}
	c.mu.Lock()
	c.tab = tab
	c.mu.Unlock()
	c.loadTabDataAsync(tab)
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

	return viewSnapshot{
		status:           c.status,
		theme:            c.theme,
		page:             c.page,
		tab:              c.tab,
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
		pingStats:        pingStats,
		pingRunning:      c.pingRunning,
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
		tab := c.tab
		c.mu.Unlock()
		c.ShowToast(ToastSuccess, "运维工具箱已解锁")
		c.loadTabDataAsync(tab)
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

func (c *Controller) loadTabDataAsync(tab ToolboxTab) {
	if c.backend == nil {
		return
	}
	c.runAsync(func() {
		switch tab {
		case TabBackup:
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
		case TabMigration:
			targets := c.backend.ListMigrationTargets()
			drives := c.backend.ScanDrives()
			if strings.TrimSpace(c.migrateDestInput) == "" && len(drives) > 0 {
				c.migrateDestInput = drives[0].Root
			}
			c.mu.Lock()
			c.migrationTargets = targets
			c.drives = drives
			c.mu.Unlock()
		case TabActivation:
			st, err := c.backend.QueryActivationStatus(context.Background())
			c.mu.Lock()
			if err == nil {
				c.activationStatus = st
			}
			c.mu.Unlock()
		case TabServer:
			logs := c.backend.RecentLogs(80)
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
		c.loadTabDataAsync(TabMigration)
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

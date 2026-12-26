package tray

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/egoist/mygo"
)

const (
	DefaultTitleBarHeight  = 38
	DefaultWindowWidth     = 950
	DefaultWindowHeight    = 550
	DefaultMinWidth        = 860
	DefaultMinHeight       = 500
	WindowStateKey         = "pcmanager-main-950x550"
	MaxWindowsTooltipUTF16 = 127

	MenuIDOpen           = "tray.open"
	MenuIDStatus         = "tray.status"
	MenuIDSyncNow        = "tray.sync"
	MenuIDToolbox        = "tray.toolbox"
	MenuIDInstallService = "tray.install_service"
	MenuIDCheckUpdate    = "tray.check_update"
	MenuIDToggleTheme    = "tray.toggle_theme"
	MenuIDQuit           = "tray.quit"
)

// Config 配置托盘宿主与按需创建的 950x550 原生 GPU 宽屏双栏窗口（零 WebView2）。
type Config struct {
	AppName          string
	WindowTitle      string
	WindowWidth      int
	WindowHeight     int
	MinWidth         int
	MinHeight        int
	InitialTheme     string // dark | light
	StartMinimized   bool   // true 时默认静默驻留托盘，绝不创建 GPU 窗口
	ServiceInstalled bool   // true=服务守护中；false=未安装服务
}

// State 表示托盘菜单与悬浮提示展示的轻量状态。
type State struct {
	Online           bool
	Connecting       bool
	ServiceInstalled bool
	BrandName        string
	Hostname         string
	AssetCode        string
	Version          string
}

// MenuItemSpec 描述可脱离 GUI 独立单测的零 Emoji 托盘菜单项。
type MenuItemSpec struct {
	ID       string
	Label    string
	Type     mygo.MenuItemType
	Disabled bool
}

// Callbacks 连接托盘控制器与 LiteUI/业务运行时。
type Callbacks struct {
	GetState          func() State
	CreateLiteContent func() mygo.Content
	OnWindowBound     func(invalidate func())
	OnWindowDestroyed func()
	OnOpenToolbox     func()
	OnInstallService  func()
	OnSyncNow         func()
	OnCheckUpdate     func()
	OnToggleTheme     func()
	OnQuitRequested   func()
}

type windowHandle interface {
	IsDestroyed() bool
	IsMinimized() bool
	Restore()
	Show()
	Focus()
	Destroy()
	Invalidate()
	SetTitle(title string)
	SetVibrancy(v mygo.Vibrancy)
	SetWindowButtonsTheme(s mygo.ThemeSource)
}

type trayHandle interface {
	SetToolTip(tip string)
	SetMenu(m *mygo.Menu)
	Destroy()
}

type trayClickBinder interface {
	OnClick(fn func()) func()
	OnRightClick(fn func()) func()
}

// Controller 管理 PCManager 原生 Win32 托盘与按需 950x550 GPU 主窗口生命周期（严格零 WebView2）。
type Controller struct {
	cfg Config
	cb  Callbacks

	runOnMain        func(func())
	quitApp          func()
	setAppTheme      func(mygo.ThemeSource)
	supportsBackdrop func() bool
	createTray       func(mygo.TrayOptions) (trayHandle, error)
	makeWindow       func(mygo.WindowOptions) windowHandle

	mu        sync.RWMutex
	setupDone bool
	quitting  bool
	theme     string
	brandName string
	state     State
	tray      trayHandle
	win       windowHandle
}

// EffectiveBrandName 规范化托盘与窗口标题使用的企业定制显示名（空值回退 "PCManager"）。
func EffectiveBrandName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "PCManager"
	}
	return s
}

// FormatWindowTitle 构造原生 GPU 窗口标题栏 Caption。
func FormatWindowTitle(brandName string) string {
	return EffectiveBrandName(brandName) + " 企业电脑运维客户端"
}

// NewController 构造托盘生命周期控制器（默认 950x550 宽屏双栏尺寸）。
func NewController(cfg Config, cb Callbacks) *Controller {
	cfg.AppName = EffectiveBrandName(cfg.AppName)
	if strings.TrimSpace(cfg.WindowTitle) == "" {
		cfg.WindowTitle = FormatWindowTitle(cfg.AppName)
	}
	if cfg.WindowWidth <= 0 {
		cfg.WindowWidth = DefaultWindowWidth
	}
	if cfg.WindowHeight <= 0 {
		cfg.WindowHeight = DefaultWindowHeight
	}
	if cfg.MinWidth <= 0 {
		cfg.MinWidth = DefaultMinWidth
	}
	if cfg.MinHeight <= 0 {
		cfg.MinHeight = DefaultMinHeight
	}
	if !strings.EqualFold(cfg.InitialTheme, "light") {
		cfg.InitialTheme = "dark"
	}
	c := &Controller{
		cfg:              cfg,
		cb:               cb,
		runOnMain:        mygo.RunOnMain,
		quitApp:          mygo.App.Quit,
		setAppTheme:      mygo.Theme.SetSource,
		supportsBackdrop: platformSupportsSystemBackdrop,
		theme:            cfg.InitialTheme,
		brandName:        cfg.AppName,
	}
	c.makeWindow = c.defaultMakeWindow
	return c
}

// BuildMenuSpec 构建零 Emoji 简体中文托盘右键菜单结构（区分“服务守护中”与“未安装服务”状态，支持企业动态品牌名）。
func BuildMenuSpec(st State) []MenuItemSpec {
	brand := EffectiveBrandName(st.BrandName)
	connText := "离线"
	if st.Online {
		connText = "在线"
	} else if st.Connecting {
		connText = "重连中"
	}
	svcText := "未安装服务"
	if st.ServiceInstalled {
		svcText = "服务守护中"
	}
	items := []MenuItemSpec{
		{ID: MenuIDOpen, Label: fmt.Sprintf("打开 %s 主面板", brand), Type: mygo.MenuItemNormal},
		{ID: MenuIDStatus, Label: fmt.Sprintf("状态：%s · %s", svcText, connText), Type: mygo.MenuItemNormal, Disabled: true},
		{Type: mygo.MenuItemSeparator},
		{ID: MenuIDSyncNow, Label: "立即同步状态", Type: mygo.MenuItemNormal},
		{ID: MenuIDToolbox, Label: "IT 运维工具", Type: mygo.MenuItemNormal},
		{ID: MenuIDCheckUpdate, Label: "检查客户端更新", Type: mygo.MenuItemNormal},
		{ID: MenuIDToggleTheme, Label: "切换深浅主题", Type: mygo.MenuItemNormal},
	}
	if !st.ServiceInstalled {
		items = append(items,
			MenuItemSpec{Type: mygo.MenuItemSeparator},
			MenuItemSpec{ID: MenuIDInstallService, Label: "一键安装后台服务", Type: mygo.MenuItemNormal},
			MenuItemSpec{ID: MenuIDQuit, Label: "退出客户端", Type: mygo.MenuItemNormal},
		)
	}
	return items
}

// FormatTooltip 构建满足 Win32 127 UTF-16 字符上限的零 Emoji 托盘提示文本（优先展示动态定制品牌名）。
func FormatTooltip(appName string, st State) string {
	brand := strings.TrimSpace(st.BrandName)
	if brand == "" {
		brand = EffectiveBrandName(appName)
	}
	svc := "未安装服务"
	if st.ServiceInstalled {
		svc = "服务守护中"
	}
	conn := "离线"
	if st.Online {
		conn = "在线"
	} else if st.Connecting {
		conn = "重连中"
	}
	lines := []string{fmt.Sprintf("%s · %s (%s)", brand, conn, svc)}
	if st.Hostname != "" {
		line := st.Hostname
		if st.AssetCode != "" {
			line += " (" + st.AssetCode + ")"
		}
		lines = append(lines, line)
	}
	lines = append(lines, "点击打开本机概览与配置")
	return truncateUTF16(strings.Join(lines, "\n"), MaxWindowsTooltipUTF16)
}

func truncateUTF16(s string, maxUnits int) string {
	units := utf16.Encode([]rune(s))
	if len(units) <= maxUnits {
		return s
	}
	budget := maxUnits - 3
	if budget < 0 {
		budget = 0
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		if used+n > budget {
			break
		}
		b.WriteRune(r)
		used += n
	}
	b.WriteString("...")
	return b.String()
}

// Setup 初始化应用生命周期钩子与 Win32 托盘图标；当 StartMinimized 为 true 时不创建 GPU 窗口以保持极低常驻内存。
func (c *Controller) Setup() error {
	c.mu.Lock()
	if c.setupDone {
		c.mu.Unlock()
		return nil
	}
	c.setupDone = true
	c.mu.Unlock()

	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		c.mu.Lock()
		c.quitting = true
		c.mu.Unlock()
	})
	mygo.App.OnWillQuit(func(_ *mygo.QuitEvent) {
		c.DestroyTray()
		if c.cb.OnQuitRequested != nil {
			c.cb.OnQuitRequested()
		}
	})

	c.applyThemeSource(c.Theme())
	st := c.currentState()
	brand := EffectiveBrandName(st.BrandName)
	if strings.TrimSpace(st.BrandName) == "" {
		brand = c.BrandName()
		st.BrandName = brand
	} else {
		c.mu.Lock()
		c.brandName = brand
		c.mu.Unlock()
	}

	createFn := c.createTray
	if createFn == nil {
		createFn = func(opts mygo.TrayOptions) (trayHandle, error) {
			return mygo.NewTray(opts)
		}
	}
	tr, err := createFn(mygo.TrayOptions{
		ID:      "pcmanager.agent.tray",
		Icon:    DefaultIconPNG(st.Online),
		ToolTip: FormatTooltip(brand, st),
		Menu:    c.buildNativeMenu(st),
	})
	if err != nil {
		c.ShowOrCreateWindow()
		return err
	}

	c.mu.Lock()
	c.tray = tr
	c.state = st
	c.mu.Unlock()

	if binder, ok := tr.(trayClickBinder); ok {
		binder.OnClick(func() {
			c.ShowOrCreateWindow()
		})
		binder.OnRightClick(func() {
			c.RefreshState(c.currentState())
		})
	}

	if !c.cfg.StartMinimized {
		c.ShowOrCreateWindow()
	}
	return nil
}

// Theme 返回当前归一化主题名。
func (c *Controller) Theme() string {
	c.mu.RLock()
	t := c.theme
	c.mu.RUnlock()
	if strings.EqualFold(t, "light") {
		return "light"
	}
	return "dark"
}

// SetTheme 切换主题并同步操作系统标题栏按钮颜色与已打开的原生窗口。
func (c *Controller) SetTheme(theme string) {
	norm := "dark"
	if strings.EqualFold(strings.TrimSpace(theme), "light") {
		norm = "light"
	}
	c.mu.Lock()
	c.theme = norm
	c.mu.Unlock()

	c.runOnMain(func() {
		src := c.applyThemeSource(norm)
		c.mu.RLock()
		w := c.win
		c.mu.RUnlock()
		if w != nil && !w.IsDestroyed() {
			w.SetWindowButtonsTheme(src)
			w.Invalidate()
		}
	})
}

func (c *Controller) applyThemeSource(theme string) mygo.ThemeSource {
	src := mygo.ThemeDark
	if theme == "light" {
		src = mygo.ThemeLight
	}
	if c.setAppTheme != nil {
		c.setAppTheme(src)
	}
	return src
}

// BrandName 返回当前生效的企业定制客户端显示名。
func (c *Controller) BrandName() string {
	c.mu.RLock()
	b := c.brandName
	c.mu.RUnlock()
	return EffectiveBrandName(b)
}

// SetBrandName 热更新企业定制客户端显示名：同步刷新已打开窗口标题栏 Caption、重绘界面并更新托盘菜单与 Tooltip。
func (c *Controller) SetBrandName(brandName string) {
	brand := EffectiveBrandName(brandName)
	c.mu.Lock()
	if c.quitting {
		c.mu.Unlock()
		return
	}
	c.brandName = brand
	st := c.state
	st.BrandName = brand
	c.state = st
	tr := c.tray
	w := c.win
	c.mu.Unlock()

	menu := c.buildNativeMenu(st)
	tip := FormatTooltip(brand, st)
	title := FormatWindowTitle(brand)
	c.runOnMain(func() {
		if tr != nil {
			tr.SetMenu(menu)
			tr.SetToolTip(tip)
		}
		if w != nil && !w.IsDestroyed() {
			w.SetTitle(title)
			w.Invalidate()
		}
	})
}

// ShowOrCreateWindow 按需创建或唤起 950x550 mygo/ui 纯 GPU 原生主窗口（绝不启动 WebView2）。
func (c *Controller) ShowOrCreateWindow() {
	c.mu.RLock()
	if c.quitting {
		c.mu.RUnlock()
		return
	}
	c.mu.RUnlock()

	c.runOnMain(func() {
		c.mu.RLock()
		w := c.win
		theme := c.theme
		brand := EffectiveBrandName(c.brandName)
		c.mu.RUnlock()

		if w != nil && !w.IsDestroyed() {
			if w.IsMinimized() {
				w.Restore()
			}
			w.SetTitle(FormatWindowTitle(brand))
			w.Show()
			w.Focus()
			w.Invalidate()
			return
		}
		if c.cb.CreateLiteContent == nil {
			return
		}
		content := c.cb.CreateLiteContent()
		if content == nil {
			return
		}
		src := c.applyThemeSource(theme)
		vib := mygo.VibrancyNone
		if c.supportsBackdrop != nil && c.supportsBackdrop() {
			vib = mygo.VibrancyGlass
		}
		opts := mygo.WindowOptions{
			Title:           FormatWindowTitle(brand),
			Width:           c.cfg.WindowWidth,
			Height:          c.cfg.WindowHeight,
			MinWidth:        c.cfg.MinWidth,
			MinHeight:       c.cfg.MinHeight,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  DefaultTitleBarHeight,
			BackgroundColor: "light-dark(#FBFBFD, #09090B)",
			Vibrancy:        vib,
			StateKey:        WindowStateKey,
			Content:         content,
		}
		newWin := c.makeWindow(opts)
		if newWin == nil {
			return
		}
		newWin.SetWindowButtonsTheme(src)

		c.mu.Lock()
		c.win = newWin
		c.mu.Unlock()

		if c.cb.OnWindowBound != nil {
			c.cb.OnWindowBound(newWin.Invalidate)
		}
		newWin.Show()
		newWin.Focus()
	})
}

// DestroyWindowToTray 立即销毁 GPU 窗口句柄、触发缓存清理并主动归还内存至操作系统。
func (c *Controller) DestroyWindowToTray() {
	c.runOnMain(func() {
		c.mu.Lock()
		w := c.win
		c.win = nil
		c.mu.Unlock()

		if c.cb.OnWindowBound != nil {
			c.cb.OnWindowBound(nil)
		}
		if w != nil && !w.IsDestroyed() {
			w.Destroy()
		}
		if c.cb.OnWindowDestroyed != nil {
			c.cb.OnWindowDestroyed()
		}
		go func() {
			runtime.GC()
			debug.FreeOSMemory()
		}()
	})
}

// HasLiveWindow 报告当前是否存在已创建的原生 GPU 窗口。
func (c *Controller) HasLiveWindow() bool {
	c.mu.RLock()
	w := c.win
	c.mu.RUnlock()
	return w != nil && !w.IsDestroyed()
}

// RefreshState 更新托盘菜单与提示文本；当动态品牌名变更时同步热更新打开窗口的标题栏与重绘。
func (c *Controller) RefreshState(st State) {
	c.mu.Lock()
	brand := strings.TrimSpace(st.BrandName)
	if brand == "" {
		brand = EffectiveBrandName(c.brandName)
	}
	st.BrandName = brand
	brandChanged := brand != EffectiveBrandName(c.brandName)
	c.brandName = brand
	c.state = st
	tr := c.tray
	w := c.win
	quitting := c.quitting
	c.mu.Unlock()
	if quitting || (tr == nil && !brandChanged) {
		return
	}
	menu := c.buildNativeMenu(st)
	tip := FormatTooltip(brand, st)
	title := FormatWindowTitle(brand)
	c.runOnMain(func() {
		if tr != nil {
			tr.SetMenu(menu)
			tr.SetToolTip(tip)
		}
		if brandChanged && w != nil && !w.IsDestroyed() {
			w.SetTitle(title)
			w.Invalidate()
		}
	})
}

// DestroyTray 销毁系统托盘图标。
func (c *Controller) DestroyTray() {
	c.mu.Lock()
	tr := c.tray
	c.tray = nil
	c.mu.Unlock()
	if tr != nil {
		tr.Destroy()
	}
}

// BeginQuit 优雅退出托盘与原生窗口。
func (c *Controller) BeginQuit() {
	c.mu.Lock()
	c.quitting = true
	c.mu.Unlock()
	c.DestroyTray()
	if c.quitApp != nil {
		c.quitApp()
	}
}

func (c *Controller) defaultMakeWindow(opts mygo.WindowOptions) windowHandle {
	win := mygo.NewWindow(opts)
	_ = win.SetIcon(DefaultIconPNG(c.currentState().Online))
	win.OnMinimize(func() {
		go c.DestroyWindowToTray()
	})
	win.OnClose(func(e *mygo.CloseEvent) {
		c.mu.RLock()
		quitting := c.quitting
		c.mu.RUnlock()
		if quitting {
			return
		}
		if e != nil {
			e.PreventDefault()
		}
		go c.DestroyWindowToTray()
	})
	win.OnClosed(func() {
		c.mu.Lock()
		if c.win == win {
			c.win = nil
		}
		c.mu.Unlock()
		if c.cb.OnWindowBound != nil {
			c.cb.OnWindowBound(nil)
		}
		if c.cb.OnWindowDestroyed != nil {
			c.cb.OnWindowDestroyed()
		}
	})
	return win
}

func (c *Controller) currentState() State {
	if c.cb.GetState != nil {
		return c.cb.GetState()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.state
}

func (c *Controller) buildNativeMenu(st State) *mygo.Menu {
	specs := BuildMenuSpec(st)
	items := make([]*mygo.MenuItem, 0, len(specs))
	for _, spec := range specs {
		if spec.Type == mygo.MenuItemSeparator {
			items = append(items, mygo.Separator())
			continue
		}
		id := spec.ID
		label := spec.Label
		if runtime.GOOS == "windows" {
			label = strings.ReplaceAll(label, "&", "&&")
		}
		items = append(items, &mygo.MenuItem{
			ID:       id,
			Label:    label,
			Type:     spec.Type,
			Disabled: spec.Disabled,
			Click:    c.menuHandler(id),
		})
	}
	return mygo.NewMenu(items)
}

func (c *Controller) menuHandler(id string) func(*mygo.MenuItem, *mygo.Window) {
	switch id {
	case MenuIDOpen:
		return func(*mygo.MenuItem, *mygo.Window) { c.ShowOrCreateWindow() }
	case MenuIDToolbox:
		return func(*mygo.MenuItem, *mygo.Window) {
			c.ShowOrCreateWindow()
			if c.cb.OnOpenToolbox != nil {
				go c.cb.OnOpenToolbox()
			}
		}
	case MenuIDInstallService:
		return func(*mygo.MenuItem, *mygo.Window) {
			if c.cb.OnInstallService != nil {
				go c.cb.OnInstallService()
			}
		}
	case MenuIDSyncNow:
		return func(*mygo.MenuItem, *mygo.Window) {
			if c.cb.OnSyncNow != nil {
				go c.cb.OnSyncNow()
			}
		}
	case MenuIDCheckUpdate:
		return func(*mygo.MenuItem, *mygo.Window) {
			if c.cb.OnCheckUpdate != nil {
				go c.cb.OnCheckUpdate()
			}
		}
	case MenuIDToggleTheme:
		return func(*mygo.MenuItem, *mygo.Window) {
			if c.cb.OnToggleTheme != nil {
				go c.cb.OnToggleTheme()
			}
		}
	case MenuIDQuit:
		return func(*mygo.MenuItem, *mygo.Window) { go c.BeginQuit() }
	default:
		return nil
	}
}

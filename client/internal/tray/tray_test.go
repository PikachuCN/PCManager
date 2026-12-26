package tray

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type fakeWin struct {
	destroyed bool
	shown     int
	invalid   int
}

func (w *fakeWin) IsDestroyed() bool                      { return w.destroyed }
func (w *fakeWin) IsMinimized() bool                      { return false }
func (w *fakeWin) Restore()                               {}
func (w *fakeWin) Show()                                  { w.shown++ }
func (w *fakeWin) Focus()                                 {}
func (w *fakeWin) Destroy()                               { w.destroyed = true }
func (w *fakeWin) Invalidate()                            { w.invalid++ }
func (w *fakeWin) SetVibrancy(mygo.Vibrancy)              {}
func (w *fakeWin) SetWindowButtonsTheme(mygo.ThemeSource) {}

type fakeTray struct {
	tip       string
	destroyed bool
}

func (f *fakeTray) SetToolTip(t string) { f.tip = t }
func (f *fakeTray) SetMenu(*mygo.Menu)  {}
func (f *fakeTray) Destroy()            { f.destroyed = true }

func TestTrayMenuIconTooltipAndDestroyReleasesMemoryCallbacks(t *testing.T) {
	// 1. 图标为合法 64x64 品牌 PNG（在线 / 离线变体）
	for _, online := range []bool{true, false} {
		raw := DefaultIconPNG(online)
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds().Dx() != 64 || img.Bounds().Dy() != 64 {
			t.Fatalf("托盘品牌 PNG 图标异常 (online=%v): err=%v bounds=%v", online, err, img)
		}
	}

	// 2. 托盘菜单零 Emoji、零“便携”表述：服务守护中无安装/退出项；未安装服务包含「一键安装后台服务」与「退出客户端」
	svcMenu := BuildMenuSpec(State{Online: true, ServiceInstalled: true})
	for _, m := range svcMenu {
		if m.ID == MenuIDQuit || m.ID == MenuIDInstallService {
			t.Fatalf("服务守护态托盘菜单不应包含退出或安装服务项: %s", m.ID)
		}
		if strings.Contains(m.Label, "便携") {
			t.Fatalf("托盘菜单包含已废弃的便携文案: %s", m.Label)
		}
		for _, r := range m.Label {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
				t.Fatalf("托盘菜单包含非法 Emoji: %s", m.Label)
			}
		}
	}

	uninstalledMenu := BuildMenuSpec(State{Online: false, ServiceInstalled: false})
	hasInstall, hasQuit := false, false
	for _, m := range uninstalledMenu {
		if strings.Contains(m.Label, "便携") {
			t.Fatalf("托盘菜单包含已废弃的便携文案: %s", m.Label)
		}
		if m.ID == MenuIDInstallService {
			hasInstall = true
		}
		if m.ID == MenuIDQuit {
			hasQuit = true
		}
	}
	if !hasInstall || !hasQuit {
		t.Fatalf("未安装服务态托盘菜单应同时包含一键安装后台服务与退出客户端: install=%v quit=%v", hasInstall, hasQuit)
	}

	// 3. 提示文本满足 Win32 127 UTF-16 上限且不含“便携”
	longTip := FormatTooltip("PCManager", State{
		Online:           true,
		ServiceInstalled: false,
		Hostname:         strings.Repeat("VERY-LONG-HOST-", 12),
		AssetCode:        "ZC-202699999",
	})
	if strings.Contains(longTip, "便携") {
		t.Fatalf("托盘提示不应包含便携字样: %s", longTip)
	}
	if len(utf16.Encode([]rune(longTip))) > MaxWindowsTooltipUTF16 {
		t.Fatalf("托盘提示超出 Win32 127 UTF-16 上限: %d", len(utf16.Encode([]rune(longTip))))
	}

	// 4. 默认 950x550 宽屏尺寸 + 新 StateKey；静默启动不创建窗口；销毁立即触发内存释放回调
	var boundEvents []bool
	var destroyedCount int
	var createdWin *fakeWin
	var capturedOpts mygo.WindowOptions

	ctrl := NewController(Config{StartMinimized: true}, Callbacks{
		GetState:          func() State { return State{Online: true, ServiceInstalled: false} },
		CreateLiteContent: func() mygo.Content { return ui.View(func(*ui.Context) {}) },
		OnWindowBound:     func(inv func()) { boundEvents = append(boundEvents, inv != nil) },
		OnWindowDestroyed: func() { destroyedCount++ },
	})
	ctrl.runOnMain = func(fn func()) { fn() }
	ctrl.setAppTheme = func(mygo.ThemeSource) {}
	ctrl.createTray = func(mygo.TrayOptions) (trayHandle, error) { return &fakeTray{}, nil }
	ctrl.makeWindow = func(opts mygo.WindowOptions) windowHandle {
		capturedOpts = opts
		createdWin = &fakeWin{}
		return createdWin
	}

	if ctrl.HasLiveWindow() {
		t.Fatal("静默驻留托盘时不应存在活跃窗口")
	}
	ctrl.ShowOrCreateWindow()
	if !ctrl.HasLiveWindow() || createdWin == nil || createdWin.shown != 1 {
		t.Fatal("点击打开窗口失败")
	}
	if capturedOpts.Width != 950 || capturedOpts.Height != 550 || capturedOpts.MinWidth != 860 || capturedOpts.MinHeight != 500 {
		t.Fatalf("默认宽屏窗口尺寸不符: %dx%d (min %dx%d)", capturedOpts.Width, capturedOpts.Height, capturedOpts.MinWidth, capturedOpts.MinHeight)
	}
	if capturedOpts.StateKey != WindowStateKey || WindowStateKey != "pcmanager-main-950x550" {
		t.Fatalf("WindowOptions.StateKey 未启用宽屏独立键: %q", capturedOpts.StateKey)
	}

	ctrl.DestroyWindowToTray()
	if ctrl.HasLiveWindow() || !createdWin.destroyed || destroyedCount != 1 {
		t.Fatalf("关闭销毁回托盘未释放窗口: live=%v destroyed=%v cb=%d", ctrl.HasLiveWindow(), createdWin.destroyed, destroyedCount)
	}
	if len(boundEvents) != 2 || !boundEvents[0] || boundEvents[1] {
		t.Fatalf("OnWindowBound 生命周期回调序列异常: %+v", boundEvents)
	}
}

func TestTraySourcesZeroEmojiAndZeroPortableWording(t *testing.T) {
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
		if strings.Contains(text, "便携模式") {
			t.Fatalf("文件 %s 仍包含已移除的便携模式文案", f)
		}
	}
}

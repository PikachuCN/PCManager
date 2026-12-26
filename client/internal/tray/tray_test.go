package tray

import (
	"bytes"
	"image/png"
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

func (w *fakeWin) IsDestroyed() bool                  { return w.destroyed }
func (w *fakeWin) IsMinimized() bool                  { return false }
func (w *fakeWin) Restore()                           {}
func (w *fakeWin) Show()                              { w.shown++ }
func (w *fakeWin) Focus()                             {}
func (w *fakeWin) Destroy()                           { w.destroyed = true }
func (w *fakeWin) Invalidate()                        { w.invalid++ }
func (w *fakeWin) SetVibrancy(mygo.Vibrancy)          {}
func (w *fakeWin) SetWindowButtonsTheme(mygo.ThemeSource) {}

type fakeTray struct {
	tip       string
	destroyed bool
}

func (f *fakeTray) SetToolTip(t string) { f.tip = t }
func (f *fakeTray) SetMenu(*mygo.Menu)  {}
func (f *fakeTray) Destroy()            { f.destroyed = true }

func TestTrayMenuIconTooltipAndDestroyReleasesMemoryCallbacks(t *testing.T) {
	// 1. 图标为合法 32x32 PNG
	for _, online := range []bool{true, false} {
		raw := DefaultIconPNG(online)
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil || img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
			t.Fatalf("托盘 PNG 图标异常 (online=%v): err=%v", online, err)
		}
	}

	// 2. 托盘菜单零 Emoji，安装态无退出项，便携态含退出项
	svcMenu := BuildMenuSpec(State{Online: true, PortableMode: false})
	for _, m := range svcMenu {
		if m.ID == MenuIDQuit {
			t.Fatal("安装服务态托盘菜单不应包含直接退出项")
		}
		for _, r := range m.Label {
			if (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
				t.Fatalf("托盘菜单包含非法 Emoji: %s", m.Label)
			}
		}
	}
	portMenu := BuildMenuSpec(State{Online: false, PortableMode: true})
	hasQuit := false
	for _, m := range portMenu {
		if m.ID == MenuIDQuit {
			hasQuit = true
		}
	}
	if !hasQuit {
		t.Fatal("便携态托盘菜单应包含退出便携模式项")
	}

	// 3. 提示文本满足 Win32 127 UTF-16 上限
	longTip := FormatTooltip("PCManager", State{
		Online:    true,
		Hostname:  strings.Repeat("VERY-LONG-HOST-", 12),
		AssetCode: "ZC-202699999",
	})
	if len(utf16.Encode([]rune(longTip))) > MaxWindowsTooltipUTF16 {
		t.Fatalf("托盘提示超出 Win32 127 UTF-16 上限: %d", len(utf16.Encode([]rune(longTip))))
	}

	// 4. 默认静默启动不创建窗口；打开后销毁立即触发 OnWindowBound(nil) 与 OnWindowDestroyed
	var boundEvents []bool
	var destroyedCount int
	var createdWin *fakeWin

	ctrl := NewController(Config{StartMinimized: true}, Callbacks{
		GetState:          func() State { return State{Online: true} },
		CreateLiteContent: func() mygo.Content { return mygo.Content(nil) },
		OnWindowBound:     func(inv func()) { boundEvents = append(boundEvents, inv != nil) },
		OnWindowDestroyed: func() { destroyedCount++ },
	})
	ctrl.runOnMain = func(fn func()) { fn() }
	ctrl.setAppTheme = func(mygo.ThemeSource) {}
	ctrl.createTray = func(mygo.TrayOptions) (trayHandle, error) { return &fakeTray{}, nil }
	ctrl.makeWindow = func(mygo.WindowOptions) windowHandle {
		createdWin = &fakeWin{}
		return createdWin
	}

	// StartMinimized=true 时绝不创建窗口
	if ctrl.HasLiveWindow() {
		t.Fatal("静默驻留托盘时不应存在活跃窗口")
	}
	// 手动设置 CreateLiteContent 返回非 nil 占位触发窗口创建
	ctrl.cb.CreateLiteContent = func() mygo.Content { return ui.View(func(*ui.Context) {}) }
	ctrl.ShowOrCreateWindow()
	if !ctrl.HasLiveWindow() || createdWin == nil || createdWin.shown != 1 {
		t.Fatal("点击打开窗口失败")
	}
	ctrl.DestroyWindowToTray()
	if ctrl.HasLiveWindow() || !createdWin.destroyed || destroyedCount != 1 {
		t.Fatalf("关闭销毁回托盘未释放窗口: live=%v destroyed=%v cb=%d", ctrl.HasLiveWindow(), createdWin.destroyed, destroyedCount)
	}
	if len(boundEvents) != 2 || !boundEvents[0] || boundEvents[1] {
		t.Fatalf("OnWindowBound 生命周期回调序列异常: %+v", boundEvents)
	}
}

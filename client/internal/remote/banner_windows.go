//go:build windows

package remote

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmDestroy          = 0x0002
	wmPaint            = 0x000F
	wmAppBannerVisible = 0x8000 + 41

	csHRedraw = 0x0002
	csVRedraw = 0x0001

	wsPopup          = 0x80000000
	wsExTopmost      = 0x00000008
	wsExTransparent  = 0x00000020
	wsExToolWindow   = 0x00000080
	wsExLayered      = 0x00080000
	wsExNoActivate   = 0x08000000
	lwaAlpha         = 0x00000002
	swHide           = 0
	swShowNoActivate = 4
	swpNoActivate    = 0x0010
	hwndTopmost      = ^uintptr(0) // (HWND)-1
	smCXScreen       = 0
	dtCenter         = 0x00000001
	dtVCenter        = 0x00000004
	dtSingleLine     = 0x00000020
	gdiTransparent   = 1

	bannerWidth  = 420
	bannerHeight = 34
)

var (
	modKernel32Banner              = windows.NewLazySystemDLL("kernel32.dll")
	procGetModuleHandleW           = modKernel32Banner.NewProc("GetModuleHandleW")
	procRegisterClassExW           = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW            = modUser32.NewProc("CreateWindowExW")
	procDefWindowProcW             = modUser32.NewProc("DefWindowProcW")
	procGetMessageW                = modUser32.NewProc("GetMessageW")
	procTranslateMessage           = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW           = modUser32.NewProc("DispatchMessageW")
	procPostMessageW               = modUser32.NewProc("PostMessageW")
	procPostQuitMessage            = modUser32.NewProc("PostQuitMessage")
	procShowWindow                 = modUser32.NewProc("ShowWindow")
	procSetLayeredWindowAttributes = modUser32.NewProc("SetLayeredWindowAttributes")
	procSetWindowPos               = modUser32.NewProc("SetWindowPos")
	procGetClientRect              = modUser32.NewProc("GetClientRect")
	procBeginPaint                 = modUser32.NewProc("BeginPaint")
	procEndPaint                   = modUser32.NewProc("EndPaint")
	procFillRect                   = modUser32.NewProc("FillRect")
	procDrawTextW                  = modUser32.NewProc("DrawTextW")
	procCreateSolidBrush           = modGdi32.NewProc("CreateSolidBrush")
	procSetBkMode                  = modGdi32.NewProc("SetBkMode")
	procSetTextColor               = modGdi32.NewProc("SetTextColor")
)

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     winRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

// Win32ControlBanner 使用纯 Win32 原生分层置顶点击穿透窗口渲染远程协助提示条，零额外 UI 内存开销。
type Win32ControlBanner struct {
	startOnce sync.Once
	hwnd      atomic.Uintptr
	desired   atomic.Bool
}

var defaultBanner = &Win32ControlBanner{}

// DefaultBanner 返回进程级默认顶部协助提示条控制器。
func DefaultBanner() *Win32ControlBanner { return defaultBanner }

// SetVisible 控制提示条显示或隐藏；仅在远程协助控制模式下置为 true，流关闭时立即置 false。
func (b *Win32ControlBanner) SetVisible(visible bool) {
	b.desired.Store(visible)
	if visible {
		b.startOnce.Do(func() {
			go b.runLoop()
		})
	}
	if h := b.hwnd.Load(); h != 0 {
		wp := uintptr(0)
		if visible {
			wp = 1
		}
		_, _, _ = procPostMessageW.Call(h, wmAppBannerVisible, wp, 0)
	}
}

func (b *Win32ControlBanner) runLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := windows.UTF16PtrFromString("PCManagerControlBanner")
	title, _ := windows.UTF16PtrFromString("PCManager 远程协助提示")

	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		Style:         csHRedraw | csVRedraw,
		LpfnWndProc:   syscall.NewCallback(bannerWndProc),
		HInstance:     hInst,
		LpszClassName: clsName,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	screenW, _, _ := procGetSystemMetrics.Call(smCXScreen)
	x := (int(int32(screenW)) - bannerWidth) / 2
	if x < 0 {
		x = 0
	}

	exStyle := uintptr(wsExTopmost | wsExTransparent | wsExLayered | wsExToolWindow | wsExNoActivate)
	hwnd, _, _ := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(title)),
		uintptr(wsPopup),
		uintptr(x),
		4,
		bannerWidth,
		bannerHeight,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return
	}
	b.hwnd.Store(hwnd)
	defer b.hwnd.Store(0)

	_, _, _ = procSetLayeredWindowAttributes.Call(hwnd, 0, 238, lwaAlpha)
	_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), 4, bannerWidth, bannerHeight, swpNoActivate)
	if b.desired.Load() {
		_, _, _ = procShowWindow.Call(hwnd, swShowNoActivate)
	}

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func bannerWndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch uint32(msg) {
	case wmAppBannerVisible:
		cmd := uintptr(swHide)
		if wParam != 0 {
			cmd = swShowNoActivate
		}
		_, _, _ = procShowWindow.Call(hwnd, cmd)
		return 0
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc winRect
		_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		// 醒目深红色 #CF1322 (COLORREF 为 0x00BBGGRR)
		brush, _, _ := procCreateSolidBrush.Call(uintptr(0x002213CF))
		_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), brush)
		_, _, _ = procDeleteObject.Call(brush)
		_, _, _ = procSetBkMode.Call(hdc, gdiTransparent)
		_, _, _ = procSetTextColor.Call(hdc, uintptr(0x00FFFFFF))
		text, _ := windows.UTF16FromString("IT 运维管理员正在远程协助本机")
		if len(text) > 1 {
			_, _, _ = procDrawTextW.Call(
				hdc,
				uintptr(unsafe.Pointer(&text[0])),
				uintptr(len(text)-1),
				uintptr(unsafe.Pointer(&rc)),
				dtCenter|dtVCenter|dtSingleLine,
			)
		}
		_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return ret
}

//go:build windows

package remote

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"sort"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	smXVirtualScreen   = 76
	smYVirtualScreen   = 77
	smCXVirtualScreen  = 78
	smCYVirtualScreen  = 79
	monitorInfoPrimary = 0x00000001
	srcCopy            = 0x00CC0020
	biRGB              = 0
	dibRGBColors       = 0
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	dpiAwarenessPerMonitorV2 = ^uintptr(3)
)

var (
	modUser32                       = windows.NewLazySystemDLL("user32.dll")
	modGdi32                        = windows.NewLazySystemDLL("gdi32.dll")
	procGetDC                       = modUser32.NewProc("GetDC")
	procReleaseDC                   = modUser32.NewProc("ReleaseDC")
	procGetSystemMetrics            = modUser32.NewProc("GetSystemMetrics")
	procEnumDisplayMonitors         = modUser32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW             = modUser32.NewProc("GetMonitorInfoW")
	procSetThreadDpiAwarenessCtx    = modUser32.NewProc("SetThreadDpiAwarenessContext")
	procCreateCompatibleDC          = modGdi32.NewProc("CreateCompatibleDC")
	procDeleteDC                    = modGdi32.NewProc("DeleteDC")
	procCreateCompatibleBitmap      = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject                = modGdi32.NewProc("SelectObject")
	procDeleteObject                = modGdi32.NewProc("DeleteObject")
	procBitBlt                      = modGdi32.NewProc("BitBlt")
	procGetDIBits                   = modGdi32.NewProc("GetDIBits")
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type bitmapInfo struct {
	BmiHeader bitmapInfoHeader
	BmiColors [1]uint32
}

var (
	enumMonMu      sync.Mutex
	enumMonOnce    sync.Once
	enumMonCB      uintptr
	enumMonResults []MonitorInfo
)

func initEnumMonitorCallback() {
	enumMonOnce.Do(func() {
		enumMonCB = syscall.NewCallback(func(hMonitor, hdc, lprc, dwData uintptr) uintptr {
			var mi monitorInfo
			mi.CbSize = uint32(unsafe.Sizeof(mi))
			r, _, _ := procGetMonitorInfoW.Call(hMonitor, uintptr(unsafe.Pointer(&mi)))
			if r != 0 {
				enumMonResults = append(enumMonResults, MonitorInfo{
					Primary: mi.DwFlags&monitorInfoPrimary != 0,
					Region: ScreenRegion{
						X:      int(mi.RcMonitor.Left),
						Y:      int(mi.RcMonitor.Top),
						Width:  int(mi.RcMonitor.Right - mi.RcMonitor.Left),
						Height: int(mi.RcMonitor.Bottom - mi.RcMonitor.Top),
					},
				})
			}
			return 1
		})
	})
}

func enterPerMonitorDPI() func() {
	if procSetThreadDpiAwarenessCtx.Find() != nil {
		return func() {}
	}
	prev, _, _ := procSetThreadDpiAwarenessCtx.Call(dpiAwarenessPerMonitorV2)
	if prev == 0 {
		return func() {}
	}
	return func() {
		_, _, _ = procSetThreadDpiAwarenessCtx.Call(prev)
	}
}

// VirtualScreenRegion 返回跨越全部物理显示器的虚拟屏幕边界。
func VirtualScreenRegion() ScreenRegion {
	restore := enterPerMonitorDPI()
	defer restore()
	x, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	y, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	return ScreenRegion{
		X:      int(int32(x)),
		Y:      int(int32(y)),
		Width:  int(int32(w)),
		Height: int(int32(h)),
	}
}

// EnumMonitors 枚举当前全部物理显示器（主屏排首位，其余按坐标顺序）。
func EnumMonitors() []MonitorInfo {
	restore := enterPerMonitorDPI()
	defer restore()

	initEnumMonitorCallback()
	enumMonMu.Lock()
	enumMonResults = enumMonResults[:0]
	_, _, _ = procEnumDisplayMonitors.Call(0, 0, enumMonCB, 0)
	out := make([]MonitorInfo, len(enumMonResults))
	copy(out, enumMonResults)
	enumMonMu.Unlock()

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Primary != out[j].Primary {
			return out[i].Primary
		}
		if out[i].Region.X != out[j].Region.X {
			return out[i].Region.X < out[j].Region.X
		}
		return out[i].Region.Y < out[j].Region.Y
	})
	for i := range out {
		out[i].Index = i
	}
	return out
}

// LocalCapturer 基于纯 Go Win32 GDI 实现多屏截屏与 JPEG 压缩（零 CGO）。
type LocalCapturer struct{}

// CaptureMonitorJPEG 截取指定显示器（monitorIdx < 0 取主屏，若无物理屏列表回退虚拟屏）并编码为 JPEG。
func (LocalCapturer) CaptureMonitorJPEG(monitorIdx, quality, maxWidth int) (*CaptureResult, error) {
	restore := enterPerMonitorDPI()
	defer restore()

	mons := EnumMonitors()
	monCount := len(mons)
	var region ScreenRegion
	resolvedIdx := 0
	if monCount == 0 {
		region = VirtualScreenRegion()
		monCount = 1
	} else {
		if monitorIdx < 0 || monitorIdx >= monCount {
			monitorIdx = 0
		}
		resolvedIdx = monitorIdx
		region = mons[monitorIdx].Region
	}
	if region.Width <= 0 || region.Height <= 0 {
		return nil, errors.New("当前会话无可用桌面画面（可能处于锁屏或 Session 0）")
	}

	rgba, err := captureRegionRGBA(region)
	if err != nil {
		return nil, err
	}
	img := image.Image(rgba)
	outW, outH := region.Width, region.Height
	if maxWidth > 0 && region.Width > maxWidth {
		outW = maxWidth
		outH = int(int64(region.Height) * int64(maxWidth) / int64(region.Width))
		if outH < 1 {
			outH = 1
		}
		img = resizeRGBABilinear(rgba, outW, outH)
	}
	if quality <= 0 || quality > 100 {
		quality = 65
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("编码 JPEG 失败: %w", err)
	}
	return &CaptureResult{
		JPEG:         buf.Bytes(),
		Width:        outW,
		Height:       outH,
		MonitorIndex: resolvedIdx,
		MonitorCount: monCount,
		Region:       region,
	}, nil
}

// CaptureSnapshot 为设备墙按需抓取一张轻量 16:10 缩略图 JPEG（默认最大宽 640，质量 55）。
func CaptureSnapshot(quality, maxWidth int) (*CaptureResult, error) {
	if quality <= 0 {
		quality = 55
	}
	if maxWidth <= 0 {
		maxWidth = 640
	}
	return (LocalCapturer{}).CaptureMonitorJPEG(0, quality, maxWidth)
}

func captureRegionRGBA(region ScreenRegion) (*image.RGBA, error) {
	screenDC, _, _ := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, errors.New("GetDC 获取桌面设备上下文失败")
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, _ := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, errors.New("CreateCompatibleDC 失败")
	}
	defer procDeleteDC.Call(memDC)

	hBmp, _, _ := procCreateCompatibleBitmap.Call(screenDC, uintptr(region.Width), uintptr(region.Height))
	if hBmp == 0 {
		return nil, errors.New("CreateCompatibleBitmap 失败")
	}
	defer procDeleteObject.Call(hBmp)

	oldObj, _, _ := procSelectObject.Call(memDC, hBmp)
	defer procSelectObject.Call(memDC, oldObj)

	r, _, _ := procBitBlt.Call(
		memDC,
		0, 0,
		uintptr(region.Width), uintptr(region.Height),
		screenDC,
		uintptr(int32(region.X)), uintptr(int32(region.Y)),
		srcCopy,
	)
	if r == 0 {
		return nil, errors.New("GDI BitBlt 截屏失败（可能处于 UAC 安全桌面或锁屏状态）")
	}

	var bi bitmapInfo
	bi.BmiHeader = bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(region.Width),
		BiHeight:      -int32(region.Height), // 负值表示自顶向下扫描行
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	pix := make([]byte, region.Width*region.Height*4)
	rows, _, _ := procGetDIBits.Call(
		memDC,
		hBmp,
		0,
		uintptr(region.Height),
		uintptr(unsafe.Pointer(&pix[0])),
		uintptr(unsafe.Pointer(&bi)),
		dibRGBColors,
	)
	if int(rows) != region.Height {
		return nil, fmt.Errorf("GetDIBits 读取像素行不足: %d/%d", rows, region.Height)
	}

	// BGRA -> RGBA 原地置换并固定不透明 Alpha
	for i := 0; i+3 < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
		pix[i+3] = 255
	}
	return &image.RGBA{
		Pix:    pix,
		Stride: region.Width * 4,
		Rect:   image.Rect(0, 0, region.Width, region.Height),
	}, nil
}

func resizeRGBABilinear(src *image.RGBA, dstW, dstH int) *image.RGBA {
	srcW := src.Rect.Dx()
	srcH := src.Rect.Dy()
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	scaleX := float64(srcW) / float64(dstW)
	scaleY := float64(srcH) / float64(dstH)

	for dy := 0; dy < dstH; dy++ {
		sy := (float64(dy)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		y0 := int(sy)
		y1 := y0 + 1
		if y1 >= srcH {
			y1 = srcH - 1
		}
		fy := sy - float64(y0)

		for dx := 0; dx < dstW; dx++ {
			sx := (float64(dx)+0.5)*scaleX - 0.5
			if sx < 0 {
				sx = 0
			}
			x0 := int(sx)
			x1 := x0 + 1
			if x1 >= srcW {
				x1 = srcW - 1
			}
			fx := sx - float64(x0)

			o00 := y0*src.Stride + x0*4
			o10 := y0*src.Stride + x1*4
			o01 := y1*src.Stride + x0*4
			o11 := y1*src.Stride + x1*4
			do := dy*dst.Stride + dx*4

			for c := 0; c < 3; c++ {
				top := float64(src.Pix[o00+c])*(1-fx) + float64(src.Pix[o10+c])*fx
				bot := float64(src.Pix[o01+c])*(1-fx) + float64(src.Pix[o11+c])*fx
				v := top*(1-fy) + bot*fy + 0.5
				if v < 0 {
					v = 0
				} else if v > 255 {
					v = 255
				}
				dst.Pix[do+c] = byte(v)
			}
			dst.Pix[do+3] = 255
		}
	}
	return dst
}

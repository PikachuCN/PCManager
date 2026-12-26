//go:build windows

package remote

import (
	"errors"
	"math"
	"unicode/utf16"
	"unsafe"
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseEventfMove        = 0x0001
	mouseEventfLeftDown    = 0x0002
	mouseEventfLeftUp      = 0x0004
	mouseEventfRightDown   = 0x0008
	mouseEventfRightUp     = 0x0010
	mouseEventfMiddleDown  = 0x0020
	mouseEventfMiddleUp    = 0x0040
	mouseEventfWheel       = 0x0800
	mouseEventfVirtualDesk = 0x4000
	mouseEventfAbsolute    = 0x8000

	keyEventfKeyUp   = 0x0002
	keyEventfUnicode = 0x0004
)

var procSendInput = modUser32.NewProc("SendInput")

// Win32 64 位 INPUT 联合体布局（共 40 字节：type 4B + padding 4B + union 32B）。
type mouseInputStruct struct {
	Type        uint32
	_           uint32
	Dx          int32
	Dy          int32
	MouseData   uint32
	DwFlags     uint32
	Time        uint32
	_           uint32
	DwExtraInfo uintptr
}

type keybdInputStruct struct {
	Type        uint32
	_           uint32
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	_           uint32
	DwExtraInfo uintptr
	_           [8]byte // 与 MOUSEINPUT 对齐至相同大小
}

// LocalInputInjector 通过 Win32 SendInput 注入远程协助键鼠输入事件。
type LocalInputInjector struct{}

// InjectInput 将远程协助控制事件注入当前交互桌面。
func (LocalInputInjector) InjectInput(ev InputEvent, region ScreenRegion) error {
	switch ev.Type {
	case "move":
		return sendMouse(mouseEventfMove|mouseEventfAbsolute|mouseEventfVirtualDesk, ev.X, ev.Y, 0, region)
	case "down":
		return sendMouseButton(ev.X, ev.Y, ev.Button, true, region)
	case "up":
		return sendMouseButton(ev.X, ev.Y, ev.Button, false, region)
	case "dblclick":
		if err := sendMouseButton(ev.X, ev.Y, ev.Button, true, region); err != nil {
			return err
		}
		if err := sendMouseButton(ev.X, ev.Y, ev.Button, false, region); err != nil {
			return err
		}
		if err := sendMouseButton(ev.X, ev.Y, ev.Button, true, region); err != nil {
			return err
		}
		return sendMouseButton(ev.X, ev.Y, ev.Button, false, region)
	case "wheel":
		return sendMouse(mouseEventfMove|mouseEventfAbsolute|mouseEventfVirtualDesk|mouseEventfWheel, ev.X, ev.Y, uint32(ev.Delta), region)
	case "key":
		flags := uint32(0)
		if !ev.Down {
			flags = keyEventfKeyUp
		}
		return sendKey(ev.VK, 0, flags)
	case "char":
		for _, unit := range utf16.Encode([]rune(ev.Char)) {
			if err := sendKey(0, unit, keyEventfUnicode); err != nil {
				return err
			}
			if err := sendKey(0, unit, keyEventfUnicode|keyEventfKeyUp); err != nil {
				return err
			}
		}
		return nil
	default:
		return nil
	}
}

func sendMouseButton(x, y float64, button string, down bool, region ScreenRegion) error {
	var btnFlag uint32
	switch button {
	case "right":
		if down {
			btnFlag = mouseEventfRightDown
		} else {
			btnFlag = mouseEventfRightUp
		}
	case "middle":
		if down {
			btnFlag = mouseEventfMiddleDown
		} else {
			btnFlag = mouseEventfMiddleUp
		}
	default:
		if down {
			btnFlag = mouseEventfLeftDown
		} else {
			btnFlag = mouseEventfLeftUp
		}
	}
	return sendMouse(mouseEventfMove|mouseEventfAbsolute|mouseEventfVirtualDesk|btnFlag, x, y, 0, region)
}

func sendMouse(flags uint32, nx, ny float64, data uint32, region ScreenRegion) error {
	restore := enterPerMonitorDPI()
	defer restore()

	v := VirtualScreenRegion()
	if v.Width <= 0 {
		v.Width = 1
	}
	if v.Height <= 0 {
		v.Height = 1
	}
	if region.Width <= 0 || region.Height <= 0 {
		region = v
	}
	nx = clamp01(nx)
	ny = clamp01(ny)
	absX := float64(region.X) + nx*float64(region.Width)
	absY := float64(region.Y) + ny*float64(region.Height)

	dx := int32(math.Round((absX - float64(v.X)) / float64(v.Width) * 65535.0))
	dy := int32(math.Round((absY - float64(v.Y)) / float64(v.Height) * 65535.0))

	in := mouseInputStruct{
		Type:      inputMouse,
		Dx:        dx,
		Dy:        dy,
		MouseData: data,
		DwFlags:   flags,
	}
	sent, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if sent != 1 {
		return errors.New("SendInput 鼠标注入失败")
	}
	return nil
}

func sendKey(vk, scan uint16, flags uint32) error {
	in := keybdInputStruct{
		Type:    inputKeyboard,
		WVk:     vk,
		WScan:   scan,
		DwFlags: flags,
	}
	sent, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
	if sent != 1 {
		return errors.New("SendInput 键盘注入失败")
	}
	return nil
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

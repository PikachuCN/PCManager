package remote

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"strings"
	"sync"
	"time"
)

// 0x02 DESKTOP_STREAM 内部二进制帧类型常量。
const (
	FrameTypeVideo   byte = 0x01 // [1B type][4B len][8B header: w(2B) h(2B) monIdx(1B) monCount(1B) rsv(2B) + JPEG]
	FrameTypeControl byte = 0x02 // [1B type][4B len][UTF-8 JSON ControlPacket]
)

const (
	DesktopVideoHeaderLen = 8
	MaxDesktopFrameLen    = 16 * 1024 * 1024
)

// WriteDesktopFrame 向桌面流写入 [1B type][4B uint32 BE len][payload]。
func WriteDesktopFrame(w io.Writer, frameType byte, payload []byte) error {
	if len(payload) > MaxDesktopFrameLen {
		return fmt.Errorf("desktop frame too large: %d", len(payload))
	}
	var hdr [5]byte
	hdr[0] = frameType
	binary.BigEndian.PutUint32(hdr[1:5], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) == 0 {
		return nil
	}
	_, err := w.Write(payload)
	return err
}

// ReadDesktopFrame 从桌面流读取 [1B type][4B uint32 BE len][payload]。
func ReadDesktopFrame(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(hdr[1:5])
	if n > MaxDesktopFrameLen {
		return 0, nil, fmt.Errorf("invalid desktop frame size: %d", n)
	}
	payload := make([]byte, n)
	if n > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return 0, nil, err
		}
	}
	return hdr[0], payload, nil
}

// EncodeVideoPayload 将截屏结果打包为 [8B header w/h/monIdx/monCount/rsv + JPEG]。
func EncodeVideoPayload(res *CaptureResult) ([]byte, error) {
	if res == nil || len(res.JPEG) == 0 {
		return nil, errors.New("empty capture result")
	}
	out := make([]byte, DesktopVideoHeaderLen+len(res.JPEG))
	binary.BigEndian.PutUint16(out[0:2], uint16(res.Width))
	binary.BigEndian.PutUint16(out[2:4], uint16(res.Height))
	out[4] = byte(res.MonitorIndex)
	out[5] = byte(res.MonitorCount)
	binary.BigEndian.PutUint16(out[6:8], 0)
	copy(out[8:], res.JPEG)
	return out, nil
}

// DecodeVideoPayload 解析 [8B header + JPEG] 视频帧载荷。
func DecodeVideoPayload(payload []byte) (width, height, monIdx, monCount int, jpegData []byte, err error) {
	if len(payload) <= DesktopVideoHeaderLen {
		return 0, 0, 0, 0, nil, errors.New("video payload shorter than 8-byte header")
	}
	width = int(binary.BigEndian.Uint16(payload[0:2]))
	height = int(binary.BigEndian.Uint16(payload[2:4]))
	monIdx = int(payload[4])
	monCount = int(payload[5])
	return width, height, monIdx, monCount, payload[8:], nil
}

// DesktopSessionOptions 配置一次按需 0x02 实时桌面协助会话。
type DesktopSessionOptions struct {
	Capturer    Capturer
	Injector    InputInjector
	Banner      BannerController
	ForceBanner bool
	InitialFPS  int
	Quality     int
	MaxWidth    int
}

// ServeDesktopStream 在 0x02 DESKTOP_STREAM 上运行按需抓屏与控制事件循环。
// 严格遵守透明合规红线：
// - 默认只读 observe 模式不显示提示条（除非全局 ForceBanner 为 true）
// - 切换为 control 模式时立即展示置顶半透明提示条
// - 流关闭或上下文取消时立即停止抓屏并销毁/隐藏提示条。
func ServeDesktopStream(ctx context.Context, stream io.ReadWriteCloser, opts DesktopSessionOptions) {
	if opts.Capturer == nil {
		opts.Capturer = LocalCapturer{}
	}
	if opts.Injector == nil {
		opts.Injector = LocalInputInjector{}
	}
	if opts.Banner == nil {
		opts.Banner = DefaultBanner()
	}
	if opts.InitialFPS <= 0 || opts.InitialFPS > 20 {
		opts.InitialFPS = 8
	}
	if opts.Quality <= 0 || opts.Quality > 100 {
		opts.Quality = 60
	}
	if opts.MaxWidth <= 0 {
		opts.MaxWidth = 1440
	}

	sessCtx, cancel := context.WithCancel(ctx)
	defer func() {
		cancel()
		opts.Banner.SetVisible(false)
		_ = stream.Close()
	}()

	var (
		mu          sync.Mutex
		mode        = "observe"
		monitorIdx  = 0
		quality     = opts.Quality
		maxWidth    = opts.MaxWidth
		fps         = opts.InitialFPS
		lastRegion  ScreenRegion
		lastHash    uint64
		forceRedraw = true
		writeMu     sync.Mutex
	)

	if opts.ForceBanner {
		opts.Banner.SetVisible(true)
	}

	// 读控制通道：接收模式切换、切屏、画质、键鼠事件
	go func() {
		defer cancel()
		for {
			ftype, payload, err := ReadDesktopFrame(stream)
			if err != nil {
				return
			}
			if ftype != FrameTypeControl {
				continue
			}
			var pkt ControlPacket
			if err := json.Unmarshal(payload, &pkt); err != nil {
				continue
			}
			switch pkt.Type {
			case "stop":
				return
			case "start", "config":
				mu.Lock()
				if pkt.Mode == "control" {
					mode = "control"
				} else if pkt.Mode == "observe" {
					mode = "observe"
				}
				if pkt.Monitor != nil {
					monitorIdx = *pkt.Monitor
				} else if pkt.MonitorIndex > 0 {
					monitorIdx = pkt.MonitorIndex
				}
				if pkt.Quality >= 10 && pkt.Quality <= 100 {
					quality = pkt.Quality
				}
				if pkt.FPS >= 1 && pkt.FPS <= 30 {
					fps = pkt.FPS
				}
				if pkt.MaxWidth >= 320 && pkt.MaxWidth <= 3840 {
					maxWidth = pkt.MaxWidth
				}
				forceRedraw = true
				isControl := mode == "control"
				mu.Unlock()
				opts.Banner.SetVisible(isControl || opts.ForceBanner)
			case "mode", "set_mode":
				mu.Lock()
				if pkt.Mode == "control" {
					mode = "control"
				} else {
					mode = "observe"
				}
				isControl := mode == "control"
				mu.Unlock()
				opts.Banner.SetVisible(isControl || opts.ForceBanner)
			case "switch_monitor":
				mu.Lock()
				if pkt.Monitor != nil {
					monitorIdx = *pkt.Monitor
				} else {
					monitorIdx = pkt.MonitorIndex
				}
				forceRedraw = true
				mu.Unlock()
			case "set_quality":
				mu.Lock()
				if pkt.Quality >= 10 && pkt.Quality <= 100 {
					quality = pkt.Quality
				}
				if pkt.FPS >= 1 && pkt.FPS <= 30 {
					fps = pkt.FPS
				}
				if pkt.MaxWidth >= 320 && pkt.MaxWidth <= 3840 {
					maxWidth = pkt.MaxWidth
				}
				forceRedraw = true
				mu.Unlock()
			case "mouse":
				mu.Lock()
				canControl := mode == "control"
				reg := lastRegion
				mu.Unlock()
				if canControl {
					_ = opts.Injector.InjectInput(InputEvent{
						Type:   pkt.Action,
						X:      pkt.X,
						Y:      pkt.Y,
						Button: pkt.Button,
						Delta:  pkt.Delta,
					}, reg)
				}
			case "key", "keyboard":
				mu.Lock()
				canControl := mode == "control"
				reg := lastRegion
				mu.Unlock()
				if canControl {
					if pkt.Action == "char" && pkt.Char != "" {
						_ = opts.Injector.InjectInput(InputEvent{
							Type: "char",
							Char: pkt.Char,
						}, reg)
					} else if pkt.VK > 0 {
						_ = opts.Injector.InjectInput(InputEvent{
							Type: "key",
							VK:   pkt.VK,
							Down: pkt.Action != "up",
						}, reg)
					}
				}
			case "hotkey":
				mu.Lock()
				canControl := mode == "control"
				reg := lastRegion
				mu.Unlock()
				if canControl {
					injectHotkeyCombo(opts.Injector, pkt.Combo, reg)
				}
			case "clipboard":
				mu.Lock()
				canControl := mode == "control"
				reg := lastRegion
				mu.Unlock()
				if canControl && pkt.Text != "" {
					_ = opts.Injector.InjectInput(InputEvent{
						Type: "char",
						Char: pkt.Text,
					}, reg)
				}
			case "input":
				mu.Lock()
				canControl := mode == "control"
				reg := lastRegion
				mu.Unlock()
				if canControl && pkt.Input != nil {
					_ = opts.Injector.InjectInput(*pkt.Input, reg)
				}
			}
		}
	}()

	// 写视频帧循环：按当前 FPS 抓拍，静止画面跳过重复传输
	for {
		mu.Lock()
		curMon := monitorIdx
		curQ := quality
		curW := maxWidth
		curFPS := fps
		redraw := forceRedraw
		mu.Unlock()

		res, err := opts.Capturer.CaptureMonitorJPEG(curMon, curQ, curW)
		if err == nil && res != nil && len(res.JPEG) > 0 {
			h := hashBytes(res.JPEG)
			mu.Lock()
			lastRegion = res.Region
			changed := redraw || h != lastHash
			if changed {
				lastHash = h
				forceRedraw = false
			}
			mu.Unlock()
			if changed {
				if vp, err := EncodeVideoPayload(res); err == nil {
					writeMu.Lock()
					wErr := WriteDesktopFrame(stream, FrameTypeVideo, vp)
					writeMu.Unlock()
					if wErr != nil {
						return
					}
				}
			}
		}

		interval := time.Second / time.Duration(curFPS)
		select {
		case <-sessCtx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func hashBytes(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

// injectHotkeyCombo 将前端/服务端下发的组合快捷键转换为对应 Win32 虚拟键按下/释放序列。
func injectHotkeyCombo(inj InputInjector, combo string, region ScreenRegion) {
	if inj == nil {
		return
	}
	const (
		vkTab   uint16 = 0x09
		vkShift uint16 = 0x10
		vkCtrl  uint16 = 0x11
		vkAlt   uint16 = 0x12
		vkEsc   uint16 = 0x1B
		vkDel   uint16 = 0x2E
		vkD     uint16 = 0x44
		vkL     uint16 = 0x4C
		vkLWin  uint16 = 0x5B
	)
	var seq []uint16
	switch strings.ToLower(strings.TrimSpace(combo)) {
	case "taskmgr":
		seq = []uint16{vkCtrl, vkShift, vkEsc}
	case "alt_tab":
		seq = []uint16{vkAlt, vkTab}
	case "win_d":
		seq = []uint16{vkLWin, vkD}
	case "lock":
		seq = []uint16{vkLWin, vkL}
	case "ctrl_alt_del":
		seq = []uint16{vkCtrl, vkAlt, vkDel}
	default:
		return
	}
	for _, vk := range seq {
		_ = inj.InjectInput(InputEvent{Type: "key", VK: vk, Down: true}, region)
	}
	for i := len(seq) - 1; i >= 0; i-- {
		_ = inj.InjectInput(InputEvent{Type: "key", VK: seq[i], Down: false}, region)
	}
}

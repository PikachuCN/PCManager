package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"sync"
	"testing"
	"time"
)

type mockCapturer struct{}

func (mockCapturer) CaptureMonitorJPEG(monIdx, quality, maxWidth int) (*CaptureResult, error) {
	return &CaptureResult{
		JPEG:         []byte{0xFF, 0xD8, 0xFF, 0xE0, byte(monIdx), byte(quality)},
		Width:        1280,
		Height:       720,
		MonitorIndex: monIdx,
		MonitorCount: 2,
		Region:       ScreenRegion{X: 0, Y: 0, Width: 1920, Height: 1080},
	}, nil
}

type mockInjector struct {
	mu     sync.Mutex
	events []InputEvent
}

func (m *mockInjector) InjectInput(ev InputEvent, _ ScreenRegion) error {
	m.mu.Lock()
	m.events = append(m.events, ev)
	m.mu.Unlock()
	return nil
}

func (m *mockInjector) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.events)
}

type mockBanner struct {
	mu      sync.Mutex
	history []bool
}

func (b *mockBanner) SetVisible(v bool) {
	b.mu.Lock()
	b.history = append(b.history, v)
	b.mu.Unlock()
}

func (b *mockBanner) last() (bool, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.history) == 0 {
		return false, 0
	}
	return b.history[len(b.history)-1], len(b.history)
}

func TestDesktopVideoFrameCodecAndControlBannerLifecycle(t *testing.T) {
	res := &CaptureResult{
		JPEG:         []byte{0xFF, 0xD8, 0xFF, 0xD9},
		Width:        1600,
		Height:       900,
		MonitorIndex: 1,
		MonitorCount: 2,
	}
	vp, err := EncodeVideoPayload(res)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteDesktopFrame(&buf, FrameTypeVideo, vp); err != nil {
		t.Fatal(err)
	}
	ft, payload, err := ReadDesktopFrame(&buf)
	if err != nil || ft != FrameTypeVideo {
		t.Fatalf("ReadDesktopFrame 失败: ft=%d err=%v", ft, err)
	}
	w, h, mIdx, mCnt, jpg, err := DecodeVideoPayload(payload)
	if err != nil || w != 1600 || h != 900 || mIdx != 1 || mCnt != 2 || !bytes.Equal(jpg, res.JPEG) {
		t.Fatalf("DecodeVideoPayload 不匹配: w=%d h=%d idx=%d cnt=%d err=%v", w, h, mIdx, mCnt, err)
	}

	// 端到端流测试：observe 模式不弹提示条且拒绝输入；切 control 弹提示条并注入输入；关流立刻销毁提示条
	clientConn, serverConn := net.Pipe()
	inj := &mockInjector{}
	ban := &mockBanner{}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ServeDesktopStream(ctx, clientConn, DesktopSessionOptions{
			Capturer:   mockCapturer{},
			Injector:   inj,
			Banner:     ban,
			InitialFPS: 15,
		})
	}()

	// 1. 收到首帧视频
	ft, rawFrame, err := ReadDesktopFrame(serverConn)
	if err != nil || ft != FrameTypeVideo {
		t.Fatalf("未收到首帧视频: ft=%d err=%v", ft, err)
	}
	if w, h, _, mCnt, _, err := DecodeVideoPayload(rawFrame); err != nil || w != 1280 || h != 720 || mCnt != 2 {
		t.Fatalf("首帧解析异常: w=%d h=%d cnt=%d err=%v", w, h, mCnt, err)
	}

	// 2. 在默认 observe 模式下发送鼠标事件 -> 必须被丢弃且提示条不可见
	mouseCtrl, _ := json.Marshal(ControlPacket{Type: "mouse", Action: "down", X: 0.5, Y: 0.5, Button: "left"})
	_ = WriteDesktopFrame(serverConn, FrameTypeControl, mouseCtrl)
	time.Sleep(80 * time.Millisecond)
	if inj.count() != 0 {
		t.Fatalf("observe 模式不应注入输入事件，实际 %d", inj.count())
	}
	if vis, _ := ban.last(); vis {
		t.Fatal("observe 模式不应显示控制提示条")
	}

	// 3. 切换为 control 模式 -> 立即显示提示条，验证鼠标 + key/char + hotkey 组合键全部正常注入
	ctrlMode, _ := json.Marshal(ControlPacket{Type: "mode", Mode: "control"})
	_ = WriteDesktopFrame(serverConn, FrameTypeControl, ctrlMode)
	time.Sleep(60 * time.Millisecond)
	if vis, _ := ban.last(); !vis {
		t.Fatal("进入 control 模式后必须立即显示顶部提示条")
	}
	_ = WriteDesktopFrame(serverConn, FrameTypeControl, mouseCtrl)
	charPkt, _ := json.Marshal(ControlPacket{Type: "key", Action: "char", Char: "a"})
	_ = WriteDesktopFrame(serverConn, FrameTypeControl, charPkt)
	hotkeyPkt, _ := json.Marshal(ControlPacket{Type: "hotkey", Combo: "taskmgr"})
	_ = WriteDesktopFrame(serverConn, FrameTypeControl, hotkeyPkt)
	time.Sleep(100 * time.Millisecond)
	// 1 mouse + 1 char + 6 hotkey key events (Ctrl+Shift+Esc down & up) = 8
	if inj.count() != 8 {
		t.Fatalf("control 模式应注入 8 次事件（1 mouse + 1 char + 6 taskmgr keys），实际 %d", inj.count())
	}

	// 4. 服务端关闭流 -> 客户端立刻退出抓屏循环并将提示条置为不可见
	_ = serverConn.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		cancel()
		t.Fatal("关闭桌面流后 ServeDesktopStream 未及时退出")
	}
	cancel()
	if vis, _ := ban.last(); vis {
		t.Fatal("流关闭后未隐藏/销毁顶部提示条")
	}
}

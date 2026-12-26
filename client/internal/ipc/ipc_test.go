package ipc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestIPCFrameEncodeDecodeRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	orig := &Message{
		ID:      "req-42",
		Kind:    KindRequest,
		Action:  ActionCaptureSnapshot,
		Payload: json.RawMessage(`{"quality":60,"maxWidth":640}`),
		OK:      true,
	}
	if err := WriteFrame(&buf, orig); err != nil {
		t.Fatalf("WriteFrame 失败: %v", err)
	}
	got, err := ReadFrame(&buf)
	if err != nil {
		t.Fatalf("ReadFrame 失败: %v", err)
	}
	if got.ID != orig.ID || got.Kind != orig.Kind || got.Action != orig.Action || !got.OK {
		t.Fatalf("帧字段还原不一致: got=%+v orig=%+v", got, orig)
	}
	if string(got.Payload) != string(orig.Payload) {
		t.Fatalf("Payload 不一致: got=%s orig=%s", got.Payload, orig.Payload)
	}

	// 零长度帧必须被拒绝
	var bad bytes.Buffer
	bad.Write([]byte{0, 0, 0, 0})
	if _, err := ReadFrame(&bad); err == nil {
		t.Fatal("零长度 IPC 帧应返回错误")
	}
}

func TestNamedPipeBidirectionalRPC(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Named Pipe 双向回环仅在 Windows 上执行")
	}

	pipeName := fmt.Sprintf(`\\.\pipe\PCManagerAgentIPC_Test_%d_%d`, os.Getpid(), time.Now().UnixNano())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := NewServer(pipeName, func(action string, payload json.RawMessage) (any, error) {
		if action == ActionGetStatus {
			return map[string]any{"online": true, "version": "test-1.0"}, nil
		}
		return nil, fmt.Errorf("unexpected service action: %s", action)
	})
	go func() { _ = srv.Serve(ctx) }()
	time.Sleep(100 * time.Millisecond)

	cli := NewClient(pipeName, func(action string, payload json.RawMessage) (any, error) {
		if action == ActionCaptureSnapshot {
			return map[string]any{"width": 640, "height": 400}, nil
		}
		return nil, fmt.Errorf("unexpected tray action: %s", action)
	})
	if err := cli.Connect(ctx, 2*time.Second); err != nil {
		t.Fatalf("连接测试命名管道失败: %v", err)
	}
	defer cli.Close()

	// 等待服务端注册活跃连接
	deadline := time.Now().Add(2 * time.Second)
	for !srv.HasActiveTray() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if !srv.HasActiveTray() {
		t.Fatal("服务端未检测到活跃托盘管道连接")
	}

	// 1. Tray -> Service RPC
	rawSvc, err := cli.CallService(ctx, ActionGetStatus, nil)
	if err != nil {
		t.Fatalf("CallService 失败: %v", err)
	}
	var st map[string]any
	if err := json.Unmarshal(rawSvc, &st); err != nil || st["online"] != true {
		t.Fatalf("CallService 返回异常: %s", string(rawSvc))
	}

	// 2. Service -> Tray RPC
	rawTray, err := srv.CallTray(ctx, ActionCaptureSnapshot, map[string]int{"quality": 55})
	if err != nil {
		t.Fatalf("CallTray 失败: %v", err)
	}
	var snap map[string]any
	if err := json.Unmarshal(rawTray, &snap); err != nil || int(snap["width"].(float64)) != 640 {
		t.Fatalf("CallTray 返回异常: %s", string(rawTray))
	}
}

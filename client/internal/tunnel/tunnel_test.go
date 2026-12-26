package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xtaci/smux"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/remote"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

func TestRPCFrameRoundTripAndWSURLBuilder(t *testing.T) {
	var buf bytes.Buffer
	orig := &RPCFrame{
		ID:      "rpc-1",
		Type:    "request",
		Action:  ActionCaptureSnapshot,
		Payload: json.RawMessage(`{"quality":60}`),
		OK:      true,
	}
	if err := WriteRPCFrame(&buf, orig); err != nil {
		t.Fatal(err)
	}
	got, err := ReadRPCFrame(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != orig.ID || got.Action != orig.Action || string(got.Payload) != string(orig.Payload) {
		t.Fatalf("RPCFrame 不一致: %+v", got)
	}

	wsU, err := BuildTunnelWSURL("https://ops.example.com:8443/")
	if err != nil || wsU != "wss://ops.example.com:8443/api/v1/agent/tunnel" {
		t.Fatalf("BuildTunnelWSURL 异常: %q err=%v", wsU, err)
	}
}

func TestSmuxV2ClientLoopbackEnrollRPCAndDesktopStream(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var (
		mu              sync.Mutex
		gotHeartbeat    bool
		gotSnapshotAck  bool
		gotNetDiagAck   bool
		gotDesktopVid   bool
		gotEventHandled bool
		gotBrandEvent   string
		brandCallbacks  []string
		tunnelHeaders   http.Header
	)
	doneCh := make(chan struct{})
	hbBrandDone := make(chan struct{})
	var hbBrandOnce sync.Once

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/agent/enroll":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["enrollmentToken"] != "ENROLL-TEST" || req["hardwareUuid"] == "" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			// 刻意返回数字型 deviceId（与 Go Server GORM uint 主键 100% 对齐）并附带企业定制品牌名
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code": 0,
				"data": map[string]any{
					"deviceId":       42,
					"deviceSecret":   "pcm_secret_loopback",
					"groupName":      "研发部",
					"agentBrandName": "星辰桌面管家",
				},
			})

		case "/api/v1/agent/tunnel":
			mu.Lock()
			tunnelHeaders = r.Header.Clone()
			mu.Unlock()
			if r.Header.Get("X-Device-ID") != "42" || r.Header.Get("X-Device-Secret") != "pcm_secret_loopback" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			ws, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer ws.Close()

			cfg := smux.DefaultConfig()
			cfg.Version = 2
			sess, err := smux.Server(NewWSNetConn(ws), cfg)
			if err != nil {
				return
			}
			defer sess.Close()

			// 1. 接受客户端打开的 0x01 CONTROL_RPC 流并读取首条 heartbeat request，回复带最新品牌名的 ACK
			ctrlStream, err := sess.AcceptStream()
			if err != nil {
				return
			}
			var kind [1]byte
			if _, err := io.ReadFull(ctrlStream, kind[:]); err != nil || kind[0] != StreamControlRPC {
				return
			}
			hbFrame, err := ReadRPCFrame(ctrlStream)
			if err == nil && hbFrame.Action == ActionHeartbeat {
				mu.Lock()
				gotHeartbeat = true
				mu.Unlock()
				if hbFrame.Type == "request" && hbFrame.ID != "" {
					_ = WriteRPCFrame(ctrlStream, &RPCFrame{
						ID:      hbFrame.ID,
						Type:    "response",
						Action:  ActionHeartbeat,
						OK:      true,
						Payload: json.RawMessage(`{"ack":true,"agentBrandName":"云帆运维助手"}`),
					})
				}
			}

			// 2. 服务端下发单向 push_policy 与 update_branding 事件（客户端均不回发多余空 response），再下发 capture_snapshot request
			_ = WriteRPCFrame(ctrlStream, &RPCFrame{
				ID:     "evt-nonempty-1",
				Type:   "event",
				Action: ActionPushPolicy,
			})
			_ = WriteRPCFrame(ctrlStream, &RPCFrame{
				ID:      "evt-brand-1",
				Type:    "event",
				Action:  ActionUpdateBranding,
				Payload: json.RawMessage(`{"agentBrandName":"智维终端"}`),
			})
			_ = WriteRPCFrame(ctrlStream, &RPCFrame{
				ID:     "snap-req-1",
				Type:   "request",
				Action: ActionCaptureSnapshot,
			})
			// 读到的第一条响应帧必须是 snap-req-1（证明单向 event 没有回发多余空响应帧！）
			respFrame, err := ReadRPCFrame(ctrlStream)
			if err == nil && respFrame.Type == "response" && respFrame.ID == "snap-req-1" && respFrame.OK {
				mu.Lock()
				gotSnapshotAck = true
				mu.Unlock()
			}

			// 2b. 服务端下发 net_diagnose RPC 请求并校验响应
			_ = WriteRPCFrame(ctrlStream, &RPCFrame{
				ID:      "netdiag-req-1",
				Type:    "request",
				Action:  ActionNetDiagnose,
				Payload: json.RawMessage(`{"runLinkCheck":true,"tcpProbeTarget":"127.0.0.1:80"}`),
			})
			ndResp, err := ReadRPCFrame(ctrlStream)
			if err == nil && ndResp.Type == "response" && ndResp.ID == "netdiag-req-1" && ndResp.OK && len(ndResp.Payload) > 0 {
				mu.Lock()
				gotNetDiagAck = true
				mu.Unlock()
			}

			// 3. 服务端按需打开 0x02 DESKTOP_STREAM 并读取一帧带 8B 头的视频帧
			deskStream, err := sess.OpenStream()
			if err == nil {
				_, _ = deskStream.Write([]byte{StreamDesktopStream})
				ft, payload, rErr := remote.ReadDesktopFrame(deskStream)
				if rErr == nil && ft == remote.FrameTypeVideo {
					if w, h, _, _, jpg, dErr := remote.DecodeVideoPayload(payload); dErr == nil && w == 800 && h == 600 && len(jpg) > 0 {
						mu.Lock()
						gotDesktopVid = true
						mu.Unlock()
					}
				}
				_ = deskStream.Close()
			}
			close(doneCh)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	store, err := config.OpenStore(filepath.Join(t.TempDir(), "agent.json"), config.BuildDefaults{
		DefaultServerURL:       srv.URL,
		DefaultEnrollmentToken: "ENROLL-TEST",
	})
	if err != nil {
		t.Fatal(err)
	}

	client := NewClient(ClientOptions{
		Store:             store,
		ClientVersion:     "v1.0.0-test",
		HTTPClient:        srv.Client(),
		HeartbeatInterval: time.Hour,
		ProfileProvider: func() sysinfo.HardwareProfile {
			return sysinfo.HardwareProfile{
				HardwareUUID: "11111111-2222-5333-8444-555555555555",
				Hostname:     "TEST-PC",
			}
		},
		HeartbeatProvider: func() any {
			return map[string]any{"cpuPercent": 12.5}
		},
		OnBrandNameChanged: func(brandName string) {
			mu.Lock()
			brandCallbacks = append(brandCallbacks, brandName)
			mu.Unlock()
			if brandName == "云帆运维助手" {
				hbBrandOnce.Do(func() { close(hbBrandDone) })
			}
		},
		OnRPC: func(_ context.Context, action string, payload json.RawMessage) (any, error) {
			if action == ActionPushPolicy {
				mu.Lock()
				gotEventHandled = true
				mu.Unlock()
				return nil, nil
			}
			if action == ActionUpdateBranding {
				var req struct {
					AgentBrandName string `json:"agentBrandName"`
				}
				_ = json.Unmarshal(payload, &req)
				mu.Lock()
				gotBrandEvent = req.AgentBrandName
				mu.Unlock()
				return nil, nil
			}
			if action == ActionCaptureSnapshot {
				return map[string]any{"format": "jpeg", "width": 640, "height": 400, "data": "/9j/"}, nil
			}
			if action == ActionNetDiagnose {
				return map[string]any{"checkedAt": "2026-12-26T14:00:00Z", "topology": map[string]any{"gatewayIp": "192.168.10.1"}}, nil
			}
			return nil, nil
		},
		OnDesktopStream: func(_ context.Context, stream io.ReadWriteCloser) {
			defer stream.Close()
			vp, _ := remote.EncodeVideoPayload(&remote.CaptureResult{
				JPEG:         []byte{0xFF, 0xD8, 0xFF, 0xD9},
				Width:        800,
				Height:       600,
				MonitorIndex: 0,
				MonitorCount: 1,
			})
			_ = remote.WriteDesktopFrame(stream, remote.FrameTypeVideo, vp)
			time.Sleep(50 * time.Millisecond)
		},
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() { _ = client.Run(ctx) }()

	select {
	case <-doneCh:
	case <-ctx.Done():
		t.Fatal("Smux v2 客户端回环测试超时")
	}
	select {
	case <-hbBrandDone:
	case <-ctx.Done():
		t.Fatal("等待 heartbeat ACK 品牌名落盘回调超时")
	}
	cancel()

	mu.Lock()
	defer mu.Unlock()
	if !gotHeartbeat || !gotEventHandled || !gotSnapshotAck || !gotNetDiagAck || !gotDesktopVid || gotBrandEvent != "智维终端" {
		t.Fatalf("Smux 回环未全部通过: hb=%v evt=%v snap=%v netdiag=%v desktop=%v brandEvt=%q", gotHeartbeat, gotEventHandled, gotSnapshotAck, gotNetDiagAck, gotDesktopVid, gotBrandEvent)
	}
	if len(brandCallbacks) < 2 || brandCallbacks[0] != "星辰桌面管家" || brandCallbacks[1] != "云帆运维助手" {
		t.Fatalf("enroll 与 heartbeat ACK 品牌名回调序列异常: %+v", brandCallbacks)
	}
	if store.Get().EffectiveBrandName() != "云帆运维助手" {
		t.Fatalf("心跳 ACK 品牌名未持久化: %q", store.Get().EffectiveBrandName())
	}
	if tunnelHeaders.Get("X-Client-Version") != "v1.0.0-test" {
		t.Fatalf("X-Client-Version 头缺失或错误: %q", tunnelHeaders.Get("X-Client-Version"))
	}
	if store.Get().DeviceID != "42" || store.Get().LastVerifiedServerURL != srv.URL {
		t.Fatalf("握手成功后未固化 DeviceID 与已验证服务器基线: %+v", store.Get())
	}
}

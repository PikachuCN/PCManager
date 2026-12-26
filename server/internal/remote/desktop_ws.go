package remote

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
)

// DesktopSessionOptions configures an admin real-time desktop viewing/control bridge.
type DesktopSessionOptions struct {
	DeviceID   uint
	Mode       string // "observe" | "control"
	CanControl bool   // Whether caller holds device:remote:control
	Quality    int
	FPS        int
	Monitor    int
	Operator   string
}

// DesktopGateway bridges browser WebSockets (/api/v1/devices/:id/desktop/ws)
// to on-demand Smux v2 0x02 DESKTOP_STREAM streams on the target PC Agent.
type DesktopGateway struct {
	hub       *tunnel.Hub
	snapshots *SnapshotStore
}

func NewDesktopGateway(hub *tunnel.Hub, snapshots *SnapshotStore) *DesktopGateway {
	return &DesktopGateway{
		hub:       hub,
		snapshots: snapshots,
	}
}

// Bridge opens an on-demand 0x02 Smux stream and pumps video frames & control events until either side closes.
// Closing the browser WebSocket immediately closes the Smux stream so the Agent halts capture and hides any banner.
func (g *DesktopGateway) Bridge(ctx context.Context, ws *websocket.Conn, opts DesktopSessionOptions) error {
	sess, ok := g.hub.GetByDeviceID(opts.DeviceID)
	if !ok {
		return errors.New("device tunnel offline")
	}

	mode := strings.ToLower(strings.TrimSpace(opts.Mode))
	if mode != "control" || !opts.CanControl {
		mode = "observe"
	}
	quality := opts.Quality
	if quality < 20 || quality > 95 {
		quality = 70
	}
	fps := opts.FPS
	if fps < 1 || fps > 30 {
		fps = 12
	}

	startMsg := map[string]any{
		"type":     "start",
		"mode":     mode,
		"quality":  quality,
		"fps":      fps,
		"monitor":  opts.Monitor,
		"operator": opts.Operator,
	}

	stream, err := sess.OpenDesktopStream(ctx, startMsg)
	if err != nil {
		return err
	}
	defer stream.Close()

	var wsWriteMu sync.Mutex
	writeWS := func(msgType int, data []byte) error {
		wsWriteMu.Lock()
		defer wsWriteMu.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return ws.WriteMessage(msgType, data)
	}

	// Notify browser of active session mode
	initNotice, _ := json.Marshal(map[string]any{
		"type":       "session",
		"mode":       mode,
		"canControl": opts.CanControl,
		"quality":    quality,
		"fps":        fps,
		"monitor":    opts.Monitor,
	})
	_ = writeWS(websocket.TextMessage, initNotice)

	done := make(chan struct{})
	var closeDone sync.Once
	stop := func() {
		closeDone.Do(func() {
			close(done)
			_ = stream.Close()
		})
	}
	defer stop()

	// Goroutine 1: Agent Smux 0x02 stream -> Browser WebSocket
	errCh := make(chan error, 2)
	go func() {
		for {
			ftype, payload, rErr := tunnel.ReadDesktopFrame(stream)
			if rErr != nil {
				errCh <- rErr
				return
			}
			switch ftype {
			case tunnel.DesktopFrameVideo:
				// Sample thumbnail into Device Wall SnapshotStore at most once every 3s
				if g.snapshots != nil && len(payload) > 8 {
					w := int(binary.BigEndian.Uint16(payload[0:2]))
					h := int(binary.BigEndian.Uint16(payload[2:4]))
					_ = g.snapshots.SaveBytes(opts.DeviceID, "jpeg", w, h, payload[8:], 3*time.Second)
				}
				if wErr := writeWS(websocket.BinaryMessage, payload); wErr != nil {
					errCh <- wErr
					return
				}
			case tunnel.DesktopFrameControl:
				if wErr := writeWS(websocket.TextMessage, payload); wErr != nil {
					errCh <- wErr
					return
				}
			}
		}
	}()

	// Goroutine 2: Browser WebSocket -> Agent Smux 0x02 stream (strict observe/control enforcement)
	go func() {
		activeMode := mode
		for {
			msgType, raw, rErr := ws.ReadMessage()
			if rErr != nil {
				errCh <- rErr
				return
			}
			if msgType != websocket.TextMessage && msgType != websocket.BinaryMessage {
				continue
			}
			if msgType == websocket.TextMessage {
				var ctrl struct {
					Type   string `json:"type"`
					Action string `json:"action"`
					Mode   string `json:"mode"`
				}
				if err := json.Unmarshal(raw, &ctrl); err != nil {
					continue
				}
				kind := strings.ToLower(strings.TrimSpace(ctrl.Type))
				if kind == "" {
					kind = strings.ToLower(strings.TrimSpace(ctrl.Action))
				}

				// Mode switching via {"type":"mode","mode":...} or {"type":"config","mode":...}
				if (kind == "mode" || kind == "config") && strings.TrimSpace(ctrl.Mode) != "" {
					targetMode := strings.ToLower(strings.TrimSpace(ctrl.Mode))
					if targetMode == "control" && !opts.CanControl {
						warn, _ := json.Marshal(map[string]any{
							"type":  "error",
							"error": "当前账号仅拥有只读观察权限 (device:remote:observe)，无法切换至键鼠控制模式",
						})
						_ = writeWS(websocket.TextMessage, warn)
						continue
					}
					if targetMode == "control" || targetMode == "observe" {
						activeMode = targetMode
					}
				}

				isInputEvent := kind == "mouse" || kind == "key" || kind == "keyboard" ||
					kind == "clipboard" || kind == "hotkey"
				if isInputEvent {
					if !opts.CanControl {
						warn, _ := json.Marshal(map[string]any{
							"type":  "error",
							"error": "当前账号仅拥有只读观察权限 (device:remote:observe)，无法发送键鼠控制指令",
						})
						_ = writeWS(websocket.TextMessage, warn)
						continue
					}
					if activeMode != "control" {
						warn, _ := json.Marshal(map[string]any{
							"type":  "error",
							"error": "当前处于只读观察模式 (observe)，请先切换至键鼠控制模式（触发被控端顶部提示条）后再操作",
						})
						_ = writeWS(websocket.TextMessage, warn)
						continue
					}
				}

				if err := tunnel.WriteDesktopFrame(stream, tunnel.DesktopFrameControl, raw); err != nil {
					errCh <- err
					return
				}
			}
		}
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}

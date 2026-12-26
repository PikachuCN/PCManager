package ipc

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

const (
	// PipeName 是 Windows 系统服务与桌面托盘宿主之间的默认命名管道地址。
	PipeName = `\\.\pipe\PCManagerAgentIPC`
	// MaxFrameSize 允许单帧最大 32 MiB（覆盖多屏高分抓拍与批量消息同步响应）。
	MaxFrameSize = 32 * 1024 * 1024
)

// IPC 帧类型与动作常量。
const (
	KindRequest  = "request"
	KindResponse = "response"
	KindEvent    = "event"

	ActionPing               = "ping"
	ActionGetStatus          = "get_status"
	ActionSyncNow            = "sync_now"
	ActionCheckUpdate        = "check_update"
	ActionUpdateServerConfig = "update_server_config"
	ActionUpdateBranding     = "update_branding"
	ActionNetDiagnose        = "net_diagnose"
	ActionVerifyPassword     = "verify_password"
	ActionChangePassword     = "change_password"
	ActionCaptureSnapshot    = "capture_snapshot"
	ActionDesktopFrame       = "desktop_frame"
	ActionDesktopInput       = "desktop_input"
	ActionSetControlBanner   = "set_control_banner"
	ActionWxSyncContacts     = "wx_sync_contacts"
	ActionWxSyncMessages     = "wx_sync_messages"
)

// Message 是命名管道上双向传输的统一信令结构。
type Message struct {
	ID      string          `json:"id,omitempty"`
	Kind    string          `json:"kind"` // request | response | event
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload,omitempty"`
	OK      bool            `json:"ok,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// WriteFrame 按 [uint32 BE 长度][UTF-8 JSON] 格式写入一帧 IPC 消息。
func WriteFrame(w io.Writer, msg *Message) error {
	if msg == nil {
		return errors.New("ipc message is nil")
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal ipc message: %w", err)
	}
	if len(raw) == 0 || len(raw) > MaxFrameSize {
		return fmt.Errorf("ipc frame length out of range: %d", len(raw))
	}
	buf := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(raw)))
	copy(buf[4:], raw)
	_, err = w.Write(buf)
	return err
}

// ReadFrame 从流中读取一帧 [uint32 BE 长度][UTF-8 JSON] IPC 消息。
func ReadFrame(r io.Reader) (*Message, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(hdr[:])
	if n == 0 || n > MaxFrameSize {
		return nil, fmt.Errorf("invalid ipc frame length: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	var msg Message
	if err := json.Unmarshal(buf, &msg); err != nil {
		return nil, fmt.Errorf("unmarshal ipc message: %w", err)
	}
	return &msg, nil
}

// Handler 处理单条 IPC 请求并返回响应载荷。
type Handler func(action string, payload json.RawMessage) (any, error)

package tunnel

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Smux v2 流首字节类型标识（与服务端严格对齐）。
const (
	StreamControlRPC    byte = 0x01 // 双向控制 RPC 帧：[uint32 BE len][UTF-8 JSON]
	StreamDesktopStream byte = 0x02 // 按需桌面视频与键鼠协助流
	StreamFileMediaPull byte = 0x03 // 按需大文件/媒体拉取流
	StreamShellPTY      byte = 0x04 // 远程交互终端流
)

// MaxControlFrameSize 控制流单帧上限（16 MiB，容纳快照与微信同步数据）。
const MaxControlFrameSize = 16 * 1024 * 1024

// 控制流标准动作常量。
const (
	ActionHeartbeat        = "heartbeat"
	ActionCaptureSnapshot  = "capture_snapshot"
	ActionExecCommand      = "exec_command"
	ActionCommandResult    = "command_result"
	ActionPushPolicy       = "push_policy"
	ActionAuditShot        = "audit_shot"
	ActionOTAUpgrade         = "ota_upgrade"
	ActionOTAStatus          = "ota_status"
	ActionSetControlBanner   = "set_control_banner"
	ActionUpdateServerConfig = "update_server_config"
	ActionUpdateBranding     = "update_branding"
	ActionNetDiagnose        = "net_diagnose"
	ActionWxDBKeyReport      = "wx_db_key_report"
	ActionWxSyncContacts   = "wx_sync_contacts"
	ActionWxSyncMessages   = "wx_sync_messages"
	ActionWxUIRoster       = "wx_ui_roster"
	ActionWxActivity       = "wx_activity"
)

// RPCFrame 是 0x01 CONTROL_RPC 流上传输的统一 JSON 帧结构。
type RPCFrame struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`   // request | response | event
	Action  string          `json:"action"` // heartbeat, capture_snapshot, exec_command, ...
	Payload json.RawMessage `json:"payload,omitempty"`
	OK      bool            `json:"ok,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// WriteRPCFrame 向流写入 [uint32 BE length][UTF-8 JSON] 控制帧。
func WriteRPCFrame(w io.Writer, frame *RPCFrame) error {
	if frame == nil {
		return errors.New("rpc frame is nil")
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return fmt.Errorf("marshal rpc frame: %w", err)
	}
	if len(raw) == 0 || len(raw) > MaxControlFrameSize {
		return fmt.Errorf("rpc frame size out of bounds: %d", len(raw))
	}
	buf := make([]byte, 4+len(raw))
	binary.BigEndian.PutUint32(buf[:4], uint32(len(raw)))
	copy(buf[4:], raw)
	_, err = w.Write(buf)
	return err
}

// ReadRPCFrame 从流读取 [uint32 BE length][UTF-8 JSON] 控制帧。
func ReadRPCFrame(r io.Reader) (*RPCFrame, error) {
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return nil, err
	}
	n := binary.BigEndian.Uint32(lenBuf[:])
	if n == 0 || n > MaxControlFrameSize {
		return nil, fmt.Errorf("invalid rpc frame length: %d", n)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	var f RPCFrame
	if err := json.Unmarshal(buf, &f); err != nil {
		return nil, fmt.Errorf("unmarshal rpc frame: %w", err)
	}
	return &f, nil
}

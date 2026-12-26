package tunnel

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Smux stream type header bytes (first byte written on every stream).
const (
	StreamControlRPC byte = 0x01 // Bidirectional uint32 BE length-prefixed JSON RPC frames
	StreamDesktop    byte = 0x02 // On-demand real-time desktop stream (video frames + input control)
)

// Desktop sub-frame types inside a 0x02 DESKTOP_STREAM:
// [1B frameType][4B uint32 BE length][payload]
const (
	DesktopFrameVideo   byte = 0x01 // payload: [2B w][2B h][1B monIdx][1B monCount][2B reserved][JPEG]
	DesktopFrameControl byte = 0x02 // payload: UTF-8 JSON control message
)

// Control frame types.
const (
	FrameTypeRequest  = "request"
	FrameTypeResponse = "response"
	FrameTypeEvent    = "event"
)

// Standard Control RPC actions shared between PCManager Server and Windows PC Agent.
const (
	ActionHeartbeat        = "heartbeat"
	ActionCaptureSnapshot  = "capture_snapshot"
	ActionExecCommand      = "exec_command"
	ActionCommandResult    = "command_result"
	ActionPushPolicy       = "push_policy"
	ActionAuditShot        = "audit_shot"
	ActionOtaUpgrade       = "ota_upgrade"
	ActionOtaStatus        = "ota_status"
	ActionSetControlBanner = "set_control_banner"
	ActionUpdateBranding   = "update_branding"
	ActionNetDiagnose      = "net_diagnose"
	ActionWxDbKeyReport    = "wx_db_key_report"
	ActionWxSyncContacts   = "wx_sync_contacts"
	ActionWxSyncMessages   = "wx_sync_messages"
	ActionWxUiRoster       = "wx_ui_roster"
	ActionWxActivity       = "wx_activity"
)

const (
	MaxControlFrameSize = 16 * 1024 * 1024 // 16 MiB
	MaxDesktopFrameSize = 16 * 1024 * 1024 // 16 MiB
)

// ControlFrame is the uniform JSON frame carried over StreamControlRPC (0x01).
type ControlFrame struct {
	ID      string          `json:"id,omitempty"`
	Type    string          `json:"type"`
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload,omitempty"`
	OK      *bool           `json:"ok,omitempty"`
	Error   string          `json:"error,omitempty"`
}

// WriteControlFrame writes a 4-byte big-endian length prefix followed by the JSON-encoded ControlFrame.
func WriteControlFrame(w io.Writer, frame *ControlFrame) error {
	if frame == nil {
		return errors.New("nil control frame")
	}
	raw, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	if len(raw) > MaxControlFrameSize {
		return fmt.Errorf("control frame too large: %d", len(raw))
	}
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], uint32(len(raw)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

// ReadControlFrame reads a 4-byte big-endian length-prefixed JSON ControlFrame.
func ReadControlFrame(r io.Reader) (*ControlFrame, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	size := binary.BigEndian.Uint32(hdr[:])
	if size == 0 || size > MaxControlFrameSize {
		return nil, fmt.Errorf("invalid control frame size: %d", size)
	}
	buf := make([]byte, size)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	var frame ControlFrame
	if err := json.Unmarshal(buf, &frame); err != nil {
		return nil, fmt.Errorf("unmarshal control frame: %w", err)
	}
	return &frame, nil
}

// WriteDesktopFrame writes a [1B type][4B uint32 BE len][payload] sub-frame onto a 0x02 stream.
func WriteDesktopFrame(w io.Writer, frameType byte, payload []byte) error {
	if len(payload) > MaxDesktopFrameSize {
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

// ReadDesktopFrame reads a [1B type][4B uint32 BE len][payload] sub-frame from a 0x02 stream.
func ReadDesktopFrame(r io.Reader) (byte, []byte, error) {
	var hdr [5]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(hdr[1:5])
	if size > MaxDesktopFrameSize {
		return 0, nil, fmt.Errorf("invalid desktop frame size: %d", size)
	}
	buf := make([]byte, size)
	if size > 0 {
		if _, err := io.ReadFull(r, buf); err != nil {
			return 0, nil, err
		}
	}
	return hdr[0], buf, nil
}

// BoolPtr returns a pointer to b.
func BoolPtr(b bool) *bool { return &b }

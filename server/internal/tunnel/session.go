package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xtaci/smux"
)

// SmuxConfig returns the standardized Smux v2 configuration shared between Server and PC Agent.
func SmuxConfig() *smux.Config {
	cfg := smux.DefaultConfig()
	cfg.Version = 2
	cfg.KeepAliveInterval = 25 * time.Second
	cfg.KeepAliveTimeout = 75 * time.Second
	cfg.MaxFrameSize = 32768
	cfg.MaxReceiveBuffer = 4 * 1024 * 1024
	cfg.MaxStreamBuffer = 1 * 1024 * 1024
	return cfg
}

// AgentSession represents a single active Smux v2 reverse tunnel for an enrolled Windows PC.
type AgentSession struct {
	SessionID     uint64
	DeviceID      uint
	HardwareUUID  string
	ClientVersion string
	RemoteAddr    string
	ConnectedAt   time.Time

	smuxSess *smux.Session
	hub      *Hub

	ctrlMu      sync.Mutex
	ctrlStream  *smux.Stream
	ctrlReady   chan struct{}
	ctrlReadyMu sync.Mutex

	rpcMu      sync.Mutex
	pendingRPC map[string]chan *ControlFrame
	reqSeq     atomic.Uint64

	closed    atomic.Bool
	closeOnce sync.Once
}

func newAgentSession(sessionID uint64, deviceID uint, hardwareUUID, clientVersion, remoteAddr string, sess *smux.Session, hub *Hub) *AgentSession {
	return &AgentSession{
		SessionID:     sessionID,
		DeviceID:      deviceID,
		HardwareUUID:  hardwareUUID,
		ClientVersion: clientVersion,
		RemoteAddr:    remoteAddr,
		ConnectedAt:   time.Now().UTC(),
		smuxSess:      sess,
		hub:           hub,
		ctrlReady:     make(chan struct{}),
		pendingRPC:    make(map[string]chan *ControlFrame),
	}
}

func (s *AgentSession) ActiveStreams() int {
	if s.smuxSess == nil || s.smuxSess.IsClosed() {
		return 0
	}
	return s.smuxSess.NumStreams()
}

func (s *AgentSession) IsClosed() bool {
	return s.closed.Load() || s.smuxSess == nil || s.smuxSess.IsClosed()
}

func (s *AgentSession) Close() error {
	var err error
	s.closeOnce.Do(func() {
		s.closed.Store(true)
		s.rpcMu.Lock()
		for k, ch := range s.pendingRPC {
			close(ch)
			delete(s.pendingRPC, k)
		}
		s.rpcMu.Unlock()
		if s.smuxSess != nil {
			err = s.smuxSess.Close()
		}
	})
	return err
}

// WaitControlReady blocks until the Agent opens its 0x01 CONTROL_RPC stream or ctx expires.
func (s *AgentSession) WaitControlReady(ctx context.Context) error {
	s.ctrlMu.Lock()
	ready := s.ctrlStream != nil
	s.ctrlMu.Unlock()
	if ready {
		return nil
	}
	select {
	case <-s.ctrlReady:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RunAcceptLoop accepts Agent-initiated streams (0x01 CONTROL_RPC) until the tunnel closes.
func (s *AgentSession) RunAcceptLoop() {
	defer func() {
		_ = s.Close()
		s.hub.unregister(s)
	}()

	for {
		stream, err := s.smuxSess.AcceptStream()
		if err != nil {
			return
		}
		go s.handleIncomingStream(stream)
	}
}

func (s *AgentSession) handleIncomingStream(stream *smux.Stream) {
	defer stream.Close()

	var kind [1]byte
	if _, err := io.ReadFull(stream, kind[:]); err != nil {
		return
	}

	switch kind[0] {
	case StreamControlRPC:
		s.ctrlMu.Lock()
		if s.ctrlStream != nil && s.ctrlStream != stream {
			_ = s.ctrlStream.Close()
		}
		s.ctrlStream = stream
		s.ctrlMu.Unlock()

		s.ctrlReadyMu.Lock()
		select {
		case <-s.ctrlReady:
		default:
			close(s.ctrlReady)
		}
		s.ctrlReadyMu.Unlock()

		defer func() {
			s.ctrlMu.Lock()
			if s.ctrlStream == stream {
				s.ctrlStream = nil
			}
			s.ctrlMu.Unlock()
		}()

		for {
			frame, err := ReadControlFrame(stream)
			if err != nil {
				return
			}
			go s.dispatchControlFrame(frame)
		}
	default:
		// Reject unknown client-initiated stream types.
		return
	}
}

func (s *AgentSession) dispatchControlFrame(frame *ControlFrame) {
	if frame == nil {
		return
	}
	if (frame.Type == FrameTypeResponse || frame.Type == "resp") && frame.ID != "" {
		s.rpcMu.Lock()
		ch, ok := s.pendingRPC[frame.ID]
		if ok {
			delete(s.pendingRPC, frame.ID)
		}
		s.rpcMu.Unlock()
		if ok {
			select {
			case ch <- frame:
			default:
			}
			return
		}
	}

	if s.hub.OnControlFrame == nil {
		return
	}
	respPayload, err := s.hub.OnControlFrame(s, frame)
	if (frame.Type == FrameTypeRequest || frame.Type == "req") && frame.ID != "" {
		reply := &ControlFrame{
			ID:     frame.ID,
			Type:   FrameTypeResponse,
			Action: frame.Action,
		}
		if err != nil {
			reply.OK = BoolPtr(false)
			reply.Error = err.Error()
		} else {
			reply.OK = BoolPtr(true)
			if respPayload != nil {
				if raw, ok := respPayload.(json.RawMessage); ok {
					reply.Payload = raw
				} else if b, mErr := json.Marshal(respPayload); mErr == nil {
					reply.Payload = b
				}
			}
		}
		_ = s.SendControl(reply)
	}
}

// SendControl writes a ControlFrame onto the active 0x01 control stream.
func (s *AgentSession) SendControl(frame *ControlFrame) error {
	s.ctrlMu.Lock()
	defer s.ctrlMu.Unlock()
	if s.ctrlStream == nil {
		return errors.New("agent control stream not ready")
	}
	return WriteControlFrame(s.ctrlStream, frame)
}

// SendEvent sends a one-way event frame (e.g. push_policy, ota_upgrade, set_control_banner).
func (s *AgentSession) SendEvent(action string, payload any) error {
	var raw json.RawMessage
	if payload != nil {
		var err error
		raw, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	return s.SendControl(&ControlFrame{
		ID:      fmt.Sprintf("evt-%d-%d", s.SessionID, s.reqSeq.Add(1)),
		Type:    FrameTypeEvent,
		Action:  action,
		Payload: raw,
	})
}

// SendRequest dispatches a typed Control RPC request and waits for the matching response frame.
func (s *AgentSession) SendRequest(ctx context.Context, id, action string, payload any) (*ControlFrame, error) {
	if s.IsClosed() {
		return nil, errors.New("agent session closed")
	}
	if id == "" {
		id = fmt.Sprintf("rpc-%d-%d", s.SessionID, s.reqSeq.Add(1))
	}
	var raw json.RawMessage
	if payload != nil {
		var err error
		raw, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}

	ch := make(chan *ControlFrame, 1)
	s.rpcMu.Lock()
	s.pendingRPC[id] = ch
	s.rpcMu.Unlock()

	defer func() {
		s.rpcMu.Lock()
		delete(s.pendingRPC, id)
		s.rpcMu.Unlock()
	}()

	if err := s.SendControl(&ControlFrame{
		ID:      id,
		Type:    FrameTypeRequest,
		Action:  action,
		Payload: raw,
	}); err != nil {
		return nil, err
	}

	select {
	case resp, ok := <-ch:
		if !ok {
			return nil, errors.New("agent tunnel disconnected while awaiting response")
		}
		if resp.OK != nil && !*resp.OK && resp.Error != "" {
			return resp, errors.New(resp.Error)
		}
		return resp, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// OpenDesktopStream opens a server->agent 0x02 DESKTOP_STREAM and sends the initial JSON start config.
func (s *AgentSession) OpenDesktopStream(ctx context.Context, startCfg any) (*smux.Stream, error) {
	if s.IsClosed() {
		return nil, errors.New("agent tunnel session closed")
	}
	stream, err := s.smuxSess.OpenStream()
	if err != nil {
		return nil, fmt.Errorf("open smux desktop stream: %w", err)
	}

	deadline := time.Now().Add(10 * time.Second)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = stream.SetWriteDeadline(deadline)

	if _, err := stream.Write([]byte{StreamDesktop}); err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("write desktop stream type: %w", err)
	}
	if startCfg != nil {
		raw, err := json.Marshal(startCfg)
		if err != nil {
			_ = stream.Close()
			return nil, err
		}
		if err := WriteDesktopFrame(stream, DesktopFrameControl, raw); err != nil {
			_ = stream.Close()
			return nil, fmt.Errorf("write desktop start config: %w", err)
		}
	}
	_ = stream.SetWriteDeadline(time.Time{})
	return stream, nil
}

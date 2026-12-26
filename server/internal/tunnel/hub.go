package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"

	"github.com/gorilla/websocket"
	"github.com/xtaci/smux"
)

// Hub tracks all currently connected Windows PC Smux v2 reverse tunnels.
type Hub struct {
	mu      sync.RWMutex
	byUUID  map[string]*AgentSession
	byID    map[uint]*AgentSession
	nextSeq atomic.Uint64

	OnConnect      func(sess *AgentSession)
	OnDisconnect   func(sess *AgentSession)
	OnControlFrame func(sess *AgentSession, frame *ControlFrame) (any, error)
}

func NewHub() *Hub {
	return &Hub{
		byUUID: make(map[string]*AgentSession),
		byID:   make(map[uint]*AgentSession),
	}
}

// ServeWebSocket upgrades an authenticated WebSocket into a Smux v2 server session and blocks until closed.
func (h *Hub) ServeWebSocket(ws *websocket.Conn, deviceID uint, hardwareUUID, clientVersion string) error {
	return h.ServeConn(NewWSNetConn(ws), deviceID, hardwareUUID, clientVersion)
}

// ServeConn wraps a net.Conn with Smux v2 and serves incoming streams until disconnect.
func (h *Hub) ServeConn(conn net.Conn, deviceID uint, hardwareUUID, clientVersion string) error {
	smuxSess, err := smux.Server(conn, SmuxConfig())
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("smux server init: %w", err)
	}
	sessID := h.nextSeq.Add(1)
	remoteAddr := ""
	if conn.RemoteAddr() != nil {
		remoteAddr = conn.RemoteAddr().String()
	}
	sess := newAgentSession(sessID, deviceID, hardwareUUID, clientVersion, remoteAddr, smuxSess, h)
	h.register(sess)
	sess.RunAcceptLoop()
	return nil
}

func (h *Hub) register(s *AgentSession) {
	h.mu.Lock()
	old := h.byID[s.DeviceID]
	if old == nil && s.HardwareUUID != "" {
		old = h.byUUID[s.HardwareUUID]
	}
	if s.HardwareUUID != "" {
		h.byUUID[s.HardwareUUID] = s
	}
	if s.DeviceID > 0 {
		h.byID[s.DeviceID] = s
	}
	h.mu.Unlock()

	if old != nil && old.SessionID != s.SessionID {
		go old.Close()
	}
	if h.OnConnect != nil {
		h.OnConnect(s)
	}
}

func (h *Hub) unregister(s *AgentSession) {
	h.mu.Lock()
	removed := false
	if s.HardwareUUID != "" {
		if cur, ok := h.byUUID[s.HardwareUUID]; ok && cur.SessionID == s.SessionID {
			delete(h.byUUID, s.HardwareUUID)
			removed = true
		}
	}
	if s.DeviceID > 0 {
		if cur, ok := h.byID[s.DeviceID]; ok && cur.SessionID == s.SessionID {
			delete(h.byID, s.DeviceID)
			removed = true
		}
	}
	h.mu.Unlock()

	if removed && h.OnDisconnect != nil {
		h.OnDisconnect(s)
	}
}

func (h *Hub) GetByDeviceID(deviceID uint) (*AgentSession, bool) {
	h.mu.RLock()
	s, ok := h.byID[deviceID]
	h.mu.RUnlock()
	if !ok || s.IsClosed() {
		return nil, false
	}
	return s, true
}

func (h *Hub) GetByUUID(hardwareUUID string) (*AgentSession, bool) {
	h.mu.RLock()
	s, ok := h.byUUID[hardwareUUID]
	h.mu.RUnlock()
	if !ok || s.IsClosed() {
		return nil, false
	}
	return s, true
}

func (h *Hub) IsDeviceOnline(deviceID uint) bool {
	_, ok := h.GetByDeviceID(deviceID)
	return ok
}

func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, s := range h.byID {
		if !s.IsClosed() {
			n++
		}
	}
	return n
}

func (h *Hub) TotalActiveStreams() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	total := 0
	for _, s := range h.byID {
		total += s.ActiveStreams()
	}
	return total
}

func (h *Hub) OnlineDeviceIDs() []uint {
	h.mu.RLock()
	defer h.mu.RUnlock()
	ids := make([]uint, 0, len(h.byID))
	for id, s := range h.byID {
		if !s.IsClosed() {
			ids = append(ids, id)
		}
	}
	return ids
}

// SendRequest sends an RPC request to deviceID and awaits the response.
func (h *Hub) SendRequest(ctx context.Context, deviceID uint, id, action string, payload any) (*ControlFrame, error) {
	sess, ok := h.GetByDeviceID(deviceID)
	if !ok {
		return nil, errors.New("device tunnel offline")
	}
	return sess.SendRequest(ctx, id, action, payload)
}

// SendEvent sends a one-way event to deviceID if online.
func (h *Hub) SendEvent(deviceID uint, action string, payload any) error {
	sess, ok := h.GetByDeviceID(deviceID)
	if !ok {
		return errors.New("device tunnel offline")
	}
	return sess.SendEvent(action, payload)
}

// BroadcastEvent pushes a one-way Control RPC event to every online agent session
// and returns the number of sessions that accepted the event frame.
func (h *Hub) BroadcastEvent(action string, payload any) int {
	h.mu.RLock()
	sessions := make([]*AgentSession, 0, len(h.byID))
	for _, s := range h.byID {
		if !s.IsClosed() {
			sessions = append(sessions, s)
		}
	}
	h.mu.RUnlock()

	pushed := 0
	for _, s := range sessions {
		if err := s.SendEvent(action, payload); err == nil {
			pushed++
		}
	}
	return pushed
}

// CloseAll shuts down all active device tunnels cleanly.
func (h *Hub) CloseAll() {
	h.mu.RLock()
	list := make([]*AgentSession, 0, len(h.byID))
	for _, s := range h.byID {
		list = append(list, s)
	}
	h.mu.RUnlock()
	for _, s := range list {
		_ = s.Close()
	}
}

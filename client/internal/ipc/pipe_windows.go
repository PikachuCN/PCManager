//go:build windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pipeAccessDuplex       = 0x00000003
	pipeTypeByte           = 0x00000000
	pipeReadModeByte       = 0x00000000
	pipeWait               = 0x00000000
	pipeUnlimitedInstances = 255
	pipeRejectRemoteClient = 0x00000008
)

var (
	modKernel32             = windows.NewLazySystemDLL("kernel32.dll")
	procCreateNamedPipeW    = modKernel32.NewProc("CreateNamedPipeW")
	procConnectNamedPipe    = modKernel32.NewProc("ConnectNamedPipe")
	procDisconnectNamedPipe = modKernel32.NewProc("DisconnectNamedPipe")
	procWaitNamedPipeW      = modKernel32.NewProc("WaitNamedPipeW")
)

// pipeConn 将 FILE_FLAG_OVERLAPPED 模式的 Win32 命名管道封装为全双工并发安全的 io.ReadWriteCloser，
// 避免同步句柄下 ReadFile 阻塞并发 WriteFile 导致死锁，并支持 Close() 即刻唤醒阻塞读操作。
type pipeConn struct {
	h       windows.Handle
	closeEv windows.Handle
	closeMu sync.Mutex
	closed  bool
	isSrv   bool
}

func newPipeConn(h windows.Handle, isServer bool) (*pipeConn, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	return &pipeConn{h: h, closeEv: ev, isSrv: isServer}, nil
}

func (p *pipeConn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var done uint32

	err = windows.ReadFile(p.h, b, &done, &ov)
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		waitRes, wErr := windows.WaitForMultipleObjects([]windows.Handle{ev, p.closeEv}, false, windows.INFINITE)
		if wErr != nil || waitRes != windows.WAIT_OBJECT_0 {
			_ = windows.CancelIoEx(p.h, &ov)
			return 0, io.EOF
		}
		err = windows.GetOverlappedResult(p.h, &ov, &done, false)
	}
	if err != nil {
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) || errors.Is(err, windows.ERROR_OPERATION_ABORTED) {
			return 0, io.EOF
		}
		return 0, err
	}
	if done == 0 {
		return 0, io.EOF
	}
	return int(done), nil
}

func (p *pipeConn) Write(b []byte) (int, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	total := 0
	for total < len(b) {
		_ = windows.ResetEvent(ev)
		var ov windows.Overlapped
		ov.HEvent = ev
		var done uint32

		err := windows.WriteFile(p.h, b[total:], &done, &ov)
		if errors.Is(err, windows.ERROR_IO_PENDING) {
			waitRes, wErr := windows.WaitForMultipleObjects([]windows.Handle{ev, p.closeEv}, false, windows.INFINITE)
			if wErr != nil || waitRes != windows.WAIT_OBJECT_0 {
				_ = windows.CancelIoEx(p.h, &ov)
				return total, io.ErrClosedPipe
			}
			err = windows.GetOverlappedResult(p.h, &ov, &done, false)
		}
		if err != nil {
			return total, err
		}
		total += int(done)
	}
	return total, nil
}

func (p *pipeConn) Close() error {
	p.closeMu.Lock()
	defer p.closeMu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	_ = windows.SetEvent(p.closeEv)
	_ = windows.CancelIoEx(p.h, nil)
	if p.isSrv {
		_, _, _ = procDisconnectNamedPipe.Call(uintptr(p.h))
	}
	err := windows.CloseHandle(p.h)
	_ = windows.CloseHandle(p.closeEv)
	return err
}

// buildPipeSecurityAttributes 构建仅允许 LocalSystem、Administrators 与当前交互登录用户访问的 SDDL 安全描述符，
// 拒绝远程网络与匿名连接。
func buildPipeSecurityAttributes() *windows.SecurityAttributes {
	candidates := []string{
		"D:(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;IU)",
		"D:(A;;GA;;;SY)(A;;GA;;;BA)(A;;GA;;;AU)",
	}
	for _, sddl := range candidates {
		sd, err := windows.SecurityDescriptorFromString(sddl)
		if err == nil && sd != nil {
			return &windows.SecurityAttributes{
				Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
				SecurityDescriptor: sd,
			}
		}
	}
	return nil
}

func createNamedPipeInstance(name string) (windows.Handle, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	sa := buildPipeSecurityAttributes()
	r, _, callErr := procCreateNamedPipeW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(pipeAccessDuplex|windows.FILE_FLAG_OVERLAPPED),
		uintptr(pipeTypeByte|pipeReadModeByte|pipeWait|pipeRejectRemoteClient),
		uintptr(pipeUnlimitedInstances),
		uintptr(64*1024),
		uintptr(64*1024),
		uintptr(5000),
		uintptr(unsafe.Pointer(sa)),
	)
	h := windows.Handle(r)
	if h == windows.InvalidHandle || h == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return 0, callErr
		}
		return 0, errors.New("CreateNamedPipeW failed")
	}
	return h, nil
}

func connectPipeOverlapped(ctx context.Context, h windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)

	cancelEv, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(cancelEv)

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = windows.SetEvent(cancelEv)
		case <-stopWatch:
		}
	}()
	defer close(stopWatch)

	var ov windows.Overlapped
	ov.HEvent = ev
	r, _, callErr := procConnectNamedPipe.Call(uintptr(h), uintptr(unsafe.Pointer(&ov)))
	if r != 0 || errors.Is(callErr, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(callErr, windows.ERROR_IO_PENDING) {
		return callErr
	}
	waitRes, wErr := windows.WaitForMultipleObjects([]windows.Handle{ev, cancelEv}, false, windows.INFINITE)
	if wErr != nil || waitRes != windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(h, &ov)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("connect named pipe canceled")
	}
	var transferred uint32
	return windows.GetOverlappedResult(h, &ov, &transferred, false)
}

// Server 在系统服务侧监听 Named Pipe，并支持向已连接的桌面托盘双向发起同步 RPC。
type Server struct {
	pipeName string
	handler  Handler

	mu          sync.Mutex
	activeConn  *pipeConn
	writeMu     sync.Mutex
	pending     map[string]chan *Message
	reqSeq      atomic.Uint64
	lastTraySee atomic.Int64
}

// NewServer 创建命名管道服务端。
func NewServer(pipeName string, handler Handler) *Server {
	if pipeName == "" {
		pipeName = PipeName
	}
	return &Server{
		pipeName: pipeName,
		handler:  handler,
		pending:  make(map[string]chan *Message),
	}
}

// HasActiveTray 报告当前是否有在线桌面托盘通过命名管道保持连接。
func (s *Server) HasActiveTray() bool {
	s.mu.Lock()
	ok := s.activeConn != nil
	s.mu.Unlock()
	return ok
}

// LastTraySeenUnix 返回最近一次收到托盘消息的 Unix 秒时间戳。
func (s *Server) LastTraySeenUnix() int64 {
	return s.lastTraySee.Load()
}

// Serve 阻塞监听命名管道连接直到 ctx 取消。
func (s *Server) Serve(ctx context.Context) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		h, err := createNamedPipeInstance(s.pipeName)
		if err != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(300 * time.Millisecond):
				continue
			}
		}

		if err := connectPipeOverlapped(ctx, h); err != nil {
			_ = windows.CloseHandle(h)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue
		}
		conn, err := newPipeConn(h, true)
		if err != nil {
			_ = windows.CloseHandle(h)
			continue
		}
		go s.handleConn(ctx, conn)
	}
}

func (s *Server) handleConn(ctx context.Context, conn *pipeConn) {
	defer conn.Close()

	s.mu.Lock()
	old := s.activeConn
	s.activeConn = conn
	s.mu.Unlock()
	if old != nil && old != conn {
		_ = old.Close()
	}
	s.lastTraySee.Store(time.Now().Unix())

	stopCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopCh:
		}
	}()
	defer close(stopCh)

	defer func() {
		s.mu.Lock()
		if s.activeConn == conn {
			s.activeConn = nil
		}
		for id, ch := range s.pending {
			close(ch)
			delete(s.pending, id)
		}
		s.mu.Unlock()
	}()

	for {
		msg, err := ReadFrame(conn)
		if err != nil {
			return
		}
		s.lastTraySee.Store(time.Now().Unix())

		switch msg.Kind {
		case KindResponse:
			s.mu.Lock()
			ch := s.pending[msg.ID]
			delete(s.pending, msg.ID)
			s.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		case KindRequest:
			go s.dispatchRequest(conn, msg)
		}
	}
}

func (s *Server) dispatchRequest(conn *pipeConn, req *Message) {
	resp := &Message{
		ID:     req.ID,
		Kind:   KindResponse,
		Action: req.Action,
		OK:     true,
	}
	if s.handler == nil {
		resp.OK = false
		resp.Error = "no ipc handler configured"
	} else {
		data, err := s.handler(req.Action, req.Payload)
		if err != nil {
			resp.OK = false
			resp.Error = err.Error()
		} else if data != nil {
			raw, mErr := json.Marshal(data)
			if mErr != nil {
				resp.OK = false
				resp.Error = mErr.Error()
			} else {
				resp.Payload = raw
			}
		}
	}
	s.writeMu.Lock()
	_ = WriteFrame(conn, resp)
	s.writeMu.Unlock()
}

// CallTray 由系统服务向当前桌面托盘发起同步 RPC 请求（如桌面抓拍、微信同步、控制提示条）。
func (s *Server) CallTray(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	s.mu.Lock()
	conn := s.activeConn
	if conn == nil {
		s.mu.Unlock()
		return nil, errors.New("桌面托盘进程未连接，无法执行交互桌面操作")
	}
	id := fmt.Sprintf("svc-%d", s.reqSeq.Add(1))
	ch := make(chan *Message, 1)
	s.pending[id] = ch
	s.mu.Unlock()

	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			s.cleanupPending(id)
			return nil, err
		}
		raw = b
	}

	s.writeMu.Lock()
	err := WriteFrame(conn, &Message{
		ID:      id,
		Kind:    KindRequest,
		Action:  action,
		Payload: raw,
	})
	s.writeMu.Unlock()
	if err != nil {
		s.cleanupPending(id)
		return nil, err
	}

	select {
	case <-ctx.Done():
		s.cleanupPending(id)
		return nil, ctx.Err()
	case resp, ok := <-ch:
		if !ok || resp == nil {
			return nil, errors.New("桌面托盘连接已中断")
		}
		if !resp.OK {
			if resp.Error == "" {
				return nil, errors.New("桌面托盘执行失败")
			}
			return nil, errors.New(resp.Error)
		}
		return resp.Payload, nil
	}
}

func (s *Server) cleanupPending(id string) {
	s.mu.Lock()
	delete(s.pending, id)
	s.mu.Unlock()
}

// Client 运行在桌面托盘进程侧，保持与系统服务命名管道的双向 RPC 连接。
type Client struct {
	pipeName string
	handler  Handler

	mu      sync.Mutex
	conn    *pipeConn
	writeMu sync.Mutex
	pending map[string]chan *Message
	reqSeq  atomic.Uint64
}

// NewClient 创建命名管道客户端。
func NewClient(pipeName string, handler Handler) *Client {
	if pipeName == "" {
		pipeName = PipeName
	}
	return &Client{
		pipeName: pipeName,
		handler:  handler,
		pending:  make(map[string]chan *Message),
	}
}

func dialPipe(name string, timeout time.Duration) (*pipeConn, error) {
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	ms := uint32(timeout / time.Millisecond)
	if ms == 0 {
		ms = 1000
	}
	deadline := time.Now().Add(timeout)
	for {
		h, createErr := windows.CreateFile(
			ptr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED,
			0,
		)
		if createErr == nil && h != windows.InvalidHandle {
			conn, err := newPipeConn(h, false)
			if err != nil {
				_ = windows.CloseHandle(h)
				return nil, err
			}
			return conn, nil
		}
		if errors.Is(createErr, windows.ERROR_PIPE_BUSY) && time.Now().Before(deadline) {
			_, _, _ = procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(ptr)), uintptr(ms))
			continue
		}
		return nil, createErr
	}
}

// Connect 连接到服务端管道并启动后台读取循环。
func (c *Client) Connect(ctx context.Context, timeout time.Duration) error {
	conn, err := dialPipe(c.pipeName, timeout)
	if err != nil {
		return err
	}
	c.mu.Lock()
	old := c.conn
	c.conn = conn
	c.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	go c.readLoop(ctx, conn)
	return nil
}

// Connected 报告当前是否已连上系统服务管道。
func (c *Client) Connected() bool {
	c.mu.Lock()
	ok := c.conn != nil
	c.mu.Unlock()
	return ok
}

// Close 主动关闭客户端连接。
func (c *Client) Close() error {
	c.mu.Lock()
	conn := c.conn
	c.conn = nil
	c.mu.Unlock()
	if conn != nil {
		return conn.Close()
	}
	return nil
}

func (c *Client) readLoop(ctx context.Context, conn *pipeConn) {
	stopCh := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-stopCh:
		}
	}()
	defer close(stopCh)

	defer func() {
		_ = conn.Close()
		c.mu.Lock()
		if c.conn == conn {
			c.conn = nil
		}
		for id, ch := range c.pending {
			close(ch)
			delete(c.pending, id)
		}
		c.mu.Unlock()
	}()

	for {
		msg, err := ReadFrame(conn)
		if err != nil {
			return
		}
		switch msg.Kind {
		case KindResponse:
			c.mu.Lock()
			ch := c.pending[msg.ID]
			delete(c.pending, msg.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- msg
			}
		case KindRequest:
			go c.dispatchRequest(conn, msg)
		}
	}
}

func (c *Client) dispatchRequest(conn *pipeConn, req *Message) {
	resp := &Message{
		ID:     req.ID,
		Kind:   KindResponse,
		Action: req.Action,
		OK:     true,
	}
	if c.handler == nil {
		resp.OK = false
		resp.Error = "no tray ipc handler"
	} else {
		data, err := c.handler(req.Action, req.Payload)
		if err != nil {
			resp.OK = false
			resp.Error = err.Error()
		} else if data != nil {
			raw, mErr := json.Marshal(data)
			if mErr != nil {
				resp.OK = false
				resp.Error = mErr.Error()
			} else {
				resp.Payload = raw
			}
		}
	}
	c.writeMu.Lock()
	_ = WriteFrame(conn, resp)
	c.writeMu.Unlock()
}

// CallService 由桌面托盘向系统服务发起同步 RPC。
func (c *Client) CallService(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	c.mu.Lock()
	conn := c.conn
	if conn == nil {
		c.mu.Unlock()
		return nil, errors.New("未连接到 PCManager 系统服务")
	}
	id := fmt.Sprintf("tray-%d", c.reqSeq.Add(1))
	ch := make(chan *Message, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			c.cleanupPending(id)
			return nil, err
		}
		raw = b
	}

	c.writeMu.Lock()
	err := WriteFrame(conn, &Message{
		ID:      id,
		Kind:    KindRequest,
		Action:  action,
		Payload: raw,
	})
	c.writeMu.Unlock()
	if err != nil {
		c.cleanupPending(id)
		return nil, err
	}

	select {
	case <-ctx.Done():
		c.cleanupPending(id)
		return nil, ctx.Err()
	case resp, ok := <-ch:
		if !ok || resp == nil {
			return nil, errors.New("系统服务连接中断")
		}
		if !resp.OK {
			if resp.Error == "" {
				return nil, errors.New("系统服务执行失败")
			}
			return nil, errors.New(resp.Error)
		}
		return resp.Payload, nil
	}
}

func (c *Client) cleanupPending(id string) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// RunAutoReconnect 持续保活客户端管道连接，断线自动退避重连，供 --tray 后台协程调用。
func (c *Client) RunAutoReconnect(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if !c.Connected() {
			_ = c.Connect(ctx, 2*time.Second)
		}
		select {
		case <-ctx.Done():
			_ = c.Close()
			return
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/xtaci/smux"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/logger"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

// ConnectionState 描述当前隧道连接状态。
type ConnectionState string

const (
	StateDisconnected ConnectionState = "disconnected"
	StateConnecting   ConnectionState = "connecting"
	StateOnline       ConnectionState = "online"
)

// StatusSnapshot 对外暴露当前隧道连接健康度快照。
type StatusSnapshot struct {
	State       ConnectionState `json:"state"`
	ServerURL   string          `json:"serverUrl"`
	DeviceID    string          `json:"deviceId"`
	RTTMs       int64           `json:"rttMs"`
	LastError   string          `json:"lastError"`
	ConnectedAt int64           `json:"connectedAt"`
}

// EnrollRequest 对齐 POST /api/v1/agent/enroll 服务端请求契约。
type EnrollRequest struct {
	EnrollmentToken string `json:"enrollmentToken"`
	Token           string `json:"token,omitempty"`
	HardwareUUID    string `json:"hardwareUuid"`
	Hostname        string `json:"hostname"`
	MachineName     string `json:"machineName"`
	DeviceName      string `json:"deviceName"`
	UserName        string `json:"userName"`
	OS              string `json:"os"`
	OSVersion       string `json:"osVersion"`
	Arch            string `json:"arch"`
	CPU             string `json:"cpu"`
	Memory          string `json:"memory"`
	MemoryTotalMB   uint64 `json:"memoryTotalMb"`
	LocalIP         string `json:"localIp"`
	MAC             string `json:"mac"`
	SerialNumber    string `json:"serialNumber"`
	ClientVersion   string `json:"clientVersion"`
}

// FlexID 兼容服务端返回的数字型 uint ID 与字符串型设备 ID。
type FlexID string

func (f *FlexID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = FlexID(str)
		return nil
	}
	*f = FlexID(s)
	return nil
}

// EnrollResponse 对齐 POST /api/v1/agent/enroll 响应数据体。
type EnrollResponse struct {
	DeviceID       FlexID `json:"deviceId"`
	DeviceSecret   string `json:"deviceSecret"`
	GroupName      string `json:"groupName,omitempty"`
	AssetCode      string `json:"assetCode,omitempty"`
	AgentBrandName string `json:"agentBrandName,omitempty"`
}

// RPCHandler 处理服务端下发的 CONTROL_RPC 请求。
type RPCHandler func(ctx context.Context, action string, payload json.RawMessage) (any, error)

// DesktopStreamHandler 处理服务端按需打开的 0x02 DESKTOP_STREAM 实时桌面流。
type DesktopStreamHandler func(ctx context.Context, stream io.ReadWriteCloser)

// HeartbeatProvider 产出周期心跳载荷。
type HeartbeatProvider func() any

// ClientOptions 配置 PC-Tunnel 反向隧道客户端。
type ClientOptions struct {
	Store             *config.Store
	ClientVersion     string
	HTTPClient        *http.Client
	ProfileProvider   func() sysinfo.HardwareProfile
	HeartbeatProvider HeartbeatProvider
	HeartbeatInterval time.Duration
	OnRPC              RPCHandler
	OnDesktopStream    DesktopStreamHandler
	OnStateChanged     func(StatusSnapshot)
	OnBrandNameChanged func(brandName string)
}

// Client 负责一机一密注册、WebSocket+Smux v2 隧道保活、双向 RPC 与按需桌面流分发。
type Client struct {
	opts ClientOptions

	mu          sync.RWMutex
	state       ConnectionState
	rttMs       int64
	lastErr     string
	connectedAt int64
	session     *smux.Session
	ctrlStream  *smux.Stream
	ctrlWriteMu sync.Mutex
	pendingRPC  map[string]chan *RPCFrame
	rpcSeq      atomic.Uint64
	reconnectCh chan struct{}
}

// NewClient 创建 PC-Tunnel 客户端实例。
func NewClient(opts ClientOptions) *Client {
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{Timeout: 15 * time.Second}
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 15 * time.Second
	}
	if opts.ProfileProvider == nil {
		opts.ProfileProvider = sysinfo.CollectProfile
	}
	return &Client{
		opts:        opts,
		state:       StateDisconnected,
		pendingRPC:  make(map[string]chan *RPCFrame),
		reconnectCh: make(chan struct{}, 1),
	}
}

// Status 返回当前连接状态快照。
func (c *Client) Status() StatusSnapshot {
	cfg := config.DefaultConfig()
	if c.opts.Store != nil {
		cfg = c.opts.Store.Get()
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return StatusSnapshot{
		State:       c.state,
		ServerURL:   cfg.ServerURL,
		DeviceID:    cfg.DeviceID,
		RTTMs:       c.rttMs,
		LastError:   c.lastErr,
		ConnectedAt: c.connectedAt,
	}
}

// TriggerReconnect 主动触发立即断开并重连（例如用户修改了服务器地址后）。
func (c *Client) TriggerReconnect() {
	c.mu.RLock()
	sess := c.session
	c.mu.RUnlock()
	if sess != nil {
		_ = sess.Close()
	}
	select {
	case c.reconnectCh <- struct{}{}:
	default:
	}
}

// SendEvent 通过已建立的 0x01 CONTROL_RPC 流向服务端发送事件帧（如心跳、ota_status）。
func (c *Client) SendEvent(action string, payload any) error {
	c.mu.RLock()
	stream := c.ctrlStream
	c.mu.RUnlock()
	if stream == nil {
		return errors.New("tunnel control stream not connected")
	}
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		raw = b
	}
	frame := &RPCFrame{
		ID:      fmt.Sprintf("ev-%d", c.rpcSeq.Add(1)),
		Type:    "event",
		Action:  action,
		Payload: raw,
		OK:      true,
	}
	c.ctrlWriteMu.Lock()
	err := WriteRPCFrame(stream, frame)
	c.ctrlWriteMu.Unlock()
	return err
}

// CallServer 通过 0x01 CONTROL_RPC 流向服务端发起同步 RPC 请求并等待响应。
func (c *Client) CallServer(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	c.mu.RLock()
	stream := c.ctrlStream
	c.mu.RUnlock()
	if stream == nil {
		return nil, errors.New("tunnel control stream not connected")
	}
	id := fmt.Sprintf("req-%d", c.rpcSeq.Add(1))
	ch := make(chan *RPCFrame, 1)

	c.mu.Lock()
	c.pendingRPC[id] = ch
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

	started := time.Now()
	c.ctrlWriteMu.Lock()
	err := WriteRPCFrame(stream, &RPCFrame{
		ID:      id,
		Type:    "request",
		Action:  action,
		Payload: raw,
	})
	c.ctrlWriteMu.Unlock()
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
			return nil, errors.New("tunnel disconnected while awaiting rpc response")
		}
		rtt := time.Since(started).Milliseconds()
		if rtt < 1 {
			rtt = 1
		}
		c.mu.Lock()
		c.rttMs = rtt
		c.mu.Unlock()
		if !resp.OK && resp.Error != "" {
			return nil, errors.New(resp.Error)
		}
		return resp.Payload, nil
	}
}

func (c *Client) cleanupPending(id string) {
	c.mu.Lock()
	delete(c.pendingRPC, id)
	c.mu.Unlock()
}

// Run 启动带指数退避与 5 次连败服务器回退机制的隧道主循环。
func (c *Client) Run(ctx context.Context) error {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		cfg := c.opts.Store.Get()
		if strings.TrimSpace(cfg.ServerURL) == "" {
			c.setState(StateDisconnected, "未配置服务端地址")
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-c.reconnectCh:
			case <-time.After(3 * time.Second):
			}
			continue
		}

		c.setState(StateConnecting, "")
		err := c.connectAndServeOnce(ctx)
		if ctx.Err() != nil {
			c.setState(StateDisconnected, "")
			return ctx.Err()
		}

		if err != nil {
			c.setState(StateDisconnected, err.Error())
			logger.Warn("tunnel", "隧道连接中断/握手失败: %v", err)
			c.handleFailureFallback()
		} else {
			c.setState(StateDisconnected, "")
			backoff = time.Second
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.reconnectCh:
			backoff = time.Second
		case <-time.After(backoff):
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func (c *Client) handleFailureFallback() {
	if c.opts.Store == nil {
		return
	}
	var rolledBack bool
	var restored string
	_, _ = c.opts.Store.Update(func(cfg *config.AgentConfig) error {
		rolledBack, restored = cfg.RecordHandshakeFailure()
		return nil
	})
	if rolledBack {
		logger.Warn("tunnel", "新服务器连续 %d 次握手失败，已自动回退至原已验证服务器: %s",
			config.MaxServerHandshakeFailures, restored)
	}
}

// Enroll 执行 POST /api/v1/agent/enroll 一机一密注册换取 deviceId 与 deviceSecret。
func (c *Client) Enroll(ctx context.Context, serverURL, token string) (*EnrollResponse, error) {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		return nil, errors.New("服务端地址为空")
	}
	prof := c.opts.ProfileProvider()
	payload := EnrollRequest{
		EnrollmentToken: strings.TrimSpace(token),
		Token:           strings.TrimSpace(token),
		HardwareUUID:    prof.HardwareUUID,
		Hostname:        prof.Hostname,
		MachineName:     prof.Hostname,
		DeviceName:      prof.Hostname,
		UserName:        prof.Username,
		OS:              "Windows",
		OSVersion:       prof.OSVersion,
		Arch:            prof.Arch,
		CPU:             prof.CPUModel,
		Memory:          fmt.Sprintf("%.0f GB", float64(prof.TotalMemoryMB)/1024.0),
		MemoryTotalMB:   prof.TotalMemoryMB,
		LocalIP:         prof.LocalIP,
		MAC:             prof.MACAddress,
		SerialNumber:    prof.SerialNumber,
		ClientVersion:   c.opts.ClientVersion,
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/agent/enroll", bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.opts.ClientVersion != "" {
		req.Header.Set("X-Client-Version", c.opts.ClientVersion)
	}

	resp, err := c.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求注册接口失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("注册被拒绝 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var envelope struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    *EnrollResponse `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil && envelope.Data != nil && envelope.Data.DeviceID != "" {
		if envelope.Code != 0 {
			return nil, fmt.Errorf("注册失败: %s", envelope.Message)
		}
		return envelope.Data, nil
	}
	var flat EnrollResponse
	if err := json.Unmarshal(body, &flat); err == nil && flat.DeviceID != "" {
		return &flat, nil
	}
	return nil, fmt.Errorf("注册响应缺少 deviceId: %s", strings.TrimSpace(string(body)))
}

// connectAndServeOnce 建立一次完整的 Enroll(按需) -> WS -> Smux v2 -> 0x01 CONTROL_RPC 会话并服务直至断开。
func (c *Client) connectAndServeOnce(ctx context.Context) error {
	cfg := c.opts.Store.Get()

	// 若尚未持有 DeviceID/DeviceSecret，先通过一机一密注册换取凭据
	if cfg.DeviceID == "" || cfg.DeviceSecret == "" {
		enrolled, err := c.Enroll(ctx, cfg.ServerURL, cfg.EnrollmentToken)
		if err != nil {
			return err
		}
		var brandUpdated string
		updated, err := c.opts.Store.Update(func(ac *config.AgentConfig) error {
			ac.DeviceID = string(enrolled.DeviceID)
			ac.DeviceSecret = enrolled.DeviceSecret
			if enrolled.AssetCode != "" {
				ac.MCMSAssetCode = enrolled.AssetCode
			}
			if enrolled.GroupName != "" {
				ac.GroupName = enrolled.GroupName
			}
			if cleaned := config.SanitizeBrandName(enrolled.AgentBrandName); cleaned != "" {
				if cleaned != ac.EffectiveBrandName() || ac.BrandName != cleaned {
					ac.BrandName = cleaned
					brandUpdated = cleaned
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		cfg = updated
		logger.Info("tunnel", "设备一机一密注册成功: deviceId=%s", cfg.DeviceID)
		if brandUpdated != "" {
			logger.Info("tunnel", "注册响应同步企业定制名称: %s", brandUpdated)
			if c.opts.OnBrandNameChanged != nil {
				c.opts.OnBrandNameChanged(brandUpdated)
			}
		}
	}

	wsURL, err := BuildTunnelWSURL(cfg.ServerURL)
	if err != nil {
		return err
	}
	headers := http.Header{}
	headers.Set("X-Device-ID", cfg.DeviceID)
	headers.Set("X-Device-Secret", cfg.DeviceSecret)
	headers.Set("X-Client-Version", c.opts.ClientVersion)

	dialer := websocket.Dialer{
		HandshakeTimeout: 15 * time.Second,
		Proxy:            http.ProxyFromEnvironment,
	}
	started := time.Now()
	wsConn, resp, err := dialer.DialContext(ctx, wsURL, headers)
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			// 设备密钥失效时清理本地凭据以便下轮重新 Enroll
			_, _ = c.opts.Store.Update(func(ac *config.AgentConfig) error {
				ac.DeviceID = ""
				ac.DeviceSecret = ""
				return nil
			})
			return fmt.Errorf("隧道鉴权失败 (HTTP %d)，将在下轮重新注册", resp.StatusCode)
		}
		return fmt.Errorf("连接 WebSocket 隧道失败: %w", err)
	}

	smuxCfg := smux.DefaultConfig()
	smuxCfg.Version = 2
	smuxCfg.KeepAliveInterval = 25 * time.Second
	smuxCfg.KeepAliveTimeout = 75 * time.Second
	smuxCfg.MaxFrameSize = 16384
	smuxCfg.MaxReceiveBuffer = 4 * 1024 * 1024
	smuxCfg.MaxStreamBuffer = 1 * 1024 * 1024

	sess, err := smux.Client(NewWSNetConn(wsConn), smuxCfg)
	if err != nil {
		_ = wsConn.Close()
		return fmt.Errorf("初始化 Smux v2 会话失败: %w", err)
	}

	ctrlStream, err := sess.OpenStream()
	if err != nil {
		_ = sess.Close()
		return fmt.Errorf("打开 0x01 CONTROL_RPC 流失败: %w", err)
	}
	if _, err := ctrlStream.Write([]byte{StreamControlRPC}); err != nil {
		_ = ctrlStream.Close()
		_ = sess.Close()
		return fmt.Errorf("写入 CONTROL_RPC 流头失败: %w", err)
	}

	rtt := time.Since(started).Milliseconds()
	if rtt < 1 {
		rtt = 1
	}

	c.mu.Lock()
	c.session = sess
	c.ctrlStream = ctrlStream
	c.rttMs = rtt
	c.connectedAt = time.Now().Unix()
	c.mu.Unlock()

	// 握手成功，固化已验证服务器基线
	_, _ = c.opts.Store.Update(func(ac *config.AgentConfig) error {
		ac.MarkServerVerified()
		return nil
	})
	c.setState(StateOnline, "")
	logger.Info("tunnel", "PC-Tunnel Smux v2 已上线 (%s, RTT=%dms)", cfg.ServerURL, rtt)

	sessCtx, cancelSess := context.WithCancel(ctx)
	defer func() {
		cancelSess()
		_ = ctrlStream.Close()
		_ = sess.Close()
		c.mu.Lock()
		c.session = nil
		c.ctrlStream = nil
		for id, ch := range c.pendingRPC {
			close(ch)
			delete(c.pendingRPC, id)
		}
		c.mu.Unlock()
	}()

	errCh := make(chan error, 3)

	// 1. 主控制流读循环（接收服务端 RPC 请求 & 响应）
	go func() {
		errCh <- c.readControlStream(sessCtx, ctrlStream)
	}()

	// 2. 接受服务端主动打开的 Smux 流（0x01 CONTROL_RPC / 0x02 DESKTOP_STREAM）
	go func() {
		errCh <- c.acceptServerStreams(sessCtx, sess)
	}()

	// 3. 定时心跳上报循环
	go func() {
		c.heartbeatLoop(sessCtx)
	}()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-errCh:
		return err
	}
}

// SendHeartbeat 以 RPC request 形式上报心跳并解析服务端 ACK 中的动态品牌名等元数据。
func (c *Client) SendHeartbeat(ctx context.Context, payload any) error {
	hbCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	raw, err := c.CallServer(hbCtx, ActionHeartbeat, payload)
	if err != nil {
		return err
	}
	if len(raw) > 0 {
		var ack struct {
			AgentBrandName string `json:"agentBrandName"`
		}
		if json.Unmarshal(raw, &ack) == nil && strings.TrimSpace(ack.AgentBrandName) != "" {
			c.applyServerBrandName(ack.AgentBrandName)
		}
	}
	return nil
}

func (c *Client) applyServerBrandName(raw string) {
	if c.opts.Store == nil {
		return
	}
	cleaned := config.SanitizeBrandName(raw)
	if cleaned == "" {
		return
	}
	cur := c.opts.Store.Get()
	if cur.BrandName == cleaned && cur.EffectiveBrandName() == cleaned {
		return
	}
	_, err := c.opts.Store.Update(func(ac *config.AgentConfig) error {
		ac.BrandName = cleaned
		return nil
	})
	if err != nil {
		logger.Warn("tunnel", "保存服务端品牌名失败: %v", err)
		return
	}
	logger.Info("tunnel", "已同步服务端定制品牌名: %s", cleaned)
	if c.opts.OnBrandNameChanged != nil {
		c.opts.OnBrandNameChanged(cleaned)
	}
}

func (c *Client) heartbeatLoop(ctx context.Context) {
	send := func() {
		if c.opts.HeartbeatProvider == nil {
			return
		}
		payload := c.opts.HeartbeatProvider()
		_ = c.SendHeartbeat(ctx, payload)
	}
	send()
	ticker := time.NewTicker(c.opts.HeartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			send()
		}
	}
}

func (c *Client) readControlStream(ctx context.Context, stream *smux.Stream) error {
	for {
		frame, err := ReadRPCFrame(stream)
		if err != nil {
			return err
		}
		switch frame.Type {
		case "response", "resp":
			c.mu.Lock()
			ch := c.pendingRPC[frame.ID]
			delete(c.pendingRPC, frame.ID)
			c.mu.Unlock()
			if ch != nil {
				ch <- frame
			}
		case "request", "req", "event", "":
			go c.handleInboundRPC(ctx, stream, frame)
		}
	}
}

func (c *Client) handleInboundRPC(ctx context.Context, stream *smux.Stream, req *RPCFrame) {
	// 单向 event 帧无论是否带有 ID 均不回发响应帧（防止向服务端发送无意义的空 response）
	if req.Type == "event" {
		if c.opts.OnRPC != nil {
			_, _ = c.opts.OnRPC(ctx, req.Action, req.Payload)
		}
		return
	}
	resp := &RPCFrame{
		ID:     req.ID,
		Type:   "response",
		Action: req.Action,
		OK:     true,
	}
	if c.opts.OnRPC == nil {
		resp.OK = false
		resp.Error = "agent rpc handler unavailable"
	} else {
		data, err := c.opts.OnRPC(ctx, req.Action, req.Payload)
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
	c.ctrlWriteMu.Lock()
	_ = WriteRPCFrame(stream, resp)
	c.ctrlWriteMu.Unlock()
}

func (c *Client) acceptServerStreams(ctx context.Context, sess *smux.Session) error {
	for {
		stream, err := sess.AcceptStream()
		if err != nil {
			return err
		}
		go c.dispatchServerStream(ctx, stream)
	}
}

func (c *Client) dispatchServerStream(ctx context.Context, stream *smux.Stream) {
	var kind [1]byte
	if _, err := io.ReadFull(stream, kind[:]); err != nil {
		_ = stream.Close()
		return
	}
	switch kind[0] {
	case StreamControlRPC:
		defer stream.Close()
		frame, err := ReadRPCFrame(stream)
		if err != nil {
			return
		}
		if frame.Type == "event" {
			if c.opts.OnRPC != nil {
				_, _ = c.opts.OnRPC(ctx, frame.Action, frame.Payload)
			}
			return
		}
		resp := &RPCFrame{
			ID:     frame.ID,
			Type:   "response",
			Action: frame.Action,
			OK:     true,
		}
		if c.opts.OnRPC == nil {
			resp.OK = false
			resp.Error = "agent rpc handler unavailable"
		} else {
			data, err := c.opts.OnRPC(ctx, frame.Action, frame.Payload)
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
		_ = WriteRPCFrame(stream, resp)
	case StreamDesktopStream:
		if c.opts.OnDesktopStream != nil {
			c.opts.OnDesktopStream(ctx, stream)
		} else {
			_ = stream.Close()
		}
	default:
		_ = stream.Close()
	}
}

func (c *Client) setState(st ConnectionState, lastErr string) {
	c.mu.Lock()
	c.state = st
	c.lastErr = lastErr
	c.mu.Unlock()
	if c.opts.OnStateChanged != nil {
		c.opts.OnStateChanged(c.Status())
	}
}

// BuildTunnelWSURL 将 HTTP(S) 服务端基址转换为 ws(s)://host/api/v1/agent/tunnel。
func BuildTunnelWSURL(serverURL string) (string, error) {
	s := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if s == "" {
		return "", errors.New("服务端地址为空")
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("解析服务端 URL 失败: %w", err)
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "wss":
		u.Scheme = "wss"
	case "http", "ws":
		u.Scheme = "ws"
	default:
		return "", fmt.Errorf("不支持的服务端协议: %s", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/agent/tunnel"
	return u.String(), nil
}

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
)

const (
	speedtestMaxConcurrency   = 4
	speedtestChunkSize        = 64 * 1024        // 64 KiB pre-initialized read-only chunk
	speedtestDownDefaultBytes = 32 * 1024 * 1024 // 32 MiB
	speedtestDownMinBytes     = 64 * 1024        // 64 KiB
	speedtestDownMaxBytes     = 64 * 1024 * 1024 // 64 MiB
	speedtestUpMaxBytes       = 32 * 1024 * 1024 // 32 MiB
)

// speedtestChunk is a read-only 64 KiB pseudo-random byte buffer shared across all
// streaming downloads so /speedtest/down incurs zero disk IO and zero large heap allocations
// while defeating transparent HTTP/VPN compression.
var speedtestChunk = initSpeedtestChunk()

func initSpeedtestChunk() []byte {
	buf := make([]byte, speedtestChunkSize)
	var x uint64 = 0x9E3779B97F4A7C15
	for i := 0; i < len(buf); i++ {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		buf[i] = byte(x)
	}
	return buf
}

func (s *Server) acquireSpeedtestSlot() bool {
	if s.speedtestSem == nil {
		return true
	}
	select {
	case s.speedtestSem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Server) releaseSpeedtestSlot() {
	if s.speedtestSem == nil {
		return
	}
	<-s.speedtestSem
}

// GET /api/v1/agent/speedtest/ping
func (s *Server) handleAgentSpeedtestPing(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	OK(c, gin.H{
		"pong":       true,
		"serverTime": time.Now().UTC(),
	})
}

// GET /api/v1/agent/speedtest/down?bytes=33554432
func (s *Server) handleAgentSpeedtestDown(c *gin.Context) {
	if !s.acquireSpeedtestSlot() {
		Fail(c, http.StatusTooManyRequests, 429, "服务端测速通道繁忙，请稍后重试")
		return
	}
	defer s.releaseSpeedtestSlot()

	totalBytes := int64(speedtestDownDefaultBytes)
	if raw := strings.TrimSpace(c.Query("bytes")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			totalBytes = parsed
		}
	}
	if totalBytes < speedtestDownMinBytes {
		totalBytes = speedtestDownMinBytes
	}
	if totalBytes > speedtestDownMaxBytes {
		totalBytes = speedtestDownMaxBytes
	}

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Length", strconv.FormatInt(totalBytes, 10))
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	ctx := c.Request.Context()
	flusher, canFlush := c.Writer.(http.Flusher)

	var remaining = totalBytes
	chunkLen := int64(len(speedtestChunk))
	writes := 0
	for remaining > 0 {
		if ctx.Err() != nil {
			return
		}
		n := chunkLen
		if remaining < n {
			n = remaining
		}
		written, err := c.Writer.Write(speedtestChunk[:n])
		if err != nil {
			return
		}
		remaining -= int64(written)
		writes++
		if canFlush && writes%4 == 0 {
			flusher.Flush()
		}
	}
	if canFlush {
		flusher.Flush()
	}
}

// POST /api/v1/agent/speedtest/up
func (s *Server) handleAgentSpeedtestUp(c *gin.Context) {
	if !s.acquireSpeedtestSlot() {
		Fail(c, http.StatusTooManyRequests, 429, "服务端测速通道繁忙，请稍后重试")
		return
	}
	defer s.releaseSpeedtestSlot()

	c.Header("Cache-Control", "no-store")
	start := time.Now()
	limited := http.MaxBytesReader(c.Writer, c.Request.Body, speedtestUpMaxBytes)
	received, err := io.Copy(io.Discard, limited)
	durMs := time.Since(start).Milliseconds()
	if durMs == 0 && received > 0 {
		durMs = 1
	}

	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			Fail(c, http.StatusRequestEntityTooLarge, 413, "上传测速数据超过 32 MiB 上限")
			return
		}
		if c.Request.Context().Err() != nil {
			return
		}
		BadRequest(c, "读取上传测速流失败: "+err.Error())
		return
	}

	OK(c, gin.H{
		"receivedBytes": received,
		"durationMs":    durMs,
	})
}

// POST /api/v1/devices/:id/net-diagnose
func (s *Server) handleDeviceNetDiagnose(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权诊断该设备")
		return
	}

	var req struct {
		RunLinkCheck   *bool  `json:"runLinkCheck"`
		RunSpeedTest   bool   `json:"runSpeedTest"`
		SpeedMode      string `json:"speedMode"`
		TCPProbeTarget string `json:"tcpProbeTarget"`
	}
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			BadRequest(c, "无效的网络诊断请求参数")
			return
		}
	}

	tcpTarget := strings.TrimSpace(req.TCPProbeTarget)
	runLinkCheck := false
	if req.RunLinkCheck != nil {
		runLinkCheck = *req.RunLinkCheck
	} else if !req.RunSpeedTest && tcpTarget == "" {
		runLinkCheck = true
	}

	speedMode := strings.ToLower(strings.TrimSpace(req.SpeedMode))
	if req.RunSpeedTest && speedMode != "internet" {
		speedMode = "server"
	}

	if !s.hub.IsDeviceOnline(dev.ID) {
		Fail(c, http.StatusConflict, 409, "设备当前离线，无法执行实时网络诊断")
		return
	}

	rpcPayload := map[string]any{
		"runLinkCheck":   runLinkCheck,
		"runSpeedTest":   req.RunSpeedTest,
		"speedMode":      speedMode,
		"tcpProbeTarget": tcpTarget,
	}
	reqJSON, _ := json.Marshal(rpcPayload)

	cmdID := "netdiag-" + auth.RandomHex(8)
	cmd := &model.DeviceCommand{
		CommandID: cmdID,
		DeviceID:  dev.ID,
		Action:    tunnel.ActionNetDiagnose,
		Payload:   string(reqJSON),
		Status:    "dispatched",
		CreatedBy: ua.User.Username,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.db.Create(cmd).Error; err != nil {
		ServerError(c, "记录诊断任务失败")
		return
	}

	timeout := 20 * time.Second
	if req.RunSpeedTest {
		timeout = 50 * time.Second
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()

	resp, err := s.hub.SendRequest(ctx, dev.ID, cmdID, tunnel.ActionNetDiagnose, rpcPayload)
	now := time.Now().UTC()
	if err != nil {
		status := "failed"
		if errors.Is(err, context.DeadlineExceeded) {
			status = "timeout"
		}
		_ = s.db.Model(cmd).Updates(map[string]any{
			"status":      status,
			"error_msg":   err.Error(),
			"executed_at": now,
		}).Error
		if errors.Is(err, context.DeadlineExceeded) {
			Fail(c, http.StatusGatewayTimeout, 504, "远程网络诊断超时，请稍后重试")
			return
		}
		ServerError(c, "远程网络诊断失败: "+err.Error())
		return
	}

	var report map[string]any
	if resp != nil && len(resp.Payload) > 0 {
		if err := json.Unmarshal(resp.Payload, &report); err != nil {
			_ = s.db.Model(cmd).Updates(map[string]any{
				"status":      "failed",
				"error_msg":   "invalid report json: " + err.Error(),
				"executed_at": now,
			}).Error
			ServerError(c, "解析客户端诊断报告失败")
			return
		}
	}
	if report == nil {
		report = map[string]any{}
	}

	summary := summarizeNetDiagnoseReport(resp.Payload)
	_ = s.db.Model(cmd).Updates(map[string]any{
		"status":      "success",
		"result":      summary,
		"executed_at": now,
	}).Error

	_ = s.db.Create(&model.AuditLog{
		UserID:     ua.User.ID,
		Username:   ua.User.Username,
		Action:     "device.net_diagnose",
		Resource:   "devices",
		ResourceID: strconv.FormatUint(uint64(dev.ID), 10),
		Method:     http.MethodPost,
		Path:       c.Request.URL.Path,
		StatusCode: http.StatusOK,
		ClientIP:   c.ClientIP(),
		Detail:     summary,
		CreatedAt:  now,
	}).Error

	OK(c, report)
}

func summarizeNetDiagnoseReport(raw json.RawMessage) string {
	var parsed struct {
		Topology *struct {
			AdapterName   string `json:"adapterName"`
			LinkSpeedMbps int64  `json:"linkSpeedMbps"`
			LinkDegraded  bool   `json:"linkDegraded"`
			GatewayIP     string `json:"gatewayIp"`
		} `json:"topology"`
		LinkCheck *struct {
			Verdict string `json:"verdict"`
			Summary string `json:"summary"`
		} `json:"linkCheck"`
		TCPProbe *struct {
			Target       string  `json:"target"`
			Reachable    bool    `json:"reachable"`
			AvgLatencyMs float64 `json:"avgLatencyMs"`
		} `json:"tcpProbe"`
		SpeedTest *struct {
			Mode         string  `json:"mode"`
			DownloadMbps float64 `json:"downloadMbps"`
			UploadMbps   float64 `json:"uploadMbps"`
			PingMs       float64 `json:"pingMs"`
		} `json:"speedTest"`
	}
	_ = json.Unmarshal(raw, &parsed)

	parts := make([]string, 0, 4)
	if parsed.Topology != nil {
		seg := fmt.Sprintf("网关=%s", parsed.Topology.GatewayIP)
		if parsed.Topology.LinkSpeedMbps > 0 {
			seg += fmt.Sprintf(" 速率=%dMbps", parsed.Topology.LinkSpeedMbps)
		}
		if parsed.Topology.LinkDegraded {
			seg += "(百兆降速)"
		}
		parts = append(parts, seg)
	}
	if parsed.LinkCheck != nil && (parsed.LinkCheck.Verdict != "" || parsed.LinkCheck.Summary != "") {
		parts = append(parts, fmt.Sprintf("链路=%s(%s)", parsed.LinkCheck.Verdict, parsed.LinkCheck.Summary))
	}
	if parsed.TCPProbe != nil && parsed.TCPProbe.Target != "" {
		state := "不通"
		if parsed.TCPProbe.Reachable {
			state = fmt.Sprintf("通/%.1fms", parsed.TCPProbe.AvgLatencyMs)
		}
		parts = append(parts, fmt.Sprintf("TCP[%s]=%s", parsed.TCPProbe.Target, state))
	}
	if parsed.SpeedTest != nil {
		parts = append(parts, fmt.Sprintf("测速(%s)=下载%.1fMbps/上传%.1fMbps/延迟%.1fms",
			parsed.SpeedTest.Mode, parsed.SpeedTest.DownloadMbps, parsed.SpeedTest.UploadMbps, parsed.SpeedTest.PingMs))
	}
	if len(parts) == 0 {
		return "网络诊断完成"
	}
	return strings.Join(parts, " | ")
}

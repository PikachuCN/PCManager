package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/netiputil"
	"github.com/pcmanager/pcmanager-server/internal/ota"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/pcmanager/pcmanager-server/internal/wechat"
	"gorm.io/gorm"
)

const ctxAgentDeviceKey = "agentDevice"

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  32 * 1024,
	WriteBufferSize: 32 * 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

func getAgentDevice(c *gin.Context) *model.Device {
	if v, ok := c.Get(ctxAgentDeviceKey); ok {
		if d, ok := v.(*model.Device); ok {
			return d
		}
	}
	return nil
}

// authenticateAgentDevice verifies X-Device-ID (numeric ID or HardwareUUID) + X-Device-Secret (SHA256 hash).
func (s *Server) authenticateAgentDevice(deviceIDHeader, deviceSecret string) (*model.Device, error) {
	idStr := strings.TrimSpace(deviceIDHeader)
	secret := strings.TrimSpace(deviceSecret)
	if idStr == "" || secret == "" {
		return nil, errors.New("missing X-Device-ID or X-Device-Secret")
	}

	var dev model.Device
	var err error
	if num, parseErr := strconv.ParseUint(idStr, 10, 64); parseErr == nil && num > 0 {
		err = s.db.First(&dev, uint(num)).Error
	} else {
		err = s.db.Where("hardware_uuid = ?", idStr).First(&dev).Error
	}
	if err != nil {
		return nil, errors.New("device not found")
	}
	if dev.Status < 0 {
		return nil, errors.New("device deactivated")
	}

	expectedHash := security.HashSHA256Hex(secret)
	if !security.ConstantTimeEqual(expectedHash, dev.DeviceSecretHash) {
		return nil, errors.New("invalid device secret")
	}
	return &dev, nil
}

// AgentSecretMiddleware validates per-device credentials for /api/v1/agent/* HTTP APIs.
func (s *Server) AgentSecretMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		dev, err := s.authenticateAgentDevice(c.GetHeader("X-Device-ID"), c.GetHeader("X-Device-Secret"))
		if err != nil {
			Unauthorized(c, err.Error())
			c.Abort()
			return
		}
		if cv := strings.TrimSpace(c.GetHeader("X-Client-Version")); cv != "" && cv != dev.ClientVersion {
			dev.ClientVersion = cv
			_ = s.db.Model(&model.Device{}).Where("id = ?", dev.ID).Update("client_version", cv).Error
		}
		c.Set(ctxAgentDeviceKey, dev)
		c.Next()
	}
}

// wireTunnelHub attaches PCManager domain handlers to PC-Tunnel Smux v2 lifecycle & Control RPC events.
func (s *Server) wireTunnelHub() {
	s.hub.OnConnect = func(sess *tunnel.AgentSession) {
		now := time.Now().UTC()
		updates := map[string]any{
			"last_online_at": now,
		}
		if sess.ClientVersion != "" {
			updates["client_version"] = sess.ClientVersion
		}
		_ = s.db.Model(&model.Device{}).Where("id = ?", sess.DeviceID).Updates(updates).Error
		log.Printf("[tunnel] PC agent connected: deviceId=%d uuid=%s ver=%s remote=%s",
			sess.DeviceID, sess.HardwareUUID, sess.ClientVersion, sess.RemoteAddr)
	}

	s.hub.OnDisconnect = func(sess *tunnel.AgentSession) {
		log.Printf("[tunnel] PC agent disconnected: deviceId=%d uuid=%s", sess.DeviceID, sess.HardwareUUID)
	}

	s.hub.OnControlFrame = func(sess *tunnel.AgentSession, frame *tunnel.ControlFrame) (any, error) {
		var dev model.Device
		if err := s.db.First(&dev, sess.DeviceID).Error; err != nil {
			return nil, err
		}

		switch frame.Action {
		case tunnel.ActionHeartbeat:
			return s.processAgentHeartbeat(&dev, frame.Payload, sess.RemoteAddr)

		case tunnel.ActionCaptureSnapshot:
			if err := s.snapshots.HandleSnapshotPayload(dev.ID, frame.Payload); err != nil {
				return nil, err
			}
			return gin.H{"saved": true}, nil

		case tunnel.ActionCommandResult:
			return s.processCommandResult(&dev, frame.Payload)

		case tunnel.ActionAuditShot:
			return s.processAuditShotJSON(&dev, frame.Payload)

		case tunnel.ActionOtaStatus:
			var rep ota.OtaStatusReport
			if err := json.Unmarshal(frame.Payload, &rep); err != nil {
				return nil, err
			}
			task, tripped, err := s.otaSvc.ReportTaskStatus(dev.ID, rep)
			if err != nil {
				return nil, err
			}
			return gin.H{"taskId": task.ID, "status": task.Status, "circuitBreakerTripped": tripped}, nil

		case tunnel.ActionWxDbKeyReport:
			var req struct {
				Account           string `json:"account"`
				AccountDir        string `json:"accountDir"`
				KeyHex            string `json:"keyHex"`
				WeChatVersion     int    `json:"weChatVersion"`
				WeChatFullVersion string `json:"weChatFullVersion"`
			}
			if err := json.Unmarshal(frame.Payload, &req); err != nil {
				return nil, err
			}
			rec, err := s.wxSvc.SaveDbKey(&dev, req.Account, req.AccountDir, req.KeyHex, req.WeChatVersion, req.WeChatFullVersion)
			if err != nil {
				return nil, err
			}
			return gin.H{"id": rec.ID, "protected": true}, nil

		case tunnel.ActionWxSyncContacts:
			var p wechat.SyncPayload
			if err := json.Unmarshal(frame.Payload, &p); err != nil {
				return nil, err
			}
			return s.wxSvc.SyncContacts(&dev, p)

		case tunnel.ActionWxSyncMessages:
			var p wechat.IngestMessagesPayload
			if err := json.Unmarshal(frame.Payload, &p); err != nil {
				return nil, err
			}
			inserted, err := s.wxSvc.IngestMessages(p)
			if err != nil {
				return nil, err
			}
			return gin.H{"inserted": inserted}, nil

		case tunnel.ActionWxUiRoster:
			var req struct {
				Items []wechat.UiRosterItem `json:"items"`
			}
			if err := json.Unmarshal(frame.Payload, &req); err != nil {
				return nil, err
			}
			n := s.wxSvc.IngestUiRoster(&dev, req.Items)
			return gin.H{"count": n}, nil

		case tunnel.ActionWxActivity:
			var req struct {
				Items []wechat.ActivityItem `json:"items"`
			}
			if err := json.Unmarshal(frame.Payload, &req); err != nil {
				return nil, err
			}
			n := s.wxSvc.IngestActivities(&dev, req.Items)
			return gin.H{"count": n}, nil

		default:
			return gin.H{"ignored": true}, nil
		}
	}
}

// POST /api/v1/agent/enroll — Validates EnrollmentToken, idempotently registers PC by HardwareUUID,
// and issues a per-device secret stored only as its SHA-256 hash.
func (s *Server) handleAgentEnroll(c *gin.Context) {
	var req struct {
		EnrollmentToken string `json:"enrollmentToken"`
		Token           string `json:"token"`
		HardwareUUID    string `json:"hardwareUuid" binding:"required"`
		Hostname        string `json:"hostname"`
		MachineName     string `json:"machineName"`
		DeviceName      string `json:"deviceName"`
		UserName        string `json:"userName"`
		Username        string `json:"username"`
		OS              string `json:"os"`
		OSVersion       string `json:"osVersion"`
		Arch            string `json:"arch"`
		CPU             string `json:"cpu"`
		CPUModel        string `json:"cpuModel"`
		Memory          string `json:"memory"`
		MemoryTotalMB   int64  `json:"memoryTotalMb"`
		TotalMemoryMB   int64  `json:"totalMemoryMb"`
		GPU             string `json:"gpu"`
		Motherboard     string `json:"motherboard"`
		BIOS            string `json:"bios"`
		SerialNumber    string `json:"serialNumber"`
		DisksJSON       string `json:"disksJson"`
		MAC             string `json:"mac"`
		MACAddress      string `json:"macAddress"`
		LocalIP         string `json:"localIp"`
		LanIP           string `json:"lanIp"`
		PublicIP        string `json:"publicIp"`
		ClientVersion   string `json:"clientVersion"`
		KmsStatus       string `json:"kmsStatus"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供有效的硬件指纹 hardwareUuid")
		return
	}
	if req.UserName == "" {
		req.UserName = req.Username
	}
	if req.CPU == "" {
		req.CPU = req.CPUModel
	}
	if req.MemoryTotalMB == 0 {
		req.MemoryTotalMB = req.TotalMemoryMB
	}
	if req.Memory == "" && req.MemoryTotalMB > 0 {
		req.Memory = fmt.Sprintf("%.0f GB", float64(req.MemoryTotalMB)/1024.0)
	}
	if req.MAC == "" {
		req.MAC = req.MACAddress
	}
	if req.LocalIP == "" {
		req.LocalIP = req.LanIP
	}
	if req.OS == "" && req.OSVersion != "" {
		req.OS = "Windows"
	}

	tokenStr := strings.TrimSpace(req.EnrollmentToken)
	if tokenStr == "" {
		tokenStr = strings.TrimSpace(req.Token)
	}
	if tokenStr == "" {
		Unauthorized(c, "缺少注册口令 enrollmentToken")
		return
	}

	var et model.EnrollmentToken
	if err := s.db.Where("token = ?", tokenStr).First(&et).Error; err != nil {
		Unauthorized(c, "无效的注册口令")
		return
	}
	if !et.Enabled {
		Forbidden(c, "该注册口令已禁用")
		return
	}
	now := time.Now().UTC()
	if et.ExpiresAt != nil && now.After(*et.ExpiresAt) {
		Forbidden(c, "该注册口令已过期")
		return
	}

	hwUUID := strings.TrimSpace(req.HardwareUUID)
	if req.MachineName == "" {
		req.MachineName = req.Hostname
	}
	if req.Hostname == "" {
		req.Hostname = req.MachineName
	}
	if req.DeviceName == "" {
		req.DeviceName = req.MachineName
	}
	if req.Arch == "" {
		req.Arch = "amd64"
	}

	plainSecret := "pcm_" + auth.RandomHex(24)
	secretHash := security.HashSHA256Hex(plainSecret)

	var dev model.Device
	err := s.db.Where("hardware_uuid = ?", hwUUID).First(&dev).Error
	isNew := errors.Is(err, gorm.ErrRecordNotFound)
	if !isNew && err != nil {
		ServerError(c, "查询设备失败")
		return
	}
	if isNew && et.MaxUses > 0 && et.UsedCount >= et.MaxUses {
		Forbidden(c, "该注册口令已达到最大使用次数")
		return
	}

	pubIP, _ := netiputil.SelectPreferredPublicIP(dev.PublicIP, req.PublicIP)
	if pubIP == "" {
		pubIP, _ = netiputil.SelectPreferredPublicIP("", c.ClientIP())
	}
	ipLoc := ""
	if pubIP != "" {
		ipLoc = s.geo.Lookup(pubIP)
	} else if req.LocalIP != "" {
		ipLoc = s.geo.Lookup(req.LocalIP)
	}

	if isNew {
		dev = model.Device{
			HardwareUUID:     hwUUID,
			DeviceSecretHash: secretHash,
			GroupID:          et.GroupID,
			Hostname:         req.Hostname,
			MachineName:      req.MachineName,
			DeviceName:       req.DeviceName,
			UserName:         req.UserName,
			OS:               req.OS,
			OSVersion:        req.OSVersion,
			Arch:             req.Arch,
			ClientVersion:    req.ClientVersion,
			OtaChannel:       "stable",
			CPU:              req.CPU,
			Memory:           req.Memory,
			MemoryTotalMB:    req.MemoryTotalMB,
			GPU:              req.GPU,
			Motherboard:      req.Motherboard,
			BIOS:             req.BIOS,
			SerialNumber:     req.SerialNumber,
			DisksJSON:        req.DisksJSON,
			MAC:              req.MAC,
			KmsStatus:        req.KmsStatus,
			LocalIP:          req.LocalIP,
			PublicIP:         pubIP,
			IPLocation:       ipLoc,
			Status:           1,
			LastOnlineAt:     &now,
			LastReportAt:     &now,
		}
		if err := s.db.Create(&dev).Error; err != nil {
			ServerError(c, "注册设备失败: "+err.Error())
			return
		}
		_ = s.db.Model(&model.EnrollmentToken{}).Where("id = ?", et.ID).Update("used_count", gorm.Expr("used_count + 1")).Error
	} else {
		// Idempotent re-enrollment updates hardware fields & rotates DeviceSecret
		dev.DeviceSecretHash = secretHash
		if dev.Status < 0 {
			dev.Status = 1
		}
		if req.Hostname != "" {
			dev.Hostname = req.Hostname
		}
		if req.MachineName != "" {
			dev.MachineName = req.MachineName
		}
		if req.UserName != "" {
			dev.UserName = req.UserName
		}
		if req.OS != "" {
			dev.OS = req.OS
		}
		if req.OSVersion != "" {
			dev.OSVersion = req.OSVersion
		}
		if req.Arch != "" {
			dev.Arch = req.Arch
		}
		if req.ClientVersion != "" {
			dev.ClientVersion = req.ClientVersion
		}
		if req.CPU != "" {
			dev.CPU = req.CPU
		}
		if req.Memory != "" {
			dev.Memory = req.Memory
		}
		if req.MemoryTotalMB > 0 {
			dev.MemoryTotalMB = req.MemoryTotalMB
		}
		if req.GPU != "" {
			dev.GPU = req.GPU
		}
		if req.Motherboard != "" {
			dev.Motherboard = req.Motherboard
		}
		if req.BIOS != "" {
			dev.BIOS = req.BIOS
		}
		if req.SerialNumber != "" {
			dev.SerialNumber = req.SerialNumber
		}
		if req.DisksJSON != "" {
			dev.DisksJSON = req.DisksJSON
		}
		if req.MAC != "" {
			dev.MAC = req.MAC
		}
		if req.KmsStatus != "" {
			dev.KmsStatus = req.KmsStatus
		}
		if req.LocalIP != "" {
			dev.LocalIP = req.LocalIP
		}
		if pubIP != "" {
			dev.PublicIP = pubIP
		}
		if ipLoc != "" {
			dev.IPLocation = ipLoc
		}
		dev.LastOnlineAt = &now
		dev.LastReportAt = &now
		if err := s.db.Save(&dev).Error; err != nil {
			ServerError(c, "更新设备注册信息失败: "+err.Error())
			return
		}
	}

	var grp model.DeviceGroup
	_ = s.db.First(&grp, dev.GroupID).Error

	OK(c, gin.H{
		"id":             dev.ID,
		"deviceId":       strconv.FormatUint(uint64(dev.ID), 10),
		"hardwareUuid":   dev.HardwareUUID,
		"deviceSecret":   plainSecret,
		"groupId":        dev.GroupID,
		"groupName":      grp.Name,
		"assetCode":      dev.McmsAssetCode,
		"agentBrandName": s.getAgentBrandName(),
		"reEnrolled":     !isNew,
		"serverTime":     now,
	})
}

// GET /api/v1/agent/tunnel — Authenticates X-Device-ID + X-Device-Secret + X-Client-Version
// and upgrades to a Smux v2 reverse tunnel over WebSocket.
func (s *Server) handleAgentTunnel(c *gin.Context) {
	dev, err := s.authenticateAgentDevice(c.GetHeader("X-Device-ID"), c.GetHeader("X-Device-Secret"))
	if err != nil {
		Unauthorized(c, err.Error())
		return
	}
	clientVer := strings.TrimSpace(c.GetHeader("X-Client-Version"))

	ws, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	_ = s.hub.ServeWebSocket(ws, dev.ID, dev.HardwareUUID, clientVer)
}

func (s *Server) processAgentHeartbeat(dev *model.Device, raw json.RawMessage, remoteAddr string) (any, error) {
	var hb struct {
		Hostname      string  `json:"hostname"`
		MachineName   string  `json:"machineName"`
		UserName      string  `json:"userName"`
		OS            string  `json:"os"`
		OSVersion     string  `json:"osVersion"`
		Arch          string  `json:"arch"`
		ClientVersion string  `json:"clientVersion"`
		CPU           string  `json:"cpu"`
		Memory        string  `json:"memory"`
		MemoryTotalMB int64   `json:"memoryTotalMb"`
		GPU           string  `json:"gpu"`
		Motherboard   string  `json:"motherboard"`
		BIOS          string  `json:"bios"`
		SerialNumber  string  `json:"serialNumber"`
		DisksJSON     string  `json:"disksJson"`
		MAC           string  `json:"mac"`
		KmsStatus     string  `json:"kmsStatus"`
		LocalIP       string  `json:"localIp"`
		PublicIP      string  `json:"publicIp"`
		CPUPercent    float64 `json:"cpuPercent"`
		MemoryPercent float64 `json:"memoryPercent"`
		DiskCPercent  float64 `json:"diskCPercent"`
		DiskCFreeGB   float64 `json:"diskCFreeGb"`
		ActiveWindow  string  `json:"activeWindow"`
		MonitorCount  int     `json:"monitorCount"`
		LastBackup    string  `json:"lastBackup"`
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &hb)
	}

	now := time.Now().UTC()
	updates := map[string]any{
		"last_online_at": now,
		"last_report_at": now,
		"cpu_percent":    hb.CPUPercent,
		"memory_percent": hb.MemoryPercent,
		"disk_c_percent": hb.DiskCPercent,
		"disk_c_free_gb": hb.DiskCFreeGB,
	}

	// Detect hardware change alert (CPU / Motherboard / SerialNumber mutated)
	hwChanged := (dev.CPU != "" && hb.CPU != "" && dev.CPU != hb.CPU) ||
		(dev.Motherboard != "" && hb.Motherboard != "" && dev.Motherboard != hb.Motherboard) ||
		(dev.SerialNumber != "" && hb.SerialNumber != "" && dev.SerialNumber != hb.SerialNumber)
	if hwChanged {
		updates["hardware_alert"] = true
		updates["hardware_changed_at"] = now
	}

	if hb.Hostname != "" {
		updates["hostname"] = hb.Hostname
	}
	if hb.MachineName != "" {
		updates["machine_name"] = hb.MachineName
	}
	if hb.UserName != "" {
		updates["user_name"] = hb.UserName
	}
	if hb.OS != "" {
		updates["os"] = hb.OS
	}
	if hb.OSVersion != "" {
		updates["os_version"] = hb.OSVersion
	}
	if hb.Arch != "" {
		updates["arch"] = hb.Arch
	}
	if hb.ClientVersion != "" {
		updates["client_version"] = hb.ClientVersion
		dev.ClientVersion = hb.ClientVersion
	}
	if hb.CPU != "" {
		updates["cpu"] = hb.CPU
	}
	if hb.Memory != "" {
		updates["memory"] = hb.Memory
	}
	if hb.MemoryTotalMB > 0 {
		updates["memory_total_mb"] = hb.MemoryTotalMB
	}
	if hb.GPU != "" {
		updates["gpu"] = hb.GPU
	}
	if hb.Motherboard != "" {
		updates["motherboard"] = hb.Motherboard
	}
	if hb.BIOS != "" {
		updates["bios"] = hb.BIOS
	}
	if hb.SerialNumber != "" {
		updates["serial_number"] = hb.SerialNumber
	}
	if hb.DisksJSON != "" {
		updates["disks_json"] = hb.DisksJSON
	}
	if hb.MAC != "" {
		updates["mac"] = hb.MAC
	}
	if hb.KmsStatus != "" {
		updates["kms_status"] = hb.KmsStatus
	}
	if hb.LocalIP != "" {
		updates["local_ip"] = hb.LocalIP
	}
	if hb.ActiveWindow != "" {
		updates["active_window"] = hb.ActiveWindow
	}
	if hb.MonitorCount > 0 {
		updates["monitor_count"] = hb.MonitorCount
	}
	if hb.LastBackup != "" {
		updates["last_backup"] = hb.LastBackup
	}

	pubIP, changed := netiputil.SelectPreferredPublicIP(dev.PublicIP, hb.PublicIP)
	if pubIP == "" && remoteAddr != "" {
		host := remoteAddr
		if idx := strings.LastIndex(host, ":"); idx > 0 && !strings.Contains(host[idx:], "]") {
			host = host[:idx]
		}
		pubIP, changed = netiputil.SelectPreferredPublicIP(dev.PublicIP, host)
	}
	if pubIP != "" {
		updates["public_ip"] = pubIP
		if changed || dev.IPLocation == "" {
			updates["ip_location"] = s.geo.Lookup(pubIP)
		}
	} else if hb.LocalIP != "" && dev.IPLocation == "" {
		updates["ip_location"] = s.geo.Lookup(hb.LocalIP)
	}

	_ = s.db.Model(&model.Device{}).Where("id = ?", dev.ID).Updates(updates).Error

	// Evaluate automatic OTA upgrade policy
	s.otaSvc.EnsureAutoUpgradeForDevice(dev, s.cfg.Server.ExternalURL)

	// Return current group policy, MCMS asset info & customized client brand name in heartbeat ack
	pol := s.resolveDevicePolicy(dev.GroupID)
	return gin.H{
		"serverTime":     now,
		"mcmsAssetCode":  dev.McmsAssetCode,
		"custodianName":  dev.McmsCustodianName,
		"agentBrandName": s.getAgentBrandName(),
		"policy":         pol,
	}, nil
}

func (s *Server) processCommandResult(dev *model.Device, raw json.RawMessage) (any, error) {
	var res struct {
		CommandID string `json:"commandId"`
		Status    string `json:"status"`
		OK        *bool  `json:"ok"`
		Result    string `json:"result"`
		Output    string `json:"output"`
		Error     string `json:"error"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	status := strings.ToLower(strings.TrimSpace(res.Status))
	if status == "" {
		if res.OK != nil && !*res.OK {
			status = "failed"
		} else if res.Error != "" {
			status = "failed"
		} else {
			status = "success"
		}
	}
	output := res.Result
	if output == "" {
		output = res.Output
	}
	now := time.Now().UTC()
	if res.CommandID != "" {
		_ = s.db.Model(&model.DeviceCommand{}).
			Where("device_id = ? AND command_id = ?", dev.ID, res.CommandID).
			Updates(map[string]any{
				"status":      status,
				"result":      output,
				"error_msg":   res.Error,
				"executed_at": now,
			}).Error
	}
	return gin.H{"recorded": true}, nil
}

func (s *Server) processAuditShotJSON(dev *model.Device, raw json.RawMessage) (any, error) {
	var req struct {
		Trigger     string `json:"trigger"`
		WindowTitle string `json:"windowTitle"`
		ProcessName string `json:"processName"`
		Data        string `json:"data"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	b64 := strings.TrimSpace(req.Data)
	if idx := strings.Index(b64, ","); idx > 0 && strings.HasPrefix(b64, "data:") {
		b64 = b64[idx+1:]
	}
	imgBytes, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(imgBytes) == 0 {
		return nil, errors.New("invalid audit screenshot base64 payload")
	}
	shot, err := s.saveAuditShot(dev, req.Trigger, req.WindowTitle, req.ProcessName, imgBytes)
	if err != nil {
		return nil, err
	}
	return gin.H{"id": shot.ID}, nil
}

func (s *Server) saveAuditShot(dev *model.Device, trigger, windowTitle, processName string, imgBytes []byte) (*model.AuditShot, error) {
	auditDir := filepath.Join(s.cfg.Server.DataDir, "audit", fmt.Sprintf("dev_%d", dev.ID))
	if err := os.MkdirAll(auditDir, 0o755); err != nil {
		return nil, err
	}
	fileName := fmt.Sprintf("shot_%d.jpg", time.Now().UnixNano())
	fullPath := filepath.Join(auditDir, fileName)
	if err := os.WriteFile(fullPath, imgBytes, 0o644); err != nil {
		return nil, err
	}
	if trigger == "" {
		trigger = "interval"
	}
	shot := &model.AuditShot{
		DeviceID:    dev.ID,
		GroupID:     dev.GroupID,
		MachineName: dev.MachineName,
		DeviceName:  dev.DeviceName,
		Trigger:     trigger,
		WindowTitle: windowTitle,
		ProcessName: processName,
		FilePath:    fullPath,
		FileSize:    int64(len(imgBytes)),
		CreatedAt:   time.Now().UTC(),
	}
	if err := s.db.Create(shot).Error; err != nil {
		_ = os.Remove(fullPath)
		return nil, err
	}
	return shot, nil
}

func (s *Server) resolveDevicePolicy(groupID uint) *model.Policy {
	var grp model.DeviceGroup
	if err := s.db.First(&grp, groupID).Error; err == nil && grp.PolicyID > 0 {
		var pol model.Policy
		if err := s.db.First(&pol, grp.PolicyID).Error; err == nil {
			return &pol
		}
	}
	var def model.Policy
	if err := s.db.Order("id ASC").First(&def).Error; err == nil {
		return &def
	}
	return nil
}

func (s *Server) handleAgentHeartbeatHTTP(c *gin.Context) {
	dev := getAgentDevice(c)
	body, _ := io.ReadAll(io.LimitReader(c.Request.Body, 1*1024*1024))
	ack, err := s.processAgentHeartbeat(dev, body, c.ClientIP())
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, ack)
}

func (s *Server) handleAgentGetPolicy(c *gin.Context) {
	dev := getAgentDevice(c)
	OK(c, s.resolveDevicePolicy(dev.GroupID))
}

func (s *Server) handleAgentAuditScreenshot(c *gin.Context) {
	dev := getAgentDevice(c)
	var imgBytes []byte
	var trigger, windowTitle, processName string

	if strings.HasPrefix(c.ContentType(), "multipart/") {
		trigger = c.PostForm("trigger")
		windowTitle = c.PostForm("windowTitle")
		processName = c.PostForm("processName")
		fh, err := c.FormFile("file")
		if err != nil {
			BadRequest(c, "缺少截屏文件 file")
			return
		}
		f, err := fh.Open()
		if err != nil {
			ServerError(c, "读取上传文件失败")
			return
		}
		imgBytes, _ = io.ReadAll(io.LimitReader(f, 10*1024*1024))
		_ = f.Close()
	} else {
		raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 15*1024*1024))
		res, err := s.processAuditShotJSON(dev, raw)
		if err != nil {
			BadRequest(c, err.Error())
			return
		}
		OK(c, res)
		return
	}

	shot, err := s.saveAuditShot(dev, trigger, windowTitle, processName, imgBytes)
	if err != nil {
		ServerError(c, "保存审计截屏失败: "+err.Error())
		return
	}
	OK(c, gin.H{"id": shot.ID})
}

func (s *Server) handleAgentCommandResultHTTP(c *gin.Context) {
	dev := getAgentDevice(c)
	raw, _ := io.ReadAll(io.LimitReader(c.Request.Body, 4*1024*1024))
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m == nil {
		m = map[string]any{}
	}
	if _, ok := m["commandId"]; !ok {
		m["commandId"] = c.Param("id")
	}
	patched, _ := json.Marshal(m)
	res, err := s.processCommandResult(dev, patched)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, res)
}

func (s *Server) handleAgentOtaStatusHTTP(c *gin.Context) {
	dev := getAgentDevice(c)
	var rep ota.OtaStatusReport
	if err := c.ShouldBindJSON(&rep); err != nil {
		BadRequest(c, "无效的状态上报格式")
		return
	}
	task, tripped, err := s.otaSvc.ReportTaskStatus(dev.ID, rep)
	if err != nil {
		NotFound(c, "未找到对应的 OTA 任务")
		return
	}
	OK(c, gin.H{"task": task, "circuitBreakerTripped": tripped})
}

func (s *Server) handleAgentLatestRelease(c *gin.Context) {
	channel := strings.TrimSpace(c.DefaultQuery("channel", "stable"))
	arch := strings.TrimSpace(c.DefaultQuery("arch", "amd64"))
	rel, err := s.otaSvc.PickActiveRelease(channel, arch)
	if err != nil {
		NotFound(c, "暂无可用的客户端发布版本")
		return
	}
	baseURL := externalBaseURL(c, s.cfg.Server.ExternalURL)
	OK(c, gin.H{
		"id":           rel.ID,
		"version":      rel.Version,
		"versionCode":  rel.VersionCode,
		"channel":      rel.Channel,
		"arch":         rel.Arch,
		"fileName":     rel.FileName,
		"fileSize":     rel.FileSize,
		"sha256":       rel.Sha256,
		"signature":    rel.Signature,
		"releaseNotes": rel.ReleaseNotes,
		"downloadUrl":  fmt.Sprintf("%s/api/v1/agent/releases/%d/download", baseURL, rel.ID),
	})
}

func (s *Server) handleAgentDownloadLatest(c *gin.Context) {
	channel := strings.TrimSpace(c.DefaultQuery("channel", "stable"))
	arch := strings.TrimSpace(c.DefaultQuery("arch", "amd64"))
	rel, err := s.otaSvc.PickActiveRelease(channel, arch)
	if err != nil {
		NotFound(c, "暂无可下载的客户端版本")
		return
	}
	s.serveReleaseFile(c, rel)
}

func (s *Server) handleAgentDownloadRelease(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的版本 ID")
		return
	}
	var rel model.AgentRelease
	if err := s.db.First(&rel, id).Error; err != nil {
		NotFound(c, "版本不存在")
		return
	}
	s.serveReleaseFile(c, &rel)
}

func (s *Server) serveReleaseFile(c *gin.Context, rel *model.AgentRelease) {
	if _, err := os.Stat(rel.FilePath); err != nil {
		NotFound(c, "版本文件不存在于磁盘")
		return
	}
	c.Header("X-SHA256", rel.Sha256)
	if rel.Signature != "" {
		c.Header("X-Ed25519-Signature", rel.Signature)
	}
	c.FileAttachment(rel.FilePath, rel.FileName)
}

// GET /api/v1/provision/install.ps1?token=...&arch=amd64
func (s *Server) handleProvisionInstallPS1(c *gin.Context) {
	tokenStr := strings.TrimSpace(c.Query("token"))
	if tokenStr == "" {
		c.String(http.StatusBadRequest, "# 错误：缺少注册口令参数 token\nexit 1\n")
		return
	}
	var et model.EnrollmentToken
	if err := s.db.Where("token = ? AND enabled = ?", tokenStr, true).First(&et).Error; err != nil {
		c.String(http.StatusNotFound, "# 错误：注册口令不存在或已停用\nexit 1\n")
		return
	}
	if et.ExpiresAt != nil && time.Now().UTC().After(*et.ExpiresAt) {
		c.String(http.StatusForbidden, "# 错误：注册口令已过期\nexit 1\n")
		return
	}

	arch := strings.TrimSpace(c.DefaultQuery("arch", "amd64"))
	activeRel, _ := s.otaSvc.PickActiveRelease("stable", arch)
	baseURL := externalBaseURL(c, s.cfg.Server.ExternalURL)
	script := ota.GenerateInstallPS1WithBrand(baseURL, et.Token, arch, s.getAgentBrandName(), activeRel)

	// Emit UTF-8 with BOM so Windows PowerShell 5.1 renders Chinese output cleanly without mojibake.
	bom := []byte{0xEF, 0xBB, 0xBF}
	c.Header("Content-Disposition", `inline; filename="install.ps1"`)
	c.Data(http.StatusOK, "text/plain; charset=utf-8", append(bom, []byte(script)...))
}

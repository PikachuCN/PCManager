package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/remote"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
)

func (s *Server) handleDashboardOverview(c *gin.Context) {
	ua := getUserAccess(c)
	scope := ua.Scope

	var devices []model.Device
	auth.ApplyGroupScope(s.db.Where("status >= 0"), scope, "group_id").Find(&devices)

	onlineCount := 0
	mcmsBoundCount := 0
	highLoadCount := 0
	versionDist := make(map[string]int)
	todayStart := time.Now().UTC().Truncate(24 * time.Hour)
	activeToday := 0

	type loadItem struct {
		ID            uint    `json:"id"`
		MachineName   string  `json:"machineName"`
		McmsAssetCode string  `json:"mcmsAssetCode"`
		CPUPercent    float64 `json:"cpuPercent"`
		MemoryPercent float64 `json:"memoryPercent"`
		DiskCPercent  float64 `json:"diskCPercent"`
		Online        bool    `json:"online"`
	}
	alerts := make([]loadItem, 0)

	for _, d := range devices {
		on := s.hub.IsDeviceOnline(d.ID)
		if on {
			onlineCount++
		}
		if d.McmsAssetCode != "" {
			mcmsBoundCount++
		}
		if d.LastOnlineAt != nil && !d.LastOnlineAt.Before(todayStart) {
			activeToday++
		}
		v := d.ClientVersion
		if v == "" {
			v = "unknown"
		}
		versionDist[v]++

		if d.CPUPercent >= 85 || d.MemoryPercent >= 85 || d.DiskCPercent >= 90 {
			highLoadCount++
			alerts = append(alerts, loadItem{
				ID:            d.ID,
				MachineName:   d.MachineName,
				McmsAssetCode: d.McmsAssetCode,
				CPUPercent:    d.CPUPercent,
				MemoryPercent: d.MemoryPercent,
				DiskCPercent:  d.DiskCPercent,
				Online:        on,
			})
		}
	}

	var wxAccountCount int64
	auth.ApplyGroupScope(s.db.Model(&model.WxAccount{}), scope, "group_id").Count(&wxAccountCount)

	var wxContactCount, wxOverlapCount int64
	wxAccIDs, unrestricted := auth.AllowedWxAccountIDs(s.db, scope)
	if unrestricted {
		s.db.Model(&model.WxContact{}).Count(&wxContactCount)
		s.db.Model(&model.WxContact{}).Where("sales_count > 1").Count(&wxOverlapCount)
	} else if len(wxAccIDs) > 0 {
		var cIDs []string
		s.db.Model(&model.WxFriendship{}).Where("account_wx_id IN ? AND is_deleted = ?", wxAccIDs, false).Distinct("contact_wx_id").Pluck("contact_wx_id", &cIDs)
		if len(cIDs) > 0 {
			s.db.Model(&model.WxContact{}).Where("wx_id IN ?", cIDs).Count(&wxContactCount)
			s.db.Model(&model.WxContact{}).Where("wx_id IN ? AND sales_count > 1", cIDs).Count(&wxOverlapCount)
		}
	}

	var recentLogs []model.AuditLog
	s.db.Order("id DESC").Limit(10).Find(&recentLogs)

	versions := make([]gin.H, 0, len(versionDist))
	for k, v := range versionDist {
		versions = append(versions, gin.H{"version": k, "count": v})
	}

	trend7d := make([]gin.H, 0, 7)
	for i := 6; i >= 0; i-- {
		dayStart := todayStart.AddDate(0, 0, -i)
		dayEnd := dayStart.AddDate(0, 0, 1)
		var shotCnt int64
		auth.ApplyGroupScope(s.db.Model(&model.AuditShot{}), scope, "group_id").
			Where("created_at >= ? AND created_at < ?", dayStart, dayEnd).Count(&shotCnt)
		onCnt := 0
		if i == 0 {
			onCnt = onlineCount
		} else {
			for _, d := range devices {
				if d.LastOnlineAt != nil && !d.LastOnlineAt.Before(dayStart) && d.LastOnlineAt.Before(dayEnd) {
					onCnt++
				}
			}
		}
		trend7d = append(trend7d, gin.H{
			"date":          dayStart.Format("01-02"),
			"onlineDevices": onCnt,
			"auditShots":    shotCnt,
		})
	}

	OK(c, gin.H{
		"totalDevices":   len(devices),
		"onlineDevices":  onlineCount,
		"offlineDevices": len(devices) - onlineCount,
		"activeToday":    activeToday,
		"mcmsBoundCount": mcmsBoundCount,
		"highLoadCount":  highLoadCount,
		"wxAccountCount": wxAccountCount,
		"wxContactCount": wxContactCount,
		"wxOverlapCount": wxOverlapCount,
		"activeStreams":  s.hub.TotalActiveStreams(),
		"versionDist":    versions,
		"highLoadAlerts": alerts,
		"recentEvents":   recentLogs,
		"trend7d":        trend7d,
	})
}

func (s *Server) buildGroupNameMap() map[uint]string {
	var groups []model.DeviceGroup
	s.db.Find(&groups)
	m := make(map[uint]string, len(groups))
	for _, g := range groups {
		m[g.ID] = g.Name
	}
	return m
}

func (s *Server) buildWxCountByDevice() map[uint]int {
	var rows []struct {
		DeviceID uint
		Cnt      int
	}
	s.db.Model(&model.WxAccount{}).Select("device_id, COUNT(*) as cnt").Group("device_id").Scan(&rows)
	m := make(map[uint]int, len(rows))
	for _, r := range rows {
		m[r.DeviceID] = r.Cnt
	}
	return m
}

// GET /api/v1/devices — Paginated device list enforced by RBAC DataScope.
func (s *Server) handleListDevices(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)

	q := auth.ApplyGroupScope(s.db.Model(&model.Device{}).Where("status >= 0"), ua.Scope, "group_id")

	if gidStr := strings.TrimSpace(c.Query("groupId")); gidStr != "" {
		if gid, err := strconv.ParseUint(gidStr, 10, 64); err == nil && gid > 0 {
			if !ua.Scope.CanAccessGroup(uint(gid)) {
				OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
				return
			}
			q = q.Where("group_id = ?", uint(gid))
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("hostname LIKE ? OR machine_name LIKE ? OR device_name LIKE ? OR user_name LIKE ? OR mcms_asset_code LIKE ? OR local_ip LIKE ? OR serial_number LIKE ? OR hardware_uuid LIKE ?",
			like, like, like, like, like, like, like, like)
	}
	if ch := strings.TrimSpace(c.Query("otaChannel")); ch != "" {
		q = q.Where("ota_channel = ?", ch)
	}
	if ver := strings.TrimSpace(c.Query("clientVersion")); ver != "" {
		q = q.Where("client_version = ?", ver)
	}
	if onlineFilter := strings.TrimSpace(c.Query("online")); onlineFilter != "" {
		onlineIDs := s.hub.OnlineDeviceIDs()
		if onlineFilter == "true" || onlineFilter == "1" {
			if len(onlineIDs) == 0 {
				OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
				return
			}
			q = q.Where("id IN ?", onlineIDs)
		} else if onlineFilter == "false" || onlineFilter == "0" {
			if len(onlineIDs) > 0 {
				q = q.Where("id NOT IN ?", onlineIDs)
			}
		}
	}

	var total int64
	q.Count(&total)

	var devices []model.Device
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&devices)

	grpMap := s.buildGroupNameMap()
	wxMap := s.buildWxCountByDevice()
	items := make([]gin.H, 0, len(devices))
	for _, d := range devices {
		meta, hasSnap := s.snapshots.GetMeta(d.ID)
		var snapAt *time.Time
		if hasSnap {
			t := meta.UpdatedAt
			snapAt = &t
		}
		items = append(items, gin.H{
			"id":                d.ID,
			"hardwareUuid":      d.HardwareUUID,
			"groupId":           d.GroupID,
			"groupName":         grpMap[d.GroupID],
			"hostname":          d.Hostname,
			"machineName":       d.MachineName,
			"deviceName":        d.DeviceName,
			"userName":          d.UserName,
			"os":                d.OS,
			"osVersion":         d.OSVersion,
			"arch":              d.Arch,
			"clientVersion":     d.ClientVersion,
			"otaChannel":        d.OtaChannel,
			"cpu":               d.CPU,
			"memory":            d.Memory,
			"serialNumber":      d.SerialNumber,
			"kmsStatus":         d.KmsStatus,
			"hardwareAlert":     d.HardwareAlert,
			"localIp":           d.LocalIP,
			"publicIp":          d.PublicIP,
			"ipLocation":        d.IPLocation,
			"cpuPercent":        d.CPUPercent,
			"memoryPercent":     d.MemoryPercent,
			"diskCPercent":      d.DiskCPercent,
			"diskCFreeGb":       d.DiskCFreeGB,
			"activeWindow":      d.ActiveWindow,
			"monitorCount":      d.MonitorCount,
			"mcmsAssetId":       d.McmsAssetID,
			"mcmsAssetCode":     d.McmsAssetCode,
			"mcmsCustodianName": d.McmsCustodianName,
			"mcmsLocation":      d.McmsLocation,
			"mcmsAssetStatus":   d.McmsAssetStatus,
			"status":            d.Status,
			"tags":              d.Tags,
			"remark":            d.Remark,
			"online":            s.hub.IsDeviceOnline(d.ID),
			"hasSnapshot":       hasSnap,
			"snapshotUpdatedAt": snapAt,
			"wxAccountCount":    wxMap[d.ID],
			"lastOnlineAt":      d.LastOnlineAt,
			"lastReportAt":      d.LastReportAt,
			"createdAt":         d.CreatedAt,
		})
	}

	OK(c, PageData{
		Items:    items,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	})
}

// GET /api/v1/devices/wall — Returns all authorized devices for the 16:10 simulated PC Device Wall.
func (s *Server) handleDevicesWall(c *gin.Context) {
	ua := getUserAccess(c)
	q := auth.ApplyGroupScope(s.db.Model(&model.Device{}).Where("status >= 0"), ua.Scope, "group_id")

	if gidStr := strings.TrimSpace(c.Query("groupId")); gidStr != "" {
		if gid, err := strconv.ParseUint(gidStr, 10, 64); err == nil && gid > 0 {
			if !ua.Scope.CanAccessGroup(uint(gid)) {
				OK(c, gin.H{"items": []any{}, "total": 0, "onlineCount": 0})
				return
			}
			q = q.Where("group_id = ?", uint(gid))
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("hostname LIKE ? OR machine_name LIKE ? OR device_name LIKE ? OR user_name LIKE ? OR mcms_asset_code LIKE ? OR mcms_custodian_name LIKE ? OR local_ip LIKE ?",
			like, like, like, like, like, like, like)
	}

	var devices []model.Device
	q.Order("id ASC").Find(&devices)

	onlineFilter := strings.TrimSpace(c.Query("online"))
	grpMap := s.buildGroupNameMap()
	wxMap := s.buildWxCountByDevice()

	items := make([]gin.H, 0, len(devices))
	onlineCount := 0
	for _, d := range devices {
		on := s.hub.IsDeviceOnline(d.ID)
		if onlineFilter == "true" && !on {
			continue
		}
		if onlineFilter == "false" && on {
			continue
		}
		if on {
			onlineCount++
		}
		meta, hasSnap := s.snapshots.GetMeta(d.ID)
		var snapAt *time.Time
		if hasSnap {
			t := meta.UpdatedAt
			snapAt = &t
		}
		items = append(items, gin.H{
			"id":                d.ID,
			"hardwareUuid":      d.HardwareUUID,
			"groupId":           d.GroupID,
			"groupName":         grpMap[d.GroupID],
			"hostname":          d.Hostname,
			"machineName":       d.MachineName,
			"deviceName":        d.DeviceName,
			"userName":          d.UserName,
			"os":                d.OS,
			"osVersion":         d.OSVersion,
			"clientVersion":     d.ClientVersion,
			"localIp":           d.LocalIP,
			"publicIp":          d.PublicIP,
			"ipLocation":        d.IPLocation,
			"cpuPercent":        d.CPUPercent,
			"memoryPercent":     d.MemoryPercent,
			"diskCPercent":      d.DiskCPercent,
			"diskCFreeGb":       d.DiskCFreeGB,
			"activeWindow":      d.ActiveWindow,
			"monitorCount":      d.MonitorCount,
			"mcmsAssetCode":     d.McmsAssetCode,
			"mcmsCustodianName": d.McmsCustodianName,
			"mcmsLocation":      d.McmsLocation,
			"mcmsAssetStatus":   d.McmsAssetStatus,
			"online":            on,
			"hasSnapshot":       hasSnap,
			"snapshotUpdatedAt": snapAt,
			"wxAccountCount":    wxMap[d.ID],
			"lastOnlineAt":      d.LastOnlineAt,
		})
	}

	OK(c, gin.H{
		"items":       items,
		"total":       len(items),
		"onlineCount": onlineCount,
	})
}

// POST /api/v1/devices/wall/capture — Concurrently captures live desktop thumbnails over Smux tunnels.
func (s *Server) handleCaptureWallSnapshots(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		DeviceIDs []uint `json:"deviceIds"`
		GroupID   uint   `json:"groupId"`
		Quality   int    `json:"quality"`
		Width     int    `json:"width"`
		Force     bool   `json:"force"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Quality < 20 || req.Quality > 95 {
		req.Quality = 65
	}
	if req.Width <= 0 {
		req.Width = 640
	}

	q := auth.ApplyGroupScope(s.db.Model(&model.Device{}).Where("status >= 0"), ua.Scope, "group_id")
	if len(req.DeviceIDs) > 0 {
		q = q.Where("id IN ?", req.DeviceIDs)
	}
	if req.GroupID > 0 {
		if !ua.Scope.CanAccessGroup(req.GroupID) {
			Forbidden(c, "无权操作该设备分组")
			return
		}
		q = q.Where("group_id = ?", req.GroupID)
	}

	var devices []model.Device
	q.Find(&devices)

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		requested int
		captured  int
		failed    int
		skipped   int
	)
	sem := make(chan struct{}, 16)

	for _, d := range devices {
		dev := d
		if !s.hub.IsDeviceOnline(dev.ID) {
			skipped++
			continue
		}
		if !req.Force && !s.snapshots.AllowCapture(dev.ID, 3*time.Second) {
			skipped++
			continue
		}
		requested++
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			ctx, cancel := context.WithTimeout(c.Request.Context(), 6*time.Second)
			defer cancel()
			resp, err := s.hub.SendRequest(ctx, dev.ID, "", tunnel.ActionCaptureSnapshot, map[string]any{
				"quality": req.Quality,
				"width":   req.Width,
			})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed++
				return
			}
			if resp != nil && len(resp.Payload) > 0 {
				if err := s.snapshots.HandleSnapshotPayload(dev.ID, resp.Payload); err != nil {
					failed++
					return
				}
			}
			captured++
		}()
	}
	wg.Wait()

	OK(c, gin.H{
		"requested": requested,
		"captured":  captured,
		"failed":    failed,
		"skipped":   skipped,
	})
}

func (s *Server) handleCaptureDeviceSnapshot(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权访问该设备")
		return
	}
	if !s.hub.IsDeviceOnline(dev.ID) {
		BadRequest(c, "设备当前离线，无法抓拍快照")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	resp, err := s.hub.SendRequest(ctx, dev.ID, "", tunnel.ActionCaptureSnapshot, map[string]any{
		"quality": 70,
		"width":   800,
	})
	if err != nil {
		ServerError(c, "抓拍失败: "+err.Error())
		return
	}
	if resp != nil && len(resp.Payload) > 0 {
		if err := s.snapshots.HandleSnapshotPayload(dev.ID, resp.Payload); err != nil {
			ServerError(c, "保存快照失败: "+err.Error())
			return
		}
	}
	meta, _ := s.snapshots.GetMeta(dev.ID)
	OK(c, meta)
}

func (s *Server) handleGetDeviceSnapshot(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	if _, allowed := auth.CanAccessDevice(s.db, ua.Scope, id); !allowed {
		Forbidden(c, "无权访问该设备")
		return
	}
	raw, meta, err := s.snapshots.Read(id)
	if err != nil {
		NotFound(c, "暂无设备快照")
		return
	}
	if meta.ETag != "" && c.GetHeader("If-None-Match") == meta.ETag {
		c.Status(http.StatusNotModified)
		return
	}
	if meta.ETag != "" {
		c.Header("ETag", meta.ETag)
	}
	c.Header("Cache-Control", "no-cache")
	ct := meta.ContentType
	if ct == "" {
		ct = "image/jpeg"
	}
	c.Data(http.StatusOK, ct, raw)
}

func (s *Server) handleGetDevice(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权访问该设备")
		return
	}
	var grp model.DeviceGroup
	_ = s.db.First(&grp, dev.GroupID).Error
	var wxAccounts []model.WxAccount
	s.db.Where("device_id = ?", dev.ID).Find(&wxAccounts)
	meta, hasSnap := s.snapshots.GetMeta(dev.ID)
	var snapAt *time.Time
	if hasSnap {
		t := meta.UpdatedAt
		snapAt = &t
	}
	OK(c, gin.H{
		"device":            dev,
		"groupName":         grp.Name,
		"online":            s.hub.IsDeviceOnline(dev.ID),
		"hasSnapshot":       hasSnap,
		"snapshotUpdatedAt": snapAt,
		"wxAccounts":        wxAccounts,
	})
}

func (s *Server) handleUpdateDevice(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权编辑该设备")
		return
	}
	var req struct {
		GroupID       *uint   `json:"groupId"`
		DeviceName    *string `json:"deviceName"`
		OtaChannel    *string `json:"otaChannel"`
		Tags          *string `json:"tags"`
		Remark        *string `json:"remark"`
		McmsAssetCode *string `json:"mcmsAssetCode"`
		HardwareAlert *bool   `json:"hardwareAlert"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的请求参数")
		return
	}
	updates := map[string]any{}
	if req.GroupID != nil && *req.GroupID > 0 {
		if !ua.Scope.CanAccessGroup(*req.GroupID) {
			Forbidden(c, "无权将设备移入目标分组")
			return
		}
		updates["group_id"] = *req.GroupID
	}
	if req.DeviceName != nil {
		updates["device_name"] = strings.TrimSpace(*req.DeviceName)
	}
	if req.OtaChannel != nil {
		ch := strings.ToLower(strings.TrimSpace(*req.OtaChannel))
		if ch == "stable" || ch == "beta" || ch == "manual" {
			updates["ota_channel"] = ch
		}
	}
	if req.Tags != nil {
		updates["tags"] = strings.TrimSpace(*req.Tags)
	}
	if req.Remark != nil {
		updates["remark"] = strings.TrimSpace(*req.Remark)
	}
	if req.McmsAssetCode != nil {
		updates["mcms_asset_code"] = strings.TrimSpace(*req.McmsAssetCode)
	}
	if req.HardwareAlert != nil {
		updates["hardware_alert"] = *req.HardwareAlert
	}
	if len(updates) > 0 {
		if err := s.db.Model(&model.Device{}).Where("id = ?", dev.ID).Updates(updates).Error; err != nil {
			ServerError(c, "更新设备失败")
			return
		}
	}
	_ = s.db.First(dev, dev.ID).Error
	OK(c, dev)
}

func (s *Server) handleDeleteDevice(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权删除该设备")
		return
	}
	if sess, online := s.hub.GetByDeviceID(dev.ID); online {
		_ = sess.Close()
	}
	s.snapshots.Delete(dev.ID)
	if strings.EqualFold(c.Query("permanent"), "true") {
		_ = s.db.Where("device_id = ?", dev.ID).Delete(&model.DeviceCommand{}).Error
		_ = s.db.Where("device_id = ?", dev.ID).Delete(&model.OtaTask{}).Error
		_ = s.db.Delete(&model.Device{}, dev.ID).Error
	} else {
		_ = s.db.Model(&model.Device{}).Where("id = ?", dev.ID).Update("status", -1).Error
	}
	OK(c, gin.H{"deleted": true})
}

// POST /api/v1/devices/:id/command — Dispatches an exec_command RPC over Smux tunnel.
func (s *Server) handleDeviceCommand(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权控制该设备")
		return
	}

	var req struct {
		Action  string `json:"action"`
		Type    string `json:"type"`
		Payload any    `json:"payload"`
		Wait    bool   `json:"wait"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的命令参数")
		return
	}
	action := strings.TrimSpace(req.Action)
	if action == "" {
		action = strings.TrimSpace(req.Type)
	}
	if action == "" {
		action = tunnel.ActionExecCommand
	}

	payloadJSON := ""
	if req.Payload != nil {
		if str, ok := req.Payload.(string); ok {
			payloadJSON = str
		} else if b, err := json.Marshal(req.Payload); err == nil {
			payloadJSON = string(b)
		}
	}

	cmdID := "cmd-" + auth.RandomHex(8)
	cmd := &model.DeviceCommand{
		CommandID: cmdID,
		DeviceID:  dev.ID,
		Action:    action,
		Payload:   payloadJSON,
		Status:    "pending",
		CreatedBy: ua.User.Username,
		CreatedAt: time.Now().UTC(),
	}
	if err := s.db.Create(cmd).Error; err != nil {
		ServerError(c, "记录命令失败")
		return
	}

	if !s.hub.IsDeviceOnline(dev.ID) {
		OK(c, gin.H{"command": cmd, "online": false, "dispatched": false})
		return
	}

	rpcAction := tunnel.ActionExecCommand
	if action == tunnel.ActionPushPolicy || action == tunnel.ActionWxSyncContacts || action == tunnel.ActionWxSyncMessages || action == tunnel.ActionCaptureSnapshot {
		rpcAction = action
	}
	rpcPayload := map[string]any{
		"commandId": cmdID,
		"action":    action,
		"payload":   req.Payload,
	}

	if req.Wait {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
		defer cancel()
		resp, err := s.hub.SendRequest(ctx, dev.ID, cmdID, rpcAction, rpcPayload)
		now := time.Now().UTC()
		if err != nil {
			_ = s.db.Model(cmd).Updates(map[string]any{"status": "failed", "error_msg": err.Error(), "executed_at": now}).Error
			cmd.Status = "failed"
			cmd.ErrorMsg = err.Error()
			OK(c, gin.H{"command": cmd, "online": true, "dispatched": true})
			return
		}
		resText := ""
		if resp != nil && len(resp.Payload) > 0 {
			resText = string(resp.Payload)
		}
		_ = s.db.Model(cmd).Updates(map[string]any{"status": "success", "result": resText, "executed_at": now}).Error
		cmd.Status = "success"
		cmd.Result = resText
		cmd.ExecutedAt = &now
		OK(c, gin.H{"command": cmd, "online": true, "dispatched": true})
		return
	}

	if err := s.hub.SendEvent(dev.ID, rpcAction, rpcPayload); err != nil {
		_ = s.db.Model(cmd).Update("status", "failed").Error
		cmd.Status = "failed"
		OK(c, gin.H{"command": cmd, "online": true, "dispatched": false, "error": err.Error()})
		return
	}
	_ = s.db.Model(cmd).Update("status", "dispatched").Error
	cmd.Status = "dispatched"
	OK(c, gin.H{"command": cmd, "online": true, "dispatched": true})
}

func (s *Server) handleBatchDeviceCommand(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		DeviceIDs []uint `json:"deviceIds"`
		GroupID   uint   `json:"groupId"`
		Action    string `json:"action" binding:"required"`
		Payload   any    `json:"payload"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的批量命令请求")
		return
	}

	q := auth.ApplyGroupScope(s.db.Model(&model.Device{}).Where("status >= 0"), ua.Scope, "group_id")
	if len(req.DeviceIDs) > 0 {
		q = q.Where("id IN ?", req.DeviceIDs)
	} else if req.GroupID > 0 {
		if !ua.Scope.CanAccessGroup(req.GroupID) {
			Forbidden(c, "无权操作目标分组")
			return
		}
		q = q.Where("group_id = ?", req.GroupID)
	} else {
		BadRequest(c, "请指定设备 ID 列表或分组 ID")
		return
	}

	var devices []model.Device
	q.Find(&devices)

	payloadJSON := ""
	if req.Payload != nil {
		if b, err := json.Marshal(req.Payload); err == nil {
			payloadJSON = string(b)
		}
	}

	dispatched := 0
	for _, dev := range devices {
		cmdID := "cmd-" + auth.RandomHex(8)
		cmd := &model.DeviceCommand{
			CommandID: cmdID,
			DeviceID:  dev.ID,
			Action:    req.Action,
			Payload:   payloadJSON,
			Status:    "pending",
			CreatedBy: ua.User.Username,
			CreatedAt: time.Now().UTC(),
		}
		_ = s.db.Create(cmd).Error
		if s.hub.IsDeviceOnline(dev.ID) {
			if err := s.hub.SendEvent(dev.ID, tunnel.ActionExecCommand, map[string]any{
				"commandId": cmdID,
				"action":    req.Action,
				"payload":   req.Payload,
			}); err == nil {
				_ = s.db.Model(cmd).Update("status", "dispatched").Error
				dispatched++
			}
		}
	}

	OK(c, gin.H{"total": len(devices), "dispatched": dispatched})
}

func (s *Server) handleListDeviceCommands(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	if _, allowed := auth.CanAccessDevice(s.db, ua.Scope, id); !allowed {
		Forbidden(c, "无权访问该设备")
		return
	}
	page, pageSize, offset := parsePagination(c)
	var total int64
	s.db.Model(&model.DeviceCommand{}).Where("device_id = ?", id).Count(&total)
	var list []model.DeviceCommand
	s.db.Where("device_id = ?", id).Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.DeviceCommand{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

// WS /api/v1/devices/:id/desktop/ws — On-demand real-time desktop viewing/control bridged to Smux 0x02 stream.
func (s *Server) handleDeviceDesktopWS(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的设备 ID")
		return
	}
	dev, allowed := auth.CanAccessDevice(s.db, ua.Scope, id)
	if !allowed {
		Forbidden(c, "无权远程连接该设备")
		return
	}

	canControl := ua.HasPerm("device:remote:control")
	mode := strings.ToLower(strings.TrimSpace(c.DefaultQuery("mode", "observe")))
	if mode == "control" && !canControl {
		Forbidden(c, "当前账号缺少键鼠控制权限 (device:remote:control)")
		return
	}

	if !s.hub.IsDeviceOnline(dev.ID) {
		BadRequest(c, "目标电脑当前离线")
		return
	}

	quality, _ := strconv.Atoi(c.DefaultQuery("quality", "70"))
	fps, _ := strconv.Atoi(c.DefaultQuery("fps", "12"))
	monitor, _ := strconv.Atoi(c.DefaultQuery("monitor", "0"))

	ws, err := wsUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	_ = s.desktopGW.Bridge(c.Request.Context(), ws, remote.DesktopSessionOptions{
		DeviceID:   dev.ID,
		Mode:       mode,
		CanControl: canControl,
		Quality:    quality,
		FPS:        fps,
		Monitor:    monitor,
		Operator:   ua.User.Username,
	})
}

// ---- Device Groups ----

func (s *Server) handleListDeviceGroups(c *gin.Context) {
	ua := getUserAccess(c)
	q := s.db.Model(&model.DeviceGroup{})
	if !ua.Scope.All {
		if len(ua.Scope.AllowedGroupIDs) == 0 {
			OK(c, []any{})
			return
		}
		q = q.Where("id IN ?", ua.Scope.AllowedGroupIDs)
	}
	var groups []model.DeviceGroup
	q.Order("sort_order ASC, id ASC").Find(&groups)

	var allDevs []model.Device
	s.db.Select("id, group_id").Where("status >= 0").Find(&allDevs)
	cntMap := make(map[uint]int64)
	onlineMap := make(map[uint]int64)
	for _, d := range allDevs {
		cntMap[d.GroupID]++
		if s.hub.IsDeviceOnline(d.ID) {
			onlineMap[d.GroupID]++
		}
	}
	var policies []model.Policy
	s.db.Select("id, name").Find(&policies)
	polMap := make(map[uint]string, len(policies))
	for _, p := range policies {
		polMap[p.ID] = p.Name
	}

	out := make([]gin.H, 0, len(groups))
	for _, g := range groups {
		out = append(out, gin.H{
			"id":          g.ID,
			"code":        g.Code,
			"name":        g.Name,
			"description": g.Description,
			"color":       g.Color,
			"policyId":    g.PolicyID,
			"policyName":  polMap[g.PolicyID],
			"sortOrder":   g.SortOrder,
			"deviceCount": cntMap[g.ID],
			"onlineCount": onlineMap[g.ID],
			"createdAt":   g.CreatedAt,
		})
	}
	OK(c, out)
}

func (s *Server) handleGetDeviceGroup(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的分组 ID")
		return
	}
	if !ua.Scope.CanAccessGroup(id) {
		Forbidden(c, "无权查看该分组")
		return
	}
	var grp model.DeviceGroup
	if err := s.db.First(&grp, id).Error; err != nil {
		NotFound(c, "分组不存在")
		return
	}
	OK(c, grp)
}

func (s *Server) handleCreateDeviceGroup(c *gin.Context) {
	var req struct {
		Code        string `json:"code"`
		Name        string `json:"name" binding:"required"`
		Description string `json:"description"`
		Color       string `json:"color"`
		PolicyID    uint   `json:"policyId"`
		SortOrder   int    `json:"sortOrder"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供分组名称")
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		code = "grp-" + auth.RandomHex(4)
	}
	color := strings.TrimSpace(req.Color)
	if color == "" {
		color = "#1677ff"
	}
	grp := &model.DeviceGroup{
		Code:        code,
		Name:        strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description),
		Color:       color,
		PolicyID:    req.PolicyID,
		SortOrder:   req.SortOrder,
	}
	if err := s.db.Create(grp).Error; err != nil {
		BadRequest(c, "创建分组失败（编码可能重复）: "+err.Error())
		return
	}
	OK(c, grp)
}

func (s *Server) handleUpdateDeviceGroup(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的分组 ID")
		return
	}
	var grp model.DeviceGroup
	if err := s.db.First(&grp, id).Error; err != nil {
		NotFound(c, "分组不存在")
		return
	}
	var req struct {
		Name        *string `json:"name"`
		Description *string `json:"description"`
		Color       *string `json:"color"`
		PolicyID    *uint   `json:"policyId"`
		SortOrder   *int    `json:"sortOrder"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		grp.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		grp.Description = strings.TrimSpace(*req.Description)
	}
	if req.Color != nil {
		grp.Color = strings.TrimSpace(*req.Color)
	}
	if req.PolicyID != nil {
		grp.PolicyID = *req.PolicyID
	}
	if req.SortOrder != nil {
		grp.SortOrder = *req.SortOrder
	}
	if err := s.db.Save(&grp).Error; err != nil {
		ServerError(c, "更新分组失败")
		return
	}
	OK(c, grp)
}

func (s *Server) handleDeleteDeviceGroup(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的分组 ID")
		return
	}
	var grp model.DeviceGroup
	if err := s.db.First(&grp, id).Error; err != nil {
		NotFound(c, "分组不存在")
		return
	}
	if grp.Code == "default" {
		BadRequest(c, "系统默认分组不允许删除")
		return
	}
	var defGrp model.DeviceGroup
	if err := s.db.Where("code = ?", "default").First(&defGrp).Error; err == nil {
		_ = s.db.Model(&model.Device{}).Where("group_id = ?", grp.ID).Update("group_id", defGrp.ID).Error
	}
	_ = s.db.Where("group_id = ?", grp.ID).Delete(&model.RoleGroupScope{}).Error
	_ = s.db.Delete(&grp).Error
	OK(c, gin.H{"deleted": true})
}

// ---- Enrollment Tokens ----

func (s *Server) handleListEnrollmentTokens(c *gin.Context) {
	var list []model.EnrollmentToken
	s.db.Order("id DESC").Find(&list)
	grpMap := s.buildGroupNameMap()
	baseURL := externalBaseURL(c, s.cfg.Server.ExternalURL)

	out := make([]gin.H, 0, len(list))
	for _, t := range list {
		installURL := baseURL + "/api/v1/provision/install.ps1?token=" + t.Token
		out = append(out, gin.H{
			"id":            t.ID,
			"name":          t.Name,
			"token":         t.Token,
			"groupId":       t.GroupID,
			"groupName":     grpMap[t.GroupID],
			"maxUses":       t.MaxUses,
			"usedCount":     t.UsedCount,
			"expiresAt":     t.ExpiresAt,
			"enabled":       t.Enabled,
			"remark":        t.Remark,
			"createdBy":     t.CreatedBy,
			"createdAt":     t.CreatedAt,
			"installPs1Url": installURL,
			"oneLiner":      "irm '" + installURL + "' | iex",
		})
	}
	OK(c, out)
}

func (s *Server) handleGetEnrollmentToken(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的口令 ID")
		return
	}
	var tok model.EnrollmentToken
	if err := s.db.First(&tok, id).Error; err != nil {
		NotFound(c, "注册口令不存在")
		return
	}
	OK(c, tok)
}

func (s *Server) handleCreateEnrollmentToken(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		Name      string     `json:"name" binding:"required"`
		Token     string     `json:"token"`
		GroupID   uint       `json:"groupId"`
		MaxUses   int        `json:"maxUses"`
		ExpiresAt *time.Time `json:"expiresAt"`
		Enabled   *bool      `json:"enabled"`
		Remark    string     `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供口令名称")
		return
	}
	if req.GroupID == 0 {
		var defGrp model.DeviceGroup
		if err := s.db.Where("code = ?", "default").First(&defGrp).Error; err == nil {
			req.GroupID = defGrp.ID
		}
	}
	tokenStr := strings.TrimSpace(req.Token)
	if tokenStr == "" {
		tokenStr = "PCM-" + strings.ToUpper(auth.RandomHex(12))
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	tok := &model.EnrollmentToken{
		Name:      strings.TrimSpace(req.Name),
		Token:     tokenStr,
		GroupID:   req.GroupID,
		MaxUses:   req.MaxUses,
		ExpiresAt: req.ExpiresAt,
		Enabled:   enabled,
		Remark:    strings.TrimSpace(req.Remark),
		CreatedBy: ua.User.Username,
	}
	if err := s.db.Create(tok).Error; err != nil {
		BadRequest(c, "创建注册口令失败: "+err.Error())
		return
	}
	OK(c, tok)
}

func (s *Server) handleUpdateEnrollmentToken(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的口令 ID")
		return
	}
	var tok model.EnrollmentToken
	if err := s.db.First(&tok, id).Error; err != nil {
		NotFound(c, "注册口令不存在")
		return
	}
	var req struct {
		Name      *string    `json:"name"`
		GroupID   *uint      `json:"groupId"`
		MaxUses   *int       `json:"maxUses"`
		ExpiresAt *time.Time `json:"expiresAt"`
		Enabled   *bool      `json:"enabled"`
		Remark    *string    `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.Name != nil {
		tok.Name = strings.TrimSpace(*req.Name)
	}
	if req.GroupID != nil && *req.GroupID > 0 {
		tok.GroupID = *req.GroupID
	}
	if req.MaxUses != nil {
		tok.MaxUses = *req.MaxUses
	}
	if req.ExpiresAt != nil {
		tok.ExpiresAt = req.ExpiresAt
	}
	if req.Enabled != nil {
		tok.Enabled = *req.Enabled
	}
	if req.Remark != nil {
		tok.Remark = strings.TrimSpace(*req.Remark)
	}
	_ = s.db.Save(&tok).Error
	OK(c, tok)
}

func (s *Server) handleDeleteEnrollmentToken(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的口令 ID")
		return
	}
	res := s.db.Delete(&model.EnrollmentToken{}, id)
	if res.RowsAffected == 0 {
		NotFound(c, "注册口令不存在")
		return
	}
	OK(c, gin.H{"deleted": true})
}

// ---- Audit Policies & Compliance Screenshots ----

func (s *Server) handleListPolicies(c *gin.Context) {
	var list []model.Policy
	s.db.Order("id DESC").Find(&list)
	if list == nil {
		list = []model.Policy{}
	}
	OK(c, list)
}

func (s *Server) handleCreatePolicy(c *gin.Context) {
	var pol model.Policy
	if err := c.ShouldBindJSON(&pol); err != nil {
		BadRequest(c, "无效策略参数")
		return
	}
	pol.Name = strings.TrimSpace(pol.Name)
	if pol.Name == "" {
		BadRequest(c, "策略名称不能为空")
		return
	}
	if pol.ImageQuality < 20 || pol.ImageQuality > 95 {
		pol.ImageQuality = 65
	}
	if pol.RetentionDays <= 0 {
		pol.RetentionDays = 30
	}
	if err := s.db.Create(&pol).Error; err != nil {
		BadRequest(c, "创建策略失败: "+err.Error())
		return
	}
	OK(c, pol)
}

func (s *Server) handleUpdatePolicy(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的策略 ID")
		return
	}
	var pol model.Policy
	if err := s.db.First(&pol, id).Error; err != nil {
		NotFound(c, "策略不存在")
		return
	}
	var req model.Policy
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效策略参数")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		pol.Name = strings.TrimSpace(req.Name)
	}
	pol.Enabled = req.Enabled
	pol.ScreenshotInterval = req.ScreenshotInterval
	pol.WatchWindows = req.WatchWindows
	pol.WatchInterval = req.WatchInterval
	if req.ImageQuality >= 20 && req.ImageQuality <= 95 {
		pol.ImageQuality = req.ImageQuality
	}
	if req.RetentionDays > 0 {
		pol.RetentionDays = req.RetentionDays
	}
	pol.ActivityAudit = req.ActivityAudit
	pol.ForceControlBanner = req.ForceControlBanner
	pol.Remark = req.Remark
	if err := s.db.Save(&pol).Error; err != nil {
		ServerError(c, "更新策略失败")
		return
	}

	// Push updated policy immediately to online devices bound to groups using this policy
	var groupIDs []uint
	s.db.Model(&model.DeviceGroup{}).Where("policy_id = ?", pol.ID).Pluck("id", &groupIDs)
	if len(groupIDs) > 0 {
		var devs []model.Device
		s.db.Where("group_id IN ? AND status >= 0", groupIDs).Find(&devs)
		for _, d := range devs {
			if s.hub.IsDeviceOnline(d.ID) {
				_ = s.hub.SendEvent(d.ID, tunnel.ActionPushPolicy, pol)
			}
		}
	}

	OK(c, pol)
}

func (s *Server) handleDeletePolicy(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的策略 ID")
		return
	}
	_ = s.db.Model(&model.DeviceGroup{}).Where("policy_id = ?", id).Update("policy_id", 0).Error
	res := s.db.Delete(&model.Policy{}, id)
	if res.RowsAffected == 0 {
		NotFound(c, "策略不存在")
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (s *Server) handleListAuditShots(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)

	q := auth.ApplyGroupScope(s.db.Model(&model.AuditShot{}), ua.Scope, "group_id")
	if devIDStr := strings.TrimSpace(c.Query("deviceId")); devIDStr != "" {
		if did, err := strconv.ParseUint(devIDStr, 10, 64); err == nil && did > 0 {
			q = q.Where("device_id = ?", uint(did))
		}
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("machine_name LIKE ? OR device_name LIKE ? OR window_title LIKE ? OR process_name LIKE ?", like, like, like, like)
	}

	var total int64
	q.Count(&total)
	var list []model.AuditShot
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.AuditShot{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleGetAuditShotImage(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效截屏 ID")
		return
	}
	var shot model.AuditShot
	if err := s.db.First(&shot, id).Error; err != nil {
		NotFound(c, "审计截屏不存在")
		return
	}
	if !ua.Scope.CanAccessGroup(shot.GroupID) {
		Forbidden(c, "无权访问该审计截屏")
		return
	}
	if _, err := os.Stat(shot.FilePath); err != nil {
		NotFound(c, "截屏文件已清理")
		return
	}
	c.File(shot.FilePath)
}

func (s *Server) handleDeleteAuditShot(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效截屏 ID")
		return
	}
	var shot model.AuditShot
	if err := s.db.First(&shot, id).Error; err != nil {
		NotFound(c, "审计截屏不存在")
		return
	}
	if !ua.Scope.CanAccessGroup(shot.GroupID) {
		Forbidden(c, "无权删除该审计截屏")
		return
	}
	if shot.FilePath != "" {
		_ = os.Remove(shot.FilePath)
	}
	_ = s.db.Delete(&shot).Error
	OK(c, gin.H{"deleted": true})
}

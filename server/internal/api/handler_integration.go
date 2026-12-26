package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/mcms"
	"github.com/pcmanager/pcmanager-server/internal/model"
)

// ==================== MCMS V5 FixedAsset Integration ====================

func (s *Server) handleGetMcmsConfig(c *gin.Context) {
	OK(c, s.mcmsSvc.GetConfig())
}

func (s *Server) handleSaveMcmsConfig(c *gin.Context) {
	var req mcms.Config
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的 MCMS 配置参数")
		return
	}
	if err := s.mcmsSvc.SaveConfig(req); err != nil {
		ServerError(c, "保存 MCMS 配置失败: "+err.Error())
		return
	}
	OK(c, s.mcmsSvc.GetConfig())
}

func (s *Server) handleTestMcmsConnection(c *gin.Context) {
	var override mcms.Config
	_ = c.ShouldBindJSON(&override)
	var ptr *mcms.Config
	if override.BaseURL != "" || override.AccessKey != "" || override.SecretKey != "" {
		ptr = &override
	}
	total, err := s.mcmsSvc.TestConnection(c.Request.Context(), ptr)
	if err != nil {
		BadRequest(c, "MCMS V5 连通性测试失败: "+err.Error())
		return
	}
	OK(c, gin.H{"connected": true, "remoteTotal": total})
}

func (s *Server) handleSyncMcmsNow(c *gin.Context) {
	entry, err := s.mcmsSvc.SyncNow(c.Request.Context(), "manual")
	if err != nil {
		BadRequest(c, "MCMS 固定资产对账失败: "+err.Error())
		return
	}
	OK(c, entry)
}

func (s *Server) handleListMcmsLogs(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	var total int64
	s.db.Model(&model.McmsSyncLog{}).Count(&total)
	var list []model.McmsSyncLog
	s.db.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.McmsSyncLog{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

// ==================== OpenAPI Keys Management ====================

func (s *Server) handleOpenApiPermissions(c *gin.Context) {
	OK(c, auth.OpenApiPermissionCatalog())
}

func (s *Server) handleCrmIntegrationStatus(c *gin.Context) {
	OK(c, gin.H{
		"configured": strings.TrimSpace(s.cfg.CRM.ApiKey) != "",
		"endpoint":   "/api/crm/contacts",
	})
}

func (s *Server) handleListOpenApiKeys(c *gin.Context) {
	var list []model.OpenApiKey
	s.db.Order("id DESC").Find(&list)
	out := make([]gin.H, 0, len(list))
	for _, k := range list {
		plist := auth.ParsePermissions(k.Permissions)
		out = append(out, gin.H{
			"id":             k.ID,
			"name":           k.Name,
			"accessKeyId":    k.AccessKeyID,
			"permissions":    k.Permissions,
			"permissionList": plist,
			"enabled":        k.Enabled,
			"expiresAt":      k.ExpiresAt,
			"callCount":      k.CallCount,
			"lastUsedAt":     k.LastUsedAt,
			"lastUsedIp":     k.LastUsedIP,
			"remark":         k.Remark,
			"createdBy":      k.CreatedBy,
			"createdAt":      k.CreatedAt,
		})
	}
	OK(c, out)
}

func (s *Server) handleGetOpenApiKey(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的密钥 ID")
		return
	}
	var k model.OpenApiKey
	if err := s.db.First(&k, id).Error; err != nil {
		NotFound(c, "密钥不存在")
		return
	}
	OK(c, gin.H{
		"id":          k.ID,
		"name":        k.Name,
		"accessKeyId": k.AccessKeyID,
		"permissions": auth.ParsePermissions(k.Permissions),
		"enabled":     k.Enabled,
		"expiresAt":   k.ExpiresAt,
		"callCount":   k.CallCount,
		"lastUsedAt":  k.LastUsedAt,
		"lastUsedIp":  k.LastUsedIP,
		"remark":      k.Remark,
		"createdAt":   k.CreatedAt,
	})
}

func (s *Server) handleCreateOpenApiKey(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		Name        string     `json:"name" binding:"required"`
		Permissions []string   `json:"permissions"`
		ExpiresAt   *time.Time `json:"expiresAt"`
		Remark      string     `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供密钥名称")
		return
	}
	ak, sk := auth.GenerateAccessKeyPair()
	hash, err := auth.HashPassword(sk)
	if err != nil {
		ServerError(c, "密钥生成失败")
		return
	}
	if len(req.Permissions) == 0 {
		req.Permissions = []string{"openapi:device:list", "openapi:device:detail", "openapi:wechat:stats"}
	}
	permJSON, _ := json.Marshal(req.Permissions)
	rec := &model.OpenApiKey{
		Name:        strings.TrimSpace(req.Name),
		AccessKeyID: ak,
		SecretHash:  hash,
		Permissions: string(permJSON),
		Enabled:     true,
		ExpiresAt:   req.ExpiresAt,
		Remark:      strings.TrimSpace(req.Remark),
		CreatedBy:   ua.User.Username,
	}
	if err := s.db.Create(rec).Error; err != nil {
		ServerError(c, "创建 OpenAPI 密钥失败: "+err.Error())
		return
	}
	OK(c, gin.H{
		"id":             rec.ID,
		"name":           rec.Name,
		"accessKey":      ak,
		"accessKeyId":    ak,
		"secretKey":      sk, // Returned once upon creation
		"permissions":    req.Permissions,
		"permissionList": req.Permissions,
		"key":            rec,
		"enabled":        rec.Enabled,
		"expiresAt":      rec.ExpiresAt,
		"remark":         rec.Remark,
	})
}

func (s *Server) handleUpdateOpenApiKey(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的密钥 ID")
		return
	}
	var k model.OpenApiKey
	if err := s.db.First(&k, id).Error; err != nil {
		NotFound(c, "密钥不存在")
		return
	}
	var req struct {
		Name        *string    `json:"name"`
		Permissions []string   `json:"permissions"`
		Enabled     *bool      `json:"enabled"`
		ExpiresAt   *time.Time `json:"expiresAt"`
		Remark      *string    `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		k.Name = strings.TrimSpace(*req.Name)
	}
	if req.Permissions != nil {
		b, _ := json.Marshal(req.Permissions)
		k.Permissions = string(b)
	}
	if req.Enabled != nil {
		k.Enabled = *req.Enabled
	}
	if req.ExpiresAt != nil {
		k.ExpiresAt = req.ExpiresAt
	}
	if req.Remark != nil {
		k.Remark = strings.TrimSpace(*req.Remark)
	}
	_ = s.db.Save(&k).Error
	OK(c, k)
}

func (s *Server) handleRefreshOpenApiSecret(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的密钥 ID")
		return
	}
	var k model.OpenApiKey
	if err := s.db.First(&k, id).Error; err != nil {
		NotFound(c, "密钥不存在")
		return
	}
	_, sk := auth.GenerateAccessKeyPair()
	hash, err := auth.HashPassword(sk)
	if err != nil {
		ServerError(c, "刷新 Secret 失败")
		return
	}
	_ = s.db.Model(&k).Update("secret_hash", hash).Error
	OK(c, gin.H{"accessKey": k.AccessKeyID, "accessKeyId": k.AccessKeyID, "secretKey": sk})
}

func (s *Server) handleDeleteOpenApiKey(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的密钥 ID")
		return
	}
	res := s.db.Delete(&model.OpenApiKey{}, id)
	if res.RowsAffected == 0 {
		NotFound(c, "密钥不存在")
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (s *Server) handleListOpenApiLogs(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.OpenApiLog{})
	if idStr := c.Param("id"); idStr != "" {
		if id, err := strconv.ParseUint(idStr, 10, 64); err == nil && id > 0 {
			var k model.OpenApiKey
			if err := s.db.First(&k, uint(id)).Error; err == nil {
				q = q.Where("access_key_id = ?", k.AccessKeyID)
			}
		}
	}
	var total int64
	q.Count(&total)
	var list []model.OpenApiLog
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.OpenApiLog{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

// ==================== External OpenAPI (/api/open/v1/*) ====================

func (s *Server) handleOpenApiDevices(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.Device{}).Where("status >= 0")
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("hostname LIKE ? OR machine_name LIKE ? OR serial_number LIKE ? OR mcms_asset_code LIKE ?", like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []model.Device
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)

	items := make([]gin.H, 0, len(list))
	for _, d := range list {
		items = append(items, gin.H{
			"id":                d.ID,
			"hardwareUuid":      d.HardwareUUID,
			"hostname":          d.Hostname,
			"machineName":       d.MachineName,
			"userName":          d.UserName,
			"os":                d.OS,
			"osVersion":         d.OSVersion,
			"cpu":               d.CPU,
			"memory":            d.Memory,
			"serialNumber":      d.SerialNumber,
			"localIp":           d.LocalIP,
			"publicIp":          d.PublicIP,
			"ipLocation":        d.IPLocation,
			"clientVersion":     d.ClientVersion,
			"mcmsAssetCode":     d.McmsAssetCode,
			"mcmsCustodianName": d.McmsCustodianName,
			"mcmsLocation":      d.McmsLocation,
			"online":            s.hub.IsDeviceOnline(d.ID),
			"lastOnlineAt":      d.LastOnlineAt,
		})
	}
	OK(c, PageData{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleOpenApiDeviceDetail(c *gin.Context) {
	idParam := strings.TrimSpace(c.Param("id"))
	var dev model.Device
	var err error
	if n, pErr := strconv.ParseUint(idParam, 10, 64); pErr == nil && n > 0 {
		err = s.db.Where("status >= 0").First(&dev, uint(n)).Error
	} else {
		err = s.db.Where("status >= 0 AND (hardware_uuid = ? OR mcms_asset_code = ? OR serial_number = ?)", idParam, idParam, idParam).First(&dev).Error
	}
	if err != nil {
		NotFound(c, "设备不存在")
		return
	}
	OK(c, gin.H{
		"device": dev,
		"online": s.hub.IsDeviceOnline(dev.ID),
	})
}

func (s *Server) handleOpenApiWeChatStats(c *gin.Context) {
	var accounts, contacts, overlaps, messages int64
	s.db.Model(&model.WxAccount{}).Count(&accounts)
	s.db.Model(&model.WxContact{}).Count(&contacts)
	s.db.Model(&model.WxContact{}).Where("sales_count > 1").Count(&overlaps)
	s.db.Model(&model.WxMessage{}).Count(&messages)
	OK(c, gin.H{
		"accounts": accounts,
		"contacts": contacts,
		"overlaps": overlaps,
		"messages": messages,
	})
}

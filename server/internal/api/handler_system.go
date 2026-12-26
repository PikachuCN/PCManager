package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/store"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultAgentBrandName    = "PCManager"
	settingKeyAgentBrandName = "agent_brand_name"
	maxAgentBrandNameRunes   = 32
)

func sanitizeBrandName(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func (s *Server) getAgentBrandNameWithMeta() (string, *time.Time) {
	var setting model.SystemSetting
	if err := s.db.Where(model.SystemSetting{Key: settingKeyAgentBrandName}).First(&setting).Error; err == nil {
		if clean := sanitizeBrandName(setting.Value); clean != "" {
			t := setting.UpdatedAt
			return clean, &t
		}
	}
	if s.cfg != nil {
		if clean := sanitizeBrandName(s.cfg.Server.AgentBrandName); clean != "" {
			return clean, nil
		}
	}
	return defaultAgentBrandName, nil
}

func (s *Server) getAgentBrandName() string {
	name, _ := s.getAgentBrandNameWithMeta()
	return name
}

func (s *Server) handleSystemVersion(c *gin.Context) {
	OK(c, gin.H{
		"name":           "PCManager",
		"agentBrandName": s.getAgentBrandName(),
		"version":        s.buildInfo.Version,
		"commit":         s.buildInfo.Commit,
		"buildTime":      s.buildInfo.BuildTime,
		"goVersion":      runtime.Version(),
		"dbDriver":       s.store.Driver,
		"uptimeSec":      int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleGetSystemBranding(c *gin.Context) {
	name, updatedAt := s.getAgentBrandNameWithMeta()
	OK(c, gin.H{
		"agentBrandName":   name,
		"defaultBrandName": defaultAgentBrandName,
		"onlineDevices":    s.hub.OnlineCount(),
		"updatedAt":        updatedAt,
	})
}

func (s *Server) handleUpdateSystemBranding(c *gin.Context) {
	var req struct {
		AgentBrandName string `json:"agentBrandName"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的请求参数")
		return
	}

	cleaned := sanitizeBrandName(req.AgentBrandName)
	if utf8.RuneCountInString(cleaned) > maxAgentBrandNameRunes {
		BadRequest(c, fmt.Sprintf("客户端软件名称不能超过 %d 个字符", maxAgentBrandNameRunes))
		return
	}
	finalName := cleaned
	if finalName == "" {
		finalName = defaultAgentBrandName
	}

	now := time.Now().UTC()
	setting := model.SystemSetting{
		Key:         settingKeyAgentBrandName,
		Value:       finalName,
		Description: "企业定制客户端软件名称（Agent 显示名）",
		UpdatedAt:   now,
	}
	if err := s.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.AssignmentColumns([]string{"value", "description", "updated_at"}),
	}).Create(&setting).Error; err != nil {
		ServerError(c, "保存客户端品牌名称失败: "+err.Error())
		return
	}

	pushed := s.hub.BroadcastEvent(tunnel.ActionUpdateBranding, map[string]any{
		"agentBrandName": finalName,
	})

	ua := getUserAccess(c)
	var userID uint
	username := "system"
	if ua != nil {
		userID = ua.User.ID
		username = ua.User.Username
	}
	_ = s.db.Create(&model.AuditLog{
		UserID:     userID,
		Username:   username,
		Action:     "system.branding.update",
		Resource:   "system",
		ResourceID: settingKeyAgentBrandName,
		Method:     http.MethodPut,
		Path:       c.Request.URL.Path,
		StatusCode: http.StatusOK,
		ClientIP:   c.ClientIP(),
		Detail:     fmt.Sprintf("agentBrandName=%s, pushedOnlineCount=%d", finalName, pushed),
		CreatedAt:  now,
	}).Error

	OK(c, gin.H{
		"agentBrandName":    finalName,
		"pushedOnlineCount": pushed,
		"updatedAt":         now,
	})
}

func (s *Server) handleServerInfo(c *gin.Context) {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	OK(c, gin.H{
		"version":          s.buildInfo.Version,
		"commit":           s.buildInfo.Commit,
		"buildTime":        s.buildInfo.BuildTime,
		"goVersion":        runtime.Version(),
		"os":               runtime.GOOS,
		"arch":             runtime.GOARCH,
		"numCpu":           runtime.NumCPU(),
		"goroutines":       runtime.NumGoroutine(),
		"allocMB":          float64(mem.Alloc) / 1024 / 1024,
		"memAllocMB":       float64(mem.Alloc) / 1024 / 1024,
		"sysMB":            float64(mem.Sys) / 1024 / 1024,
		"memSysMB":         float64(mem.Sys) / 1024 / 1024,
		"dbDriver":         s.store.Driver,
		"uptimeSec":        int64(time.Since(s.startedAt).Seconds()),
		"onlineDevices":    s.hub.OnlineCount(),
		"onlineTunnels":    s.hub.OnlineCount(),
		"activeStreams":    s.hub.TotalActiveStreams(),
		"totalSmuxStreams": s.hub.TotalActiveStreams(),
		"geoLoaded":        s.geo.HasDatabase(),
		"aiConfigured":     s.aiSvc.IsConfigured(),
		"startedAt":        s.startedAt,
	})
}

func (s *Server) handleListPermissions(c *gin.Context) {
	var list []model.Permission
	s.db.Order("sort_order ASC").Find(&list)
	if list == nil {
		list = []model.Permission{}
	}
	OK(c, list)
}

// ==================== Users ====================

func (s *Server) handleListUsers(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.User{})
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("username LIKE ? OR display_name LIKE ? OR email LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	var users []model.User
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&users)

	var allUR []model.UserRole
	s.db.Find(&allUR)
	urMap := make(map[uint][]uint)
	for _, ur := range allUR {
		urMap[ur.UserID] = append(urMap[ur.UserID], ur.RoleID)
	}

	items := make([]gin.H, 0, len(users))
	for _, u := range users {
		roleIDs := urMap[u.ID]
		if roleIDs == nil {
			roleIDs = []uint{}
		}
		items = append(items, gin.H{
			"id":           u.ID,
			"username":     u.Username,
			"displayName":  u.DisplayName,
			"email":        u.Email,
			"phone":        u.Phone,
			"status":       u.Status,
			"isSuperAdmin": u.IsSuperAdmin,
			"roleIds":      roleIDs,
			"lastLoginAt":  u.LastLoginAt,
			"lastLoginIp":  u.LastLoginIP,
			"remark":       u.Remark,
			"createdAt":    u.CreatedAt,
		})
	}
	OK(c, PageData{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleGetUser(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的用户 ID")
		return
	}
	var u model.User
	if err := s.db.First(&u, id).Error; err != nil {
		NotFound(c, "用户不存在")
		return
	}
	var roleIDs []uint
	s.db.Model(&model.UserRole{}).Where("user_id = ?", u.ID).Pluck("role_id", &roleIDs)
	if roleIDs == nil {
		roleIDs = []uint{}
	}
	OK(c, gin.H{
		"id":           u.ID,
		"username":     u.Username,
		"displayName":  u.DisplayName,
		"email":        u.Email,
		"phone":        u.Phone,
		"status":       u.Status,
		"isSuperAdmin": u.IsSuperAdmin,
		"remark":       u.Remark,
		"roleIds":      roleIDs,
		"user":         u,
	})
}

func (s *Server) handleCreateUser(c *gin.Context) {
	var req struct {
		Username    string `json:"username" binding:"required"`
		Password    string `json:"password" binding:"required"`
		DisplayName string `json:"displayName"`
		Email       string `json:"email"`
		Phone       string `json:"phone"`
		Status      *int   `json:"status"`
		RoleIDs     []uint `json:"roleIds"`
		Remark      string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供用户名和密码")
		return
	}
	if len(req.Password) < 6 {
		BadRequest(c, "密码长度不能少于 6 位")
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		ServerError(c, "密码加密失败")
		return
	}
	status := 1
	if req.Status != nil {
		status = *req.Status
	}
	u := &model.User{
		Username:        strings.TrimSpace(req.Username),
		PasswordHash:    hash,
		PasswordChanged: true,
		DisplayName:     strings.TrimSpace(req.DisplayName),
		Email:           strings.TrimSpace(req.Email),
		Phone:           strings.TrimSpace(req.Phone),
		Status:          status,
		Remark:          strings.TrimSpace(req.Remark),
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(u).Error; err != nil {
			return err
		}
		for _, rid := range req.RoleIDs {
			if err := tx.Create(&model.UserRole{UserID: u.ID, RoleID: rid}).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		BadRequest(c, "创建用户失败（用户名可能重复）: "+err.Error())
		return
	}
	OK(c, u)
}

func (s *Server) handleUpdateUser(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的用户 ID")
		return
	}
	var u model.User
	if err := s.db.First(&u, id).Error; err != nil {
		NotFound(c, "用户不存在")
		return
	}
	var req struct {
		DisplayName *string `json:"displayName"`
		Email       *string `json:"email"`
		Phone       *string `json:"phone"`
		Status      *int    `json:"status"`
		RoleIDs     []uint  `json:"roleIds"`
		Remark      *string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.DisplayName != nil {
		u.DisplayName = strings.TrimSpace(*req.DisplayName)
	}
	if req.Email != nil {
		u.Email = strings.TrimSpace(*req.Email)
	}
	if req.Phone != nil {
		u.Phone = strings.TrimSpace(*req.Phone)
	}
	if req.Status != nil {
		if u.IsSuperAdmin && *req.Status == 0 {
			BadRequest(c, "超级管理员账号不可禁用")
			return
		}
		u.Status = *req.Status
	}
	if req.Remark != nil {
		u.Remark = strings.TrimSpace(*req.Remark)
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&u).Error; err != nil {
			return err
		}
		if req.RoleIDs != nil {
			if err := tx.Where("user_id = ?", u.ID).Delete(&model.UserRole{}).Error; err != nil {
				return err
			}
			for _, rid := range req.RoleIDs {
				if err := tx.Create(&model.UserRole{UserID: u.ID, RoleID: rid}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		ServerError(c, "更新用户失败")
		return
	}
	OK(c, u)
}

func (s *Server) handleResetUserPassword(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的用户 ID")
		return
	}
	var req struct {
		NewPassword string `json:"newPassword" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.NewPassword) < 6 {
		BadRequest(c, "请提供至少 6 位的新密码")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		ServerError(c, "密码加密失败")
		return
	}
	res := s.db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{
		"password_hash":    hash,
		"password_changed": true,
	})
	if res.RowsAffected == 0 {
		NotFound(c, "用户不存在")
		return
	}
	OK(c, gin.H{"reset": true})
}

func (s *Server) handleDeleteUser(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的用户 ID")
		return
	}
	var u model.User
	if err := s.db.First(&u, id).Error; err != nil {
		NotFound(c, "用户不存在")
		return
	}
	if u.IsSuperAdmin {
		BadRequest(c, "超级管理员账号不允许删除")
		return
	}
	_ = s.db.Where("user_id = ?", u.ID).Delete(&model.UserRole{}).Error
	_ = s.db.Where("user_id = ?", u.ID).Delete(&model.UserPasskey{}).Error
	_ = s.db.Delete(&u).Error
	OK(c, gin.H{"deleted": true})
}

// ==================== Roles ====================

func (s *Server) handleListRoles(c *gin.Context) {
	var roles []model.Role
	s.db.Order("id ASC").Find(&roles)

	var rps []model.RolePermission
	s.db.Find(&rps)
	permMap := make(map[uint][]string)
	for _, rp := range rps {
		permMap[rp.RoleID] = append(permMap[rp.RoleID], rp.PermissionCode)
	}

	var rgs []model.RoleGroupScope
	s.db.Find(&rgs)
	grpMap := make(map[uint][]uint)
	for _, rg := range rgs {
		grpMap[rg.RoleID] = append(grpMap[rg.RoleID], rg.GroupID)
	}

	out := make([]gin.H, 0, len(roles))
	for _, r := range roles {
		perms := permMap[r.ID]
		if perms == nil {
			perms = []string{}
		}
		gids := grpMap[r.ID]
		if gids == nil {
			gids = []uint{}
		}
		out = append(out, gin.H{
			"id":              r.ID,
			"code":            r.Code,
			"name":            r.Name,
			"description":     r.Description,
			"dataScope":       r.DataScope,
			"isSystem":        r.IsSystem,
			"status":          r.Status,
			"permissions":     perms,
			"permissionCodes": perms,
			"groupIds":        gids,
			"createdAt":       r.CreatedAt,
		})
	}
	OK(c, out)
}

func (s *Server) handleGetRole(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的角色 ID")
		return
	}
	var r model.Role
	if err := s.db.First(&r, id).Error; err != nil {
		NotFound(c, "角色不存在")
		return
	}
	var perms []string
	s.db.Model(&model.RolePermission{}).Where("role_id = ?", r.ID).Pluck("permission_code", &perms)
	var groupIDs []uint
	s.db.Model(&model.RoleGroupScope{}).Where("role_id = ?", r.ID).Pluck("group_id", &groupIDs)
	if perms == nil {
		perms = []string{}
	}
	if groupIDs == nil {
		groupIDs = []uint{}
	}
	OK(c, gin.H{
		"id":              r.ID,
		"code":            r.Code,
		"name":            r.Name,
		"description":     r.Description,
		"dataScope":       r.DataScope,
		"isSystem":        r.IsSystem,
		"status":          r.Status,
		"permissions":     perms,
		"permissionCodes": perms,
		"groupIds":        groupIDs,
		"role":            r,
	})
}

func (s *Server) handleCreateRole(c *gin.Context) {
	var req struct {
		Code            string   `json:"code" binding:"required"`
		Name            string   `json:"name" binding:"required"`
		Description     string   `json:"description"`
		DataScope       string   `json:"dataScope"`
		Permissions     []string `json:"permissions"`
		PermissionCodes []string `json:"permissionCodes"`
		GroupIDs        []uint   `json:"groupIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供角色编码与名称")
		return
	}
	if len(req.Permissions) == 0 && len(req.PermissionCodes) > 0 {
		req.Permissions = req.PermissionCodes
	}
	ds := strings.TrimSpace(req.DataScope)
	if ds != "all" && ds != "custom_groups" {
		ds = "custom_groups"
	}
	r := &model.Role{
		Code:        strings.TrimSpace(req.Code),
		Name:        strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description),
		DataScope:   ds,
		Status:      1,
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(r).Error; err != nil {
			return err
		}
		for _, code := range req.Permissions {
			if err := tx.Create(&model.RolePermission{RoleID: r.ID, PermissionCode: code}).Error; err != nil {
				return err
			}
		}
		if ds == "custom_groups" {
			for _, gid := range req.GroupIDs {
				if err := tx.Create(&model.RoleGroupScope{RoleID: r.ID, GroupID: gid}).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		BadRequest(c, "创建角色失败: "+err.Error())
		return
	}
	OK(c, r)
}

func (s *Server) handleUpdateRole(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的角色 ID")
		return
	}
	var r model.Role
	if err := s.db.First(&r, id).Error; err != nil {
		NotFound(c, "角色不存在")
		return
	}
	var req struct {
		Name            *string  `json:"name"`
		Description     *string  `json:"description"`
		DataScope       *string  `json:"dataScope"`
		Status          *int     `json:"status"`
		Permissions     []string `json:"permissions"`
		PermissionCodes []string `json:"permissionCodes"`
		GroupIDs        []uint   `json:"groupIds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.Permissions == nil && req.PermissionCodes != nil {
		req.Permissions = req.PermissionCodes
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		r.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		r.Description = strings.TrimSpace(*req.Description)
	}
	if req.DataScope != nil && (*req.DataScope == "all" || *req.DataScope == "custom_groups") {
		if r.Code != "super_admin" {
			r.DataScope = *req.DataScope
		}
	}
	if req.Status != nil && r.Code != "super_admin" {
		r.Status = *req.Status
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&r).Error; err != nil {
			return err
		}
		if req.Permissions != nil && r.Code != "super_admin" {
			_ = tx.Where("role_id = ?", r.ID).Delete(&model.RolePermission{}).Error
			for _, code := range req.Permissions {
				if err := tx.Create(&model.RolePermission{RoleID: r.ID, PermissionCode: code}).Error; err != nil {
					return err
				}
			}
		}
		if req.GroupIDs != nil && r.Code != "super_admin" {
			_ = tx.Where("role_id = ?", r.ID).Delete(&model.RoleGroupScope{}).Error
			if r.DataScope == "custom_groups" {
				for _, gid := range req.GroupIDs {
					if err := tx.Create(&model.RoleGroupScope{RoleID: r.ID, GroupID: gid}).Error; err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		ServerError(c, "更新角色失败")
		return
	}
	OK(c, r)
}

func (s *Server) handleDeleteRole(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的角色 ID")
		return
	}
	var r model.Role
	if err := s.db.First(&r, id).Error; err != nil {
		NotFound(c, "角色不存在")
		return
	}
	if r.IsSystem {
		BadRequest(c, "系统预设角色不允许删除")
		return
	}
	_ = s.db.Where("role_id = ?", r.ID).Delete(&model.UserRole{}).Error
	_ = s.db.Where("role_id = ?", r.ID).Delete(&model.RolePermission{}).Error
	_ = s.db.Where("role_id = ?", r.ID).Delete(&model.RoleGroupScope{}).Error
	_ = s.db.Delete(&r).Error
	OK(c, gin.H{"deleted": true})
}

// ==================== Audit Logs & Backups ====================

func (s *Server) handleListAuditLogs(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.AuditLog{})
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("username LIKE ? OR action LIKE ? OR path LIKE ? OR detail LIKE ?", like, like, like, like)
	}
	if user := strings.TrimSpace(c.Query("username")); user != "" {
		q = q.Where("username LIKE ?", "%"+user+"%")
	}
	if act := strings.TrimSpace(c.Query("action")); act != "" {
		q = q.Where("action LIKE ?", "%"+act+"%")
	}
	if res := strings.TrimSpace(c.Query("resource")); res != "" {
		q = q.Where("resource = ?", res)
	}
	var total int64
	q.Count(&total)
	var list []model.AuditLog
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.AuditLog{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleListBackups(c *gin.Context) {
	list, err := store.ListBackups(filepath.Join(s.cfg.Server.DataDir, "backups"))
	if err != nil {
		ServerError(c, "读取备份列表失败: "+err.Error())
		return
	}
	OK(c, list)
}

func (s *Server) handleCreateBackup(c *gin.Context) {
	info, err := s.store.CreateBackup(filepath.Join(s.cfg.Server.DataDir, "backups"))
	if err != nil {
		ServerError(c, "创建数据库备份失败: "+err.Error())
		return
	}
	OK(c, info)
}

func (s *Server) handleDownloadBackup(c *gin.Context) {
	name := filepath.Base(strings.TrimSpace(c.Param("fileName")))
	if name == "" || name == "." || name == ".." {
		BadRequest(c, "无效的文件名")
		return
	}
	full := filepath.Join(s.cfg.Server.DataDir, "backups", name)
	if _, err := os.Stat(full); err != nil {
		NotFound(c, "备份文件不存在")
		return
	}
	c.FileAttachment(full, name)
}

func (s *Server) handleDeleteBackup(c *gin.Context) {
	name := filepath.Base(strings.TrimSpace(c.Param("fileName")))
	if name == "" || name == "." || name == ".." {
		BadRequest(c, "无效的文件名")
		return
	}
	full := filepath.Join(s.cfg.Server.DataDir, "backups", name)
	if err := os.Remove(full); err != nil {
		NotFound(c, "备份文件不存在")
		return
	}
	OK(c, gin.H{"deleted": true})
}

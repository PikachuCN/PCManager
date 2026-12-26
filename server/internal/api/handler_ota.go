package api

import (
	"os"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/ota"
)

func (s *Server) handleGetOtaAutomationConfig(c *gin.Context) {
	OK(c, s.otaSvc.GetAutomationConfig())
}

func (s *Server) handleUpdateOtaAutomationConfig(c *gin.Context) {
	var req ota.AutomationConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的自动 OTA 配置")
		return
	}
	saved, err := s.otaSvc.SaveAutomationConfig(req)
	if err != nil {
		ServerError(c, "保存自动 OTA 配置失败: "+err.Error())
		return
	}
	OK(c, saved)
}

func (s *Server) handleListOtaReleases(c *gin.Context) {
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.AgentRelease{})
	if ch := strings.TrimSpace(c.Query("channel")); ch != "" {
		q = q.Where("channel = ?", ch)
	}
	if arch := strings.TrimSpace(c.Query("arch")); arch != "" {
		q = q.Where("arch = ?", arch)
	}
	var total int64
	q.Count(&total)
	var list []model.AgentRelease
	q.Order("version_code DESC, id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.AgentRelease{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleUploadOtaRelease(c *gin.Context) {
	ua := getUserAccess(c)
	fh, err := c.FormFile("file")
	if err != nil {
		BadRequest(c, "请上传 Windows 客户端可执行文件 (.exe)")
		return
	}
	f, err := fh.Open()
	if err != nil {
		ServerError(c, "读取上传文件失败")
		return
	}
	defer f.Close()

	version := strings.TrimSpace(c.PostForm("version"))
	channel := strings.TrimSpace(c.DefaultPostForm("channel", "stable"))
	arch := strings.TrimSpace(c.PostForm("arch"))
	notes := strings.TrimSpace(c.PostForm("releaseNotes"))
	sig := strings.TrimSpace(c.PostForm("signature"))
	activate := strings.EqualFold(c.PostForm("activate"), "true")

	rel, err := s.otaSvc.SaveUploadedRelease(fh.Filename, f, version, channel, arch, notes, sig, ua.User.Username)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	if activate {
		if act, err := s.otaSvc.ActivateRelease(rel.ID); err == nil {
			rel = act
		}
	}
	OK(c, rel)
}

func (s *Server) handleDeleteOtaRelease(c *gin.Context) {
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
	if rel.FilePath != "" {
		_ = os.Remove(rel.FilePath)
	}
	_ = s.db.Delete(&rel).Error
	OK(c, gin.H{"deleted": true})
}

func (s *Server) handleActivateOtaRelease(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的版本 ID")
		return
	}
	rel, err := s.otaSvc.ActivateRelease(id)
	if err != nil {
		NotFound(c, "版本不存在")
		return
	}
	OK(c, rel)
}

func (s *Server) handleSyncGitHubReleases(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		Repo    string `json:"repo"`
		Token   string `json:"token"`
		APIBase string `json:"apiBase"`
		Channel string `json:"channel"`
	}
	_ = c.ShouldBindJSON(&req)
	baseURL := externalBaseURL(c, s.cfg.Server.ExternalURL)
	res, err := s.otaSvc.SyncFromGitHub(c.Request.Context(), req.Repo, req.Token, req.APIBase, req.Channel, baseURL, ua.User.Username)
	if err != nil {
		ServerError(c, "同步 GitHub Release 失败: "+err.Error())
		return
	}
	OK(c, res)
}

func (s *Server) handleOtaDashboard(c *gin.Context) {
	var totalReleases int64
	s.db.Model(&model.AgentRelease{}).Count(&totalReleases)

	var activeReleases []model.AgentRelease
	s.db.Where("is_active = ?", true).Find(&activeReleases)

	var taskTotal, taskSuccess, taskFailed, taskRunning int64
	s.db.Model(&model.OtaTask{}).Count(&taskTotal)
	s.db.Model(&model.OtaTask{}).Where("status = 2").Count(&taskSuccess)
	s.db.Model(&model.OtaTask{}).Where("status = 3").Count(&taskFailed)
	s.db.Model(&model.OtaTask{}).Where("status IN (0, 1)").Count(&taskRunning)

	var manualCircuitCount int64
	s.db.Model(&model.Device{}).Where("status >= 0 AND ota_channel = ?", "manual").Count(&manualCircuitCount)

	OK(c, gin.H{
		"totalReleases":      totalReleases,
		"activeReleases":     activeReleases,
		"taskTotal":          taskTotal,
		"taskSuccess":        taskSuccess,
		"taskFailed":         taskFailed,
		"taskRunning":        taskRunning,
		"manualCircuitCount": manualCircuitCount,
		"automationConfig":   s.otaSvc.GetAutomationConfig(),
	})
}

func (s *Server) handleOtaPush(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		ReleaseID uint   `json:"releaseId" binding:"required"`
		DeviceIDs []uint `json:"deviceIds"`
		GroupID   uint   `json:"groupId"`
		Channel   string `json:"channel"`
		Force     bool   `json:"force"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供目标 releaseId")
		return
	}
	if req.GroupID > 0 && !ua.Scope.CanAccessGroup(req.GroupID) {
		Forbidden(c, "无权向该分组推送升级")
		return
	}
	if len(req.DeviceIDs) > 0 && !ua.Scope.All {
		filtered := make([]uint, 0, len(req.DeviceIDs))
		for _, did := range req.DeviceIDs {
			if _, ok := auth.CanAccessDevice(s.db, ua.Scope, did); ok {
				filtered = append(filtered, did)
			}
		}
		req.DeviceIDs = filtered
	}
	baseURL := externalBaseURL(c, s.cfg.Server.ExternalURL)
	tasks, dispatched, err := s.otaSvc.PushUpgradeWithOptions(ota.PushOptions{
		ReleaseID:       req.ReleaseID,
		DeviceIDs:       req.DeviceIDs,
		GroupID:         req.GroupID,
		Channel:         req.Channel,
		Force:           req.Force,
		ScopeAll:        ua.Scope.All,
		AllowedGroupIDs: ua.Scope.AllowedGroupIDs,
		BaseURL:         baseURL,
		Operator:        ua.User.Username,
	})
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{
		"tasks":         tasks,
		"created":       len(tasks),
		"dispatched":    dispatched,
		"targetCount":   len(tasks),
		"dispatchedNow": dispatched,
		"skippedCount":  len(tasks) - dispatched,
	})
}

func (s *Server) handleListOtaTasks(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)
	q := s.db.Model(&model.OtaTask{})
	if !ua.Scope.All {
		var devIDs []uint
		s.db.Model(&model.Device{}).Where("group_id IN ?", ua.Scope.AllowedGroupIDs).Pluck("id", &devIDs)
		if len(devIDs) == 0 {
			OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
			return
		}
		q = q.Where("device_id IN ?", devIDs)
	}
	var total int64
	q.Count(&total)
	var list []model.OtaTask
	q.Order("id DESC").Offset(offset).Limit(pageSize).Find(&list)

	var devs []model.Device
	s.db.Select("id, machine_name, device_name").Find(&devs)
	devMap := make(map[uint]model.Device, len(devs))
	for _, d := range devs {
		devMap[d.ID] = d
	}

	items := make([]gin.H, 0, len(list))
	for _, t := range list {
		d := devMap[t.DeviceID]
		items = append(items, gin.H{
			"id":                t.ID,
			"deviceId":          t.DeviceID,
			"machineName":       d.MachineName,
			"deviceName":        d.DeviceName,
			"releaseId":         t.ReleaseID,
			"targetVersion":     t.TargetVersion,
			"targetVersionCode": t.TargetVersionCode,
			"channel":           t.Channel,
			"phase":             t.Phase,
			"status":            t.Status,
			"errorMessage":      t.ErrorMessage,
			"commandId":         t.CommandID,
			"createdBy":         t.CreatedBy,
			"createdAt":         t.CreatedAt,
			"updatedAt":         t.UpdatedAt,
			"completedAt":       t.CompletedAt,
		})
	}
	OK(c, PageData{Items: items, Total: total, Page: page, PageSize: pageSize})
}

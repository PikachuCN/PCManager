package api

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/pcmanager/pcmanager-server/internal/wechat"
)

// ==================== Agent WeChat Sync Endpoints (/api/v1/agent/wechat/*) ====================

func (s *Server) handleAgentWxSaveDbKey(c *gin.Context) {
	dev := getAgentDevice(c)
	var req struct {
		Account           string `json:"account" binding:"required"`
		AccountDir        string `json:"accountDir"`
		KeyHex            string `json:"keyHex" binding:"required"`
		WeChatVersion     int    `json:"weChatVersion"`
		WeChatFullVersion string `json:"weChatFullVersion"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供 account 和 keyHex")
		return
	}
	rec, err := s.wxSvc.SaveDbKey(dev, req.Account, req.AccountDir, req.KeyHex, req.WeChatVersion, req.WeChatFullVersion)
	if err != nil {
		ServerError(c, "保存密钥失败: "+err.Error())
		return
	}
	OK(c, gin.H{"id": rec.ID, "account": rec.Account, "protected": true})
}

func (s *Server) handleAgentWxGetDbKey(c *gin.Context) {
	dev := getAgentDevice(c)
	account := strings.TrimSpace(c.Query("account"))
	dir := strings.TrimSpace(c.Query("dir"))
	keys, err := s.wxSvc.LookupDbKeys(dev.ID, dev.MachineName, account, dir)
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	var latest any
	if len(keys) > 0 {
		latest = keys[0]
	}
	OK(c, gin.H{"items": keys, "latest": latest})
}

func (s *Server) handleAgentWxSync(c *gin.Context) {
	dev := getAgentDevice(c)
	var p wechat.SyncPayload
	if err := c.ShouldBindJSON(&p); err != nil {
		BadRequest(c, "无效的微信同步数据: "+err.Error())
		return
	}
	res, err := s.wxSvc.SyncContacts(dev, p)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, res)
}

func (s *Server) handleAgentWxMessages(c *gin.Context) {
	var p wechat.IngestMessagesPayload
	if err := c.ShouldBindJSON(&p); err != nil {
		BadRequest(c, "无效的聊天记录数据")
		return
	}
	n, err := s.wxSvc.IngestMessages(p)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{"inserted": n})
}

func (s *Server) handleAgentWxChatRequests(c *gin.Context) {
	dev := getAgentDevice(c)
	accountFilter := strings.TrimSpace(c.Query("account"))

	var accounts []model.WxAccount
	q := s.db.Where("device_id = ?", dev.ID)
	if accountFilter != "" {
		q = q.Where("LOWER(wx_id) = ?", strings.ToLower(accountFilter))
	}
	q.Find(&accounts)

	accIDs := make([]string, 0, len(accounts))
	for _, a := range accounts {
		accIDs = append(accIDs, a.WxId)
	}
	if len(accIDs) == 0 {
		OK(c, gin.H{"items": []any{}})
		return
	}

	var friends []model.WxFriendship
	s.db.Where("account_wx_id IN ? AND is_deleted = ?", accIDs, false).Find(&friends)
	contactToAcc := make(map[string]string, len(friends))
	contactIDs := make([]string, 0, len(friends))
	for _, f := range friends {
		low := strings.ToLower(f.ContactWxId)
		if _, exists := contactToAcc[low]; !exists {
			contactToAcc[low] = f.AccountWxId
			contactIDs = append(contactIDs, f.ContactWxId)
		}
	}
	if len(contactIDs) == 0 {
		OK(c, gin.H{"items": []any{}})
		return
	}

	var requested []model.WxContact
	s.db.Where("wx_id IN ? AND (chat_sync_requested = ? OR media_fetch_requested = ?)", contactIDs, true, true).Find(&requested)

	items := make([]gin.H, 0, len(requested))
	for _, ct := range requested {
		items = append(items, gin.H{
			"contactId":           ct.ID,
			"accountWxId":         contactToAcc[strings.ToLower(ct.WxId)],
			"peerWxId":            ct.WxId,
			"chatSyncRequested":   ct.ChatSyncRequested,
			"chatSyncMedia":       ct.ChatSyncMedia,
			"mediaFetchRequested": ct.MediaFetchRequested,
		})
	}
	OK(c, gin.H{"items": items})
}

func (s *Server) handleAgentWxUploadMedia(c *gin.Context) {
	s.handleAgentWxUploadMediaKind(c, "image")
}

func (s *Server) handleAgentWxUploadVoice(c *gin.Context) {
	s.handleAgentWxUploadMediaKind(c, "voice")
}

func (s *Server) handleAgentWxUploadMediaKind(c *gin.Context, kind string) {
	accountWxID := strings.TrimSpace(c.PostForm("accountWxId"))
	contactWxID := strings.TrimSpace(c.PostForm("contactWxId"))
	if contactWxID == "" {
		contactWxID = strings.TrimSpace(c.PostForm("peerWxId"))
	}
	serverID, _ := strconv.ParseInt(strings.TrimSpace(c.PostForm("serverId")), 10, 64)
	fh, err := c.FormFile("file")
	if err != nil {
		BadRequest(c, "缺少上传文件 file")
		return
	}
	f, err := fh.Open()
	if err != nil {
		ServerError(c, "读取上传文件失败")
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(f, 32*1024*1024))
	_ = f.Close()

	rec, err := s.mediaCache.Save(accountWxID, contactWxID, kind, fh.Filename, serverID, raw)
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, rec)
}

func (s *Server) handleAgentWxUiRoster(c *gin.Context) {
	dev := getAgentDevice(c)
	var req struct {
		Items []wechat.UiRosterItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的名录数据")
		return
	}
	n := s.wxSvc.IngestUiRoster(dev, req.Items)
	OK(c, gin.H{"count": n})
}

func (s *Server) handleAgentWxActivity(c *gin.Context) {
	dev := getAgentDevice(c)
	var req struct {
		Items []wechat.ActivityItem `json:"items"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效的活动数据")
		return
	}
	n := s.wxSvc.IngestActivities(dev, req.Items)
	OK(c, gin.H{"count": n})
}

// ==================== Console Management WeChat Endpoints (/api/v1/wechat/*) ====================

func (s *Server) canAccessContact(scope auth.DataScope, contactWxID string) bool {
	if scope.All {
		return true
	}
	accIDs, _ := auth.AllowedWxAccountIDs(s.db, scope)
	if len(accIDs) == 0 {
		return false
	}
	var cnt int64
	s.db.Model(&model.WxFriendship{}).
		Where("LOWER(contact_wx_id) = ? AND account_wx_id IN ? AND is_deleted = ?", strings.ToLower(contactWxID), accIDs, false).
		Count(&cnt)
	return cnt > 0
}

func (s *Server) handleWxStats(c *gin.Context) {
	ua := getUserAccess(c)
	var accountCount, contactCount, overlapCount, messageCount, keyCount int64

	auth.ApplyGroupScope(s.db.Model(&model.WxAccount{}), ua.Scope, "group_id").Count(&accountCount)
	auth.ApplyGroupScope(s.db.Model(&model.WxDbKey{}), ua.Scope, "group_id").Count(&keyCount)

	accIDs, unrestricted := auth.AllowedWxAccountIDs(s.db, ua.Scope)
	if unrestricted {
		s.db.Model(&model.WxContact{}).Count(&contactCount)
		s.db.Model(&model.WxContact{}).Where("sales_count > 1").Count(&overlapCount)
		s.db.Model(&model.WxMessage{}).Count(&messageCount)
	} else if len(accIDs) > 0 {
		var cIDs []string
		s.db.Model(&model.WxFriendship{}).Where("account_wx_id IN ? AND is_deleted = ?", accIDs, false).Distinct("contact_wx_id").Pluck("contact_wx_id", &cIDs)
		if len(cIDs) > 0 {
			s.db.Model(&model.WxContact{}).Where("wx_id IN ?", cIDs).Count(&contactCount)
			s.db.Model(&model.WxContact{}).Where("wx_id IN ? AND sales_count > 1", cIDs).Count(&overlapCount)
		}
		s.db.Model(&model.WxMessage{}).Where("account_wx_id IN ?", accIDs).Count(&messageCount)
	}

	OK(c, gin.H{
		"accounts":     accountCount,
		"contacts":     contactCount,
		"overlaps":     overlapCount,
		"messages":     messageCount,
		"dbKeys":       keyCount,
		"aiConfigured": s.aiSvc.IsConfigured(),
		"aiModel":      s.aiSvc.ModelName(),
	})
}

func (s *Server) handleWxListAccounts(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)
	q := auth.ApplyGroupScope(s.db.Model(&model.WxAccount{}), ua.Scope, "group_id")
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("wx_id LIKE ? OR alias LIKE ? OR nick_name LIKE ? OR remark LIKE ? OR machine_name LIKE ?", like, like, like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []model.WxAccount
	q.Order("last_sync_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.WxAccount{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleWxUpdateAccount(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的受管号 ID")
		return
	}
	var acc model.WxAccount
	if err := s.db.First(&acc, id).Error; err != nil {
		NotFound(c, "受管微信号不存在")
		return
	}
	if !ua.Scope.CanAccessGroup(acc.GroupID) {
		Forbidden(c, "无权管理该分组的受管微信号")
		return
	}
	var req struct {
		Remark *string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	if req.Remark != nil {
		acc.Remark = strings.TrimSpace(*req.Remark)
		_ = s.db.Model(&acc).Update("remark", acc.Remark).Error
	}
	OK(c, acc)
}

func (s *Server) handleWxDeleteAccount(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的受管号 ID")
		return
	}
	var acc model.WxAccount
	if err := s.db.First(&acc, id).Error; err != nil {
		NotFound(c, "受管微信号不存在")
		return
	}
	if !ua.Scope.CanAccessGroup(acc.GroupID) {
		Forbidden(c, "无权删除该受管微信号")
		return
	}
	aCnt, rCnt, err := s.wxSvc.DeleteAccounts([]uint{id})
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, gin.H{"deletedAccounts": aCnt, "deletedFriendships": rCnt})
}

func (s *Server) handleWxBatchDeleteAccounts(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		BadRequest(c, "请提供要删除的 ID 列表")
		return
	}
	var accs []model.WxAccount
	s.db.Where("id IN ?", req.IDs).Find(&accs)
	allowedIDs := make([]uint, 0, len(accs))
	for _, a := range accs {
		if ua.Scope.CanAccessGroup(a.GroupID) {
			allowedIDs = append(allowedIDs, a.ID)
		}
	}
	aCnt, rCnt, err := s.wxSvc.DeleteAccounts(allowedIDs)
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, gin.H{"deletedAccounts": aCnt, "deletedFriendships": rCnt})
}

func (s *Server) handleWxTriggerSyncContacts(c *gin.Context) {
	s.triggerAccountTunnelAction(c, tunnel.ActionWxSyncContacts)
}

func (s *Server) handleWxTriggerSyncChats(c *gin.Context) {
	s.triggerAccountTunnelAction(c, tunnel.ActionWxSyncMessages)
}

func (s *Server) triggerAccountTunnelAction(c *gin.Context, action string) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的受管号 ID")
		return
	}
	var acc model.WxAccount
	if err := s.db.First(&acc, id).Error; err != nil {
		NotFound(c, "受管微信号不存在")
		return
	}
	if !ua.Scope.CanAccessGroup(acc.GroupID) {
		Forbidden(c, "无权操作该受管微信号")
		return
	}
	if acc.DeviceID == 0 || !s.hub.IsDeviceOnline(acc.DeviceID) {
		BadRequest(c, "关联电脑当前离线，无法立即下发同步指令")
		return
	}
	if err := s.hub.SendEvent(acc.DeviceID, action, map[string]any{
		"accountWxId": acc.WxId,
		"requestedBy": ua.User.Username,
	}); err != nil {
		ServerError(c, "下发同步指令失败: "+err.Error())
		return
	}
	OK(c, gin.H{"dispatched": true, "deviceId": acc.DeviceID, "action": action})
}

func (s *Server) buildContactOwners(contactWxIDs []string, allAccounts map[string]model.WxAccount) map[string][]gin.H {
	if len(contactWxIDs) == 0 {
		return map[string][]gin.H{}
	}
	var friends []model.WxFriendship
	s.db.Where("contact_wx_id IN ? AND is_deleted = ?", contactWxIDs, false).Find(&friends)
	out := make(map[string][]gin.H)
	for _, f := range friends {
		key := strings.ToLower(f.ContactWxId)
		a := allAccounts[strings.ToLower(f.AccountWxId)]
		out[key] = append(out[key], gin.H{
			"accountWxId":  f.AccountWxId,
			"accountNick":  a.NickName,
			"accountAlias": a.Alias,
			"sales":        a.Remark,
			"remark":       f.Remark,
			"remarkPhone":  f.RemarkPhone,
			"labels":       f.Labels,
			"source":       f.Source,
		})
	}
	return out
}

func (s *Server) loadAccountLookup() map[string]model.WxAccount {
	var accounts []model.WxAccount
	s.db.Find(&accounts)
	m := make(map[string]model.WxAccount, len(accounts))
	for _, a := range accounts {
		m[strings.ToLower(a.WxId)] = a
	}
	return m
}

func (s *Server) handleWxListContacts(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)

	q := s.db.Model(&model.WxContact{})

	// Enforce DataScope group-level isolation on WeChat contacts
	accIDs, unrestricted := auth.AllowedWxAccountIDs(s.db, ua.Scope)
	if !unrestricted {
		if len(accIDs) == 0 {
			OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
			return
		}
		var allowedContactIDs []string
		s.db.Model(&model.WxFriendship{}).
			Where("account_wx_id IN ? AND is_deleted = ?", accIDs, false).
			Distinct("contact_wx_id").
			Pluck("contact_wx_id", &allowedContactIDs)
		if len(allowedContactIDs) == 0 {
			OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
			return
		}
		q = q.Where("wx_id IN ?", allowedContactIDs)
	}

	if strings.EqualFold(c.Query("overlap"), "true") || strings.EqualFold(c.Query("overlapOnly"), "true") {
		q = q.Where("sales_count > 1")
	}
	if lv := strings.TrimSpace(c.Query("level")); lv != "" {
		q = q.Where("level = ?", lv)
	}
	if accFilter := strings.TrimSpace(c.Query("account")); accFilter != "" {
		var cIDs []string
		s.db.Model(&model.WxFriendship{}).
			Where("LOWER(account_wx_id) = ? AND is_deleted = ?", strings.ToLower(accFilter), false).
			Pluck("contact_wx_id", &cIDs)
		if len(cIDs) == 0 {
			OK(c, PageData{Items: []any{}, Total: 0, Page: page, PageSize: pageSize})
			return
		}
		q = q.Where("wx_id IN ?", cIDs)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("nick_name LIKE ? OR alias LIKE ? OR wx_id LIKE ? OR phone LIKE ? OR manage_remark LIKE ? OR manage_tags LIKE ?",
			like, like, like, like, like, like)
	}

	var total int64
	q.Count(&total)

	var contacts []model.WxContact
	q.Order("sales_count DESC, updated_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&contacts)

	cWxIDs := make([]string, 0, len(contacts))
	for _, ct := range contacts {
		cWxIDs = append(cWxIDs, ct.WxId)
	}
	accLookup := s.loadAccountLookup()
	ownerMap := s.buildContactOwners(cWxIDs, accLookup)

	items := make([]gin.H, 0, len(contacts))
	for _, ct := range contacts {
		owners := ownerMap[strings.ToLower(ct.WxId)]
		if owners == nil {
			owners = []gin.H{}
		}
		items = append(items, gin.H{
			"id":                  ct.ID,
			"wxId":                ct.WxId,
			"alias":               ct.Alias,
			"nickName":            ct.NickName,
			"avatar":              ct.Avatar,
			"gender":              ct.Gender,
			"genderText":          wechat.GenderText(ct.Gender),
			"country":             ct.Country,
			"province":            ct.Province,
			"city":                ct.City,
			"signature":           ct.Signature,
			"phone":               ct.Phone,
			"contactType":         ct.ContactType,
			"salesCount":          ct.SalesCount,
			"isOverlap":           ct.SalesCount > 1,
			"level":               ct.Level,
			"manageRemark":        ct.ManageRemark,
			"manageTags":          ct.ManageTags,
			"chatSyncRequested":   ct.ChatSyncRequested,
			"chatSyncedAt":        ct.ChatSyncedAt,
			"mediaFileCount":      ct.MediaFileCount,
			"mediaBytes":          ct.MediaBytes,
			"mediaFetchRequested": ct.MediaFetchRequested,
			"mediaCachedCount":    ct.MediaCachedCount,
			"accounts":            owners,
			"firstSeenAt":         ct.FirstSeenAt,
			"lastSeenAt":          ct.LastSeenAt,
			"updatedAt":           ct.UpdatedAt,
		})
	}
	OK(c, PageData{Items: items, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleWxCreateContact(c *gin.Context) {
	var req struct {
		WxId         string `json:"wxId" binding:"required"`
		Alias        string `json:"alias"`
		NickName     string `json:"nickName"`
		Phone        string `json:"phone"`
		Level        string `json:"level"`
		ManageRemark string `json:"manageRemark"`
		ManageTags   string `json:"manageTags"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供客户原始 wxId")
		return
	}
	now := time.Now().UTC()
	ct := &model.WxContact{
		WxId:         strings.TrimSpace(req.WxId),
		Alias:        strings.TrimSpace(req.Alias),
		NickName:     strings.TrimSpace(req.NickName),
		Phone:        strings.TrimSpace(req.Phone),
		ContactType:  wechat.ClassifyContactType(req.WxId),
		Level:        strings.TrimSpace(req.Level),
		ManageRemark: strings.TrimSpace(req.ManageRemark),
		ManageTags:   strings.TrimSpace(req.ManageTags),
		FirstSeenAt:  now,
		LastSeenAt:   now,
		UpdatedAt:    now,
	}
	if err := s.db.Create(ct).Error; err != nil {
		BadRequest(c, "创建客户失败（wxId 可能已存在）: "+err.Error())
		return
	}
	OK(c, ct)
}

func (s *Server) handleWxGetContact(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权查看该客户")
		return
	}

	accLookup := s.loadAccountLookup()
	owners := s.buildContactOwners([]string{ct.WxId}, accLookup)[strings.ToLower(ct.WxId)]
	if owners == nil {
		owners = []gin.H{}
	}
	var rawFriends []model.WxFriendship
	s.db.Where("LOWER(contact_wx_id) = ? AND is_deleted = ?", strings.ToLower(ct.WxId), false).Find(&rawFriends)
	friendships := make([]gin.H, 0, len(rawFriends))
	for _, f := range rawFriends {
		a := accLookup[strings.ToLower(f.AccountWxId)]
		friendships = append(friendships, gin.H{
			"id":             f.ID,
			"accountWxId":    f.AccountWxId,
			"contactWxId":    f.ContactWxId,
			"accountNick":    a.NickName,
			"accountAlias":   a.Alias,
			"accountMachine": a.MachineName,
			"accountRemark":  a.Remark,
			"remark":         f.Remark,
			"remarkPhone":    f.RemarkPhone,
			"description":    f.Description,
			"labels":         f.Labels,
			"source":         f.Source,
			"updatedAt":      f.UpdatedAt,
		})
	}

	var history []model.WxIdentityHistory
	s.db.Where("LOWER(wx_id) = ?", strings.ToLower(ct.WxId)).Order("id DESC").Find(&history)
	histOut := make([]gin.H, 0, len(history))
	for _, h := range history {
		histOut = append(histOut, gin.H{
			"id":         h.ID,
			"wxId":       h.WxId,
			"field":      h.Field,
			"oldValue":   h.OldValue,
			"newValue":   h.NewValue,
			"observedBy": h.ObservedBy,
			"createdAt":  h.CreatedAt,
			"changedAt":  h.CreatedAt,
		})
	}
	OK(c, gin.H{
		"contact":     ct,
		"accounts":    owners,
		"friendships": friendships,
		"history":     histOut,
	})
}

func (s *Server) handleWxUpdateContact(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权编辑该客户")
		return
	}
	var req struct {
		Level        *string `json:"level"`
		ManageRemark *string `json:"manageRemark"`
		ManageTags   *string `json:"manageTags"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "无效参数")
		return
	}
	updates := map[string]any{
		"updated_at": time.Now().UTC(),
	}
	if req.Level != nil {
		updates["level"] = strings.TrimSpace(*req.Level)
	}
	if req.ManageRemark != nil {
		updates["manage_remark"] = strings.TrimSpace(*req.ManageRemark)
	}
	if req.ManageTags != nil {
		updates["manage_tags"] = strings.TrimSpace(*req.ManageTags)
	}
	_ = s.db.Model(&model.WxContact{}).Where("id = ?", ct.ID).UpdateColumns(updates).Error
	_ = s.db.First(&ct, ct.ID).Error
	OK(c, ct)
}

func (s *Server) handleWxDeleteContact(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权删除该客户")
		return
	}
	cCnt, rCnt, err := s.wxSvc.DeleteContacts([]uint{id})
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, gin.H{"deletedContacts": cCnt, "deletedFriendships": rCnt})
}

func (s *Server) handleWxBatchDeleteContacts(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		BadRequest(c, "请提供客户 ID 列表")
		return
	}
	var targets []model.WxContact
	s.db.Where("id IN ?", req.IDs).Find(&targets)
	allowedIDs := make([]uint, 0, len(targets))
	for _, ct := range targets {
		if s.canAccessContact(ua.Scope, ct.WxId) {
			allowedIDs = append(allowedIDs, ct.ID)
		}
	}
	cCnt, rCnt, err := s.wxSvc.DeleteContacts(allowedIDs)
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, gin.H{"deletedContacts": cCnt, "deletedFriendships": rCnt})
}

func (s *Server) handleWxBatchUpdateContacts(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		IDs        []uint  `json:"ids" binding:"required"`
		Level      *string `json:"level"`
		ManageTags *string `json:"manageTags"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		BadRequest(c, "请提供客户 ID 列表")
		return
	}
	var targets []model.WxContact
	s.db.Where("id IN ?", req.IDs).Find(&targets)
	allowedIDs := make([]uint, 0, len(targets))
	for _, ct := range targets {
		if s.canAccessContact(ua.Scope, ct.WxId) {
			allowedIDs = append(allowedIDs, ct.ID)
		}
	}
	n, err := s.wxSvc.BatchUpdateContacts(allowedIDs, req.Level, req.ManageTags)
	if err != nil {
		ServerError(c, err.Error())
		return
	}
	OK(c, gin.H{"updated": n})
}

func (s *Server) handleWxContactMessages(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权查看该客户聊天记录")
		return
	}
	limit := 200
	if l, err := strconv.Atoi(c.Query("take")); err == nil && l > 0 && l <= 1000 {
		limit = l
	}
	q := s.db.Where("LOWER(peer_wx_id) = ?", strings.ToLower(ct.WxId))
	if !ua.Scope.All {
		accIDs, _ := auth.AllowedWxAccountIDs(s.db, ua.Scope)
		if len(accIDs) == 0 {
			OK(c, gin.H{
				"contact":  ct,
				"messages": []any{},
				"total":    0,
			})
			return
		}
		q = q.Where("account_wx_id IN ?", accIDs)
	}
	var msgs []model.WxMessage
	q.Order("msg_time DESC, id DESC").Limit(limit).Find(&msgs)
	// Return chronological order for chat UI
	sort.Slice(msgs, func(i, j int) bool {
		if msgs[i].MsgTime.Equal(msgs[j].MsgTime) {
			return msgs[i].ID < msgs[j].ID
		}
		return msgs[i].MsgTime.Before(msgs[j].MsgTime)
	})
	accLookup := s.loadAccountLookup()
	msgOut := make([]gin.H, 0, len(msgs))
	for _, m := range msgs {
		a := accLookup[strings.ToLower(m.AccountWxId)]
		msgOut = append(msgOut, gin.H{
			"id":          m.ID,
			"serverId":    m.ServerId,
			"accountWxId": m.AccountWxId,
			"peerWxId":    m.PeerWxId,
			"accountNick": a.NickName,
			"msgType":     m.MsgType,
			"isSender":    m.IsSender,
			"content":     m.Content,
			"msgTime":     m.MsgTime,
		})
	}
	OK(c, gin.H{
		"contact":  ct,
		"messages": msgOut,
		"total":    len(msgOut),
	})
}

func (s *Server) handleWxRequestChatSync(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权操作该客户")
		return
	}
	includeMedia := strings.EqualFold(c.Query("includeMedia"), "true")
	var body struct {
		IncludeMedia *bool `json:"includeMedia"`
	}
	if err := c.ShouldBindJSON(&body); err == nil && body.IncludeMedia != nil {
		includeMedia = *body.IncludeMedia
	}
	_ = s.db.Model(&model.WxContact{}).Where("id = ?", ct.ID).UpdateColumns(map[string]any{
		"chat_sync_requested": true,
		"chat_sync_media":     includeMedia,
	}).Error

	// Push immediate RPC to online devices owning this contact
	var friends []model.WxFriendship
	s.db.Where("LOWER(contact_wx_id) = ? AND is_deleted = ?", strings.ToLower(ct.WxId), false).Find(&friends)
	pushed := 0
	for _, f := range friends {
		var acc model.WxAccount
		if err := s.db.Where("LOWER(wx_id) = ?", strings.ToLower(f.AccountWxId)).First(&acc).Error; err == nil {
			if acc.DeviceID > 0 && s.hub.IsDeviceOnline(acc.DeviceID) {
				if err := s.hub.SendEvent(acc.DeviceID, tunnel.ActionWxSyncMessages, map[string]any{
					"accountWxId":  acc.WxId,
					"peerWxId":     ct.WxId,
					"includeMedia": includeMedia,
				}); err == nil {
					pushed++
				}
			}
		}
	}
	OK(c, gin.H{"requested": true, "pushedDevices": pushed})
}

func (s *Server) handleWxRequestMediaFetch(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权操作该客户")
		return
	}
	_ = s.db.Model(&model.WxContact{}).Where("id = ?", ct.ID).UpdateColumn("media_fetch_requested", true).Error
	OK(c, gin.H{"requested": true})
}

func (s *Server) handleWxContactMedia(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的客户 ID")
		return
	}
	var ct model.WxContact
	if err := s.db.First(&ct, id).Error; err != nil {
		NotFound(c, "客户不存在")
		return
	}
	if !s.canAccessContact(ua.Scope, ct.WxId) {
		Forbidden(c, "无权查看该客户媒体文件")
		return
	}
	var items []model.WxMediaCache
	s.db.Where("LOWER(contact_wx_id) = ? AND expires_at > ?", strings.ToLower(ct.WxId), time.Now().UTC()).
		Order("id DESC").Find(&items)
	images := make([]gin.H, 0)
	voices := make([]gin.H, 0)
	for _, it := range items {
		urlPath := fmt.Sprintf("/api/v1/wechat/media/%d", it.ID)
		entry := gin.H{
			"id":        it.ID,
			"name":      it.FileName,
			"fileName":  it.FileName,
			"svrId":     it.ServerId,
			"serverId":  it.ServerId,
			"mediaType": it.MediaType,
			"mimeType":  it.MimeType,
			"url":       urlPath,
			"size":      it.FileSize,
			"fileSize":  it.FileSize,
			"createdAt": it.CreatedAt,
		}
		if it.MediaType == "voice" || strings.HasPrefix(it.MimeType, "audio/") {
			voices = append(voices, entry)
		} else {
			images = append(images, entry)
		}
	}
	OK(c, gin.H{
		"images":         images,
		"voices":         voices,
		"items":          items,
		"fetchRequested": ct.MediaFetchRequested,
		"fetchedAt":      ct.MediaFetchedAt,
	})
}

func (s *Server) handleWxServeMedia(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的媒体 ID")
		return
	}
	var rec model.WxMediaCache
	if err := s.db.First(&rec, id).Error; err != nil {
		NotFound(c, "媒体缓存不存在或已过期")
		return
	}
	if !s.canAccessContact(ua.Scope, rec.ContactWxId) {
		Forbidden(c, "无权访问该媒体文件")
		return
	}
	raw, err := os.ReadFile(rec.FilePath)
	if err != nil {
		NotFound(c, "媒体文件已被清理")
		return
	}
	mime := rec.MimeType
	if mime == "" {
		mime = wechat.ResolveMediaMime(rec.FileName, raw)
	}
	c.Header("Cache-Control", "private, max-age=3600")
	c.Data(http.StatusOK, mime, raw)
}

func (s *Server) handleWxChatFeed(c *gin.Context) {
	ua := getUserAccess(c)
	limit := 100
	if l, err := strconv.Atoi(c.Query("take")); err == nil && l > 0 && l <= 500 {
		limit = l
	}
	q := s.db.Model(&model.WxMessage{})
	if !ua.Scope.All {
		accIDs, _ := auth.AllowedWxAccountIDs(s.db, ua.Scope)
		if len(accIDs) == 0 {
			OK(c, []any{})
			return
		}
		q = q.Where("account_wx_id IN ?", accIDs)
	}
	var msgs []model.WxMessage
	q.Order("msg_time DESC, id DESC").Limit(limit).Find(&msgs)
	if msgs == nil {
		msgs = []model.WxMessage{}
	}
	OK(c, msgs)
}

// POST /api/v1/wechat/chat-summary — OpenAI-compatible chat summary with graceful unconfigured response.
func (s *Server) handleWxChatSummary(c *gin.Context) {
	ua := getUserAccess(c)
	if !s.aiSvc.IsConfigured() {
		OK(c, gin.H{
			"configured": false,
			"model":      s.aiSvc.ModelName(),
			"summary":    "",
			"message":    "AI 会话概览功能尚未配置，请在服务端配置 PCM_AI_API_KEY（以及可选 PCM_AI_BASE_URL / PCM_AI_MODEL）后启用。",
		})
		return
	}

	var req struct {
		ContactID   uint   `json:"contactId"`
		WxId        string `json:"wxId"`
		AccountWxId string `json:"accountWxId"`
		Hours       int    `json:"hours"`
		Limit       int    `json:"limit"`
		MaxSessions int    `json:"maxSessions"`
	}
	_ = c.ShouldBindJSON(&req)
	if req.Hours <= 0 {
		req.Hours = 24
	}
	if req.Limit <= 0 || req.Limit > 500 {
		req.Limit = 400
	}
	if req.MaxSessions <= 0 {
		req.MaxSessions = 15
	}

	since := time.Now().UTC().Add(-time.Duration(req.Hours) * time.Hour)
	q := s.db.Where("msg_time >= ?", since)
	if !ua.Scope.All {
		accIDs, _ := auth.AllowedWxAccountIDs(s.db, ua.Scope)
		if len(accIDs) == 0 {
			OK(c, gin.H{"configured": true, "model": s.aiSvc.ModelName(), "summary": "当前权限范围内暂无近期聊天记录。"})
			return
		}
		q = q.Where("account_wx_id IN ?", accIDs)
	}
	if req.ContactID > 0 {
		var ct model.WxContact
		if err := s.db.First(&ct, req.ContactID).Error; err == nil {
			q = q.Where("LOWER(peer_wx_id) = ?", strings.ToLower(ct.WxId))
		}
	} else if strings.TrimSpace(req.WxId) != "" {
		q = q.Where("LOWER(peer_wx_id) = ?", strings.ToLower(strings.TrimSpace(req.WxId)))
	}
	if strings.TrimSpace(req.AccountWxId) != "" {
		q = q.Where("LOWER(account_wx_id) = ?", strings.ToLower(strings.TrimSpace(req.AccountWxId)))
	}

	var msgs []model.WxMessage
	q.Order("msg_time ASC").Limit(req.Limit).Find(&msgs)
	if len(msgs) == 0 {
		OK(c, gin.H{
			"configured": true,
			"model":      s.aiSvc.ModelName(),
			"summary":    fmt.Sprintf("最近 %d 小时内暂无已同步的聊天记录可供总结。", req.Hours),
		})
		return
	}

	var sb strings.Builder
	for _, m := range msgs {
		dir := "客户"
		if m.IsSender {
			dir = "销售"
		}
		sb.WriteString(fmt.Sprintf("[%s] (%s -> %s) %s: %s\n",
			m.MsgTime.Format("01-02 15:04"), m.AccountWxId, m.PeerWxId, dir, m.Content))
	}

	sysPrompt := "你是企业销售数字资产分析助手。请用简洁中文按要点总结以下微信客户沟通记录：1. 核心业务进展与成交意向；2. 客户痛点与待跟进事项；3. 潜在风险或异常提醒。"
	summary, err := s.aiSvc.Summarize(c.Request.Context(), sysPrompt, sb.String())
	if err != nil {
		ServerError(c, "生成 AI 会话摘要失败: "+err.Error())
		return
	}
	OK(c, gin.H{
		"configured":   true,
		"model":        s.aiSvc.ModelName(),
		"messageCount": len(msgs),
		"summary":      summary,
	})
}

func (s *Server) handleWxListUiContacts(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)
	q := auth.ApplyGroupScope(s.db.Model(&model.WxUiContact{}), ua.Scope, "group_id")
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("display_name LIKE ? OR machine_name LIKE ? OR category LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []model.WxUiContact
	q.Order("last_seen_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.WxUiContact{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleWxBatchDeleteUiContacts(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		BadRequest(c, "请提供 ID 列表")
		return
	}
	res := auth.ApplyGroupScope(s.db.Where("id IN ?", req.IDs), ua.Scope, "group_id").Delete(&model.WxUiContact{})
	OK(c, gin.H{"deleted": res.RowsAffected})
}

func (s *Server) handleWxClearUiContacts(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		MachineName string `json:"machineName"`
	}
	_ = c.ShouldBindJSON(&req)
	q := auth.ApplyGroupScope(s.db.Model(&model.WxUiContact{}), ua.Scope, "group_id")
	if strings.TrimSpace(req.MachineName) != "" {
		q = q.Where("machine_name = ?", strings.TrimSpace(req.MachineName))
	} else {
		q = q.Where("1 = 1")
	}
	res := q.Delete(&model.WxUiContact{})
	OK(c, gin.H{"deleted": res.RowsAffected})
}

func (s *Server) handleWxListActivities(c *gin.Context) {
	ua := getUserAccess(c)
	page, pageSize, offset := parsePagination(c)
	q := auth.ApplyGroupScope(s.db.Model(&model.WxActivity{}), ua.Scope, "group_id")
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("chat LIKE ? OR window_title LIKE ? OR machine_name LIKE ?", like, like, like)
	}
	var total int64
	q.Count(&total)
	var list []model.WxActivity
	q.Order("created_at DESC, id DESC").Offset(offset).Limit(pageSize).Find(&list)
	if list == nil {
		list = []model.WxActivity{}
	}
	OK(c, PageData{Items: list, Total: total, Page: page, PageSize: pageSize})
}

func (s *Server) handleWxBatchDeleteActivities(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		IDs []uint `json:"ids" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.IDs) == 0 {
		BadRequest(c, "请提供 ID 列表")
		return
	}
	res := auth.ApplyGroupScope(s.db.Where("id IN ?", req.IDs), ua.Scope, "group_id").Delete(&model.WxActivity{})
	OK(c, gin.H{"deleted": res.RowsAffected})
}

func (s *Server) handleWxClearActivities(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		MachineName string `json:"machineName"`
	}
	_ = c.ShouldBindJSON(&req)
	q := auth.ApplyGroupScope(s.db.Model(&model.WxActivity{}), ua.Scope, "group_id")
	if strings.TrimSpace(req.MachineName) != "" {
		q = q.Where("machine_name = ?", strings.TrimSpace(req.MachineName))
	} else {
		q = q.Where("1 = 1")
	}
	res := q.Delete(&model.WxActivity{})
	OK(c, gin.H{"deleted": res.RowsAffected})
}

func (s *Server) handleWxListDbKeys(c *gin.Context) {
	ua := getUserAccess(c)
	var rows []model.WxDbKey
	auth.ApplyGroupScope(s.db.Model(&model.WxDbKey{}), ua.Scope, "group_id").Order("updated_at DESC").Find(&rows)
	items := make([]gin.H, 0, len(rows))
	for _, r := range rows {
		masked := s.wxSvc.MaskKey(r.KeyHex)
		isEnc := strings.HasPrefix(r.KeyHex, "enc:v1:")
		items = append(items, gin.H{
			"id":                r.ID,
			"account":           r.Account,
			"deviceId":          r.DeviceID,
			"groupId":           r.GroupID,
			"machineName":       r.MachineName,
			"accountDir":        r.AccountDir,
			"keyMask":           masked,
			"keyMasked":         masked,
			"encrypted":         isEnc,
			"protected":         isEnc,
			"weChatVersion":     r.WeChatVersion,
			"weChatFullVersion": r.WeChatFullVersion,
			"createdAt":         r.CreatedAt,
			"updatedAt":         r.UpdatedAt,
		})
	}
	OK(c, items)
}

// ==================== CRM Compatibility Endpoints (/api/crm/*, PCAssistant CRM-API.md) ====================

func (s *Server) projectCrmContact(c model.WxContact, accLookup map[string]model.WxAccount, ownerMap map[string][]gin.H) gin.H {
	owners := ownerMap[strings.ToLower(c.WxId)]
	if owners == nil {
		owners = []gin.H{}
	}
	return gin.H{
		"wxId":         c.WxId,
		"alias":        c.Alias,
		"nickName":     c.NickName,
		"avatar":       c.Avatar,
		"gender":       c.Gender,
		"genderText":   wechat.GenderText(c.Gender),
		"country":      c.Country,
		"province":     c.Province,
		"city":         c.City,
		"signature":    c.Signature,
		"phone":        c.Phone,
		"contactType":  c.ContactType,
		"level":        c.Level,
		"manageRemark": c.ManageRemark,
		"manageTags":   c.ManageTags,
		"salesCount":   c.SalesCount,
		"isOverlap":    c.SalesCount > 1,
		"accounts":     owners,
		"firstSeenAt":  c.FirstSeenAt,
		"lastSeenAt":   c.LastSeenAt,
		"updatedAt":    c.UpdatedAt,
	}
}

func parseFlexibleISO(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, false
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// GET /api/crm/contacts
func (s *Server) handleCrmListContacts(c *gin.Context) {
	page := 1
	pageSize := 100
	if p, err := strconv.Atoi(c.Query("page")); err == nil && p > 0 {
		page = p
	}
	if ps, err := strconv.Atoi(c.Query("pageSize")); err == nil && ps > 0 {
		pageSize = ps
		if pageSize > 500 {
			pageSize = 500
		}
	}

	q := s.db.Model(&model.WxContact{})
	if strings.EqualFold(c.Query("overlap"), "true") || strings.EqualFold(c.Query("overlapOnly"), "true") {
		q = q.Where("sales_count > 1")
	}
	if lv := strings.TrimSpace(c.Query("level")); lv != "" {
		q = q.Where("LOWER(level) = ?", strings.ToLower(lv))
	}
	if acc := strings.TrimSpace(c.Query("account")); acc != "" {
		var cIDs []string
		s.db.Model(&model.WxFriendship{}).
			Where("LOWER(account_wx_id) = ? AND is_deleted = ?", strings.ToLower(acc), false).
			Pluck("contact_wx_id", &cIDs)
		if len(cIDs) == 0 {
			c.JSON(http.StatusOK, gin.H{"ok": true, "total": 0, "page": page, "pageSize": pageSize, "returned": 0, "items": []any{}})
			return
		}
		q = q.Where("wx_id IN ?", cIDs)
	}
	if since, ok := parseFlexibleISO(c.Query("updatedSince")); ok {
		q = q.Where("updated_at >= ?", since)
	}
	if kw := strings.TrimSpace(c.Query("keyword")); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("nick_name LIKE ? OR alias LIKE ? OR wx_id LIKE ? OR phone LIKE ?", like, like, like, like)
	}

	var total int64
	q.Count(&total)

	var contacts []model.WxContact
	q.Order("updated_at DESC, last_seen_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&contacts)

	cIDs := make([]string, 0, len(contacts))
	for _, ct := range contacts {
		cIDs = append(cIDs, ct.WxId)
	}
	accLookup := s.loadAccountLookup()
	ownerMap := s.buildContactOwners(cIDs, accLookup)

	items := make([]gin.H, 0, len(contacts))
	for _, ct := range contacts {
		items = append(items, s.projectCrmContact(ct, accLookup, ownerMap))
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":       true,
		"total":    total,
		"page":     page,
		"pageSize": pageSize,
		"returned": len(items),
		"items":    items,
	})
}

// GET /api/crm/contacts/:wxid
func (s *Server) handleCrmGetContact(c *gin.Context) {
	wxID := strings.TrimSpace(c.Param("wxid"))
	var ct model.WxContact
	if err := s.db.Where("LOWER(wx_id) = ?", strings.ToLower(wxID)).First(&ct).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "error": "未找到该客户"})
		return
	}
	accLookup := s.loadAccountLookup()
	ownerMap := s.buildContactOwners([]string{ct.WxId}, accLookup)

	var history []model.WxIdentityHistory
	s.db.Where("LOWER(wx_id) = ?", strings.ToLower(ct.WxId)).Order("id DESC").Find(&history)
	histOut := make([]gin.H, 0, len(history))
	for _, h := range history {
		histOut = append(histOut, gin.H{
			"field":      h.Field,
			"oldValue":   h.OldValue,
			"newValue":   h.NewValue,
			"observedBy": h.ObservedBy,
			"changedAt":  h.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"ok":      true,
		"contact": s.projectCrmContact(ct, accLookup, ownerMap),
		"history": histOut,
	})
}

// PUT /api/crm/contacts/:wxid
func (s *Server) handleCrmUpdateContact(c *gin.Context) {
	wxID := strings.TrimSpace(c.Param("wxid"))
	var ct model.WxContact
	if err := s.db.Where("LOWER(wx_id) = ?", strings.ToLower(wxID)).First(&ct).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"ok": false, "error": "未找到该客户"})
		return
	}
	var req struct {
		Level        *string `json:"level"`
		ManageRemark *string `json:"manageRemark"`
		ManageTags   *string `json:"manageTags"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"ok": false, "error": "无效的 JSON 请求体"})
		return
	}
	updates := map[string]any{
		"updated_at": time.Now().UTC(),
	}
	if req.Level != nil {
		updates["level"] = strings.TrimSpace(*req.Level)
	}
	if req.ManageRemark != nil {
		updates["manage_remark"] = strings.TrimSpace(*req.ManageRemark)
	}
	if req.ManageTags != nil {
		updates["manage_tags"] = strings.TrimSpace(*req.ManageTags)
	}
	_ = s.db.Model(&model.WxContact{}).Where("id = ?", ct.ID).UpdateColumns(updates).Error

	_ = s.db.Create(&model.AuditLog{
		Username:   "(CRM)",
		Action:     "PUT /api/crm/contacts/:wxid",
		Resource:   "crm",
		ResourceID: ct.WxId,
		Method:     http.MethodPut,
		Path:       c.Request.URL.Path,
		StatusCode: http.StatusOK,
		ClientIP:   c.ClientIP(),
		CreatedAt:  time.Now().UTC(),
	}).Error

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// GET /api/crm/accounts
func (s *Server) handleCrmListAccounts(c *gin.Context) {
	var accounts []model.WxAccount
	s.db.Order("last_sync_at DESC, id DESC").Find(&accounts)
	items := make([]gin.H, 0, len(accounts))
	for _, a := range accounts {
		items = append(items, gin.H{
			"wxId":          a.WxId,
			"alias":         a.Alias,
			"nickName":      a.NickName,
			"sales":         a.Remark,
			"friendCount":   a.FriendCount,
			"weChatVersion": a.WeChatVersion,
			"lastSyncAt":    a.LastSyncAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"ok": true, "items": items})
}

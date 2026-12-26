package api

import (
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/model"
)

func (s *Server) handleBootstrapStatus(c *gin.Context) {
	var admin model.User
	needsChange := false
	if err := s.db.Where("username = ? AND status = 1", "admin").First(&admin).Error; err == nil {
		if !admin.PasswordChanged && auth.VerifyPassword("admin123", admin.PasswordHash) {
			needsChange = true
		}
	}

	latestURL := ""
	if rel, err := s.otaSvc.PickActiveRelease("stable", "amd64"); err == nil && rel != nil {
		latestURL = externalBaseURL(c, s.cfg.Server.ExternalURL) + "/api/v1/agent/releases/download-latest"
	}

	data := gin.H{
		"needsPasswordChange":     needsChange,
		"defaultUsername":         "",
		"defaultPasswordHint":     "",
		"latestClientDownloadUrl": latestURL,
		"agentBrandName":          s.getAgentBrandName(),
	}
	if needsChange {
		data["defaultUsername"] = "admin"
		data["defaultPasswordHint"] = "admin123"
	}
	OK(c, data)
}

func (s *Server) handleLogin(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供用户名和密码")
		return
	}

	var user model.User
	if err := s.db.Where("username = ?", strings.TrimSpace(req.Username)).First(&user).Error; err != nil {
		Unauthorized(c, "用户名或密码错误")
		return
	}
	if user.Status != 1 {
		Forbidden(c, "该账号已被禁用")
		return
	}
	if !auth.VerifyPassword(req.Password, user.PasswordHash) {
		Unauthorized(c, "用户名或密码错误")
		return
	}

	s.issueLoginResponse(c, &user)
}

func (s *Server) issueLoginResponse(c *gin.Context, user *model.User) {
	token, expiresAt, err := s.jwt.Generate(user.ID, user.Username, user.IsSuperAdmin)
	if err != nil {
		ServerError(c, "签发登录令牌失败")
		return
	}

	now := time.Now().UTC()
	_ = s.db.Model(&model.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"last_login_at": now,
		"last_login_ip": c.ClientIP(),
	}).Error

	access, err := auth.LoadUserAccess(s.db, user.ID)
	if err != nil {
		ServerError(c, "加载用户权限失败")
		return
	}

	roleCodes := make([]string, 0, len(access.Roles))
	for _, r := range access.Roles {
		roleCodes = append(roleCodes, r.Code)
	}

	OK(c, gin.H{
		"token":     token,
		"expiresAt": expiresAt,
		"user": gin.H{
			"id":                  user.ID,
			"username":            user.Username,
			"displayName":         user.DisplayName,
			"email":               user.Email,
			"phone":               user.Phone,
			"isSuperAdmin":        user.IsSuperAdmin,
			"needsPasswordChange": !user.PasswordChanged && user.Username == "admin" && auth.VerifyPassword("admin123", user.PasswordHash),
			"roles":               roleCodes,
			"permissions":         access.PermList,
			"dataScope": gin.H{
				"all":             access.Scope.All,
				"allowedGroupIds": access.Scope.AllowedGroupIDs,
			},
		},
	})
}

func (s *Server) handleMe(c *gin.Context) {
	ua := getUserAccess(c)
	roleCodes := make([]string, 0, len(ua.Roles))
	for _, r := range ua.Roles {
		roleCodes = append(roleCodes, r.Code)
	}
	OK(c, gin.H{
		"id":                  ua.User.ID,
		"username":            ua.User.Username,
		"displayName":         ua.User.DisplayName,
		"email":               ua.User.Email,
		"phone":               ua.User.Phone,
		"isSuperAdmin":        ua.User.IsSuperAdmin,
		"needsPasswordChange": !ua.User.PasswordChanged && ua.User.Username == "admin" && auth.VerifyPassword("admin123", ua.User.PasswordHash),
		"roles":               roleCodes,
		"permissions":         ua.PermList,
		"dataScope": gin.H{
			"all":             ua.Scope.All,
			"allowedGroupIds": ua.Scope.AllowedGroupIDs,
		},
	})
}

func (s *Server) handleChangePassword(c *gin.Context) {
	ua := getUserAccess(c)
	var req struct {
		OldPassword string `json:"oldPassword" binding:"required"`
		NewPassword string `json:"newPassword" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		BadRequest(c, "请提供旧密码和新密码")
		return
	}
	if len(req.NewPassword) < 6 {
		BadRequest(c, "新密码长度不能少于 6 位")
		return
	}
	if !auth.VerifyPassword(req.OldPassword, ua.User.PasswordHash) {
		BadRequest(c, "原密码不正确")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		ServerError(c, "密码加密失败")
		return
	}
	if err := s.db.Model(&model.User{}).Where("id = ?", ua.User.ID).Updates(map[string]any{
		"password_hash":    hash,
		"password_changed": true,
	}).Error; err != nil {
		ServerError(c, "保存密码失败")
		return
	}
	OKMsg(c, "密码修改成功", gin.H{"passwordChanged": true})
}

func (s *Server) handleListMyPasskeys(c *gin.Context) {
	ua := getUserAccess(c)
	var list []model.UserPasskey
	s.db.Where("user_id = ?", ua.User.ID).Order("id DESC").Find(&list)
	if list == nil {
		list = []model.UserPasskey{}
	}
	OK(c, list)
}

func (s *Server) handleDeleteMyPasskey(c *gin.Context) {
	ua := getUserAccess(c)
	id, ok := parseUintParam(c, "id")
	if !ok {
		BadRequest(c, "无效的 Passkey ID")
		return
	}
	res := s.db.Where("id = ? AND user_id = ?", id, ua.User.ID).Delete(&model.UserPasskey{})
	if res.RowsAffected == 0 {
		NotFound(c, "Passkey 不存在")
		return
	}
	OK(c, gin.H{"deleted": true})
}

func (s *Server) handlePasskeyRegisterBegin(c *gin.Context) {
	if s.passkeys == nil {
		BadRequest(c, "WebAuthn Passkey 服务未启用")
		return
	}
	ua := getUserAccess(c)
	sessionID, creation, err := s.passkeys.BeginRegistration(ua.User.ID)
	if err != nil {
		ServerError(c, "启动 Passkey 注册失败: "+err.Error())
		return
	}
	OK(c, gin.H{"sessionId": sessionID, "options": creation})
}

func (s *Server) handlePasskeyRegisterFinish(c *gin.Context) {
	if s.passkeys == nil {
		BadRequest(c, "WebAuthn Passkey 服务未启用")
		return
	}
	ua := getUserAccess(c)
	sessionID := strings.TrimSpace(c.Query("sessionId"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.GetHeader("X-Passkey-Session"))
	}
	name := strings.TrimSpace(c.Query("name"))
	pk, err := s.passkeys.FinishRegistration(ua.User.ID, sessionID, name, c.Request)
	if err != nil {
		BadRequest(c, "完成 Passkey 注册失败: "+err.Error())
		return
	}
	OK(c, pk)
}

func (s *Server) handlePasskeyLoginBegin(c *gin.Context) {
	if s.passkeys == nil {
		BadRequest(c, "WebAuthn Passkey 服务未启用")
		return
	}
	var req struct {
		Username string `json:"username"`
	}
	_ = c.ShouldBindJSON(&req)
	sessionID, assertion, err := s.passkeys.BeginLogin(strings.TrimSpace(req.Username))
	if err != nil {
		BadRequest(c, err.Error())
		return
	}
	OK(c, gin.H{"sessionId": sessionID, "options": assertion})
}

func (s *Server) handlePasskeyLoginFinish(c *gin.Context) {
	if s.passkeys == nil {
		BadRequest(c, "WebAuthn Passkey 服务未启用")
		return
	}
	sessionID := strings.TrimSpace(c.Query("sessionId"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(c.GetHeader("X-Passkey-Session"))
	}
	user, err := s.passkeys.FinishLogin(sessionID, c.Request)
	if err != nil {
		Unauthorized(c, "Passkey 验证失败: "+err.Error())
		return
	}
	s.issueLoginResponse(c, user)
}

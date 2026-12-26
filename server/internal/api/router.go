package api

import (
	"io/fs"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/mcms"
	"github.com/pcmanager/pcmanager-server/internal/netiputil"
	"github.com/pcmanager/pcmanager-server/internal/ota"
	"github.com/pcmanager/pcmanager-server/internal/remote"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"github.com/pcmanager/pcmanager-server/internal/store"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/pcmanager/pcmanager-server/internal/wechat"
	"github.com/pcmanager/pcmanager-server/webdist"
	"gorm.io/gorm"
)

// Server wires all domain services into the Gin HTTP & WebSocket engine.
type Server struct {
	cfg        *config.Config
	buildInfo  config.BuildInfo
	startedAt  time.Time
	store      *store.Store
	db         *gorm.DB
	jwt        *auth.JWTManager
	passkeys   *auth.PasskeyService
	protector  *security.KeyProtector
	hub        *tunnel.Hub
	snapshots  *remote.SnapshotStore
	desktopGW  *remote.DesktopGateway
	wxSvc      *wechat.AssetService
	mediaCache *wechat.MediaCacheService
	aiSvc      *wechat.AISummaryService
	otaSvc       *ota.Service
	mcmsSvc      *mcms.SyncService
	geo          *netiputil.GeoResolver
	speedtestSem chan struct{}
}

// Dependencies bundles constructed services for Server.
type Dependencies struct {
	Cfg        *config.Config
	BuildInfo  config.BuildInfo
	Store      *store.Store
	JWT        *auth.JWTManager
	Passkeys   *auth.PasskeyService
	Protector  *security.KeyProtector
	Hub        *tunnel.Hub
	Snapshots  *remote.SnapshotStore
	DesktopGW  *remote.DesktopGateway
	WxSvc      *wechat.AssetService
	MediaCache *wechat.MediaCacheService
	AISvc      *wechat.AISummaryService
	OtaSvc     *ota.Service
	McmsSvc    *mcms.SyncService
	Geo        *netiputil.GeoResolver
}

func NewServer(deps Dependencies) *Server {
	cfg := deps.Cfg
	if cfg == nil {
		cfg = config.Default()
	}
	dataDir := cfg.Server.DataDir
	if dataDir == "" {
		dataDir = "./data"
	}

	protector := deps.Protector
	if protector == nil {
		protector = security.NewKeyProtector(cfg.Security.EncryptionKey)
	}
	geo := deps.Geo
	if geo == nil {
		geo = netiputil.NewGeoResolver(filepath.Join(dataDir, "geo"))
	}
	hub := deps.Hub
	if hub == nil {
		hub = tunnel.NewHub()
	}
	snaps := deps.Snapshots
	if snaps == nil {
		snaps = remote.NewSnapshotStore(filepath.Join(dataDir, "snapshots"))
	}
	desktopGW := deps.DesktopGW
	if desktopGW == nil {
		desktopGW = remote.NewDesktopGateway(hub, snaps)
	}
	wxSvc := deps.WxSvc
	if wxSvc == nil {
		wxSvc = wechat.NewAssetService(deps.Store.DB, protector)
	}
	mediaCache := deps.MediaCache
	if mediaCache == nil {
		mediaCache = wechat.NewMediaCacheService(deps.Store.DB, filepath.Join(dataDir, "mediacache"), cfg.Retention.MediaCacheDays)
	}
	aiSvc := deps.AISvc
	if aiSvc == nil {
		aiSvc = wechat.NewAISummaryService(cfg.AI)
	}
	otaSvc := deps.OtaSvc
	if otaSvc == nil {
		otaSvc = ota.NewService(deps.Store.DB, hub, filepath.Join(dataDir, "releases"))
		otaSvc.SetGitHubDefaults(cfg.GitHub.Repo, cfg.GitHub.Token, cfg.GitHub.APIBase)
		_ = otaSvc.SetPublicKey(cfg.OTA.PublicKey)
	}
	mcmsSvc := deps.McmsSvc
	if mcmsSvc == nil {
		mcmsSvc = mcms.NewSyncService(deps.Store.DB, protector)
	}

	srv := &Server{
		cfg:        cfg,
		buildInfo:  deps.BuildInfo,
		startedAt:  time.Now().UTC(),
		store:      deps.Store,
		db:         deps.Store.DB,
		jwt:        deps.JWT,
		passkeys:   deps.Passkeys,
		protector:  protector,
		hub:        hub,
		snapshots:  snaps,
		desktopGW:  desktopGW,
		wxSvc:      wxSvc,
		mediaCache: mediaCache,
		aiSvc:      aiSvc,
		otaSvc:       otaSvc,
		mcmsSvc:      mcmsSvc,
		geo:          geo,
		speedtestSem: make(chan struct{}, speedtestMaxConcurrency),
	}

	// Wire PC-Tunnel lifecycle & bidirectional Control RPC callbacks
	srv.wireTunnelHub()
	return srv
}

// Router builds the complete Gin Engine with REST, WebSocket, Agent, CRM, OpenAPI, and embedded SPA routes.
func (s *Server) Router() *gin.Engine {
	if strings.EqualFold(s.cfg.Server.GinMode, "release") {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(CORSMiddleware())

	// Basic health endpoint
	r.GET("/health", func(c *gin.Context) {
		OK(c, gin.H{"status": "ok", "time": time.Now().UTC()})
	})

	v1 := r.Group("/api/v1")

	// ---- Public Endpoints ----
	v1.GET("/system/version", s.handleSystemVersion)
	v1.GET("/auth/bootstrap-status", s.handleBootstrapStatus)
	v1.POST("/auth/login", s.handleLogin)
	// Support both singular /auth/passkey/* and plural /auth/passkeys/*
	v1.POST("/auth/passkey/login/begin", s.handlePasskeyLoginBegin)
	v1.POST("/auth/passkey/login/finish", s.handlePasskeyLoginFinish)
	v1.POST("/auth/passkeys/login/begin", s.handlePasskeyLoginBegin)
	v1.POST("/auth/passkeys/login/finish", s.handlePasskeyLoginFinish)

	// One-line PowerShell installer script (validates token param)
	v1.GET("/provision/install.ps1", s.handleProvisionInstallPS1)

	// ---- Agent Endpoints ----
	agent := v1.Group("/agent")
	{
		agent.POST("/enroll", s.handleAgentEnroll)
		agent.GET("/tunnel", s.handleAgentTunnel)
		agent.GET("/releases/latest", s.handleAgentLatestRelease)
		agent.GET("/releases/download-latest", s.handleAgentDownloadLatest)
		agent.GET("/releases/:id/download", s.handleAgentDownloadRelease)

		// Device-secret authenticated HTTP endpoints for PC agents
		agentAuth := agent.Group("")
		agentAuth.Use(s.AgentSecretMiddleware())
		{
			agentAuth.POST("/heartbeat", s.handleAgentHeartbeatHTTP)
			agentAuth.GET("/policy", s.handleAgentGetPolicy)
			agentAuth.POST("/audit/screenshot", s.handleAgentAuditScreenshot)
			agentAuth.POST("/command/:id/result", s.handleAgentCommandResultHTTP)
			agentAuth.POST("/ota/status", s.handleAgentOtaStatusHTTP)

			// Agent zero-disk streaming speedtest endpoints (bounded 4-slot concurrency)
			agentAuth.GET("/speedtest/ping", s.handleAgentSpeedtestPing)
			agentAuth.GET("/speedtest/down", s.handleAgentSpeedtestDown)
			agentAuth.POST("/speedtest/up", s.handleAgentSpeedtestUp)

			// Agent WeChat digital asset sync endpoints
			agentAuth.POST("/wechat/db-key", s.handleAgentWxSaveDbKey)
			agentAuth.GET("/wechat/db-key", s.handleAgentWxGetDbKey)
			agentAuth.POST("/wechat/sync", s.handleAgentWxSync)
			agentAuth.POST("/wechat/messages", s.handleAgentWxMessages)
			agentAuth.GET("/wechat/chat-requests", s.handleAgentWxChatRequests)
			agentAuth.POST("/wechat/media", s.handleAgentWxUploadMedia)
			agentAuth.POST("/wechat/voice", s.handleAgentWxUploadVoice)
			agentAuth.POST("/wechat/ui-roster", s.handleAgentWxUiRoster)
			agentAuth.POST("/wechat/activity", s.handleAgentWxActivity)
		}
	}

	// ---- CRM Compatibility Endpoints (/api/crm/*, X-Api-Key) ----
	crm := r.Group("/api/crm")
	crm.Use(s.CRMApiKeyMiddleware())
	{
		crm.GET("/contacts", s.handleCrmListContacts)
		crm.GET("/contacts/:wxid", s.handleCrmGetContact)
		crm.PUT("/contacts/:wxid", s.handleCrmUpdateContact)
		crm.GET("/accounts", s.handleCrmListAccounts)
	}

	// ---- External OpenAPI Endpoints (/api/open/v1/*, X-Access-Key + X-Secret-Key) ----
	openV1 := r.Group("/api/open/v1")
	{
		openV1.GET("/devices", auth.OpenApiAuthMiddleware(s.db, "openapi:device:list"), s.handleOpenApiDevices)
		openV1.GET("/devices/:id", auth.OpenApiAuthMiddleware(s.db, "openapi:device:detail"), s.handleOpenApiDeviceDetail)
		openV1.GET("/wechat/stats", auth.OpenApiAuthMiddleware(s.db, "openapi:wechat:stats"), s.handleOpenApiWeChatStats)
	}

	// ---- Authenticated Console Management APIs ----
	authed := v1.Group("")
	authed.Use(s.JWTAuthMiddleware(), s.AuditMiddleware())
	{
		// Current User & Passkeys
		authed.GET("/auth/me", s.handleMe)
		authed.POST("/auth/change-password", s.handleChangePassword)
		authed.GET("/auth/passkey", s.handleListMyPasskeys)
		authed.DELETE("/auth/passkey/:id", s.handleDeleteMyPasskey)
		authed.POST("/auth/passkey/register/begin", s.handlePasskeyRegisterBegin)
		authed.POST("/auth/passkey/register/finish", s.handlePasskeyRegisterFinish)
		authed.GET("/auth/passkeys", s.handleListMyPasskeys)
		authed.DELETE("/auth/passkeys/:id", s.handleDeleteMyPasskey)
		authed.POST("/auth/passkeys/register/begin", s.handlePasskeyRegisterBegin)
		authed.POST("/auth/passkeys/register/finish", s.handlePasskeyRegisterFinish)

		// Dashboard
		authed.GET("/dashboard/overview", s.RequirePerm("dashboard:view"), s.handleDashboardOverview)

		// Devices, Device Wall & Real-Time Desktop Stream
		devs := authed.Group("/devices")
		{
			devs.GET("", s.RequirePerm("device:list"), s.handleListDevices)
			devs.GET("/wall", s.RequirePerm("device:wall:view", "device:list"), s.handleDevicesWall)
			devs.POST("/wall/capture", s.RequirePerm("device:wall:capture"), s.handleCaptureWallSnapshots)
			devs.POST("/batch-command", s.RequirePerm("device:command"), s.handleBatchDeviceCommand)

			devs.GET("/:id", s.RequirePerm("device:detail", "device:list"), s.handleGetDevice)
			devs.PUT("/:id", s.RequirePerm("device:edit"), s.handleUpdateDevice)
			devs.DELETE("/:id", s.RequirePerm("device:delete"), s.handleDeleteDevice)
			devs.POST("/:id/command", s.RequirePerm("device:command"), s.handleDeviceCommand)
			devs.POST("/:id/net-diagnose", s.RequirePerm("device:command"), s.handleDeviceNetDiagnose)
			devs.GET("/:id/commands", s.RequirePerm("device:detail", "device:command"), s.handleListDeviceCommands)
			devs.GET("/:id/snapshot", s.RequirePerm("device:wall:view", "device:list"), s.handleGetDeviceSnapshot)
			devs.POST("/:id/snapshot", s.RequirePerm("device:wall:capture"), s.handleCaptureDeviceSnapshot)
			devs.GET("/:id/desktop/ws", s.RequirePerm("device:remote:observe", "device:remote:control"), s.handleDeviceDesktopWS)
		}

		// Device Groups
		grps := authed.Group("/device-groups")
		{
			grps.GET("", s.handleListDeviceGroups)
			grps.GET("/:id", s.handleGetDeviceGroup)
			grps.POST("", s.RequirePerm("group:manage"), s.handleCreateDeviceGroup)
			grps.PUT("/:id", s.RequirePerm("group:manage"), s.handleUpdateDeviceGroup)
			grps.DELETE("/:id", s.RequirePerm("group:manage"), s.handleDeleteDeviceGroup)
		}

		// Enrollment Tokens
		toks := authed.Group("/enrollment-tokens")
		{
			toks.GET("", s.RequirePerm("enrollment:manage"), s.handleListEnrollmentTokens)
			toks.GET("/:id", s.RequirePerm("enrollment:manage"), s.handleGetEnrollmentToken)
			toks.POST("", s.RequirePerm("enrollment:manage"), s.handleCreateEnrollmentToken)
			toks.PUT("/:id", s.RequirePerm("enrollment:manage"), s.handleUpdateEnrollmentToken)
			toks.DELETE("/:id", s.RequirePerm("enrollment:manage"), s.handleDeleteEnrollmentToken)
		}

		// Audit Policies & Compliance Screenshots
		auditGrp := authed.Group("/audit")
		{
			auditGrp.GET("/policies", s.RequirePerm("audit:policy:manage", "group:manage"), s.handleListPolicies)
			auditGrp.POST("/policies", s.RequirePerm("audit:policy:manage"), s.handleCreatePolicy)
			auditGrp.PUT("/policies/:id", s.RequirePerm("audit:policy:manage"), s.handleUpdatePolicy)
			auditGrp.DELETE("/policies/:id", s.RequirePerm("audit:policy:manage"), s.handleDeletePolicy)

			auditGrp.GET("/shots", s.RequirePerm("audit:shot:view"), s.handleListAuditShots)
			auditGrp.GET("/shots/:id/image", s.RequirePerm("audit:shot:view"), s.handleGetAuditShotImage)
			auditGrp.DELETE("/shots/:id", s.RequirePerm("audit:policy:manage"), s.handleDeleteAuditShot)
		}

		// WeChat Digital Assets & AI Summary
		wx := authed.Group("/wechat")
		{
			wx.GET("/stats", s.RequirePerm("wechat:account:view", "wechat:contact:view", "dashboard:view"), s.handleWxStats)

			wx.GET("/accounts", s.RequirePerm("wechat:account:view"), s.handleWxListAccounts)
			wx.PUT("/accounts/:id", s.RequirePerm("wechat:account:manage"), s.handleWxUpdateAccount)
			wx.DELETE("/accounts/:id", s.RequirePerm("wechat:account:manage"), s.handleWxDeleteAccount)
			wx.POST("/accounts/batch-delete", s.RequirePerm("wechat:account:manage"), s.handleWxBatchDeleteAccounts)
			wx.POST("/accounts/:id/sync-contacts", s.RequirePerm("wechat:account:manage"), s.handleWxTriggerSyncContacts)
			wx.POST("/accounts/:id/sync-chats", s.RequirePerm("wechat:account:manage", "wechat:chat:view"), s.handleWxTriggerSyncChats)

			wx.GET("/contacts", s.RequirePerm("wechat:contact:view"), s.handleWxListContacts)
			wx.POST("/contacts", s.RequirePerm("wechat:contact:manage"), s.handleWxCreateContact)
			wx.GET("/contacts/:id", s.RequirePerm("wechat:contact:view"), s.handleWxGetContact)
			wx.PUT("/contacts/:id", s.RequirePerm("wechat:contact:manage"), s.handleWxUpdateContact)
			wx.DELETE("/contacts/:id", s.RequirePerm("wechat:contact:manage"), s.handleWxDeleteContact)
			wx.POST("/contacts/batch-delete", s.RequirePerm("wechat:contact:manage"), s.handleWxBatchDeleteContacts)
			wx.POST("/contacts/batch-update", s.RequirePerm("wechat:contact:manage"), s.handleWxBatchUpdateContacts)
			wx.GET("/contacts/:id/messages", s.RequirePerm("wechat:chat:view"), s.handleWxContactMessages)
			wx.POST("/contacts/:id/request-chat", s.RequirePerm("wechat:chat:view"), s.handleWxRequestChatSync)
			wx.POST("/contacts/:id/fetch-media", s.RequirePerm("wechat:chat:view"), s.handleWxRequestMediaFetch)
			wx.GET("/contacts/:id/media", s.RequirePerm("wechat:chat:view"), s.handleWxContactMedia)

			wx.GET("/media/:id", s.RequirePerm("wechat:chat:view"), s.handleWxServeMedia)
			wx.GET("/chat-feed", s.RequirePerm("wechat:chat:view"), s.handleWxChatFeed)
			wx.POST("/chat-summary", s.RequirePerm("wechat:ai:use"), s.handleWxChatSummary)

			wx.GET("/ui-contacts", s.RequirePerm("wechat:contact:view"), s.handleWxListUiContacts)
			wx.POST("/ui-contacts/batch-delete", s.RequirePerm("wechat:contact:manage"), s.handleWxBatchDeleteUiContacts)
			wx.POST("/ui-contacts/clear", s.RequirePerm("wechat:contact:manage"), s.handleWxClearUiContacts)

			wx.GET("/activities", s.RequirePerm("wechat:account:view", "wechat:contact:view"), s.handleWxListActivities)
			wx.POST("/activities/batch-delete", s.RequirePerm("wechat:contact:manage"), s.handleWxBatchDeleteActivities)
			wx.POST("/activities/clear", s.RequirePerm("wechat:contact:manage"), s.handleWxClearActivities)

			wx.GET("/db-keys", s.RequirePerm("wechat:key:view"), s.handleWxListDbKeys)
		}

		// OTA Center
		otaGrp := authed.Group("/ota")
		{
			otaGrp.GET("/automation-config", s.RequirePerm("ota:release:manage"), s.handleGetOtaAutomationConfig)
			otaGrp.PUT("/automation-config", s.RequirePerm("ota:release:manage"), s.handleUpdateOtaAutomationConfig)
			otaGrp.GET("/releases", s.RequirePerm("ota:release:manage", "ota:push:execute"), s.handleListOtaReleases)
			otaGrp.POST("/releases", s.RequirePerm("ota:release:manage"), s.handleUploadOtaRelease)
			otaGrp.DELETE("/releases/:id", s.RequirePerm("ota:release:manage"), s.handleDeleteOtaRelease)
			otaGrp.POST("/releases/:id/activate", s.RequirePerm("ota:release:manage"), s.handleActivateOtaRelease)
			otaGrp.POST("/releases/sync-github", s.RequirePerm("ota:release:manage"), s.handleSyncGitHubReleases)
			otaGrp.GET("/dashboard", s.RequirePerm("ota:release:manage", "ota:push:execute"), s.handleOtaDashboard)
			otaGrp.POST("/push", s.RequirePerm("ota:push:execute"), s.handleOtaPush)
			otaGrp.GET("/tasks", s.RequirePerm("ota:release:manage", "ota:push:execute"), s.handleListOtaTasks)
		}

		// MCMS V5 Integration
		mcmsGrp := authed.Group("/integration/mcms")
		mcmsGrp.Use(s.RequirePerm("integration:mcms:manage"))
		{
			mcmsGrp.GET("/config", s.handleGetMcmsConfig)
			mcmsGrp.PUT("/config", s.handleSaveMcmsConfig)
			mcmsGrp.POST("/test", s.handleTestMcmsConnection)
			mcmsGrp.POST("/sync", s.handleSyncMcmsNow)
			mcmsGrp.GET("/logs", s.handleListMcmsLogs)
		}

		// OpenAPI Keys Management (support both /integration/openapi/* and /openapi-keys/*)
		akHandler := func(grp *gin.RouterGroup) {
			grp.Use(s.RequirePerm("integration:openapi:manage"))
			grp.GET("", s.handleListOpenApiKeys)
			grp.GET("/permissions", s.handleOpenApiPermissions)
			grp.GET("/logs", s.handleListOpenApiLogs)
			grp.GET("/crm-status", s.handleCrmIntegrationStatus)
			grp.GET("/:id", s.handleGetOpenApiKey)
			grp.POST("", s.handleCreateOpenApiKey)
			grp.PUT("/:id", s.handleUpdateOpenApiKey)
			grp.POST("/:id/refresh-secret", s.handleRefreshOpenApiSecret)
			grp.DELETE("/:id", s.handleDeleteOpenApiKey)
			grp.GET("/:id/logs", s.handleListOpenApiLogs)
		}
		akHandler(authed.Group("/openapi-keys"))
		akHandler(authed.Group("/integration/openapi"))

		// System & RBAC Management
		authed.GET("/permissions", s.handleListPermissions)
		authed.GET("/system/server-info", s.RequirePerm("system:backup:manage", "dashboard:view"), s.handleServerInfo)
		authed.GET("/system/branding", s.handleGetSystemBranding)
		authed.PUT("/system/branding", s.RequirePerm("system:user:manage", "system:role:manage", "system:backup:manage"), s.handleUpdateSystemBranding)

		users := authed.Group("/users")
		users.Use(s.RequirePerm("system:user:manage"))
		{
			users.GET("", s.handleListUsers)
			users.GET("/:id", s.handleGetUser)
			users.POST("", s.handleCreateUser)
			users.PUT("/:id", s.handleUpdateUser)
			users.POST("/:id/reset-password", s.handleResetUserPassword)
			users.DELETE("/:id", s.handleDeleteUser)
		}

		roles := authed.Group("/roles")
		roles.Use(s.RequirePerm("system:role:manage"))
		{
			roles.GET("", s.handleListRoles)
			roles.GET("/:id", s.handleGetRole)
			roles.POST("", s.handleCreateRole)
			roles.PUT("/:id", s.handleUpdateRole)
			roles.DELETE("/:id", s.handleDeleteRole)
		}

		authed.GET("/audit-logs", s.RequirePerm("system:audit:view"), s.handleListAuditLogs)

		bk := authed.Group("/backups")
		bk.Use(s.RequirePerm("system:backup:manage"))
		{
			bk.GET("", s.handleListBackups)
			bk.POST("", s.handleCreateBackup)
			bk.GET("/:fileName/download", s.handleDownloadBackup)
			bk.DELETE("/:fileName", s.handleDeleteBackup)
		}
	}

	// ---- Embedded Ant Design Pro V6 SPA Fallback ----
	s.registerSPA(r)

	return r
}

func (s *Server) registerSPA(r *gin.Engine) {
	subFS, err := fs.Sub(webdist.DistFS, "dist")
	if err != nil {
		return
	}
	fileServer := http.FileServer(http.FS(subFS))

	r.NoRoute(func(c *gin.Context) {
		reqPath := c.Request.URL.Path
		if strings.HasPrefix(reqPath, "/api/") {
			NotFound(c, "API endpoint not found")
			return
		}

		cleaned := strings.TrimPrefix(path.Clean(reqPath), "/")
		if cleaned != "" && cleaned != "." {
			if f, err := subFS.Open(cleaned); err == nil {
				info, statErr := f.Stat()
				_ = f.Close()
				if statErr == nil && !info.IsDir() {
					if strings.HasPrefix(cleaned, "static/") || strings.HasSuffix(cleaned, ".js") || strings.HasSuffix(cleaned, ".css") {
						c.Header("Cache-Control", "public, max-age=31536000, immutable")
					}
					fileServer.ServeHTTP(c.Writer, c.Request)
					return
				}
			}
		}

		indexBytes, err := fs.ReadFile(subFS, "index.html")
		if err != nil {
			indexBytes = []byte(`<!doctype html><html lang="zh-CN"><head><meta charset="UTF-8"><title>PCManager</title></head><body><h2>PCManager 服务端运行中</h2></body></html>`)
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexBytes)
	})
}

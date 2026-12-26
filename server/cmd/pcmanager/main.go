package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/api"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/mcms"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/netiputil"
	"github.com/pcmanager/pcmanager-server/internal/ota"
	"github.com/pcmanager/pcmanager-server/internal/remote"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"github.com/pcmanager/pcmanager-server/internal/store"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/pcmanager/pcmanager-server/internal/wechat"
	"github.com/pcmanager/pcmanager-server/internal/worker"
)

// Build metadata injected via -ldflags="-X main.Version=... -X main.Commit=... -X main.BuildTime=..."
var (
	Version   = "1.0.0"
	Commit    = "dev"
	BuildTime = "unknown"
)

func main() {
	configPath := flag.String("config", "", "Path to config.yaml (overridable via PCM_* env vars)")
	flag.Parse()

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("[boot] load config failed: %v", err)
	}

	st, err := store.Open(cfg.Database)
	if err != nil {
		log.Fatalf("[boot] open database (%s) failed: %v", cfg.Database.Driver, err)
	}
	defer st.Close()

	if err := st.Seed(); err != nil {
		log.Fatalf("[boot] seed database failed: %v", err)
	}

	protector := security.NewKeyProtector(cfg.Security.EncryptionKey)
	jwtMgr := auth.NewJWTManager(cfg.Auth.JWTSecret, cfg.Auth.TokenExpireHours)
	passkeySvc, err := auth.NewPasskeyService(st.DB, cfg.Auth)
	if err != nil {
		log.Printf("[boot] webauthn passkey disabled: %v", err)
	}

	geoResolver := netiputil.NewGeoResolver(filepath.Join(cfg.Server.DataDir, "geo"))
	defer geoResolver.Close()

	hub := tunnel.NewHub()
	snapshots := remote.NewSnapshotStore(filepath.Join(cfg.Server.DataDir, "snapshots"))
	desktopGW := remote.NewDesktopGateway(hub, snapshots)
	wxSvc := wechat.NewAssetService(st.DB, protector)
	mediaCache := wechat.NewMediaCacheService(st.DB, filepath.Join(cfg.Server.DataDir, "mediacache"), cfg.Retention.MediaCacheDays)
	aiSvc := wechat.NewAISummaryService(cfg.AI)

	otaSvc := ota.NewService(st.DB, hub, filepath.Join(cfg.Server.DataDir, "releases"))
	otaSvc.SetGitHubDefaults(cfg.GitHub.Repo, cfg.GitHub.Token, cfg.GitHub.APIBase)
	if cfg.OTA.PublicKey != "" {
		if err := otaSvc.SetPublicKey(cfg.OTA.PublicKey); err != nil {
			log.Printf("[boot] invalid PCM_OTA_PUBLIC_KEY ignored: %v", err)
		}
	}

	mcmsSvc := mcms.NewSyncService(st.DB, protector)

	apiSrv := api.NewServer(api.Dependencies{
		Cfg:        cfg,
		BuildInfo:  config.BuildInfo{Version: Version, Commit: Commit, BuildTime: BuildTime},
		Store:      st,
		JWT:        jwtMgr,
		Passkeys:   passkeySvc,
		Protector:  protector,
		Hub:        hub,
		Snapshots:  snapshots,
		DesktopGW:  desktopGW,
		WxSvc:      wxSvc,
		MediaCache: mediaCache,
		AISvc:      aiSvc,
		OtaSvc:     otaSvc,
		McmsSvc:    mcmsSvc,
		Geo:        geoResolver,
	})

	sched := worker.NewScheduler(st.DB, cfg, hub, otaSvc, mcmsSvc, mediaCache)
	sched.Start()

	httpSrv := &http.Server{
		Addr:              cfg.Server.HttpAddr,
		Handler:           apiSrv.Router(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		log.Printf("[boot] PCManager Server (%s, commit=%s, db=%s) listening on %s",
			Version, Commit, st.Driver, cfg.Server.HttpAddr)
		printFirstRunBannerIfDefaultAdmin(st, cfg)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("[http] listen failed: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigCh
	log.Printf("[shutdown] received signal %v, draining gracefully...", sig)

	sched.Stop()
	hub.CloseAll()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(ctx); err != nil {
		log.Printf("[shutdown] http shutdown error: %v", err)
	}
	log.Println("[shutdown] completed cleanly")
}

func printFirstRunBannerIfDefaultAdmin(st *store.Store, cfg *config.Config) {
	var admin model.User
	if err := st.DB.Where("username = ? AND status = 1", "admin").First(&admin).Error; err != nil {
		return
	}
	if admin.PasswordChanged || !auth.VerifyPassword("admin123", admin.PasswordHash) {
		return
	}

	displayURL := strings.TrimSpace(cfg.Server.ExternalURL)
	if displayURL == "" {
		addr := strings.TrimSpace(cfg.Server.HttpAddr)
		switch {
		case strings.HasPrefix(addr, ":"):
			displayURL = "http://localhost" + addr
		case strings.HasPrefix(addr, "0.0.0.0:"):
			displayURL = "http://localhost:" + strings.TrimPrefix(addr, "0.0.0.0:")
		default:
			displayURL = "http://" + addr
		}
	}

	banner := fmt.Sprintf(`
================================================================================
  PCManager 首次启动 / 默认管理员初始化指引
  管理后台地址 : %s
  默认管理员   : admin
  初始密码     : admin123
  安全提醒     : 首次登录后请立即在右上角修改密码，改密后本横幅与登录引导将永久隐藏。
================================================================================`, displayURL)
	log.Println(banner)
}

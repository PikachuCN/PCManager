package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/pcmanager/pcmanager-agent/internal/config"
	"github.com/pcmanager/pcmanager-agent/internal/ipc"
	"github.com/pcmanager/pcmanager-agent/internal/liteui"
	"github.com/pcmanager/pcmanager-agent/internal/logger"
	"github.com/pcmanager/pcmanager-agent/internal/ops"
	"github.com/pcmanager/pcmanager-agent/internal/remote"
	"github.com/pcmanager/pcmanager-agent/internal/servicehost"
	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
	"github.com/pcmanager/pcmanager-agent/internal/tray"
	"github.com/pcmanager/pcmanager-agent/internal/tunnel"
	"github.com/pcmanager/pcmanager-agent/internal/updater"
	"github.com/pcmanager/pcmanager-agent/internal/wechat"
)

// ==================== 1. 系统服务角色 (--service) ====================

func runServiceRole(store *config.Store) error {
	return servicehost.RunService(func(ctx context.Context) error {
		logger.Info("service", "PCManagerService 启动 (version=%s)", Version)
		sampler := sysinfo.NewSampler()
		profile := sysinfo.CollectProfile()
		httpClient := &http.Client{Timeout: 15 * time.Second}

		var tunClient *tunnel.Client
		var ipcSrv *ipc.Server

		ipcHandler := func(action string, payload json.RawMessage) (any, error) {
			switch action {
			case ipc.ActionPing:
				return map[string]any{"pong": true, "version": Version}, nil
			case ipc.ActionGetStatus:
				return buildStatusSnapshot(store, tunClient, sampler, profile, true, true, nil), nil
			case ipc.ActionSyncNow:
				if tunClient != nil {
					_ = tunClient.SendHeartbeat(ctx, buildHeartbeatPayload(profile, sampler, store.Get()))
				}
				return map[string]any{"message": "系统服务已立即推送心跳与硬件指标"}, nil
			case ipc.ActionCheckUpdate:
				return checkAndTriggerOTA(ctx, store, httpClient, tunClient, nil)
			case ipc.ActionUpdateServerConfig:
				var req struct {
					ServerURL string `json:"serverUrl"`
					Token     string `json:"token"`
				}
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				_, err := store.Update(func(c *config.AgentConfig) error {
					return c.BeginServerSwitch(req.ServerURL, req.Token)
				})
				if err != nil {
					return nil, err
				}
				if tunClient != nil {
					tunClient.TriggerReconnect()
				}
				return map[string]any{"ok": true}, nil
			case ipc.ActionVerifyPassword:
				var req struct {
					Password string `json:"password"`
				}
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				cfg := store.Get()
				return map[string]any{"valid": cfg.VerifyPassword(req.Password)}, nil
			case ipc.ActionChangePassword:
				var req struct {
					OldPassword string `json:"oldPassword"`
					NewPassword string `json:"newPassword"`
				}
				if err := json.Unmarshal(payload, &req); err != nil {
					return nil, err
				}
				_, err := store.Update(func(c *config.AgentConfig) error {
					if !c.VerifyPassword(req.OldPassword) {
						return errors.New("当前管理口令不正确")
					}
					return c.SetPassword(req.NewPassword)
				})
				return map[string]any{"ok": err == nil}, err
			default:
				return nil, fmt.Errorf("未知 IPC 动作: %s", action)
			}
		}

		ipcSrv = ipc.NewServer(ipc.PipeName, ipcHandler)
		go func() {
			if err := ipcSrv.Serve(ctx); err != nil && ctx.Err() == nil {
				logger.Error("ipc", "命名管道服务退出: %v", err)
			}
		}()

		// 启动用户桌面会话托盘守护协程（异常退出后 3 秒内自动拉起）
		exePath, _ := os.Executable()
		go servicehost.WatchDesktopTray(ctx, ipcSrv, exePath)

		notifyTrayBrand := func(brand string) {
			if ipcSrv == nil || strings.TrimSpace(brand) == "" {
				return
			}
			go func() {
				bCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				_, _ = ipcSrv.CallTray(bCtx, ipc.ActionUpdateBranding, map[string]string{
					"agentBrandName": brand,
				})
			}()
		}

		tunClient = tunnel.NewClient(tunnel.ClientOptions{
			Store:         store,
			ClientVersion: Version,
			HTTPClient:    httpClient,
			ProfileProvider: func() sysinfo.HardwareProfile {
				return profile
			},
			HeartbeatProvider: func() any {
				return buildHeartbeatPayload(profile, sampler, store.Get())
			},
			OnBrandNameChanged: notifyTrayBrand,
			OnRPC: func(rctx context.Context, action string, payload json.RawMessage) (any, error) {
				return handleTunnelRPC(rctx, action, payload, store, httpClient, tunClient, ipcSrv, false, nil, notifyTrayBrand)
			},
			OnDesktopStream: func(dctx context.Context, stream io.ReadWriteCloser) {
				cfg := store.Get()
				remote.ServeDesktopStream(dctx, stream, remote.DesktopSessionOptions{
					Capturer:    &ipcRemoteCapturer{srv: ipcSrv},
					Injector:    &ipcRemoteInjector{srv: ipcSrv},
					Banner:      &ipcRemoteBanner{srv: ipcSrv},
					ForceBanner: cfg.ForceControlBanner,
				})
			},
		})

		return tunClient.Run(ctx)
	})
}

// ==================== 2. 桌面托盘角色 (--tray) ====================

func runTrayRole(store *config.Store, startMinimized bool) {
	var trayCtrl *tray.Controller
	guard, acquired, err := tray.AcquireSingleInstance("PCManagerAgentTray", 2*time.Second, func() {
		if trayCtrl != nil {
			trayCtrl.ShowOrCreateWindow()
		}
	})
	if !acquired {
		if err != nil {
			logger.Warn("tray", "唤醒已有托盘实例失败: %v", err)
		}
		return
	}
	defer guard.Close()

	ctx, cancel := signalContext()
	defer cancel()

	wxSummary := &wxArchiveTracker{}
	var liteCtrl *liteui.Controller
	ipcClient := ipc.NewClient(ipc.PipeName, func(action string, payload json.RawMessage) (any, error) {
		if action == ipc.ActionUpdateBranding {
			var req struct {
				AgentBrandName string `json:"agentBrandName"`
			}
			if err := json.Unmarshal(payload, &req); err != nil {
				return nil, err
			}
			brand := config.SanitizeBrandName(req.AgentBrandName)
			if brand == "" {
				brand = config.DefaultBrandNameFallback
			}
			_, _ = store.Update(func(c *config.AgentConfig) error {
				c.BrandName = brand
				return nil
			})
			if trayCtrl != nil {
				trayCtrl.SetBrandName(brand)
			}
			if liteCtrl != nil {
				liteCtrl.RefreshAsync()
			}
			return map[string]any{"ok": true, "agentBrandName": brand}, nil
		}
		return handleDesktopLocalAction(ctx, store, action, payload, wxSummary)
	})
	go ipcClient.RunAutoReconnect(ctx)

	backend := &agentUIBackend{
		serviceInstalled: true,
		store:            store,
		ipcClient:        ipcClient,
		sampler:          sysinfo.NewSampler(),
		profile:          sysinfo.CollectProfile(),
		httpClient:       &http.Client{Timeout: 15 * time.Second},
		wxTracker:        wxSummary,
	}
	liteCtrl = liteui.NewController(backend)

	initBrand := store.Get().EffectiveBrandName()
	trayCtrl = tray.NewController(tray.Config{
		AppName:          initBrand,
		WindowTitle:      tray.FormatWindowTitle(initBrand),
		WindowWidth:      tray.DefaultWindowWidth,
		WindowHeight:     tray.DefaultWindowHeight,
		MinWidth:         tray.DefaultMinWidth,
		MinHeight:        tray.DefaultMinHeight,
		InitialTheme:     store.Get().Theme,
		StartMinimized:   startMinimized,
		ServiceInstalled: true,
	}, tray.Callbacks{
		GetState: func() tray.State {
			st := backend.GetStatus()
			return tray.State{
				Online:           st.Online,
				Connecting:       st.Connecting,
				ServiceInstalled: st.ServiceInstalled,
				BrandName:        st.BrandName,
				Hostname:         st.Hostname,
				AssetCode:        st.MCMSAssetCode,
				Version:          Version,
			}
		},
		CreateLiteContent: liteCtrl.Content,
		OnWindowBound: func(inv func()) {
			liteCtrl.BindWindow(inv)
		},
		OnWindowDestroyed: func() {
			liteCtrl.ClearDetachedCache()
		},
		OnOpenToolbox: func() {
			liteCtrl.OpenToolbox()
		},
		OnSyncNow: func() {
			_, _ = backend.SyncNow(context.Background())
			liteCtrl.RefreshAsync()
		},
		OnCheckUpdate: func() {
			msg, err := backend.CheckUpdate(context.Background())
			if err != nil {
				liteCtrl.ShowToast(liteui.ToastWarning, err.Error())
			} else if msg != "" {
				liteCtrl.ShowToast(liteui.ToastInfo, msg)
			}
		},
		OnToggleTheme: func() {
			next := "light"
			if backend.GetTheme() == "light" {
				next = "dark"
			}
			_ = backend.SetTheme(next)
			trayCtrl.SetTheme(next)
			liteCtrl.RefreshAsync()
		},
		OnQuitRequested: cancel,
	})
	backend.trayCtrl = trayCtrl

	startUIStatusTicker(ctx, liteCtrl, trayCtrl, backend)

	mygo.App.WhenReady(func() {
		_ = trayCtrl.Setup()
	})
	mygo.App.Run()
}

// ==================== 3. 独立桌面模式 (未安装服务默认双击运行) ====================

func runStandaloneRole(store *config.Store, startMinimized bool) {
	var trayCtrl *tray.Controller
	guard, acquired, err := tray.AcquireSingleInstance("PCManagerAgentStandalone", 2*time.Second, func() {
		if trayCtrl != nil {
			trayCtrl.ShowOrCreateWindow()
		}
	})
	if !acquired {
		if err != nil {
			logger.Warn("standalone", "唤醒已有客户端实例失败: %v", err)
		}
		return
	}
	defer guard.Close()

	ctx, cancel := signalContext()
	defer cancel()

	sampler := sysinfo.NewSampler()
	profile := sysinfo.CollectProfile()
	httpClient := &http.Client{Timeout: 15 * time.Second}
	wxSummary := &wxArchiveTracker{}

	var liteCtrl *liteui.Controller
	applyBrandHot := func(brand string) {
		if trayCtrl != nil {
			trayCtrl.SetBrandName(brand)
		}
		if liteCtrl != nil {
			liteCtrl.RefreshAsync()
		}
	}

	var tunClient *tunnel.Client
	tunClient = tunnel.NewClient(tunnel.ClientOptions{
		Store:         store,
		ClientVersion: Version,
		HTTPClient:    httpClient,
		ProfileProvider: func() sysinfo.HardwareProfile {
			return profile
		},
		HeartbeatProvider: func() any {
			return buildHeartbeatPayload(profile, sampler, store.Get())
		},
		OnBrandNameChanged: applyBrandHot,
		OnRPC: func(rctx context.Context, action string, payload json.RawMessage) (any, error) {
			return handleTunnelRPC(rctx, action, payload, store, httpClient, tunClient, nil, true, wxSummary, applyBrandHot)
		},
		OnDesktopStream: func(dctx context.Context, stream io.ReadWriteCloser) {
			cfg := store.Get()
			remote.ServeDesktopStream(dctx, stream, remote.DesktopSessionOptions{
				Capturer:    remote.LocalCapturer{},
				Injector:    remote.LocalInputInjector{},
				Banner:      remote.DefaultBanner(),
				ForceBanner: cfg.ForceControlBanner,
			})
		},
	})
	go func() {
		_ = tunClient.Run(ctx)
	}()

	svcInstalled := servicehost.IsServiceRegistered()
	backend := &agentUIBackend{
		serviceInstalled: svcInstalled,
		store:            store,
		tunClient:        tunClient,
		sampler:          sampler,
		profile:          profile,
		httpClient:       httpClient,
		wxTracker:        wxSummary,
	}
	liteCtrl = liteui.NewController(backend)

	initBrand := store.Get().EffectiveBrandName()
	trayCtrl = tray.NewController(tray.Config{
		AppName:          initBrand,
		WindowTitle:      tray.FormatWindowTitle(initBrand),
		WindowWidth:      tray.DefaultWindowWidth,
		WindowHeight:     tray.DefaultWindowHeight,
		MinWidth:         tray.DefaultMinWidth,
		MinHeight:        tray.DefaultMinHeight,
		InitialTheme:     store.Get().Theme,
		StartMinimized:   startMinimized,
		ServiceInstalled: svcInstalled,
	}, tray.Callbacks{
		GetState: func() tray.State {
			st := backend.GetStatus()
			return tray.State{
				Online:           st.Online,
				Connecting:       st.Connecting,
				ServiceInstalled: st.ServiceInstalled,
				BrandName:        st.BrandName,
				Hostname:         st.Hostname,
				AssetCode:        st.MCMSAssetCode,
				Version:          Version,
			}
		},
		CreateLiteContent: liteCtrl.Content,
		OnWindowBound: func(inv func()) {
			liteCtrl.BindWindow(inv)
		},
		OnWindowDestroyed: func() {
			liteCtrl.ClearDetachedCache()
		},
		OnOpenToolbox: func() {
			liteCtrl.OpenToolbox()
		},
		OnInstallService: func() {
			if err := backend.InstallBackgroundService(context.Background()); err != nil {
				liteCtrl.ShowToast(liteui.ToastError, "安装后台服务失败："+err.Error())
				return
			}
			liteCtrl.RefreshAsync()
			liteCtrl.ShowToast(liteui.ToastSuccess, "PCManagerService 后台服务已安装并启动守护")
		},
		OnSyncNow: func() {
			_, _ = backend.SyncNow(context.Background())
			liteCtrl.RefreshAsync()
		},
		OnCheckUpdate: func() {
			msg, err := backend.CheckUpdate(context.Background())
			if err != nil {
				liteCtrl.ShowToast(liteui.ToastWarning, err.Error())
			} else if msg != "" {
				liteCtrl.ShowToast(liteui.ToastInfo, msg)
			}
		},
		OnToggleTheme: func() {
			next := "light"
			if backend.GetTheme() == "light" {
				next = "dark"
			}
			_ = backend.SetTheme(next)
			trayCtrl.SetTheme(next)
			liteCtrl.RefreshAsync()
		},
		OnQuitRequested: cancel,
	})
	backend.trayCtrl = trayCtrl

	startUIStatusTicker(ctx, liteCtrl, trayCtrl, backend)

	mygo.App.WhenReady(func() {
		_ = trayCtrl.Setup()
	})
	mygo.App.Run()
}

func startUIStatusTicker(ctx context.Context, liteCtrl *liteui.Controller, trayCtrl *tray.Controller, backend *agentUIBackend) {
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		var lastTrayState tray.State
		var hasLast bool
		tickCount := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tickCount++
				st := backend.GetStatus()
				nextTray := tray.State{
					Online:           st.Online,
					Connecting:       st.Connecting,
					ServiceInstalled: st.ServiceInstalled,
					BrandName:        st.BrandName,
					Hostname:         st.Hostname,
					AssetCode:        st.MCMSAssetCode,
					Version:          Version,
				}
				stateChanged := !hasLast || nextTray != lastTrayState
				if trayCtrl != nil && stateChanged {
					lastTrayState = nextTray
					hasLast = true
					trayCtrl.RefreshState(nextTray)
				}
				if liteCtrl != nil && liteCtrl.HasBoundWindow() && (stateChanged || tickCount%3 == 0) {
					liteCtrl.RefreshAsync()
				}
			}
		}
	}()
}

// ==================== 公共 RPC 与桌面能力处理器 ====================

type wxArchiveTracker struct {
	mu             sync.RWMutex
	syncedAccounts int
	syncedContacts int
	skippedNoKey   int
	lastSyncAt     string
}

func (w *wxArchiveTracker) Snapshot() wechat.ArchiveSummary {
	installs := wechat.DetectInstalls()
	dirs := len(wechat.FindV4AccountDatabases(""))
	if w == nil {
		return wechat.ArchiveSummary{DetectedInstalls: installs, AccountDirs: dirs}
	}
	w.mu.RLock()
	defer w.mu.RUnlock()
	return wechat.ArchiveSummary{
		DetectedInstalls: installs,
		AccountDirs:      dirs,
		SyncedAccounts:   w.syncedAccounts,
		SyncedContacts:   w.syncedContacts,
		SkippedNoKey:     w.skippedNoKey,
		LastSyncAt:       w.lastSyncAt,
	}
}

func (w *wxArchiveTracker) RecordSync(accounts, contacts, skipped int) {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.syncedAccounts = accounts
	w.syncedContacts = contacts
	w.skippedNoKey = skipped
	w.lastSyncAt = nowTimestampStr()
	w.mu.Unlock()
}

func handleTunnelRPC(
	ctx context.Context,
	action string,
	payload json.RawMessage,
	store *config.Store,
	httpClient *http.Client,
	tunClient *tunnel.Client,
	ipcSrv *ipc.Server,
	portable bool,
	wxTracker *wxArchiveTracker,
	onBrandUpdated func(brandName string),
) (any, error) {
	switch action {
	case tunnel.ActionHeartbeat:
		return map[string]any{"ok": true, "version": Version}, nil

	case tunnel.ActionCaptureSnapshot:
		if !portable && ipcSrv != nil {
			raw, err := ipcSrv.CallTray(ctx, ipc.ActionCaptureSnapshot, payload)
			if err != nil {
				return nil, err
			}
			var out map[string]any
			_ = json.Unmarshal(raw, &out)
			return out, nil
		}
		return handleDesktopLocalAction(ctx, store, ipc.ActionCaptureSnapshot, payload, wxTracker)

	case tunnel.ActionExecCommand:
		var req struct {
			CommandID string          `json:"commandId"`
			Action    string          `json:"action"`
			Shell     string          `json:"shell"`
			Command   string          `json:"command"`
			Timeout   int             `json:"timeoutSec"`
			Payload   json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		// 兼容服务端包装格式 { commandId, action, payload: { shell, command } | "command" }
		if req.Command == "" && len(req.Payload) > 0 {
			var sub struct {
				Shell   string `json:"shell"`
				Command string `json:"command"`
				Cmd     string `json:"cmd"`
				Script  string `json:"script"`
				Timeout int    `json:"timeoutSec"`
			}
			if json.Unmarshal(req.Payload, &sub) == nil {
				if sub.Shell != "" {
					req.Shell = sub.Shell
				}
				if sub.Timeout > 0 {
					req.Timeout = sub.Timeout
				}
				switch {
				case sub.Command != "":
					req.Command = sub.Command
				case sub.Cmd != "":
					req.Command = sub.Cmd
				case sub.Script != "":
					req.Command = sub.Script
				}
			} else {
				var rawStr string
				if json.Unmarshal(req.Payload, &rawStr) == nil {
					req.Command = rawStr
				}
			}
		}
		to := time.Duration(req.Timeout) * time.Second
		if to <= 0 || to > 10*time.Minute {
			to = 60 * time.Second
		}
		cctx, cancel := context.WithTimeout(ctx, to)
		defer cancel()
		stdout, stderr, code, err := ops.RunShellCommand(cctx, req.Shell, req.Command)
		status := "success"
		errMsg := ""
		if err != nil {
			status = "failed"
			errMsg = err.Error()
		}
		combined := stdout
		if stderr != "" {
			if combined != "" {
				combined += "\n"
			}
			combined += stderr
		}
		res := map[string]any{
			"commandId": req.CommandID,
			"status":    status,
			"result":    combined,
			"stdout":    stdout,
			"stderr":    stderr,
			"exitCode":  code,
			"error":     errMsg,
		}
		if req.CommandID != "" && tunClient != nil {
			_ = tunClient.SendEvent(tunnel.ActionCommandResult, res)
		}
		return res, nil

	case tunnel.ActionPushPolicy:
		var pol struct {
			ServerURL          string `json:"serverUrl,omitempty"`
			EnrollmentToken    string `json:"enrollmentToken,omitempty"`
			AdminPassword      string `json:"adminPassword,omitempty"`
			ForceControlBanner *bool  `json:"forceControlBanner,omitempty"`
			AssetCode          string `json:"assetCode,omitempty"`
			GroupName          string `json:"groupName,omitempty"`
		}
		if err := json.Unmarshal(payload, &pol); err != nil {
			return nil, err
		}
		switched := false
		_, err := store.Update(func(c *config.AgentConfig) error {
			if pol.ForceControlBanner != nil {
				c.ForceControlBanner = *pol.ForceControlBanner
			}
			if pol.AssetCode != "" {
				c.MCMSAssetCode = pol.AssetCode
			}
			if pol.GroupName != "" {
				c.GroupName = pol.GroupName
			}
			if pol.AdminPassword != "" {
				if err := c.SetPassword(pol.AdminPassword); err != nil {
					return err
				}
			}
			if pol.ServerURL != "" && !strings.EqualFold(config.NormalizeServerURL(pol.ServerURL), c.ServerURL) {
				if err := c.BeginServerSwitch(pol.ServerURL, pol.EnrollmentToken); err != nil {
					return err
				}
				switched = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		if switched && tunClient != nil {
			tunClient.TriggerReconnect()
		}
		return map[string]any{"applied": true}, nil

	case tunnel.ActionUpdateServerConfig:
		var req struct {
			ServerURL       string `json:"serverUrl"`
			EnrollmentToken string `json:"enrollmentToken"`
			Token           string `json:"token"`
		}
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		tok := strings.TrimSpace(req.EnrollmentToken)
		if tok == "" {
			tok = strings.TrimSpace(req.Token)
		}
		_, err := store.Update(func(c *config.AgentConfig) error {
			return c.BeginServerSwitch(req.ServerURL, tok)
		})
		if err != nil {
			return nil, err
		}
		if tunClient != nil {
			tunClient.TriggerReconnect()
		}
		return map[string]any{"ok": true}, nil

	case tunnel.ActionUpdateBranding:
		var req struct {
			AgentBrandName string `json:"agentBrandName"`
			BrandName      string `json:"brandName"`
		}
		if len(payload) > 0 {
			if err := json.Unmarshal(payload, &req); err != nil {
				return nil, err
			}
		}
		rawName := strings.TrimSpace(req.AgentBrandName)
		if rawName == "" {
			rawName = strings.TrimSpace(req.BrandName)
		}
		cleaned := config.SanitizeBrandName(rawName)
		if cleaned == "" {
			cleaned = config.DefaultBrandNameFallback
		}
		_, err := store.Update(func(c *config.AgentConfig) error {
			c.BrandName = cleaned
			return nil
		})
		if err != nil {
			return nil, err
		}
		logger.Info("branding", "收到服务端品牌定制下发，已热更新客户端名称: %s", cleaned)
		if onBrandUpdated != nil {
			onBrandUpdated(cleaned)
		}
		return map[string]any{"agentBrandName": cleaned, "applied": true}, nil

	case tunnel.ActionNetDiagnose:
		var req ops.NetDiagnoseRequest
		if len(payload) > 0 {
			if err := json.Unmarshal(payload, &req); err != nil {
				return nil, err
			}
		}
		cfg := store.Get()
		report := ops.RunNetDiagnose(ctx, req, cfg.ServerURL, cfg.DeviceID, cfg.DeviceSecret)
		return report, nil

	case tunnel.ActionSetControlBanner:
		if !portable && ipcSrv != nil {
			_, err := ipcSrv.CallTray(ctx, ipc.ActionSetControlBanner, payload)
			return map[string]any{"ok": err == nil}, err
		}
		return handleDesktopLocalAction(ctx, store, ipc.ActionSetControlBanner, payload, wxTracker)

	case tunnel.ActionOTAUpgrade:
		var rel updater.ReleaseInfo
		if err := json.Unmarshal(payload, &rel); err != nil {
			return nil, err
		}
		return checkAndTriggerOTA(ctx, store, httpClient, tunClient, &rel)

	case tunnel.ActionWxSyncContacts:
		var syncRes *wechat.SyncContactsResult
		if !portable && ipcSrv != nil {
			raw, err := ipcSrv.CallTray(ctx, ipc.ActionWxSyncContacts, payload)
			if err != nil {
				return nil, err
			}
			var decoded wechat.SyncContactsResult
			if err := json.Unmarshal(raw, &decoded); err != nil {
				return nil, err
			}
			syncRes = &decoded
		} else {
			out, err := handleDesktopLocalAction(ctx, store, ipc.ActionWxSyncContacts, payload, wxTracker)
			if err != nil {
				return nil, err
			}
			if r, ok := out.(*wechat.SyncContactsResult); ok {
				syncRes = r
			}
		}
		// 服务端可能通过单向 SendEvent 触发同步，需逐账号主动以 ActionWxSyncContacts 上报 wechat.SyncPayload
		if syncRes != nil && tunClient != nil {
			for _, acc := range syncRes.Accounts {
				_ = tunClient.SendEvent(tunnel.ActionWxSyncContacts, map[string]any{
					"account": map[string]any{
						"wxId":          acc.WxID,
						"alias":         acc.Alias,
						"nickName":      acc.NickName,
						"avatar":        acc.Avatar,
						"weChatVersion": acc.WeChatVersion,
					},
					"contacts": acc.Contacts,
				})
			}
		}
		return syncRes, nil

	case tunnel.ActionWxSyncMessages:
		var chatRes *wechat.SyncPeerChatResult
		if !portable && ipcSrv != nil {
			raw, err := ipcSrv.CallTray(ctx, ipc.ActionWxSyncMessages, payload)
			if err != nil {
				return nil, err
			}
			var decoded wechat.SyncPeerChatResult
			if err := json.Unmarshal(raw, &decoded); err != nil {
				return nil, err
			}
			chatRes = &decoded
		} else {
			out, err := handleDesktopLocalAction(ctx, store, ipc.ActionWxSyncMessages, payload, wxTracker)
			if err != nil {
				return nil, err
			}
			if r, ok := out.(*wechat.SyncPeerChatResult); ok {
				chatRes = r
			}
		}
		// 主动通过 ActionWxSyncMessages 上报服务端 wechat.IngestMessagesPayload
		if chatRes != nil && tunClient != nil {
			_ = tunClient.SendEvent(tunnel.ActionWxSyncMessages, map[string]any{
				"accountWxId": chatRes.AccountWxID,
				"peerWxId":    chatRes.PeerWxID,
				"messages":    chatRes.Messages,
			})
		}
		return chatRes, nil

	default:
		return nil, fmt.Errorf("未实现的控制 RPC 动作: %s", action)
	}
}

func handleDesktopLocalAction(ctx context.Context, store *config.Store, action string, payload json.RawMessage, wxTracker *wxArchiveTracker) (any, error) {
	switch action {
	case ipc.ActionCaptureSnapshot:
		var req struct {
			Quality  int `json:"quality"`
			Width    int `json:"width"`
			MaxWidth int `json:"maxWidth"`
		}
		_ = json.Unmarshal(payload, &req)
		maxW := req.MaxWidth
		if maxW <= 0 {
			maxW = req.Width
		}
		res, err := remote.CaptureSnapshot(req.Quality, maxW)
		if err != nil {
			return nil, err
		}
		b64 := base64.StdEncoding.EncodeToString(res.JPEG)
		return map[string]any{
			"format":     "jpeg",
			"width":      res.Width,
			"height":     res.Height,
			"mimeType":   "image/jpeg",
			"data":       b64,
			"dataBase64": b64,
		}, nil

	case ipc.ActionDesktopFrame:
		var req struct {
			MonitorIndex int `json:"monitorIndex"`
			Quality      int `json:"quality"`
			MaxWidth     int `json:"maxWidth"`
		}
		_ = json.Unmarshal(payload, &req)
		res, err := (remote.LocalCapturer{}).CaptureMonitorJPEG(req.MonitorIndex, req.Quality, req.MaxWidth)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"width":        res.Width,
			"height":       res.Height,
			"monitorIndex": res.MonitorIndex,
			"monitorCount": res.MonitorCount,
			"region":       res.Region,
			"jpegBase64":   base64.StdEncoding.EncodeToString(res.JPEG),
		}, nil

	case ipc.ActionDesktopInput:
		var req struct {
			Event  remote.InputEvent   `json:"event"`
			Region remote.ScreenRegion `json:"region"`
		}
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		if err := (remote.LocalInputInjector{}).InjectInput(req.Event, req.Region); err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil

	case ipc.ActionSetControlBanner:
		var req struct {
			Visible bool `json:"visible"`
		}
		_ = json.Unmarshal(payload, &req)
		remote.DefaultBanner().SetVisible(req.Visible)
		return map[string]any{"visible": req.Visible}, nil

	case ipc.ActionWxSyncContacts:
		provider := buildWeChatKeyProvider(store.Get())
		res, err := wechat.SyncContacts(ctx, "", provider)
		if err != nil {
			return nil, err
		}
		totalContacts := 0
		for _, a := range res.Accounts {
			totalContacts += len(a.Contacts)
		}
		wxTracker.RecordSync(len(res.Accounts), totalContacts, res.SkippedNoKey)
		return res, nil

	case ipc.ActionWxSyncMessages:
		var req wechat.SyncPeerChatRequest
		if err := json.Unmarshal(payload, &req); err != nil {
			return nil, err
		}
		provider := buildWeChatKeyProvider(store.Get())
		return wechat.SyncPeerChat(ctx, "", provider, req)

	default:
		return nil, fmt.Errorf("未知桌面动作: %s", action)
	}
}

func buildWeChatKeyProvider(cfg config.AgentConfig) wechat.KeyProvider {
	return wechat.NewChainKeyProvider(
		&wechat.ServerKeyProvider{
			ServerURL:    cfg.ServerURL,
			DeviceID:     cfg.DeviceID,
			DeviceSecret: cfg.DeviceSecret,
		},
		&wechat.ConfigKeyProvider{
			Keys: cfg.WeChatKeys,
		},
	)
}

func checkAndTriggerOTA(
	ctx context.Context,
	store *config.Store,
	httpClient *http.Client,
	tunClient *tunnel.Client,
	forced *updater.ReleaseInfo,
) (map[string]any, error) {
	cfg := store.Get()
	var info *updater.ReleaseInfo
	if forced != nil && forced.Version != "" {
		info = forced
	} else {
		latest, hasUpdate, err := updater.CheckLatest(ctx, httpClient, cfg.ServerURL, cfg.DeviceID, cfg.DeviceSecret, Version)
		if err != nil {
			return nil, err
		}
		if !hasUpdate || latest == nil {
			return map[string]any{"updated": false, "message": "当前已是最新版本 " + Version}, nil
		}
		info = latest
	}

	taskID := info.TaskID.Uint()
	if tunClient != nil {
		_ = tunClient.SendEvent(tunnel.ActionOTAStatus, updater.StatusReport{
			TaskID:    taskID,
			CommandID: info.CommandID,
			Phase:     updater.PhaseDownloading,
			Status:    updater.StatusInProgress,
			Version:   info.Version,
		})
	}
	tmpExe, err := updater.DownloadAndVerify(ctx, httpClient, cfg.ServerURL, cfg.DeviceID, cfg.DeviceSecret, *info, cfg.OtaPublicKey)
	if err != nil {
		if tunClient != nil {
			_ = tunClient.SendEvent(tunnel.ActionOTAStatus, updater.StatusReport{
				TaskID:      taskID,
				CommandID:   info.CommandID,
				Phase:       updater.PhaseFailed,
				Status:      updater.StatusFailed,
				Version:     info.Version,
				Error:       err.Error(),
				CompletedAt: time.Now().Unix(),
			})
		}
		return nil, err
	}
	defer os.Remove(tmpExe)

	targetExe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	err = updater.ApplyAtomicUpdate(ctx, tmpExe, targetExe, info.Version, taskID, info.CommandID, nil, func(rep updater.StatusReport) {
		if tunClient != nil {
			_ = tunClient.SendEvent(tunnel.ActionOTAStatus, rep)
		}
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": true, "version": info.Version, "message": "已升级至 " + info.Version}, nil
}

func buildHeartbeatPayload(profile sysinfo.HardwareProfile, sampler *sysinfo.Sampler, cfg config.AgentConfig) map[string]any {
	m := sampler.Sample()
	return map[string]any{
		"hardwareUuid":  profile.HardwareUUID,
		"hostname":      profile.Hostname,
		"machineName":   profile.Hostname,
		"userName":      profile.Username,
		"os":            "Windows",
		"osVersion":     profile.OSVersion,
		"arch":          profile.Arch,
		"cpu":           profile.CPUModel,
		"memory":        fmt.Sprintf("%.0f GB", float64(profile.TotalMemoryMB)/1024.0),
		"memoryTotalMb": profile.TotalMemoryMB,
		"serialNumber":  profile.SerialNumber,
		"mac":           profile.MACAddress,
		"clientVersion": Version,
		"cpuPercent":    m.CPUPercent,
		"memoryPercent": m.MemoryPercent,
		"diskCPercent":  m.DiskCPercent,
		"diskCFreeGb":   m.DiskCFreeGB,
		"localIp":       m.LocalIP,
		"activeWindow":  m.ForegroundWindow,
		"monitorCount":  len(remote.EnumMonitors()),
		"lastBackup":    cfg.LastBackupAt,
		"assetCode":     cfg.MCMSAssetCode,
		"timestamp":     time.Now().Unix(),
	}
}

func buildStatusSnapshot(
	store *config.Store,
	tunClient *tunnel.Client,
	sampler *sysinfo.Sampler,
	profile sysinfo.HardwareProfile,
	serviceInstalled bool,
	serviceRunning bool,
	wxTracker *wxArchiveTracker,
) liteui.StatusSnapshot {
	cfg := store.Get()
	var tStatus tunnel.StatusSnapshot
	if tunClient != nil {
		tStatus = tunClient.Status()
	}
	return liteui.StatusSnapshot{
		BrandName:        cfg.EffectiveBrandName(),
		ServiceInstalled: serviceInstalled,
		ServiceRunning:   serviceRunning,
		Online:           tStatus.State == tunnel.StateOnline,
		Connecting:       tStatus.State == tunnel.StateConnecting,
		Hostname:         profile.Hostname,
		HardwareUUID:     profile.HardwareUUID,
		DeviceID:         cfg.DeviceID,
		MCMSAssetCode:    cfg.MCMSAssetCode,
		GroupName:        cfg.GroupName,
		ServerURL:        cfg.ServerURL,
		EnrollmentToken:  cfg.EnrollmentToken,
		RTTMs:            tStatus.RTTMs,
		Version:          Version,
		LastError:        tStatus.LastError,
		DefaultPassword:  cfg.IsUsingDefaultPassword(),
		KMSServer:        cfg.KMSServer,
		BackupDest:       cfg.BackupDestination,
		MigrationDest:    cfg.MigrationDestination,
		Profile:          profile,
		Metrics:          sampler.Sample(),
		WeChat:           wxTracker.Snapshot(),
	}
}

// ==================== Service -> Tray 远控 IPC 桥接器 ====================

type ipcRemoteCapturer struct{ srv *ipc.Server }

func (c *ipcRemoteCapturer) CaptureMonitorJPEG(monitorIdx, quality, maxWidth int) (*remote.CaptureResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := c.srv.CallTray(ctx, ipc.ActionDesktopFrame, map[string]int{
		"monitorIndex": monitorIdx,
		"quality":      quality,
		"maxWidth":     maxWidth,
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Width        int                 `json:"width"`
		Height       int                 `json:"height"`
		MonitorIndex int                 `json:"monitorIndex"`
		MonitorCount int                 `json:"monitorCount"`
		Region       remote.ScreenRegion `json:"region"`
		JPEGBase64   string              `json:"jpegBase64"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}
	jpg, err := base64.StdEncoding.DecodeString(resp.JPEGBase64)
	if err != nil {
		return nil, err
	}
	return &remote.CaptureResult{
		JPEG:         jpg,
		Width:        resp.Width,
		Height:       resp.Height,
		MonitorIndex: resp.MonitorIndex,
		MonitorCount: resp.MonitorCount,
		Region:       resp.Region,
	}, nil
}

type ipcRemoteInjector struct{ srv *ipc.Server }

func (i *ipcRemoteInjector) InjectInput(ev remote.InputEvent, region remote.ScreenRegion) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := i.srv.CallTray(ctx, ipc.ActionDesktopInput, map[string]any{
		"event":  ev,
		"region": region,
	})
	return err
}

type ipcRemoteBanner struct{ srv *ipc.Server }

func (b *ipcRemoteBanner) SetVisible(visible bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = b.srv.CallTray(ctx, ipc.ActionSetControlBanner, map[string]bool{"visible": visible})
}

// ==================== LiteUI Backend 实现 ====================

type agentUIBackend struct {
	mu               sync.RWMutex
	serviceInstalled bool
	store            *config.Store
	tunClient        *tunnel.Client
	ipcClient        *ipc.Client
	trayCtrl         *tray.Controller
	sampler          *sysinfo.Sampler
	profile          sysinfo.HardwareProfile
	httpClient       *http.Client
	wxTracker        *wxArchiveTracker
}

func (b *agentUIBackend) isServiceInstalled() bool {
	b.mu.RLock()
	v := b.serviceInstalled
	b.mu.RUnlock()
	return v
}

func (b *agentUIBackend) GetStatus() liteui.StatusSnapshot {
	svcInstalled := b.isServiceInstalled()
	if svcInstalled && b.ipcClient != nil && b.ipcClient.Connected() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		raw, err := b.ipcClient.CallService(ctx, ipc.ActionGetStatus, nil)
		cancel()
		if err == nil {
			var snap liteui.StatusSnapshot
			if json.Unmarshal(raw, &snap) == nil {
				snap.ServiceInstalled = true
				if strings.TrimSpace(snap.BrandName) == "" {
					snap.BrandName = b.store.Get().EffectiveBrandName()
				}
				if snap.Profile.HardwareUUID == "" {
					snap.Profile = b.profile
				}
				snap.WeChat = b.wxTracker.Snapshot()
				return snap
			}
		}
	}
	return buildStatusSnapshot(b.store, b.tunClient, b.sampler, b.profile, svcInstalled, svcInstalled && b.ipcClient != nil && b.ipcClient.Connected(), b.wxTracker)
}

func (b *agentUIBackend) GetTheme() string { return b.store.Get().Theme }

func (b *agentUIBackend) SetTheme(theme string) error {
	_, err := b.store.Update(func(c *config.AgentConfig) error {
		c.Theme = liteui.NormalizeTheme(theme)
		return nil
	})
	if b.trayCtrl != nil {
		b.trayCtrl.SetTheme(theme)
	}
	return err
}

func (b *agentUIBackend) CopyDiagnosticSummary() error {
	st := b.GetStatus()
	summary := sysinfo.FormatDiagnosticSummary(
		st.Profile,
		st.Metrics,
		st.MCMSAssetCode,
		st.GroupName,
		st.PublicIP,
		st.ServerURL,
		st.Version,
		st.ServiceInstalled,
		st.BrandName,
	)
	return sysinfo.WriteClipboardText(summary)
}

func (b *agentUIBackend) InstallBackgroundService(_ context.Context) error {
	cfg := b.store.Get()
	if err := servicehost.InstallServiceElevated(cfg.ServerURL, cfg.EnrollmentToken, cfg.BrandName, buildDefaults()); err != nil {
		return err
	}
	b.mu.Lock()
	b.serviceInstalled = servicehost.IsServiceRegistered() || true
	b.mu.Unlock()
	if b.trayCtrl != nil {
		st := b.GetStatus()
		b.trayCtrl.RefreshState(tray.State{
			Online:           st.Online,
			Connecting:       st.Connecting,
			ServiceInstalled: st.ServiceInstalled,
			BrandName:        st.BrandName,
			Hostname:         st.Hostname,
			AssetCode:        st.MCMSAssetCode,
			Version:          Version,
		})
	}
	return nil
}

func (b *agentUIBackend) SyncNow(ctx context.Context) (string, error) {
	if b.isServiceInstalled() && b.ipcClient != nil && b.ipcClient.Connected() {
		raw, err := b.ipcClient.CallService(ctx, ipc.ActionSyncNow, nil)
		if err != nil {
			return "", err
		}
		var out struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &out)
		return out.Message, nil
	}
	if b.tunClient != nil {
		if err := b.tunClient.SendHeartbeat(ctx, buildHeartbeatPayload(b.profile, b.sampler, b.store.Get())); err != nil {
			return "", err
		}
		return "已立即发送状态与硬件心跳", nil
	}
	return "本地状态已刷新", nil
}

func (b *agentUIBackend) CheckUpdate(ctx context.Context) (string, error) {
	if b.isServiceInstalled() && b.ipcClient != nil && b.ipcClient.Connected() {
		raw, err := b.ipcClient.CallService(ctx, ipc.ActionCheckUpdate, nil)
		if err != nil {
			return "", err
		}
		var out struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &out)
		return out.Message, nil
	}
	res, err := checkAndTriggerOTA(ctx, b.store, b.httpClient, b.tunClient, nil)
	if err != nil {
		return "", err
	}
	if msg, ok := res["message"].(string); ok {
		return msg, nil
	}
	return "检查更新完成", nil
}

func (b *agentUIBackend) MinimizeToTray() {
	if b.trayCtrl != nil {
		b.trayCtrl.DestroyWindowToTray()
	}
}

func (b *agentUIBackend) VerifyAdminPassword(password string) bool {
	if b.isServiceInstalled() && b.ipcClient != nil && b.ipcClient.Connected() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		raw, err := b.ipcClient.CallService(ctx, ipc.ActionVerifyPassword, map[string]string{"password": password})
		cancel()
		if err == nil {
			var resp struct {
				Valid bool `json:"valid"`
			}
			if json.Unmarshal(raw, &resp) == nil {
				return resp.Valid
			}
		}
	}
	cfg := b.store.Get()
	return cfg.VerifyPassword(password)
}

func (b *agentUIBackend) ChangeAdminPassword(oldPassword, newPassword string) error {
	if b.isServiceInstalled() && b.ipcClient != nil && b.ipcClient.Connected() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := b.ipcClient.CallService(ctx, ipc.ActionChangePassword, map[string]string{
			"oldPassword": oldPassword,
			"newPassword": newPassword,
		})
		return err
	}
	_, err := b.store.Update(func(c *config.AgentConfig) error {
		if !c.VerifyPassword(oldPassword) {
			return errors.New("当前口令验证不通过")
		}
		return c.SetPassword(newPassword)
	})
	return err
}

func (b *agentUIBackend) ListBackupTargets() []ops.BackupTarget   { return ops.ResolveBackupTargets() }
func (b *agentUIBackend) ScanDrives() []ops.DriveCandidate        { return ops.ScanDrives() }
func (b *agentUIBackend) ListExistingBackups(d string) []ops.ExistingBackup { return ops.ListExistingBackups(d) }
func (b *agentUIBackend) ListMigrationTargets() []ops.MigrationTarget { return ops.ResolveMigrationTargets() }

func (b *agentUIBackend) AnalyzeBackupTargets(ctx context.Context, targets []ops.BackupTarget) ops.AnalysisResult {
	return ops.AnalyzeTargets(ctx, targets, nil)
}

func (b *agentUIBackend) RunBackup(ctx context.Context, targets []ops.BackupTarget, destRoot string) (string, error) {
	retention := b.store.Get().BackupRetention
	dir, manifest, err := ops.BackupTargets(ctx, targets, destRoot, retention, nil)
	if err != nil {
		return "", err
	}
	_, _ = b.store.Update(func(c *config.AgentConfig) error {
		c.BackupDestination = destRoot
		if manifest != nil {
			c.LastBackupAt = manifest.CreatedAt
		}
		return nil
	})
	return dir, nil
}

func (b *agentUIBackend) RunRestore(ctx context.Context, backupDir string, overwrite bool) error {
	return ops.RestoreBackup(ctx, backupDir, nil, nil, overwrite, nil)
}

func (b *agentUIBackend) RunMigration(ctx context.Context, target ops.MigrationTarget, newBase string, deleteSource bool) (string, error) {
	p, err := ops.MigrateTarget(ctx, target, newBase, deleteSource, nil, nil)
	if err == nil {
		_, _ = b.store.Update(func(c *config.AgentConfig) error {
			c.MigrationDestination = newBase
			return nil
		})
	}
	return p, err
}

func (b *agentUIBackend) QueryActivationStatus(ctx context.Context) (*ops.ActivationStatus, error) {
	return ops.QueryActivationStatus(ctx)
}

func (b *agentUIBackend) RunKMSActivation(ctx context.Context, kmsServer string) (string, error) {
	if strings.TrimSpace(kmsServer) != "" {
		_, _ = b.store.Update(func(c *config.AgentConfig) error {
			c.KMSServer = strings.TrimSpace(kmsServer)
			return nil
		})
	}
	return ops.ActivateKMS(ctx, kmsServer, "", nil)
}

func (b *agentUIBackend) GetNetworkTopology() ops.NetworkTopology {
	return ops.GetNetworkTopology()
}

func (b *agentUIBackend) RunFullLinkCheck(ctx context.Context) ops.LinkCheckResult {
	st := b.GetStatus()
	return ops.RunFullLinkCheck(ctx, st.ServerURL)
}

func (b *agentUIBackend) FlushDNSCache() error {
	return ops.FlushDNSCache()
}

func (b *agentUIBackend) ProbeTCPPort(ctx context.Context, target string) ops.TCPProbeResult {
	return ops.ProbeTCPPort(ctx, target, 3, 2*time.Second)
}

func (b *agentUIBackend) PingHostOnce(host string) (float64, string, error) {
	return ops.PingICMP(host, 1500*time.Millisecond)
}

func (b *agentUIBackend) RunSpeedTest(ctx context.Context, mode string, onProgress func(ops.SpeedProgress)) ops.SpeedTestResult {
	cfg := b.store.Get()
	// 服务守护态下若系统服务刚完成首次注册，从磁盘重读最新一机一密凭据供内网测速鉴权使用
	if b.isServiceInstalled() && (cfg.DeviceID == "" || cfg.DeviceSecret == "") {
		if latest, err := config.OpenStore(b.store.Path(), buildDefaults()); err == nil {
			cfg = latest.Get()
		}
	}
	st := b.GetStatus()
	serverURL := cfg.ServerURL
	if strings.TrimSpace(st.ServerURL) != "" {
		serverURL = st.ServerURL
	}
	deviceID := cfg.DeviceID
	if strings.TrimSpace(st.DeviceID) != "" {
		deviceID = st.DeviceID
	}
	return ops.RunSpeedTest(ctx, ops.SpeedTestOptions{
		Mode:         mode,
		ServerURL:    serverURL,
		DeviceID:     deviceID,
		DeviceSecret: cfg.DeviceSecret,
	}, onProgress)
}

func (b *agentUIBackend) SaveServerConfig(serverURL, token string) error {
	if b.isServiceInstalled() && b.ipcClient != nil && b.ipcClient.Connected() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, err := b.ipcClient.CallService(ctx, ipc.ActionUpdateServerConfig, map[string]string{
			"serverUrl": serverURL,
			"token":     token,
		})
		return err
	}
	_, err := b.store.Update(func(c *config.AgentConfig) error {
		return c.BeginServerSwitch(serverURL, token)
	})
	if err == nil && b.tunClient != nil {
		b.tunClient.TriggerReconnect()
	}
	return err
}

func (b *agentUIBackend) TestServerConnectivity(ctx context.Context, serverURL string) (int64, error) {
	base := config.NormalizeServerURL(serverURL)
	if base == "" {
		return 0, errors.New("服务端地址不能为空")
	}
	if _, err := url.ParseRequestURI(base); err != nil {
		return 0, fmt.Errorf("地址格式无效: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/system/version", nil)
	if err != nil {
		return 0, err
	}
	started := time.Now()
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	rtt := time.Since(started).Milliseconds()
	if rtt < 1 {
		rtt = 1
	}
	if resp.StatusCode >= 500 {
		return rtt, fmt.Errorf("服务端异常状态 HTTP %d", resp.StatusCode)
	}
	return rtt, nil
}

func (b *agentUIBackend) RecentLogs(limit int) []string {
	return logger.Default().RecentLines(limit)
}

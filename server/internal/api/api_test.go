package api

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pcmanager/pcmanager-server/internal/auth"
	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/store"
	"github.com/pcmanager/pcmanager-server/internal/tunnel"
	"github.com/xtaci/smux"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server, func()) {
	t.Helper()
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Server.GinMode = "test"
	cfg.Auth.JWTSecret = "test-jwt-secret-key-for-pcmanager-unit-tests"
	cfg.Security.EncryptionKey = "test-enc-secret-key-for-pcmanager-unit-tests"
	cfg.CRM.ApiKey = "crm-secret-api-key-2026"

	st, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := st.Seed(); err != nil {
		t.Fatalf("seed test db: %v", err)
	}

	jwtMgr := auth.NewJWTManager(cfg.Auth.JWTSecret, 24)
	srv := NewServer(Dependencies{
		Cfg:       cfg,
		BuildInfo: config.BuildInfo{Version: "1.0.0-test", Commit: "abc", BuildTime: "now"},
		Store:     st,
		JWT:       jwtMgr,
	})
	ts := httptest.NewServer(srv.Router())
	cleanup := func() {
		srv.hub.CloseAll()
		ts.Close()
		_ = st.Close()
	}
	return srv, ts, cleanup
}

func doJSON(t *testing.T, method, url string, headers map[string]string, body any) (*http.Response, []byte) {
	t.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, r)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func loginAdmin(t *testing.T, baseURL, user, pass string) string {
	t.Helper()
	resp, raw := doJSON(t, http.MethodPost, baseURL+"/api/v1/auth/login", nil, map[string]string{
		"username": user,
		"password": pass,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed (%d): %s", resp.StatusCode, string(raw))
	}
	var env struct {
		Code int `json:"code"`
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &env)
	if env.Code != 0 || env.Data.Token == "" {
		t.Fatalf("missing token in login response: %s", string(raw))
	}
	return env.Data.Token
}

func TestEndToEndTunnelWallDesktopRBACCRMAndOpenAPI(t *testing.T) {
	srv, ts, cleanup := newTestServer(t)
	defer cleanup()

	// 1. Bootstrap status before and after password change
	resp, raw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/auth/bootstrap-status", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"needsPasswordChange":true`) {
		t.Fatalf("expected needsPasswordChange=true initially, got: %s", string(raw))
	}

	adminTok := loginAdmin(t, ts.URL, "admin", "admin123")
	adminHdr := map[string]string{"Authorization": "Bearer " + adminTok}

	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/auth/change-password", adminHdr, map[string]string{
		"oldPassword": "admin123",
		"newPassword": "NewStrongPassword!2026",
	})
	if resp.StatusCode != 200 {
		t.Fatalf("change-password failed: %s", string(raw))
	}
	_, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/auth/bootstrap-status", nil, nil)
	if !strings.Contains(string(raw), `"needsPasswordChange":false`) {
		t.Fatalf("expected needsPasswordChange=false permanently after password change, got: %s", string(raw))
	}

	// 2. Agent Enrollment (idempotent by HardwareUUID)
	enrollPayload := map[string]any{
		"enrollmentToken": "PCM-DEFAULT-ENROLL-2026",
		"hardwareUuid":    "HW-E2E-PC-001",
		"hostname":        "DESKTOP-E2E",
		"machineName":     "DESKTOP-E2E",
		"userName":        "zhangsan",
		"os":              "Windows 11 Pro",
		"localIp":         "192.168.10.88",
		"clientVersion":   "1.0.0",
	}
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/enroll", nil, enrollPayload)
	if resp.StatusCode != 200 {
		t.Fatalf("enroll failed (%d): %s", resp.StatusCode, string(raw))
	}
	var enrollEnv struct {
		Data struct {
			ID           uint   `json:"id"`
			DeviceID     string `json:"deviceId"`
			DeviceSecret string `json:"deviceSecret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &enrollEnv)
	devID := enrollEnv.Data.ID
	devSecret := enrollEnv.Data.DeviceSecret
	if devID == 0 || enrollEnv.Data.DeviceID != fmt.Sprintf("%d", devID) || devSecret == "" {
		t.Fatalf("invalid enroll response: %s", string(raw))
	}

	// Verify install.ps1 generator
	resp, ps1Raw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/provision/install.ps1?token=PCM-DEFAULT-ENROLL-2026", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(ps1Raw), "PCM-DEFAULT-ENROLL-2026") || !strings.Contains(string(ps1Raw), "--install") {
		t.Fatalf("install.ps1 failed (%d): %s", resp.StatusCode, string(ps1Raw))
	}

	// 3. Agent establishes Smux v2 over WebSocket (/api/v1/agent/tunnel)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/tunnel"
	dialHdr := http.Header{}
	dialHdr.Set("X-Device-ID", fmt.Sprintf("%d", devID))
	dialHdr.Set("X-Device-Secret", devSecret)
	dialHdr.Set("X-Client-Version", "1.0.1")

	agentWS, _, err := websocket.DefaultDialer.Dial(wsURL, dialHdr)
	if err != nil {
		t.Fatalf("dial agent tunnel failed: %v", err)
	}
	defer agentWS.Close()

	clientSmux, err := smux.Client(tunnel.NewWSNetConn(agentWS), tunnel.SmuxConfig())
	if err != nil {
		t.Fatalf("smux client init failed: %v", err)
	}
	defer clientSmux.Close()

	// Open 0x01 CONTROL_RPC stream and send heartbeat + handle capture_snapshot & exec_command
	ctrlStream, err := clientSmux.OpenStream()
	if err != nil {
		t.Fatalf("open control stream: %v", err)
	}
	_, _ = ctrlStream.Write([]byte{tunnel.StreamControlRPC})

	// Send heartbeat request from agent
	hbPayload, _ := json.Marshal(map[string]any{
		"cpuPercent":    32.5,
		"memoryPercent": 61.2,
		"diskCPercent":  48.0,
		"localIp":       "192.168.10.88",
	})
	_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
		ID:      "hb-1",
		Type:    tunnel.FrameTypeRequest,
		Action:  tunnel.ActionHeartbeat,
		Payload: hbPayload,
	})
	hbAck, err := tunnel.ReadControlFrame(ctrlStream)
	if err != nil || hbAck.ID != "hb-1" || hbAck.OK == nil || !*hbAck.OK {
		t.Fatalf("unexpected heartbeat ack: %+v err=%v", hbAck, err)
	}

	// Mock agent background loops for 0x01 RPC & 0x02 DESKTOP_STREAM
	fakeJPEG := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0xFF, 0xD9}
	go func() {
		for {
			f, rErr := tunnel.ReadControlFrame(ctrlStream)
			if rErr != nil {
				return
			}
			switch f.Action {
			case tunnel.ActionCaptureSnapshot:
				pl, _ := json.Marshal(map[string]any{
					"format": "jpeg",
					"width":  1280,
					"height": 800,
					"data":   base64.StdEncoding.EncodeToString(fakeJPEG),
				})
				_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
					ID:      f.ID,
					Type:    tunnel.FrameTypeResponse,
					Action:  f.Action,
					OK:      tunnel.BoolPtr(true),
					Payload: pl,
				})
			case tunnel.ActionExecCommand:
				pl, _ := json.Marshal(map[string]any{"output": "PONG-OK"})
				_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
					ID:      f.ID,
					Type:    tunnel.FrameTypeResponse,
					Action:  f.Action,
					OK:      tunnel.BoolPtr(true),
					Payload: pl,
				})
			}
		}
	}()

	desktopStreamClosed := make(chan struct{}, 1)
	go func() {
		for {
			st, aErr := clientSmux.AcceptStream()
			if aErr != nil {
				return
			}
			go func(stream *smux.Stream) {
				defer func() {
					_ = stream.Close()
					select {
					case desktopStreamClosed <- struct{}{}:
					default:
					}
				}()
				var kind [1]byte
				if _, err := io.ReadFull(stream, kind[:]); err != nil || kind[0] != tunnel.StreamDesktop {
					return
				}
				// Read initial start control frame
				ft, _, err := tunnel.ReadDesktopFrame(stream)
				if err != nil || ft != tunnel.DesktopFrameControl {
					return
				}
				// Send one 8B header + fakeJPEG video frame
				pkt := make([]byte, 8+len(fakeJPEG))
				binary.BigEndian.PutUint16(pkt[0:2], 1280)
				binary.BigEndian.PutUint16(pkt[2:4], 800)
				pkt[4] = 0
				pkt[5] = 1
				copy(pkt[8:], fakeJPEG)
				_ = tunnel.WriteDesktopFrame(stream, tunnel.DesktopFrameVideo, pkt)

				// Echo any control frames until stream closes
				for {
					ft, data, rErr := tunnel.ReadDesktopFrame(stream)
					if rErr != nil {
						return
					}
					if ft == tunnel.DesktopFrameControl {
						_ = tunnel.WriteDesktopFrame(stream, tunnel.DesktopFrameControl, data)
					}
				}
			}(st)
		}
	}()

	// 4. Device Wall Capture & Snapshot retrieval
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/devices/wall/capture", adminHdr, map[string]any{"force": true})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"captured":1`) {
		t.Fatalf("wall capture failed (%d): %s", resp.StatusCode, string(raw))
	}

	resp, snapBytes := doJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/devices/%d/snapshot", ts.URL, devID), adminHdr, nil)
	if resp.StatusCode != 200 || !bytes.Equal(snapBytes, fakeJPEG) {
		t.Fatalf("snapshot mismatch: status=%d len=%d", resp.StatusCode, len(snapBytes))
	}

	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/devices/wall", adminHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"hasSnapshot":true`) || !strings.Contains(string(raw), `"online":true`) {
		t.Fatalf("devices wall missing expected fields: %s", string(raw))
	}

	// 5. Synchronous RPC exec_command
	resp, raw = doJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/command", ts.URL, devID), adminHdr, map[string]any{
		"action":  "ping",
		"payload": map[string]any{"msg": "hi"},
		"wait":    true,
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "PONG-OK") {
		t.Fatalf("exec_command failed (%d): %s", resp.StatusCode, string(raw))
	}

	// 6. Real-Time Desktop WS 0x02 loopback (observe permission blocks control input, closing WS closes Smux stream)
	obsRole := model.Role{Code: "observer_only", Name: "只读观察员", DataScope: "all", Status: 1}
	srv.db.Create(&obsRole)
	srv.db.Create(&model.RolePermission{RoleID: obsRole.ID, PermissionCode: "device:remote:observe"})
	obsHash, _ := auth.HashPassword("obs123456")
	obsUser := model.User{Username: "observer", PasswordHash: obsHash, Status: 1}
	srv.db.Create(&obsUser)
	srv.db.Create(&model.UserRole{UserID: obsUser.ID, RoleID: obsRole.ID})
	obsTok := loginAdmin(t, ts.URL, "observer", "obs123456")

	desktopWSURL := fmt.Sprintf("ws%s/api/v1/devices/%d/desktop/ws?mode=observe&token=%s", strings.TrimPrefix(ts.URL, "http"), devID, obsTok)
	adminDeskWS, _, err := websocket.DefaultDialer.Dial(desktopWSURL, nil)
	if err != nil {
		t.Fatalf("dial desktop ws failed: %v", err)
	}
	// Read session init notice (text) + video frame (binary)
	gotVideo := false
	_ = adminDeskWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	for i := 0; i < 3; i++ {
		mt, data, rErr := adminDeskWS.ReadMessage()
		if rErr != nil {
			t.Fatalf("read desktop ws msg: %v", rErr)
		}
		if mt == websocket.BinaryMessage && len(data) == 8+len(fakeJPEG) {
			gotVideo = true
			break
		}
	}
	if !gotVideo {
		t.Fatal("did not receive expected binary video frame over 0x02 desktop stream")
	}
	// Observer sends mouse input -> server must reject with JSON error instead of forwarding
	_ = adminDeskWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"mouse","x":100,"y":100}`))
	mt, warnMsg, err := adminDeskWS.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(warnMsg), "device:remote:observe") {
		t.Fatalf("expected observe-only rejection warning, got mt=%d msg=%q err=%v", mt, string(warnMsg), err)
	}
	// Observer attempts to upgrade mode via config -> server must reject
	_ = adminDeskWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"config","mode":"control"}`))
	mt, warnMsg, err = adminDeskWS.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(warnMsg), "device:remote:observe") {
		t.Fatalf("expected config mode=control rejection for observer, got mt=%d msg=%q err=%v", mt, string(warnMsg), err)
	}
	_ = adminDeskWS.Close()
	select {
	case <-desktopStreamClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("expected Smux 0x02 stream to close immediately after browser WS disconnected")
	}

	// Admin (has device:remote:control) connects in default observe mode -> mouse input must still be blocked until switching to control!
	adminDeskURL := fmt.Sprintf("ws%s/api/v1/devices/%d/desktop/ws?mode=observe&token=%s", strings.TrimPrefix(ts.URL, "http"), devID, adminTok)
	adminCtrlWS, _, err := websocket.DefaultDialer.Dial(adminDeskURL, nil)
	if err != nil {
		t.Fatalf("dial admin desktop ws failed: %v", err)
	}
	_ = adminCtrlWS.SetReadDeadline(time.Now().Add(3 * time.Second))
	// Drain initial session notice + first video frame
	for i := 0; i < 2; i++ {
		if _, _, err := adminCtrlWS.ReadMessage(); err != nil {
			t.Fatalf("drain admin ws init: %v", err)
		}
	}
	_ = adminCtrlWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"mouse","x":0.5,"y":0.5}`))
	mt, warnMsg, err = adminCtrlWS.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(warnMsg), "observe") {
		t.Fatalf("expected admin in observe mode to be blocked from sending mouse input, got mt=%d msg=%q err=%v", mt, string(warnMsg), err)
	}
	// Switch to control mode via config -> mouse input now forwarded & echoed by mock agent
	_ = adminCtrlWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"config","mode":"control"}`))
	mt, echoCfg, err := adminCtrlWS.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(echoCfg), `"control"`) {
		t.Fatalf("expected config mode=control forwarded to agent, got mt=%d msg=%q err=%v", mt, string(echoCfg), err)
	}
	_ = adminCtrlWS.WriteMessage(websocket.TextMessage, []byte(`{"type":"mouse","x":0.5,"y":0.5}`))
	mt, echoMouse, err := adminCtrlWS.ReadMessage()
	if err != nil || mt != websocket.TextMessage || !strings.Contains(string(echoMouse), `"mouse"`) {
		t.Fatalf("expected mouse forwarded after switching to control mode, got mt=%d msg=%q err=%v", mt, string(echoMouse), err)
	}
	_ = adminCtrlWS.Close()
	select {
	case <-desktopStreamClosed:
	case <-time.After(3 * time.Second):
		t.Fatal("expected admin Smux 0x02 stream to close after WS disconnect")
	}

	// 7. Agent WeChat Sync + CRM API (/api/crm/*) + OpenAPI (/api/open/v1/*)
	agentHdr := map[string]string{
		"X-Device-ID":     fmt.Sprintf("%d", devID),
		"X-Device-Secret": devSecret,
	}
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/wechat/sync", agentHdr, map[string]any{
		"account": map[string]any{"wxId": "wxid_sale_e2e", "nickName": "销售E2E", "weChatVersion": 4},
		"contacts": []map[string]any{
			{"wxId": "wxid_crm_c1", "nickName": "王老板", "phone": "13900009999"},
		},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("agent wx sync failed: %s", string(raw))
	}

	// CRM unauthorized check
	resp, _ = doJSON(t, http.MethodGet, ts.URL+"/api/crm/contacts", map[string]string{"X-Api-Key": "wrong"}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong CRM X-Api-Key, got %d", resp.StatusCode)
	}
	// CRM authorized list + writeback + incremental query
	crmHdr := map[string]string{"X-Api-Key": "crm-secret-api-key-2026"}
	since := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	resp, raw = doJSON(t, http.MethodPut, ts.URL+"/api/crm/contacts/wxid_crm_c1", crmHdr, map[string]any{
		"level":        "VIP",
		"manageRemark": "已签合同",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("CRM writeback failed: %s", string(raw))
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/crm/contacts?level=VIP&updatedSince="+since, crmHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"wxId":"wxid_crm_c1"`) {
		t.Fatalf("CRM incremental contacts failed: %s", string(raw))
	}

	// AI chat-summary graceful unconfigured response
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/wechat/chat-summary", adminHdr, map[string]any{"hours": 24})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"configured":false`) {
		t.Fatalf("expected graceful configured=false AI response, got: %s", string(raw))
	}

	// OpenAPI key creation + /api/open/v1/devices & /api/open/v1/wechat/stats
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/openapi-keys", adminHdr, map[string]any{
		"name":        "MCMS-Sync",
		"permissions": []string{"openapi:device:list", "openapi:device:detail", "openapi:wechat:stats"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create openapi key failed: %s", string(raw))
	}
	var akEnv struct {
		Data struct {
			AccessKeyID string `json:"accessKeyId"`
			SecretKey   string `json:"secretKey"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &akEnv)
	openHdr := map[string]string{
		"X-Access-Key": akEnv.Data.AccessKeyID,
		"X-Secret-Key": akEnv.Data.SecretKey,
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/open/v1/devices", openHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "HW-E2E-PC-001") {
		t.Fatalf("OpenAPI devices failed: %s", string(raw))
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/open/v1/wechat/stats", openHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"contacts":1`) {
		t.Fatalf("OpenAPI wechat stats failed: %s", string(raw))
	}

	// 8. HTTP-level RBAC custom_groups DataScope isolation check (cross-group device detail/snapshot must return 403)
	otherGrp := model.DeviceGroup{Code: "isolated", Name: "隔离部门"}
	srv.db.Create(&otherGrp)
	scRole := model.Role{Code: "scoped_tester", Name: "隔离测试角色", DataScope: "custom_groups", Status: 1}
	srv.db.Create(&scRole)
	srv.db.Create(&model.RolePermission{RoleID: scRole.ID, PermissionCode: "device:list"})
	srv.db.Create(&model.RolePermission{RoleID: scRole.ID, PermissionCode: "device:detail"})
	srv.db.Create(&model.RolePermission{RoleID: scRole.ID, PermissionCode: "device:wall:view"})
	srv.db.Create(&model.RoleGroupScope{RoleID: scRole.ID, GroupID: otherGrp.ID})
	scHash, _ := auth.HashPassword("scoped123")
	scUser := model.User{Username: "scoped_user", PasswordHash: scHash, Status: 1}
	srv.db.Create(&scUser)
	srv.db.Create(&model.UserRole{UserID: scUser.ID, RoleID: scRole.ID})
	scTok := loginAdmin(t, ts.URL, "scoped_user", "scoped123")
	scHdr := map[string]string{"Authorization": "Bearer " + scTok}

	resp, _ = doJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/devices/%d", ts.URL, devID), scHdr, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-group device access, got %d", resp.StatusCode)
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/devices/wall", scHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"total":0`) {
		t.Fatalf("expected 0 devices in scoped wall, got (%d): %s", resp.StatusCode, string(raw))
	}

	// Verify audit-logs username & action filters
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/audit-logs?username=admin&action=change-password", adminHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "change-password") {
		t.Fatalf("audit-logs username/action filter failed (%d): %s", resp.StatusCode, string(raw))
	}

	// SPA fallback on non-/api route
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/devices/wall", nil, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), "PCManager") {
		t.Fatalf("expected SPA fallback HTML, got status=%d body=%s", resp.StatusCode, string(raw))
	}
}

func TestSystemBrandingCustomizationAndRealtimeBroadcast(t *testing.T) {
	srv, ts, cleanup := newTestServer(t)
	defer cleanup()

	// 1. Default branding across public & authenticated endpoints
	for _, ep := range []string{"/api/v1/system/version", "/api/v1/auth/bootstrap-status"} {
		resp, raw := doJSON(t, http.MethodGet, ts.URL+ep, nil, nil)
		if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"PCManager"`) {
			t.Fatalf("%s missing default agentBrandName: status=%d body=%s", ep, resp.StatusCode, string(raw))
		}
	}

	adminTok := loginAdmin(t, ts.URL, "admin", "admin123")
	adminHdr := map[string]string{"Authorization": "Bearer " + adminTok}

	resp, raw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/system/branding", adminHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"PCManager"`) || !strings.Contains(string(raw), `"defaultBrandName":"PCManager"`) {
		t.Fatalf("GET /api/v1/system/branding failed (%d): %s", resp.StatusCode, string(raw))
	}

	// Viewer role: GET allowed, PUT denied (403)
	var viewerRole model.Role
	srv.db.Where("code = ?", "viewer").First(&viewerRole)
	vHash, _ := auth.HashPassword("viewer123")
	vUser := model.User{Username: "brand_viewer", PasswordHash: vHash, Status: 1}
	srv.db.Create(&vUser)
	srv.db.Create(&model.UserRole{UserID: vUser.ID, RoleID: viewerRole.ID})
	vTok := loginAdmin(t, ts.URL, "brand_viewer", "viewer123")
	vHdr := map[string]string{"Authorization": "Bearer " + vTok}

	resp, _ = doJSON(t, http.MethodGet, ts.URL+"/api/v1/system/branding", vHdr, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer should read /system/branding, got %d", resp.StatusCode)
	}
	resp, _ = doJSON(t, http.MethodPut, ts.URL+"/api/v1/system/branding", vHdr, map[string]string{"agentBrandName": "非法修改"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer must NOT update /system/branding, got %d", resp.StatusCode)
	}

	// 2. Over-length (>32 runes) validation -> 400
	tooLong := strings.Repeat("企", 33)
	resp, raw = doJSON(t, http.MethodPut, ts.URL+"/api/v1/system/branding", adminHdr, map[string]string{"agentBrandName": tooLong})
	if resp.StatusCode != http.StatusBadRequest || !strings.Contains(string(raw), "32") {
		t.Fatalf("expected 400 for >32 rune brand name, got (%d): %s", resp.StatusCode, string(raw))
	}

	// 3. Connect an online Smux v2 agent to verify real-time update_branding broadcast & heartbeat ACK
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/enroll", nil, map[string]any{
		"token":         "PCM-DEFAULT-ENROLL-2026",
		"hardwareUuid":  "HW-BRAND-001",
		"hostname":      "BRAND-PC-01",
		"clientVersion": "1.0.0",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"PCManager"`) {
		t.Fatalf("initial enroll failed (%d): %s", resp.StatusCode, string(raw))
	}
	var enrollEnv struct {
		Data struct {
			DeviceID     string `json:"deviceId"`
			DeviceSecret string `json:"deviceSecret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &enrollEnv)

	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/tunnel"
	dialHdr := http.Header{}
	dialHdr.Set("X-Device-ID", enrollEnv.Data.DeviceID)
	dialHdr.Set("X-Device-Secret", enrollEnv.Data.DeviceSecret)
	dialHdr.Set("X-Client-Version", "1.0.0")

	agentWS, _, err := websocket.DefaultDialer.Dial(wsURL, dialHdr)
	if err != nil {
		t.Fatalf("dial agent tunnel: %v", err)
	}
	defer agentWS.Close()

	clientSmux, err := smux.Client(tunnel.NewWSNetConn(agentWS), tunnel.SmuxConfig())
	if err != nil {
		t.Fatalf("smux client: %v", err)
	}
	defer clientSmux.Close()

	ctrlStream, err := clientSmux.OpenStream()
	if err != nil {
		t.Fatalf("open control stream: %v", err)
	}
	_, _ = ctrlStream.Write([]byte{tunnel.StreamControlRPC})

	// Wait until server registers the control stream by sending one initial heartbeat
	_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
		ID:     "hb-init",
		Type:   tunnel.FrameTypeRequest,
		Action: tunnel.ActionHeartbeat,
	})
	if ack, err := tunnel.ReadControlFrame(ctrlStream); err != nil || ack.ID != "hb-init" {
		t.Fatalf("initial heartbeat ack failed: %+v err=%v", ack, err)
	}

	// Listen for inbound update_branding event frames on agent control stream
	brandEvents := make(chan string, 4)
	hbAcks := make(chan string, 4)
	go func() {
		for {
			f, rErr := tunnel.ReadControlFrame(ctrlStream)
			if rErr != nil {
				return
			}
			if f.Action == tunnel.ActionUpdateBranding {
				var pl struct {
					AgentBrandName string `json:"agentBrandName"`
				}
				_ = json.Unmarshal(f.Payload, &pl)
				brandEvents <- pl.AgentBrandName
			} else if f.Type == tunnel.FrameTypeResponse && f.Action == tunnel.ActionHeartbeat {
				var pl struct {
					AgentBrandName string `json:"agentBrandName"`
				}
				_ = json.Unmarshal(f.Payload, &pl)
				hbAcks <- pl.AgentBrandName
			}
		}
	}()

	// 4. Update branding (with surrounding spaces & control chars to verify sanitization)
	resp, raw = doJSON(t, http.MethodPut, ts.URL+"/api/v1/system/branding", adminHdr, map[string]string{
		"agentBrandName": "  智企电脑管家\r\n\t ",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"智企电脑管家"`) || !strings.Contains(string(raw), `"pushedOnlineCount":1`) {
		t.Fatalf("PUT /api/v1/system/branding failed (%d): %s", resp.StatusCode, string(raw))
	}

	select {
	case got := <-brandEvents:
		if got != "智企电脑管家" {
			t.Fatalf("expected live Smux update_branding='智企电脑管家', got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for real-time update_branding Smux event")
	}

	// Verify persistence in sys_settings & AuditLog action="system.branding.update"
	var setting model.SystemSetting
	if err := srv.db.Where(model.SystemSetting{Key: "agent_brand_name"}).First(&setting).Error; err != nil || setting.Value != "智企电脑管家" {
		t.Fatalf("expected persisted sys_settings agent_brand_name='智企电脑管家', got %+v err=%v", setting, err)
	}
	var auditCnt int64
	srv.db.Model(&model.AuditLog{}).Where("action = ?", "system.branding.update").Count(&auditCnt)
	if auditCnt == 0 {
		t.Fatal("expected AuditLog entry with action=system.branding.update")
	}

	// 5. Verify enroll, heartbeat ACK, version, bootstrap-status, and install.ps1 all reflect new brand name
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/enroll", nil, map[string]any{
		"token":        "PCM-DEFAULT-ENROLL-2026",
		"hardwareUuid": "HW-BRAND-002",
		"hostname":     "BRAND-PC-02",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"智企电脑管家"`) {
		t.Fatalf("enroll should return updated agentBrandName, got (%d): %s", resp.StatusCode, string(raw))
	}

	_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
		ID:     "hb-brand",
		Type:   tunnel.FrameTypeRequest,
		Action: tunnel.ActionHeartbeat,
	})
	select {
	case got := <-hbAcks:
		if got != "智企电脑管家" {
			t.Fatalf("expected heartbeat ACK agentBrandName='智企电脑管家', got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for heartbeat ACK")
	}

	resp, ps1Raw := doJSON(t, http.MethodGet, ts.URL+"/api/v1/provision/install.ps1?token=PCM-DEFAULT-ENROLL-2026", nil, nil)
	ps1 := string(ps1Raw)
	if resp.StatusCode != 200 || !strings.Contains(ps1, "智企电脑管家") || !strings.Contains(ps1, "--brand-name") {
		t.Fatalf("install.ps1 should include custom brand name and --brand-name flag:\n%s", ps1)
	}

	// 6. Empty string resets to default PCManager and broadcasts reset event
	resp, raw = doJSON(t, http.MethodPut, ts.URL+"/api/v1/system/branding", adminHdr, map[string]string{
		"agentBrandName": "   ",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"agentBrandName":"PCManager"`) {
		t.Fatalf("reset branding failed (%d): %s", resp.StatusCode, string(raw))
	}
	select {
	case got := <-brandEvents:
		if got != "PCManager" {
			t.Fatalf("expected reset Smux update_branding='PCManager', got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for reset update_branding Smux event")
	}
}

func TestAgentSpeedtestAndRemoteNetDiagnose(t *testing.T) {
	srv, ts, cleanup := newTestServer(t)
	defer cleanup()

	adminTok := loginAdmin(t, ts.URL, "admin", "admin123")
	adminHdr := map[string]string{"Authorization": "Bearer " + adminTok}

	// 1. Unauthenticated speedtest requests must return 401
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/agent/speedtest/ping"},
		{http.MethodGet, "/api/v1/agent/speedtest/down?bytes=65536"},
		{http.MethodPost, "/api/v1/agent/speedtest/up"},
	} {
		resp, _ := doJSON(t, tc.method, ts.URL+tc.path, nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("expected 401 for unauthenticated %s %s, got %d", tc.method, tc.path, resp.StatusCode)
		}
	}

	// 2. Enroll an agent to obtain X-Device-ID & X-Device-Secret
	resp, raw := doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/enroll", nil, map[string]any{
		"token":         "PCM-DEFAULT-ENROLL-2026",
		"hardwareUuid":  "HW-NETDIAG-001",
		"hostname":      "NETDIAG-PC-01",
		"clientVersion": "1.0.0",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enroll failed (%d): %s", resp.StatusCode, string(raw))
	}
	var enrollEnv struct {
		Data struct {
			ID           uint   `json:"id"`
			DeviceID     string `json:"deviceId"`
			DeviceSecret string `json:"deviceSecret"`
		} `json:"data"`
	}
	_ = json.Unmarshal(raw, &enrollEnv)
	devID := enrollEnv.Data.ID
	agentHdr := map[string]string{
		"X-Device-ID":     enrollEnv.Data.DeviceID,
		"X-Device-Secret": enrollEnv.Data.DeviceSecret,
	}

	// 3. Ping, streaming down (exact byte count + no-store), and streaming up
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/agent/speedtest/ping", agentHdr, nil)
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"pong":true`) || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("speedtest ping failed (%d): cc=%q body=%s", resp.StatusCode, resp.Header.Get("Cache-Control"), string(raw))
	}

	const downSize = 256 * 1024 // 256 KiB
	reqDown, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/v1/agent/speedtest/down?bytes=%d", ts.URL, downSize), nil)
	for k, v := range agentHdr {
		reqDown.Header.Set(k, v)
	}
	downResp, err := http.DefaultClient.Do(reqDown)
	if err != nil {
		t.Fatalf("speedtest down error: %v", err)
	}
	downBody, _ := io.ReadAll(downResp.Body)
	_ = downResp.Body.Close()
	if downResp.StatusCode != 200 || len(downBody) != downSize || downResp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("speedtest down mismatch: status=%d len=%d cc=%q", downResp.StatusCode, len(downBody), downResp.Header.Get("Cache-Control"))
	}

	const upSize = 192 * 1024
	reqUp, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/agent/speedtest/up", bytes.NewReader(make([]byte, upSize)))
	for k, v := range agentHdr {
		reqUp.Header.Set(k, v)
	}
	upResp, err := http.DefaultClient.Do(reqUp)
	if err != nil {
		t.Fatalf("speedtest up error: %v", err)
	}
	upBody, _ := io.ReadAll(upResp.Body)
	_ = upResp.Body.Close()
	if upResp.StatusCode != 200 || !strings.Contains(string(upBody), fmt.Sprintf(`"receivedBytes":%d`, upSize)) {
		t.Fatalf("speedtest up mismatch (%d): %s", upResp.StatusCode, string(upBody))
	}

	// 4. Concurrency guard: fill all 4 slots and verify 5th request gets HTTP 429
	for i := 0; i < speedtestMaxConcurrency; i++ {
		srv.speedtestSem <- struct{}{}
	}
	resp, raw = doJSON(t, http.MethodGet, ts.URL+"/api/v1/agent/speedtest/down?bytes=65536", agentHdr, nil)
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(raw), `"code":429`) {
		t.Fatalf("expected 429 when all 4 speedtest slots busy (down), got (%d): %s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSON(t, http.MethodPost, ts.URL+"/api/v1/agent/speedtest/up", agentHdr, map[string]string{"x": "1"})
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(string(raw), `"code":429`) {
		t.Fatalf("expected 429 when all 4 speedtest slots busy (up), got (%d): %s", resp.StatusCode, string(raw))
	}
	for i := 0; i < speedtestMaxConcurrency; i++ {
		<-srv.speedtestSem
	}

	// 5. Remote net-diagnose: offline device returns HTTP 409
	resp, raw = doJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/net-diagnose", ts.URL, devID), adminHdr, map[string]any{})
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(raw), `"code":409`) {
		t.Fatalf("expected 409 for offline device net-diagnose, got (%d): %s", resp.StatusCode, string(raw))
	}

	// 6. Cross-group DataScope check returns HTTP 403
	isoGrp := model.DeviceGroup{Code: "netdiag-iso", Name: "网诊隔离组"}
	srv.db.Create(&isoGrp)
	scRole := model.Role{Code: "netdiag_scoped", Name: "受限运维", DataScope: "custom_groups", Status: 1}
	srv.db.Create(&scRole)
	srv.db.Create(&model.RolePermission{RoleID: scRole.ID, PermissionCode: "device:command"})
	srv.db.Create(&model.RoleGroupScope{RoleID: scRole.ID, GroupID: isoGrp.ID})
	scHash, _ := auth.HashPassword("scoped123")
	scUser := model.User{Username: "netdiag_user", PasswordHash: scHash, Status: 1}
	srv.db.Create(&scUser)
	srv.db.Create(&model.UserRole{UserID: scUser.ID, RoleID: scRole.ID})
	scTok := loginAdmin(t, ts.URL, "netdiag_user", "scoped123")
	scHdr := map[string]string{"Authorization": "Bearer " + scTok}

	resp, _ = doJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/net-diagnose", ts.URL, devID), scHdr, map[string]any{"runLinkCheck": true})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-group net-diagnose, got %d", resp.StatusCode)
	}

	// 7. Bring agent online over Smux v2 and execute E2E net_diagnose RPC loopback
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/agent/tunnel"
	dialHdr := http.Header{}
	dialHdr.Set("X-Device-ID", enrollEnv.Data.DeviceID)
	dialHdr.Set("X-Device-Secret", enrollEnv.Data.DeviceSecret)
	dialHdr.Set("X-Client-Version", "1.0.0")

	agentWS, _, err := websocket.DefaultDialer.Dial(wsURL, dialHdr)
	if err != nil {
		t.Fatalf("dial agent tunnel: %v", err)
	}
	defer agentWS.Close()

	clientSmux, err := smux.Client(tunnel.NewWSNetConn(agentWS), tunnel.SmuxConfig())
	if err != nil {
		t.Fatalf("smux client: %v", err)
	}
	defer clientSmux.Close()

	ctrlStream, err := clientSmux.OpenStream()
	if err != nil {
		t.Fatalf("open control stream: %v", err)
	}
	_, _ = ctrlStream.Write([]byte{tunnel.StreamControlRPC})
	_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{ID: "nd-hb", Type: tunnel.FrameTypeRequest, Action: tunnel.ActionHeartbeat})
	if _, err := tunnel.ReadControlFrame(ctrlStream); err != nil {
		t.Fatalf("heartbeat ack: %v", err)
	}

	go func() {
		for {
			f, rErr := tunnel.ReadControlFrame(ctrlStream)
			if rErr != nil {
				return
			}
			if f.Action == tunnel.ActionNetDiagnose {
				var inReq struct {
					RunLinkCheck   bool   `json:"runLinkCheck"`
					RunSpeedTest   bool   `json:"runSpeedTest"`
					SpeedMode      string `json:"speedMode"`
					TCPProbeTarget string `json:"tcpProbeTarget"`
				}
				_ = json.Unmarshal(f.Payload, &inReq)
				report := map[string]any{
					"checkedAt": time.Now().UTC().Format(time.RFC3339),
					"topology": map[string]any{
						"adapterName":   "以太网",
						"description":   "Intel I225-V",
						"interfaceType": "ethernet",
						"linkSpeedMbps": 100,
						"linkDegraded":  true,
						"linkWarning":   "有线网卡当前协商速率仅 100 Mbps（百兆降速），请检查网线水晶头或交换机端口",
						"localIp":       "192.168.10.88",
						"cidrPrefix":    24,
						"macAddress":    "AA:BB:CC:DD:EE:FF",
						"gatewayIp":     "192.168.10.1",
						"dnsServers":    []string{"192.168.10.1", "223.5.5.5"},
					},
					"linkCheck": map[string]any{
						"verdict": "ok",
						"summary": "四层网络全链路正常",
						"advice":  "检测到百兆降速，建议更换六类网线",
						"hops": []map[string]any{
							{"layer": "L1_GATEWAY", "title": "默认网关", "target": "192.168.10.1", "status": "ok", "latencyMs": 1.2, "lossPercent": 0, "detail": "网关正常"},
						},
					},
					"tcpProbe": map[string]any{
						"target":       inReq.TCPProbeTarget,
						"reachable":    true,
						"attempts":     3,
						"succeeded":    3,
						"avgLatencyMs": 2.4,
					},
					"speedTest": map[string]any{
						"mode":         inReq.SpeedMode,
						"provider":     "PCManager 内网服务端",
						"downloadMbps": 94.6,
						"uploadMbps":   91.2,
						"pingMs":       1.5,
						"jitterMs":     0.3,
						"samplesMbps":  []float64{92.1, 95.0, 94.6},
					},
				}
				pl, _ := json.Marshal(report)
				_ = tunnel.WriteControlFrame(ctrlStream, &tunnel.ControlFrame{
					ID:      f.ID,
					Type:    tunnel.FrameTypeResponse,
					Action:  f.Action,
					OK:      tunnel.BoolPtr(true),
					Payload: pl,
				})
			}
		}
	}()

	resp, raw = doJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/devices/%d/net-diagnose", ts.URL, devID), adminHdr, map[string]any{
		"runLinkCheck":   true,
		"runSpeedTest":   true,
		"speedMode":      "server",
		"tcpProbeTarget": "192.168.10.1:80",
	})
	if resp.StatusCode != 200 || !strings.Contains(string(raw), `"linkDegraded":true`) || !strings.Contains(string(raw), `"downloadMbps":94.6`) || !strings.Contains(string(raw), `"target":"192.168.10.1:80"`) {
		t.Fatalf("remote net-diagnose E2E failed (%d): %s", resp.StatusCode, string(raw))
	}

	// Verify DeviceCommand & AuditLog recorded
	var cmdRec model.DeviceCommand
	if err := srv.db.Where("device_id = ? AND action = ?", devID, tunnel.ActionNetDiagnose).First(&cmdRec).Error; err != nil || cmdRec.Status != "success" || !strings.Contains(cmdRec.Result, "94.6Mbps") {
		t.Fatalf("expected recorded DeviceCommand for net_diagnose, got %+v err=%v", cmdRec, err)
	}
	var auditCnt int64
	srv.db.Model(&model.AuditLog{}).Where("action = ?", "device.net_diagnose").Count(&auditCnt)
	if auditCnt == 0 {
		t.Fatal("expected AuditLog entry for action=device.net_diagnose")
	}
}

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

package mcms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"github.com/pcmanager/pcmanager-server/internal/store"
)

func TestMcmsFixedAssetSyncPriorityAndSecretEncryption(t *testing.T) {
	st, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	var pushedBack map[string]any
	mockMcms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Access-Key") != "ak_test" || r.Header.Get("X-Secret-Key") != "sk_secret_123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/open/fixed-asset" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"code":  0,
				"total": 3,
				"data": []FixedAssetDTO{
					{ID: 101, Code: "ZC-0001", ExternalSystem: "pc-mgmt", ExternalID: "UUID-MATCH-1", CustodianEmployeeName: "张三", Location: "A座3楼", AssetStatus: "使用中"},
					{ID: 102, Code: "ZC-0002", SerialNumber: "SN-998877", CustodianEmployeeName: "李四", Location: "B座5楼", AssetStatus: "使用中"},
					{ID: 103, Code: "ZC-0003", Hostname: "FINANCE-PC-03", CustodianEmployeeName: "王五", Location: "C座2楼", AssetStatus: "闲置"},
				},
			})
			return
		}
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/open/fixed-asset/") {
			_ = json.NewDecoder(r.Body).Decode(&pushedBack)
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 0})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockMcms.Close()

	kp := security.NewKeyProtector("mcms-master-key")
	svc := NewSyncService(st.DB, kp)
	if err := svc.SaveConfig(Config{
		Enabled:          true,
		BaseURL:          mockMcms.URL,
		AccessKey:        "ak_test",
		SecretKey:        "sk_secret_123",
		PushBackHardware: true,
	}); err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}

	// Verify SecretKey is encrypted at rest in DB
	var cfgRow model.McmsSyncConfig
	st.DB.First(&cfgRow)
	if !strings.HasPrefix(cfgRow.SecretKeyEnc, "enc:v1:") {
		t.Fatalf("expected enc:v1: encrypted MCMS secret, got %q", cfgRow.SecretKeyEnc)
	}

	// Seed 3 devices matching by ExternalId, SN, and Hostname respectively
	d1 := model.Device{HardwareUUID: "UUID-MATCH-1", DeviceSecretHash: "h1", GroupID: 1, Hostname: "PC-1", MachineName: "PC-1", CPU: "i7-13700", Memory: "32GB", Status: 1}
	d2 := model.Device{HardwareUUID: "UUID-OTHER-2", DeviceSecretHash: "h2", GroupID: 1, SerialNumber: "SN-998877", Hostname: "PC-2", MachineName: "PC-2", Status: 1}
	d3 := model.Device{HardwareUUID: "UUID-OTHER-3", DeviceSecretHash: "h3", GroupID: 1, Hostname: "FINANCE-PC-03", MachineName: "FINANCE-PC-03", Status: 1}
	st.DB.Create(&d1)
	st.DB.Create(&d2)
	st.DB.Create(&d3)

	entry, err := svc.SyncNow(context.Background(), "manual")
	if err != nil {
		t.Fatalf("SyncNow failed: %v", err)
	}
	if entry.MatchedCount != 3 || entry.UpdatedCount != 3 || entry.PushedBackCount < 1 {
		t.Fatalf("unexpected sync log: %+v", entry)
	}

	st.DB.First(&d1, d1.ID)
	st.DB.First(&d2, d2.ID)
	st.DB.First(&d3, d3.ID)
	if d1.McmsAssetCode != "ZC-0001" || d2.McmsAssetCode != "ZC-0002" || d3.McmsAssetCode != "ZC-0003" {
		t.Fatalf("asset codes mismatch: d1=%q d2=%q d3=%q", d1.McmsAssetCode, d2.McmsAssetCode, d3.McmsAssetCode)
	}
	if pushedBack == nil {
		t.Fatal("expected hardware pushback call to MCMS V5")
	}
}

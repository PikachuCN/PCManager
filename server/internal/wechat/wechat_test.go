package wechat

import (
	"strings"
	"testing"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/security"
	"github.com/pcmanager/pcmanager-server/internal/store"
)

func TestWeChatDedupOverlapKeyProtectorAndMediaCache(t *testing.T) {
	st, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	kp := security.NewKeyProtector("wx-test-master-secret")
	svc := NewAssetService(st.DB, kp)

	dev1 := &model.Device{ID: 1, GroupID: 1, MachineName: "SALES-PC-01"}
	dev2 := &model.Device{ID: 2, GroupID: 1, MachineName: "SALES-PC-02"}

	// Sync 1: Sales A reports customer wxid_cust01
	res1, err := svc.SyncContacts(dev1, SyncPayload{
		Account: SyncAccountInput{WxId: "wxid_sales_a", NickName: "销售甲", WeChatVersion: 4},
		Contacts: []SyncContactInput{
			{WxId: "wxid_cust01", Alias: "cust_old", NickName: "张总", Phone: "13800001111", Remark: "意向大客户"},
			{WxId: "wxid_cust02", NickName: "李经理"},
		},
	})
	if err != nil || res1.NewContacts != 2 {
		t.Fatalf("sync 1 failed: res=%+v err=%v", res1, err)
	}

	// Admin sets management fields on wxid_cust01
	var c1 model.WxContact
	st.DB.Where("wx_id = ?", "wxid_cust01").First(&c1)
	if c1.SalesCount != 1 {
		t.Fatalf("expected SalesCount=1, got %d", c1.SalesCount)
	}
	lvl := "VIP客户"
	tags := "华东,重点"
	if _, err := svc.BatchUpdateContacts([]uint{c1.ID}, &lvl, &tags); err != nil {
		t.Fatalf("BatchUpdateContacts: %v", err)
	}
	st.DB.First(&c1, c1.ID)
	updatedAtBeforeRoutineSync := c1.UpdatedAt

	time.Sleep(15 * time.Millisecond)

	// Sync 2: Routine re-sync with NO identity changes must preserve management fields & NOT bump UpdatedAt
	_, err = svc.SyncContacts(dev1, SyncPayload{
		Account: SyncAccountInput{WxId: "wxid_sales_a", NickName: "销售甲"},
		Contacts: []SyncContactInput{
			{WxId: "wxid_cust01", Alias: "cust_old", NickName: "张总", Phone: "13800001111"},
		},
	})
	if err != nil {
		t.Fatalf("routine sync failed: %v", err)
	}
	var c1After model.WxContact
	st.DB.First(&c1After, c1.ID)
	if c1After.Level != "VIP客户" || c1After.ManageTags != "华东,重点" {
		t.Fatalf("management fields overwritten: level=%q tags=%q", c1After.Level, c1After.ManageTags)
	}
	if !c1After.UpdatedAt.Equal(updatedAtBeforeRoutineSync) {
		t.Fatalf("routine no-change sync should NOT update UpdatedAt: before=%v after=%v", updatedAtBeforeRoutineSync, c1After.UpdatedAt)
	}

	// Sync 3: Sales B ALSO has wxid_cust01 (overlap -> SalesCount=2!) AND customer changed nickname & alias -> identity history + UpdatedAt bump!
	res3, err := svc.SyncContacts(dev2, SyncPayload{
		Account: SyncAccountInput{WxId: "wxid_sales_b", NickName: "销售乙", WeChatVersion: 4},
		Contacts: []SyncContactInput{
			{WxId: "wxid_cust01", Alias: "cust_new", NickName: "张总-已升级", Remark: "撞单跟进中"},
		},
	})
	if err != nil {
		t.Fatalf("sync 3 failed: %v", err)
	}
	if res3.Changes != 2 {
		t.Fatalf("expected 2 identity history changes (alias + nickname), got %d", res3.Changes)
	}
	st.DB.First(&c1After, c1.ID)
	if c1After.SalesCount != 2 {
		t.Fatalf("expected overlap SalesCount=2, got %d", c1After.SalesCount)
	}
	if !c1After.UpdatedAt.After(updatedAtBeforeRoutineSync) {
		t.Fatal("identity change must advance UpdatedAt")
	}
	var histCount int64
	st.DB.Model(&model.WxIdentityHistory{}).Where("wx_id = ?", "wxid_cust01").Count(&histCount)
	if histCount != 2 {
		t.Fatalf("expected 2 identity history rows, got %d", histCount)
	}

	// Delete Sales B -> SalesCount must drop back to 1
	var accB model.WxAccount
	st.DB.Where("wx_id = ?", "wxid_sales_b").First(&accB)
	if _, _, err := svc.DeleteAccounts([]uint{accB.ID}); err != nil {
		t.Fatalf("DeleteAccounts failed: %v", err)
	}
	st.DB.First(&c1After, c1.ID)
	if c1After.SalesCount != 1 {
		t.Fatalf("expected SalesCount back to 1 after deleting account B, got %d", c1After.SalesCount)
	}

	// AES-256-GCM DB Key encryption at rest + decrypted lookup
	rawHex := "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4e5f6a1b2"
	rec, err := svc.SaveDbKey(dev1, "wxid_sales_a", "wxid_sales_a_hash", rawHex, 4, "4.0.3")
	if err != nil {
		t.Fatalf("SaveDbKey failed: %v", err)
	}
	if !strings.HasPrefix(rec.KeyHex, "enc:v1:") {
		t.Fatalf("expected encrypted enc:v1: stored in DB, got %q", rec.KeyHex)
	}
	keys, err := svc.LookupDbKeys(dev1.ID, "", "wxid_sales_a", "")
	if err != nil || len(keys) != 1 || keys[0].KeyHex != rawHex {
		t.Fatalf("LookupDbKeys mismatch: %+v, err=%v", keys, err)
	}

	// Media cache .silk MIME & 7-day expiry cleanup
	mc := NewMediaCacheService(st.DB, t.TempDir(), 7)
	saved, err := mc.Save("wxid_sales_a", "wxid_cust01", "voice", "msg_1001.silk", 1001, []byte("\x02#!SILK_V3payload"))
	if err != nil {
		t.Fatalf("media Save failed: %v", err)
	}
	if saved.MimeType != "audio/silk" {
		t.Fatalf("expected audio/silk MIME, got %q", saved.MimeType)
	}
	// Backdate expiry and verify cleanup removes row and file
	st.DB.Model(&model.WxMediaCache{}).Where("id = ?", saved.ID).Update("expires_at", time.Now().UTC().Add(-time.Hour))
	removed, err := mc.CleanupExpired()
	if err != nil || removed != 1 {
		t.Fatalf("expected 1 expired media cleaned, got %d, err=%v", removed, err)
	}
}

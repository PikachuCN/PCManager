package auth

import (
	"testing"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/store"
)

func TestRBACAndGroupDataScopeIsolation(t *testing.T) {
	st, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()
	if err := st.Seed(); err != nil {
		t.Fatalf("seed: %v", err)
	}

	grpA := model.DeviceGroup{Code: "sales-a", Name: "华东销售部"}
	grpB := model.DeviceGroup{Code: "sales-b", Name: "华南销售部"}
	st.DB.Create(&grpA)
	st.DB.Create(&grpB)

	devA := model.Device{HardwareUUID: "HW-A", DeviceSecretHash: "h1", GroupID: grpA.ID, MachineName: "PC-A"}
	devB := model.Device{HardwareUUID: "HW-B", DeviceSecretHash: "h2", GroupID: grpB.ID, MachineName: "PC-B"}
	st.DB.Create(&devA)
	st.DB.Create(&devB)

	// Create custom_groups role scoped ONLY to grpA
	role := model.Role{Code: "east_sales", Name: "华东专员", DataScope: "custom_groups", Status: 1}
	st.DB.Create(&role)
	st.DB.Create(&model.RolePermission{RoleID: role.ID, PermissionCode: "device:list"})
	st.DB.Create(&model.RolePermission{RoleID: role.ID, PermissionCode: "wechat:contact:view"})
	st.DB.Create(&model.RoleGroupScope{RoleID: role.ID, GroupID: grpA.ID})

	hash, _ := HashPassword("pass123")
	user := model.User{Username: "alice", PasswordHash: hash, Status: 1}
	st.DB.Create(&user)
	st.DB.Create(&model.UserRole{UserID: user.ID, RoleID: role.ID})

	ua, err := LoadUserAccess(st.DB, user.ID)
	if err != nil {
		t.Fatalf("LoadUserAccess failed: %v", err)
	}
	if !ua.HasPerm("device:list") || ua.HasPerm("device:delete") {
		t.Fatalf("unexpected permissions for alice: %+v", ua.PermList)
	}
	if ua.Scope.All {
		t.Fatal("expected custom_groups scope, got all")
	}
	if _, ok := CanAccessDevice(st.DB, ua.Scope, devA.ID); !ok {
		t.Fatal("alice should access devA in grpA")
	}
	if _, ok := CanAccessDevice(st.DB, ua.Scope, devB.ID); ok {
		t.Fatal("alice must NOT access devB in grpB")
	}

	var visible []model.Device
	ApplyGroupScope(st.DB.Model(&model.Device{}), ua.Scope, "group_id").Find(&visible)
	if len(visible) != 1 || visible[0].ID != devA.ID {
		t.Fatalf("expected only devA visible, got %d items", len(visible))
	}
}

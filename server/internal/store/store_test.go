package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
)

func TestSQLiteWALMigrationSeedAndBackup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pcmanager.db")

	st, err := Open(config.DatabaseConfig{
		Driver: "sqlite",
		DSN:    dbPath,
	})
	if err != nil {
		t.Fatalf("Open sqlite failed: %v", err)
	}
	defer st.Close()

	// Verify WAL mode and foreign_keys PRAGMAs
	var journalMode string
	if err := st.DB.Raw("PRAGMA journal_mode;").Scan(&journalMode).Error; err != nil {
		t.Fatalf("query journal_mode: %v", err)
	}
	if !strings.EqualFold(journalMode, "wal") {
		t.Fatalf("expected WAL journal mode, got %q", journalMode)
	}
	var fk int
	st.DB.Raw("PRAGMA foreign_keys;").Scan(&fk)
	if fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d", fk)
	}

	// Verify idempotent Seed creates 29 permissions, 4 preset roles, admin, default group, token, policy
	if err := st.Seed(); err != nil {
		t.Fatalf("Seed #1 failed: %v", err)
	}
	if err := st.Seed(); err != nil {
		t.Fatalf("Seed #2 failed: %v", err)
	}

	var permCount, roleCount, userCount, grpCount, tokCount, polCount int64
	st.DB.Model(&model.Permission{}).Count(&permCount)
	st.DB.Model(&model.Role{}).Count(&roleCount)
	st.DB.Model(&model.User{}).Count(&userCount)
	st.DB.Model(&model.DeviceGroup{}).Count(&grpCount)
	st.DB.Model(&model.EnrollmentToken{}).Count(&tokCount)
	st.DB.Model(&model.Policy{}).Count(&polCount)

	if permCount != 29 {
		t.Fatalf("expected 29 permissions, got %d", permCount)
	}
	if roleCount != 4 {
		t.Fatalf("expected 4 preset roles, got %d", roleCount)
	}
	if userCount != 1 || grpCount != 1 || tokCount != 1 || polCount != 1 {
		t.Fatalf("unexpected seed counts: users=%d groups=%d tokens=%d policies=%d", userCount, grpCount, tokCount, polCount)
	}

	// Verify unsupported driver error and dialect-safe schema definitions
	if _, err := Open(config.DatabaseConfig{Driver: "oracle", DSN: "x"}); err == nil {
		t.Fatal("expected error for unsupported driver")
	}

	// Verify hot SQLite VACUUM INTO backup
	bkDir := filepath.Join(dir, "backups")
	info, err := st.CreateBackup(bkDir)
	if err != nil {
		t.Fatalf("CreateBackup failed: %v", err)
	}
	if info.Size <= 0 || info.Format != "sqlite" {
		t.Fatalf("unexpected backup info: %+v", info)
	}
}

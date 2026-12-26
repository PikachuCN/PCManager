package store

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/model"
)

// BackupInfo describes a backup archive persisted on disk.
type BackupInfo struct {
	FileName  string    `json:"fileName"`
	Size      int64     `json:"size"`
	Driver    string    `json:"driver"`
	Format    string    `json:"format"`
	CreatedAt time.Time `json:"createdAt"`
}

// CreateBackup creates a hot online backup.
// File-backed SQLite uses VACUUM INTO for WAL-safe consistent snapshots; Postgres/MySQL/memory export json.gz.
func (s *Store) CreateBackup(backupDir string) (*BackupInfo, error) {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return nil, err
	}
	stamp := time.Now().Format("20060102-150405")

	if s.Driver == "sqlite" && s.DSN != ":memory:" && !strings.HasPrefix(s.DSN, "file::memory:") {
		fileName := fmt.Sprintf("pcmanager-sqlite-%s.db", stamp)
		fullPath := filepath.Join(backupDir, fileName)
		escaped := strings.ReplaceAll(fullPath, "'", "''")
		if err := s.DB.Exec(fmt.Sprintf("VACUUM INTO '%s'", escaped)).Error; err != nil {
			return nil, fmt.Errorf("sqlite vacuum into backup: %w", err)
		}
		fi, err := os.Stat(fullPath)
		if err != nil {
			return nil, err
		}
		return &BackupInfo{
			FileName:  fileName,
			Size:      fi.Size(),
			Driver:    s.Driver,
			Format:    "sqlite",
			CreatedAt: fi.ModTime().UTC(),
		}, nil
	}

	fileName := fmt.Sprintf("pcmanager-snapshot-%s-%s.json.gz", s.Driver, stamp)
	fullPath := filepath.Join(backupDir, fileName)

	snapshot := map[string]any{
		"exportedAt": time.Now().UTC(),
		"driver":     s.Driver,
	}

	var users []model.User
	s.DB.Find(&users)
	snapshot["users"] = users

	var roles []model.Role
	s.DB.Find(&roles)
	snapshot["roles"] = roles

	var groups []model.DeviceGroup
	s.DB.Find(&groups)
	snapshot["deviceGroups"] = groups

	var tokens []model.EnrollmentToken
	s.DB.Find(&tokens)
	snapshot["enrollmentTokens"] = tokens

	var devices []model.Device
	s.DB.Find(&devices)
	snapshot["devices"] = devices

	var policies []model.Policy
	s.DB.Find(&policies)
	snapshot["policies"] = policies

	var releases []model.AgentRelease
	s.DB.Find(&releases)
	snapshot["agentReleases"] = releases

	var wxAccounts []model.WxAccount
	s.DB.Find(&wxAccounts)
	snapshot["wxAccounts"] = wxAccounts

	var wxContacts []model.WxContact
	s.DB.Find(&wxContacts)
	snapshot["wxContacts"] = wxContacts

	var wxFriendships []model.WxFriendship
	s.DB.Find(&wxFriendships)
	snapshot["wxFriendships"] = wxFriendships

	var settings []model.SystemSetting
	s.DB.Find(&settings)
	snapshot["systemSettings"] = settings

	f, err := os.Create(fullPath)
	if err != nil {
		return nil, err
	}
	gw := gzip.NewWriter(f)
	enc := json.NewEncoder(gw)
	enc.SetIndent("", "  ")
	if err := enc.Encode(snapshot); err != nil {
		_ = gw.Close()
		_ = f.Close()
		return nil, err
	}
	if err := gw.Close(); err != nil {
		_ = f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}

	fi, err := os.Stat(fullPath)
	if err != nil {
		return nil, err
	}
	return &BackupInfo{
		FileName:  fileName,
		Size:      fi.Size(),
		Driver:    s.Driver,
		Format:    "json.gz",
		CreatedAt: fi.ModTime().UTC(),
	}, nil
}

// ListBackups returns backup archives ordered newest first.
func ListBackups(backupDir string) ([]BackupInfo, error) {
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return nil, err
	}
	result := make([]BackupInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasSuffix(name, ".db") && !strings.HasSuffix(name, ".json.gz") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		format := "sqlite"
		if strings.HasSuffix(name, ".json.gz") {
			format = "json.gz"
		}
		result = append(result, BackupInfo{
			FileName:  name,
			Size:      fi.Size(),
			Format:    format,
			CreatedAt: fi.ModTime().UTC(),
		})
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result, nil
}

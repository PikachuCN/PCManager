package wechat

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/model"
	"gorm.io/gorm"
)

// MediaCacheService manages on-demand extracted WeChat images and SILK voice messages
// with automatic 7-day TTL cleanup and proper .silk MIME support.
type MediaCacheService struct {
	db      *gorm.DB
	baseDir string
	ttlDays int
}

func NewMediaCacheService(db *gorm.DB, baseDir string, ttlDays int) *MediaCacheService {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "./data/mediacache"
	}
	if ttlDays <= 0 {
		ttlDays = 7
	}
	_ = os.MkdirAll(baseDir, 0o755)
	return &MediaCacheService{
		db:      db,
		baseDir: baseDir,
		ttlDays: ttlDays,
	}
}

// ResolveMediaMime returns the appropriate MIME type for cached media files, including .silk voice files.
func ResolveMediaMime(fileName string, raw []byte) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(fileName)))
	switch ext {
	case ".silk", ".slk":
		return "audio/silk"
	case ".amr":
		return "audio/amr"
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".ogg":
		return "audio/ogg"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".mp4":
		return "video/mp4"
	}
	if len(raw) > 0 {
		// Detect SILK v3 header ("#!SILK_V3" or "\x02#!SILK_V3")
		if len(raw) >= 10 && (strings.HasPrefix(string(raw[:9]), "#!SILK_V3") || strings.HasPrefix(string(raw[1:10]), "#!SILK_V3")) {
			return "audio/silk"
		}
		return http.DetectContentType(raw)
	}
	return "application/octet-stream"
}

func sanitizePathToken(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	res := strings.Trim(b.String(), ".")
	if res == "" {
		return "unknown"
	}
	return res
}

// Save stores a media or voice payload on disk and indexes it in WxMediaCache with 7-day expiration.
func (m *MediaCacheService) Save(accountWxID, contactWxID, mediaType, fileName string, serverID int64, raw []byte) (*model.WxMediaCache, error) {
	if strings.TrimSpace(accountWxID) == "" || strings.TrimSpace(contactWxID) == "" || len(raw) == 0 {
		return nil, errors.New("invalid media payload")
	}
	if mediaType == "" {
		mediaType = "image"
	}
	safeName := sanitizePathToken(fileName)
	if safeName == "unknown" {
		if mediaType == "voice" {
			safeName = fmt.Sprintf("voice_%d.silk", time.Now().UnixNano())
		} else {
			safeName = fmt.Sprintf("media_%d.jpg", time.Now().UnixNano())
		}
	}
	mimeType := ResolveMediaMime(safeName, raw)

	subDir := filepath.Join(m.baseDir, sanitizePathToken(accountWxID), sanitizePathToken(contactWxID))
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		return nil, err
	}
	diskName := fmt.Sprintf("%d_%s", time.Now().UnixNano(), safeName)
	fullPath := filepath.Join(subDir, diskName)
	if err := os.WriteFile(fullPath, raw, 0o644); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	rec := &model.WxMediaCache{
		AccountWxId: accountWxID,
		ContactWxId: contactWxID,
		ServerId:    serverID,
		MediaType:   mediaType,
		FileName:    safeName,
		MimeType:    mimeType,
		FilePath:    fullPath,
		FileSize:    int64(len(raw)),
		ExpiresAt:   now.Add(time.Duration(m.ttlDays) * 24 * time.Hour),
		CreatedAt:   now,
	}
	if err := m.db.Create(rec).Error; err != nil {
		_ = os.Remove(fullPath)
		return nil, err
	}

	// Update cached media stats on WxContact without bumping UpdatedAt
	var cachedCount int64
	m.db.Model(&model.WxMediaCache{}).Where("LOWER(contact_wx_id) = ? AND expires_at > ?", strings.ToLower(contactWxID), now).Count(&cachedCount)
	_ = m.db.Model(&model.WxContact{}).Where("LOWER(wx_id) = ?", strings.ToLower(contactWxID)).UpdateColumns(map[string]any{
		"media_fetch_requested": false,
		"media_fetched_at":      now,
		"media_cached_count":    cachedCount,
	}).Error

	return rec, nil
}

// CleanupExpired deletes all WxMediaCache records and files past their 7-day ExpiresAt threshold.
func (m *MediaCacheService) CleanupExpired() (int, error) {
	now := time.Now().UTC()
	var expired []model.WxMediaCache
	if err := m.db.Where("expires_at <= ?", now).Find(&expired).Error; err != nil {
		return 0, err
	}
	if len(expired) == 0 {
		return 0, nil
	}
	ids := make([]uint, 0, len(expired))
	for _, item := range expired {
		ids = append(ids, item.ID)
		if item.FilePath != "" {
			_ = os.Remove(item.FilePath)
		}
	}
	res := m.db.Where("id IN ?", ids).Delete(&model.WxMediaCache{})
	return int(res.RowsAffected), res.Error
}

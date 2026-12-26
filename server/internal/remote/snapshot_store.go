package remote

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// SnapshotMeta describes a cached PC Device Wall thumbnail stored on disk.
type SnapshotMeta struct {
	DeviceID    uint      `json:"deviceId"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	Format      string    `json:"format"`
	ContentType string    `json:"contentType"`
	Size        int       `json:"size"`
	ETag        string    `json:"etag"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// SnapshotStore persists Device Wall desktop snapshots under <DataDir>/snapshots/<deviceId>.jpg
// with an in-memory index and per-device capture cooldown guard.
type SnapshotStore struct {
	dir string

	mu          sync.RWMutex
	index       map[uint]SnapshotMeta
	lastCapture map[uint]time.Time
}

func NewSnapshotStore(dir string) *SnapshotStore {
	if strings.TrimSpace(dir) == "" {
		dir = "./data/snapshots"
	}
	_ = os.MkdirAll(dir, 0o755)
	s := &SnapshotStore{
		dir:         dir,
		index:       make(map[uint]SnapshotMeta),
		lastCapture: make(map[uint]time.Time),
	}
	s.loadExisting()
	return s
}

func (s *SnapshotStore) loadExisting() {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		var ext, format, ct string
		switch {
		case strings.HasSuffix(lower, ".jpg"):
			ext, format, ct = ".jpg", "jpeg", "image/jpeg"
		case strings.HasSuffix(lower, ".jpeg"):
			ext, format, ct = ".jpeg", "jpeg", "image/jpeg"
		case strings.HasSuffix(lower, ".webp"):
			ext, format, ct = ".webp", "webp", "image/webp"
		default:
			continue
		}
		idPart := strings.TrimSuffix(lower, ext)
		idNum, err := strconv.ParseUint(idPart, 10, 64)
		if err != nil || idNum == 0 {
			continue
		}
		fi, err := e.Info()
		if err != nil || fi.Size() <= 0 {
			continue
		}
		mod := fi.ModTime().UTC()
		s.index[uint(idNum)] = SnapshotMeta{
			DeviceID:    uint(idNum),
			Format:      format,
			ContentType: ct,
			Size:        int(fi.Size()),
			ETag:        fmt.Sprintf(`"%d-%d"`, idNum, mod.UnixNano()),
			UpdatedAt:   mod,
		}
	}
}

func (s *SnapshotStore) FilePath(deviceID uint) string {
	return filepath.Join(s.dir, fmt.Sprintf("%d.jpg", deviceID))
}

func detectImageContentType(raw []byte, format string) (string, string) {
	if len(raw) >= 12 && string(raw[0:4]) == "RIFF" && string(raw[8:12]) == "WEBP" {
		return "webp", "image/webp"
	}
	if len(raw) >= 8 && raw[0] == 0x89 && raw[1] == 'P' && raw[2] == 'N' && raw[3] == 'G' {
		return "png", "image/png"
	}
	if len(raw) >= 3 && raw[0] == 0xFF && raw[1] == 0xD8 && raw[2] == 0xFF {
		return "jpeg", "image/jpeg"
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "webp":
		return "webp", "image/webp"
	case "png":
		return "png", "image/png"
	default:
		ct := http.DetectContentType(raw)
		if strings.HasPrefix(ct, "image/") {
			return strings.TrimPrefix(ct, "image/"), ct
		}
		return "jpeg", "image/jpeg"
	}
}

// SaveBytes atomically writes snapshot image bytes to data/snapshots/{deviceId}.jpg.
func (s *SnapshotStore) SaveBytes(deviceID uint, format string, width, height int, raw []byte, minInterval time.Duration) error {
	if deviceID == 0 || len(raw) == 0 {
		return errors.New("empty snapshot payload")
	}
	now := time.Now().UTC()
	if minInterval > 0 {
		s.mu.RLock()
		prev, ok := s.index[deviceID]
		s.mu.RUnlock()
		if ok && now.Sub(prev.UpdatedAt) < minInterval {
			return nil
		}
	}

	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	dest := s.FilePath(deviceID)
	tmp := fmt.Sprintf("%s.%d.tmp", dest, now.UnixNano())
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(dest)
		if err2 := os.Rename(tmp, dest); err2 != nil {
			_ = os.Remove(tmp)
			return err2
		}
	}

	normFmt, ct := detectImageContentType(raw, format)
	sum := sha1.Sum(raw)
	meta := SnapshotMeta{
		DeviceID:    deviceID,
		Width:       width,
		Height:      height,
		Format:      normFmt,
		ContentType: ct,
		Size:        len(raw),
		ETag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
		UpdatedAt:   now,
	}

	s.mu.Lock()
	s.index[deviceID] = meta
	s.mu.Unlock()
	return nil
}

// SaveBase64 decodes base64 (or data URI) image data and persists it to disk.
func (s *SnapshotStore) SaveBase64(deviceID uint, format string, width, height int, b64 string, minInterval time.Duration) error {
	b64 = strings.TrimSpace(b64)
	if idx := strings.Index(b64, ","); idx > 0 && strings.HasPrefix(b64, "data:") {
		b64 = b64[idx+1:]
	}
	if b64 == "" {
		return errors.New("empty base64 snapshot")
	}
	if minInterval > 0 {
		s.mu.RLock()
		prev, ok := s.index[deviceID]
		s.mu.RUnlock()
		if ok && time.Since(prev.UpdatedAt) < minInterval {
			return nil
		}
	}
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(b64)
		if err != nil {
			return fmt.Errorf("decode snapshot base64: %w", err)
		}
	}
	return s.SaveBytes(deviceID, format, width, height, raw, 0)
}

// HandleSnapshotPayload parses a JSON capture_snapshot response payload and saves the snapshot.
func (s *SnapshotStore) HandleSnapshotPayload(deviceID uint, raw json.RawMessage) error {
	if s == nil || deviceID == 0 || len(raw) == 0 {
		return errors.New("empty snapshot response")
	}
	var payload struct {
		Format string `json:"format"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
		Data   string `json:"data"`
		Image  string `json:"image"`
		Error  string `json:"error"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return err
	}
	if payload.Error != "" {
		return errors.New(payload.Error)
	}
	b64 := payload.Data
	if b64 == "" {
		b64 = payload.Image
	}
	return s.SaveBase64(deviceID, payload.Format, payload.Width, payload.Height, b64, 0)
}

// GetMeta returns snapshot metadata for deviceID, lazily checking disk if absent from cache.
func (s *SnapshotStore) GetMeta(deviceID uint) (SnapshotMeta, bool) {
	if s == nil || deviceID == 0 {
		return SnapshotMeta{}, false
	}
	s.mu.RLock()
	meta, ok := s.index[deviceID]
	s.mu.RUnlock()
	if ok {
		return meta, true
	}

	p := s.FilePath(deviceID)
	fi, err := os.Stat(p)
	if err != nil || fi.IsDir() || fi.Size() <= 0 {
		return SnapshotMeta{}, false
	}
	mod := fi.ModTime().UTC()
	meta = SnapshotMeta{
		DeviceID:    deviceID,
		Format:      "jpeg",
		ContentType: "image/jpeg",
		Size:        int(fi.Size()),
		ETag:        fmt.Sprintf(`"%d-%d"`, deviceID, mod.UnixNano()),
		UpdatedAt:   mod,
	}
	s.mu.Lock()
	s.index[deviceID] = meta
	s.mu.Unlock()
	return meta, true
}

// Read returns raw image bytes and metadata for deviceID.
func (s *SnapshotStore) Read(deviceID uint) ([]byte, SnapshotMeta, error) {
	if s == nil {
		return nil, SnapshotMeta{}, os.ErrNotExist
	}
	meta, ok := s.GetMeta(deviceID)
	p := s.FilePath(deviceID)
	raw, err := os.ReadFile(p)
	if err != nil {
		if ok {
			s.mu.Lock()
			delete(s.index, deviceID)
			s.mu.Unlock()
		}
		return nil, SnapshotMeta{}, err
	}
	normFmt, ct := detectImageContentType(raw, meta.Format)
	if !ok || meta.ContentType == "" {
		fi, statErr := os.Stat(p)
		mod := time.Now().UTC()
		if statErr == nil {
			mod = fi.ModTime().UTC()
		}
		sum := sha1.Sum(raw)
		meta = SnapshotMeta{
			DeviceID:    deviceID,
			Format:      normFmt,
			ContentType: ct,
			Size:        len(raw),
			ETag:        `"` + hex.EncodeToString(sum[:8]) + `"`,
			UpdatedAt:   mod,
		}
		s.mu.Lock()
		s.index[deviceID] = meta
		s.mu.Unlock()
	} else {
		meta.Format = normFmt
		meta.ContentType = ct
	}
	return raw, meta, nil
}

// Delete removes any cached snapshot for deviceID.
func (s *SnapshotStore) Delete(deviceID uint) {
	if s == nil {
		return
	}
	s.mu.Lock()
	delete(s.index, deviceID)
	delete(s.lastCapture, deviceID)
	s.mu.Unlock()
	_ = os.Remove(s.FilePath(deviceID))
}

// AllowCapture enforces a per-device capture cooldown guard.
func (s *SnapshotStore) AllowCapture(deviceID uint, cooldown time.Duration) bool {
	if s == nil || cooldown <= 0 {
		return true
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.lastCapture[deviceID]; ok && now.Sub(prev) < cooldown {
		return false
	}
	s.lastCapture[deviceID] = now
	return true
}

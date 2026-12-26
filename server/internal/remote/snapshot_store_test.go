package remote

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"
)

func TestSnapshotStoreSaveReadCooldownAndDelete(t *testing.T) {
	dir := t.TempDir()
	ss := NewSnapshotStore(dir)

	// Minimal valid JPEG header bytes
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0xFF, 0xD9}
	payload, _ := json.Marshal(map[string]any{
		"format": "jpeg",
		"width":  1280,
		"height": 800,
		"data":   "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpegBytes),
	})

	if err := ss.HandleSnapshotPayload(42, payload); err != nil {
		t.Fatalf("HandleSnapshotPayload failed: %v", err)
	}

	raw, meta, err := ss.Read(42)
	if err != nil {
		t.Fatalf("Read snapshot failed: %v", err)
	}
	if len(raw) != len(jpegBytes) || meta.ContentType != "image/jpeg" || meta.Width != 1280 {
		t.Fatalf("unexpected snapshot meta: %+v", meta)
	}

	// Verify cooldown guard
	if !ss.AllowCapture(42, 5*time.Second) {
		t.Fatal("first AllowCapture must succeed")
	}
	if ss.AllowCapture(42, 5*time.Second) {
		t.Fatal("second AllowCapture inside cooldown must be rejected")
	}

	// Verify reload from disk
	ss2 := NewSnapshotStore(dir)
	if _, ok := ss2.GetMeta(42); !ok {
		t.Fatal("expected reloaded SnapshotStore to discover 42.jpg on disk")
	}

	ss2.Delete(42)
	if _, ok := ss2.GetMeta(42); ok {
		t.Fatal("expected snapshot deleted")
	}
}

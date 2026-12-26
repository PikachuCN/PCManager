package ota

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pcmanager/pcmanager-server/internal/config"
	"github.com/pcmanager/pcmanager-server/internal/model"
	"github.com/pcmanager/pcmanager-server/internal/store"
)

func TestGitHubSyncVerificationCircuitBreakerAndPS1(t *testing.T) {
	st, err := store.Open(config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519: %v", err)
	}

	goodExe := []byte("MZ-FAKE-PCMANAGER-AGENT-v1.2.0-BINARY")
	goodSumBytes := sha256.Sum256(goodExe)
	goodSum := hex.EncodeToString(goodSumBytes[:])
	goodSig := hex.EncodeToString(ed25519.Sign(priv, goodExe))

	tamperedExe := []byte("MZ-TAMPERED-BINARY")
	badSum := strings.Repeat("0", 64)

	var srvURL string
	mockGH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/PikachuCN/PCManager/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"tag_name":   "v1.2.0",
					"name":       "v1.2.0",
					"body":       "Auto OTA release",
					"draft":      false,
					"prerelease": false,
					"html_url":   "https://github.com/PikachuCN/PCManager/releases/tag/v1.2.0",
					"assets": []map[string]any{
						{"name": "PCManager-Agent-v1.2.0-windows-amd64.exe", "browser_download_url": srvURL + "/dl/good.exe", "size": len(goodExe)},
						{"name": "PCManager-Agent-v1.2.0-windows-amd64.exe.sig", "browser_download_url": srvURL + "/dl/good.sig", "size": len(goodSig)},
						{"name": "PCManager-Agent-v1.2.0-windows-arm64.exe", "browser_download_url": srvURL + "/dl/bad.exe", "size": len(tamperedExe)},
						{"name": "SHA256SUMS.txt", "browser_download_url": srvURL + "/dl/SHA256SUMS.txt"},
					},
				},
			})
		case "/dl/good.exe":
			_, _ = w.Write(goodExe)
		case "/dl/good.sig":
			_, _ = w.Write([]byte(goodSig))
		case "/dl/bad.exe":
			_, _ = w.Write(tamperedExe)
		case "/dl/SHA256SUMS.txt":
			_, _ = w.Write([]byte(goodSum + "  PCManager-Agent-v1.2.0-windows-amd64.exe\n" + badSum + "  PCManager-Agent-v1.2.0-windows-arm64.exe\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGH.Close()
	srvURL = mockGH.URL

	svc := NewService(st.DB, nil, t.TempDir())
	if err := svc.SetPublicKey(hex.EncodeToString(pub)); err != nil {
		t.Fatalf("SetPublicKey failed: %v", err)
	}

	res, err := svc.SyncFromGitHubWithOptions(context.Background(), GitHubSyncOptions{
		Repo:              "PikachuCN/PCManager",
		APIBase:           mockGH.URL,
		IncludePrerelease: true,
		AutoActivate:      true,
		AutoUpgrade:       false,
		Operator:          "test",
	})
	if err != nil {
		t.Fatalf("SyncFromGitHubWithOptions failed: %v", err)
	}
	if len(res.Imported) != 1 {
		t.Fatalf("expected 1 verified import (and 1 tampered skipped), got imported=%d skipped=%v", len(res.Imported), res.Skipped)
	}
	if !res.Imported[0].IsActive || res.Imported[0].Version != "1.2.0" {
		t.Fatalf("unexpected imported release: %+v", res.Imported[0])
	}

	// Verify SaveUploadedRelease enforces Ed25519 signature whenever public key is configured
	if _, err := svc.SaveUploadedRelease("PCManager-Agent-v1.3.0-windows-amd64.exe", strings.NewReader("MZ-MANUAL-UPLOAD"), "1.3.0", "stable", "amd64", "notes", "", "admin"); err == nil {
		t.Fatal("expected SaveUploadedRelease to reject empty signature when public key is configured")
	}
	if _, err := svc.SaveUploadedRelease("PCManager-Agent-v1.3.0-windows-amd64.exe", strings.NewReader("MZ-MANUAL-UPLOAD"), "1.3.0", "stable", "amd64", "notes", strings.Repeat("aa", 64), "admin"); err == nil {
		t.Fatal("expected SaveUploadedRelease to reject invalid signature when public key is configured")
	}
	uploadData := []byte("MZ-MANUAL-UPLOAD-SIGNED-v1.3.0")
	uploadSig := hex.EncodeToString(ed25519.Sign(priv, uploadData))
	if uploaded, err := svc.SaveUploadedRelease("PCManager-Agent-v1.3.0-windows-amd64.exe", strings.NewReader(string(uploadData)), "1.3.0", "stable", "amd64", "notes", uploadSig, "admin"); err != nil || uploaded.Version != "1.3.0" {
		t.Fatalf("expected valid signed upload to succeed, got rel=%+v err=%v", uploaded, err)
	}

	// Verify PS1 installer generation embeds URL, token, and SHA256
	ps1 := GenerateInstallPS1("https://pcm.example.com", "PCM-TOK-123", "amd64", res.Imported[0])
	if !strings.Contains(ps1, "https://pcm.example.com") || !strings.Contains(ps1, "PCM-TOK-123") || !strings.Contains(ps1, goodSum) || !strings.Contains(ps1, "--install") {
		t.Fatalf("generated install.ps1 missing expected fields:\n%s", ps1)
	}

	// Verify 3-strike consecutive failure circuit breaker switches device to manual channel
	dev := model.Device{
		HardwareUUID:     "HW-CB-1",
		DeviceSecretHash: "h",
		GroupID:          1,
		Arch:             "amd64",
		ClientVersion:    "1.0.0",
		OtaChannel:       "stable",
		Status:           1,
	}
	st.DB.Create(&dev)

	for i := 1; i <= 3; i++ {
		tasks, _, err := svc.PushUpgrade(res.Imported[0].ID, []uint{dev.ID}, 0, "https://pcm.example.com", "admin")
		if err != nil || len(tasks) != 1 {
			t.Fatalf("PushUpgrade #%d failed: %v", i, err)
		}
		_, tripped, err := svc.ReportTaskStatus(dev.ID, OtaStatusReport{
			TaskID: tasks[0].ID,
			Phase:  "ROLLED_BACK",
			Error:  "healthcheck failed",
		})
		if err != nil {
			t.Fatalf("ReportTaskStatus #%d failed: %v", i, err)
		}
		if i < 3 && tripped {
			t.Fatalf("circuit breaker tripped too early on failure #%d", i)
		}
		if i == 3 && !tripped {
			t.Fatal("expected circuit breaker to trip on 3rd consecutive failure")
		}
	}

	var refreshed model.Device
	st.DB.First(&refreshed, dev.ID)
	if refreshed.OtaChannel != "manual" {
		t.Fatalf("expected otaChannel=manual after 3 failures, got %q", refreshed.OtaChannel)
	}

	// Verify channel & fleet-wide push respects arch, DataScope, and excludes manual channel
	devStable := model.Device{HardwareUUID: "HW-STABLE", DeviceSecretHash: "h2", GroupID: 1, Arch: "amd64", ClientVersion: "1.0.0", OtaChannel: "stable", Status: 1}
	devBeta := model.Device{HardwareUUID: "HW-BETA", DeviceSecretHash: "h3", GroupID: 2, Arch: "amd64", ClientVersion: "1.0.0", OtaChannel: "beta", Status: 1}
	devArm := model.Device{HardwareUUID: "HW-ARM", DeviceSecretHash: "h4", GroupID: 1, Arch: "arm64", ClientVersion: "1.0.0", OtaChannel: "stable", Status: 1}
	st.DB.Create(&devStable)
	st.DB.Create(&devBeta)
	st.DB.Create(&devArm)

	// Fleet-wide push with DataScope=[1] should target ONLY devStable (excluding manual dev, group 2 devBeta, and arm64 devArm)
	fleetTasks, _, err := svc.PushUpgradeWithOptions(PushOptions{
		ReleaseID:       res.Imported[0].ID,
		ScopeAll:        false,
		AllowedGroupIDs: []uint{1},
		BaseURL:         "https://pcm.example.com",
		Operator:        "admin",
	})
	if err != nil || len(fleetTasks) != 1 || fleetTasks[0].DeviceID != devStable.ID {
		t.Fatalf("expected only devStable targeted in scoped fleet push, got tasks=%+v err=%v", fleetTasks, err)
	}

	// Channel push for "beta" with ScopeAll=true should target ONLY devBeta
	betaTasks, _, err := svc.PushUpgradeWithOptions(PushOptions{
		ReleaseID: res.Imported[0].ID,
		Channel:   "beta",
		ScopeAll:  true,
		BaseURL:   "https://pcm.example.com",
		Operator:  "admin",
	})
	if err != nil || len(betaTasks) != 1 || betaTasks[0].DeviceID != devBeta.ID {
		t.Fatalf("expected only devBeta targeted in channel=beta push, got tasks=%+v err=%v", betaTasks, err)
	}
}

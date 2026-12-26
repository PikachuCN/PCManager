package ota

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pcmanager/pcmanager-server/internal/model"
	"gorm.io/gorm"
)

type githubAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	URL                string `json:"url"`
	Size               int64  `json:"size"`
}

type githubRelease struct {
	TagName    string        `json:"tag_name"`
	Name       string        `json:"name"`
	Body       string        `json:"body"`
	Draft      bool          `json:"draft"`
	Prerelease bool          `json:"prerelease"`
	HTMLURL    string        `json:"html_url"`
	Assets     []githubAsset `json:"assets"`
}

type GitHubSyncOptions struct {
	Repo              string
	Token             string
	APIBase           string
	Channel           string
	IncludePrerelease bool
	AutoActivate      bool
	AutoUpgrade       bool
	BaseURL           string
	Operator          string
}

type GitHubSyncResult struct {
	Status           string                `json:"status"` // ok | no_release
	Message          string                `json:"message,omitempty"`
	TagName          string                `json:"tagName"`
	Synced           int                   `json:"synced"`
	Imported         []*model.AgentRelease `json:"imported"`
	Activated        []uint                `json:"activated,omitempty"`
	AutoUpgradeTasks int                   `json:"autoUpgradeTasks,omitempty"`
	Skipped          []string              `json:"skipped"`
}

// ParseSHA256Sums parses a standard SHA256SUMS.txt file into map[lowercaseFilename]lowercaseSha256.
func ParseSHA256Sums(content string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[len(fields)-1]), "*")
		name = strings.ToLower(filepath.Base(name))
		if len(sum) == 64 && name != "" {
			out[name] = sum
		}
	}
	return out
}

func (s *Service) SyncFromGitHub(ctx context.Context, repo, token, apiBase, channel, baseURL, operator string) (*GitHubSyncResult, error) {
	autoCfg := s.getAutomationConfigRaw()
	if strings.TrimSpace(repo) == "" {
		repo = autoCfg.GitHubRepo
	}
	if strings.TrimSpace(token) == "" {
		token = autoCfg.GitHubToken
	}
	if strings.TrimSpace(apiBase) == "" {
		apiBase = autoCfg.GitHubAPIBase
	}
	return s.SyncFromGitHubWithOptions(ctx, GitHubSyncOptions{
		Repo:              repo,
		Token:             token,
		APIBase:           apiBase,
		Channel:           channel,
		IncludePrerelease: channel == "" && autoCfg.SyncIncludePrerelease,
		AutoActivate:      autoCfg.AutoActivateOnSync,
		AutoUpgrade:       autoCfg.AutoUpgradeEnabled,
		BaseURL:           baseURL,
		Operator:          operator,
	})
}

func (s *Service) SyncFromGitHubAuto(ctx context.Context, operator, baseURL string) (*GitHubSyncResult, error) {
	autoCfg := s.getAutomationConfigRaw()
	return s.SyncFromGitHubWithOptions(ctx, GitHubSyncOptions{
		Repo:              autoCfg.GitHubRepo,
		Token:             autoCfg.GitHubToken,
		APIBase:           autoCfg.GitHubAPIBase,
		IncludePrerelease: autoCfg.SyncIncludePrerelease,
		AutoActivate:      autoCfg.AutoActivateOnSync,
		AutoUpgrade:       autoCfg.AutoUpgradeEnabled,
		BaseURL:           baseURL,
		Operator:          operator,
	})
}

// SyncFromGitHubWithOptions polls GitHub Releases, downloads Windows client .exe assets,
// verifies SHA256SUMS.txt and optional Ed25519 .sig signatures, imports & activates releases,
// and triggers channel-based fleet auto-upgrade.
func (s *Service) SyncFromGitHubWithOptions(ctx context.Context, opts GitHubSyncOptions) (*GitHubSyncResult, error) {
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = DefaultGitHubRepo
	}
	apiBase := strings.TrimRight(strings.TrimSpace(opts.APIBase), "/")
	if apiBase == "" {
		apiBase = DefaultGitHubAPIBase
	}
	token := strings.TrimSpace(opts.Token)
	operator := strings.TrimSpace(opts.Operator)
	if operator == "" {
		operator = "auto-ota"
	}

	client := &http.Client{Timeout: 60 * time.Second}
	releases, noRelease, err := fetchCandidateReleases(ctx, client, apiBase, repo, token, opts.IncludePrerelease)
	if err != nil {
		s.updateLastSyncStatus("", "error", err.Error())
		return nil, err
	}
	if noRelease || len(releases) == 0 {
		msg := fmt.Sprintf("GitHub 仓库 %s 暂无已发布的 Release", repo)
		s.updateLastSyncStatus("", "no_release", msg)
		return &GitHubSyncResult{
			Status:   "no_release",
			Message:  msg,
			Imported: []*model.AgentRelease{},
			Skipped:  []string{},
		}, nil
	}

	res := &GitHubSyncResult{
		Status:   "ok",
		TagName:  releases[0].TagName,
		Imported: []*model.AgentRelease{},
		Skipped:  []string{},
	}

	totalExes := 0
	for _, ghRel := range releases {
		relChannel := strings.TrimSpace(opts.Channel)
		if relChannel == "" {
			if ghRel.Prerelease {
				relChannel = "beta"
			} else {
				relChannel = "stable"
			}
		}

		// Index optional SHA256SUMS.txt and .sig assets
		shaMap := fetchSHA256Sums(ctx, client, ghRel, token)
		sigAssets := make(map[string]githubAsset)
		for _, a := range ghRel.Assets {
			lower := strings.ToLower(a.Name)
			if strings.HasSuffix(lower, ".sig") {
				sigAssets[strings.TrimSuffix(lower, ".sig")] = a
			}
		}

		ver := strings.TrimPrefix(strings.TrimSpace(ghRel.TagName), "v")
		if ver == "" {
			ver = "1.0.0"
		}

		for _, asset := range ghRel.Assets {
			lower := strings.ToLower(asset.Name)
			if !strings.HasSuffix(lower, ".exe") {
				continue
			}
			// Skip server binaries if both server & agent exes are published in the same release
			if strings.Contains(lower, "server") && !strings.Contains(lower, "agent") {
				continue
			}
			totalExes++

			tmpPath, dlErr := downloadGitHubAssetToFile(ctx, client, asset, token, s.releaseDir)
			if dlErr != nil {
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: %v", asset.Name, dlErr))
				continue
			}

			actualSha, fileSize, hErr := hashFileSHA256(tmpPath)
			if hErr != nil || fileSize == 0 {
				_ = os.Remove(tmpPath)
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: hash error", asset.Name))
				continue
			}

			// Verify SHA256 against SHA256SUMS.txt when listed
			if expectedSha, listed := shaMap[lower]; listed && !strings.EqualFold(expectedSha, actualSha) {
				_ = os.Remove(tmpPath)
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: SHA256 mismatch (expected %s, got %s)", asset.Name, expectedSha[:12], actualSha[:12]))
				continue
			}

			// Fetch optional .sig file & verify Ed25519 if server public key is configured
			sigText := ""
			if sigAsset, hasSig := sigAssets[lower]; hasSig {
				if rawSig, err := downloadGitHubAssetBytes(ctx, client, sigAsset, token, 4096); err == nil {
					sigText = strings.TrimSpace(string(rawSig))
				}
			}
			if len(s.publicKey) > 0 {
				if sigText == "" {
					_ = os.Remove(tmpPath)
					res.Skipped = append(res.Skipped, fmt.Sprintf("%s: missing required .sig Ed25519 signature", asset.Name))
					continue
				}
				rawExe, rErr := os.ReadFile(tmpPath)
				if rErr != nil || !VerifyEd25519Signature(s.publicKey, rawExe, sigText) {
					_ = os.Remove(tmpPath)
					res.Skipped = append(res.Skipped, fmt.Sprintf("%s: Ed25519 signature verification failed", asset.Name))
					continue
				}
			}

			// Idempotency by SHA256
			var existing model.AgentRelease
			if err := s.db.Where("sha256 = ?", actualSha).First(&existing).Error; err == nil {
				_ = os.Remove(tmpPath)
				if opts.AutoActivate && s.shouldAutoActivate(&existing) {
					if act, actErr := s.ActivateRelease(existing.ID); actErr == nil {
						res.Activated = append(res.Activated, act.ID)
						if opts.AutoUpgrade {
							createdTasks, _ := s.TriggerAutoUpgradeForRelease(act, opts.BaseURL)
							res.AutoUpgradeTasks += createdTasks
						}
					}
				}
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: already exists (v%s)", asset.Name, existing.Version))
				continue
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				_ = os.Remove(tmpPath)
				continue
			}

			arch := InferArchFromFileName(asset.Name)
			finalName := fmt.Sprintf("PCManager-Agent-v%s-windows-%s-%s.exe", ver, arch, actualSha[:8])
			finalPath := filepath.Join(s.releaseDir, sanitizeFileName(finalName))
			if err := os.Rename(tmpPath, finalPath); err != nil {
				finalPath = tmpPath
			}

			rel := &model.AgentRelease{
				Version:      ver,
				VersionCode:  ParseVersionCode(ver),
				Channel:      relChannel,
				Arch:         arch,
				FileName:     asset.Name,
				FilePath:     finalPath,
				FileSize:     fileSize,
				Sha256:       actualSha,
				Signature:    sigText,
				ReleaseNotes: ghRel.Body,
				Source:       "github",
				SourceURL:    ghRel.HTMLURL,
				IsActive:     false,
				CreatedBy:    operator,
			}
			if err := s.db.Create(rel).Error; err != nil {
				_ = os.Remove(finalPath)
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s: db error: %v", asset.Name, err))
				continue
			}

			if opts.AutoActivate && s.shouldAutoActivate(rel) {
				if act, actErr := s.ActivateRelease(rel.ID); actErr == nil {
					rel.IsActive = true
					res.Activated = append(res.Activated, act.ID)
					if opts.AutoUpgrade {
						createdTasks, _ := s.TriggerAutoUpgradeForRelease(act, opts.BaseURL)
						res.AutoUpgradeTasks += createdTasks
					}
				}
			}
			res.Imported = append(res.Imported, rel)
		}
	}

	if totalExes == 0 {
		msg := fmt.Sprintf("Release (%s) 中暂无 Windows 客户端 .exe 附件", res.TagName)
		res.Status = "no_release"
		res.Message = msg
		s.updateLastSyncStatus(res.TagName, "no_release", msg)
		return res, nil
	}

	summary := fmt.Sprintf("同步完成 (%s): 新增 %d 个包, 跳过 %d 个", res.TagName, len(res.Imported), len(res.Skipped))
	res.Synced = len(res.Imported)
	res.Message = summary
	s.updateLastSyncStatus(res.TagName, "ok", summary)
	return res, nil
}

func (s *Service) shouldAutoActivate(candidate *model.AgentRelease) bool {
	if candidate == nil {
		return false
	}
	var cur model.AgentRelease
	err := s.db.Where("channel = ? AND arch = ? AND is_active = ?", candidate.Channel, candidate.Arch, true).
		Order("version_code DESC").First(&cur).Error
	if err != nil {
		return true
	}
	return candidate.VersionCode > cur.VersionCode
}

func fetchCandidateReleases(ctx context.Context, client *http.Client, apiBase, repo, token string, includePrerelease bool) ([]githubRelease, bool, error) {
	doGet := func(url string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("User-Agent", "PCManager-Server/1.0")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return client.Do(req)
	}

	if includePrerelease {
		resp, err := doGet(fmt.Sprintf("%s/repos/%s/releases?per_page=5", apiBase, repo))
		if err != nil {
			return nil, false, fmt.Errorf("request github releases: %w", err)
		}
		if resp.StatusCode == http.StatusOK {
			var all []githubRelease
			decErr := json.NewDecoder(resp.Body).Decode(&all)
			_ = resp.Body.Close()
			if decErr != nil {
				return nil, false, fmt.Errorf("decode github releases: %w", decErr)
			}
			var picked []githubRelease
			hasStable, hasBeta := false, false
			for _, r := range all {
				if r.Draft {
					continue
				}
				if !r.Prerelease && !hasStable {
					picked = append(picked, r)
					hasStable = true
				} else if r.Prerelease && !hasBeta {
					picked = append(picked, r)
					hasBeta = true
				}
				if hasStable && hasBeta {
					break
				}
			}
			if len(picked) == 0 {
				return nil, true, nil
			}
			return picked, false, nil
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			return nil, false, fmt.Errorf("github api HTTP %d", resp.StatusCode)
		}
	}

	resp, err := doGet(fmt.Sprintf("%s/repos/%s/releases/latest", apiBase, repo))
	if err != nil {
		return nil, false, fmt.Errorf("request github latest release: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, true, nil
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, false, fmt.Errorf("github api returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var single githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&single); err != nil {
		return nil, false, err
	}
	if single.Draft || single.TagName == "" {
		return nil, true, nil
	}
	return []githubRelease{single}, false, nil
}

func fetchSHA256Sums(ctx context.Context, client *http.Client, rel githubRelease, token string) map[string]string {
	for _, a := range rel.Assets {
		lower := strings.ToLower(a.Name)
		if lower == "sha256sums.txt" || strings.HasSuffix(lower, "sha256sums.txt") {
			if raw, err := downloadGitHubAssetBytes(ctx, client, a, token, 256*1024); err == nil {
				return ParseSHA256Sums(string(raw))
			}
		}
	}
	return map[string]string{}
}

func downloadGitHubAssetBytes(ctx context.Context, client *http.Client, asset githubAsset, token string, limit int64) ([]byte, error) {
	dlURL := asset.BrowserDownloadURL
	if token != "" && asset.URL != "" {
		dlURL = asset.URL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PCManager-Server/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/octet-stream")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

func downloadGitHubAssetToFile(ctx context.Context, client *http.Client, asset githubAsset, token, dir string) (string, error) {
	dlURL := asset.BrowserDownloadURL
	if token != "" && asset.URL != "" {
		dlURL = asset.URL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "PCManager-Server/1.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Accept", "application/octet-stream")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	tmpPath := filepath.Join(dir, fmt.Sprintf("gh-%d-%s", time.Now().UnixNano(), sanitizeFileName(asset.Name)))
	out, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}
	_, copyErr := io.Copy(out, resp.Body)
	_ = out.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", copyErr
	}
	return tmpPath, nil
}

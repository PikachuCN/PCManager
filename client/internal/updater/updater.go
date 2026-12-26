package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// FlexTaskID 兼容服务端数字型 uint 与字符串型 taskId。
type FlexTaskID string

func (f *FlexTaskID) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var str string
		if err := json.Unmarshal(b, &str); err != nil {
			return err
		}
		*f = FlexTaskID(str)
		return nil
	}
	*f = FlexTaskID(s)
	return nil
}

// Uint 将字符串或数字形式任务 ID 解析为 uint（与服务端 GORM uint 主键一致）。
func (f FlexTaskID) Uint() uint {
	n, err := strconv.ParseUint(strings.TrimSpace(string(f)), 10, 64)
	if err != nil {
		return 0
	}
	return uint(n)
}

// ReleaseInfo 描述服务端返回的客户端更新包元数据。
type ReleaseInfo struct {
	Version     string     `json:"version"`
	DownloadURL string     `json:"downloadUrl"`
	URL         string     `json:"url"`
	SHA256      string     `json:"sha256"`
	Signature   string     `json:"signature,omitempty"`
	Size        int64      `json:"size,omitempty"`
	FileSize    int64      `json:"fileSize,omitempty"`
	TaskID      FlexTaskID `json:"taskId,omitempty"`
	CommandID   string     `json:"commandId,omitempty"`
	Channel     string     `json:"channel,omitempty"`
}

// ExpectedSize 返回更新包声明的字节数（兼容 size 与 fileSize）。
func (r ReleaseInfo) ExpectedSize() int64 {
	if r.FileSize > 0 {
		return r.FileSize
	}
	return r.Size
}

// EffectiveURL 返回可用下载路径（兼容 downloadUrl 与 url 字段）。
func (r ReleaseInfo) EffectiveURL(baseServerURL string) string {
	u := strings.TrimSpace(r.DownloadURL)
	if u == "" {
		u = strings.TrimSpace(r.URL)
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	base := strings.TrimRight(strings.TrimSpace(baseServerURL), "/")
	if u != "" && !strings.HasPrefix(u, "/") {
		u = "/" + u
	}
	return base + u
}

// OTA 状态阶段与数值状态码（100% 对齐服务端 ota.OtaStatusReport）。
const (
	PhaseDownloading = "DOWNLOADING"
	PhaseVerifying   = "VERIFYING"
	PhaseInstalling  = "INSTALLING"
	PhaseInstalled   = "INSTALLED"
	PhaseRolledBack  = "ROLLED_BACK"
	PhaseFailed      = "FAILED"

	StatusInProgress = 1
	StatusSuccess    = 2
	StatusFailed     = 3
)

// StatusReport 表示上报给服务端的 OTA 状态事件（ota_status，完全对齐服务端 OtaStatusReport 契约）。
type StatusReport struct {
	TaskID      uint   `json:"taskId,omitempty"`
	CommandID   string `json:"commandId,omitempty"`
	Phase       string `json:"phase"`
	Status      int    `json:"status"` // 1=进行中 | 2=成功 | 3=失败/已回滚
	Version     string `json:"version"`
	Error       string `json:"error,omitempty"`
	RolledBack  bool   `json:"rolledBack,omitempty"`
	CompletedAt int64  `json:"completedAt,omitempty"`
}

// HealthCheckFunc 验证新替换的二进制能否正常启动并通过 --healthcheck 自检。
type HealthCheckFunc func(ctx context.Context, exePath string) error

// StatusReporter 向服务端回传 OTA 升级状态。
type StatusReporter func(report StatusReport)

// DefaultHealthCheck 以 10 秒超时执行 `<exePath> --healthcheck`，校验退出码为 0 且输出包含 OK。
func DefaultHealthCheck(ctx context.Context, exePath string) error {
	hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(hctx, exePath, "--healthcheck")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("新版本 --healthcheck 自检失败: %w (输出: %s)", err, strings.TrimSpace(string(out)))
	}
	if !strings.Contains(strings.ToUpper(string(out)), "OK") {
		return fmt.Errorf("新版本 --healthcheck 返回异常输出: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// VerifyArtifact 校验升级包字节流的 SHA-256 哈希，以及可选/强制的 Ed25519 签名。
// 当 publicKey 非空时，必须提供有效的 Ed25519 签名且验证通过，否则拒绝安装。
func VerifyArtifact(data []byte, expectedSHA256, signatureEncoded, publicKeyEncoded string) error {
	if len(data) == 0 {
		return errors.New("升级包内容为空")
	}
	sum := sha256.Sum256(data)
	actualHex := hex.EncodeToString(sum[:])

	wantHex := strings.ToLower(strings.TrimSpace(expectedSHA256))
	if wantHex == "" {
		return errors.New("缺少升级包 SHA-256 校验值")
	}
	if actualHex != wantHex {
		return fmt.Errorf("升级包 SHA-256 校验失败: 期望 %s, 实际 %s", wantHex, actualHex)
	}

	pubKeyStr := strings.TrimSpace(publicKeyEncoded)
	sigStr := strings.TrimSpace(signatureEncoded)
	if pubKeyStr == "" {
		return nil
	}
	if sigStr == "" {
		return errors.New("已启用 OTA 公钥校验，但升级包缺少 Ed25519 签名")
	}
	pubBytes, err := decodeHexOrBase64(pubKeyStr)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("OTA Ed25519 公钥格式无效: %v", err)
	}
	sigBytes, err := decodeHexOrBase64(sigStr)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("OTA Ed25519 签名格式无效: %v", err)
	}
	// 同时兼容直接对原始字节签名或对 SHA-256 摘要字节签名两种常见发版方式
	if ed25519.Verify(ed25519.PublicKey(pubBytes), data, sigBytes) {
		return nil
	}
	if ed25519.Verify(ed25519.PublicKey(pubBytes), sum[:], sigBytes) {
		return nil
	}
	return errors.New("OTA Ed25519 签名校验不通过")
}

func decodeHexOrBase64(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if b, err := hex.DecodeString(s); err == nil && (len(b) == ed25519.PublicKeySize || len(b) == ed25519.SignatureSize) {
		return b, nil
	}
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return nil, errors.New("无法按 hex 或 base64 解码")
}

// ApplyAtomicUpdate 执行防失联原子替换升级流程：
// 1. 备份当前运行文件 targetExe -> targetExe.old.exe
// 2. 原子重命名新二进制到 targetExe
// 3. 运行 healthcheck 自检新二进制
// 4. 自检失败时自动删除损坏的新文件并把 targetExe.old.exe 还原为 targetExe，同时上报 rolled_back 状态。
func ApplyAtomicUpdate(
	ctx context.Context,
	newBinaryPath string,
	targetExePath string,
	version string,
	taskID uint,
	commandID string,
	healthcheck HealthCheckFunc,
	report StatusReporter,
) error {
	if healthcheck == nil {
		healthcheck = DefaultHealthCheck
	}
	if report == nil {
		report = func(StatusReport) {}
	}
	if strings.TrimSpace(newBinaryPath) == "" || strings.TrimSpace(targetExePath) == "" {
		return errors.New("升级源路径与目标路径不能为空")
	}
	info, err := os.Stat(newBinaryPath)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return fmt.Errorf("待安装新版本文件无效: %w", err)
	}

	report(StatusReport{
		TaskID:    taskID,
		CommandID: commandID,
		Phase:     PhaseInstalling,
		Status:    StatusInProgress,
		Version:   version,
	})

	backupPath := targetExePath + ".old.exe"
	stagedPath := filepath.Join(filepath.Dir(targetExePath), ".pcmanager-ota-stage.exe")

	// 确保新文件先落到目标同卷目录，保证后续 os.Rename 原子性
	if err := copyFile(newBinaryPath, stagedPath); err != nil {
		report(StatusReport{TaskID: taskID, CommandID: commandID, Phase: PhaseFailed, Status: StatusFailed, Version: version, Error: err.Error(), CompletedAt: time.Now().Unix()})
		return fmt.Errorf("暂存新版本失败: %w", err)
	}
	defer os.Remove(stagedPath)

	// 清理历史旧备份
	_ = os.Remove(backupPath)

	hadOriginal := false
	if _, err := os.Stat(targetExePath); err == nil {
		hadOriginal = true
		if err := os.Rename(targetExePath, backupPath); err != nil {
			report(StatusReport{TaskID: taskID, CommandID: commandID, Phase: PhaseFailed, Status: StatusFailed, Version: version, Error: err.Error(), CompletedAt: time.Now().Unix()})
			return fmt.Errorf("备份原程序到 %s 失败: %w", backupPath, err)
		}
	}

	if err := os.Rename(stagedPath, targetExePath); err != nil {
		if hadOriginal {
			_ = os.Rename(backupPath, targetExePath)
		}
		report(StatusReport{TaskID: taskID, CommandID: commandID, Phase: PhaseFailed, Status: StatusFailed, Version: version, Error: err.Error(), CompletedAt: time.Now().Unix()})
		return fmt.Errorf("原子替换程序失败: %w", err)
	}

	if err := healthcheck(ctx, targetExePath); err != nil {
		// 自检失败 -> 自动回滚至 .old.exe
		rollbackErr := rollbackTarget(targetExePath, backupPath, hadOriginal)
		msg := fmt.Sprintf("新版本自检失败并已回滚: %v", err)
		if rollbackErr != nil {
			msg = fmt.Sprintf("新版本自检失败且回滚告警(%v): %v", rollbackErr, err)
		}
		report(StatusReport{
			TaskID:      taskID,
			CommandID:   commandID,
			Phase:       PhaseRolledBack,
			Status:      StatusFailed,
			Version:     version,
			Error:       msg,
			RolledBack:  rollbackErr == nil,
			CompletedAt: time.Now().Unix(),
		})
		return errors.New(msg)
	}

	report(StatusReport{
		TaskID:      taskID,
		CommandID:   commandID,
		Phase:       PhaseInstalled,
		Status:      StatusSuccess,
		Version:     version,
		CompletedAt: time.Now().Unix(),
	})
	return nil
}

func rollbackTarget(targetExePath, backupPath string, hadOriginal bool) error {
	_ = os.Remove(targetExePath)
	if !hadOriginal {
		return nil
	}
	return os.Rename(backupPath, targetExePath)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

// CheckLatest 查询服务端最新客户端发布版本（兼容统一响应信封与平铺 JSON）。
func CheckLatest(ctx context.Context, httpClient *http.Client, serverURL, deviceID, deviceSecret, currentVersion string) (*ReleaseInfo, bool, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	if base == "" {
		return nil, false, errors.New("未配置服务端地址")
	}
	endpoint := fmt.Sprintf("%s/api/v1/agent/releases/latest?channel=stable&arch=%s", base, runtime.GOARCH)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, false, err
	}
	if deviceID != "" {
		req.Header.Set("X-Device-ID", deviceID)
	}
	if deviceSecret != "" {
		req.Header.Set("X-Device-Secret", deviceSecret)
	}
	if currentVersion != "" {
		req.Header.Set("X-Client-Version", currentVersion)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusNotFound {
		return nil, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, false, fmt.Errorf("检查更新返回 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, false, err
	}

	var envelope struct {
		Code int          `json:"code"`
		Data *ReleaseInfo `json:"data"`
	}
	var info ReleaseInfo
	if err := json.Unmarshal(raw, &envelope); err == nil && envelope.Data != nil && envelope.Data.Version != "" {
		info = *envelope.Data
	} else if err := json.Unmarshal(raw, &info); err != nil {
		return nil, false, fmt.Errorf("解析更新信息失败: %w", err)
	}
	if strings.TrimSpace(info.Version) == "" {
		return nil, false, nil
	}
	if CompareVersions(info.Version, currentVersion) <= 0 {
		return &info, false, nil
	}
	return &info, true, nil
}

// DownloadAndVerify 下载指定 ReleaseInfo 到临时文件并校验 SHA-256 与 Ed25519 签名。
func DownloadAndVerify(ctx context.Context, httpClient *http.Client, serverURL, deviceID, deviceSecret string, info ReleaseInfo, otaPubKey string) (string, error) {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 2 * time.Minute}
	}
	url := info.EffectiveURL(serverURL)
	if url == "" {
		return "", errors.New("更新包下载地址为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	if deviceID != "" {
		req.Header.Set("X-Device-ID", deviceID)
	}
	if deviceSecret != "" {
		req.Header.Set("X-Device-Secret", deviceSecret)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("下载更新包失败: HTTP %d", resp.StatusCode)
	}
	// 限幅 256 MiB 防止异常流耗尽内存
	data, err := io.ReadAll(io.LimitReader(resp.Body, 256<<20))
	if err != nil {
		return "", err
	}
	if expSz := info.ExpectedSize(); expSz > 0 && int64(len(data)) != expSz {
		return "", fmt.Errorf("更新包大小不匹配: 期望 %d, 实际 %d", expSz, len(data))
	}
	if err := VerifyArtifact(data, info.SHA256, info.Signature, otaPubKey); err != nil {
		return "", err
	}
	tmpPath := filepath.Join(os.TempDir(), fmt.Sprintf("pcmanager-agent-ota-%s-%d.exe", sanitizeVersion(info.Version), time.Now().UnixNano()))
	if err := os.WriteFile(tmpPath, data, 0o755); err != nil {
		return "", err
	}
	return tmpPath, nil
}

func sanitizeVersion(v string) string {
	var b strings.Builder
	for _, r := range v {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "latest"
	}
	return b.String()
}

// CompareVersions 按语义版本号比较 a 与 b（自动去除前缀 v/V），返回 -1 / 0 / 1。
func CompareVersions(a, b string) int {
	pa := parseVersionParts(a)
	pb := parseVersionParts(b)
	for i := 0; i < 4; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

func parseVersionParts(v string) [4]uint64 {
	var parts [4]uint64
	s := strings.TrimSpace(v)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	segs := strings.Split(s, ".")
	for i := 0; i < len(segs) && i < 4; i++ {
		n, _ := strconv.ParseUint(segs[i], 10, 64)
		parts[i] = n
	}
	return parts
}

package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pcmanager/pcmanager-agent/internal/sysinfo"
)

const (
	DefaultKMSServer = "kms.03k.org"
	DefaultGVLKKey   = "W269N-WFGWX-YVC9B-4J6C9-T83GX"
)

// ActivationStatus 表示 Windows 系统激活授权查询结果。
type ActivationStatus struct {
	Found             bool   `json:"found"`
	Activated         bool   `json:"activated"`
	LicenseStatus     int    `json:"licenseStatus"`
	LicenseStatusText string `json:"licenseStatusText"`
	OSCaption         string `json:"osCaption"`
	Name              string `json:"name"`
	Channel           string `json:"channel"`
	PartialProductKey string `json:"partialProductKey"`
	KMSServer         string `json:"kmsServer"`
	GraceDays         int    `json:"graceDays"`
}

// ElevationAction 决定提权路径并防止重复弹出 UAC。
type ElevationAction int

const (
	ElevationExecute ElevationAction = iota
	ElevationRequest
)

// DecideElevationAction 判断是否需要请求 UAC 提权，禁止在已尝试提权但仍非管理员时循环弹窗。
func DecideElevationAction(alreadyAttempted, isAdmin bool) (ElevationAction, error) {
	if isAdmin {
		return ElevationExecute, nil
	}
	if alreadyAttempted {
		return ElevationExecute, errors.New("管理员提权未生效，已停止执行以避免重复弹出 UAC")
	}
	return ElevationRequest, nil
}

// LicenseStatusLabel 将 Windows SoftwareLicensingProduct.LicenseStatus 映射为中文描述。
func LicenseStatusLabel(code int) string {
	switch code {
	case 0:
		return "未授权"
	case 1:
		return "已激活"
	case 2:
		return "初始宽限期"
	case 3:
		return "宽限期已超限"
	case 4:
		return "非正版宽限期"
	case 5:
		return "通知模式"
	case 6:
		return "扩展宽限期"
	default:
		return "未知状态"
	}
}

// QueryActivationStatus 查询本机 Windows 激活状态与 KMS 授权通道信息。
func QueryActivationStatus(ctx context.Context) (*ActivationStatus, error) {
	script := `
$p = Get-CimInstance SoftwareLicensingProduct | Where-Object { $_.ApplicationID -eq '55c92734-d682-4d71-983e-d6ec3f16059f' -and $_.PartialProductKey } | Select-Object -First 1
$o = (Get-CimInstance Win32_OperatingSystem).Caption
if ($p) {
  [pscustomobject]@{
    found=$true; licenseStatus=[int]$p.LicenseStatus; osCaption=$o; name=$p.Name;
    channel=$p.ProductKeyChannel; partialProductKey=$p.PartialProductKey;
    kmsServer=$p.KeyManagementServiceMachine; graceDays=[int]($p.GracePeriodRemaining/1440)
  } | ConvertTo-Json -Compress
} else {
  [pscustomobject]@{ found=$false; licenseStatus=0; osCaption=$o } | ConvertTo-Json -Compress
}
`
	raw, err := runPowerShellUTF8(ctx, script)
	if err != nil {
		return nil, fmt.Errorf("查询 Windows 激活状态失败: %w", err)
	}
	var st ActivationStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("解析激活状态 JSON 失败: %w", err)
	}
	st.Activated = st.LicenseStatus == 1
	st.LicenseStatusText = LicenseStatusLabel(st.LicenseStatus)
	return &st, nil
}

// ActivateKMS 使用合规企业 KMS 服务器执行 slmgr.vbs 激活，并按系统 ANSI/GBK 代码页解码命令行输出。
func ActivateKMS(ctx context.Context, kmsServer, gvlkKey string, onLine func(string)) (string, error) {
	if strings.TrimSpace(kmsServer) == "" {
		kmsServer = DefaultKMSServer
	}
	if strings.TrimSpace(gvlkKey) == "" {
		gvlkKey = DefaultGVLKKey
	}
	if !IsAdministrator() {
		return "", errors.New("执行 KMS 激活需要管理员权限（请使用管理员权限或在系统服务模式下执行）")
	}

	sysRoot := os.Getenv("SystemRoot")
	if sysRoot == "" {
		sysRoot = `C:\Windows`
	}
	slmgr := filepath.Join(sysRoot, "System32", "slmgr.vbs")

	steps := [][]string{
		{"//nologo", slmgr, "/ipk", strings.TrimSpace(gvlkKey)},
		{"//nologo", slmgr, "/skms", strings.TrimSpace(kmsServer)},
		{"//nologo", slmgr, "/ato"},
	}
	var transcript strings.Builder
	for _, args := range steps {
		cmdLine := "> slmgr " + strings.Join(args[2:], " ")
		transcript.WriteString(cmdLine + "\n")
		if onLine != nil {
			onLine(cmdLine)
		}
		cmd := hiddenCommand(ctx, "cscript.exe", args...)
		rawOut, err := cmd.CombinedOutput()
		decoded := strings.TrimSpace(sysinfo.DecodeConsoleOutput(rawOut))
		if decoded != "" {
			transcript.WriteString(decoded + "\n")
			if onLine != nil {
				onLine(decoded)
			}
		}
		if err != nil {
			return transcript.String(), fmt.Errorf("slmgr 执行失败 (%s): %w", strings.Join(args[2:], " "), err)
		}
	}
	return transcript.String(), nil
}

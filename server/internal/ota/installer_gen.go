package ota

import (
	"fmt"
	"strings"

	"github.com/pcmanager/pcmanager-server/internal/model"
)

// GenerateInstallPS1 renders a PowerShell one-liner installation script using the default brand name.
func GenerateInstallPS1(baseURL, token, arch string, activeRelease *model.AgentRelease) string {
	return GenerateInstallPS1WithBrand(baseURL, token, arch, "PCManager", activeRelease)
}

// GenerateInstallPS1WithBrand renders a PowerShell one-liner installation script that downloads
// the latest active agent binary, verifies SHA256, and registers PCManagerService silently
// while displaying and applying any enterprise-customized client brand name.
func GenerateInstallPS1WithBrand(baseURL, token, arch, brandName string, activeRelease *model.AgentRelease) string {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	token = strings.TrimSpace(token)
	arch = strings.ToLower(strings.TrimSpace(arch))
	if arch != "arm64" {
		arch = "amd64"
	}
	brandName = strings.TrimSpace(brandName)
	if brandName == "" {
		brandName = "PCManager"
	}
	isCustomBrand := brandName != "PCManager"

	dlURL := fmt.Sprintf("%s/api/v1/agent/releases/download-latest?arch=%s", baseURL, arch)
	expectedSha := ""
	verLabel := "latest"
	if activeRelease != nil {
		expectedSha = strings.ToLower(strings.TrimSpace(activeRelease.Sha256))
		verLabel = activeRelease.Version
	}

	// Escape single quotes for PowerShell single-quoted literals
	psEscape := func(v string) string {
		return strings.ReplaceAll(v, "'", "''")
	}

	brandArgBlock := ""
	if isCustomBrand {
		brandArgBlock = "\n    $args += @('--brand-name', $BrandName)"
	}

	return fmt.Sprintf(`# %s Windows Agent 一键静默装机脚本
# 版本: %s (%s)
$ErrorActionPreference = 'Stop'

$BrandName      = '%s'
$ServerUrl      = '%s'
$EnrollToken    = '%s'
$DownloadUrl    = '%s'
$ExpectedSha256 = '%s'

# 强制开启 TLS 1.2
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

# 校验管理员权限
$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Error "请以管理员身份运行 PowerShell 执行 $BrandName 一键安装脚本。"
    exit 1
}

$tempDir = Join-Path $env:TEMP ("pcmanager-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tempDir -Force | Out-Null
$exePath = Join-Path $tempDir "pcmanager-agent.exe"

try {
    Write-Host "[$BrandName] 正在从 $DownloadUrl 下载客户端 ($ExpectedSha256)..."
    Invoke-WebRequest -Uri $DownloadUrl -OutFile $exePath -UseBasicParsing

    if (-not (Test-Path $exePath) -or (Get-Item $exePath).Length -le 0) {
        throw "下载客户端失败，文件为空。"
    }

    if ($ExpectedSha256 -ne '') {
        $actual = (Get-FileHash -Path $exePath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actual -ne $ExpectedSha256.ToLowerInvariant()) {
            throw "SHA256 校验失败！期望: $ExpectedSha256，实际: $actual"
        }
        Write-Host "[$BrandName] SHA256 校验通过: $actual"
    }

    Write-Host "[$BrandName] 正在注册系统服务 PCManagerService 并静默上线..."
    $args = @('--install', '--server-url', $ServerUrl)
    if ($EnrollToken -ne '') {
        $args += @('--token', $EnrollToken)
    }%s
    $proc = Start-Process -FilePath $exePath -ArgumentList $args -Wait -PassThru -NoNewWindow
    if ($proc.ExitCode -ne 0) {
        throw "客户端安装退出码异常: $($proc.ExitCode)"
    }
    Write-Host "[$BrandName] 安装并注册系统服务成功！"
} finally {
    if (Test-Path $tempDir) {
        Remove-Item -Path $tempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}
`, psEscape(brandName), verLabel, arch, psEscape(brandName), psEscape(baseURL), psEscape(token), psEscape(dlURL), psEscape(expectedSha), brandArgBlock)
}

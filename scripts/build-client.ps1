<#
.SYNOPSIS
    PCManager Windows 客户端双轨构建脚本（Go + MyGo 纯 GPU · 零 WebView2）

.DESCRIPTION
    1. 支持交互式向导将常用 ServerUrl、EnrollmentToken、OtaPublicKey 与 BrandName 记忆至仓库根目录的
       .client-build.local.json（已受 .gitignore 保护，绝不污染 Git）。
    2. 支持 -ClearServerUrl 构建与 GitHub Release 完全一致的「空服务器地址」通用 OTA 升级包
       （通用包默认不固化品牌名，升级时 100% 保留本机已绑定的服务器地址、DeviceSecret 与服务端下发名称）。
    3. 支持 -BrandName 在打包时固化默认企业客户端软件名称（亦可在管理后台 /system/branding 随时实时下发修改）。
    4. 全程强制 CGO_ENABLED=0 静态编译，输出 dist\pcmanager-agent.exe 与带版本号的
       dist\PCManager-Agent-<Version>-windows-<Arch>.exe，并计算 SHA-256 哈希；
       若提供 -PrivateKeyPath 或检测到 ota-keys\ota-private.key 且指定 -Sign，则生成 Ed25519 .sig 签名文件。

.EXAMPLE
    .\scripts\build-client.ps1
    .\scripts\build-client.ps1 -ServerUrl "http://192.168.1.100:5000" -EnrollmentToken "PCM-DEFAULT-ENROLL-2026" -BrandName "星辰IT助手"
    .\scripts\build-client.ps1 -NonInteractive -ClearServerUrl
    .\scripts\build-client.ps1 -Version "v1.0.0" -Arch "arm64" -NonInteractive -ClearServerUrl -Sign
#>
[CmdletBinding()]
param(
    [string]$ServerUrl,
    [string]$EnrollmentToken,
    [string]$OtaPublicKey,
    [string]$BrandName = "",
    [string]$Version = "",
    [ValidateSet("amd64", "arm64")]
    [string]$Arch = "amd64",
    [bool]$SaveToLocalConfig = $true,
    [switch]$SaveDefault,
    [switch]$NoSave,
    [switch]$ClearServerUrl,
    [switch]$ClearBrandName,
    [switch]$NonInteractive,
    [switch]$Console,
    [switch]$Sign,
    [string]$PrivateKeyPath = ""
)

$ErrorActionPreference = "Stop"

$RootDir = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$ClientDir = Join-Path $RootDir "client"
$DistDir = Join-Path $RootDir "dist"
$LocalCfgPath = Join-Path $RootDir ".client-build.local.json"
$DefaultOtaPubPath = Join-Path $RootDir "ota-keys\ota-public.key"
$DefaultOtaPrivPath = Join-Path $RootDir "ota-keys\ota-private.key"

function Read-LocalBuildConfig([string]$Path) {
    $cfg = [ordered]@{
        serverUrl       = ""
        enrollmentToken = ""
        otaPublicKey    = ""
        brandName       = ""
    }
    if (Test-Path $Path) {
        try {
            $raw = [System.IO.File]::ReadAllText($Path, [System.Text.Encoding]::UTF8)
            if (-not [string]::IsNullOrWhiteSpace($raw)) {
                $obj = $raw | ConvertFrom-Json
                if ($null -ne $obj.serverUrl) { $cfg.serverUrl = [string]$obj.serverUrl }
                if ($null -ne $obj.enrollmentToken) { $cfg.enrollmentToken = [string]$obj.enrollmentToken }
                if ($null -ne $obj.otaPublicKey) { $cfg.otaPublicKey = [string]$obj.otaPublicKey }
                if ($null -ne $obj.brandName) { $cfg.brandName = [string]$obj.brandName }
            }
        }
        catch {
            Write-Host "[警告] 读取 $Path 失败，将使用空默认值：$($_.Exception.Message)" -ForegroundColor DarkYellow
        }
    }
    return $cfg
}

function Save-LocalBuildConfig([string]$Path, [hashtable]$Data) {
    $json = $Data | ConvertTo-Json -Depth 4
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($Path, $json + "`r`n", $utf8NoBom)
}

# 1. 解析版本与提交元信息
if ([string]::IsNullOrWhiteSpace($Version)) {
    $gitTag = (& git -C $RootDir describe --tags --exact-match 2>$null)
    if ($LASTEXITCODE -eq 0 -and -not [string]::IsNullOrWhiteSpace($gitTag)) {
        $Version = $gitTag.Trim()
    }
    else {
        $Version = "v1.0.0-dev"
    }
}

$Commit = (& git -C $RootDir rev-parse --short HEAD 2>$null)
if ($LASTEXITCODE -ne 0 -or [string]::IsNullOrWhiteSpace($Commit)) {
    $Commit = "local"
}
else {
    $Commit = $Commit.Trim()
}
$BuildTime = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

# 2. 解析 ServerUrl / EnrollmentToken / OtaPublicKey / BrandName
$localCfg = Read-LocalBuildConfig $LocalCfgPath
$prevUrl = $localCfg.serverUrl
$prevToken = $localCfg.enrollmentToken
$prevPubKey = $localCfg.otaPublicKey
$prevBrandName = $localCfg.brandName
if ([string]::IsNullOrWhiteSpace($prevPubKey) -and (Test-Path $DefaultOtaPubPath)) {
    $prevPubKey = ([System.IO.File]::ReadAllText($DefaultOtaPubPath, [System.Text.Encoding]::UTF8)).Trim()
}

$hasServerUrlParam = $PSBoundParameters.ContainsKey("ServerUrl")
$hasTokenParam = $PSBoundParameters.ContainsKey("EnrollmentToken")
$hasPubKeyParam = $PSBoundParameters.ContainsKey("OtaPublicKey")
$hasBrandNameParam = $PSBoundParameters.ContainsKey("BrandName")

$resolvedUrl = ""
$resolvedToken = ""
$resolvedPubKey = $prevPubKey
$resolvedBrandName = ""
$shouldSaveCfg = ($SaveToLocalConfig -or $SaveDefault.IsPresent) -and (-not $NoSave.IsPresent)

if ($hasPubKeyParam) {
    $resolvedPubKey = if ($OtaPublicKey -eq "-") { "" } else { $OtaPublicKey.Trim() }
}
elseif (-not [string]::IsNullOrWhiteSpace($env:PCM_OTA_PUBLIC_KEY)) {
    $resolvedPubKey = $env:PCM_OTA_PUBLIC_KEY.Trim()
}

if ($ClearServerUrl) {
    $resolvedUrl = ""
    $resolvedToken = ""
    # 通用包模式下仅当显式传入 -BrandName 且未传 -ClearBrandName 时才固化品牌名
    if ($ClearBrandName) {
        $resolvedBrandName = ""
    }
    elseif ($hasBrandNameParam) {
        $resolvedBrandName = if ($BrandName -eq "-") { "" } else { $BrandName.Trim() }
    }
    else {
        $resolvedBrandName = ""
    }
    # -ClearServerUrl 默认不覆盖 .client-build.local.json 中记住的常用开发地址，除非显式传 -SaveDefault
    if (-not $SaveDefault.IsPresent) {
        $shouldSaveCfg = $false
    }
}
elseif ($hasServerUrlParam -or $hasBrandNameParam -or $ClearBrandName -or $NonInteractive) {
    if ($hasServerUrlParam) {
        $resolvedUrl = if ($ServerUrl -eq "-") { "" } else { $ServerUrl.Trim().TrimEnd('/') }
    }
    elseif (-not [string]::IsNullOrWhiteSpace($env:AGENT_SERVER_URL)) {
        $resolvedUrl = $env:AGENT_SERVER_URL.Trim().TrimEnd('/')
    }
    else {
        $resolvedUrl = $prevUrl
    }

    if ($hasTokenParam) {
        $resolvedToken = if ($EnrollmentToken -eq "-") { "" } else { $EnrollmentToken.Trim() }
    }
    elseif (-not [string]::IsNullOrWhiteSpace($env:AGENT_ENROLLMENT_TOKEN)) {
        $resolvedToken = $env:AGENT_ENROLLMENT_TOKEN.Trim()
    }
    elseif (-not [string]::IsNullOrWhiteSpace($resolvedUrl)) {
        $resolvedToken = $prevToken
    }

    if ($ClearBrandName) {
        $resolvedBrandName = ""
        if (-not $SaveDefault.IsPresent -and -not $hasServerUrlParam -and -not $hasTokenParam) {
            $shouldSaveCfg = $false
        }
    }
    elseif ($hasBrandNameParam) {
        $resolvedBrandName = if ($BrandName -eq "-") { "" } else { $BrandName.Trim() }
    }
    elseif (-not [string]::IsNullOrWhiteSpace($env:AGENT_BRAND_NAME)) {
        $resolvedBrandName = $env:AGENT_BRAND_NAME.Trim()
    }
    else {
        $resolvedBrandName = $prevBrandName
    }
}
else {
    Write-Host "============================================================" -ForegroundColor Cyan
    Write-Host "PCManager Windows 客户端双轨构建向导" -ForegroundColor Cyan
    Write-Host "============================================================" -ForegroundColor Cyan
    $urlHint = if ([string]::IsNullOrWhiteSpace($prevUrl)) { "当前为空，直接回车打通用 OTA 空地址包" } else { "回车沿用: $prevUrl | 输入 - 打空地址通用包" }
    $inUrl = Read-Host "1. 内置服务器地址 ($urlHint)"
    if ([string]::IsNullOrWhiteSpace($inUrl)) {
        $resolvedUrl = $prevUrl
    }
    elseif ($inUrl.Trim() -eq "-") {
        $resolvedUrl = ""
    }
    else {
        $resolvedUrl = $inUrl.Trim().TrimEnd('/')
    }

    if (-not [string]::IsNullOrWhiteSpace($resolvedUrl)) {
        $defaultTokDisplay = if ([string]::IsNullOrWhiteSpace($prevToken)) { "PCM-DEFAULT-ENROLL-2026" } else { $prevToken }
        $inTok = Read-Host "2. 内置首次注册口令 (回车使用: $defaultTokDisplay | 输入 - 留空)"
        if ([string]::IsNullOrWhiteSpace($inTok)) {
            $resolvedToken = $defaultTokDisplay
        }
        elseif ($inTok.Trim() -eq "-") {
            $resolvedToken = ""
        }
        else {
            $resolvedToken = $inTok.Trim()
        }
    }

    $brandHint = if ([string]::IsNullOrWhiteSpace($prevBrandName)) { "当前默认 PCManager，回车留空以服务端下发为准" } else { "回车沿用: $prevBrandName | 输入 - 清空" }
    $inBrand = Read-Host "3. 默认客户端软件名称 ($brandHint)"
    if ([string]::IsNullOrWhiteSpace($inBrand)) {
        $resolvedBrandName = $prevBrandName
    }
    elseif ($inBrand.Trim() -eq "-") {
        $resolvedBrandName = ""
    }
    else {
        $resolvedBrandName = $inBrand.Trim()
    }
}

# 清理品牌名中的控制字符与单引号，限制最长 32 字符
if (-not [string]::IsNullOrWhiteSpace($resolvedBrandName)) {
    $resolvedBrandName = ($resolvedBrandName -replace "[\x00-\x1F\x7F']", "").Trim()
    if ($resolvedBrandName.Length -gt 32) {
        $resolvedBrandName = $resolvedBrandName.Substring(0, 32)
    }
}

if ($shouldSaveCfg) {
    Save-LocalBuildConfig $LocalCfgPath @{
        serverUrl       = $resolvedUrl
        enrollmentToken = $resolvedToken
        otaPublicKey    = $resolvedPubKey
        brandName       = $resolvedBrandName
    }
}

$urlDisplay = if ([string]::IsNullOrWhiteSpace($resolvedUrl)) { "<空 - 通用 OTA 升级包（保留本机已绑定服务器与密钥）>" } else { $resolvedUrl }
$tokDisplay = if ([string]::IsNullOrWhiteSpace($resolvedToken)) { "<空>" } else { $resolvedToken }
$pubDisplay = if ([string]::IsNullOrWhiteSpace($resolvedPubKey)) { "<未配置（仅执行 SHA-256 校验）>" } else { $resolvedPubKey }
$brandDisplay = if ([string]::IsNullOrWhiteSpace($resolvedBrandName)) { "<未固化 - 默认 PCManager，随服务端实时下发同步>" } else { $resolvedBrandName }

Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "编译 PCManager Windows 客户端 (Go + MyGo 纯 GPU · CGO_ENABLED=0)" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "版本           : $Version ($Commit)"
Write-Host "目标架构       : windows/$Arch"
Write-Host "内置服务器地址 : $urlDisplay"
Write-Host "内置注册口令   : $tokDisplay"
Write-Host "默认软件名称   : $brandDisplay"
Write-Host "OTA 验签公钥   : $pubDisplay"
Write-Host ""

if (-not (Test-Path $DistDir)) {
    New-Item -ItemType Directory -Path $DistDir -Force | Out-Null
}

$guiFlag = if ($Console) { "" } else { "-H=windowsgui " }
$ldFlags = "-s -w ${guiFlag}-X main.Version=$Version -X main.Commit=$Commit -X main.BuildTime=$BuildTime -X main.DefaultServerURL=$resolvedUrl -X main.DefaultEnrollmentToken=$resolvedToken -X main.OtaPublicKey=$resolvedPubKey"
if (-not [string]::IsNullOrWhiteSpace($resolvedBrandName)) {
    $ldFlags += " -X 'main.DefaultBrandName=$resolvedBrandName'"
}

$outPrimary = Join-Path $DistDir "pcmanager-agent.exe"
$outVersioned = Join-Path $DistDir "PCManager-Agent-$Version-windows-$Arch.exe"

Push-Location $ClientDir
try {
    $prevCgo = $env:CGO_ENABLED
    $prevGoos = $env:GOOS
    $prevGoarch = $env:GOARCH
    $prevToolchain = $env:GOTOOLCHAIN
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = $Arch
    if ([string]::IsNullOrWhiteSpace($env:GOTOOLCHAIN)) {
        $env:GOTOOLCHAIN = "auto"
    }
    try {
        go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="$ldFlags" -o $outVersioned ./cmd/pcmanager-agent
        if ($LASTEXITCODE -ne 0) { throw "Windows 客户端编译失败，退出码：$LASTEXITCODE" }
    }
    finally {
        $env:CGO_ENABLED = $prevCgo
        $env:GOOS = $prevGoos
        $env:GOARCH = $prevGoarch
        $env:GOTOOLCHAIN = $prevToolchain
    }
}
finally {
    Pop-Location
}

Copy-Item -Path $outVersioned -Destination $outPrimary -Force

# 可选 Ed25519 签名
$sigOut = ""
if ($Sign -or -not [string]::IsNullOrWhiteSpace($PrivateKeyPath)) {
    $keyFile = if (-not [string]::IsNullOrWhiteSpace($PrivateKeyPath)) { $PrivateKeyPath } else { $DefaultOtaPrivPath }
    if (-not (Test-Path $keyFile)) {
        throw "未找到 Ed25519 私钥文件：$keyFile（请先运行 .\scripts\generate-ota-keys.ps1）"
    }
    $privKeyB64 = ([System.IO.File]::ReadAllText($keyFile, [System.Text.Encoding]::UTF8)).Trim()
    $tmpSigner = Join-Path ([System.IO.Path]::GetTempPath()) ("pcm-sign-" + [Guid]::NewGuid().ToString("N") + ".go")
    $signerCode = @'
package main
import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
	"strings"
)
func main() {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("PCM_TMP_PRIV_KEY")))
	if err != nil { panic(err) }
	var priv ed25519.PrivateKey
	switch len(raw) {
	case ed25519.SeedSize:
		priv = ed25519.NewKeyFromSeed(raw)
	case ed25519.PrivateKeySize:
		priv = ed25519.PrivateKey(raw)
	default:
		panic(fmt.Sprintf("invalid ed25519 key length: %d", len(raw)))
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil { panic(err) }
	sig := ed25519.Sign(priv, data)
	if err := os.WriteFile(os.Args[1]+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0644); err != nil { panic(err) }
}
'@
    try {
        $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
        [System.IO.File]::WriteAllText($tmpSigner, $signerCode, $utf8NoBom)
        $prevTmpKey = $env:PCM_TMP_PRIV_KEY
        $env:PCM_TMP_PRIV_KEY = $privKeyB64
        try {
            go run $tmpSigner $outVersioned
            if ($LASTEXITCODE -ne 0) { throw "Ed25519 签名失败" }
        }
        finally {
            $env:PCM_TMP_PRIV_KEY = $prevTmpKey
        }
        $sigOut = "$outVersioned.sig"
    }
    finally {
        Remove-Item $tmpSigner -Force -ErrorAction SilentlyContinue
    }
}

$exeBytes = (Get-Item $outVersioned).Length
$exeMB = [math]::Round($exeBytes / 1MB, 2)
$exeHash = (Get-FileHash -Path $outVersioned -Algorithm SHA256).Hash.ToLowerInvariant()

Write-Host ""
Write-Host "============================================================" -ForegroundColor Green
Write-Host "[成功] PCManager Windows 客户端构建完成" -ForegroundColor Green
Write-Host "============================================================" -ForegroundColor Green
Write-Host "标准输出文件   : $outPrimary"
Write-Host "版本归档文件   : $outVersioned"
Write-Host "文件体积       : $exeMB MB ($exeBytes B)"
Write-Host "SHA-256        : $exeHash"
Write-Host "内置服务器地址 : $urlDisplay"
if (-not [string]::IsNullOrWhiteSpace($sigOut)) {
    Write-Host "Ed25519 签名   : $sigOut" -ForegroundColor Yellow
}
Write-Host ""

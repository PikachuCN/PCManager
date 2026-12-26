<#
.SYNOPSIS
    PCManager 全栈本地一体化构建脚本（Windows PowerShell）
    步骤：
      1. 构建 Ant Design Pro V6 前端 (web/ -> web/dist)
      2. 将 web/dist 嵌入 server/webdist/dist
      3. 以 CGO_ENABLED=0 静态编译 Go 一体化单二进制至 dist\pcmanager(.exe)
      4. 可选：编译 Go+MyGo 纯 GPU Windows 客户端至 dist\pcmanager-agent.exe

.EXAMPLE
    .\scripts\build-all.ps1
    .\scripts\build-all.ps1 -Version "v1.0.0" -TargetOS "linux" -TargetArch "amd64"
    .\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient
    .\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient -AgentServerUrl "http://127.0.0.1:5000" -AgentEnrollmentToken "PCM-DEFAULT-ENROLL-2026"
#>
[CmdletBinding()]
param(
    [string]$Version = "",
    [string]$TargetOS = "",
    [string]$TargetArch = "",
    [switch]$SkipWeb,
    [switch]$IncludeClient,
    [ValidateSet("amd64", "arm64")]
    [string]$ClientArch = "amd64",
    [string]$AgentServerUrl,
    [string]$AgentEnrollmentToken,
    [string]$AgentBrandName,
    [string]$OtaPublicKey
)

$ErrorActionPreference = "Stop"

$RootDir = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$WebDir = Join-Path $RootDir "web"
$ServerDir = Join-Path $RootDir "server"
$EmbedDistDir = Join-Path $ServerDir "webdist\dist"
$DistDir = Join-Path $RootDir "dist"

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

if ([string]::IsNullOrWhiteSpace($TargetOS)) {
    $TargetOS = (& go env GOOS).Trim()
}
if ([string]::IsNullOrWhiteSpace($TargetArch)) {
    $TargetArch = (& go env GOARCH).Trim()
}

if (-not (Test-Path $DistDir)) {
    New-Item -ItemType Directory -Path $DistDir -Force | Out-Null
}

Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "PCManager 全栈一体化构建" -ForegroundColor Cyan
Write-Host "============================================================" -ForegroundColor Cyan
Write-Host "版本     : $Version ($Commit)"
Write-Host "构建时间 : $BuildTime"
Write-Host "目标平台 : $TargetOS/$TargetArch"
Write-Host ""

# ------------------------------------------------------------------------------
# 1. 构建前端并嵌入 Go embed.FS 目录
# ------------------------------------------------------------------------------
if (-not $SkipWeb) {
    Write-Host "[1/3] 构建 Ant Design Pro V6 管理后台..." -ForegroundColor Yellow
    Push-Location $WebDir
    try {
        if (-not (Test-Path "node_modules")) {
            if (Test-Path "package-lock.json") {
                npm ci --no-audit --no-fund
                if ($LASTEXITCODE -ne 0) {
                    Write-Host "[提示] npm ci 遇到平台锁文件差异，回退执行 npm install..." -ForegroundColor DarkYellow
                    npm install --no-audit --no-fund
                }
            }
            else {
                npm install --no-audit --no-fund
            }
            if ($LASTEXITCODE -ne 0) { throw "前端依赖安装失败" }
        }
        npm run build
        if ($LASTEXITCODE -ne 0) { throw "前端生产构建失败" }
    }
    finally {
        Pop-Location
    }

    Write-Host "[2/3] 同步 web/dist 产物至 server/webdist/dist..." -ForegroundColor Yellow
    if (-not (Test-Path $EmbedDistDir)) {
        New-Item -ItemType Directory -Path $EmbedDistDir -Force | Out-Null
    }
    Get-ChildItem -Path $EmbedDistDir -Force | Where-Object { $_.Name -ne ".gitkeep" } | Remove-Item -Recurse -Force
    Copy-Item -Path (Join-Path $WebDir "dist\*") -Destination $EmbedDistDir -Recurse -Force
}
else {
    Write-Host "[跳过] 已指定 -SkipWeb，保留当前 server/webdist/dist 内容。" -ForegroundColor DarkYellow
}

# ------------------------------------------------------------------------------
# 2. CGO_ENABLED=0 编译 Go 一体化单二进制服务端
# ------------------------------------------------------------------------------
Write-Host "[3/3] 静态编译 Go 服务端 (CGO_ENABLED=0)..." -ForegroundColor Yellow
$BinExt = if ($TargetOS -eq "windows") { ".exe" } else { "" }
$OutBinary = Join-Path $DistDir "pcmanager$BinExt"
$LdFlags = "-s -w -X main.Version=$Version -X main.Commit=$Commit -X main.BuildTime=$BuildTime"

Push-Location $ServerDir
try {
    $prevCgo = $env:CGO_ENABLED
    $prevGoos = $env:GOOS
    $prevGoarch = $env:GOARCH
    $env:CGO_ENABLED = "0"
    $env:GOOS = $TargetOS
    $env:GOARCH = $TargetArch
    try {
        go build -trimpath -ldflags="$LdFlags" -o $OutBinary ./cmd/pcmanager
        if ($LASTEXITCODE -ne 0) { throw "Go 服务端编译失败" }
    }
    finally {
        $env:CGO_ENABLED = $prevCgo
        $env:GOOS = $prevGoos
        $env:GOARCH = $prevGoarch
    }
}
finally {
    Pop-Location
}

$binInfo = Get-Item $OutBinary
$binMB = [math]::Round($binInfo.Length / 1MB, 2)
$binSha = (Get-FileHash -Path $OutBinary -Algorithm SHA256).Hash.ToLowerInvariant()
Write-Host "[成功] 服务端产物：$OutBinary ($binMB MB, SHA256: $binSha)" -ForegroundColor Green

# ------------------------------------------------------------------------------
# 3. 可选：构建 Go+MyGo 纯 GPU Windows 客户端
# ------------------------------------------------------------------------------
if ($IncludeClient) {
    Write-Host ""
    Write-Host "[附加] 构建 Go+MyGo Windows 客户端 ($ClientArch)..." -ForegroundColor Yellow
    $clientArgs = @{
        Version        = $Version
        Arch           = $ClientArch
        NonInteractive = $true
        NoSave         = $true
    }
    if ($PSBoundParameters.ContainsKey("AgentServerUrl")) {
        $clientArgs["ServerUrl"] = $AgentServerUrl
    }
    if ($PSBoundParameters.ContainsKey("AgentEnrollmentToken")) {
        $clientArgs["EnrollmentToken"] = $AgentEnrollmentToken
    }
    if ($PSBoundParameters.ContainsKey("AgentBrandName")) {
        $clientArgs["BrandName"] = $AgentBrandName
    }
    if ($PSBoundParameters.ContainsKey("OtaPublicKey")) {
        $clientArgs["OtaPublicKey"] = $OtaPublicKey
    }
    & (Join-Path $PSScriptRoot "build-client.ps1") @clientArgs
}

Write-Host ""
Write-Host "全部构建任务完成，产物目录：$DistDir" -ForegroundColor Cyan

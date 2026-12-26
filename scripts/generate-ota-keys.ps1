<#
.SYNOPSIS
    生成 PCManager OTA 升级包 Ed25519 签名密钥对（Windows PowerShell）

.DESCRIPTION
    使用 Go 标准库 crypto/ed25519 生成 256-bit Ed25519 公私钥对（零 OpenSSL 外部依赖），
    默认输出至受 .gitignore 保护的 ota-keys\ 目录：
      - ota-keys\ota-private.key    (Base64 编码 64 字节 Ed25519 私钥，切勿提交至 Git！)
      - ota-keys\ota-public.key     (Base64 编码 32 字节 Ed25519 公钥，配置给服务端与客户端)
      - ota-keys\ota-keys-info.txt  (GitHub Actions Secrets/Variables 与服务端环境变量配置指引)

.EXAMPLE
    .\scripts\generate-ota-keys.ps1
    .\scripts\generate-ota-keys.ps1 -OutDir ".\ota-keys" -Force
#>
[CmdletBinding()]
param(
    [string]$OutDir = "",
    [switch]$Force
)

$ErrorActionPreference = "Stop"

$RootDir = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $OutDir = Join-Path $RootDir "ota-keys"
}

$PrivPath = Join-Path $OutDir "ota-private.key"
$PubPath = Join-Path $OutDir "ota-public.key"
$InfoPath = Join-Path $OutDir "ota-keys-info.txt"

if ((Test-Path $PrivPath) -and (-not $Force)) {
    throw "私钥文件已存在：$PrivPath。为避免意外轮换导致已部署客户端验签失败，脚本已中止；如确认需要重新生成请传 -Force。"
}

if (-not (Test-Path $OutDir)) {
    New-Item -ItemType Directory -Path $OutDir -Force | Out-Null
}

$tmpGo = Join-Path ([System.IO.Path]::GetTempPath()) ("pcm-genkey-" + [Guid]::NewGuid().ToString("N") + ".go")
$goCode = @'
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
)

func main() {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate ed25519 key failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	fmt.Println(base64.StdEncoding.EncodeToString(priv))
}
'@

try {
    $utf8NoBom = New-Object System.Text.UTF8Encoding($false)
    [System.IO.File]::WriteAllText($tmpGo, $goCode, $utf8NoBom)
    $outLines = @(& go run $tmpGo)
    if ($LASTEXITCODE -ne 0 -or $outLines.Count -lt 2) {
        throw "调用 Go 生成 Ed25519 密钥对失败，请确认已安装 Go 1.24+"
    }
    $pubB64 = $outLines[0].Trim()
    $privB64 = $outLines[1].Trim()
}
finally {
    Remove-Item $tmpGo -Force -ErrorAction SilentlyContinue
}

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)
[System.IO.File]::WriteAllText($PubPath, $pubB64 + "`n", $utf8NoBom)
[System.IO.File]::WriteAllText($PrivPath, $privB64 + "`n", $utf8NoBom)

$infoText = @"
============================================================
PCManager Ed25519 OTA 签名密钥生成完成
============================================================
公钥文件 : $PubPath
私钥文件 : $PrivPath  (高度机密，已受 .gitignore 保护，严禁提交至 Git！)

1. 服务端环境变量 (docker-compose.yml / .env / config.yaml):
   PCM_OTA_PUBLIC_KEY=$pubB64

2. GitHub Actions Repository Variables (Settings -> Secrets and variables -> Actions -> Variables):
   OTA_PUBLIC_KEY = $pubB64

3. GitHub Actions Repository Secrets (Settings -> Secrets and variables -> Actions -> Secrets):
   OTA_SIGNING_PRIVATE_KEY = $privB64

4. 本地打包并签名客户端:
   .\scripts\build-client.ps1 -ClearServerUrl -Sign
"@

[System.IO.File]::WriteAllText($InfoPath, $infoText + "`r`n", $utf8NoBom)

Write-Host $infoText -ForegroundColor Green

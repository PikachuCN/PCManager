#!/usr/bin/env bash
# ==============================================================================
# 生成 PCManager OTA 升级包 Ed25519 签名密钥对（Linux / macOS Bash）
# 用法：
#   ./scripts/generate-ota-keys.sh
#   ./scripts/generate-ota-keys.sh --out-dir ./ota-keys --force
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
OUT_DIR="${ROOT_DIR}/ota-keys"
FORCE=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --out-dir) OUT_DIR="${2:-}"; shift 2 ;;
    --out-dir=*) OUT_DIR="${1#*=}"; shift ;;
    --force|-f) FORCE=true; shift ;;
    *)
      echo "[错误] 未知参数：$1（支持 --out-dir / --force）" >&2
      exit 1
      ;;
  esac
done

PRIV_PATH="${OUT_DIR}/ota-private.key"
PUB_PATH="${OUT_DIR}/ota-public.key"
INFO_PATH="${OUT_DIR}/ota-keys-info.txt"

if [[ -f "${PRIV_PATH}" && "${FORCE}" != "true" ]]; then
  echo "[错误] 私钥文件已存在：${PRIV_PATH}。为避免意外轮换密钥导致已部署客户端验签失败，已中止；确认覆盖请加 --force。" >&2
  exit 1
fi

mkdir -p "${OUT_DIR}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

cat > "${TMP_DIR}/genkey.go" << 'EOF'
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
EOF

KEYS_OUT="$(go run "${TMP_DIR}/genkey.go")"
PUB_B64="$(printf '%s\n' "${KEYS_OUT}" | sed -n '1p' | tr -d '\r')"
PRIV_B64="$(printf '%s\n' "${KEYS_OUT}" | sed -n '2p' | tr -d '\r')"
if [[ -z "${PUB_B64}" || -z "${PRIV_B64}" ]]; then
  echo "[错误] 调用 Go 生成 Ed25519 密钥对失败，请确认已安装 Go 1.24+" >&2
  exit 1
fi

printf '%s\n' "${PUB_B64}" > "${PUB_PATH}"
printf '%s\n' "${PRIV_B64}" > "${PRIV_PATH}"
chmod 600 "${PRIV_PATH}"

cat > "${INFO_PATH}" << EOF
============================================================
PCManager Ed25519 OTA 签名密钥生成完成
============================================================
公钥文件 : ${PUB_PATH}
私钥文件 : ${PRIV_PATH}  (高度机密，已受 .gitignore 保护，严禁提交至 Git！)

1. 服务端环境变量 (docker-compose.yml / .env / config.yaml):
   PCM_OTA_PUBLIC_KEY=${PUB_B64}

2. GitHub Actions Repository Variables:
   OTA_PUBLIC_KEY = ${PUB_B64}

3. GitHub Actions Repository Secrets:
   OTA_SIGNING_PRIVATE_KEY = ${PRIV_B64}
EOF

cat "${INFO_PATH}"

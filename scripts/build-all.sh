#!/usr/bin/env bash
# ==============================================================================
# PCManager 全栈本地一体化构建脚本（Linux / macOS Bash）
# 用法：
#   ./scripts/build-all.sh
#   VERSION=v1.0.0 GOOS=linux GOARCH=arm64 ./scripts/build-all.sh
#   ./scripts/build-all.sh --version v1.0.0 --with-client
#   ./scripts/build-all.sh --skip-web
# ==============================================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
WEB_DIR="${ROOT_DIR}/web"
SERVER_DIR="${ROOT_DIR}/server"
CLIENT_DIR="${ROOT_DIR}/client"
EMBED_DIST_DIR="${SERVER_DIR}/webdist/dist"
DIST_DIR="${ROOT_DIR}/dist"

SKIP_WEB=false
INCLUDE_CLIENT=false
CLIENT_ARCH="amd64"
CLI_VERSION=""
AGENT_SERVER_URL="${AGENT_SERVER_URL:-}"
AGENT_ENROLLMENT_TOKEN="${AGENT_ENROLLMENT_TOKEN:-}"
AGENT_BRAND_NAME="${AGENT_BRAND_NAME:-}"
OTA_PUBLIC_KEY="${OTA_PUBLIC_KEY:-}"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) CLI_VERSION="${2:-}"; shift 2 ;;
    --version=*) CLI_VERSION="${1#*=}"; shift ;;
    --skip-web) SKIP_WEB=true; shift ;;
    --with-client) INCLUDE_CLIENT=true; shift ;;
    --client-arch) CLIENT_ARCH="${2:-amd64}"; shift 2 ;;
    --client-arch=*) CLIENT_ARCH="${1#*=}"; shift ;;
    --agent-server-url) AGENT_SERVER_URL="${2:-}"; shift 2 ;;
    --agent-server-url=*) AGENT_SERVER_URL="${1#*=}"; shift ;;
    --agent-enrollment-token) AGENT_ENROLLMENT_TOKEN="${2:-}"; shift 2 ;;
    --agent-enrollment-token=*) AGENT_ENROLLMENT_TOKEN="${1#*=}"; shift ;;
    --agent-brand-name) AGENT_BRAND_NAME="${2:-}"; shift 2 ;;
    --agent-brand-name=*) AGENT_BRAND_NAME="${1#*=}"; shift ;;
    --ota-public-key) OTA_PUBLIC_KEY="${2:-}"; shift 2 ;;
    --ota-public-key=*) OTA_PUBLIC_KEY="${1#*=}"; shift ;;
    *)
      echo "[错误] 未知参数：$1（支持 --version / --skip-web / --with-client / --client-arch / --agent-server-url / --agent-enrollment-token / --agent-brand-name / --ota-public-key）" >&2
      exit 1
      ;;
  esac
done

VERSION="${CLI_VERSION:-${VERSION:-$(git -C "${ROOT_DIR}" describe --tags --exact-match 2>/dev/null || echo "v1.0.0-dev")}}"
COMMIT="$(git -C "${ROOT_DIR}" rev-parse --short HEAD 2>/dev/null || echo "local")"
BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
TARGET_OS="${GOOS:-$(go env GOOS)}"
TARGET_ARCH="${GOARCH:-$(go env GOARCH)}"

mkdir -p "${DIST_DIR}"

echo "============================================================"
echo "PCManager 全栈一体化构建"
echo "============================================================"
echo "版本     : ${VERSION} (${COMMIT})"
echo "构建时间 : ${BUILD_TIME}"
echo "目标平台 : ${TARGET_OS}/${TARGET_ARCH}"
echo ""

# ------------------------------------------------------------------------------
# 1. 构建前端并嵌入 Go embed.FS 目录
# ------------------------------------------------------------------------------
if [[ "${SKIP_WEB}" == "false" ]]; then
  echo "[1/3] 构建 Ant Design Pro V6 管理后台..."
  (
    cd "${WEB_DIR}"
    if [[ ! -d node_modules ]]; then
      if [[ -f package-lock.json ]]; then
        npm ci --no-audit --no-fund || {
          rm -rf node_modules
          npm install --no-audit --no-fund --no-package-lock
        }
      else
        npm install --no-audit --no-fund --no-package-lock
      fi
    fi
    npm run build || {
      npm install --no-audit --no-fund --no-package-lock
      npm run build
    }
  )

  echo "[2/3] 同步 web/dist 产物至 server/webdist/dist..."
  mkdir -p "${EMBED_DIST_DIR}"
  find "${EMBED_DIST_DIR}" -mindepth 1 ! -name '.gitkeep' -exec rm -rf {} +
  cp -r "${WEB_DIR}/dist/." "${EMBED_DIST_DIR}/"
else
  echo "[跳过] 已指定 --skip-web，保留当前 server/webdist/dist 内容。"
fi

# ------------------------------------------------------------------------------
# 2. CGO_ENABLED=0 编译 Go 一体化单二进制服务端
# ------------------------------------------------------------------------------
echo "[3/3] 静态编译 Go 服务端 (CGO_ENABLED=0)..."
BIN_EXT=""
if [[ "${TARGET_OS}" == "windows" ]]; then
  BIN_EXT=".exe"
fi
OUT_BINARY="${DIST_DIR}/pcmanager${BIN_EXT}"
LDFLAGS="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME}"

(
  cd "${SERVER_DIR}"
  CGO_ENABLED=0 GOOS="${TARGET_OS}" GOARCH="${TARGET_ARCH}" \
    go build -trimpath -ldflags="${LDFLAGS}" -o "${OUT_BINARY}" ./cmd/pcmanager
)

echo "[成功] 服务端产物：${OUT_BINARY} ($(du -h "${OUT_BINARY}" | awk '{print $1}'))"

# ------------------------------------------------------------------------------
# 3. 可选：交叉编译 Windows 客户端 (CGO_ENABLED=0)
# ------------------------------------------------------------------------------
if [[ "${INCLUDE_CLIENT}" == "true" ]]; then
  echo ""
  echo "[附加] 交叉编译 Windows 客户端 (windows/${CLIENT_ARCH})..."
  CLIENT_OUT="${DIST_DIR}/pcmanager-agent.exe"
  CLIENT_VER_OUT="${DIST_DIR}/PCManager-Agent-${VERSION}-windows-${CLIENT_ARCH}.exe"
  CLIENT_LDFLAGS="-s -w -H=windowsgui -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME} -X main.DefaultServerURL=${AGENT_SERVER_URL} -X main.DefaultEnrollmentToken=${AGENT_ENROLLMENT_TOKEN} -X main.OtaPublicKey=${OTA_PUBLIC_KEY}"
  if [[ -n "${AGENT_BRAND_NAME}" ]]; then
    SAFE_BRAND="${AGENT_BRAND_NAME//\'/}"
    CLIENT_LDFLAGS="${CLIENT_LDFLAGS} -X 'main.DefaultBrandName=${SAFE_BRAND}'"
  fi
  (
    cd "${CLIENT_DIR}"
    CGO_ENABLED=0 GOTOOLCHAIN=auto GOOS=windows GOARCH="${CLIENT_ARCH}" \
      go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="${CLIENT_LDFLAGS}" -o "${CLIENT_OUT}" ./cmd/pcmanager-agent
  )
  cp "${CLIENT_OUT}" "${CLIENT_VER_OUT}"
  echo "[成功] 客户端产物：${CLIENT_OUT} ($(du -h "${CLIENT_OUT}" | awk '{print $1}'))"
  echo "[成功] 版本归档包：${CLIENT_VER_OUT}"
fi

echo ""
echo "全部构建任务完成，产物目录：${DIST_DIR}"

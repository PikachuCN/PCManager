# ==============================================================================
# PCManager - 三阶段静态一体化构建 Dockerfile (~30MB 生产镜像)
#   Stage 1: Node 22 构建 Ant Design Pro V6 前端静态资源 (web/dist)
#   Stage 2: Go 1.24 (CGO_ENABLED=0) 内嵌前端并静态编译单一可执行文件
#   Stage 3: Alpine 3.21 非 root 极简安全运行时（支持 HEALTHCHECK 与多架构）
# ==============================================================================

# ------------------------------------------------------------------------------
# Stage 1: 构建前端 SPA (Ant Design Pro V6)
# ------------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder

RUN apk add --no-cache libc6-compat

WORKDIR /src/web

COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then \
        npm ci --no-audit --no-fund || (rm -rf node_modules && npm install --no-audit --no-fund --no-package-lock); \
    else \
        npm install --no-audit --no-fund --no-package-lock; \
    fi

COPY web/ ./
RUN npm run build || (npm install --no-audit --no-fund --no-package-lock && npm run build)

# ------------------------------------------------------------------------------
# Stage 2: 静态编译 Go 一体化服务端（embed.FS 内嵌 web/dist）
# ------------------------------------------------------------------------------
FROM --platform=$BUILDPLATFORM golang:1.24-alpine AS server-builder

ARG TARGETOS=linux
ARG TARGETARCH=amd64
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

WORKDIR /src/server

COPY server/go.mod server/go.sum* ./
RUN go mod download

COPY server/ ./

# 将 Stage 1 编译产物嵌入 server/webdist/dist
RUN mkdir -p ./webdist/dist && rm -rf ./webdist/dist/*
COPY --from=web-builder /src/web/dist/ ./webdist/dist/

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME}" \
    -o /out/pcmanager \
    ./cmd/pcmanager

# ------------------------------------------------------------------------------
# Stage 3: 极简安全生产镜像 (Alpine 3.21 + 非 root 用户)
# ------------------------------------------------------------------------------
FROM alpine:3.21

LABEL org.opencontainers.image.title="PCManager" \
      org.opencontainers.image.description="Enterprise PC Operations, Device Wall & Digital Asset Management Platform (Go + Ant Design Pro V6)" \
      org.opencontainers.image.source="https://github.com/PikachuCN/PCManager"

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 pcmanager \
    && adduser -S -u 10001 -G pcmanager -H -s /sbin/nologin pcmanager \
    && mkdir -p /app/data /app/data/releases /app/data/snapshots /app/data/auditshots /app/data/mediacache /app/data/backups /app/data/geo \
    && chown -R pcmanager:pcmanager /app

WORKDIR /app

COPY --from=server-builder --chown=pcmanager:pcmanager /out/pcmanager /app/pcmanager

USER pcmanager

ENV TZ=Asia/Shanghai \
    PCM_HTTP_ADDR=:5000 \
    PCM_DATA_DIR=/app/data \
    PCM_GIN_MODE=release

# 5000: Web 后台 / REST API / Agent Smux v2 WS 隧道 / 实时远程桌面 WS / OpenAPI & CRM API
EXPOSE 5000

VOLUME ["/app/data"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD wget -qO- http://127.0.0.1:5000/api/v1/system/version >/dev/null 2>&1 || exit 1

ENTRYPOINT ["/app/pcmanager"]

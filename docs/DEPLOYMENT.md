# PCManager 生产部署与运维手册

本文档提供 **PCManager** 在 Docker Compose（SQLite / PostgreSQL / MySQL 三数据库）、Linux 单二进制 Systemd、Nginx HTTPS/WebSocket 反向代理、Ed25519 OTA 签名发版与热备份恢复方面的标准生产操作指南。

---

## 1. 环境与端口规划

| 组件 | 默认端口 | 协议 | 用途 |
| :--- | :--- | :--- | :--- |
| **PCManager 服务端** | `5000` | HTTP / WebSocket | Web 管理后台、REST API、`PC-Tunnel` Smux v2 WS（`/api/v1/agent/tunnel`）、实时远程桌面 WS（`/api/v1/devices/:id/desktop/ws`）、OpenAPI & CRM 接口 |
| **Nginx 反向代理（推荐）** | `80` / `443` | HTTPS / WSS | TLS 终止、长连接保活反代（WebAuthn Passkey 生产环境必须启用 HTTPS） |
| **PostgreSQL / MySQL（可选）** | `5432` / `3306` | TCP（仅内网） | 中大型企业集群数据库（容器编排默认不对外暴露宿主机端口） |

> 客户端全部通过出站 HTTPS/WSS 主动连接服务端 `:5000`（或 `:443`），**办公电脑端无需开放任何入站防火墙端口**。

---

## 2. 方式一：Docker Compose 一键生产部署（推荐）

### 2.1 默认零依赖 SQLite 模式（开箱即用）

适用于中小团队（数台至数百台办公电脑），自动开启 SQLite WAL 模式：

```bash
git clone https://github.com/PikachuCN/PCManager.git
cd PCManager

# 可选：创建 .env 覆盖外部访问地址与独立加密密钥
cat > .env << 'EOF'
PCM_EXTERNAL_URL=https://pcm.example.com
PCM_WEBAUTHN_RPID=pcm.example.com
PCM_WEBAUTHN_ORIGIN=https://pcm.example.com
PCM_JWT_SECRET=请替换为至少32位随机字符串
PCM_ENCRYPTION_KEY=请替换为独立的32位随机字符串
EOF

docker compose up -d
docker compose logs -f pcmanager
```

数据全部持久化在当前目录 `./data/` 下（包含 `pcmanager.db`、`.jwt_secret`、`.enc_key`、`releases/`、`snapshots/`、`auditshots/`、`mediacache/`、`backups/`）。

### 2.2 切换至 PostgreSQL 16 或 MySQL 8.4

面向数百至数千台 PC 并发运维或需要主从高可用时，通过 Docker Compose `--profile` 一键启用企业数据库：

**PostgreSQL 16 模式**：
```bash
PCM_DB_DRIVER=postgres \
PCM_DB_DSN="host=postgres user=pcmanager password=pcmanager dbname=pcmanager port=5432 sslmode=disable TimeZone=Asia/Shanghai" \
docker compose --profile postgres up -d
```

**MySQL 8.4 模式**：
```bash
PCM_DB_DRIVER=mysql \
PCM_DB_DSN="pcmanager:pcmanager@tcp(mysql:3306)/pcmanager?charset=utf8mb4&parseTime=True&loc=Local" \
docker compose --profile mysql up -d
```

> 生产环境请务必在 `.env` 中修改 `POSTGRES_PASSWORD` 或 `MYSQL_PASSWORD` / `MYSQL_ROOT_PASSWORD` 并同步更新 `PCM_DB_DSN`。

### 2.3 十秒零配置滚动升级

镜像由 GitHub Actions 自动推送至 `ghcr.io/pikachucn/pcmanager:latest`（支持 `linux/amd64` 与 `linux/arm64`）：

```bash
docker compose pull && docker compose up -d
```

---

## 3. 方式二：Linux 单二进制 + Systemd 部署

从 [GitHub Releases](https://github.com/PikachuCN/PCManager/releases) 下载对应架构的 `pcmanager-v*.tar.gz`（已内嵌全部前端静态资源，零外部依赖）：

```bash
sudo useradd -r -s /sbin/nologin -M pcmanager
sudo mkdir -p /opt/pcmanager/data
sudo tar -xzf pcmanager-v1.0.0-linux-amd64.tar.gz -C /opt/pcmanager
sudo cp /opt/pcmanager/deploy/config.example.yaml /opt/pcmanager/config.yaml
sudo chown -R pcmanager:pcmanager /opt/pcmanager

# 按需编辑 /opt/pcmanager/config.yaml 后注册 systemd 服务
sudo cp /opt/pcmanager/deploy/pcmanager.service /etc/systemd/system/pcmanager.service
sudo systemctl daemon-reload
sudo systemctl enable --now pcmanager
sudo systemctl status pcmanager
```

检查服务健康状态：
```bash
curl -s http://127.0.0.1:5000/api/v1/system/version
```

---

## 4. Nginx HTTPS 与 WebSocket 反向代理配置

将仓库内置模板 [`deploy/nginx.conf`](../deploy/nginx.conf) 复制至 `/etc/nginx/conf.d/pcmanager.conf`，替换域名与证书路径后重载：

```bash
sudo cp deploy/nginx.conf /etc/nginx/conf.d/pcmanager.conf
sudo nginx -t && sudo systemctl reload nginx
```

关键反代注意事项：
1. `/api/v1/agent/tunnel` 与 `/api/v1/devices/:id/desktop/ws` **必须关闭缓冲**（`proxy_buffering off`）并设置长超时（`proxy_read_timeout 3600s`），避免 Smux 隧道或远程桌面被 Nginx 默认 60 秒超时断开；
2. `client_max_body_size` 建议设为 `300m`，满足客户端安装包上传与数据库备份文件传输；
3. 启用 HTTPS 后，请同步设置 `PCM_EXTERNAL_URL=https://pcm.example.com`、`PCM_WEBAUTHN_RPID=pcm.example.com` 与 `PCM_WEBAUTHN_ORIGIN=https://pcm.example.com`。

---

## 5. Ed25519 OTA 签名密钥与 GitHub Actions 自动发版

### 5.1 生成固定 Ed25519 密钥对

```powershell
# Windows
.\scripts\generate-ota-keys.ps1

# Linux / macOS
./scripts/generate-ota-keys.sh
```

脚本会在 `ota-keys/`（受 `.gitignore` 保护，切勿提交）生成公私钥，并输出以下配置：
- **GitHub Repository Secrets**：`OTA_SIGNING_PRIVATE_KEY`（64 字节私钥 Base64）；
- **GitHub Repository Variables**：`OTA_PUBLIC_KEY`（32 字节公钥 Base64）；
- **服务端环境变量**：`PCM_OTA_PUBLIC_KEY`（与上方公钥一致）。

### 5.2 推送 Tag 一键全平台发版

```bash
git tag v1.0.0
git push origin v1.0.0
```

`.github/workflows/release.yml` 将自动并行产出并发布：
1. 三平台内嵌前端服务端单文件包（`linux-amd64` / `linux-arm64` / `windows-amd64`）；
2. 多架构 GHCR 容器镜像（`ghcr.io/pikachucn/pcmanager:v1.0.0` 与 `:latest`）；
3. Windows `amd64` / `arm64` 通用客户端 `.exe`、Ed25519 `.sig` 签名与 `SHA256SUMS.txt`。

---

## 6. 日常备份、密钥保管与数据清理

1. **在线热备份**：登录管理后台 **系统管理 → 备份与审计** 点击「生成在线热备份」下载快照（SQLite 自动执行一致性备份，不影响线上隧道）；也可定期备份 `./data` 目录（建议保留 `.enc_key` 与 `.jwt_secret` 离线安全副本，避免丢失 `AES-256-GCM` 主密钥导致已托管的微信库密钥与 MCMS Secret 无法解密）。
2. **自动数据清理**：服务端后台协程按 `deploy/config.example.yaml` 中 `retention` 配置自动清理过期媒体缓存（默认 7 天）、审计截屏（默认 30 天）、命令历史与审计日志（默认 90 天）。
3. **升级前核查**：跨大版本升级前建议先执行一次数据库备份，并核对 `docker compose logs --tail=100 pcmanager` 确认 GORM 自动迁移无报错。

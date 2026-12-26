<div align="center">

<!-- M5 阶段配图位：全栈架构视觉总览图
<img src="docs/images/hero-architecture.png" alt="PCManager 企业级电脑运维与数字资产管理平台架构图" width="100%" />
-->

# PCManager

**企业级办公电脑集中运维 · 16:10 仿真 PC「设备墙」巡检 · 低内存双角色强保活 · 微信数字资产管控 · GitHub 全自动 OTA 平台**

[![Go Server](https://img.shields.io/badge/Server-Go%201.24%20(CGO__ENABLED%3D0)-00ADD8?logo=go)](server/)
[![Web Console](https://img.shields.io/badge/Console-Ant%20Design%20Pro%20V6-1677FF?logo=antdesign)](web/)
[![Windows Client](https://img.shields.io/badge/Client-Go%20%2B%20MyGo%20GPU%20%C2%B7%200%20WebView2-0078D4?logo=windows)](client/)
[![Multi-DB](https://img.shields.io/badge/Database-SQLite%20%7C%20PostgreSQL%20%7C%20MySQL-336791)](deploy/config.example.yaml)
[![Auto OTA](https://img.shields.io/badge/Auto%20OTA-PikachuCN%2FPCManager-181717?logo=github)](docs/USER_MANUAL.md)

[**3 分钟快速启动**](#-3-分钟快速启动) · [**架构全景**](#-架构全景) · [**核心能力巡礼**](#-核心能力巡礼) · [**客户端双轨打包**](#-windows-客户端双轨打包与-ed25519-签名) · [**使用与配置说明书**](docs/USER_MANUAL.md) · [**部署手册**](docs/DEPLOYMENT.md)

</div>

---

## ✨ 为什么选择 PCManager？

**PCManager** 采用 **Go 单二进制一体化服务端（`embed.FS` 内嵌 Ant Design Pro V6 前端）+ Go & MyGo 纯 GPU 原生绘制 Windows 客户端** 全栈架构，专为数十至数千台企业办公电脑打造——彻底摆脱 `.NET` 大体积运行时与 `WebView2` 内存膨胀，兼顾**极低常驻内存、免 UAC 静默自升级、可视化设备墙巡检、合规透明远程协助、微信 3.x/4.x 只读数字资产分析与 MCMS V5 固定资产对账**：

| 核心维度 | 传统方案 (`.NET WinForms` + HTTP 轮询) | **PCManager (Go 全栈 + MyGo 纯 GPU)** | 核心工程收益 |
| :--- | :--- | :--- | :--- |
| **客户端内存与依赖** | 自包含 ~50 MB，常驻 65~110 MB | **纯 Go + `mygo/ui` 原生 GPU（零 WebView2）**，后台常驻 **~12~18 MB** | 内存直降 **75%+**，关闭窗口立即释放 GPU 缓存 |
| **保活与免 UAC 升级** | 仅开机启动项，覆盖 `Program Files` 易弹 UAC | **单 `exe` 双角色（`SCM 系统服务` + `桌面托盘`）**，被杀 3s 拉起，系统服务原子替换 + `.old.exe` 失败回滚 | **开机未登录即在线**，100% 免弹窗静默升级防变砖 |
| **通信隧道模型** | 20 秒 HTTP 轮询 + 独立 SignalR | **`PC-Tunnel`（`Smux v2 over WebSocket`）单连接多路复用** + 一机一密 `DeviceSecret` | 指令毫秒级下发，客户端无需开放入站端口 |
| **仿真 PC 设备墙** | 简单列表页，缺按需缩略图池与降级屏 | **16:10 仿真现代显示器矩阵**：有画面渲染高清缩略图，锁屏/无图优雅降级数字信息屏 | 平时 **0% 截屏 CPU 开销**，一键抓拍全墙与深色机房大屏 |
| **权限治理与数据库** | 单管理员账密 + 仅 SQLite | **多用户 + 29 项三级 RBAC + 分组 `DataScope` 行级隔离 + Passkey**；GORM 无缝切换 **SQLite / PG / MySQL** | 从小团队单机平滑演进至跨部门企业集群 |
| **发版与资产协同** | 手工本地发包，缺乏固定资产联动 | **GitHub Actions 全自动构建多架构 Docker & Ed25519 签名双架构客户端**；原生对接 **MCMS V5 `FixedAsset`** | `git push origin v1.x.x` 一键发版，`docker compose pull` 10 秒升级 |

---

## 🏗️ 架构全景

```mermaid
flowchart TB
    subgraph Client["Windows PC 客户端 (Go + MyGo 纯 GPU · 单 exe 双角色)"]
        SVC["PCManagerService (Session 0 系统服务 ~7MB)<br/>开机在线 · Smux v2 隧道 · 3s 守护托盘 · 免 UAC 原子 OTA & 回滚"]
        TRAY["PCManager Tray & LiteUI (用户桌面会话 ~12MB)<br/>Win32 托盘 · mygo/ui 极简主屏 + 口令解锁 IT 工具箱<br/>多屏抓拍 · 实时远控与穿透警示条 · 微信 3.x/4.x 只读提取"]
        SVC <-->|"Named Pipe IPC (\\\\.\\pipe\\PCManagerAgentIPC)"| TRAY
    end

    subgraph Server["Go 单二进制一体化服务端 (CGO_ENABLED=0 · embed.FS)"]
        API["Gin REST API + WebAuthn Passkey + JWT<br/>29 项三级 RBAC + 分组 DataScope 行级隔离"]
        TUN["PC-Tunnel 网关 (Smux v2 over WS)<br/>0x01 CONTROL_RPC · 0x02 DESKTOP_STREAM"]
        WALL["SnapshotStore 设备墙快照中心<br/>按需 ~25KB 抓拍 · 平时 0 截屏开销"]
        WX["微信数字资产引擎<br/>原始 wxId 去重撞单 · AES-256-GCM 密钥库 · 按需语音/AI"]
        OTA["GitHub Auto-OTA & Ed25519 验签<br/>3 次失败熔断 · PowerShell 一键装机生成器"]
        DB[("GORM v2 三数据库存储<br/>SQLite WAL | PostgreSQL | MySQL")]
    end

    subgraph Web["Ant Design Pro V6 管理后台 (@umijs/max 4 + React 18)"]
        UI["运营大盘 · 16:10 仿真 PC 设备墙 · 实时远程桌面 · 微信资产中心 · OTA & MCMS"]
    end

    SVC <==>|"WSS /api/v1/agent/tunnel"| TUN
    Web <-->|"HTTPS + WS /api/v1/*"| API
    API --> TUN & WALL & WX & OTA & DB
```

---

## 🖥️ 核心能力巡礼

> **注（M1 初版说明）**：以下八大核心模块已预留 `docs/images/` 实机配图槽位，M5 全栈融合验收阶段将补充真实运行高清截图。

1. **16:10 仿真 PC 平铺「设备墙」（`/devices/wall`）**：现代极窄边框显示器 + 金属底座矩阵；有抓拍时铺满真实桌面缩略图，无画面或锁屏时自动切换高对比度数字信息屏（`ZC-xxxx` 资产号、电脑名/保管人、CPU/内存/C 盘进度条、IP 与微信号数）；支持深色机房大屏与一键全墙抓拍。<!-- M5: docs/images/ui-device-wall.png -->
2. **运营总览大盘与智能引导（`/dashboard` & `/user/login`）**：首启蓝色初始凭据卡改密即永久隐藏；Passkey 免密登录；一屏掌握在线率、MCMS 绑定率、微信撞单率、高负载预警与版本分布。<!-- M5: docs/images/ui-dashboard.png -->
3. **高密度设备台账与新机一行命令入库（`/devices/list` & `/devices/provision`）**：多维秒筛、批量命令与通道调度；PowerShell 一键装机脚本自动下载校验并静默注册系统服务上线。<!-- M5: docs/images/ui-devices.png -->
4. **合规透明实时远程桌面（`/remote/desktop/:id`）**：基于 Smux `0x02` 低延迟二进制帧流；默认只读观察模式零打扰，切换键鼠接管模式时被控端立即弹出 Win32 置顶点击穿透红色提示条；支持多显示器切换与侧边命令终端。<!-- M5: docs/images/ui-remote-desktop.png -->
5. **微信 3.x / 4.x 只读数字资产与撞单中心（`/wechat/*`）**：严守全程只读红线与 `AES-256-GCM` 密钥托管复用（~0.5s 免扫内存）；按原始 `wxId` 全公司去重与 `SalesCount > 1` 撞单高亮对比；按需同步 64 位应用消息、单字节 XOR 原图与 `silk-wasm` 语音播放；100% 兼容 `/api/crm/*` 增量同步。<!-- M5: docs/images/ui-wechat-assets.png -->
6. **GitHub 全自动 OTA 与 MCMS V5 资产对账（`/ota/releases` & `/integration/mcms`）**：自动同步 `PikachuCN/PCManager` Releases、强制 SHA-256 + Ed25519 验签、3 次失败自动熔断；一键对账 MCMS V5 `FixedAsset`（`ExternalSystem="pc-mgmt"` / SN / Hostname）同步 `ZC-xxxx` 与硬件回补。<!-- M5: docs/images/ui-ota-mcms.png -->
7. **Go + MyGo 纯 GPU 精简客户端与 IT 运维工具箱（`client/`）**：零 WebView2、零 Emoji、Linear/Apple 克制极简主屏；口令解锁后内置自包含备份还原、C 盘桌面/文档/微信目录迁移、KMS 合规激活、免提权 ICMP 网络测速折线图与服务器配置。<!-- M5: docs/images/client-lite-ui.png -->
8. **三级 RBAC 与分组 `DataScope` 行级隔离（`/system/*`）**：29 项精细权限码、4 套预设角色、部门分组数据范围隔离、全量操作审计日志与数据库在线热备份。

---

## 🚀 3 分钟快速启动

### 方式一：Docker Compose 一键生产部署（推荐）

```bash
git clone https://github.com/PikachuCN/PCManager.git
cd PCManager

# 1. 默认零依赖 SQLite WAL 模式（数据持久化于 ./data）
docker compose up -d

# 2. 可选：启用内置 PostgreSQL 16 模式
PCM_DB_DRIVER=postgres \
PCM_DB_DSN="host=postgres user=pcmanager password=pcmanager dbname=pcmanager port=5432 sslmode=disable TimeZone=Asia/Shanghai" \
docker compose --profile postgres up -d

# 3. 可选：启用内置 MySQL 8.4 模式
PCM_DB_DRIVER=mysql \
PCM_DB_DSN="pcmanager:pcmanager@tcp(mysql:3306)/pcmanager?charset=utf8mb4&parseTime=True&loc=Local" \
docker compose --profile mysql up -d

# 4. 零停机快速滚动升级（拉取 GHCR 最新多架构镜像）
docker compose pull && docker compose up -d
```

启动后访问 **`http://localhost:5000`**，使用初始账号 **`admin` / `admin123`** 登录并立即修改密码。

### 方式二：源码全栈一体化编译（产出内嵌前端的单二进制）

```powershell
# Windows PowerShell：构建前端 -> 嵌入 Go 服务端 -> 编译 dist\pcmanager.exe 与 dist\pcmanager-agent.exe
.\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient
.\dist\pcmanager.exe
```

```bash
# Linux / macOS Bash
chmod +x ./scripts/build-all.sh
./scripts/build-all.sh --version v1.0.0
./dist/pcmanager
```

---

## 💻 Windows 客户端双轨打包与 Ed25519 签名

```powershell
# 1. 交互式向导（自动记忆 ServerUrl/EnrollmentToken 至受 .gitignore 保护的 .client-build.local.json）
.\scripts\build-client.ps1

# 2. 命令行直接注入服务器地址与注册口令
.\scripts\build-client.ps1 -ServerUrl "https://pcm.example.com" -EnrollmentToken "PCM-DEFAULT-ENROLL-2026"

# 3. 构建通用 OTA 空地址升级包（升级时 100% 保留办公电脑已绑定的服务器地址与密钥）
.\scripts\build-client.ps1 -NonInteractive -ClearServerUrl

# 4. 生成 Ed25519 签名密钥对并签名发布（也可填入 GitHub Actions Secrets 自动发版）
.\scripts\generate-ota-keys.ps1
.\scripts\build-client.ps1 -NonInteractive -ClearServerUrl -Sign
```

新办公电脑在管理员 PowerShell 中粘贴一行命令即可自动完成下载校验与系统服务注册：
```powershell
irm "https://pcm.example.com/api/v1/provision/install.ps1?token=PCM-DEFAULT-ENROLL-2026" | iex
```

---

## ⚙️ 核心配置速查（`config.yaml` & `PCM_*`）

| 环境变量 | YAML 键路径 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `PCM_HTTP_ADDR` | `server.httpAddr` | `:5000` | Web 控制台、API、Smux 隧道与远程桌面监听端口 |
| `PCM_EXTERNAL_URL` | `server.externalUrl` | `http://localhost:5000` | 外部公开访问基地址（装机命令与下载链） |
| `PCM_DATA_DIR` | `server.dataDir` | `./data` | 持久化数据目录 |
| `PCM_DB_DRIVER` | `database.driver` | `sqlite` | 数据库方言：`sqlite` / `postgres` / `mysql` |
| `PCM_DB_DSN` | `database.dsn` | `./data/pcmanager.db` | 数据库连接串 |
| `PCM_JWT_SECRET` | `auth.jwtSecret` | 自动生成持久化 | JWT 签名密钥 |
| `PCM_ENCRYPTION_KEY` | `security.encryptionKey` | 自动生成持久化 | AES-256-GCM 敏感字段加密主密钥 |
| `PCM_GITHUB_REPO` | `github.repo` | `PikachuCN/PCManager` | 自动拉取客户端 Release 的 GitHub 仓库 |
| `PCM_OTA_PUBLIC_KEY` | `ota.publicKey` | `""` | Base64 Ed25519 OTA 升级包验签公钥 |
| `PCM_CRM_API_KEY` | `crm.apiKey` | `""` | `/api/crm/*` 开放接口鉴权密钥 |

完整参数字典详见 [**《软件使用与全量配置说明书》**](docs/USER_MANUAL.md#9-全量配置参数参考字典)。

---

## 📚 完整文档导航与目录结构

| 文档路径 | 内容说明 |
| :--- | :--- |
| [**`docs/USER_MANUAL.md`**](docs/USER_MANUAL.md) | **软件使用与全量配置说明书**：首次登录、客户端双角色操作与运维工具箱、一键装机、设备墙、微信资产、全量参数字典与 FAQ |
| [**`docs/DEPLOYMENT.md`**](docs/DEPLOYMENT.md) | **生产部署与运维手册**：Docker 三数据库部署、Systemd、Nginx HTTPS/WS 反代、Ed25519 自动发版与热备份 |
| [**`docs/PROTOCOL.md`**](docs/PROTOCOL.md) | **PC-Tunnel v2 通信协议规范**：一机一密、Smux v2 流类型（`0x01`/`0x02`）、Named Pipe IPC、Ed25519 OTA 回滚与全量 API 清单 |
| [**`docs/MCMS_V5_INTEGRATION.md`**](docs/MCMS_V5_INTEGRATION.md) | **MCMS V5 固定资产集成指南**：`FixedAsset` 对账匹配规则及 MCMS 侧 `/api/open/fixed-asset` 标准三步 C# 代码 |
| [**`docs/PROJECT_ROADMAP.md`**](docs/PROJECT_ROADMAP.md) | **里程碑路线图**：M1~M6 阶段交付规划、验收门槛与中文 Git 提交节奏 |
| [**`AGENTS.md`**](AGENTS.md) | **工程协作准则与硬性技术红线**：模块边界、各端规范、标准验证命令与强制中文 Git 提交规范 |

```text
PCManager/
├── server/                     # Go 1.24+ 一体化服务端 (CGO_ENABLED=0, GORM 三库, RBAC, Smux v2, 微信资产, Auto-OTA, MCMS)
├── client/                     # Go + MyGo 纯 GPU Windows 客户端 (零 WebView2/零 Emoji, 双角色强保活, 运维工具箱, 只读采集)
├── web/                        # Ant Design Pro V6 管理后台 (16:10 仿真 PC 设备墙, 实时远程桌面, 微信资产中心, OTA & RBAC)
├── deploy/                     # config.example.yaml, Nginx HTTPS/WebSocket 反代模板, Linux systemd 守护单元
├── scripts/                    # 全栈构建 (build-all.*), 客户端双轨打包 (build-client.ps1), Ed25519 密钥生成 (generate-ota-keys.*)
├── docs/                       # 协议规范、部署手册、MCMS 集成契约、路线图、使用说明书与配图目录 (docs/images/)
└── .github/workflows/          # CI 自动校验 (ci.yml) 与 v* Tag 多平台服务端 + GHCR 多架构镜像 + 签名客户端发版 (release.yml)
```

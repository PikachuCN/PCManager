<div align="center">

<img src="docs/images/hero-architecture.png" alt="PCManager 企业级电脑运维与数字资产管理平台架构图" width="100%" />

<br/>

# PCManager

**企业级办公电脑集中运维 · 16:10 仿真 PC「设备墙」巡检 · 低内存双角色强保活 · 微信数字资产管控 · GitHub 全自动 OTA 平台**

[![Go Server](https://img.shields.io/badge/Server-Go%201.24%20(23.25%20MB%20Single%20Binary)-00ADD8?logo=go)](server/)
[![Web Console](https://img.shields.io/badge/Console-Ant%20Design%20Pro%20V6-1677FF?logo=antdesign)](web/)
[![Windows Client](https://img.shields.io/badge/Client-Go%20%2B%20MyGo%20GPU%20(13.9%20MB%20%C2%B7%200%20SQLite%20%C2%B7%200%20WebView2)-0078D4?logo=windows)](client/)
[![Multi-DB](https://img.shields.io/badge/Database-SQLite%20%7C%20PostgreSQL%20%7C%20MySQL-336791)](deploy/config.example.yaml)
[![Auto OTA](https://img.shields.io/badge/Auto%20OTA-PikachuCN%2FPCManager-181717?logo=github)](docs/USER_MANUAL.md)

[**3 分钟快速启动**](#-3-分钟快速启动) · [**仿真设备墙**](#1-1610-仿真-pc-平铺设备墙device-wall低带宽巡检大屏) · [**原生 GPU 客户端**](#3-go--mygo-纯-gpu-精简客户端与口令保护-it-运维工具箱) · [**微信数字资产**](#8-微信-3x4x-只读数字资产库与全公司客户撞单分析) · [**使用与配置说明书**](docs/USER_MANUAL.md) · [**部署手册**](docs/DEPLOYMENT.md)

</div>

---

## ✨ 为什么选择 PCManager？

**PCManager** 采用 **Go 单二进制一体化服务端（`embed.FS` 内嵌 Ant Design Pro V6 前端，实测 ~23.25 MB）+ Go & MyGo 纯 GPU 原生绘制 Windows 客户端（实测 `amd64` ~13.92 MB / `arm64` ~12.56 MB，零 SQLite、零 GORM、零 WebView2，内嵌多尺寸 PE 品牌图标）** 全栈架构，专为数十至数千台企业办公电脑打造——彻底摆脱 `.NET` 大体积运行时与 `WebView2` 多进程内存膨胀，兼顾**极低常驻内存、免 UAC 静默自升级、950×550 维修级硬件配置看板、可视化设备墙巡检、合规透明远程协助、微信 3.x/4.x 只读数字资产分析与 MCMS V5 固定资产对账**：

| 核心维度 | 传统方案 (`.NET WinForms` + HTTP 轮询) | **PCManager (Go 全栈 + MyGo 纯 GPU)** | 实测工程收益 |
| :--- | :--- | :--- | :--- |
| **客户端内存与体积** | 自包含 ~50 MB，常驻 65~110 MB | **`13.92 MB` (`amd64`) / `12.56 MB` (`arm64`) 纯 Go + `mygo/ui` 原生 GPU（零 SQLite/GORM/WebView2）**，静默常驻 **~25.1 MB**（双角色拆分态更低） | 体积较初版再降 34.5%，内嵌 PE `.rsrc` 品牌图标，关闭窗口自动 `ClearDetachedCache` 释放 GPU 缓存 |
| **保活与免 UAC 升级** | 仅开机启动项，覆盖 `Program Files` 易弹 UAC | **单 `exe` 双角色（`SCM 系统服务` + `桌面托盘`）**，被杀 3s 拉起，系统服务原子替换 + `.old.exe` 失败回滚 | **开机未登录即在线**，100% 免弹窗静默升级防变砖 |
| **通信隧道模型** | 20 秒 HTTP 轮询 + 独立 SignalR | **`PC-Tunnel`（`Smux v2 over WebSocket`）单连接多路复用** + 一机一密 `DeviceSecret` | 指令毫秒级下发，客户端无需开放入站端口 |
| **仿真 PC 设备墙** | 简单列表页，缺按需缩略图池与降级屏 | **16:10 仿真现代显示器矩阵**：有画面渲染高清缩略图（~32 KB JPEG），锁屏/无图优雅降级数字信息屏 | 平时 **0% 截屏 CPU 开销**，一键抓拍全墙与深色机房大屏 |
| **权限治理与数据库** | 单管理员账密 + 仅 SQLite | **多用户 + 29 项三级 RBAC + 分组 `DataScope` 行级隔离 + Passkey**；GORM 无缝切换 **SQLite / PG / MySQL** | 从小团队单机平滑演进至跨部门企业集群 |
| **发版与资产协同** | 手工本地发包，缺乏固定资产联动 | **GitHub Actions 全自动构建多架构 Docker & Ed25519 签名双架构客户端**；原生对接 **MCMS V5 `FixedAsset`** | `git push origin v1.x.x` 一键发版，`docker compose pull` 10 秒升级 |

---

## 🖥️ 核心界面巡礼与九大业务能力

### 1. 16:10 仿真 PC 平铺「设备墙（Device Wall）」低带宽巡检大屏

以 **16:10 现代极窄边框显示器 + 金属底座支架** 矩阵同屏平铺展示授权分组内全部受管办公电脑，支持紧凑/标准/高清三档机身尺寸、深浅机房大屏模式与自动轮询：
- **有画面铺满真实桌面缩略图**：点击「一键抓拍全墙画面」时经 `PC-Tunnel` 按需下发 `capture_snapshot` 单帧抓拍（~25~35 KB JPEG）并持久化至 `SnapshotStore`，平时保持 **0 截屏开销**；
- **无画面或锁屏优雅降级数字信息屏**：尚未抓拍、锁屏或离线的电脑自动渲染高对比度数字基础信息屏（MCMS 资产号 `ZC-xxxx`、电脑名与保管人、CPU/内存/C 盘紧凑进度条、内网/公网 IP、OS 与受管微信号数），悬停即可一键单机抓拍、进入实时远程桌面或查阅硬件详情。

![PCManager 16:10 仿真 PC 平铺设备墙大屏](docs/images/ui-device-wall.png)

---

### 2. 运营总览大盘与多维负载预警

一屏掌控全网办公电脑总数、在线率、MCMS 固定资产绑定率、受管微信号总数、全公司去重客户数与撞单率，同时展示近 7 天在线与审计趋势图、客户端版本分布饼图、CPU/内存/C 盘高负载告警排行与实时事件流。

![PCManager 运营总览大盘](docs/images/ui-dashboard.png)

---

### 3. Go + MyGo 纯 GPU `950×550` 宽屏配置看板与 IT 运维工具箱

客户端完全基于 `github.com/egoist/mygo` (`mygo/ui`) 原生 GPU 绘制，**零 SQLite/GORM、零 WebView2、零 Emoji**（启用 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"` 裁剪后 `amd64` 仅 **13.92 MB**、`arm64` 仅 **12.56 MB**），内嵌 16~256 多尺寸 PE `.rsrc` 品牌图标与 `PerMonitorV2` 高分屏清单：
- **直观服务态与「一键安装后台服务」**：彻底摒弃易误解的旧称谓，统一展示 **「未安装服务」**（琥珀色）与 **「服务守护中」**（翠绿色）状态徽章；未安装服务时直接双击运行即可免密查看配置与使用运维工具，点击左侧底部 **「一键安装后台服务」** 即可通过 Win32 UAC 提权安装至 `%ProgramFiles%\PCManager`、继承当前服务器配置并启动开机保活服务；
- **`950×550` 宽屏双栏硬件配置看板**：左侧 `192px` 导航栏 + 右侧双列宽屏主看板，首屏一眼看清 CPU、主板/整机型号与 BIOS、序列号 SN/硬件 UUID、独立/集成显卡 GPU、物理内存、全盘分区（C/D/E... 卷标、文件系统与低空间高亮）、系统版本/开机运行时长、网卡 MAC/内外网 IP 及微信归档摘要，支持 **「一键复制配置单」** 写入系统剪贴板；
- **企业客户端品牌定制与全网热更新**：支持在管理后台 **「系统与权限 → 客户端品牌定制（`/system/branding`）」** 随时修改客户端软件名称并经 Smux `update_branding` 毫秒级广播全网在线电脑，无需重启或重新编译即可热刷新窗口标题、托盘提示、右键菜单与配置单标题（离线电脑重连/心跳自动同步，新装机脚本同步生效，底层系统服务名与 IPC 管道恒定不变）；
- **PBKDF2 口令保护 IT 运维工具箱**（未安装服务时免口令直开，已安装系统服务态下受本地口令保护）：宽屏双列排布 **U 盘自包含完整备份与非破坏还原**、**C 盘桌面/文档/微信 3.x&4.x 目录安全迁移**、**Windows KMS 合规激活与 ANSI/GBK 精准解码**、**三视图网络诊断工作台（网卡/网关/百兆降速识别、四层全链路体检、一键 Ping 默认网关、TCP 端口检测、一键刷新 DNS 与「外网宽带 + 内网服务端」双模流式测速）** 与 **服务与连接配置/环形日志**。

![Go + MyGo 纯 GPU 950×550 宽屏硬件配置看板与 IT 运维工具箱实机图](docs/images/client-lite-ui.png)

---

### 4. 首次启动智能登录引导与 WebAuthn Passkey 安全体系

- **开箱即测，改密即隐**：首次启动时控制台打印醒目初始凭据横幅，登录页顶部自动呈现蓝色初始凭据引导卡（`admin` / `admin123` + **「一键填入」** + 最新客户端 `.exe` 直链）；修改初始密码后 `/api/v1/auth/bootstrap-status` 永久置为 `false`，引导卡自动永久隐藏。
- **Passkey + 29 项三级 RBAC + 分组 `DataScope`**：支持 Windows Hello / 指纹 / Face ID 免密登录；内置 `super_admin`、`it_ops`、`sales_auditor`、`viewer` 四套预设角色，支持自定义角色按部门分组执行行级数据隔离。

![首次启动智能登录引导与 Passkey 免密登录](docs/images/ui-login.png)

---

### 5. 高密度办公电脑设备台账与批量远程运维

按部门分组、在线态、C 盘空间告警、KMS 激活态、MCMS 绑定状态与客户端版本多维秒筛；支持批量下发远程命令、批量抓拍、批量调整升级通道；单机详情抽屉与详情页完整呈现硬件配置、磁盘清单、MCMS 资产卡片、远程命令输出历史、本机受管微信号，并内置 **「网络诊断与测速」** 标签页（经 Smux `net_diagnose` 一键远程体检本机网关/百兆降速/四层链路/TCP 端口并执行内/外网双模流式测速）。

![高密度办公电脑设备台账](docs/images/ui-devices.png)

---

### 6. 新机入库中心：PowerShell 一行命令静默装机

在管理后台选择目标分组与注册口令，自动生成含当前服务端地址与口令的 PowerShell 一键装机命令；IT 运维人员在新电脑管理员终端粘贴回车即可自动下载最新版 `pcmanager-agent.exe`、校验 `SHA-256`、安装并注册 `PCManagerService` 系统服务（开机未登录即上线，托盘被误杀 3 秒拉起）。

![新机一键入库与 PowerShell 装机命令生成器](docs/images/ui-provision.png)

---

### 7. 合规透明实时远程桌面工作台（Smux `0x02` 低延迟推流）

- **默认只读观察模式**：管理员打开远程桌面默认仅只读观察，不拦截键鼠且不打扰员工日常工作，服务端在 `observe` 态硬拦截一切输入帧；
- **一键切换键鼠接管模式**：具备 `device:remote:control` 权限的管理员切换控制模式后，被控端桌面顶部立即弹出 Win32 置顶点击穿透红色提示条（*「IT 运维管理员正在远程协助本机」*）；支持多显示器切换、画质/FPS 调节、文本剪贴板、组合快捷键与侧边远程命令终端；离开页面立即关流并销毁提示条。

![实时远程桌面工作台](docs/images/ui-remote-desktop.png)

---

### 8. 微信 3.x / 4.x 只读数字资产库与全公司客户撞单分析

- **全程只读、零 SQLite 外部库与 `AES-256-GCM` 密钥托管**：纯 Go 标准库 SQLite3 B-Tree 只读页解析器（支持 4096B 页与溢出页链）配合纯 Go SQLCipher-4 解密，无需引入任何 SQLite/GORM 引擎，绝不注入 DLL、绝不修改微信数据库；数据库解密密钥统一经 `AES-256-GCM`（`enc:v1:`）加密落库，二次同步优先复用服务端缓存密钥首页校验（~0.5s 免扫内存）；
- **原始 `wxId` 全公司去重与撞单高亮**：始终以不可变微信原始 ID（兼容早期非 `wxid_` 自定义原始号）去重并实时计算 `SalesCount`，一键筛选被多个销售重复添加的 **撞单 VIP 客户** 并排对比备注与标签，且管理等级/标签绝不被自动同步覆盖；
- **按需聊天与媒体/语音 + CRM 兼容**：按指定客户增量拉取 64 位应用消息（转账/红包/文件/链接/引用），按需提取单字节 XOR 原图与 `media_0.db` SILK 语音，完整兼容 `/api/crm/*` 增量同步接口与可选 AI 概览。

![微信全公司去重客户库与多销售撞单高亮分析](docs/images/ui-wechat-assets.png)

---

### 9. GitHub 全自动 OTA 升级与 MCMS V5 固定资产对账

- **GitHub Auto-OTA 与防失联熔断**：默认绑定 `PikachuCN/PCManager` 一键/定时同步最新 Windows `amd64`/`arm64` 客户端包，强制校验 `SHA256SUMS.txt` 与可选 Ed25519 `.sig` 签名；支持 `stable`/`beta`/`manual` 通道灰度分发，客户端原子替换 + `--healthcheck` 自检失败自动回滚 `.old.exe`，单版本连续失败 3 次服务端自动熔断切入 `manual`；
- **MCMS V5 固定资产对账**：通过 `X-Access-Key` + `X-Secret-Key` 对接 MCMS V5 `/api/open/fixed-asset`，按 `ExternalSystem="pc-mgmt"` / `HardwareUUID` → `SerialNumber` → `Hostname` 幂等关联 `ZC-xxxx` 固定资产编号、保管人与位置，支持缺失硬件参数自动回补。

![GitHub 全自动 OTA 升级中心与 MCMS V5 固定资产对账](docs/images/ui-ota-mcms.png)

---

## 🏗️ 系统架构全景

```mermaid
flowchart TB
    subgraph Client["Windows PC 客户端 (Go + MyGo 纯 GPU · 13.92 MB · 零 SQLite/WebView2)"]
        SVC["PCManagerService (Session 0 系统服务 ~7MB)<br/>开机在线 · Smux v2 隧道 · 3s 守护托盘 · 免 UAC 原子 OTA & 回滚"]
        TRAY["PCManager Tray & LiteUI (用户桌面会话 ~12MB)<br/>Win32 托盘 · 950×550 宽屏硬件配置看板 + IT 运维工具箱<br/>多屏抓拍 · 实时远控与穿透警示条 · 纯 Go B-Tree 微信只读提取"]
        SVC <-->|"Named Pipe IPC (\\\\.\\pipe\\PCManagerAgentIPC)"| TRAY
    end

    subgraph Server["Go 单二进制一体化服务端 (CGO_ENABLED=0 · embed.FS · 23.25 MB)"]
        API["Gin REST API + WebAuthn Passkey + JWT<br/>29 项三级 RBAC + 分组 DataScope 行级隔离"]
        TUN["PC-Tunnel 网关 (Smux v2 over WS)<br/>0x01 CONTROL_RPC · 0x02 DESKTOP_STREAM"]
        WALL["SnapshotStore 设备墙快照中心<br/>按需 ~30KB 抓拍 · 平时 0 截屏开销"]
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

启动后访问 **`http://localhost:5000`**，点击登录页引导卡一键填入初始账号 **`admin` / `admin123`** 登录并立即修改密码。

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

构建脚本自动启用纯 GPU 裁剪标签 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"` 并链接多尺寸 PE `.rsrc` 品牌图标资源（`rsrc_windows_{amd64,arm64}.syso`），产出 `amd64` ~13.92 MB / `arm64` ~12.56 MB 单文件：

```powershell
# 1. 交互式向导（自动记忆 ServerUrl/EnrollmentToken 至受 .gitignore 保护的 .client-build.local.json）
.\scripts\build-client.ps1

# 2. 命令行直接注入服务器地址、注册口令与可选定制软件名称
.\scripts\build-client.ps1 -ServerUrl "https://pcm.example.com" -EnrollmentToken "PCM-DEFAULT-ENROLL-2026" -BrandName "星辰IT助手"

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
| `PCM_AGENT_BRAND_NAME` | `server.agentBrandName` | `PCManager` | 默认企业定制客户端软件名称（后台 `/system/branding` 随时热下发） |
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
├── client/                     # Go + MyGo 纯 GPU Windows 客户端 (13.9 MB, 零 SQLite/WebView2/Emoji, 950×550 硬件看板与运维箱)
├── web/                        # Ant Design Pro V6 管理后台 (16:10 仿真 PC 设备墙, 实时远程桌面, 微信资产中心, OTA & RBAC)
├── deploy/                     # config.example.yaml, Nginx HTTPS/WebSocket 反代模板, Linux systemd 守护单元
├── scripts/                    # 全栈构建 (build-all.*), 客户端双轨打包 (build-client.ps1), Ed25519 密钥生成 (generate-ota-keys.*)
├── docs/                       # 协议规范、部署手册、MCMS 集成契约、路线图、使用说明书与 12 张高清架构/界面实机配图 (docs/images/)
└── .github/workflows/          # CI 自动校验 (ci.yml) 与 v* Tag 多平台服务端 + GHCR 多架构镜像 + 签名客户端发版 (release.yml)
```

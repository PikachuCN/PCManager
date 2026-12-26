# PCManager 软件使用与全量配置说明书（User & Configuration Manual）

本说明书面向企业 IT 运维工程师、数字资产管理员与系统部署人员，全面涵盖 **PCManager** 的快速部署、首次登录引导、Windows 客户端双层界面与运维工具箱、批量新机入库、16:10 仿真 PC 设备墙、远程桌面协助、微信数字资产与撞单分析、GitHub 全自动 OTA、MCMS V5 对账及全量配置参数字典。

![PCManager 全栈架构与双角色保活视觉总览](images/hero-architecture.png)

---

## 目录

1. [快速部署与首次登录引导](#1-快速部署与首次登录引导)
2. [Windows 客户端双轨构建、运行模式与防失联保护](#2-windows-客户端双轨构建运行模式与防失联保护)
3. [办公电脑批量入库部署方式](#3-办公电脑批量入库部署方式)
4. [客户端 950×550 宽屏硬件配置看板与 IT 运维工具箱操作指南](#4-客户端-950550-宽屏硬件配置看板与-it-运维工具箱操作指南)
5. [16:10 仿真 PC「设备墙」与实时远程桌面协助](#5-1610-仿真-pc设备墙与实时远程桌面协助)
6. [微信数字资产管理、撞单分析与 CRM 对接](#6-微信数字资产管理撞单分析与-crm-对接)
7. [GitHub 全自动 OTA 升级、Ed25519 验签与熔断管理](#7-github-全自动-ota-升级ed25519-验签与熔断管理)
8. [RBAC 权限隔离、客户端品牌定制、MCMS V5 对账与数据库备份](#8-rbac-权限隔离客户端品牌定制mcms-v5-对账与数据库备份)
9. [全量配置参数参考字典](#9-全量配置参数参考字典)
10. [常见问题与排障指南（FAQ）](#10-常见问题与排障指南faq)

---

## 1. 快速部署与首次登录引导

### 1.1 启动服务端

**Docker Compose（推荐，开箱零外部依赖）**：
```bash
git clone https://github.com/PikachuCN/PCManager.git
cd PCManager
docker compose up -d
```

**单二进制直接运行**：
```powershell
# Windows 源码全栈编译并运行（产出 ~23.25 MB 服务端与 ~13.92 MB amd64 / ~12.56 MB arm64 客户端）
.\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient
.\dist\pcmanager.exe
```

服务端默认监听 `:5000`，同时承载 Web 管理后台、REST API、`PC-Tunnel` WebSocket 隧道与实时远程桌面网关。多数据库（PostgreSQL / MySQL）与 Nginx HTTPS 配置详见 [`docs/DEPLOYMENT.md`](DEPLOYMENT.md)。

### 1.2 首次登录智能引导与安全改密

1. 首次启动时，服务端自动创建默认超级管理员账号 **`admin`**，初始密码 **`admin123`**，并在控制台打印醒目引导横幅。
2. 浏览器打开 `http://<服务器IP>:5000` 进入登录页：
   - 若管理员尚未修改初始密码，页面顶部自动显示蓝色初始凭据卡片（含 **「一键填入」** 按钮与最新 Windows 客户端安装包直链）；
   - 登录后请立即在右上角菜单 **「修改密码」** 完成改密；改密成功后 `/api/v1/auth/bootstrap-status` 永久返回 `needsPasswordChange: false`，引导卡片自动永久隐藏。
3. 改密后可在个人中心绑定 **WebAuthn Passkey**（Windows Hello / 指纹 / Face ID / 安全密钥），后续支持一键免密登录（生产域名需启用 HTTPS）。

![首次登录蓝色智能凭据引导与 Passkey 页](images/ui-login.png)

登录后默认进入 **运营总览大盘（`/dashboard`）**，直观呈现全网在线率、MCMS 固定资产绑定率、微信撞单率、近 7 天趋势与高负载电脑预警排行：

![运营总览大盘](images/ui-dashboard.png)

---

## 2. Windows 客户端双轨构建、运行模式与防失联保护

### 2.1 客户端三种运行模式

PCManager 客户端编译为单一零依赖可执行文件 `pcmanager-agent.exe`（纯 Go + `mygo/ui` GPU 原生绘制，启用纯 GPU 裁剪标签 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"` 后 **`amd64` 仅 13.92 MB、`arm64` 仅 12.56 MB**，100% 零 SQLite/GORM、零 WebView2，内嵌多尺寸 PE `.rsrc` 品牌图标与 `PerMonitorV2` 高分屏清单，自身配置缓存全部采用纯 JSON/文本，无需安装 `.NET` 或 `VC++`）：

| 运行态与状态徽章 | 触发方式 | 内存表现 | 典型场景与行为 |
| :--- | :--- | :--- | :--- |
| **服务守护中 — 系统服务 (`--service`)** | Windows SCM 开机自启（`PCManagerService`） | ~7~12 MB | 运行于 Session 0，**开机未登录即上线**；维持 `PC-Tunnel` 长连接、响应系统命令、执行免 UAC 原子 OTA 升级，并每 3 秒巡检守护当前用户桌面托盘 |
| **服务守护中 — 桌面托盘 (`--tray`)** | 由系统服务在活跃桌面会话自动拉起 | ~10~15 MB | 默认仅驻留 Win32 任务栏图标不建 GPU 窗口；通过命名管道响应抓拍/远控/微信纯 Go B-Tree 只读采集；点击托盘打开 `950×550` 宽屏窗口，关闭窗口立即 `ClearDetachedCache` 释放 GPU 缓存 |
| **未安装服务（直接双击运行）** | 在未注册服务的电脑上直接双击 `.exe` | 静默实测 ~25.1 MB | 界面左上角显示琥珀色 **「未安装服务」** 徽章，单进程提供本机硬件看板、隧道连接与全部 5 项 **免口令直开 IT 运维工具**；点击左侧底部 **「一键安装后台服务」** 即可自动 UAC 提权安装并切换为 **「服务守护中」**（保留 `--portable` CLI 兼容参数） |

### 2.2 本地双轨编译（记忆开发地址 vs 空地址通用 OTA 包）

`scripts/build-client.ps1` 默认开启 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"` 将 `mygo/internal/webview2` 彻底移出依赖图并链接双架构 PE 图标资源（`rsrc_windows_{amd64,arm64}.syso`）：

```powershell
# 1. 交互式向导：自动记忆常用服务器地址与口令至 .client-build.local.json（已受 .gitignore 保护）
.\scripts\build-client.ps1

# 2. 传参直接注入内置服务器地址、注册口令与可选定制软件名称
.\scripts\build-client.ps1 -ServerUrl "https://pcm.example.com" -EnrollmentToken "PCM-DEFAULT-ENROLL-2026" -BrandName "星辰IT助手"

# 3. 构建与 GitHub Release 一致的「空地址通用 OTA 升级包」（不覆盖本地记忆）
.\scripts\build-client.ps1 -NonInteractive -ClearServerUrl

# 4. 构建 arm64 版本并生成 Ed25519 签名
.\scripts\generate-ota-keys.ps1
.\scripts\build-client.ps1 -Arch arm64 -NonInteractive -ClearServerUrl -Sign

# 5. 直接使用 go build 手工编译（client/ 目录下）
$env:CGO_ENABLED="0"
go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o ..\dist\pcmanager-agent.exe .\cmd\pcmanager-agent
```

### 2.3 地址优先级与双层防失联保护

1. **升级空地址包 100% 保留配置**：客户端升级通用包覆盖 `.exe` 时绝不清空 `%ProgramData%\PCManager\agent.json`，保留已绑定的 `serverUrl`、`deviceId` 与 `deviceSecret`。
2. **启动自检与自动回滚**：原子替换新版本前自动备份原文件为 `pcmanager-agent.old.exe`，随后执行 `--healthcheck` 子进程校验；自检或启动失败立即回滚 `.old.exe` 并上报 `ROLLED_BACK`。
3. **新服务器 5 次连败自动回退**：通过后台或工具箱切换至新服务器地址前，客户端自动备份旧服务器凭据；若连续 5 次隧道握手失败，自动恢复上一个已验证连通的服务器配置。

---

## 3. 办公电脑批量入库部署方式

### 方式一：PowerShell 一键静默装机（推荐新电脑快速上线）

1. 登录管理后台进入 **电脑设备中心 → 新机一键入库（`/devices/provision`）**；
2. 选择目标部门分组与注册口令（或新建有时效/次数限制的口令）；
3. 复制后台生成的一行安装命令，在目标 Windows 办公电脑以**管理员身份打开 PowerShell** 粘贴回车：
   ```powershell
   irm "https://pcm.example.com/api/v1/provision/install.ps1?token=PCM-DEFAULT-ENROLL-2026" | iex
   ```
4. 脚本将自动下载最新版 `pcmanager-agent.exe`、校验 `SHA-256`、安装至 `%ProgramFiles%\PCManager\`、注册 `PCManagerService` 系统服务（含故障自动重启恢复策略）并立即连接上线。

![新机一键入库与 PowerShell 装机命令生成器](images/ui-provision.png)

电脑上线后即可在 **电脑设备中心 → 设备台账（`/devices/list`）** 按分组、在线态、磁盘告警、KMS 激活与 MCMS 资产状态秒筛，执行批量命令或查阅单机详情；单机详情页内置 **「网络诊断与测速」** 标签页（需 `device:command` 权限与分组 `DataScope`），支持管理员远程对任意在线电脑发起四层全链路与默认网关体检、百兆降速排查、TCP 端口探测及「内网服务端 / 外网宽带」双模流式测速并可视化回显速率曲线：

![高密度办公电脑设备台账](images/ui-devices.png)

### 方式二：手动命令行静默安装 / 卸载

```powershell
# 管理员终端执行安装并指定服务端地址与注册口令
.\pcmanager-agent.exe --install --server-url "https://pcm.example.com" --token "PCM-DEFAULT-ENROLL-2026"

# 如需卸载系统服务与自启项
.\pcmanager-agent.exe --uninstall
```

---

## 4. 客户端 `950×550` 宽屏硬件配置看板与 IT 运维工具箱操作指南

![Go + MyGo 纯 GPU 950×550 宽屏硬件配置看板与 IT 运维工具箱双态实机图](images/client-lite-ui.png)

### 4.1 `950×550` 宽屏双栏界面与维修级「本机概览与配置」

左键单击任务栏托盘图标或直接双击单文件 `.exe` 即可打开 **`950×550`**（最小 `860×500`）原生 GPU 宽屏双栏窗口（支持深色/浅色主题一键切换，关闭窗口即销毁句柄并释放 GPU 缓存）：
- **左侧 `192px` 侧边导航栏**：顶部展示品牌图标与 **「服务守护中」**（翠绿）/ **「未安装服务」**（琥珀）状态徽章；中部清晰分区排列 **「本机概览与配置」** 与 5 项 **「IT 运维工具」**；底部为版本与服务状态卡，未安装服务时醒目提供 **「一键安装后台服务」**（未提权时自动通过 Win32 `ShellExecuteExW("runas")` 唤起 UAC 提权完成服务安装并继承当前服务器配置）。
- **右侧双列宽屏主看板**：
  - **顶部操作栏**：展示计算机名、MCMS 资产号（`ZC-xxxx`）、部门与隧道延迟，提供 **「一键复制配置单」**（生成工整纯文本硬件与网络诊断配置单写入剪贴板）、**「立即同步」** 与 **「检查更新」**；
  - **左列（整机核心硬件配置单）**：集中呈现处理器型号与核数/线程数、主板/整机型号与 BIOS 版本、序列号 SN 与硬件 UUID 短码、独立/集成显卡 GPU、物理内存总量、Windows 系统版本、当前登录用户与开机运行时长、主物理网卡名称/MAC 与内外网 IP；
  - **右列（实时负载与全盘分区明细）**：展示 CPU 与物理内存实时占用水表条、全盘所有分区（`C:` / `D:` / `E:` ...）卷标/文件系统/剩余与总容量进度条（剩余空间 `< 10%` 自动琥珀/红色高亮告警）以及办公微信只读归档状态摘要。

### 4.2 解锁并使用「IT 运维工具箱」

- **未安装服务态**：点击左侧 5 项「IT 运维工具」全部免口令直接切换，便于现场 IT 维修人员带 U 盘即开即用；
- **服务守护中态**：普通员工仅可浏览与复制「本机概览与配置」；点击左侧带几何锁图标的 5 项工具时，右侧平滑呈现紧凑 PBKDF2-SHA256 口令解锁面板（默认回退 `admin123`，强烈建议首次部署后修改），解锁一次后当前窗口会话内可自由切换 5 项宽屏双列工具，关窗回托盘自动重新上锁：

1. **备份与还原**：左侧勾选微信 3.x/4.x、企业微信、桌面、文档并自动执行硬链接物理体积预估，右侧选择目标盘执行完整自包含复制备份（支持 exFAT 无损还原、复制校验、`Retention=1` 清理旧份与非破坏还原）。
2. **目录迁移**：安全将桌面/文档（`User Shell Folders`）与微信 3.x/4.x 存储目录从 C 盘迁移至 D/E 盘（先复制校验再删源并安全回写配置）。
3. **系统激活**：只读查询 Windows 授权激活状态，支持一键调用企业合规内网 KMS 服务器激活（精准按系统 ANSI/GBK 解码 `slmgr` 输出，零乱码）。
4. **网络诊断（三视图工作台 + 顶部一键刷新 DNS）**：顶部提供 **`全链路体检`** | **`连续 Ping (含网关)`** | **`网速测试`** 三段式切换胶囊及右侧 **`一键刷新 DNS`**（Win32 `DnsFlushResolverCache` 免子进程刷新）与 **`刷新网卡`** 按钮（关闭窗口回托盘时自动取消正在运行的 Ping/测速上下文，绝不后台偷跑流量）：
   - **全链路体检**：调用 Win32 `GetAdaptersAddresses` 毫秒级提取主网卡名称、物理协商速率（有线网卡 `<= 100 Mbps` 自动琥珀色高亮百兆降速告警）、本机 IP/掩码、**默认网关 IP** 与 **DNS 服务器**；一键逐跳执行 `L1 默认网关` → `L2 DNS 解析` → `L3 管理服务端` → `L4 公共互联网` 四层体检并给出中文故障定界结论与排障建议；底部内置 **TCP 端口连通检测**（支持 `网关:80`、`445 共享`、`3389 远桌`、`9100 打印`、`443` 快捷预设）；
   - **连续 Ping (含网关)**：动态生成本机 `默认网关`、`本机 DNS`、`管理服务端`、`223.5.5.5`、`114.114.114.114` 一键测速目标，宽幅 GPU 折线图同步以底部红柱标识丢包断流并展示 6 项统计指标；
   - **双模网速测试**：支持 **`外网宽带测速`**（国内高速公共镜像源 + Cloudflare 自动首包竞速择优，限时流式下载与上传采样）与 **`内网服务端测速`**（携带一机一密连接 `/api/v1/agent/speedtest/{ping,down,up}` 零磁盘 4 并发保护流式测速，精准识别内网网线百兆降速或 WiFi 衰减），实时渲染下载 Mbps、上传 Mbps、基准延迟、网络抖动四大仪表卡与原生 GPU 速率曲线。
5. **服务与连接设置**：查看稳定 `HardwareUUID`、修改服务端地址与口令、测试握手连通性、查看/执行服务安装与查阅宽屏环形内存日志。

---

## 5. 16:10 仿真 PC「设备墙」与实时远程桌面协助

### 5.1 仿真 PC 平铺「设备墙」（`/devices/wall`）

- 以 **16:10 现代极窄边框显示器 + 底座支架** 同屏平铺所有授权分组内的受管办公电脑；
- 支持按分组/在线态/关键字筛选，支持「紧凑巡检 / 标准屏幕 / 高清大屏」三档布局与 **深色机房大屏全屏模式**；
- **平时 0 截屏开销**：仅在点击 **「一键抓拍全墙画面」** 或开启 30s/60s/5m 定时轮询时按需抓取 ~30 KB JPEG 缩略图；
- **无画面优雅降级**：处于锁屏或未抓拍状态的电脑自动切换为高对比度数字信息屏，清晰呈现 `ZC-xxxx` 资产号、电脑名/保管人、CPU/内存/C 盘进度条、内网/公网 IP 与微信号数。

![16:10 仿真 PC 显示器平铺设备墙](images/ui-device-wall.png)

### 5.2 实时远程桌面工作台（`/remote/desktop/:id`）

- **默认只读观察模式**：进入远控页默认仅查看画面，服务端硬拦截所有键鼠/剪贴板帧，不打扰员工工作；
- **一键切换键鼠接管模式**：具备 `device:remote:control` 权限的管理员点击切换控制模式后，被控端屏幕顶部立即显示 Win32 置顶点击穿透红色提示条：*「IT 运维管理员正在远程协助本机」*，满足企业合规透明要求；
- **多屏与快捷运维**：支持多显示器自由切换、画质/FPS 实时调节、文本剪贴板单向发送、快捷组合键及侧边远程命令终端抽屉；关闭页面或切换只读立即销毁客户端推流与提示条。

![实时远程桌面工作台](images/ui-remote-desktop.png)

---

## 6. 微信数字资产管理、撞单分析与 CRM 对接

> **合规红线**：客户端仅以只读方式访问微信数据与进程内存，严禁 DLL 注入与修改微信数据库；敏感数据库解密密钥（`WxDbKey`）经 `AES-256-GCM` 加密托管。

1. **受管微信号（`/wechat/accounts`）**：自动识别办公电脑上的微信 3.x / 4.x 账号，可维护归属销售备注（归属随微信号而非随电脑），一键远程触发联系人提取。
2. **全公司去重客户与撞单分析（`/wechat/contacts`）**：
   - 严格以微信原始 ID（`wxId`，兼容早期非 `wxid_` 自定义原始号）全公司去重；
   - 当同一客户被公司内多个销售微信号添加（`salesCount > 1`）时自动高亮标识 **「撞单客户」**，并排展示各销售对其的备注与标签；
   - 管理员维护的客户等级（`Level`）、管理备注与标签**绝不会被后续自动同步覆盖**；支持查阅客户昵称/微信号变更历史时间线。
3. **按需聊天记录、媒体与语音播放**：点击单个客户触发「同步聊天」按需拉取 `message_N.db` 增量记录（完整解析 64 位应用子类型：转账/红包/文件/链接/引用），按需查看原图并在浏览器通过 `silk-wasm` 原生解码播放 SILK 语音；临时媒体默认保留 7 天自动清理。
4. **CRM 开放接口**：在服务端配置 `PCM_CRM_API_KEY` 后，企业 CRM 可通过 `X-Api-Key` 调用 `GET /api/crm/contacts?updatedSince=...` 实现增量客户同步并通过 `PUT /api/crm/contacts/:wxid` 回写管理标签。

![微信全公司去重客户库与多销售撞单高亮分析](images/ui-wechat-assets.png)

---

## 7. GitHub 全自动 OTA 升级、Ed25519 验签与熔断管理

1. **直连同步**：服务端默认绑定 `PikachuCN/PCManager`，在 **OTA 版本中心（`/ota/releases`）** 点击「从 GitHub 同步」或开启自动轮询，即可自动下载最新 Windows `amd64`/`arm64` 客户端包并校验 `SHA256SUMS.txt` 与 Ed25519 `.sig` 签名；本地上传 `.exe` 在服务端配置 `PCM_OTA_PUBLIC_KEY` 时同样强制校验 `.sig` 签名。
2. **通道与灰度分发**：设备支持划分为 `stable`（稳定通道）、`beta`（灰度测试通道）与 `manual`（手动通道）；可按指定设备、部门分组、通道或全量在线匹配电脑下发升级任务。
3. **异常熔断**：若某台电脑对同一目标版本连续升级失败 3 次，服务端自动将该设备切入 `manual` 通道并标记熔断告警，避免异常环境反复重试。

![GitHub 全自动 OTA 客户端版本库与灰度推送中心](images/ui-ota-releases.png)

---

## 8. RBAC 权限隔离、客户端品牌定制、MCMS V5 对账与数据库备份

1. **多角色与部门 `DataScope` 行级隔离**：进入 **系统与权限管理（`/system/roles`）**，可基于 29 项细粒度权限码灵活装配角色，并将角色数据范围限定为「全部设备」或「指定部门分组」（例如区域销售总监仅可查看本部门电脑的微信撞单情况，跨组访问自动返回 `403 Forbidden`）。
2. **企业客户端品牌定制与全网实时下发（`/system/branding`）**：
   - 进入 **系统与权限 → 客户端品牌定制（`/system/branding`）**，管理员可自由定制 Windows 客户端面向员工展示的软件名称（最长 32 字符，如 `星辰IT运维助手`，留空或一键恢复默认 `PCManager`），右侧同步提供 `950×550` 窗口标题栏、系统托盘悬浮气泡与右键菜单的实时可视化预览；
   - 点击 **「保存并立即下发全网客户端」** 后，服务端即刻通过 `PC-Tunnel` Smux 隧道向全部在线电脑广播 `update_branding` 事件，客户端无需重启即可在 1 秒内热更新窗口标题、托盘提示、右键菜单与「一键复制配置单」标题；离线电脑在下次重连或心跳时自动同步，新机一键装机脚本（`install.ps1`）亦自动附带 `--brand-name` 参数；
   - **稳定性保证**：动态改名仅变更面向用户的软件展示名称，底层 Windows SCM 服务名（`PCManagerService`）、安装目录、单实例互斥量与命名管道路径（`\\.\pipe\PCManagerAgentIPC`）始终固定不变，绝不影响双角色保活与防失联 OTA 升级。
3. **MCMS V5 固定资产对账**：进入 **资产与开放平台 → MCMS V5 对接（`/integration/mcms`）** 配置 MCMS 服务地址与 `ak_`/`sk_` 即可自动按 `pc-mgmt` / `SN` / `Hostname` 关联 `ZC-xxxx` 资产编号与保管人；MCMS 侧三步开启接口代码详见 [`docs/MCMS_V5_INTEGRATION.md`](MCMS_V5_INTEGRATION.md)。
4. **在线热备份与审计日志**：在 **系统管理 → 审计与备份（`/system/logs`）** 随时按用户名与操作类型筛选查阅全部管理审计留痕，并一键生成下载数据库热备份。

![MCMS V5 固定资产台账双向对账中心](images/ui-mcms-integration.png)

---

## 9. 全量配置参数参考字典

### 9.1 服务端 `config.yaml` 与 `PCM_*` 环境变量完整对照表

加载优先级：**环境变量 `PCM_*` > `-config config.yaml` > 内置默认值**。

| 环境变量 | YAML 键路径 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- |
| `PCM_CONFIG` | CLI `-config` | `""` | 指定 YAML 配置文件路径 |
| `PCM_HTTP_ADDR` | `server.httpAddr` | `:5000` | HTTP / WebSocket 主监听地址 |
| `PCM_EXTERNAL_URL` | `server.externalUrl` | `http://localhost:5000` | 对外访问基地址（装机脚本与下载链） |
| `PCM_AGENT_BRAND_NAME` | `server.agentBrandName` | `PCManager` | 默认企业定制客户端软件名称（后台 `/system/branding` 实时修改优先级更高） |
| `PCM_GIN_MODE` | `server.ginMode` | `release` | Gin 模式：`release` / `debug` / `test` |
| `PCM_DATA_DIR` | `server.dataDir` | `./data` | 持久化数据目录 |
| `PCM_DB_DRIVER` | `database.driver` | `sqlite` | 数据库驱动：`sqlite` / `postgres` / `mysql` |
| `PCM_DB_DSN` | `database.dsn` | `./data/pcmanager.db` | 数据库连接串 |
| `PCM_DB_MAX_OPEN_CONNS` | `database.maxOpenConns` | `25` | 数据库最大连接数 |
| `PCM_DB_MAX_IDLE_CONNS` | `database.maxIdleConns` | `5` | 数据库最大空闲连接数 |
| `PCM_JWT_SECRET` | `auth.jwtSecret` | 自动生成持久化 | JWT 签名密钥（留空存 `data/.jwt_secret`） |
| `PCM_JWT_EXPIRE_HOURS` | `auth.tokenExpireHours` | `72` | JWT 有效时长（小时） |
| `PCM_WEBAUTHN_RPID` | `auth.rpId` | `localhost` | Passkey 域名 RP ID |
| `PCM_WEBAUTHN_ORIGIN` | `auth.rpOrigin` | `http://localhost:5000` | Passkey Origin URL |
| `PCM_WEBAUTHN_DISPLAY_NAME` | `auth.rpDisplayName` | `PCManager` | Passkey 站点显示名称 |
| `PCM_ENCRYPTION_KEY` | `security.encryptionKey` | 自动生成持久化 | AES-256-GCM 敏感字段主密钥（留空存 `data/.enc_key`） |
| `PCM_GITHUB_REPO` | `github.repo` | `PikachuCN/PCManager` | 自动拉取客户端 Release 的 GitHub 仓库 |
| `PCM_GITHUB_TOKEN` | `github.token` | `""` | 可选 GitHub PAT（私有仓库或提频限额） |
| `PCM_GITHUB_API_BASE` | `github.apiBase` | `https://api.github.com` | GitHub API 基地址 |
| `PCM_OTA_PUBLIC_KEY` | `ota.publicKey` | `""` | Base64 Ed25519 OTA 验签公钥 |
| `PCM_CRM_API_KEY` | `crm.apiKey` | `""` | `/api/crm/*` 鉴权密钥（空则返回 503） |
| `PCM_AI_BASE_URL` | `ai.baseUrl` | `""` | OpenAI 兼容接口地址（默认停用） |
| `PCM_AI_API_KEY` | `ai.apiKey` | `""` | OpenAI 兼容接口密钥（默认停用） |
| `PCM_AI_MODEL` | `ai.model` | `""` | 会话摘要模型名称（如 `deepseek-chat`） |

### 9.2 Windows 客户端编译参数与 `.client-build.local.json` 对照表

| 编译注入变量 (`-ldflags -X`) | `build-client.ps1` 参数 | 本地记忆键 | 说明 |
| :--- | :--- | :--- | :--- |
| `main.Version` | `-Version` | — | 客户端版本号（如 `v1.0.0`） |
| `main.Commit` | 自动取 Git HEAD | — | 构建短哈希 |
| `main.BuildTime` | 自动生成 UTC | — | 构建时间戳 |
| `main.DefaultServerURL` | `-ServerUrl` / `-ClearServerUrl` | `serverUrl` | 首次启动默认服务器地址（通用 OTA 包留空） |
| `main.DefaultEnrollmentToken` | `-EnrollmentToken` | `enrollmentToken` | 首次自动注册口令（通用 OTA 包留空） |
| `main.DefaultBrandName` | `-BrandName` / `-ClearBrandName` | `brandName` | 可选编译期固化默认客户端软件名称（通用包留空，默认随服务端实时下发同步） |
| `main.OtaPublicKey` | `-OtaPublicKey` | `otaPublicKey` | 内置 Ed25519 验签公钥（Base64） |

### 9.3 GitHub Actions 自动发版 Secrets 与 Variables 清单

| 类别 | 名称 | 必填 | 说明 |
| :--- | :--- | :--- | :--- |
| **Secret** | `OTA_SIGNING_PRIVATE_KEY` | 推荐 | 由 `generate-ota-keys.*` 生成的 64 字节 Ed25519 私钥 Base64，用于自动产出 `.sig` 签名 |
| **Variable** | `OTA_PUBLIC_KEY` | 推荐 | 对应的 32 字节 Ed25519 公钥 Base64（留空时流水线自动从私钥派生注入客户端） |
| **Variable** | `AGENT_SERVER_URL` | 否 | 留空即发通用 OTA 包；仅供私有定制仓库内置固定服务器地址时填写 |
| **Variable** | `AGENT_ENROLLMENT_TOKEN` | 否 | 同上，仅私有定制仓库内置默认注册口令时填写 |
| **Variable** | `AGENT_BRAND_NAME` | 否 | 可选固化默认客户端软件名称（留空则默认 `PCManager` 并由后台 `/system/branding` 动态下发） |

---

## 10. 常见问题与排障指南（FAQ）

| 问题现象 | 排查与解决方法 |
| :--- | :--- |
| **设备墙显示电脑在线但无桌面画面** | 办公电脑当前处于 Windows 锁屏/注销状态，或管理员尚未点击「一键抓拍全墙画面」；此为正常设计，设备墙会自动渲染高对比度数字基础信息屏 |
| **Nginx 反代后客户端每 60 秒断线重连** | 检查 Nginx `/api/v1/agent/tunnel` 是否遗漏 `proxy_read_timeout 3600s;` 或未关闭 `proxy_buffering off;` |
| **点击远程桌面提示 403 Forbidden** | 当前账号角色缺少 `device:remote:observe`（或切控制模式缺少 `device:remote:control`）权限，或目标电脑不在角色授权的 `DataScope` 分组内 |
| **客户端微信联系人首次提取耗时约 30~50 秒，后续秒级完成** | 首次提取需要只读扫描内存并解密 PBKDF2 256000 轮密钥；成功后密钥经 AES-256-GCM 托管至服务端，后续复核首页通过仅需 ~0.5 秒 |
| **如何彻底恢复忘记的本地 IT 运维工具箱密码** | 管理员可在 PCManager 后台向该电脑推送新口令策略，或在本机管理员权限下删除 `%ProgramData%\PCManager\agent.json` 中口令哈希字段重启客户端回退默认口令 |

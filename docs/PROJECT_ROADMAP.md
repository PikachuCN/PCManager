# PCManager 项目规划与里程碑路线图（Project Roadmap）

本文档记录 **PCManager（企业级电脑运维与数字资产管理平台）** 从 M1 到 M6 的演进阶段、核心交付物、验收门槛及 Git 中文里程碑提交节奏。

---

## 1. 里程碑总览

```mermaid
flowchart LR
    M1["M1 仓库基建与工程规范 ✅<br/>Docker / CI&Release / 脚本 / 协议文档"] --> M2["M2 Go 一体化服务端 ✅<br/>三库 / RBAC / Smux / 微信资产 / OTA / MCMS"]
    M2 --> M3["M3 Go+MyGo 纯GPU客户端 ✅<br/>双角色保活 / 精简UI+运维箱 / 远控 / 微信提取"]
    M2 --> M4["M4 Ant Design Pro V6 后台 ✅<br/>16:10 仿真PC设备墙 / 远控 / 微信中心 / RBAC"]
    M3 --> M5["M5 全栈融合验收与图文文档 ✅<br/>单二进制 / E2E 冒烟 / 12张实机截图 / 说明书"]
    M4 --> M5
    M5 --> M6["M6 集群演进与企业生态扩展<br/>多副本 / 交互终端 / 告警通道 / 深度资产分析"]
```

---

## 2. 分阶段里程碑详细规划

### M1：仓库基建、容器化交付、自动发版流水线与工程规范（✅ 已完成 · `d8edac9`）
- **交付范围**：
  - 仓库初始化（`main`）、`.gitignore`、`.gitattributes`、`AGENTS.md` 硬性工程红线；
  - 三阶段非 root `Dockerfile`（~30MB）与多数据库 Profile `docker-compose.yml`；
  - `.github/workflows/ci.yml`（Server Linux/Win + Client Win 零 WebView2 拦截 + Web 构建）与 `release.yml`（多平台服务端 + GHCR 多架构镜像 + Windows amd64/arm64 客户端 + Ed25519 签名 + `SHA256SUMS.txt`）；
  - `deploy/`（配置模板、Nginx HTTPS/WS 反代、Systemd 单元）、`scripts/`（全栈构建、客户端双轨打包、Ed25519 密钥生成）；
  - `docs/` 全套协议、部署、MCMS V5 集成契约、路线图、使用说明书初版与 `README.md`。
- **验收结果**：YAML、Bash 3.2/Git Bash、PowerShell 5.1 AST 语法校验与密钥生成冒烟全部通过。

### M2：Go 单二进制一体化服务端（✅ 已完成 · `b1bb81d`）
- **交付范围**：
  - `CGO_ENABLED=0` 静态编译 + `embed.FS` 内嵌前端骨架；
  - GORM v2 三数据库（SQLite WAL / PostgreSQL / MySQL）模型、迁移与在线热备；
  - JWT + WebAuthn Passkey + 29 项三级 RBAC 权限码 + 按设备分组 `DataScope` 行级隔离；
  - `PC-Tunnel`（Smux v2 over WS）会话中心、`SnapshotStore` 设备墙缩略图池、实时远程桌面 `0x02` 零拷贝桥接（`observe` 态硬拦截一切输入帧）；
  - 微信数字资产引擎（原始 `wxId` 去重、撞单重算、`AES-256-GCM` 密钥托管、按需媒体缓存 `.silk`、CRM 兼容接口与可选 AI 概览）；
  - GitHub Release Auto-OTA 同步（SHA256 + 公钥强制 Ed25519 验签、3 次失败自动熔断）、动态 PowerShell 一键装机脚本、MCMS V5 `FixedAsset` 对账引擎与 `/api/open/v1/*`。
- **验收结果**：`CGO_ENABLED=0 go vet ./...`、9 个核心包全量单测与 Linux/Windows 双平台交叉编译全绿。

### M3：Go + MyGo 纯 GPU 低内存 Windows 客户端（✅ 已完成 · `4632408`）
- **交付范围**：
  - 纯 Go `CGO_ENABLED=0` + `github.com/egoist/mygo v0.10.0` (`mygo/ui`)，零 WebView2、零 Emoji；
  - 单 `exe` 双角色强保活架构：`--service`（Windows SCM 系统服务 + 3 秒桌面托盘拉起守护）+ `--tray`（Win32 托盘 + Named Pipe IPC + 窗口关闭释放缓存）+ 未安装服务直接双击运行；
  - 双层原生 UI：Linear/Apple 极简状态主屏 + PBKDF2 口令解锁的「IT 运维工具箱」（自包含备份还原、桌面/文档/微信目录迁移、KMS 激活与 ANSI/GBK 解码、免提权 ICMP 网络测速折线图、服务器配置与日志）；
  - 多屏 GDI 抓拍、远程桌面推流与 `SendInput` 注入、仅键鼠控制态显示的 Win32 置顶点击穿透警示条；
  - 微信 3.x/4.x 只读定位、纯 Go SQLCipher-4 分页解密、缓存 Key 复用、64 位 `local_type` + zstd XML 聊天解析、XOR 图片与 SILK 语音按需提取；
  - 防失联原子 OTA（SHA256/Ed25519 校验、`.old.exe` 自动回滚、`--healthcheck` 自检）与新服 5 次连败自动回退原服务器。
- **验收结果**：`CGO_ENABLED=0 go vet ./...`、10 包 21 项单测全绿，产出 18.90 MB 单文件 `pcmanager-agent.exe` 并通过 `--healthcheck` 与零 WebView2/零 Emoji 审计。

### M4：Ant Design Pro V6 企业管理后台（✅ 已完成 · `fe09589`）
- **交付范围**：
  - 登录与首次启动智能引导卡片 + WebAuthn Passkey；
  - 运营总览大盘、**16:10 仿真 PC 平铺「设备墙」**（有图真实桌面 / 无图或锁屏优雅降级高对比度数字信息屏、深色机房大屏、一键抓拍全墙与轮询）；
  - 高密度设备台账、批量操作与新机 PowerShell 一键装机生成器；
  - 实时远程桌面工作台（默认只读观察 / 一键切换键鼠接管、多屏切换、快捷命令终端）；
  - 审计策略与截屏画廊、微信数字资产中心（受管号、去重客户、撞单筛选、按需聊天与 `silk-wasm` 语音播放、AI 概览）；
  - GitHub OTA 中心、MCMS V5 资产对接、OpenAPI 密钥管理、多用户/角色权限树与分组 `DataScope` 管理。
- **验收结果**：`npm run typecheck`（0 错误）与 `npm run build` 全绿，18 个页面全部路由与 29 项权限码和服务端 100% 对齐。

### M5：全栈单二进制融合验收与图文并茂产品文档（✅ 已完成）
- **交付范围**：
  - 执行 `.\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient` 19s 产出内嵌前端单二进制 `dist\pcmanager.exe`（23.25 MB）与 `dist\pcmanager-agent.exe`（18.90 MB）；
  - 实机启动服务端与客户端完成 **24/24 项全链路 E2E 冒烟验证**（引导登录、RBAC 跨组 403 拦截、Agent Enroll + Smux v2 隧道上线、实机 32.5 KB 设备墙抓拍与 0x02 实时远控推流、微信 3 号 3 VIP 撞单与 AES-GCM 托管复用、CRM/OpenAPI、Mock MCMS V5 8/8 资产对账、OTA 与 `install.ps1`、静默托盘零 WebView2 核验）；
  - 落盘全部 **12 张高清架构与实机界面配图** 至 `docs/images/`，完成图文并茂的 `README.md` 与 `docs/USER_MANUAL.md`。

### M5.5：客户端极致瘦身、PE 品牌图标、服务态引导与 `950×550` 宽屏配置看板优化（✅ 已完成）
- **交付范围**：
  - 100% 剔除 `client/go.mod` 中所有 SQLite / GORM / `modernc.org` 依赖，新增纯 Go 标准库 SQLite3 B-Tree 只读页解析器（`internal/wechat/btreereader.go`，支持 4096B 页与溢出页链），自身数据 100% 纯 JSON/文本存储；
  - 统一启用 `mygo v0.10.0` 纯 GPU 裁剪标签 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"`，实测 `pcmanager-agent.exe` 体积由 18.90 MB 直降至 **`13.92 MB`（`amd64`）** / **`12.56 MB`（`arm64`）**，CI 与 Release 流水线新增零 SQLite/GORM、PE `.rsrc` 节存在性与 `< 15 MB` 硬性拦截；
  - 内嵌 16~256 多尺寸高清品牌图标、高分屏 `PerMonitorV2` 清单与版本信息的双架构 PE `.rsrc` 资源（`rsrc_windows_{amd64,arm64}.syso`）；
  - 取消界面「便携模式」表述，统一为 **「未安装服务」** / **「服务守护中」** 徽章并提供 UAC **「一键安装后台服务」**；
  - 重构为 **`950×550` 宽屏双栏界面**，首屏呈现维修级整机核心硬件配置单、全盘分区容量明细与 **「一键复制配置单」**，同步更新新版实机 `client-lite-ui.png`、`hero-architecture.png`、`README.md`、`AGENTS.md` 与 `docs/USER_MANUAL.md`。

### M6：后续演进与企业生态扩展（v1.1+ 规划）
- 交互式 `0x04 SHELL_PTY` WebSocket 终端（基于 ConPTY）；
- 远程文件双向管理器（基于 `0x03 FILE_MEDIA_PULL`）；
- 企业微信 / 飞书 / 钉钉 / 邮件实时异常告警推送（离线、磁盘告警、撞单预警、OTA 熔断通知）；
- 微信 3.x 历史 `MicroMsg.db` 联系人统一提取与高并发集群多实例部署（Redis 会话路由）。

---

## 3. Git 中文里程碑提交节奏

| 里程碑 | 实际提交范围（显式精确暂存） | 状态与中文 Git 提交信息 |
| :--- | :--- | :--- |
| **M1** | 根目录治理文件、`.github/`、`deploy/`、`scripts/`、`docs/` | ✅ `d8edac9` — `构建(基建): 初始化PCManager仓库架构、容器编排、自动发版流水线与AGENTS工程规范` |
| **M2** | `server/` | ✅ `b1bb81d` — `新增(服务端): 实现Go一体化服务端、多库存储、RBAC权限、Smux隧道、微信资产与自动OTA引擎` |
| **M4** | `web/` | ✅ `fe09589` — `新增(前端): 实现Ant Design Pro V6管理后台、仿真PC设备墙、远程桌面工作台与微信数字资产中心` |
| **M3** | `client/` | ✅ `4632408` — `新增(客户端): 实现Go+MyGo纯GPU低内存客户端、双角色保活服务、本地运维工具箱与数字资产采集` |
| **M5** | `docs/images/`、`README.md`、`docs/USER_MANUAL.md`、`docs/PROJECT_ROADMAP.md` | ✅ 最终验收提交 — `文档(验收): 完成全栈单二进制融合联调验收并补齐图文README与全量使用配置说明书` |

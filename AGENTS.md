# PCManager — AI 与工程开发协作指南（AGENTS.md）

本文件是 **PCManager（企业级电脑运维与数字资产管理平台）** 仓库的统一工程规范、架构边界与技术红线基线。所有人类工程师与 AI 编码代理在开发、评审、测试或发布前均须严格遵循。

---

## 1. 交互语言与项目概览

- **全程中文协作**：所有解释、设计讨论、代码注释（除必要技术标识符外）、文档与 **Git 提交信息** 一律使用简体中文。
- **架构定位**：PCManager 采用 **Go 全栈重构**，提供「Go 单二进制一体化服务端（内嵌 Ant Design Pro V6 前端） + Go+MyGo 纯 GPU 原生 Windows 客户端（单 `exe` 双角色强保活）」，面向数十至数千台企业办公 PC 的可视化「仿真设备墙」巡检、远程运维管控、微信 3.x/4.x 只读数字资产管理、GitHub 全自动 OTA 与 MCMS V5 固定资产协同。

### 仓库模块与物理隔离边界

| 模块目录 | 技术栈 | 核心职责 | 归属边界 |
| :--- | :--- | :--- | :--- |
| `server/` | Go 1.24+、`Gin`、`GORM v2`、`xtaci/smux` v2、`glebarez/sqlite` | 单二进制一体化服务端（`embed.FS` 内嵌 `web/dist`）、三库存储、JWT+Passkey+RBAC+分组 `DataScope`、`PC-Tunnel` 网关、`SnapshotStore`、远控 WS 桥接、微信去重撞单与 AES-GCM 密钥库、CRM/OpenAPI、GitHub Auto-OTA、MCMS V5 同步 | 独立 `server/go.mod`，严禁引入桌面 UI 依赖或 CGO |
| `client/` | Go (`CGO_ENABLED=0`)、`github.com/egoist/mygo v0.10.0` (`mygo/ui`)、`golang.org/x/sys/windows`、`klauspost/compress/zstd`（**零 SQLite / 零 GORM**） | Windows 单 `exe` 双角色客户端（`--service` SCM 系统服务 + `--tray` 桌面托盘宿主 + Named Pipe IPC）、`950×550` 宽屏双栏硬件配置看板与口令保护 IT 运维工具箱、多屏抓拍与远控、纯 Go B-Tree 页解析微信 3.x/4.x 只读提取、防失联原子 OTA | 独立 `client/go.mod`，零 SQLite/GORM、零 WebView2、零 Emoji、严禁引入 CGO，带 `.rsrc` 品牌图标且启用纯 GPU 裁剪标签后体积 `< 15 MB` |
| `web/` | `@umijs/max` 4（Ant Design Pro V6）、React 18、TypeScript 5、`antd` 5、`@ant-design/pro-components`、`recharts` | 首次登录智能引导、运营大盘、16:10 仿真 PC 平铺「设备墙」、设备台账与新机一键装机、实时远程桌面与终端、审计策略与画廊、微信资产/撞单/语音播放、OTA 中心、MCMS/OpenAPI 与 RBAC 管理 | 静态构建输出固定至 `web/dist` 供 Go 嵌入 |
| `deploy/` | YAML / Nginx / Systemd | `config.example.yaml`、HTTPS + WebSocket 反代配置、Linux systemd 服务单元 | 生产模板，严禁写入任何真实密钥 |
| `scripts/` | PowerShell / Bash | 全栈构建（`build-all.*`）、客户端双轨快捷打包（`build-client.ps1`）、Ed25519 OTA 签名密钥生成（`generate-ota-keys.*`） | PowerShell 脚本含中文必须 UTF-8 with BOM 或纯兼容写法保障 PS 5.1 零乱码 |
| `docs/` | Markdown & PNG | 协议规范（`PROTOCOL.md`）、部署手册（`DEPLOYMENT.md`）、MCMS 集成契约（`MCMS_V5_INTEGRATION.md`）、路线图（`PROJECT_ROADMAP.md`）、使用配置说明书（`USER_MANUAL.md`）及配图（`images/`） | 与协议/配置代码同步演进 |
| `.github/` & 根目录 | Docker / Compose / GitHub Actions | `Dockerfile`、`docker-compose.yml`、`ci.yml`、`release.yml`、`.gitignore`、`.gitattributes`、`README.md`、`AGENTS.md` | 自动化 CI/CD 与仓库治理基线 |

---

## 2. 硬性工程规范与技术红线（Hard Engineering Rules）

### 2.1 Go 服务端规范（`server/`）

1. **零 CGO 静态编译与三数据库兼容**：
   - 全程强制 `CGO_ENABLED=0` 可编译；SQLite 仅使用纯 Go 驱动 `github.com/glebarez/sqlite`（自动开启 `WAL`、`busy_timeout=5000`、`synchronous=NORMAL`、`foreign_keys=ON`）。
   - 所有 GORM v2 模型与查询必须同时兼容 **SQLite / PostgreSQL / MySQL**（通过 `PCM_DB_DRIVER` 与 `PCM_DB_DSN` 切换），严禁使用单数据库专属 SQL 函数或专有列类型；扩展 JSON 字段统一声明为 `type:text`。
   - 前端静态资源通过 `server/webdist/embed.go`（`//go:embed all:dist`）内嵌，仓库保留极简占位 `server/webdist/dist/index.html` 保证 `server/` 脱离前端也能独立编译；所有非 `/api/` 路由执行 SPA `index.html` 回退。
2. **统一信封、RBAC 29 项权限码与分组 `DataScope` 行级隔离**：
   - 所有管理接口统一返回 `{ "code": 0, "message": "ok", "data": ... }`，分页结构统一 `{ "items": [], "total": 0, "page": 1, "pageSize": 20 }`。
   - 任何涉及设备、设备墙、远程桌面、命令、审计截屏、微信资产的读写操作，必须同时校验功能权限码（`RBAC`）与角色数据范围（`DataScope`: `all` / `custom_groups`），严禁越权跨部门分组访问。
   - Agent 首次注册以 `EnrollmentToken` 换取一机一密 `DeviceSecret`，数据库仅持久化 `SHA-256` 哈希（`DeviceSecretHash`），绝不明文落盘。
3. **唯一配置真相源与构建注入**：
   - `server/internal/config/config.go` 是配置结构与 `PCM_*` 环境变量的唯一真相源；新增配置须同步更新 `deploy/config.example.yaml`、`docker-compose.yml` 与 `docs/USER_MANUAL.md`。
   - 版本元信息通过 `-ldflags` 注入 `main` 包变量：`-X main.Version=... -X main.Commit=... -X main.BuildTime=...`。

### 2.2 Windows PC 客户端硬性红线（`client/`）

1. **纯 Go + MyGo 纯 GPU 绘制，绝对禁止 WebView2 与 SQLite/GORM**：
   - 客户端 GUI 必须基于 `github.com/egoist/mygo v0.10.0` 的 `mygo/ui` 原生 GPU 绘制，**严禁引入或启动 WebView2 / Electron / Chromium**（CI 流水线自动拦截）。
   - **100% 零 SQLite / 零 GORM 依赖红线**：客户端自身配置、缓存与日志一律使用纯 JSON 与纯文本文件（`agent.json`、`wx-negcache.json`、`logs/agent.log`），**严禁在 `client/go.mod` 引入任何 `sqlite`、`gorm` 或 `modernc.org` 依赖**（CI 流水线自动拦截）；微信 `.db` 只读提取由零依赖纯 Go 标准库 SQLite3 B-Tree 页解析器（`internal/wechat/btreereader.go`，支持 4096B 页与溢出页链）完成。
   - 保持 `CGO_ENABLED=0` 静态编译为单一无依赖可执行文件 `pcmanager-agent.exe`，构建统一启用纯 GPU 裁剪标签 `-tags "mygo_nowebview,mygo_noinspector,mygo_nodownload"`（将 `mygo/internal/webview2` 移出依赖图），必须内嵌多尺寸高清品牌图标与 `PerMonitorV2` Manifest / 版本信息的 PE `.rsrc` 资源节（`rsrc_windows_{amd64,arm64}.syso`），且编译体积严格控制在 **`< 15 MB`**（实测 `amd64` ~13.9 MB、`arm64` ~12.6 MB），目标机免装 `.NET` / `VC++` / `WebView2`。
   - 后台常驻内存预算：系统服务 `--service` ~7 MB、桌面托盘 `--tray` 常驻 ~10~14 MB（不创建 GPU 窗口）；用户关闭主窗口时必须立即销毁窗口句柄并调用 `ClearDetachedCache()` + `runtime.GC()` 释放缓存。
2. **零廉价 Emoji、`950×550` 宽屏双栏配置看板与直观服务态规范**：
   - 客户端所有窗口文案、标题、状态徽章、按钮与托盘菜单 **严禁使用任何 Emoji 表情字符**，统一采用 Linear/Apple 克制几何矢量图标与深浅双色主题。
   - 默认窗口尺寸为 **`950 × 550`**（最小 `860 × 500`，`StateKey = "pcmanager-main-950x550"`），采用「左侧 190px 导航栏 + 右侧 760px 双列宽屏内容区」：首屏「本机概览与配置」完整展示 CPU、主板/整机型号与 SN、显卡 GPU、内存、全盘分区（C/D/E...）明细、系统版本、开机运行时长、网卡 MAC/IP 与「一键复制配置单」。
   - 界面与托盘菜单禁止出现易误解的“便携模式”表述，统一使用直观状态徽章 **「未安装服务」**（琥珀色）与 **「服务守护中」**（翠绿色）（仅保留 `--portable` 命令行兼容标志）；未安装服务时左侧底部醒目提供 **「一键安装后台服务」**（未提权时通过 Win32 `ShellExecuteW("runas")` 提权完成安装并继承当前服务器配置）。
3. **单 `exe` 双角色强保活架构**：
   - `--service`：Windows SCM 系统服务 `PCManagerService`（Session 0），开机未登录即上线，维护 `PC-Tunnel` Smux v2 长连接、心跳、系统命令、免 UAC 静默 OTA；通过 `WTSGetActiveConsoleSessionId` + `WTSQueryUserToken` + `CreateProcessAsUser` 守护桌面托盘，确保被误杀后 3 秒内自动拉起。
   - `--tray`：用户桌面会话进程（Win32 单实例互斥 + 任务栏图标），经命名管道 `\\.\pipe\PCManagerAgentIPC`（ACL 严格限定仅 `SYSTEM`/`Administrators` 与当前桌面用户访问）响应按需抓拍、实时远控、键鼠注入、警示条与微信只读采集。
   - 无参数未安装直接双击运行：进入未安装服务单进程态（首屏配置看板与左侧 5 项 IT 运维工具免口令直开，并可随时一键安装为后台保活服务）；已安装系统服务态下点击左侧 IT 运维工具须校验本地 PBKDF2-SHA256 口令。
4. **防失联 OTA 与服务器回退红线**：
   - 升级空地址通用包（如 GitHub Release）必须 100% 保留本地 `%ProgramData%\PCManager\agent.json` 已绑定的服务器地址与 `DeviceSecret`。
   - 原子升级必须校验 `SHA-256`（配置公钥时强制校验 Ed25519 `.sig` 签名）→ 备份当前程序为 `.old.exe` → 原子替换 → 子进程 `--healthcheck` 自检 → 失败自动回滚恢复 `.old.exe` 并上报 `ota_status`；单版本连续失败 3 次服务端自动熔断切入 `manual` 通道。
   - 远程改绑新服务器地址若连续 5 次握手不可达，客户端必须自动回退至上一次已验证连通的服务器地址与密钥。
5. **远程协助透明合规红线**：
   - 设备墙单帧抓拍与「只读观察模式」静默推流不打扰员工；进入「键鼠控制模式」时必须在被控端桌面顶部立即弹出 Win32 置顶点击穿透红色提示条（`WS_EX_TOPMOST | WS_EX_TRANSPARENT | WS_EX_LAYERED | WS_EX_TOOLWINDOW`）：*「IT 运维管理员正在远程协助本机」*，断开立即销毁。
6. **备份、编码与运维引擎红线**：
   - 备份坚持完整复制、自包含、不依赖硬链接去重（保证 exFAT U 盘完整还原），移动/迁移务必先复制校验再删源，还原默认跳过已存在文件；调用 `slmgr`/`cscript`/`cmd` 必须按系统 ANSI/GBK 代码页解码输出防止中文乱码。

### 2.3 微信数字资产只读与安全保护红线

1. **全程只读，绝不注入、绝不篡改**：
   - 微信 3.x (`WeChat.exe` / `WeChat Files`) 与 4.x (`Weixin.exe` / `xwechat_files`) 统一由 `WeChatLocator` 识别，大目录体积计算必须异步按需执行。
   - 内存取 Key 仅使用只读 `ReadProcessMemory`；SQLCipher-4 解密仅只读访问副本/文件句柄，**严禁注入 DLL 或修改微信原始数据库**。
   - 优先向服务端拉取缓存 `WxDbKey` 首页校验复用（~0.5s 免扫内存），校验失败才回退扫描并重新上报。
2. **去重主键与 64 位消息类型**：
   - 始终以微信原始 ID（`wxId` / 4.x `contact.username`，含非 `wxid_` 的早期自定义原始号）作为全公司唯一去重与撞单计算主键，绝不用可漂移的微信号/昵称/手机号去重；管理字段（`Level`/`ManageRemark`/`ManageTags`）绝不被自动同步覆盖。
   - 微信 4.x `message_N.db` 的 `local_type` 为 64 位组合值，必须使用 `int64` 拆解 `base = type & 0xFFFFFFFF`、`sub = type >> 32`，非文本内容须经 `zstd` 解压 XML。
3. **敏感密钥加密与按需合规**：
   - 所有落库的 `WxDbKey`、`MCMS SecretKey` 等敏感凭据统一经 `AES-256-GCM`（`enc:v1:base64(nonce|tag|cipher)`）加密存储，密钥由独立配置 `PCM_ENCRYPTION_KEY`（回退自动生成 `data/.enc_key`）派生。
   - 微信媒体（单字节 XOR 图片 / `media_0.db` SILK 语音）仅按需提取并写入临时缓存 `data/mediacache`（默认 7 天自动清理），不批量全量入库；第三方 AI 会话概览默认关闭。

### 2.4 Web 管理后台规范（`web/`）

- 技术栈固定为 `@umijs/max` 4 + React 18 + TypeScript 5 + `antd` 5 + `@ant-design/pro-components`，界面语言统一简体中文（`zh-CN`），产物固定输出至 `web/dist`。
- 所有 `ProTable` 列表默认按创建时间 / ID 倒序；编辑弹窗（`ModalForm`/`DrawerForm`）必须配置 `destroyOnClose` 并在打开前调用详情接口回填最新数据；表单字段 `>= 6` 使用 `grid={true}` 两列栅格布局。
- 高危操作（永久删除设备、清理敏感数据、重置密钥等）必须要求显式二次输入确认（如输入 `DELETE`）。
- 菜单与按钮权限统一经 `src/access.ts` 严格对齐后端 29 项权限码；离开实时远程桌面页时必须可靠关闭 WebSocket 以立即终止客户端推流。

### 2.5 跨仓库集成边界（MCMS V5）

- 在本仓库开发与调试时，**严禁跨目录修改外部 `J:\Vibe Coding\MCMSV5`、`J:\Vibe Coding\PhoneManager`、`J:\Vibe Coding\PCAssistant` 或 `J:\Vibe Coding\ClashTest` 的任何源码**。
- MCMS V5 固定资产（`FixedAsset`，`ExternalSystem = "pc-mgmt"`）的完整对账规则与 MCMS 侧开启 `/api/open/fixed-asset` 的标准三步 C# 代码契约集中维护于 [`docs/MCMS_V5_INTEGRATION.md`](docs/MCMS_V5_INTEGRATION.md)。

---

## 3. 标准构建、测试与验证命令

### Go 服务端
```powershell
cd server
$env:CGO_ENABLED = "0"
go vet ./...
go test -v -count=1 ./...
# Linux 或启用 gcc 环境建议运行竞态检测：go test -v -race -count=1 ./...
go build -trimpath -o ..\dist\pcmanager.exe .\cmd\pcmanager
```

### Go + MyGo Windows 客户端
```powershell
cd client
$env:CGO_ENABLED = "0"
go vet ./...
go test -v -count=1 ./...
go build -trimpath -tags "mygo_nowebview,mygo_noinspector,mygo_nodownload" -ldflags="-s -w -H=windowsgui" -o ..\dist\pcmanager-agent.exe .\cmd\pcmanager-agent

# 快捷双轨打包（记忆服务器地址/口令 或 -ClearServerUrl 构建通用 OTA 空地址包）
.\scripts\build-client.ps1
.\scripts\build-client.ps1 -ServerUrl "http://127.0.0.1:5000" -EnrollmentToken "PCM-DEFAULT-ENROLL-2026"
.\scripts\build-client.ps1 -NonInteractive -ClearServerUrl
```

### Web 管理后台
```powershell
cd web
npm install
npm run typecheck
npm run build
```

### 全栈一体化单二进制构建与 Ed25519 OTA 密钥生成
```powershell
# Windows 全栈构建（前端 -> 嵌入服务端单二进制，可选附带编译客户端）
.\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient

# Linux / macOS 构建服务端单二进制
./scripts/build-all.sh --version v1.0.0

# 生成 Ed25519 OTA 升级签名公私钥
.\scripts\generate-ota-keys.ps1   # Linux/macOS: ./scripts/generate-ota-keys.sh
```

---

## 4. 强制全程中文 Git 提交规范

1. **全程中文提交（零例外）**：
   - 每次 Git 提交的类型前缀、范围、标题与正文**必须 100% 使用中文**，严禁 `feat:`、`fix:`、`docs:`、`chore:` 等英文前缀。
   - 统一格式：`<中文类型>(<中文范围>): <中文描述>` 或 `<中文类型>: <中文描述>`。
   - 允许的中文类型：`新增`、`修复`、`优化`、`重构`、`文档`、`测试`、`样式`、`构建`、`维护`、`回滚`。
   - Windows PowerShell 下必须通过 **UTF-8 无 BOM 临时文件 + `git commit -F`** 提交，杜绝控制台代码页乱码。
   - 示例：
     - `构建(基建): 初始化PCManager仓库架构、容器编排、自动发版流水线与AGENTS工程规范`
     - `新增(服务端): 实现Go一体化服务端、多库存储、RBAC权限、Smux隧道、微信资产与自动OTA引擎`
     - `新增(客户端): 实现Go+MyGo纯GPU低内存客户端、双角色保活服务、本地运维工具箱与数字资产采集`
     - `新增(前端): 实现Ant Design Pro V6管理后台、仿真PC设备墙、远程桌面工作台与微信数字资产中心`
2. **精确暂存与敏感文件零泄露**：
   - 按里程碑或模块提交时，**严禁使用 `git add -A` 或 `git add .`**，必须使用显式路径精确暂存已验收模块。
   - 严禁提交 `.env`、`config.yaml`、`*.db`、`*.key`、`*.pem`、`.client-build.local.json`、`data/`、`dist/`、`web/dist/`、`node_modules/` 等文件。

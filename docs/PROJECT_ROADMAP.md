# PCManager 项目规划与里程碑路线图（Project Roadmap）

本文档记录 **PCManager（企业级电脑运维与数字资产管理平台）** 从 M1 到 M6 的演进阶段、核心交付物、验收门槛及 Git 中文里程碑提交节奏。

---

## 1. 里程碑总览

```mermaid
flowchart LR
    M1["M1 仓库基建与工程规范<br/>Docker / CI&Release / 脚本 / 协议文档"] --> M2["M2 Go 一体化服务端<br/>三库 / RBAC / Smux / 微信资产 / OTA / MCMS"]
    M2 --> M3["M3 Go+MyGo 纯GPU客户端<br/>双角色保活 / 精简UI+运维箱 / 远控 / 微信提取"]
    M2 --> M4["M4 Ant Design Pro V6 后台<br/>16:10 仿真PC设备墙 / 远控 / 微信中心 / RBAC"]
    M3 --> M5["M5 全栈融合验收与图文文档<br/>单二进制 / E2E 冒烟 / 实机截图 / 全量说明书"]
    M4 --> M5
    M5 --> M6["M6 集群演进与企业生态扩展<br/>多副本 / 交互终端 / 告警通道 / 深度资产分析"]
```

---

## 2. 分阶段里程碑详细规划

### M1：仓库基建、容器化交付、自动发版流水线与工程规范
- **交付范围**：
  - 仓库初始化（`main`）、`.gitignore`、`.gitattributes`、`AGENTS.md` 硬性工程红线；
  - 三阶段非 root `Dockerfile`（~30MB）与多数据库 Profile `docker-compose.yml`；
  - `.github/workflows/ci.yml`（Server Linux/Win + Client Win 零 WebView2 拦截 + Web 构建）与 `release.yml`（多平台服务端 + GHCR 多架构镜像 + Windows amd64/arm64 客户端 + Ed25519 签名 + `SHA256SUMS.txt`）；
  - `deploy/`（配置模板、Nginx HTTPS/WS 反代、Systemd 单元）、`scripts/`（全栈构建、客户端双轨打包、Ed25519 密钥生成）；
  - `docs/` 全套协议、部署、MCMS V5 集成契约、路线图、使用说明书初版与 `README.md` 初版。
- **验收门槛**：YAML、Shell、PowerShell 5.1 语法校验全通，敏感文件防护规则完整，跨端协议与 API 契约清晰无歧义。

### M2：Go 单二进制一体化服务端（`server/`）
- **交付范围**：
  - `CGO_ENABLED=0` 静态编译 + `embed.FS` 内嵌前端骨架；
  - GORM v2 三数据库（SQLite WAL / PostgreSQL / MySQL）模型与迁移；
  - JWT + WebAuthn Passkey + 29 项三级 RBAC 权限码 + 按设备分组 `DataScope` 行级隔离；
  - `PC-Tunnel`（Smux v2 over WS）会话中心、`SnapshotStore` 设备墙缩略图池、实时远程桌面 `0x02` 零拷贝桥接；
  - 微信数字资产引擎（原始 `wxId` 去重、撞单重算、`AES-256-GCM` 密钥托管、按需媒体缓存 `.silk`、CRM 兼容接口与可选 AI 概览）；
  - GitHub Release Auto-OTA 同步（SHA256 + Ed25519 校验、3 次失败自动熔断）、动态 PowerShell 一键装机脚本、MCMS V5 `FixedAsset` 对账引擎与 `/api/open/v1/*`。
- **验收门槛**：`CGO_ENABLED=0 go vet ./...` 与 `go test -v -race -count=1 ./...` 全部通过。

### M3：Go + MyGo 纯 GPU 低内存 Windows 客户端（`client/`）
- **交付范围**：
  - 纯 Go `CGO_ENABLED=0` + `github.com/egoist/mygo v0.10.0` (`mygo/ui`)，零 WebView2、零 Emoji；
  - 单 `exe` 双角色强保活架构：`--service`（Windows SCM 系统服务 + 3 秒桌面托盘拉起守护）+ `--tray`（Win32 托盘 + Named Pipe IPC + 窗口关闭释放缓存）+ 未安装双击便携态；
  - 双层原生 UI：Linear/Apple 极简状态主屏 + PBKDF2 口令解锁的「IT 运维工具箱」（自包含备份还原、桌面/文档/微信目录迁移、KMS 激活与 ANSI/GBK 解码、免提权 ICMP 网络测速折线图、服务器配置与日志）；
  - 多屏 GDI 抓拍、远程桌面推流与 `SendInput` 注入、仅键鼠控制态显示的 Win32 置顶点击穿透警示条；
  - 微信 3.x/4.x 只读定位、纯 Go SQLCipher-4 分页解密、缓存 Key 复用、64 位 `local_type` + zstd XML 聊天解析、XOR 图片与 SILK 语音按需提取；
  - 防失联原子 OTA（SHA256/Ed25519 校验、`.old.exe` 自动回滚、`--healthcheck` 自检）与新服 5 次连败自动回退原服务器。
- **验收门槛**：`CGO_ENABLED=0 go vet ./...`、`go test -v -count=1 ./...` 全绿，成功编译 `pcmanager-agent.exe`。

### M4：Ant Design Pro V6 企业管理后台（`web/`）
- **交付范围**：
  - 登录与首次启动智能引导卡片 + WebAuthn Passkey；
  - 运营总览大盘、**16:10 仿真 PC 平铺「设备墙」**（有图真实桌面 / 无图或锁屏优雅降级高对比度数字信息屏、深色机房大屏、一键抓拍全墙与轮询）；
  - 高密度设备台账、批量操作与新机 PowerShell 一键装机生成器；
  - 实时远程桌面工作台（默认只读观察 / 一键切换键鼠接管、多屏切换、快捷命令终端）；
  - 审计策略与截屏画廊、微信数字资产中心（受管号、去重客户、撞单筛选、按需聊天与 `silk-wasm` 语音播放、AI 概览）；
  - GitHub OTA 中心、MCMS V5 资产对接、OpenAPI 密钥管理、多用户/角色权限树与分组 `DataScope` 管理。
- **验收门槛**：`npm run typecheck` 与 `npm run build` 零错误产出 `web/dist`，所有路由/接口/权限码与服务端 100% 匹配。

### M5：全栈单二进制融合验收与图文并茂产品文档
- **交付范围**：
  - 执行 `.\scripts\build-all.ps1 -Version "v1.0.0" -IncludeClient` 产出内嵌前端单二进制 `dist\pcmanager.exe` 与 `dist\pcmanager-agent.exe`；
  - 启动真实服务端与客户端完成端到端冒烟验证（引导登录、RBAC 跨组 403 拦截、Agent Enroll + Smux 隧道上线、真实硬件指标与设备墙抓拍、微信撞单与 CRM/OpenAPI 校验、客户端工作集内存采样）；
  - 截取全套高清实机界面图与架构总览图写入 `docs/images/`，完善图文并茂的 `README.md` 与 `docs/USER_MANUAL.md`。
- **验收门槛**：全栈单测 + 实机 E2E 冒烟全绿，所有文档内嵌配图路径真实有效。

### M6：后续演进与企业生态扩展（v1.1+ 规划）
- 交互式 `0x04 SHELL_PTY` WebSocket 终端（基于 ConPTY）；
- 远程文件双向管理器（基于 `0x03 FILE_MEDIA_PULL`）；
- 企业微信 / 飞书 / 钉钉 / 邮件实时异常告警推送（离线、磁盘告警、撞单预警、OTA 熔断通知）；
- 微信 3.x 历史 `MicroMsg.db` 联系人统一提取与高并发集群多实例部署（Redis 会话路由）。

---

## 3. Git 中文里程碑提交节奏

| 里程碑 | 预定提交范围（显式精确暂存） | 预定中文 Git 提交信息 |
| :--- | :--- | :--- |
| **M1** | 根目录治理文件、`.github/`、`deploy/`、`scripts/`、`docs/` | `构建(基建): 初始化PCManager仓库架构、容器编排、自动发版流水线与AGENTS工程规范` |
| **M2** | `server/` | `新增(服务端): 实现Go一体化服务端、多库存储、RBAC权限、Smux隧道、微信资产与自动OTA引擎` |
| **M3** | `client/` | `新增(客户端): 实现Go+MyGo纯GPU低内存客户端、双角色保活服务、本地运维工具箱与数字资产采集` |
| **M4** | `web/` | `新增(前端): 实现Ant Design Pro V6管理后台、仿真PC设备墙、远程桌面工作台与微信数字资产中心` |
| **M5** | `docs/images/`、`README.md`、`docs/USER_MANUAL.md` 及融合修正 | `文档(验收): 完成全栈单二进制融合联调验收并补齐图文README与全量使用配置说明书` |

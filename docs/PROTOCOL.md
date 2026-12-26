# PCManager 通信协议、IPC 契约与全量 API 规范（PC-Tunnel v2）

本文档锁定 **PCManager** 服务端（`server/`）、Windows 客户端（`client/`）与 Web 管理后台（`web/`）之间的全部网络协议、字节级帧格式、Named Pipe 本地进程间通信（IPC）契约、OTA 签名校验回滚机制及统一 REST/WebSocket API 清单。跨模块开发必须严格遵守本规范。

---

## 1. 总体通信拓扑

```mermaid
flowchart LR
    WEB["Ant Design Pro V6 浏览器"]
    SRV["PCManager Go Server (:5000)"]
    SVC["pcmanager-agent --service<br/>(Session 0 系统服务)"]
    TRAY["pcmanager-agent --tray<br/>(用户桌面会话)"]

    WEB <-->|"HTTPS REST /api/v1/*<br/>WS /api/v1/devices/:id/desktop/ws"| SRV
    SVC <==>|"WSS /api/v1/agent/tunnel<br/>(Smux v2 多路复用)"| SRV
    SVC <-->|"Named Pipe<br/>\\\\.\\pipe\\PCManagerAgentIPC"| TRAY
```

---

## 2. 统一 HTTP 响应信封与 RBAC 权限码

### 2.1 统一 JSON 响应格式

所有 `/api/v1/*` 与 `/api/open/v1/*` 接口（文件流下载及 WebSocket 除外）统一返回以下信封结构：

```json
{
  "code": 0,
  "message": "ok",
  "data": {}
}
```

分页列表 `data` 字段统一约定：

```json
{
  "items": [],
  "total": 128,
  "page": 1,
  "pageSize": 20
}
```

错误响应：`code` 为非零业务或 HTTP 语义码（如 `400` 参数错误、`401` 未认证、`403` 权限或分组范围不足、`404` 资源不存在、`409` 冲突、`500` 内部错误），`message` 为简体中文错误描述。

### 2.2 三级 RBAC 29 项权限码与分组 `DataScope`

| 模块 | 权限码列表 |
| :--- | :--- |
| **大盘** | `dashboard:view` |
| **电脑设备与设备墙** | `device:list`, `device:detail`, `device:edit`, `device:delete`, `device:command`, `device:wall:view`, `device:wall:capture`, `device:remote:observe`, `device:remote:control` |
| **分组与入库** | `group:manage`, `enrollment:manage` |
| **审计策略与截屏** | `audit:policy:manage`, `audit:shot:view` |
| **微信数字资产** | `wechat:account:view`, `wechat:account:manage`, `wechat:contact:view`, `wechat:contact:manage`, `wechat:chat:view`, `wechat:key:view`, `wechat:ai:use` |
| **OTA 版本中心** | `ota:release:manage`, `ota:push:execute` |
| **资产与开放平台** | `integration:mcms:manage`, `integration:openapi:manage` |
| **系统与权限治理** | `system:user:manage`, `system:role:manage`, `system:audit:view`, `system:backup:manage` |

预设角色与数据范围（`DataScope`: `all` | `custom_groups`）：
- `super_admin`：全量 29 项权限，`DataScope = all`；
- `it_ops`：设备/设备墙/远控观察与控制/分组/入库/审计策略/OTA/MCMS 权限，**不含** `wechat:chat:view`、`wechat:key:view`、`system:user:manage`、`system:role:manage`；
- `sales_auditor`：大盘与微信受管号/客户撞单/聊天查看权限，支持按部门分组配置 `custom_groups`；
- `viewer`：仅 `dashboard:view`、`device:list`、`device:detail`、`device:wall:view` 只读巡检权限。

---

## 3. 设备一机一密注册与 `PC-Tunnel` 反向隧道

### 3.1 稳定硬件指纹与注册（`POST /api/v1/agent/enroll`）

客户端通过组合 `SMBIOS UUID + 主板序列号 + CPUID + 系统盘序列号` 计算小写十六进制 `SHA-256` 作为稳定 `hardwareUuid`（跨改计算机名/重装系统保持一致）。首次接入携带 `EnrollmentToken` 发起幂等注册：

**请求体**：
```json
{
  "enrollmentToken": "PCM-DEFAULT-ENROLL-2026",
  "hardwareUuid": "a1b2c3d4...64hex",
  "hostname": "FIN-PC-018",
  "osVersion": "Windows 11 Pro 24H2 (26100)",
  "arch": "amd64",
  "clientVersion": "v1.0.0",
  "serialNumber": "PF4X9K2M",
  "brand": "Lenovo",
  "model": "ThinkPad X1 Carbon Gen 12",
  "cpuModel": "Intel Core Ultra 7 155U",
  "memoryGb": 32,
  "diskSummary": "C: 210GB/512GB",
  "lanIp": "192.168.10.58",
  "macAddress": "AA:BB:CC:DD:EE:FF"
}
```

**响应体（`data`）**：
```json
{
  "deviceId": "dev_01JXYZ...",
  "deviceSecret": "64字节高熵随机令牌",
  "groupId": 1,
  "agentBrandName": "PCManager",
  "serverTime": "2026-12-26T12:00:00Z"
}
```

> 服务端仅持久化 `SHA-256(deviceSecret)`（字段 `device_secret_hash`）；客户端持久化至 `%ProgramData%\PCManager\agent.json`。

### 3.2 `PC-Tunnel` 传输层握手（`GET /api/v1/agent/tunnel`）

1. 客户端发起 WebSocket 升级请求，携带以下 HTTP 请求头：
   - `X-Device-ID`: 已签发的 `deviceId`
   - `X-Device-Secret`: 一机一密 `deviceSecret`
   - `X-Client-Version`: 当前版本号（如 `v1.0.0`）
2. 服务端校验 `SHA-256(X-Device-Secret) == device_secret_hash` 且设备未被禁用后完成 HTTP 101 升级。
3. WebSocket 连接直接封装为 `net.Conn`，两端在其上运行 **`xtaci/smux` v2** 会话：
   - 客户端作为 Smux `Client`，服务端作为 Smux `Server`；
   - 默认参数：`Version = 2`、`KeepAliveInterval = 25s`、`KeepAliveTimeout = 75s`、`MaxFrameSize = 32768`、`MaxReceiveBuffer = 4 MiB`、`MaxStreamBuffer = 1 MiB`；
   - 断网重连采用指数退避（1s → 2s → 4s → ... → 上限 30s + 随机抖动）。

---

## 4. Smux v2 流类型分发与二进制帧规范

每条新建 Smux Stream 写入的**第 1 个字节**为流类型标识（Stream Type Byte）：

| 流类型字节 | 名称 | 打开方向 | 生命周期与用途 |
| :--- | :--- | :--- | :--- |
| `0x01` | `CONTROL_RPC` | Agent → Server | 常驻单条双向控制与遥测信令流 |
| `0x02` | `DESKTOP_STREAM` | Server → Agent | 按需开启的实时远程桌面帧与键鼠输入流，管理员关闭页面立即 `Close()` |
| `0x03` | `FILE_MEDIA_PULL` | Server → Agent | 预留：按需大文件 / 微信媒体 / 诊断日志流式拉取 |
| `0x04` | `SHELL_PTY` | Server → Agent | 预留：交互式远程 PowerShell/CMD 终端流 |

### 4.1 `0x01 CONTROL_RPC` 长度前缀 JSON 帧

紧随首字节 `0x01` 后，双向交替发送长度为前缀的 UTF-8 JSON 帧：

```text
+-----------------------+------------------------------------------+
| Length (4B uint32 BE) | Payload (UTF-8 JSON, max 16 MiB)         |
+-----------------------+------------------------------------------+
```

**RPC 消息体结构**：
```json
{
  "id": "rpc_1735214400_0001",
  "type": "req",
  "action": "capture_snapshot",
  "payload": { "width": 960, "quality": 65 },
  "ok": true,
  "error": ""
}
```

- `type` 取值：`"req"`（请求，需回同 `id` 的 `"resp"`）、`"resp"`（响应）、`"event"`（单向上报事件，无需响应）。
- **核心 `action` 清单**：

| `action` | 方向 | `type` | 说明 |
| :--- | :--- | :--- | :--- |
| `heartbeat` | Agent → Server | `event` | 周期上报 CPU/内存/C 盘占用、活跃登录用户、前台窗口摘要、内网/公网 IP、KMS 状态、托盘在线状态与受管微信号数；服务端 ACK 响应同时附带最新 `agentBrandName` 用于离线重连兜底同步 |
| `update_branding` | Server → Agent | `event` | 管理员在后台修改企业定制客户端软件名称后实时广播下发（payload `{ "agentBrandName": "..." }`）；客户端持久化至本地配置并经 Named Pipe IPC 1 秒内热刷新窗口标题栏、托盘提示与菜单，**不改变** SCM 服务名 `PCManagerService` 与命名管道路径 |
| `capture_snapshot` | Server → Agent | `req`/`resp` | 设备墙按需抓拍单帧缩略图（默认 16:10，~25KB JPEG Base64 + 宽高 + 时间戳），锁屏无画面返回 `locked: true` |
| `exec_command` | Server → Agent | `req`/`resp` | 下发远程 PowerShell/CMD/内置运维指令（支持超时与输出截断限制） |
| `net_diagnose` | Server → Agent | `req`/`resp` | 远程一键网络体检与测速（请求 `{ runLinkCheck, runSpeedTest, speedMode: "server"|"internet", tcpProbeTarget }`，返回 `NetDiagnoseReport`：本机网卡/网关/DNS/百兆降速识别、L1~L4 四层逐跳定界、TCP 端口探测与双模流式测速结果） |
| `command_result` | Agent → Server | `event` | 异步上报长耗时命令执行退出码与标准输出/错误 |
| `push_policy` | Server → Agent | `req`/`resp` | 推送设备分组审计策略（定时截屏周期、敏感前台窗口标题关键词、强制远控提示条策略） |
| `audit_shot` | Agent → Server | `event` | 上报策略触发的审计截屏（JPEG Base64、触发原因、前台窗口标题） |
| `ota_upgrade` | Server → Agent | `req`/`resp` | 下发客户端升级任务（`version`, `downloadUrl`, `sha256`, `signature`, `force`） |
| `ota_status` | Agent → Server | `event` | 上报升级进度状态（`downloading`, `verifying`, `applying`, `success`, `rolled_back`, `failed`） |
| `set_control_banner` | Server → Agent | `req`/`resp` | 控制被控端桌面顶部红色置顶点击穿透警示条显隐与文案 |
| `update_server_config` | Server → Agent | `req`/`resp` | 远程切换服务端地址（触发客户端 5 次连败自动回退保护状态机） |
| `wx_db_key_report` | Agent → Server | `event` | 上报本机微信 4.x 数据库解密密钥（服务端以 AES-256-GCM 加密托管） |
| `wx_sync_contacts` | Server → Agent | `req`/`resp` | 触发本机只读提取微信受管号与真人好友列表并上报 |
| `wx_sync_messages` | Server → Agent | `req`/`resp` | 按指定 `wxId` 触发增量提取聊天记录及按需图片/SILK 语音 |
| `wx_ui_roster` | Agent → Server | `event` | 上报 Channel 1 被动 UIA 名录 |
| `wx_activity` | Agent → Server | `event` | 上报微信当前会话活动时间线 |

### 4.2 `0x02 DESKTOP_STREAM` 实时远程桌面流与浏览器 WS 桥接

管理员打开前端远程桌面页，连接 `WS /api/v1/devices/:id/desktop/ws?mode=observe|control`：
- 服务端首先验证 JWT 及权限码（`observe` 需 `device:remote:observe`，`control` 需 `device:remote:control`）及设备分组 `DataScope`；
- 鉴权通过后向目标 Agent 打开一条首字节为 `0x02` 的 Smux 流；
- 若模式为 `control`（或全局策略强制提示），客户端立即在桌面会话弹出 Win32 置顶点击穿透警示条（`WS_EX_TOPMOST | WS_EX_TRANSPARENT | WS_EX_LAYERED | WS_EX_TOOLWINDOW`）：*「IT 运维管理员正在远程协助本机」*；
- 管理员切换回 `observe` 或断开 WS 时，服务端立即 `Close()` Smux 流，客户端瞬间停止 GDI 抓屏并销毁提示条。

**流内二进制分帧格式**：

```text
+---------------+-----------------------+------------------------------------+
| FrameType(1B) | Length (4B uint32 BE) | Payload (Length bytes)             |
+---------------+-----------------------+------------------------------------+
```

1. **`FrameType = 0x01`（Agent → Server → Browser，桌面视频帧）**：
   `Payload` 由 **8 字节固定帧头 + JPEG 图像字节** 组成：
   ```text
   Offset 0..1 : uint16 BE  width         (当前帧像素宽度)
   Offset 2..3 : uint16 BE  height        (当前帧像素高度)
   Offset 4    : uint8      monitorIndex  (当前显示器索引，0 起)
   Offset 5    : uint8      monitorCount  (总显示器数量)
   Offset 6    : uint8      quality       (JPEG 压缩质量 1..100)
   Offset 7    : uint8      flags         (bit0: 1=桌面锁屏/不可捕获, 0=正常帧)
   Offset 8..N : bytes      jpegBytes     (JPEG 二进制内容)
   ```
   服务端透传该二进制消息至浏览器 WebSocket Binary Frame，实现零 JSON Base64 膨胀与极低延迟绘制。

2. **`FrameType = 0x02`（Browser ↔ Server ↔ Agent，控制与键鼠事件 JSON）**：
   `Payload` 为 UTF-8 JSON（浏览器亦可直接以 WebSocket Text Frame 发送，由服务端包装为 `0x02` 帧转发）：
   - 会话参数：`{ "type": "config", "mode": "observe"|"control", "monitor": 0, "fps": 12, "quality": 65, "maxWidth": 1600 }`
   - 鼠标事件：`{ "type": "mouse", "action": "move"|"down"|"up"|"wheel", "x": 0.512, "y": 0.348, "button": "left"|"right"|"middle", "delta": -120 }`（归一化坐标 `0.0..1.0`，服务端在 `observe` 模式下**硬拦截并丢弃**一切 `mouse`/`key`/`hotkey`/`clipboard` 控制事件！）
   - 键盘事件：`{ "type": "key", "action": "down"|"up", "vk": 65, "scan": 30 }`
   - 组合快捷键：`{ "type": "hotkey", "combo": "lock"|"taskmgr"|"ctrl_alt_del"|"win_d" }`
   - 剪贴板文本：`{ "type": "clipboard", "text": "..." }`

---

## 5. 客户端本地 Named Pipe IPC 契约（`--service` ↔ `--tray`）

- **管道名称**：`\\.\pipe\PCManagerAgentIPC`
- **访问控制（DACL）**：创建管道时通过 SDDL 仅允许 `NT AUTHORITY\SYSTEM`（`SY`）、`BUILTIN\Administrators`（`BA`）与当前活跃桌面登录用户读写，拒绝匿名及网络会话。
- **帧封装**：与 `CONTROL_RPC` 保持完全一致的 `[4B uint32 BE Length][UTF-8 JSON]`，结构 `{ id, type, action, payload, ok, error }`。
- **核心 IPC 动作**：
  - `ipc_register`（Tray → Service）：汇报桌面会话 ID、用户名、DPI 缩放与显示器数量；
  - `ipc_status`（Tray ↔ Service）：同步隧道连接态、延迟、MCMS 资产号、最新版本信息供 `mygo/ui` 主屏展示；
  - `capture_snapshot` / `desktop_start` / `desktop_frame` / `desktop_input` / `desktop_stop`：将 Session 0 无法访问交互桌面的 GDI 截屏与 `SendInput` 能力安全代理到当前桌面会话；
  - `set_control_banner`：在交互桌面创建/销毁顶部置顶穿透提示条；
  - `wx_sync_contacts` / `wx_sync_messages` / `wx_status`：在登录用户上下文中只读定位并提取微信数据；
  - `trigger_sync` / `check_update` / `update_server_config`：响应主屏与 IT 运维工具箱手动操作。

---

## 6. Ed25519 + SHA-256 防失联 OTA 与回滚机制

1. **签名与校验**：
   - 发布端（GitHub Actions `release.yml` 或本地 `build-client.ps1 -Sign`）使用 64 字节 Ed25519 私钥对 `PCManager-Agent-{ver}-windows-{arch}.exe` 原始字节生成 64 字节签名，Base64 编码后保存为同名 `.sig` 文件，并汇总全量 `SHA256SUMS.txt`。
   - 服务端与客户端下载升级包后，**强制校验 `SHA-256`**；当配置了 `PCM_OTA_PUBLIC_KEY`（服务端）或编译期注入 `OtaPublicKey`（客户端）时，**强制使用 `crypto/ed25519.Verify` 验签**，验签不通过立即中止升级并丢弃临时文件。
2. **保留配置与原子替换回滚**：
   - 通用升级包不内置服务器地址；升级覆盖可执行文件时绝不触碰 `%ProgramData%\PCManager\agent.json`，100% 保留已绑定服务器与 `DeviceSecret`。
   - 升级流程（由 Session 0 系统服务免 UAC 执行）：下载至临时路径并验签 → 将当前 `pcmanager-agent.exe` 重命名为 `pcmanager-agent.old.exe` → 原子重命名新包为 `pcmanager-agent.exe` → 以子进程执行 `pcmanager-agent.exe --healthcheck`（退出码 `0` 方视为健康）→ 若自检失败或新服务启动 30 秒内崩溃未上线，立即回滚恢复 `.old.exe` 并向服务端上报 `ota_status: rolled_back`。
3. **双层防失联熔断**：
   - **升级熔断**：服务端追踪 `OtaTask`，单设备对同一版本连续失败 **3 次** 自动将该设备 `otaChannel` 切换为 `manual` 停止自动重推。
   - **切服回退**：客户端收到远程改绑新服务器地址时先备份 `backupServerUrl` + `backupDeviceSecret`；切换后若连续 **5 次** 隧道握手失败，自动恢复原已验证服务器配置。

---

## 7. 全量 API 路由清单

| 分组 | 方法与路径 | 鉴权 / 权限码 | 说明 |
| :--- | :--- | :--- | :--- |
| **认证与引导** | `GET /api/v1/system/version` | 匿名 | 健康检查、版本号、构建提交、时间与当前 `agentBrandName` |
| | `GET /api/v1/auth/bootstrap-status` | 匿名 | 首次启动改密引导状态、最新客户端下载链接与当前 `agentBrandName` |
| | `POST /api/v1/auth/login` | 匿名 | 账密登录签发 JWT |
| | `GET /api/v1/auth/me` | JWT | 当前用户信息、角色、29 项权限码与分组范围 |
| | `POST /api/v1/auth/change-password` | JWT | 修改个人密码（首次改密永久关闭引导卡） |
| | `POST /api/v1/auth/passkey/register/begin` & `/finish` | JWT | 绑定 WebAuthn Passkey 凭据 |
| | `POST /api/v1/auth/passkey/login/begin` & `/finish` | 匿名 | WebAuthn Passkey 免密登录 |
| **运营大盘** | `GET /api/v1/dashboard/overview` | `dashboard:view` | KPI 概览、版本分布、高负载排行、近 7 天趋势 |
| **设备与设备墙** | `GET /api/v1/devices/wall` | `device:wall:view` | 授权分组全部电脑状态与快照元信息 |
| | `POST /api/v1/devices/wall/capture` | `device:wall:capture` | 批量并发抓拍在线电脑缩略图 |
| | `GET /api/v1/devices/:id/snapshot` | `device:wall:view` | 获取单机最新桌面缩略图（JPEG） |
| | `GET /api/v1/devices` / `GET /api/v1/devices/:id` | `device:list` / `device:detail` | 分页台账与单机详情（含硬件、MCMS、微信摘要） |
| | `PUT /api/v1/devices/:id` / `DELETE /api/v1/devices/:id` | `device:edit` / `device:delete` | 编辑备注/分组/OTA 通道；永久删除设备 |
| | `POST /api/v1/devices/:id/commands` & `GET /api/v1/devices/:id/commands` | `device:command` | 下发远程命令与查询历史输出 |
| | `POST /api/v1/devices/:id/net-diagnose` | `device:command` | 经 Smux `net_diagnose` 远程发起四层全链路体检、TCP 端口探测与内/外网双模测速（离线返回 409，同步记入命令历史与审计日志） |
| | `POST /api/v1/devices/batch/commands` & `/batch/ota-channel` | `device:command` / `device:edit` | 批量下发命令 / 批量切换升级通道 |
| | `WS /api/v1/devices/:id/desktop/ws` | `device:remote:observe` / `control` | 实时远程桌面观察与键鼠控制网关 |
| **分组与装机** | `GET/POST/PUT/DELETE /api/v1/groups[/:id]` | `group:manage` | 部门/职场设备分组管理 |
| | `GET/POST/DELETE /api/v1/enrollment-tokens[/:id]` | `enrollment:manage` | 新机注册口令管理 |
| | `GET /api/v1/provision/install.ps1?token=...` | Token 校验 | 动态生成 PowerShell 一键静默装机脚本 |
| **审计策略截屏** | `GET/POST/PUT/DELETE /api/v1/audit/policies[/:id]` | `audit:policy:manage` | 分组定时/敏感窗口截屏策略管理 |
| | `GET /api/v1/audit/shots` & `GET /api/v1/audit/shots/:id/image` | `audit:shot:view` | 审计截屏画廊与原图查看 |
| **微信数字资产** | `GET/PUT/DELETE /api/v1/wechat/accounts[/:id]` | `wechat:account:view` / `manage` | 受管微信号列表、归属备注与级联删除 |
| | `POST /api/v1/wechat/accounts/:id/sync-contacts` | `wechat:account:manage` | 远程触发该账号同步微信联系人 |
| | `GET /api/v1/wechat/contacts` & `PUT/DELETE .../contacts/:wxid` | `wechat:contact:view` / `manage` | 全公司去重客户库（含 `overlapOnly` 撞单过滤） |
| | `GET /api/v1/wechat/contacts/:wxid/history` | `wechat:contact:view` | 客户昵称/微信号变更历史时间线 |
| | `GET /api/v1/wechat/contacts/:wxid/messages` & `POST .../sync-chat` | `wechat:chat:view` | 聊天记录查看与远程触发按需拉取 |
| | `GET /api/v1/wechat/media/:key` | `wechat:chat:view` | 按需提取的图片/SILK 语音流（支持 `.silk` MIME） |
| | `POST /api/v1/wechat/chat-summary` | `wechat:ai:use` | 可选 OpenAI 兼容会话摘要 |
| | `GET /api/v1/wechat/ui-contacts` & `/activities` & `/keys` | `wechat:contact:view` / `key:view` | UIA 名录、会话活动时间线、AES-GCM 密钥状态 |
| **Agent 专用** | `POST /api/v1/agent/enroll` & `GET /api/v1/agent/tunnel` | Token / DeviceSecret | 一机一密注册与 Smux v2 隧道接入 |
| | `GET /api/v1/agent/wechat/db-key` & `POST /api/v1/agent/wechat/*` | DeviceSecret | 缓存密钥复用拉取、联系人/聊天/媒体/UIA 上报 |
| | `GET /api/v1/agent/ota/download/:id` | DeviceSecret / 公开校验 | 客户端 OTA 二进制与 `.sig` 下载 |
| | `GET /api/v1/agent/speedtest/ping` & `/down` & `POST .../up` | DeviceSecret | 内网服务端零磁盘流式测速端点（全局 4 并发信号量保护，超限返回 429；下载 64 KiB 只读缓冲循环写出上限 64 MiB，上传流式丢弃上限 32 MiB） |
| **OTA 中心** | `GET/POST/DELETE /api/v1/ota/releases[/:id]` | `ota:release:manage` | 客户端版本列表、本地上传与激活通道 |
| | `POST /api/v1/ota/sync-github` & `POST /api/v1/ota/push` & `GET /api/v1/ota/tasks` | `ota:release:manage` / `push:execute` | 同步 `PikachuCN/PCManager` Releases、灰度推送与任务追踪 |
| **MCMS 与开放** | `GET/PUT /api/v1/integration/mcms/config` & `POST .../test` & `/sync` & `GET .../logs` | `integration:mcms:manage` | MCMS V5 固定资产配置、测通、对账与日志 |
| | `GET/POST/DELETE /api/v1/integration/openapi/keys[/:id]` | `integration:openapi:manage` | PCManager OpenAPI `ak_`/`sk_` 密钥管理 |
| | `GET /api/open/v1/devices`, `/devices/:id`, `/wechat/stats` | `X-Access-Key` + `X-Secret-Key` | 对外开放平台接口 |
| | `GET /api/crm/contacts`, `PUT /api/crm/contacts/:wxid`, `GET /api/crm/accounts` | `X-Api-Key` | 兼容旧版 PCAssistant CRM 增量拉取与回写 |
| **系统与权限** | `GET/POST/PUT/DELETE /api/v1/system/users[/:id]` | `system:user:manage` | 多用户账号管理 |
| | `GET/POST/PUT/DELETE /api/v1/system/roles[/:id]` & `GET .../permissions` | `system:role:manage` | 角色权限树与分组 `DataScope` 配置 |
| | `GET /api/v1/system/branding` & `PUT /api/v1/system/branding` | 登录 / 任一系统管理权 | 查询或修改企业定制客户端软件名称（`<=32` 字符），保存后立即经 Smux `update_branding` 广播全网在线电脑 |
| | `GET /api/v1/system/audit-logs` & `POST /api/v1/system/backup` | `system:audit:view` / `backup:manage` | 操作审计日志与数据库在线热备份下载 |

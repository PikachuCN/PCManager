# PCManager 与 MCMS V5 固定资产系统集成指南

本文档说明 **PCManager** 与 **MCMS V5**（`J:\Vibe Coding\MCMSV5`）之间固定资产（`FixedAsset`）双向对账同步的完整契约、匹配算法、配置方式，以及**在启用同步开关前需在 MCMS V5 侧按标准三步补齐的 `/api/open/fixed-asset` 开放接口 C# 代码**。

> **跨仓库边界说明**：PCManager 端已完整内置 MCMS V5 同步引擎（`server/internal/mcms`）与后台配置页（`/integration/mcms`），默认关闭；为保持两个代码仓库完全解耦，PCManager 开发严禁跨目录修改 `MCMSV5` 源码。运维/开发只需按本文档第 3 节的标准三步合入 MCMS V5，即可一键打通电脑数字资产对账。

---

## 1. 集成拓扑与统一认证规范

两个系统均遵循一致的 **AccessKey + SecretKey** 开放平台认证体系：

| 方向 | 调用方 | 被调方接口前缀 | 认证请求头 | 核心用途 |
| :--- | :--- | :--- | :--- | :--- |
| **固定资产对账与硬件回补** | PCManager (`server/internal/mcms`) | MCMS V5 `/api/open/fixed-asset/*` | `X-Access-Key` + `X-Secret-Key` | 按 `ExternalSystem="pc-mgmt"` / `ExternalId(HardwareUUID)` / `SN` / `Hostname` 自动关联 `ZC-xxxx` 固定资产编号，同步领用人、位置、资产状态，并按需回补硬件信息 |
| **电脑实时状态与微信资产统计** | MCMS V5 / 内部业务系统 | PCManager `/api/open/v1/*` | `X-Access-Key` + `X-Secret-Key` | 查询受管办公电脑在线态、硬件负载、客户去重与撞单统计 |

---

## 2. `FixedAsset` 资产匹配与双向同步规则

PCManager 同步引擎（手动点击「立即对账同步」或后台定时任务）分页拉取 MCMS V5 有效固定资产台账（`Status = 1`），按以下严格优先级与本地 `devices` 表执行幂等对账：

1. **外部系统主键精确匹配（最高优先级）**：
   匹配 `FixedAsset.ExternalSystem == "pc-mgmt"` 且 `FixedAsset.ExternalId == Device.HardwareUUID`（忽略大小写与首尾空白）。
2. **主板/整机序列号 SN 精确匹配**：
   忽略空白、大小写及常见厂商占位串（如 `To be filled by O.E.M.`、`Default string`、`None`、`0`），匹配 `FixedAsset.SerialNumber == Device.SerialNumber`。
3. **计算机名 / 资产名辅助匹配与已绑定 ID 保底**：
   当上述均未命中时，优先按已绑定的 `Device.McmsAssetId == FixedAsset.Id` 刷新最新台账；若未绑定，再尝试将 `FixedAsset.Name` 与 `Device.Hostname` 精确匹配（仅限无歧义唯一命中）。

**字段映射关系（严格对照 `MCMSV5.Data.Entities.FixedAsset`）**：

| MCMS V5 `FixedAsset` 字段 | 类型 | 含义 | PCManager `Device` 映射字段 | 同步方向 |
| :--- | :--- | :--- | :--- | :--- |
| `Id` | `int` | 固定资产主键 ID | `McmsAssetId` | MCMS → PCM |
| `Code` | `string` | 唯一固定资产编号（如 `ZC-2026-0001`） | `McmsAssetCode` | MCMS → PCM |
| `Name` | `string` | 资产名称（如 `联想ThinkPad X1`） | 资产展示名称 | MCMS → PCM |
| `CustodianEmployeeName` | `string?` | 当前使用人/领用人姓名 | `McmsCustodianName` | MCMS → PCM |
| `Location` | `string?` | 存放位置 / 工位 | `McmsLocation` | MCMS → PCM |
| `AssetStatus` | `string` | `in_stock` / `in_use` / `repairing` / `lost` / `retired` | `McmsAssetStatus` | MCMS → PCM |
| `ExternalSystem` | `string?` | 外部系统标识（固定写 `"pc-mgmt"`） | 固定值 `"pc-mgmt"` | PCM → MCMS（开启回补时） |
| `ExternalId` | `string?` | 外部系统资产 ID | `Device.HardwareUUID` | PCM → MCMS（开启回补时） |
| `Brand` / `Model` / `SerialNumber` | `string?` | 品牌 / 型号 / 序列号 | 仅当 MCMS 侧为空且开启硬件回补时写入 | PCM → MCMS（可选） |
| `ExtAttributes` | `string?` | 扩展属性 JSON（最大 4000 字符） | 可选合并 CPU/内存/磁盘/OS 硬件摘要 JSON | PCM → MCMS（可选） |

> **安全落库**：PCManager 侧保存的 MCMS `SecretKey` 全程通过 `AES-256-GCM`（`enc:v1:...`）加密存储，管理接口仅返回脱敏状态，不回传明文 Secret。

---

## 3. 在 MCMS V5 侧开启 `/api/open/fixed-asset` 开放接口（标准三步）

参照 MCMS V5 既有开放接口规范（与 `OpenApiProductController.cs` 保持 100% 一致，直接复用现有 `IFixedAssetService` 与 `FixedAssetDto`，无需新增 Service 层）：

### 第一步：注册固定资产开放接口权限码

编辑 `MCMSV5/backend/MCMSV5.Core/OpenApi/OpenApiPermissionDefs.cs`，在 `All` 数组中追加：

```csharp
// ===== 固定资产管理 =====
("openapi:fixed-asset:list",   "固定资产列表", "固定资产", "分页查询固定资产台账（支持关键字/分类/状态过滤）"),
("openapi:fixed-asset:detail", "固定资产详情", "固定资产", "按 ID 查询单条固定资产详情"),
("openapi:fixed-asset:update", "更新固定资产", "固定资产", "允许外部运维系统绑定 pc-mgmt 外部标识与回补硬件参数"),
```

### 第二步：新增 `OpenApiFixedAssetController.cs`

新建文件 `MCMSV5/backend/MCMSV5.Api/Controllers/OpenApi/OpenApiFixedAssetController.cs`：

> **Checklist 提醒**：
> - 必须标注 `[ApiExplorerSettings(GroupName = "open-api")]`，启动后自动纳入 `/openapi/open-api.json` 与 `/open-api-docs`；
> - **严禁**标注 `[Authorize]`，`/api/open/*` 由 `OpenApiAuthMiddleware` 统一完成 `X-Access-Key` / `X-Secret-Key` 鉴权与调用日志审计；
> - 每个 Action 必须声明对应 `[OpenApiPermission("openapi:fixed-asset:...")]`。

```csharp
using MCMSV5.Api.Attributes;
using MCMSV5.Api.Models.Responses;
using MCMSV5.Core.Services;
using MCMSV5.Data.Entities;
using Microsoft.AspNetCore.Mvc;

namespace MCMSV5.Api.Controllers.OpenApi;

/// <summary>开放接口 - 固定资产管理（供 PCManager 等电脑运维平台对接）</summary>
[ApiController]
[Route("api/open/fixed-asset")]
[ApiExplorerSettings(GroupName = "open-api")]
public class OpenApiFixedAssetController : ControllerBase
{
    private readonly IFixedAssetService _fixedAssetService;

    public OpenApiFixedAssetController(IFixedAssetService fixedAssetService)
    {
        _fixedAssetService = fixedAssetService;
    }

    /// <summary>分页查询固定资产列表</summary>
    /// <param name="page">页码（默认 1）</param>
    /// <param name="pageSize">每页条数（默认 100，最大 200）</param>
    /// <param name="keyword">关键字（支持资产编号 Code / 名称 / SN / 外部ID）</param>
    /// <param name="categoryId">资产分类 ID（0 表示不限）</param>
    /// <param name="assetStatus">资产状态（in_stock/in_use/repairing/lost/retired）</param>
    /// <param name="custodianEmployeeId">当前使用人员工 ID（0 表示不限）</param>
    /// <param name="externalSystem">可选：按外部系统标识过滤（如 pc-mgmt）</param>
    [HttpGet]
    [OpenApiPermission("openapi:fixed-asset:list")]
    public IActionResult GetList(
        [FromQuery] int page = 1,
        [FromQuery] int pageSize = 100,
        [FromQuery] string? keyword = null,
        [FromQuery] int categoryId = 0,
        [FromQuery] string? assetStatus = null,
        [FromQuery] int custodianEmployeeId = 0,
        [FromQuery] string? externalSystem = null)
    {
        pageSize = Math.Clamp(pageSize, 1, 200);
        // status = 1 仅返回正常未删除固定资产台账
        var (list, total) = _fixedAssetService.GetList(
            keyword, categoryId, assetStatus, custodianEmployeeId, 1, page, pageSize);

        IEnumerable<FixedAsset> filtered = list;
        if (!string.IsNullOrWhiteSpace(externalSystem))
        {
            var extSys = externalSystem.Trim();
            filtered = filtered.Where(a => string.Equals(a.ExternalSystem, extSys, StringComparison.OrdinalIgnoreCase));
        }

        var data = filtered.Select(MapToDto).ToList();
        return Ok(new PagedResponse<FixedAssetDto>
        {
            Data = data,
            Total = total,
            Page = page,
            PageSize = pageSize,
        });
    }

    /// <summary>按 ID 查询固定资产详情</summary>
    /// <param name="id">固定资产 ID</param>
    [HttpGet("{id:int}")]
    [OpenApiPermission("openapi:fixed-asset:detail")]
    public IActionResult GetById(int id)
    {
        var entity = _fixedAssetService.GetById(id);
        if (entity == null || entity.Status < 0)
            return NotFound(ApiResponse.Fail("固定资产不存在", 404));

        return Ok(ApiResponse<FixedAssetDto>.Ok(MapToDto(entity)));
    }

    /// <summary>回补电脑硬件参数并绑定 pc-mgmt 外部系统标识（仅更新请求中非空字段）</summary>
    /// <param name="id">固定资产 ID</param>
    [HttpPut("{id:int}")]
    [OpenApiPermission("openapi:fixed-asset:update")]
    public IActionResult UpdateHardware(int id, [FromBody] OpenApiUpdateFixedAssetRequest request)
    {
        var existing = _fixedAssetService.GetById(id);
        if (existing == null || existing.Status < 0)
            return NotFound(ApiResponse.Fail("固定资产不存在", 404));

        var updated = _fixedAssetService.Update(
            id: id,
            code: null,
            name: null,
            categoryId: null,
            brand: request.Brand ?? existing.Brand,
            model: request.Model ?? existing.Model,
            serialNumber: request.SerialNumber ?? existing.SerialNumber,
            purchaseDate: null,
            price: null,
            location: request.Location ?? existing.Location,
            externalSystem: request.ExternalSystem ?? existing.ExternalSystem,
            externalId: request.ExternalId ?? existing.ExternalId,
            extAttributes: request.ExtAttributes ?? existing.ExtAttributes,
            remark: request.Remark ?? existing.Remark);

        if (updated == null)
            return NotFound(ApiResponse.Fail("更新固定资产失败", 404));

        return Ok(ApiResponse<FixedAssetDto>.Ok(MapToDto(updated), "更新成功"));
    }

    private static FixedAssetDto MapToDto(FixedAsset a) => new()
    {
        Id = a.Id,
        Code = a.Code,
        Name = a.Name,
        CategoryId = a.CategoryId,
        CategoryName = a.CategoryName,
        Brand = a.Brand,
        Model = a.Model,
        SerialNumber = a.SerialNumber,
        PurchaseDate = a.PurchaseDate > DateTime.MinValue ? a.PurchaseDate : null,
        Price = a.Price,
        AssetStatus = a.AssetStatus,
        CustodianEmployeeId = a.CustodianEmployeeId,
        CustodianEmployeeName = a.CustodianEmployeeName,
        Location = a.Location,
        ExternalSystem = a.ExternalSystem,
        ExternalId = a.ExternalId,
        ExtAttributes = a.ExtAttributes,
        Status = a.Status,
        CreateTime = a.CreateTime > DateTime.MinValue ? a.CreateTime : null,
        UpdateTime = a.UpdateTime > DateTime.MinValue ? a.UpdateTime : null,
        Remark = a.Remark,
    };
}

/// <summary>开放接口回补固定资产硬件信息与外部标识请求</summary>
public class OpenApiUpdateFixedAssetRequest
{
    public string? Brand { get; set; }
    public string? Model { get; set; }
    public string? SerialNumber { get; set; }
    public string? Location { get; set; }
    public string? ExternalSystem { get; set; }
    public string? ExternalId { get; set; }
    public string? ExtAttributes { get; set; }
    public string? Remark { get; set; }
}
```

### 第三步：签发密钥并在 PCManager 启用自动对账

1. 重新编译重启 MCMS V5 后端，打开 `{MCMS_URL}/open-api-docs` 确认 `/api/open/fixed-asset` 接口已注册；
2. 登录 MCMS V5 管理后台进入 **系统管理 → 开放接口密钥（`/system/access-key`）**，新建密钥（如命名为 `PCManager 电脑资产同步`），勾选权限：
   - `openapi:fixed-asset:list`（必选）
   - `openapi:fixed-asset:detail`（推荐）
   - `openapi:fixed-asset:update`（需要自动绑定 `pc-mgmt` 标识及回补硬件参数时勾选）
3. 复制一次性展示的 `AccessKeyId`（`ak_...`）与 `SecretKey`（`sk_...`）；
4. 登录 **PCManager** 管理后台进入 **资产与开放平台 → MCMS V5 资产对接（`/integration/mcms`）**：
   - 填写 MCMS 服务地址、`AccessKey`、`SecretKey`（可选按电脑资产分类 ID 过滤）；
   - 点击 **测试连通性**，确认返回 HTTP 200 及固定资产总数；
   - 按需开启 **启用定时自动对账** 与 **回补缺失硬件参数**，点击 **立即执行对账同步**。

---

## 4. PCManager 对外开放接口（`/api/open/v1/*` & `/api/crm/*`）

### 4.1 OpenAPI（`X-Access-Key` + `X-Secret-Key`）

在 PCManager 后台 `/integration/openapi` 创建密钥并勾选权限（Secret 仅创建时一次性展示，落库仅存哈希）：

| 方法与路径 | 所需 OpenAPI 权限 | 说明 |
| :--- | :--- | :--- |
| `GET /api/open/v1/devices` | `openapi:device:list` | 分页查询受管电脑实时在线态、资源指标、MCMS 资产号与分组信息 |
| `GET /api/open/v1/devices/:id` | `openapi:device:detail` | 查询单台办公电脑详细硬件清单与运行状态 |
| `GET /api/open/v1/wechat/stats` | `openapi:wechat:stats` | 查询受管微信号数量、全公司去重客户数与撞单客户汇总 |

调用示例：
```bash
curl -H "X-Access-Key: ak_pcm_xxxxxxxxxxxxxxxx" \
     -H "X-Secret-Key: sk_pcm_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" \
     "https://pcm.example.com/api/open/v1/devices?online=true&page=1&pageSize=50"
```

### 4.2 CRM 兼容接口（`/api/crm/*`）

100% 向下兼容原 PCAssistant CRM 接口，使用 `X-Api-Key` 请求头（配置 `PCM_CRM_API_KEY`，未配置返回 `503`）：
- `GET /api/crm/contacts`：支持分页、关键字、撞单过滤及 `updatedSince` 增量拉取（仅身份或管理字段变更时更新 `updatedAt`，避免例行同步触发全量重拉）；
- `PUT /api/crm/contacts/:wxid`：回写客户等级（`level`）、管理备注（`manageRemark`）与标签（`manageTags`）；
- `GET /api/crm/accounts`：查询公司全部受管微信号与归属销售备注。

---

## 5. 故障排查清单

| 现象 | 排查建议 |
| :--- | :--- |
| 测通返回 `401 Unauthorized` | 检查 MCMS 侧 AccessKey 是否启用且未过期、`X-Secret-Key` 复制是否完整无多余空格 |
| 测通返回 `403 Forbidden` | 确认 MCMS 密钥已勾选 `openapi:fixed-asset:list`；查看 MCMS「开放接口调用日志」定位缺失权限码 |
| 对账成功但部分电脑未关联 `ZC-xxxx` | 检查 MCMS 台账是否录入了 `SerialNumber` 或是否曾标记 `ExternalSystem = "pc-mgmt"`；可先补录 SN 或让同计算机名电脑完成首次对账并自动回写 `ExternalId` |
| 回补硬件参数失败 | 确认 MCMS 密钥已勾选 `openapi:fixed-asset:update`，且该固定资产记录未被删除（`Status = 1`） |

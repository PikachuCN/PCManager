export const ALL_PERMISSION_CATALOG: API.PermissionItem[] = [
  { code: 'dashboard:view', name: '查看运营大盘', module: '运营总览', description: '查看全网总览指标、趋势图与告警榜' },
  { code: 'device:list', name: '查看设备台账', module: '电脑设备', description: '检索、筛选与浏览纳管电脑列表' },
  { code: 'device:detail', name: '查看设备详情', module: '电脑设备', description: '查看单台电脑硬件、磁盘、命令历史与 MCMS 资产' },
  { code: 'device:edit', name: '编辑设备档案', module: '电脑设备', description: '修改电脑备注、分组、OTA 通道及标签' },
  { code: 'device:delete', name: '停用或删除设备', module: '电脑设备', description: '停用或永久删除电脑记录与关联历史' },
  { code: 'device:command', name: '下发远程命令', module: '电脑设备', description: '向受管电脑下发系统命令与批量运维动作' },
  { code: 'device:wall:view', name: '查看仿真设备墙', module: '设备墙与远控', description: '浏览 16:10 仿真 PC 显示器平铺大屏' },
  { code: 'device:wall:capture', name: '触发设备墙抓拍', module: '设备墙与远控', description: '单机或一键全墙抓拍桌面最新缩略图' },
  { code: 'device:remote:observe', name: '远程桌面只读观察', module: '设备墙与远控', description: '建立实时远程桌面只读观看会话' },
  { code: 'device:remote:control', name: '远程桌面键鼠控制', module: '设备墙与远控', description: '接管被控电脑鼠标键盘并发送组合键/剪贴板' },
  { code: 'group:manage', name: '管理设备分组', module: '电脑设备', description: '新建、编辑和删除部门/职场设备分组' },
  { code: 'enrollment:manage', name: '管理新机注册口令', module: '电脑设备', description: '管理注册口令与生成 PowerShell 一键装机脚本' },
  { code: 'audit:policy:manage', name: '管理审计策略', module: '行为审计', description: '按分组配置定时/窗口截屏与活动审计策略' },
  { code: 'audit:shot:view', name: '查看审计截屏', module: '行为审计', description: '查看和筛选历史审计截屏画廊' },
  { code: 'wechat:account:view', name: '查看受管微信号', module: '微信数字资产', description: '浏览受管微信账号台账与同步状态' },
  { code: 'wechat:account:manage', name: '管理受管微信号', module: '微信数字资产', description: '编辑销售归属、触发远程同步与删除受管号' },
  { code: 'wechat:contact:view', name: '查看去重客户库', module: '微信数字资产', description: '查看客户档案、撞单情况、UIA 名录与活动时间线' },
  { code: 'wechat:contact:manage', name: '管理客户分级标签', module: '微信数字资产', description: '新建/编辑客户等级、管理标签与管理备注' },
  { code: 'wechat:chat:view', name: '查看聊天与媒体', module: '微信数字资产', description: '按需拉取微信聊天记录、缓存图片与 SILK 语音' },
  { code: 'wechat:key:view', name: '查看托管解密密钥', module: '微信数字资产', description: '审计各电脑 AES-256-GCM 托管解密 Key 掩码状态' },
  { code: 'wechat:ai:use', name: '使用 AI 会话概览', module: '微信数字资产', description: '调用已配置的 OpenAI 兼容接口生成聊天摘要' },
  { code: 'ota:release:manage', name: '管理客户端版本', module: 'OTA 版本中心', description: '同步 GitHub Release、本地上传安装包与切换生效版本' },
  { code: 'ota:push:execute', name: '执行 OTA 升级推送', module: 'OTA 版本中心', description: '向分组或指定电脑灰度/全量下发升级任务' },
  { code: 'integration:mcms:manage', name: '管理 MCMS 资产对接', module: '资产与开放平台', description: '配置 MCMS V5 固定资产同步与手动执行对账' },
  { code: 'integration:openapi:manage', name: '管理 OpenAPI 密钥', module: '资产与开放平台', description: '颁发、轮换和吊销对外 OpenAPI AccessKey/SecretKey' },
  { code: 'system:user:manage', name: '管理系统用户', module: '系统与权限', description: '创建、编辑系统账号与重置登录密码' },
  { code: 'system:role:manage', name: '管理角色与数据范围', module: '系统与权限', description: '配置三级权限码与分组 DataScope 行级数据隔离' },
  { code: 'system:audit:view', name: '查看系统操作日志', module: '系统与权限', description: '查询管理后台全量操作审计流水' },
  { code: 'system:backup:manage', name: '管理数据库热备份', module: '系统与权限', description: '创建、下载和删除数据库在线热备份快照' },
];

export default function access(initialState: { currentUser?: API.CurrentUser } | undefined) {
  const user = initialState?.currentUser;
  const perms = new Set(user?.permissions ?? []);
  const roleCodes = (user?.roles ?? []).map((r) => (typeof r === 'string' ? r : r?.code));
  const isSuperAdmin =
    Boolean(user?.isSuperAdmin) ||
    roleCodes.includes('super_admin') ||
    roleCodes.includes('superadmin') ||
    roleCodes.includes('admin') ||
    perms.has('*');

  const can = (code: string): boolean => {
    if (!user) return false;
    if (isSuperAdmin) return true;
    return perms.has(code);
  };

  const canAny = (...codes: string[]): boolean => {
    if (!user) return false;
    if (isSuperAdmin) return true;
    return codes.some((c) => perms.has(c));
  };

  return {
    isSuperAdmin,
    can,
    canAny,

    // 29 项细粒度权限码逐一映射
    canViewDashboard: can('dashboard:view'),
    canViewDevice: canAny('device:list', 'device:detail', 'device:edit', 'device:command'),
    canViewDeviceDetail: canAny('device:detail', 'device:list', 'device:edit'),
    canEditDevice: can('device:edit'),
    canDeleteDevice: can('device:delete'),
    canDeviceCommand: can('device:command'),
    canSendCommand: can('device:command'),
    canViewWall: canAny('device:wall:view', 'device:wall:capture'),
    canWallCapture: can('device:wall:capture'),
    canRemoteObserve: canAny('device:remote:observe', 'device:remote:control'),
    canRemoteControl: can('device:remote:control'),
    canManageGroup: can('group:manage'),
    canManageEnrollment: can('enrollment:manage'),

    canManageAuditPolicy: can('audit:policy:manage'),
    canViewAuditShot: can('audit:shot:view'),

    canViewWxAccount: canAny('wechat:account:view', 'wechat:account:manage'),
    canManageWxAccount: can('wechat:account:manage'),
    canViewWxContact: canAny('wechat:contact:view', 'wechat:contact:manage'),
    canManageWxContact: can('wechat:contact:manage'),
    canViewWxChat: can('wechat:chat:view'),
    canViewWxKey: can('wechat:key:view'),
    canUseWxAi: can('wechat:ai:use'),

    canViewOta: canAny('ota:release:manage', 'ota:push:execute'),
    canManageOtaRelease: can('ota:release:manage'),
    canPushOta: can('ota:push:execute'),

    canManageMcms: can('integration:mcms:manage'),
    canManageOpenApi: can('integration:openapi:manage'),

    canManageUser: can('system:user:manage'),
    canManageRole: can('system:role:manage'),
    canViewSystemAudit: can('system:audit:view'),
    canManageBackup: can('system:backup:manage'),
    canViewSystemLogs: canAny('system:audit:view', 'system:backup:manage'),
    canManageBranding: canAny('system:user:manage', 'system:role:manage', 'system:backup:manage'),
  };
}

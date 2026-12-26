declare namespace API {
  export interface Response<T = any> {
    code: number;
    message: string;
    data: T;
  }

  export interface PageData<T = any> {
    items?: T[];
    list?: T[];
    total: number;
    page?: number;
    pageSize?: number;
  }

  export interface VersionInfo {
    name?: string;
    version: string;
    commit?: string;
    buildTime?: string;
    goVersion?: string;
    dbDriver?: string;
    uptimeSec?: number;
    externalUrl?: string;
    agentBrandName?: string;
  }

  export interface BootstrapStatus {
    needsPasswordChange: boolean;
    defaultAdminActive?: boolean;
    defaultUsername?: string;
    defaultPasswordHint?: string;
    defaultPassword?: string;
    passkeyEnabled?: boolean;
    latestClientVersion?: string;
    latestClientDownloadUrl?: string;
    agentBrandName?: string;
  }

  export interface SystemBranding {
    agentBrandName: string;
    defaultBrandName: string;
    onlineDevices: number;
    updatedAt?: string;
  }

  export interface UpdateBrandingResult {
    agentBrandName: string;
    pushedOnlineCount: number;
    updatedAt: string;
  }

  export interface SysRole {
    id: number;
    code: string;
    name: string;
    description?: string;
    dataScope: 'all' | 'custom_groups';
    isSystem?: boolean;
    status?: number;
    permissionCodes?: string[];
    permissions?: string[];
    groupIds?: number[];
    createdAt?: string;
    updatedAt?: string;
  }

  export interface PermissionItem {
    id?: number;
    code: string;
    name: string;
    module: string;
    type?: string;
    parentCode?: string;
    sortOrder?: number;
    description?: string;
  }

  export interface CurrentUser {
    id: number;
    username: string;
    displayName?: string;
    email?: string;
    phone?: string;
    status: number;
    isSuperAdmin?: boolean;
    mustChangePassword?: boolean;
    needsPasswordChange?: boolean;
    roleIds?: number[];
    roles?: (SysRole | string)[];
    permissions?: string[];
    dataScope?:
      | 'all'
      | 'custom_groups'
      | { all: boolean; allowedGroupIds: number[] };
    groupIds?: number[];
    lastLoginAt?: string;
    lastLoginIp?: string;
    remark?: string;
    createdAt?: string;
  }

  export interface LoginResult {
    token: string;
    expiresAt?: string;
    user: CurrentUser;
  }

  export interface PasskeyItem {
    id: number;
    userId?: number;
    name: string;
    credentialId: string;
    signCount?: number;
    createdAt: string;
    lastUsedAt?: string;
  }

  export interface DeviceGroup {
    id: number;
    code: string;
    name: string;
    description?: string;
    color?: string;
    policyId?: number;
    policyName?: string;
    sortOrder?: number;
    deviceCount?: number;
    onlineCount?: number;
    createdAt?: string;
    updatedAt?: string;
  }

  export interface DiskVolume {
    drive: string;
    label?: string;
    fsType?: string;
    totalGb?: number;
    usedGb?: number;
    freeGb?: number;
    usagePercent?: number;
    total?: number;
    free?: number;
  }

  export interface Device {
    id: number;
    hardwareUuid: string;
    groupId?: number;
    groupName?: string;

    // 身份与系统（对齐 server/internal/model/device.go）
    hostname: string;
    machineName?: string;
    deviceName?: string;
    userName?: string;
    os?: string;
    osVersion?: string;
    arch?: string;
    clientVersion?: string;
    otaChannel?: 'stable' | 'beta' | 'manual' | string;

    // 硬件规格
    cpu?: string;
    memory?: string;
    memoryTotalMb?: number;
    gpu?: string;
    motherboard?: string;
    bios?: string;
    serialNumber?: string;
    disksJson?: string;
    mac?: string;
    kmsStatus?: string;
    hardwareAlert?: boolean;
    hardwareChangedAt?: string;

    // 实时遥测与网络
    localIp?: string;
    publicIp?: string;
    ipLocation?: string;
    cpuPercent?: number;
    memoryPercent?: number;
    diskCPercent?: number;
    diskCFreeGb?: number;
    activeWindow?: string;
    monitorCount?: number;
    lastBackup?: string;

    // MCMS V5 资产联动
    mcmsAssetId?: number;
    mcmsAssetCode?: string;
    mcmsCustodianName?: string;
    mcmsLocation?: string;
    mcmsAssetStatus?: string;
    mcmsSyncedAt?: string;

    // 在线、快照与微信聚合字段
    status: number;
    online: boolean;
    screenLocked?: boolean;
    hasSnapshot?: boolean;
    snapshotUpdatedAt?: string;
    wxAccountCount?: number;
    wxAccounts?: WxAccount[];
    tags?: string;
    remark?: string;
    lastOnlineAt?: string;
    lastReportAt?: string;
    createdAt?: string;
    updatedAt?: string;
  }

  export interface DeviceWallResponse {
    items: Device[];
    total: number;
    onlineCount: number;
  }

  export interface DeviceCommand {
    id: number;
    commandId: string;
    deviceId: number;
    action: string;
    payload?: string;
    status: 'pending' | 'dispatched' | 'success' | 'failed' | 'timeout' | string;
    result?: string;
    errorMsg?: string;
    createdBy?: string;
    createdAt: string;
    executedAt?: string;
  }

  export interface NetDiagnoseRequest {
    runLinkCheck?: boolean;
    runSpeedTest?: boolean;
    speedMode?: 'server' | 'internet';
    tcpProbeTarget?: string;
  }

  export interface NetworkTopology {
    adapterName: string;
    description?: string;
    interfaceType: 'ethernet' | 'wifi' | 'other' | string;
    linkSpeedMbps: number;
    linkDegraded: boolean;
    linkWarning?: string;
    localIp: string;
    cidrPrefix?: number;
    macAddress?: string;
    gatewayIp?: string;
    dnsServers?: string[];
  }

  export interface HopCheckResult {
    layer: 'L1_GATEWAY' | 'L2_DNS' | 'L3_SERVER' | 'L4_INTERNET' | string;
    title: string;
    target?: string;
    status: 'ok' | 'warn' | 'fail' | 'skip' | string;
    latencyMs: number;
    lossPercent: number;
    detail?: string;
  }

  export interface LinkCheckResult {
    verdict: 'ok' | 'warn' | 'fail' | string;
    summary: string;
    advice?: string;
    hops: HopCheckResult[];
  }

  export interface TCPProbeResult {
    target: string;
    reachable: boolean;
    attempts: number;
    succeeded: number;
    avgLatencyMs: number;
    error?: string;
  }

  export interface SpeedTestResult {
    mode: 'server' | 'internet' | string;
    provider?: string;
    downloadMbps: number;
    uploadMbps: number;
    pingMs: number;
    jitterMs: number;
    samplesMbps?: number[];
    uploadRestricted?: boolean;
    note?: string;
    error?: string;
  }

  export interface NetDiagnoseReport {
    checkedAt: string;
    topology: NetworkTopology;
    linkCheck?: LinkCheckResult;
    tcpProbe?: TCPProbeResult;
    speedTest?: SpeedTestResult;
  }

  export interface EnrollmentToken {
    id: number;
    name: string;
    token: string;
    groupId?: number;
    groupName?: string;
    maxUses: number;
    usedCount: number;
    expiresAt?: string;
    enabled: boolean;
    remark?: string;
    createdBy?: string;
    createdAt: string;
    installPs1Url?: string;
    oneLiner?: string;
  }

  export interface AuditPolicy {
    id: number;
    name: string;
    enabled: boolean;
    screenshotInterval: number; // 秒，0=关闭
    watchWindows?: string;
    watchInterval: number; // 秒
    imageQuality: number;
    retentionDays: number;
    activityAudit: boolean;
    forceControlBanner: boolean;
    remark?: string;
    createdAt?: string;
    updatedAt?: string;
  }

  export interface AuditShot {
    id: number;
    deviceId: number;
    groupId?: number;
    machineName?: string;
    deviceName?: string;
    trigger?: string; // interval | window | manual
    windowTitle?: string;
    processName?: string;
    fileSize: number;
    createdAt: string;
  }

  // ===== 微信数字资产 =====
  export interface WxAccount {
    id: number;
    wxId: string;
    alias?: string;
    nickName?: string;
    avatar?: string;
    phone?: string;
    gender?: number;
    region?: string;
    signature?: string;
    weChatVersion?: number;
    deviceId?: number;
    groupId?: number;
    machineName?: string;
    remark?: string;
    friendCount: number;
    lastSyncAt?: string;
    createdAt?: string;
  }

  export interface WxOwnerBrief {
    accountWxId?: string;
    wxId?: string;
    accountNick?: string;
    accountAlias?: string;
    sales?: string;
    nick?: string;
    nickName?: string;
    alias?: string;
    machine?: string;
    machineName?: string;
    remark?: string;
  }

  export interface WxContact {
    id: number;
    wxId: string;
    alias?: string;
    nickName?: string;
    avatar?: string;
    gender?: number;
    country?: string;
    province?: string;
    city?: string;
    signature?: string;
    phone?: string;
    contactType?: string;
    salesCount: number;
    level?: string;
    manageRemark?: string;
    manageTags?: string;
    chatSyncRequested?: boolean;
    chatSyncedAt?: string;
    chatSyncMedia?: boolean;
    mediaFileCount?: number;
    mediaBytes?: number;
    mediaFetchRequested?: boolean;
    mediaFetchedAt?: string;
    mediaCachedCount?: number;
    firstSeenAt?: string;
    lastSeenAt?: string;
    updatedAt?: string;
    accounts?: WxOwnerBrief[];
  }

  export interface WxFriendship {
    id: number;
    accountWxId: string;
    contactWxId?: string;
    accountNick?: string;
    accountAlias?: string;
    accountMachine?: string;
    accountRemark?: string;
    remark?: string;
    remarkPhone?: string;
    description?: string;
    labels?: string;
    source?: string;
    updatedAt?: string;
  }

  export interface WxIdentityHistory {
    id?: number;
    wxId?: string;
    field: string;
    oldValue: string;
    newValue: string;
    observedBy?: string;
    createdAt?: string;
    changedAt?: string;
  }

  export interface WxContactDetail {
    contact: WxContact;
    friendships: WxFriendship[];
    history: WxIdentityHistory[];
  }

  export interface WxMessage {
    id: number;
    serverId?: number | string;
    accountWxId: string;
    peerWxId?: string;
    accountNick?: string;
    msgType: number;
    isSender: boolean;
    content: string;
    msgTime: string;
  }

  export interface WxMediaInfo {
    images: { id?: number; name?: string; fileName?: string; url: string; size?: number; fileSize?: number }[];
    voices: { id?: number; svrId?: string | number; serverId?: string | number; url: string; size?: number; fileSize?: number }[];
    fetchRequested?: boolean;
    fetchedAt?: string;
  }

  export interface WxUiContact {
    id: number;
    deviceId?: number;
    groupId?: number;
    machineName?: string;
    deviceName?: string;
    displayName: string;
    category?: string;
    sightings: number;
    firstSeenAt?: string;
    lastSeenAt?: string;
  }

  export interface WxActivity {
    id: number;
    deviceId?: number;
    groupId?: number;
    machineName?: string;
    deviceName?: string;
    chat: string;
    category?: string;
    windowTitle?: string;
    createdAt: string;
  }

  export interface WxDbKey {
    id: number;
    account: string;
    deviceId?: number;
    groupId?: number;
    machineName?: string;
    deviceName?: string;
    accountDir?: string;
    weChatVersion?: number;
    weChatFullVersion?: string;
    keyMask?: string;
    encrypted?: boolean;
    createdAt?: string;
    updatedAt?: string;
  }

  // ===== OTA 版本中心 =====
  export interface AgentRelease {
    id: number;
    version: string;
    versionCode?: number;
    channel: 'stable' | 'beta' | string;
    arch: string;
    fileName?: string;
    fileSize: number;
    sha256: string;
    signature?: string;
    releaseNotes?: string;
    source: 'github' | 'upload' | string;
    sourceUrl?: string;
    isActive: boolean;
    createdBy?: string;
    createdAt: string;
  }

  export interface OtaTask {
    id: number;
    deviceId: number;
    machineName?: string;
    deviceName?: string;
    releaseId: number;
    targetVersion: string;
    targetVersionCode?: number;
    channel?: string;
    phase: 'PENDING' | 'DOWNLOADING' | 'VERIFYING' | 'INSTALLING' | 'INSTALLED' | 'ROLLED_BACK' | 'FAILED' | string;
    status: number; // 0=pending, 1=running, 2=success, 3=failed
    errorMessage?: string;
    commandId?: string;
    createdBy?: string;
    createdAt: string;
    updatedAt?: string;
    completedAt?: string;
  }

  export interface OtaAutomationConfig {
    githubRepo: string;
    githubApiBase?: string;
    githubToken?: string;
    hasGithubToken?: boolean;
    clearToken?: boolean;
    autoSyncEnabled: boolean;
    syncIntervalMinutes: number;
    syncIncludePrerelease?: boolean;
    autoActivateOnSync: boolean;
    autoUpgradeEnabled: boolean;
    autoUpgradeChannels?: string[];
    autoUpgradeGroupIds?: number[];
    maxConsecutiveFailures: number;
    lastSyncAt?: string;
    lastSyncTag?: string;
    lastSyncStatus?: string;
    lastSyncMessage?: string;
  }

  // ===== MCMS & OpenAPI =====
  export interface McmsConfig {
    enabled: boolean;
    baseUrl: string;
    accessKey: string;
    secretKey?: string;
    hasSecretKey?: boolean;
    syncIntervalMinutes: number;
    pushBackHardware: boolean;
    autoBindAssetCode: boolean;
  }

  export interface McmsSyncLog {
    id: number;
    triggerType: string;
    status: string;
    totalRemote: number;
    matchedCount: number;
    updatedCount: number;
    pushedBackCount: number;
    unmatchedCount: number;
    durationMs?: number;
    summary?: string;
    details?: string;
    createdAt: string;
  }

  export interface OpenApiPermissionDef {
    code: string;
    name: string;
    module?: string;
    description?: string;
  }

  export interface OpenApiKey {
    id: number;
    name: string;
    accessKeyId: string;
    permissions?: string | string[];
    permissionList?: string[];
    enabled: boolean;
    expiresAt?: string;
    callCount?: number;
    lastUsedAt?: string;
    lastUsedIp?: string;
    remark?: string;
    createdBy?: string;
    createdAt: string;
  }

  export interface OpenApiLog {
    id: number;
    accessKeyId: string;
    keyName?: string;
    method: string;
    endpoint: string;
    statusCode: number;
    durationMs?: number;
    clientIp?: string;
    errorMsg?: string;
    createdAt: string;
  }

  // ===== 系统与大盘 =====
  export interface AuditLog {
    id: number;
    userId?: number;
    username: string;
    action: string;
    resource?: string;
    resourceId?: string;
    method?: string;
    path?: string;
    clientIp?: string;
    statusCode?: number;
    detail?: string;
    durationMs?: number;
    createdAt: string;
  }

  export interface BackupItem {
    fileName: string;
    size: number;
    driver?: string;
    format?: string;
    createdAt: string;
  }

  export interface ServerInfo {
    version: string;
    commit?: string;
    buildTime?: string;
    goVersion?: string;
    os?: string;
    arch?: string;
    numCpu?: number;
    goroutines?: number;
    memAllocMB?: number;
    memSysMB?: number;
    dbDriver?: string;
    uptimeSec?: number;
    onlineTunnels?: number;
    totalSmuxStreams?: number;
  }

  export interface DashboardHighLoadAlert {
    id: number;
    machineName: string;
    mcmsAssetCode?: string;
    cpuPercent: number;
    memoryPercent: number;
    diskCPercent: number;
    online: boolean;
  }

  export interface DashboardOverview {
    totalDevices: number;
    onlineDevices: number;
    offlineDevices: number;
    activeToday?: number;
    mcmsBoundCount: number;
    highLoadCount?: number;
    wxAccountCount: number;
    wxContactCount: number;
    wxOverlapCount: number;
    activeStreams?: number;
    versionDist: { version: string; count: number }[];
    highLoadAlerts: DashboardHighLoadAlert[];
    recentEvents: AuditLog[];
    trend7d?: { date: string; onlineDevices: number; auditShots: number }[];
  }
}

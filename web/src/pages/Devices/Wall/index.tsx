import {
  BulbOutlined,
  CameraOutlined,
  DesktopOutlined,
  EyeOutlined,
  FullscreenExitOutlined,
  FullscreenOutlined,
  GlobalOutlined,
  LockOutlined,
  ReloadOutlined,
  SendOutlined,
  UnorderedListOutlined,
  UserOutlined,
  WechatOutlined,
  WindowsOutlined,
} from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { history, useAccess } from '@umijs/max';
import {
  Badge,
  Button,
  Descriptions,
  Divider,
  Drawer,
  Empty,
  Input,
  Progress,
  Segmented,
  Select,
  Space,
  Spin,
  Switch,
  Tag,
  Tooltip,
  message,
} from 'antd';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  buildDeviceSnapshotUrl,
  captureDeviceSnapshot,
  captureWallSnapshots,
  getDeviceById,
  getDeviceWall,
  listDeviceGroups,
  sendDeviceCommand,
} from '@/services/device';
import {
  formatGb,
  formatRelativeTime,
  formatTime,
  KMS_STATUS_MAP,
  MCMS_STATUS_MAP,
  metricColor,
} from '@/utils/format';

type WallSize = 'compact' | 'standard' | 'large';
type WallStatusFilter = 'all' | 'online' | 'offline' | 'snapshot' | 'nosnapshot';

const SIZE_MIN_WIDTH: Record<WallSize, number> = {
  compact: 256,
  standard: 332,
  large: 448,
};

const MetricMiniBar: React.FC<{ label: string; value?: number; compact?: boolean }> = ({
  label,
  value,
  compact,
}) => {
  const pct = Math.max(0, Math.min(100, Math.round(value ?? 0)));
  const color = metricColor(pct);
  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: 6, fontSize: compact ? 10 : 11 }}>
      <span style={{ color: '#94a3b8', width: compact ? 26 : 30, flexShrink: 0 }}>{label}</span>
      <div
        style={{
          flex: 1,
          height: compact ? 4 : 5,
          borderRadius: 999,
          background: 'rgba(148, 163, 184, 0.22)',
          overflow: 'hidden',
        }}
      >
        <div
          style={{
            width: `${pct}%`,
            height: '100%',
            borderRadius: 999,
            background: color,
            transition: 'width 0.3s ease',
          }}
        />
      </div>
      <span
        className="pcm-mono"
        style={{
          color: pct >= 85 ? '#fca5a5' : '#e2e8f0',
          width: 32,
          textAlign: 'right',
          fontWeight: 600,
        }}
      >
        {value == null ? '--' : `${pct}%`}
      </span>
    </div>
  );
};

const DeviceWallPage: React.FC = () => {
  const access = useAccess();
  const stageRef = useRef<HTMLDivElement>(null);

  const [groups, setGroups] = useState<API.DeviceGroup[]>([]);
  const [items, setItems] = useState<API.Device[]>([]);
  const [summary, setSummary] = useState({
    total: 0,
    online: 0,
    withSnapshot: 0,
    highLoad: 0,
  });

  const [loading, setLoading] = useState(false);
  const [capturingAll, setCapturingAll] = useState(false);
  const [capturingId, setCapturingId] = useState<number | null>(null);

  // 巡检工具栏状态
  const [groupId, setGroupId] = useState<number | undefined>();
  const [statusFilter, setStatusFilter] = useState<WallStatusFilter>('all');
  const [keyword, setKeyword] = useState('');
  const [wallSize, setWallSize] = useState<WallSize>('standard');
  const [darkNoc, setDarkNoc] = useState(true);
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [pollSec, setPollSec] = useState<number>(0);
  const [bustTick, setBustTick] = useState<number>(() => Date.now());
  const [failedImages, setFailedImages] = useState<Record<number, boolean>>({});

  // 右侧设备详情抽屉
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerLoading, setDrawerLoading] = useState(false);
  const [activeDevice, setActiveDevice] = useState<API.Device | null>(null);
  const [quickCmd, setQuickCmd] = useState('');
  const [sendingCmd, setSendingCmd] = useState(false);

  useEffect(() => {
    listDeviceGroups()
      .then((g) => setGroups(Array.isArray(g) ? g : []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    const onFsChange = () => {
      setIsFullscreen(Boolean(document.fullscreenElement));
    };
    document.addEventListener('fullscreenchange', onFsChange);
    return () => document.removeEventListener('fullscreenchange', onFsChange);
  }, []);

  const loadWall = useCallback(
    async (silent = false) => {
      if (!silent) setLoading(true);
      try {
        const params: Record<string, any> = {};
        if (groupId) params.groupId = groupId;
        if (keyword.trim()) params.keyword = keyword.trim();
        if (statusFilter === 'online') params.online = 'true';
        if (statusFilter === 'offline') params.online = 'false';

        const res = await getDeviceWall(params);
        const list = Array.isArray(res) ? res : res?.items || [];
        setItems(list);
        setSummary({
          total: res?.total ?? list.length,
          online: res?.onlineCount ?? list.filter((d) => d.online).length,
          withSnapshot: list.filter((d) => d.hasSnapshot).length,
          highLoad: list.filter(
            (d) =>
              (d.cpuPercent ?? 0) >= 85 ||
              (d.memoryPercent ?? 0) >= 85 ||
              (d.diskCPercent ?? 0) >= 90,
          ).length,
        });
        setFailedImages({});
        setBustTick(Date.now());
      } finally {
        if (!silent) setLoading(false);
      }
    },
    [groupId, keyword, statusFilter],
  );

  useEffect(() => {
    loadWall();
  }, [loadWall]);

  useEffect(() => {
    if (!pollSec || pollSec <= 0) return;
    const timer = window.setInterval(() => {
      loadWall(true);
    }, pollSec * 1000);
    return () => window.clearInterval(timer);
  }, [pollSec, loadWall]);

  const visibleItems = useMemo(() => {
    if (statusFilter === 'snapshot') return items.filter((d) => d.hasSnapshot && !d.screenLocked);
    if (statusFilter === 'nosnapshot') return items.filter((d) => !d.hasSnapshot || d.screenLocked);
    return items;
  }, [items, statusFilter]);

  const handleToggleFullscreen = async () => {
    try {
      if (!document.fullscreenElement && stageRef.current) {
        setDarkNoc(true);
        await stageRef.current.requestFullscreen();
      } else if (document.fullscreenElement) {
        await document.exitFullscreen();
      }
    } catch {
      message.warning('当前浏览器环境不支持全屏 API');
    }
  };

  const handleCaptureAll = async () => {
    setCapturingAll(true);
    try {
      const onlineIds = visibleItems.filter((d) => d.online).map((d) => d.id);
      const res = await captureWallSnapshots({
        deviceIds: onlineIds.length > 0 ? onlineIds : undefined,
        groupId,
        width: wallSize === 'large' ? 960 : 640,
        quality: 68,
        force: true,
      });
      message.success(
        `全墙抓拍完成：成功 ${res?.captured ?? 0} 台，失败 ${res?.failed ?? 0} 台，跳过离线/冷却 ${res?.skipped ?? 0} 台`,
      );
      await loadWall(true);
    } finally {
      setCapturingAll(false);
    }
  };

  const handleCaptureSingle = async (dev: API.Device) => {
    if (!dev.online) {
      message.warning('该电脑当前离线，无法抓拍画面');
      return;
    }
    setCapturingId(dev.id);
    try {
      await captureDeviceSnapshot(dev.id);
      message.success(`已完成「${dev.deviceName || dev.machineName || dev.hostname}」桌面抓拍`);
      await loadWall(true);
    } finally {
      setCapturingId(null);
    }
  };

  const openDeviceDrawer = async (dev: API.Device) => {
    setActiveDevice(dev);
    setDrawerOpen(true);
    setDrawerLoading(true);
    try {
      const fresh = await getDeviceById(dev.id);
      setActiveDevice(fresh);
    } catch {
      // 保留设备墙基础数据兜底
    } finally {
      setDrawerLoading(false);
    }
  };

  const handleRunQuickCmd = async () => {
    if (!activeDevice || !quickCmd.trim()) return;
    setSendingCmd(true);
    try {
      await sendDeviceCommand(activeDevice.id, {
        action: 'exec_shell',
        payload: { command: quickCmd.trim() },
      });
      message.success('远程命令已下发，可进入完整详情页查看回显');
      setQuickCmd('');
    } finally {
      setSendingCmd(false);
    }
  };

  const minColWidth = SIZE_MIN_WIDTH[wallSize];
  const isCompact = wallSize === 'compact';

  return (
    <PageContainer
      title="仿真 PC 显示器设备墙"
      subTitle="16:10 现代极窄边框显示器矩阵 — 有桌面画面实时铺满呈现，锁屏/未抓拍自动优雅降级为高对比度数字基础信息屏"
      extra={[
        <Button
          key="list"
          icon={<UnorderedListOutlined />}
          onClick={() => history.push('/devices/list')}
        >
          切换台账列表
        </Button>,
        <Button key="refresh" icon={<ReloadOutlined />} loading={loading} onClick={() => loadWall()}>
          刷新墙面
        </Button>,
        access.canWallCapture && (
          <Button
            key="captureAll"
            type="primary"
            icon={<CameraOutlined />}
            loading={capturingAll}
            onClick={handleCaptureAll}
          >
            一键抓拍全墙画面
          </Button>
        ),
      ]}
    >
      {/* 巡检筛选与视图工具栏 */}
      <div
        style={{
          background: '#ffffff',
          border: '1px solid #e2e8f0',
          borderRadius: 12,
          padding: '12px 16px',
          marginBottom: 16,
          display: 'flex',
          flexWrap: 'wrap',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
        }}
      >
        <Space wrap size={8}>
          <Tag color="blue" style={{ padding: '3px 10px', borderRadius: 999, margin: 0 }}>
            总数 <b>{summary.total}</b>
          </Tag>
          <Tag color="green" style={{ padding: '3px 10px', borderRadius: 999, margin: 0 }}>
            在线 <b>{summary.online}</b>
          </Tag>
          <Tag color="purple" style={{ padding: '3px 10px', borderRadius: 999, margin: 0 }}>
            有画面 <b>{summary.withSnapshot}</b>
          </Tag>
          {summary.highLoad > 0 && (
            <Tag color="red" style={{ padding: '3px 10px', borderRadius: 999, margin: 0 }}>
              高负载 <b>{summary.highLoad}</b>
            </Tag>
          )}

          <Select
            allowClear
            placeholder="全部设备分组"
            style={{ width: 150 }}
            value={groupId}
            onChange={setGroupId}
            options={groups.map((g) => ({ label: g.name, value: g.id }))}
          />
          <Select
            style={{ width: 128 }}
            value={statusFilter}
            onChange={setStatusFilter}
            options={[
              { label: '全部电脑', value: 'all' },
              { label: '仅在线', value: 'online' },
              { label: '仅离线', value: 'offline' },
              { label: '仅实时画面', value: 'snapshot' },
              { label: '仅信息屏/锁屏', value: 'nosnapshot' },
            ]}
          />
          <Input.Search
            allowClear
            placeholder="搜索电脑名 / 资产号 / 保管人 / IP"
            style={{ width: 235 }}
            value={keyword}
            onChange={(e) => setKeyword(e.target.value)}
            onSearch={() => loadWall()}
          />
        </Space>

        <Space wrap size={10}>
          <Segmented
            value={wallSize}
            onChange={(v) => setWallSize(v as WallSize)}
            options={[
              { label: '紧凑巡检', value: 'compact' },
              { label: '标准屏幕', value: 'standard' },
              { label: '高清大屏', value: 'large' },
            ]}
          />
          <Select
            style={{ width: 124 }}
            value={pollSec}
            onChange={setPollSec}
            options={[
              { label: '手动刷新', value: 0 },
              { label: '30 秒轮询', value: 30 },
              { label: '60 秒轮询', value: 60 },
              { label: '5 分钟轮询', value: 300 },
            ]}
          />
          <Tooltip title="深色机房大屏主题">
            <Space size={4}>
              <BulbOutlined style={{ color: darkNoc ? '#facc15' : '#64748b' }} />
              <Switch
                size="small"
                checked={darkNoc}
                onChange={setDarkNoc}
                checkedChildren="深色"
                unCheckedChildren="浅色"
              />
            </Space>
          </Tooltip>
          <Tooltip title={isFullscreen ? '退出机房大屏全屏' : '进入深色机房全屏大屏模式'}>
            <Button
              icon={isFullscreen ? <FullscreenExitOutlined /> : <FullscreenOutlined />}
              onClick={handleToggleFullscreen}
            >
              {isFullscreen ? '退出全屏' : '大屏全屏'}
            </Button>
          </Tooltip>
        </Space>
      </div>

      {/* 16:10 仿真显示器平铺矩阵区 */}
      <div ref={stageRef} className={`pcm-wall-stage ${darkNoc ? 'is-dark' : 'is-light'}`}>
        {isFullscreen && (
          <div
            style={{
              display: 'flex',
              justifyContent: 'space-between',
              alignItems: 'center',
              marginBottom: 16,
              color: '#e2e8f0',
            }}
          >
            <Space size={12}>
              <DesktopOutlined style={{ color: '#38bdf8', fontSize: 18 }} />
              <span style={{ fontWeight: 700, fontSize: 16 }}>PCManager 机房实时巡检大屏</span>
              <Tag color="green">
                在线 {summary.online} / {summary.total}
              </Tag>
              <Tag color="blue">已获画面 {summary.withSnapshot}</Tag>
            </Space>
            <Space>
              {access.canWallCapture && (
                <Button
                  size="small"
                  type="primary"
                  icon={<CameraOutlined />}
                  loading={capturingAll}
                  onClick={handleCaptureAll}
                >
                  一键抓拍全墙
                </Button>
              )}
              <Button size="small" icon={<ReloadOutlined />} onClick={() => loadWall()}>
                刷新
              </Button>
              <Button
                size="small"
                icon={<FullscreenExitOutlined />}
                onClick={handleToggleFullscreen}
              >
                退出全屏
              </Button>
            </Space>
          </div>
        )}

        <Spin spinning={loading}>
          {visibleItems.length === 0 ? (
            <div style={{ padding: '72px 0' }}>
              <Empty
                description={
                  <span style={{ color: darkNoc ? '#94a3b8' : undefined }}>
                    当前筛选条件下暂无受管电脑
                  </span>
                }
              />
            </div>
          ) : (
            <div
              style={{
                display: 'grid',
                gridTemplateColumns: `repeat(auto-fill, minmax(${minColWidth}px, 1fr))`,
                gap: isCompact ? 16 : 22,
              }}
            >
              {visibleItems.map((dev) => {
                const assetCode = dev.mcmsAssetCode;
                const title = dev.deviceName || dev.machineName || dev.hostname;
                const custodian = dev.mcmsCustodianName || dev.userName;
                const isLocked = Boolean(dev.screenLocked);
                const showSnapshot = Boolean(
                  dev.hasSnapshot && !isLocked && !failedImages[dev.id],
                );
                const snapTime = dev.snapshotUpdatedAt;

                return (
                  <div key={dev.id} className="pcm-monitor-unit">
                    {/* 16:10 极窄边框显示器机身 */}
                    <div className={`pcm-monitor-bezel ${dev.online ? '' : 'is-offline'}`}>
                      <div className="pcm-monitor-cam" />

                      <div className="pcm-monitor-screen">
                        {/* 悬停快捷操作条 */}
                        <div className="pcm-monitor-hover-actions">
                          {access.canWallCapture && (
                            <Tooltip title="单机立即抓拍最新桌面">
                              <Button
                                size="small"
                                type="primary"
                                ghost
                                loading={capturingId === dev.id}
                                disabled={!dev.online}
                                icon={<CameraOutlined />}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  handleCaptureSingle(dev);
                                }}
                              >
                                抓拍
                              </Button>
                            </Tooltip>
                          )}
                          {access.canRemoteObserve && (
                            <Tooltip title="进入实时远程桌面控制台">
                              <Button
                                size="small"
                                type="primary"
                                icon={<DesktopOutlined />}
                                disabled={!dev.online}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  history.push(`/remote/desktop/${dev.id}`);
                                }}
                              >
                                远控
                              </Button>
                            </Tooltip>
                          )}
                          <Tooltip title="打开设备详情抽屉">
                            <Button
                              size="small"
                              icon={<EyeOutlined />}
                              onClick={(e) => {
                                e.stopPropagation();
                                openDeviceDrawer(dev);
                              }}
                            >
                              详情
                            </Button>
                          </Tooltip>
                        </div>

                        {showSnapshot ? (
                          /* ================= 视图 A：真实桌面缩略图 ================= */
                          <div
                            style={{
                              position: 'relative',
                              width: '100%',
                              height: '100%',
                              cursor: 'pointer',
                            }}
                            onClick={() => openDeviceDrawer(dev)}
                          >
                            <img
                              src={buildDeviceSnapshotUrl(dev, bustTick)}
                              alt={title}
                              onError={() =>
                                setFailedImages((prev) => ({ ...prev, [dev.id]: true }))
                              }
                              style={{
                                width: '100%',
                                height: '100%',
                                objectFit: 'cover',
                                display: 'block',
                                filter: dev.online ? 'none' : 'grayscale(45%) brightness(0.8)',
                              }}
                            />

                            {/* 顶部极细状态胶囊 */}
                            <div className="pcm-screen-pill">
                              <Space size={5} style={{ minWidth: 0, overflow: 'hidden' }}>
                                <span
                                  className={dev.online ? 'pcm-online-dot' : 'pcm-offline-dot'}
                                />
                                {assetCode && (
                                  <span
                                    className="pcm-mono"
                                    style={{
                                      color: '#93c5fd',
                                      background: 'rgba(37, 99, 235, 0.38)',
                                      padding: '0 5px',
                                      borderRadius: 4,
                                      fontSize: 10,
                                      fontWeight: 600,
                                      flexShrink: 0,
                                    }}
                                  >
                                    {assetCode}
                                  </span>
                                )}
                                <span
                                  style={{
                                    color: '#f8fafc',
                                    fontWeight: 600,
                                    overflow: 'hidden',
                                    textOverflow: 'ellipsis',
                                    whiteSpace: 'nowrap',
                                  }}
                                >
                                  {title}
                                </span>
                              </Space>
                              <span style={{ color: '#cbd5e1', fontSize: 10, flexShrink: 0 }}>
                                {!dev.online
                                  ? '离线快照'
                                  : snapTime
                                  ? formatRelativeTime(snapTime)
                                  : '实时'}
                              </span>
                            </div>

                            {/* 底部磨砂硬件速览栏 */}
                            <div
                              style={{
                                position: 'absolute',
                                left: 6,
                                right: 6,
                                bottom: 6,
                                padding: '4px 8px',
                                borderRadius: 7,
                                background: 'rgba(9, 14, 26, 0.78)',
                                backdropFilter: 'blur(8px)',
                                border: '1px solid rgba(148, 163, 184, 0.2)',
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'space-between',
                                fontSize: 10.5,
                                color: '#cbd5e1',
                              }}
                            >
                              <Space size={6} style={{ minWidth: 0 }}>
                                {custodian && (
                                  <span style={{ color: '#e2e8f0' }}>
                                    <UserOutlined style={{ marginRight: 3, color: '#38bdf8' }} />
                                    {custodian}
                                  </span>
                                )}
                                <span className="pcm-mono" style={{ color: '#94a3b8' }}>
                                  {dev.localIp || dev.publicIp || '-'}
                                </span>
                              </Space>
                              <Space size={6} className="pcm-mono" style={{ fontSize: 10 }}>
                                <span style={{ color: metricColor(dev.cpuPercent) }}>
                                  CPU {Math.round(dev.cpuPercent ?? 0)}%
                                </span>
                                <span style={{ color: metricColor(dev.memoryPercent) }}>
                                  MEM {Math.round(dev.memoryPercent ?? 0)}%
                                </span>
                                {(dev.wxAccountCount ?? 0) > 0 && (
                                  <span style={{ color: '#4ade80' }}>
                                    <WechatOutlined /> {dev.wxAccountCount}
                                  </span>
                                )}
                              </Space>
                            </div>
                          </div>
                        ) : (
                          /* ================= 视图 B：高对比度数字基础信息屏（无截图/锁屏/离线降级） ================= */
                          <div
                            onClick={() => openDeviceDrawer(dev)}
                            style={{
                              flex: 1,
                              padding: isCompact ? '8px 10px' : '11px 13px',
                              display: 'flex',
                              flexDirection: 'column',
                              justifyContent: 'space-between',
                              cursor: 'pointer',
                              background: dev.online
                                ? 'linear-gradient(150deg, #0b1426 0%, #101f3a 55%, #0a1324 100%)'
                                : 'linear-gradient(150deg, #111827 0%, #172033 60%, #0f172a 100%)',
                            }}
                          >
                            {/* 第一行：大字 MCMS 资产号 + 当前状态徽章 */}
                            <div
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'space-between',
                                gap: 6,
                              }}
                            >
                              <span
                                className="pcm-mono"
                                style={{
                                  fontSize: isCompact ? 13 : 16,
                                  fontWeight: 700,
                                  letterSpacing: 0.4,
                                  color: assetCode ? '#60a5fa' : '#94a3b8',
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                  whiteSpace: 'nowrap',
                                }}
                              >
                                {assetCode || '未绑定资产号'}
                              </span>
                              <span
                                style={{
                                  display: 'inline-flex',
                                  alignItems: 'center',
                                  gap: 5,
                                  fontSize: 10,
                                  fontWeight: 600,
                                  padding: '2px 7px',
                                  borderRadius: 999,
                                  flexShrink: 0,
                                  background: !dev.online
                                    ? 'rgba(100, 116, 139, 0.25)'
                                    : isLocked
                                    ? 'rgba(245, 158, 11, 0.22)'
                                    : 'rgba(34, 197, 94, 0.2)',
                                  color: !dev.online
                                    ? '#94a3b8'
                                    : isLocked
                                    ? '#fbbf24'
                                    : '#4ade80',
                                  border: `1px solid ${
                                    !dev.online
                                      ? 'rgba(148, 163, 184, 0.28)'
                                      : isLocked
                                      ? 'rgba(245, 158, 11, 0.42)'
                                      : 'rgba(34, 197, 94, 0.4)'
                                  }`,
                                }}
                              >
                                <span
                                  className={
                                    !dev.online
                                      ? 'pcm-offline-dot'
                                      : isLocked
                                      ? 'pcm-locked-dot'
                                      : 'pcm-online-dot'
                                  }
                                />
                                {!dev.online ? '离线' : isLocked ? '已锁屏' : '在线待抓拍'}
                              </span>
                            </div>

                            {/* 第二行：电脑名、保管人与分组 */}
                            <div>
                              <div
                                style={{
                                  fontWeight: 700,
                                  fontSize: isCompact ? 12.5 : 14,
                                  color: '#f8fafc',
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                  whiteSpace: 'nowrap',
                                }}
                              >
                                {title}
                              </div>
                              <div
                                style={{
                                  fontSize: isCompact ? 10 : 11,
                                  color: '#94a3b8',
                                  marginTop: 1,
                                  display: 'flex',
                                  alignItems: 'center',
                                  gap: 8,
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                  whiteSpace: 'nowrap',
                                }}
                              >
                                <span>
                                  <UserOutlined style={{ marginRight: 3, color: '#38bdf8' }} />
                                  {custodian || '未分配保管人'}
                                </span>
                                {dev.groupName && (
                                  <span style={{ color: '#64748b' }}>· {dev.groupName}</span>
                                )}
                              </div>
                            </div>

                            {/* 第三区：CPU / 内存 / C盘 紧凑资源进度条 */}
                            <div
                              style={{
                                background: 'rgba(15, 23, 42, 0.56)',
                                border: '1px solid rgba(148, 163, 184, 0.14)',
                                borderRadius: 7,
                                padding: isCompact ? '5px 7px' : '6px 9px',
                                display: 'flex',
                                flexDirection: 'column',
                                gap: isCompact ? 3 : 4,
                              }}
                            >
                              <MetricMiniBar label="CPU" value={dev.cpuPercent} compact={isCompact} />
                              <MetricMiniBar
                                label="内存"
                                value={dev.memoryPercent}
                                compact={isCompact}
                              />
                              <MetricMiniBar
                                label="C盘"
                                value={dev.diskCPercent}
                                compact={isCompact}
                              />
                            </div>

                            {/* 第四区：内网/公网 IP 与归属地 + OS & 微信徽章 */}
                            <div
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'space-between',
                                gap: 6,
                                fontSize: isCompact ? 9.5 : 10.5,
                                color: '#94a3b8',
                              }}
                            >
                              <div
                                style={{
                                  minWidth: 0,
                                  overflow: 'hidden',
                                  textOverflow: 'ellipsis',
                                  whiteSpace: 'nowrap',
                                }}
                                title={`内网 ${dev.localIp || '-'} / 公网 ${dev.publicIp || '-'} ${dev.ipLocation || ''}`}
                              >
                                <GlobalOutlined style={{ color: '#38bdf8', marginRight: 4 }} />
                                <span className="pcm-mono" style={{ color: '#cbd5e1' }}>
                                  {dev.localIp || dev.publicIp || '-'}
                                </span>
                                {dev.ipLocation && !isCompact && (
                                  <span style={{ marginLeft: 5, color: '#64748b' }}>
                                    {dev.ipLocation}
                                  </span>
                                )}
                              </div>

                              <Space size={6} style={{ flexShrink: 0 }}>
                                {!isCompact && (
                                  <span style={{ color: '#94a3b8' }}>
                                    <WindowsOutlined style={{ marginRight: 3, color: '#60a5fa' }} />
                                    {(dev.os || 'Windows').replace('Microsoft ', '').slice(0, 12)}
                                  </span>
                                )}
                                <span
                                  style={{
                                    color: (dev.wxAccountCount ?? 0) > 0 ? '#4ade80' : '#64748b',
                                    background: 'rgba(15, 23, 42, 0.65)',
                                    padding: '1px 5px',
                                    borderRadius: 4,
                                    border: '1px solid rgba(148, 163, 184, 0.16)',
                                  }}
                                >
                                  <WechatOutlined style={{ marginRight: 3 }} />
                                  {dev.wxAccountCount ?? 0}
                                </span>
                              </Space>
                            </div>
                          </div>
                        )}
                      </div>

                      {/* 底部显示器下巴：客户端版本 + 电源 LED */}
                      <div className="pcm-monitor-chin">
                        <span className="pcm-mono">{dev.clientVersion || 'PCManager'}</span>
                        <span
                          className={`pcm-power-led ${
                            !dev.online ? 'is-offline' : isLocked ? 'is-locked' : 'is-online'
                          }`}
                        />
                      </div>
                    </div>

                    {/* 金属显示器支架与底座 */}
                    <div className="pcm-monitor-neck" />
                    <div className="pcm-monitor-base" />
                  </div>
                );
              })}
            </div>
          )}
        </Spin>
      </div>

      {/* 设备详情快速抽屉 */}
      <Drawer
        title={
          <Space>
            <Badge status={activeDevice?.online ? 'success' : 'default'} />
            <span>
              {activeDevice?.deviceName ||
                activeDevice?.machineName ||
                activeDevice?.hostname ||
                '电脑详情'}
            </span>
            {activeDevice?.mcmsAssetCode && (
              <Tag color="blue" className="pcm-mono">
                {activeDevice.mcmsAssetCode}
              </Tag>
            )}
          </Space>
        }
        width={620}
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        destroyOnClose
        extra={
          activeDevice && (
            <Space>
              {access.canRemoteObserve && (
                <Button
                  type="primary"
                  size="small"
                  icon={<DesktopOutlined />}
                  disabled={!activeDevice.online}
                  onClick={() => history.push(`/remote/desktop/${activeDevice.id}`)}
                >
                  远程桌面
                </Button>
              )}
              <Button
                size="small"
                onClick={() => history.push(`/devices/detail/${activeDevice.id}`)}
              >
                进入完整详情页
              </Button>
            </Space>
          )
        }
      >
        <Spin spinning={drawerLoading}>
          {activeDevice && (
            <Space direction="vertical" size={16} style={{ width: '100%' }}>
              {activeDevice.hasSnapshot && (
                <div
                  style={{
                    borderRadius: 10,
                    overflow: 'hidden',
                    border: '1px solid #e2e8f0',
                    background: '#0b1120',
                  }}
                >
                  <img
                    src={buildDeviceSnapshotUrl(activeDevice, bustTick)}
                    alt={activeDevice.hostname}
                    style={{
                      width: '100%',
                      maxHeight: 280,
                      objectFit: 'contain',
                      display: 'block',
                    }}
                  />
                </div>
              )}

              <Descriptions bordered size="small" column={2}>
                <Descriptions.Item label="主机名">
                  {activeDevice.machineName || activeDevice.hostname}
                </Descriptions.Item>
                <Descriptions.Item label="运行状态">
                  {!activeDevice.online ? (
                    <Tag>离线</Tag>
                  ) : activeDevice.screenLocked ? (
                    <Tag color="orange" icon={<LockOutlined />}>
                      已锁屏
                    </Tag>
                  ) : (
                    <Tag color="green">在线运行</Tag>
                  )}
                </Descriptions.Item>
                <Descriptions.Item label="所属分组">
                  {activeDevice.groupName || '未分组'}
                </Descriptions.Item>
                <Descriptions.Item label="保管人 / 登录用户">
                  {activeDevice.mcmsCustodianName || activeDevice.userName || '-'}
                </Descriptions.Item>
                <Descriptions.Item label="操作系统" span={2}>
                  {activeDevice.os || '-'} {activeDevice.osVersion || ''} (
                  {activeDevice.arch || 'amd64'})
                </Descriptions.Item>
                <Descriptions.Item label="处理器" span={2}>
                  {activeDevice.cpu || '-'}
                </Descriptions.Item>
                <Descriptions.Item label="内存规格">{activeDevice.memory || '-'}</Descriptions.Item>
                <Descriptions.Item label="C 盘剩余空间">
                  {formatGb(activeDevice.diskCFreeGb)}
                </Descriptions.Item>
                <Descriptions.Item label="内网 IP">
                  <span className="pcm-mono">{activeDevice.localIp || '-'}</span>
                </Descriptions.Item>
                <Descriptions.Item label="公网 IP">
                  <span className="pcm-mono">{activeDevice.publicIp || '-'}</span>
                  {activeDevice.ipLocation ? ` (${activeDevice.ipLocation})` : ''}
                </Descriptions.Item>
                <Descriptions.Item label="KMS 激活">
                  <Tag color={KMS_STATUS_MAP[activeDevice.kmsStatus || 'unknown']?.color}>
                    {KMS_STATUS_MAP[activeDevice.kmsStatus || 'unknown']?.text ||
                      activeDevice.kmsStatus ||
                      '未知'}
                  </Tag>
                </Descriptions.Item>
                <Descriptions.Item label="MCMS 状态">
                  {activeDevice.mcmsAssetCode ? (
                    <Tag
                      color={MCMS_STATUS_MAP[activeDevice.mcmsAssetStatus || '']?.color || 'blue'}
                    >
                      {activeDevice.mcmsAssetCode} ·{' '}
                      {MCMS_STATUS_MAP[activeDevice.mcmsAssetStatus || '']?.text ||
                        activeDevice.mcmsAssetStatus ||
                        '已关联'}
                    </Tag>
                  ) : (
                    '未关联'
                  )}
                </Descriptions.Item>
                <Descriptions.Item label="受管微信号数">
                  <Tag color="green" icon={<WechatOutlined />}>
                    {activeDevice.wxAccountCount ?? 0} 个
                  </Tag>
                </Descriptions.Item>
                <Descriptions.Item label="最近在线">
                  {formatTime(activeDevice.lastOnlineAt || activeDevice.lastReportAt)}
                </Descriptions.Item>
              </Descriptions>

              <div>
                <div style={{ fontWeight: 600, marginBottom: 8 }}>实时资源使用率</div>
                <Space direction="vertical" style={{ width: '100%' }} size={6}>
                  <div>
                    <span>CPU 负载</span>
                    <Progress
                      percent={Math.round(activeDevice.cpuPercent ?? 0)}
                      strokeColor={metricColor(activeDevice.cpuPercent)}
                      size="small"
                    />
                  </div>
                  <div>
                    <span>内存占用</span>
                    <Progress
                      percent={Math.round(activeDevice.memoryPercent ?? 0)}
                      strokeColor={metricColor(activeDevice.memoryPercent)}
                      size="small"
                    />
                  </div>
                  <div>
                    <span>系统盘 (C:) 使用率</span>
                    <Progress
                      percent={Math.round(activeDevice.diskCPercent ?? 0)}
                      strokeColor={metricColor(activeDevice.diskCPercent)}
                      size="small"
                    />
                  </div>
                </Space>
              </div>

              {access.canDeviceCommand && (
                <>
                  <Divider style={{ margin: '6px 0' }} />
                  <div>
                    <div style={{ fontWeight: 600, marginBottom: 8 }}>快速下发远程命令</div>
                    <Space.Compact style={{ width: '100%' }}>
                      <Input
                        placeholder="输入 PowerShell / CMD 命令（如 systeminfo | findstr OS）"
                        value={quickCmd}
                        onChange={(e) => setQuickCmd(e.target.value)}
                        onPressEnter={handleRunQuickCmd}
                        disabled={!activeDevice.online}
                      />
                      <Button
                        type="primary"
                        icon={<SendOutlined />}
                        loading={sendingCmd}
                        disabled={!activeDevice.online || !quickCmd.trim()}
                        onClick={handleRunQuickCmd}
                      >
                        执行
                      </Button>
                    </Space.Compact>
                  </div>
                </>
              )}
            </Space>
          )}
        </Spin>
      </Drawer>
    </PageContainer>
  );
};

export default DeviceWallPage;

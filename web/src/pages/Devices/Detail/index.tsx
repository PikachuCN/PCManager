import {
  ArrowLeftOutlined,
  CameraOutlined,
  CodeOutlined,
  DatabaseOutlined,
  DesktopOutlined,
  GlobalOutlined,
  HddOutlined,
  ReloadOutlined,
  SendOutlined,
  WechatOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard, ProTable } from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { history, useAccess, useParams } from '@umijs/max';
import {
  Badge,
  Button,
  Col,
  Descriptions,
  Empty,
  Input,
  Modal,
  Progress,
  Row,
  Space,
  Spin,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from 'antd';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  buildDeviceSnapshotUrl,
  captureDeviceSnapshot,
  getDeviceById,
  listDeviceCommands,
  sendDeviceCommand,
} from '@/services/device';
import {
  formatGb,
  formatTime,
  KMS_STATUS_MAP,
  MCMS_STATUS_MAP,
  metricColor,
} from '@/utils/format';
import NetDiagnosePanel from './NetDiagnosePanel';

const QUICK_COMMANDS = [
  { label: '查询系统与补丁', action: 'exec_shell', command: 'systeminfo | findstr /B /C:"OS"' },
  { label: '查询网络配置', action: 'exec_shell', command: 'ipconfig /all' },
  {
    label: '查询 Windows 激活',
    action: 'exec_shell',
    command: 'cscript //nologo C:\\Windows\\System32\\slmgr.vbs /xpr',
  },
  { label: '触发微信联系人同步', action: 'wx_sync_contacts', command: '' },
  { label: '抓拍最新桌面快照', action: 'capture_snapshot', command: '' },
];

const DeviceDetailPage: React.FC = () => {
  const { id } = useParams<{ id: string }>();
  const access = useAccess();
  const cmdActionRef = useRef<ActionType>();

  const [device, setDevice] = useState<API.Device | null>(null);
  const [loading, setLoading] = useState(true);
  const [capturing, setCapturing] = useState(false);
  const [bustTick, setBustTick] = useState(() => Date.now());

  const [cmdInput, setCmdInput] = useState('');
  const [sendingCmd, setSendingCmd] = useState(false);
  const [outputModal, setOutputModal] = useState<API.DeviceCommand | null>(null);

  const loadDevice = useCallback(async () => {
    if (!id) return;
    setLoading(true);
    try {
      const data = await getDeviceById(id);
      setDevice(data);
      setBustTick(Date.now());
    } finally {
      setLoading(false);
    }
  }, [id]);

  useEffect(() => {
    loadDevice();
  }, [loadDevice]);

  const parsedDisks: API.DiskVolume[] = useMemo(() => {
    if (!device) return [];
    if (device.disksJson) {
      try {
        const arr = JSON.parse(device.disksJson);
        if (Array.isArray(arr) && arr.length > 0) {
          return arr.map((item: any, idx: number) => ({
            drive: item.drive || item.mount || item.letter || `Disk ${idx + 1}`,
            label: item.label || item.model || '-',
            totalGb: item.totalGb ?? item.total ?? 0,
            freeGb: item.freeGb ?? item.free ?? 0,
            usagePercent:
              item.usagePercent ??
              (item.totalGb > 0
                ? Math.round(((item.totalGb - (item.freeGb ?? 0)) / item.totalGb) * 100)
                : 0),
          }));
        }
      } catch {
        // 忽略非法 JSON
      }
    }
    if (device.diskCPercent != null || device.diskCFreeGb != null) {
      return [
        {
          drive: 'C:',
          label: '系统盘',
          freeGb: device.diskCFreeGb ?? 0,
          usagePercent: device.diskCPercent ?? 0,
        },
      ];
    }
    return [];
  }, [device]);

  const handleCapture = async () => {
    if (!id) return;
    setCapturing(true);
    try {
      await captureDeviceSnapshot(id);
      message.success('已完成即时桌面抓拍');
      await loadDevice();
    } finally {
      setCapturing(false);
    }
  };

  const handleSendCmd = async (action = 'exec_shell', command?: string) => {
    if (!id) return;
    const text = (command ?? cmdInput).trim();
    if (action === 'exec_shell' && !text) {
      message.warning('请输入要执行的命令');
      return;
    }
    setSendingCmd(true);
    try {
      const res = await sendDeviceCommand(id, {
        action,
        payload: text ? { command: text } : undefined,
        wait: true,
      });
      if (res?.command?.status === 'success') {
        message.success('远程命令执行成功');
      } else if (res?.dispatched) {
        message.info('远程命令已下发至受管电脑');
      } else {
        message.warning('设备当前离线，命令已入队');
      }
      if (command === undefined) setCmdInput('');
      cmdActionRef.current?.reload();
    } finally {
      setSendingCmd(false);
    }
  };

  const cmdColumns: ProColumns<API.DeviceCommand>[] = [
    { title: 'ID', dataIndex: 'id', width: 70 },
    {
      title: '动作类型',
      dataIndex: 'action',
      width: 150,
      render: (v) => (
        <Tag color="blue" className="pcm-mono">
          {String(v)}
        </Tag>
      ),
    },
    {
      title: '下发载荷 / 命令',
      dataIndex: 'payload',
      ellipsis: true,
      render: (v) => <span className="pcm-mono">{String(v || '-')}</span>,
    },
    {
      title: '执行状态',
      dataIndex: 'status',
      width: 105,
      render: (_, r) => {
        const map: Record<string, { text: string; color: string }> = {
          pending: { text: '排队中', color: 'default' },
          dispatched: { text: '已下发', color: 'processing' },
          success: { text: '成功', color: 'green' },
          failed: { text: '失败', color: 'red' },
          timeout: { text: '超时', color: 'orange' },
        };
        const st = map[r.status] || { text: r.status, color: 'default' };
        return <Tag color={st.color}>{st.text}</Tag>;
      },
    },
    { title: '操作人', dataIndex: 'createdBy', width: 110 },
    {
      title: '下发时间',
      dataIndex: 'createdAt',
      width: 165,
      render: (_, r) => formatTime(r.createdAt),
    },
    {
      title: '输出回显',
      valueType: 'option',
      width: 100,
      render: (_, r) => [
        <Button key="view" type="link" size="small" onClick={() => setOutputModal(r)}>
          查看输出
        </Button>,
      ],
    },
  ];

  const kmsMeta = KMS_STATUS_MAP[device?.kmsStatus || 'unknown'] || KMS_STATUS_MAP.unknown;
  const mcmsMeta = MCMS_STATUS_MAP[device?.mcmsAssetStatus || ''] || {
    text: device?.mcmsAssetStatus || '已关联',
    color: 'blue',
  };

  return (
    <PageContainer
      title={
        <Space>
          <Button
            type="text"
            icon={<ArrowLeftOutlined />}
            onClick={() => history.push('/devices/list')}
          />
          <Badge status={device?.online ? 'success' : 'default'} />
          <span>
            {device?.deviceName || device?.machineName || device?.hostname || `电脑 #${id}`}
          </span>
          {device?.mcmsAssetCode && (
            <Tag color="geekblue" className="pcm-mono">
              {device.mcmsAssetCode}
            </Tag>
          )}
        </Space>
      }
      subTitle={
        device
          ? `HardwareUUID: ${device.hardwareUuid} · 客户端 ${device.clientVersion || '-'}`
          : undefined
      }
      extra={[
        <Button key="refresh" icon={<ReloadOutlined />} loading={loading} onClick={loadDevice}>
          刷新
        </Button>,
        access.canWallCapture && (
          <Button
            key="snap"
            icon={<CameraOutlined />}
            loading={capturing}
            disabled={!device?.online}
            onClick={handleCapture}
          >
            立即抓拍桌面
          </Button>
        ),
        access.canRemoteObserve && (
          <Button
            key="remote"
            type="primary"
            icon={<DesktopOutlined />}
            disabled={!device?.online}
            onClick={() => history.push(`/remote/desktop/${id}`)}
          >
            实时远程桌面
          </Button>
        ),
      ]}
    >
      <Spin spinning={loading}>
        {!device ? (
          <Empty description="未找到该电脑设备或无权限访问" />
        ) : (
          <Tabs
            type="card"
            items={[
              {
                key: 'hardware',
                label: '硬件规格与 MCMS 资产卡',
                children: (
                  <Row gutter={[16, 16]}>
                    <Col xs={24} lg={15}>
                      <ProCard title="主机与硬件详细档案" bordered style={{ marginBottom: 16 }}>
                        <Descriptions bordered size="small" column={{ xs: 1, sm: 2 }}>
                          <Descriptions.Item label="主机名">
                            {device.machineName || device.hostname}
                          </Descriptions.Item>
                          <Descriptions.Item label="显示名称">
                            {device.deviceName || '-'}
                          </Descriptions.Item>
                          <Descriptions.Item label="所属分组">
                            {device.groupName ? (
                              <Tag color="blue">{device.groupName}</Tag>
                            ) : (
                              '未分组'
                            )}
                          </Descriptions.Item>
                          <Descriptions.Item label="当前登录用户">
                            {device.userName || '-'}
                          </Descriptions.Item>
                          <Descriptions.Item label="主板 / BIOS" span={2}>
                            {[device.motherboard, device.bios].filter(Boolean).join(' · ') || '-'}
                          </Descriptions.Item>
                          <Descriptions.Item label="主板/整机序列号 (SN)">
                            <Typography.Text copyable={!!device.serialNumber} className="pcm-mono">
                              {device.serialNumber || '-'}
                            </Typography.Text>
                          </Descriptions.Item>
                          <Descriptions.Item label="硬件指纹 (HardwareUUID)">
                            <Typography.Text copyable className="pcm-mono">
                              {device.hardwareUuid}
                            </Typography.Text>
                          </Descriptions.Item>
                          <Descriptions.Item label="处理器 (CPU)" span={2}>
                            {device.cpu || '-'}
                          </Descriptions.Item>
                          <Descriptions.Item label="内存规格">{device.memory || '-'}</Descriptions.Item>
                          <Descriptions.Item label="显卡 (GPU)">{device.gpu || '-'}</Descriptions.Item>
                          <Descriptions.Item label="操作系统" span={2}>
                            {device.os || '-'} {device.osVersion || ''} ({device.arch || 'amd64'})
                          </Descriptions.Item>
                          <Descriptions.Item label="Windows KMS 状态">
                            <Tag color={kmsMeta.color}>{kmsMeta.text}</Tag>
                          </Descriptions.Item>
                          <Descriptions.Item label="OTA 通道">
                            <Tag color="blue">{device.otaChannel || 'stable'}</Tag>
                          </Descriptions.Item>
                          <Descriptions.Item label="内网 IP / MAC">
                            <span className="pcm-mono">
                              {device.localIp || '-'} {device.mac ? `(${device.mac})` : ''}
                            </span>
                          </Descriptions.Item>
                          <Descriptions.Item label="公网出口 IP">
                            <span className="pcm-mono">{device.publicIp || '-'}</span>
                            {device.ipLocation ? ` · ${device.ipLocation}` : ''}
                          </Descriptions.Item>
                          <Descriptions.Item label="显示器数">
                            {device.monitorCount || 1} 屏
                          </Descriptions.Item>
                          <Descriptions.Item label="最近本地备份">
                            {device.lastBackup || '暂无记录'}
                          </Descriptions.Item>
                        </Descriptions>
                      </ProCard>

                      <ProCard
                        title={
                          <Space>
                            <HddOutlined />
                            <span>磁盘分区容量清单</span>
                          </Space>
                        }
                        bordered
                      >
                        <Table<API.DiskVolume>
                          size="small"
                          rowKey="drive"
                          pagination={false}
                          dataSource={parsedDisks}
                          columns={[
                            {
                              title: '盘符',
                              dataIndex: 'drive',
                              width: 80,
                              render: (v) => <b>{v}</b>,
                            },
                            {
                              title: '卷标',
                              dataIndex: 'label',
                              width: 120,
                              render: (v) => v || '-',
                            },
                            {
                              title: '总容量',
                              dataIndex: 'totalGb',
                              width: 110,
                              render: (v) => formatGb(v),
                            },
                            {
                              title: '可用空间',
                              dataIndex: 'freeGb',
                              width: 110,
                              render: (v) => formatGb(v),
                            },
                            {
                              title: '占用率',
                              dataIndex: 'usagePercent',
                              render: (v: number) => (
                                <Progress
                                  percent={Math.round(v ?? 0)}
                                  size="small"
                                  strokeColor={metricColor(v)}
                                />
                              ),
                            },
                          ]}
                        />
                      </ProCard>
                    </Col>

                    <Col xs={24} lg={9}>
                      {/* 最新桌面预览 */}
                      <ProCard title="最新桌面快照" bordered style={{ marginBottom: 16 }}>
                        {device.hasSnapshot ? (
                          <div>
                            <img
                              src={buildDeviceSnapshotUrl(device, bustTick)}
                              alt={device.hostname}
                              style={{
                                width: '100%',
                                borderRadius: 8,
                                border: '1px solid #e2e8f0',
                                display: 'block',
                              }}
                            />
                            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
                              抓拍时间：{formatTime(device.snapshotUpdatedAt)}
                            </div>
                          </div>
                        ) : (
                          <Empty description="暂无快照，点击右上角「立即抓拍桌面」获取" />
                        )}
                      </ProCard>

                      {/* 实时资源水表 */}
                      <ProCard title="实时性能指标" bordered style={{ marginBottom: 16 }}>
                        <Space direction="vertical" style={{ width: '100%' }} size={10}>
                          <div>
                            <div
                              style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                fontSize: 12,
                              }}
                            >
                              <span>CPU 使用率</span>
                              <b className="pcm-mono">{Math.round(device.cpuPercent ?? 0)}%</b>
                            </div>
                            <Progress
                              percent={Math.round(device.cpuPercent ?? 0)}
                              showInfo={false}
                              strokeColor={metricColor(device.cpuPercent)}
                            />
                          </div>
                          <div>
                            <div
                              style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                fontSize: 12,
                              }}
                            >
                              <span>内存占用 ({device.memory || '-'})</span>
                              <b className="pcm-mono">{Math.round(device.memoryPercent ?? 0)}%</b>
                            </div>
                            <Progress
                              percent={Math.round(device.memoryPercent ?? 0)}
                              showInfo={false}
                              strokeColor={metricColor(device.memoryPercent)}
                            />
                          </div>
                          <div>
                            <div
                              style={{
                                display: 'flex',
                                justifyContent: 'space-between',
                                fontSize: 12,
                              }}
                            >
                              <span>
                                系统盘 (C:) 占用（剩余 {formatGb(device.diskCFreeGb)}）
                              </span>
                              <b className="pcm-mono">{Math.round(device.diskCPercent ?? 0)}%</b>
                            </div>
                            <Progress
                              percent={Math.round(device.diskCPercent ?? 0)}
                              showInfo={false}
                              strokeColor={metricColor(device.diskCPercent)}
                            />
                          </div>
                        </Space>
                      </ProCard>

                      {/* MCMS V5 固定资产卡片 */}
                      <ProCard
                        title={
                          <Space>
                            <DatabaseOutlined style={{ color: '#1677ff' }} />
                            <span>MCMS V5 固定资产台账</span>
                          </Space>
                        }
                        bordered
                        extra={<a onClick={() => history.push('/integration/mcms')}>对账中心</a>}
                      >
                        {device.mcmsAssetCode ? (
                          <Descriptions size="small" column={1} bordered>
                            <Descriptions.Item label="固定资产编号">
                              <Typography.Text copyable className="pcm-mono">
                                {device.mcmsAssetCode}
                              </Typography.Text>
                            </Descriptions.Item>
                            <Descriptions.Item label="资产状态">
                              <Tag color={mcmsMeta.color}>{mcmsMeta.text}</Tag>
                            </Descriptions.Item>
                            <Descriptions.Item label="领用/保管人">
                              {device.mcmsCustodianName || '-'}
                            </Descriptions.Item>
                            <Descriptions.Item label="存放职场/位置">
                              {device.mcmsLocation || '-'}
                            </Descriptions.Item>
                            <Descriptions.Item label="最近对账时间">
                              {formatTime(device.mcmsSyncedAt)}
                            </Descriptions.Item>
                          </Descriptions>
                        ) : (
                          <Empty
                            image={Empty.PRESENTED_IMAGE_SIMPLE}
                            description="尚未匹配 MCMS V5 FixedAsset 台账"
                          />
                        )}
                      </ProCard>
                    </Col>
                  </Row>
                ),
              },
              {
                key: 'net-diagnose',
                label: (
                  <Space size={6}>
                    <GlobalOutlined />
                    <span>网络诊断与测速</span>
                  </Space>
                ),
                children: (
                  <NetDiagnosePanel
                    device={device}
                    onAfterRun={() => cmdActionRef.current?.reload()}
                  />
                ),
              },
              {
                key: 'commands',
                label: (
                  <Space size={6}>
                    <CodeOutlined />
                    <span>远程命令与执行历史</span>
                  </Space>
                ),
                children: (
                  <Space direction="vertical" size={16} style={{ width: '100%' }}>
                    {access.canDeviceCommand && (
                      <ProCard title="下发远程运维命令" bordered>
                        <Space wrap style={{ marginBottom: 12 }}>
                          {QUICK_COMMANDS.map((q) => (
                            <Button
                              key={q.label}
                              size="small"
                              disabled={!device.online}
                              onClick={() => handleSendCmd(q.action, q.command)}
                            >
                              {q.label}
                            </Button>
                          ))}
                        </Space>
                        <Space.Compact style={{ width: '100%' }}>
                          <Input
                            className="pcm-mono"
                            placeholder="输入 PowerShell 或 CMD 命令，按回车下发执行..."
                            value={cmdInput}
                            onChange={(e) => setCmdInput(e.target.value)}
                            onPressEnter={() => handleSendCmd('exec_shell')}
                            disabled={!device.online}
                          />
                          <Button
                            type="primary"
                            icon={<SendOutlined />}
                            loading={sendingCmd}
                            disabled={!device.online}
                            onClick={() => handleSendCmd('exec_shell')}
                          >
                            立即执行
                          </Button>
                        </Space.Compact>
                      </ProCard>
                    )}

                    <ProTable<API.DeviceCommand>
                      headerTitle="命令执行历史（最新倒序）"
                      actionRef={cmdActionRef}
                      rowKey="id"
                      search={false}
                      request={async (params) => {
                        const res = await listDeviceCommands(id!, {
                          page: params.current || 1,
                          pageSize: params.pageSize || 15,
                        });
                        const { items, total } = normalizePageData<API.DeviceCommand>(res);
                        return { data: items, total, success: true };
                      }}
                      columns={cmdColumns}
                      pagination={{ defaultPageSize: 15 }}
                    />
                  </Space>
                ),
              },
              {
                key: 'wechat',
                label: (
                  <Space size={6}>
                    <WechatOutlined />
                    <span>本机受管微信号 ({device.wxAccounts?.length ?? device.wxAccountCount ?? 0})</span>
                  </Space>
                ),
                children: (
                  <ProCard
                    bordered
                    extra={
                      <Space>
                        <Button size="small" onClick={() => history.push('/wechat/accounts')}>
                          全部受管微信号
                        </Button>
                        <Button
                          size="small"
                          type="primary"
                          onClick={() => history.push('/wechat/contacts')}
                        >
                          进入去重客户库
                        </Button>
                      </Space>
                    }
                  >
                    <Table<API.WxAccount>
                      size="small"
                      rowKey="id"
                      pagination={false}
                      dataSource={device.wxAccounts || []}
                      locale={{ emptyText: '该电脑暂未采集到受管微信号' }}
                      columns={[
                        { title: '昵称', dataIndex: 'nickName', render: (v) => <b>{v || '-'}</b> },
                        { title: '微信号', dataIndex: 'alias', render: (v) => v || '-' },
                        {
                          title: '原始 wxId',
                          dataIndex: 'wxId',
                          render: (v) => <span className="pcm-mono">{v}</span>,
                        },
                        {
                          title: '微信版本',
                          dataIndex: 'weChatVersion',
                          render: (v) => (v ? <Tag color="green">微信 {v}.x</Tag> : '-'),
                        },
                        { title: '好友数', dataIndex: 'friendCount' },
                        { title: '销售备注', dataIndex: 'remark', render: (v) => v || '-' },
                        {
                          title: '最近同步',
                          dataIndex: 'lastSyncAt',
                          render: (v) => formatTime(v),
                        },
                      ]}
                    />
                  </ProCard>
                ),
              },
            ]}
          />
        )}
      </Spin>

      <Modal
        title={`命令回显输出 (#${outputModal?.id || ''})`}
        open={!!outputModal}
        onCancel={() => setOutputModal(null)}
        footer={null}
        width={740}
        destroyOnClose
      >
        {outputModal && (
          <Space direction="vertical" style={{ width: '100%' }} size={12}>
            <div style={{ fontSize: 12, color: '#64748b' }}>
              动作：<Tag>{outputModal.action}</Tag> 载荷：
              <Typography.Text code>{outputModal.payload || '-'}</Typography.Text>
            </div>
            <div className="pcm-terminal" style={{ maxHeight: 420 }}>
              {outputModal.result || outputModal.errorMsg || '（暂无回显输出）'}
            </div>
          </Space>
        )}
      </Modal>
    </PageContainer>
  );
};

export default DeviceDetailPage;

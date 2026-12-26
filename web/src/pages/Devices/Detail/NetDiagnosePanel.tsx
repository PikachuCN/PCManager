import {
  ApiOutlined,
  CheckCircleOutlined,
  CloseCircleOutlined,
  CloudDownloadOutlined,
  CloudUploadOutlined,
  DashboardOutlined,
  ExclamationCircleOutlined,
  GlobalOutlined,
  MinusCircleOutlined,
  ThunderboltOutlined,
  WarningOutlined,
  WifiOutlined,
} from '@ant-design/icons';
import { ProCard } from '@ant-design/pro-components';
import { useAccess } from '@umijs/max';
import {
  Alert,
  Button,
  Checkbox,
  Col,
  Descriptions,
  Empty,
  Input,
  Row,
  Segmented,
  Space,
  Spin,
  Statistic,
  Switch,
  Tag,
  Typography,
  message,
} from 'antd';
import React, { useMemo, useState } from 'react';
import {
  Area,
  AreaChart,
  CartesianGrid,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { diagnoseDeviceNetwork } from '@/services/device';
import { formatTime } from '@/utils/format';

interface NetDiagnosePanelProps {
  device: API.Device;
  onAfterRun?: () => void;
}

const HOP_STATUS_META: Record<
  string,
  { text: string; color: string; border: string; bg: string; icon: React.ReactNode }
> = {
  ok: {
    text: '正常',
    color: 'green',
    border: '#bbf7d0',
    bg: '#f0fdf4',
    icon: <CheckCircleOutlined style={{ color: '#16a34a' }} />,
  },
  warn: {
    text: '偏慢/抖动',
    color: 'orange',
    border: '#fde68a',
    bg: '#fffbeb',
    icon: <ExclamationCircleOutlined style={{ color: '#d97706' }} />,
  },
  fail: {
    text: '不可达',
    color: 'red',
    border: '#fecaca',
    bg: '#fef2f2',
    icon: <CloseCircleOutlined style={{ color: '#dc2626' }} />,
  },
  skip: {
    text: '已跳过',
    color: 'default',
    border: '#e2e8f0',
    bg: '#f8fafc',
    icon: <MinusCircleOutlined style={{ color: '#64748b' }} />,
  },
};

const LAYER_SHORT_LABEL: Record<string, string> = {
  L1_GATEWAY: 'L1',
  L2_DNS: 'L2',
  L3_SERVER: 'L3',
  L4_INTERNET: 'L4',
};

function inferGatewayIp(localIp?: string): string {
  if (!localIp) return '192.168.1.1';
  const parts = localIp.trim().split('.');
  if (parts.length === 4 && parts.every((p) => /^\d+$/.test(p))) {
    return `${parts[0]}.${parts[1]}.${parts[2]}.1`;
  }
  return '192.168.1.1';
}

function formatInterfaceType(t?: string): { text: string; color: string } {
  if (t === 'ethernet') return { text: '有线以太网', color: 'blue' };
  if (t === 'wifi') return { text: 'Wi-Fi 无线', color: 'cyan' };
  return { text: t || '网络适配器', color: 'default' };
}

const NetDiagnosePanel: React.FC<NetDiagnosePanelProps> = ({ device, onAfterRun }) => {
  const access = useAccess();
  const [runLinkCheck, setRunLinkCheck] = useState(true);
  const [runSpeedTest, setRunSpeedTest] = useState(false);
  const [speedMode, setSpeedMode] = useState<'server' | 'internet'>('server');
  const [tcpProbeTarget, setTcpProbeTarget] = useState('');

  const [running, setRunning] = useState(false);
  const [report, setReport] = useState<API.NetDiagnoseReport | null>(null);

  const canExecute = Boolean(access.canSendCommand && device.online);
  const gatewayGuess = report?.topology?.gatewayIp || inferGatewayIp(device.localIp);

  const tcpPresets = useMemo(
    () => [
      { label: `网关:80`, target: `${gatewayGuess}:80` },
      { label: '445 共享', target: `${gatewayGuess}:445` },
      { label: '3389 远桌', target: `${device.localIp || gatewayGuess}:3389` },
      { label: '9100 打印', target: `${gatewayGuess}:9100` },
      { label: '443 外网', target: '223.5.5.5:443' },
    ],
    [gatewayGuess, device.localIp],
  );

  const handleRunDiagnose = async () => {
    const trimmedProbe = tcpProbeTarget.trim();
    if (!runLinkCheck && !runSpeedTest && !trimmedProbe) {
      message.warning('请至少勾选「四层全链路体检」、开启「网速测试」或填写「TCP 端口探测」');
      return;
    }
    setRunning(true);
    try {
      const res = await diagnoseDeviceNetwork(device.id, {
        runLinkCheck,
        runSpeedTest,
        speedMode: runSpeedTest ? speedMode : undefined,
        tcpProbeTarget: trimmedProbe || undefined,
      });
      setReport(res);
      message.success('远程网络诊断已完成');
      onAfterRun?.();
    } finally {
      setRunning(false);
    }
  };

  const speedChartData = useMemo(() => {
    const samples = report?.speedTest?.samplesMbps || [];
    return samples.map((val, idx) => ({
      point: `#${idx + 1}`,
      mbps: Number((val ?? 0).toFixed(2)),
    }));
  }, [report?.speedTest?.samplesMbps]);

  const topo = report?.topology;
  const linkCheck = report?.linkCheck;
  const tcpProbe = report?.tcpProbe;
  const speedTest = report?.speedTest;
  const ifaceMeta = formatInterfaceType(topo?.interfaceType);

  return (
    <Space direction="vertical" size={16} style={{ width: '100%' }}>
      {!access.canSendCommand && (
        <Alert
          type="info"
          showIcon
          message="当前账号缺少远程命令权限（device:command），仅可查看已有设备信息，无法发起远程网络诊断。"
        />
      )}
      {access.canSendCommand && !device.online && (
        <Alert
          type="warning"
          showIcon
          message="该电脑当前处于离线状态，待终端重连 Smux 隧道后即可发起实时网络体检与双模网速测试。"
        />
      )}

      {/* 顶部控制栏 */}
      <ProCard
        title={
          <Space>
            <GlobalOutlined style={{ color: '#1677ff' }} />
            <span>远程一键网络体检与双模测速</span>
          </Space>
        }
        bordered
        extra={
          <Button
            type="primary"
            icon={<ThunderboltOutlined />}
            loading={running}
            disabled={!canExecute}
            onClick={handleRunDiagnose}
          >
            {running ? '正在执行远程诊断...' : '开始远程网络诊断'}
          </Button>
        }
      >
        <Space direction="vertical" size={14} style={{ width: '100%' }}>
          <Row gutter={[16, 12]} align="middle">
            <Col xs={24} md={8}>
              <Checkbox
                checked={runLinkCheck}
                onChange={(e) => setRunLinkCheck(e.target.checked)}
                disabled={running}
              >
                <b>四层全链路与默认网关体检</b>
                <span style={{ color: '#64748b', fontSize: 12, marginLeft: 4 }}>
                  (网关/DNS/服务端/外网)
                </span>
              </Checkbox>
            </Col>

            <Col xs={24} md={16}>
              <Space wrap size={12}>
                <Space size={6}>
                  <Switch
                    checked={runSpeedTest}
                    onChange={setRunSpeedTest}
                    disabled={running}
                    checkedChildren="测速开"
                    unCheckedChildren="测速关"
                  />
                  <span style={{ fontWeight: 500 }}>附带带宽网速测试</span>
                </Space>

                {runSpeedTest && (
                  <Segmented
                    value={speedMode}
                    disabled={running}
                    onChange={(v) => setSpeedMode(v as 'server' | 'internet')}
                    options={[
                      { label: '内网服务端链路测速', value: 'server' },
                      { label: '外网宽带测速', value: 'internet' },
                    ]}
                  />
                )}
              </Space>
            </Col>
          </Row>

          <Row gutter={[12, 8]} align="middle">
            <Col xs={24} md={10}>
              <Input
                allowClear
                className="pcm-mono"
                prefix={<ApiOutlined style={{ color: '#94a3b8' }} />}
                placeholder="可选：TCP 端口连通探测，如 192.168.1.1:80 或 192.168.1.10:445"
                value={tcpProbeTarget}
                disabled={running}
                onChange={(e) => setTcpProbeTarget(e.target.value)}
                onPressEnter={() => canExecute && !running && handleRunDiagnose()}
              />
            </Col>
            <Col xs={24} md={14}>
              <Space wrap size={6}>
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  快捷预设：
                </Typography.Text>
                {tcpPresets.map((p) => (
                  <Tag
                    key={p.label}
                    color={tcpProbeTarget === p.target ? 'blue' : undefined}
                    style={{ cursor: 'pointer', marginInlineEnd: 0 }}
                    onClick={() => !running && setTcpProbeTarget(p.target)}
                  >
                    {p.label}
                  </Tag>
                ))}
              </Space>
            </Col>
          </Row>

          {running && (
            <Alert
              type="info"
              showIcon
              message={
                runSpeedTest
                  ? '正在通过 Smux 隧道指挥目标电脑执行网卡拓扑采集、四层体检与上下行流式测速（预计耗时 10~25 秒）...'
                  : '正在通过 Smux 隧道指挥目标电脑执行网卡拓扑采集与四层全链路体检（预计耗时 3~8 秒）...'
              }
            />
          )}
        </Space>
      </ProCard>

      {/* 诊断结果可视化展示区 */}
      <Spin spinning={running} tip="正在等待受管电脑回传实时网络诊断报告...">
        {!report ? (
          <ProCard bordered>
            <Empty
              description="尚未发起远程网络诊断，配置上方选项后点击「开始远程网络诊断」即可实时检测网关、DNS、百兆降速与上下行网速"
              style={{ padding: '36px 0' }}
            />
          </ProCard>
        ) : (
          <Space direction="vertical" size={16} style={{ width: '100%' }}>
            {/* 1. 本机网卡与网关拓扑卡片 */}
            {topo && (
              <ProCard
                title={
                  <Space size={8} wrap>
                    <WifiOutlined style={{ color: '#1677ff' }} />
                    <span>本机网卡与默认网关拓扑</span>
                    <Tag color={ifaceMeta.color}>{ifaceMeta.text}</Tag>
                    {topo.linkSpeedMbps > 0 && (
                      <Tag
                        color={topo.linkDegraded ? 'warning' : 'green'}
                        icon={topo.linkDegraded ? <WarningOutlined /> : <CheckCircleOutlined />}
                        className="pcm-mono"
                      >
                        协商速率 {topo.linkSpeedMbps} Mbps
                      </Tag>
                    )}
                  </Space>
                }
                bordered
                extra={
                  <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                    检测时间：{formatTime(report.checkedAt)}
                  </Typography.Text>
                }
              >
                {topo.linkDegraded && (
                  <Alert
                    type="warning"
                    showIcon
                    icon={<WarningOutlined />}
                    style={{ marginBottom: 14 }}
                    message="检测到有线网卡百兆降速告警"
                    description={
                      topo.linkWarning ||
                      `有线网卡当前协商速率仅 ${topo.linkSpeedMbps} Mbps（百兆降速），请检查网线水晶头、墙插面板或交换机端口。`
                    }
                  />
                )}

                <Descriptions bordered size="small" column={{ xs: 1, sm: 2, lg: 3 }}>
                  <Descriptions.Item label="活动网卡">{topo.adapterName || '-'}</Descriptions.Item>
                  <Descriptions.Item label="网卡型号" span={2}>
                    {topo.description || '-'}
                  </Descriptions.Item>
                  <Descriptions.Item label="本机 IP / 掩码">
                    <Typography.Text copyable={!!topo.localIp} className="pcm-mono">
                      {topo.localIp
                        ? `${topo.localIp}${topo.cidrPrefix ? `/${topo.cidrPrefix}` : ''}`
                        : '-'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label="默认网关 IP">
                    <Typography.Text
                      strong
                      copyable={!!topo.gatewayIp}
                      className="pcm-mono"
                      style={{ color: '#1677ff' }}
                    >
                      {topo.gatewayIp || '未获取到默认网关'}
                    </Typography.Text>
                  </Descriptions.Item>
                  <Descriptions.Item label="MAC 地址">
                    <span className="pcm-mono">{topo.macAddress || '-'}</span>
                  </Descriptions.Item>
                  <Descriptions.Item label="DNS 服务器" span={3}>
                    {topo.dnsServers && topo.dnsServers.length > 0 ? (
                      <Space size={6} wrap>
                        {topo.dnsServers.map((dns, idx) => (
                          <Tag key={dns} color={idx === 0 ? 'blue' : 'default'} className="pcm-mono">
                            {idx === 0 ? `首选 ${dns}` : `备选 ${dns}`}
                          </Tag>
                        ))}
                      </Space>
                    ) : (
                      <span style={{ color: '#94a3b8' }}>未配置 DNS</span>
                    )}
                  </Descriptions.Item>
                </Descriptions>
              </ProCard>
            )}

            {/* 2. 四层全链路逐跳体检卡片 */}
            {linkCheck && (
              <ProCard title="四层全链路逐跳体检与故障定界" bordered>
                <Alert
                  type={
                    linkCheck.verdict === 'ok'
                      ? 'success'
                      : linkCheck.verdict === 'warn'
                      ? 'warning'
                      : 'error'
                  }
                  showIcon
                  style={{ marginBottom: 16 }}
                  message={<b>{linkCheck.summary || '链路体检完成'}</b>}
                  description={linkCheck.advice ? <div>排障建议：{linkCheck.advice}</div> : undefined}
                />

                <Row gutter={[12, 12]}>
                  {(linkCheck.hops || []).map((hop) => {
                    const meta = HOP_STATUS_META[hop.status] || HOP_STATUS_META.skip;
                    return (
                      <Col xs={24} sm={12} xl={6} key={hop.layer}>
                        <div
                          style={{
                            border: `1px solid ${meta.border}`,
                            background: meta.bg,
                            borderRadius: 10,
                            padding: '12px 14px',
                            height: '100%',
                            display: 'flex',
                            flexDirection: 'column',
                            justifyContent: 'space-between',
                            gap: 8,
                          }}
                        >
                          <div>
                            <div
                              style={{
                                display: 'flex',
                                alignItems: 'center',
                                justifyContent: 'space-between',
                                gap: 6,
                                marginBottom: 6,
                              }}
                            >
                              <Space size={6}>
                                <Tag color="geekblue" className="pcm-mono" style={{ marginInlineEnd: 0 }}>
                                  {LAYER_SHORT_LABEL[hop.layer] || hop.layer}
                                </Tag>
                                <span style={{ fontWeight: 600, fontSize: 13 }}>{hop.title}</span>
                              </Space>
                              <Tag color={meta.color} style={{ marginInlineEnd: 0 }}>
                                {meta.icon} <span style={{ marginLeft: 3 }}>{meta.text}</span>
                              </Tag>
                            </div>

                            <div
                              className="pcm-mono"
                              style={{
                                fontSize: 12,
                                color: '#475569',
                                overflow: 'hidden',
                                textOverflow: 'ellipsis',
                                whiteSpace: 'nowrap',
                              }}
                              title={hop.target}
                            >
                              目标：{hop.target || '-'}
                            </div>
                          </div>

                          <div
                            style={{
                              display: 'flex',
                              justifyContent: 'space-between',
                              alignItems: 'baseline',
                              borderTop: '1px dashed rgba(148, 163, 184, 0.35)',
                              paddingTop: 8,
                            }}
                          >
                            <span className="pcm-mono" style={{ fontSize: 13 }}>
                              延迟：<b>{hop.status === 'skip' ? '-' : `${Number(hop.latencyMs || 0).toFixed(1)} ms`}</b>
                            </span>
                            <span
                              className="pcm-mono"
                              style={{
                                fontSize: 12,
                                color: hop.lossPercent > 0 ? '#dc2626' : '#64748b',
                                fontWeight: hop.lossPercent > 0 ? 600 : 400,
                              }}
                            >
                              丢包：{hop.status === 'skip' ? '-' : `${Math.round(hop.lossPercent ?? 0)}%`}
                            </span>
                          </div>

                          {hop.detail && (
                            <Typography.Text
                              type="secondary"
                              style={{ fontSize: 11.5, lineHeight: 1.45 }}
                            >
                              {hop.detail}
                            </Typography.Text>
                          )}
                        </div>
                      </Col>
                    );
                  })}
                </Row>
              </ProCard>
            )}

            {/* 3. TCP 端口探测结果 */}
            {tcpProbe && (
              <ProCard
                title={
                  <Space>
                    <ApiOutlined style={{ color: '#1677ff' }} />
                    <span>TCP 端口连通性探测结果</span>
                    <Tag color={tcpProbe.reachable ? 'green' : 'red'}>
                      {tcpProbe.reachable ? '端口开放可达' : '连接失败/端口不可达'}
                    </Tag>
                  </Space>
                }
                bordered
              >
                <Descriptions bordered size="small" column={{ xs: 1, sm: 2, lg: 4 }}>
                  <Descriptions.Item label="探测目标">
                    <span className="pcm-mono" style={{ fontWeight: 600 }}>
                      {tcpProbe.target}
                    </span>
                  </Descriptions.Item>
                  <Descriptions.Item label="成功次数">
                    <span className="pcm-mono">
                      {tcpProbe.succeeded} / {tcpProbe.attempts}
                    </span>
                  </Descriptions.Item>
                  <Descriptions.Item label="平均握手延迟">
                    <span className="pcm-mono">
                      {tcpProbe.reachable ? `${Number(tcpProbe.avgLatencyMs || 0).toFixed(1)} ms` : '-'}
                    </span>
                  </Descriptions.Item>
                  <Descriptions.Item label="诊断详情">
                    {tcpProbe.error ? (
                      <Typography.Text type="danger">{tcpProbe.error}</Typography.Text>
                    ) : (
                      <Typography.Text type="success">TCP 三次握手正常</Typography.Text>
                    )}
                  </Descriptions.Item>
                </Descriptions>
              </ProCard>
            )}

            {/* 4. 上下行双模网速测试结果卡片 */}
            {speedTest && (
              <ProCard
                title={
                  <Space size={8} wrap>
                    <DashboardOutlined style={{ color: '#1677ff' }} />
                    <span>双模带宽网速测试结果</span>
                    <Tag color={speedTest.mode === 'internet' ? 'purple' : 'blue'}>
                      {speedTest.mode === 'internet' ? '外网宽带测速' : '内网服务端链路测速'}
                    </Tag>
                    {speedTest.provider && (
                      <Tag className="pcm-mono" color="default">
                        测速源: {speedTest.provider}
                      </Tag>
                    )}
                  </Space>
                }
                bordered
              >
                {speedTest.error && (
                  <Alert
                    type="error"
                    showIcon
                    style={{ marginBottom: 14 }}
                    message="测速过程出现异常"
                    description={speedTest.error}
                  />
                )}
                {(speedTest.uploadRestricted || speedTest.note) && (
                  <Alert
                    type={speedTest.uploadRestricted ? 'warning' : 'info'}
                    showIcon
                    style={{ marginBottom: 14 }}
                    message={
                      speedTest.note ||
                      '检测到企业出口策略限制外网 POST 上传，已保留真实下载测速结果。'
                    }
                  />
                )}

                <Row gutter={[12, 12]} style={{ marginBottom: speedChartData.length > 0 ? 16 : 0 }}>
                  <Col xs={12} md={6}>
                    <ProCard bordered className="pcm-stat-card">
                      <Statistic
                        title="下载速率"
                        value={Number((speedTest.downloadMbps ?? 0).toFixed(1))}
                        precision={1}
                        suffix="Mbps"
                        valueStyle={{ color: '#1677ff', fontWeight: 700 }}
                        prefix={<CloudDownloadOutlined />}
                      />
                    </ProCard>
                  </Col>
                  <Col xs={12} md={6}>
                    <ProCard bordered className="pcm-stat-card">
                      <Statistic
                        title="上传速率"
                        value={
                          speedTest.uploadRestricted
                            ? '受限'
                            : Number((speedTest.uploadMbps ?? 0).toFixed(1))
                        }
                        precision={speedTest.uploadRestricted ? undefined : 1}
                        suffix={speedTest.uploadRestricted ? undefined : 'Mbps'}
                        valueStyle={{
                          color: speedTest.uploadRestricted ? '#d97706' : '#10b981',
                          fontWeight: 700,
                        }}
                        prefix={<CloudUploadOutlined />}
                      />
                    </ProCard>
                  </Col>
                  <Col xs={12} md={6}>
                    <ProCard bordered className="pcm-stat-card">
                      <Statistic
                        title="基准延迟"
                        value={Number((speedTest.pingMs ?? 0).toFixed(1))}
                        precision={1}
                        suffix="ms"
                        valueStyle={{ color: '#0284c7', fontWeight: 700 }}
                      />
                    </ProCard>
                  </Col>
                  <Col xs={12} md={6}>
                    <ProCard bordered className="pcm-stat-card">
                      <Statistic
                        title="网络抖动"
                        value={Number((speedTest.jitterMs ?? 0).toFixed(1))}
                        precision={1}
                        suffix="ms"
                        valueStyle={{ color: '#7c3aed', fontWeight: 700 }}
                      />
                    </ProCard>
                  </Col>
                </Row>

                {speedChartData.length > 0 && (
                  <div>
                    <Typography.Text
                      type="secondary"
                      style={{ fontSize: 12, display: 'block', marginBottom: 8 }}
                    >
                      下载实时流式采样速率曲线（每 200ms 瞬时吞吐 Mbps）
                    </Typography.Text>
                    <div style={{ width: '100%', height: 220 }}>
                      <ResponsiveContainer>
                        <AreaChart
                          data={speedChartData}
                          margin={{ top: 8, right: 16, left: 0, bottom: 0 }}
                        >
                          <defs>
                            <linearGradient id="pcmSpeedGrad" x1="0" y1="0" x2="0" y2="1">
                              <stop offset="5%" stopColor="#1677ff" stopOpacity={0.35} />
                              <stop offset="95%" stopColor="#1677ff" stopOpacity={0.03} />
                            </linearGradient>
                          </defs>
                          <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                          <XAxis dataKey="point" tick={{ fontSize: 11 }} />
                          <YAxis tick={{ fontSize: 11 }} unit=" Mbps" width={72} />
                          <Tooltip formatter={(val: any) => [`${val} Mbps`, '实时吞吐']} />
                          <Area
                            type="monotone"
                            dataKey="mbps"
                            name="实时下载速率"
                            stroke="#1677ff"
                            fill="url(#pcmSpeedGrad)"
                            strokeWidth={2}
                          />
                        </AreaChart>
                      </ResponsiveContainer>
                    </div>
                  </div>
                )}
              </ProCard>
            )}
          </Space>
        )}
      </Spin>
    </Space>
  );
};

export default NetDiagnosePanel;

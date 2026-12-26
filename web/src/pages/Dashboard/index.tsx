import {
  AlertOutlined,
  AppstoreOutlined,
  DatabaseOutlined,
  DesktopOutlined,
  FireOutlined,
  PlusOutlined,
  ReloadOutlined,
  TeamOutlined,
  ThunderboltOutlined,
  WarningOutlined,
  WechatOutlined,
  WifiOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard } from '@ant-design/pro-components';
import { history, useAccess } from '@umijs/max';
import {
  Badge,
  Button,
  Col,
  Empty,
  List,
  Progress,
  Row,
  Space,
  Statistic,
  Table,
  Tag,
  Typography,
} from 'antd';
import React, { useEffect, useState } from 'react';
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Cell,
  Legend,
  Pie,
  PieChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts';
import { getDashboardOverview } from '@/services/dashboard';
import { formatRelativeTime, metricColor } from '@/utils/format';

const PIE_COLORS = ['#1677ff', '#10b981', '#8b5cf6', '#f59e0b', '#ef4444', '#06b6d4', '#ec4899'];

const DashboardPage: React.FC = () => {
  const access = useAccess();
  const [loading, setLoading] = useState(false);
  const [data, setData] = useState<API.DashboardOverview | null>(null);

  const load = async () => {
    setLoading(true);
    try {
      const res = await getDashboardOverview();
      setData(res);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const total = data?.totalDevices ?? 0;
  const online = data?.onlineDevices ?? 0;
  const onlineRate = total > 0 ? Math.round((online / total) * 100) : 0;
  const mcmsBound = data?.mcmsBoundCount ?? 0;
  const mcmsRate = total > 0 ? Math.round((mcmsBound / total) * 100) : 0;
  const wxAccounts = data?.wxAccountCount ?? 0;
  const wxContacts = data?.wxContactCount ?? 0;
  const wxOverlap = data?.wxOverlapCount ?? 0;
  const overlapRate = wxContacts > 0 ? Number(((wxOverlap / wxContacts) * 100).toFixed(1)) : 0;

  const trendData = (data?.trend7d || []).map((t) => ({
    date: t.date?.length > 5 ? t.date.slice(5) : t.date,
    onlineDevices: t.onlineDevices ?? 0,
    auditShots: t.auditShots ?? 0,
  }));

  const snapshotBarData = [
    { name: '纳管总数', count: total, fill: '#1677ff' },
    { name: '当前在线', count: online, fill: '#16a34a' },
    { name: '今日活跃', count: data?.activeToday ?? online, fill: '#0ea5e9' },
    { name: 'MCMS已绑', count: mcmsBound, fill: '#8b5cf6' },
    { name: '高负载告警', count: data?.highLoadCount ?? 0, fill: '#ef4444' },
  ];

  const versionData = data?.versionDist || [];
  const highLoadList = data?.highLoadAlerts || [];
  const recentEvents = data?.recentEvents || [];

  return (
    <PageContainer
      title="运营总览大盘"
      subTitle="实时掌握全网电脑在线率、资源高负载告警、MCMS V5 固定资产绑定率与微信数字资产撞单动态"
      extra={[
        <Button key="refresh" icon={<ReloadOutlined />} loading={loading} onClick={load}>
          刷新数据
        </Button>,
        access.canViewWall && (
          <Button
            key="wall"
            icon={<AppstoreOutlined />}
            onClick={() => history.push('/devices/wall')}
          >
            仿真设备墙
          </Button>
        ),
        access.canManageEnrollment && (
          <Button
            key="provision"
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => history.push('/devices/provision')}
          >
            新机一键入库
          </Button>
        ),
      ]}
    >
      {/* 第一排：核心运营 KPI 卡片 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard
            className="pcm-stat-card"
            bordered
            hoverable
            onClick={() => history.push('/devices/list')}
          >
            <Statistic
              title="纳管电脑总数"
              value={total}
              prefix={<DesktopOutlined style={{ color: '#1677ff' }} />}
              suffix={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  台
                </Typography.Text>
              }
            />
            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
              离线 {data?.offlineDevices ?? Math.max(0, total - online)} 台 · 今日活跃{' '}
              {data?.activeToday ?? 0} 台
            </div>
          </ProCard>
        </Col>

        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard
            className="pcm-stat-card"
            bordered
            hoverable
            onClick={() => history.push('/devices/wall')}
          >
            <Statistic
              title="实时在线率"
              value={online}
              valueStyle={{ color: '#16a34a' }}
              prefix={<WifiOutlined />}
              suffix={
                <Tag color="green" style={{ marginLeft: 4 }}>
                  {onlineRate}%
                </Tag>
              }
            />
            <Progress
              percent={onlineRate}
              size="small"
              showInfo={false}
              strokeColor="#16a34a"
              style={{ marginTop: 8 }}
            />
          </ProCard>
        </Col>

        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard
            className="pcm-stat-card"
            bordered
            hoverable
            onClick={() => history.push('/integration/mcms')}
          >
            <Statistic
              title="MCMS 资产绑定率"
              value={mcmsRate}
              suffix="%"
              valueStyle={{ color: '#0284c7' }}
              prefix={<DatabaseOutlined />}
            />
            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
              已对账 {mcmsBound} / {total} 台
            </div>
          </ProCard>
        </Col>

        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard
            className="pcm-stat-card"
            bordered
            hoverable
            onClick={() => history.push('/wechat/accounts')}
          >
            <Statistic
              title="受管微信号"
              value={wxAccounts}
              valueStyle={{ color: '#07c160' }}
              prefix={<WechatOutlined />}
              suffix={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  个
                </Typography.Text>
              }
            />
            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
              去重客户 {wxContacts} 人
            </div>
          </ProCard>
        </Col>

        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard
            className="pcm-stat-card"
            bordered
            hoverable
            onClick={() => history.push('/wechat/contacts')}
          >
            <Statistic
              title="客户撞单率"
              value={overlapRate}
              suffix="%"
              valueStyle={{ color: wxOverlap > 0 ? '#ef4444' : '#0f172a' }}
              prefix={wxOverlap > 0 ? <WarningOutlined /> : <TeamOutlined />}
            />
            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
              多销售重合客户 {wxOverlap} 人
            </div>
          </ProCard>
        </Col>

        <Col xs={24} sm={12} md={8} xl={4}>
          <ProCard className="pcm-stat-card" bordered>
            <Statistic
              title="活跃 Smux 流"
              value={data?.activeStreams ?? 0}
              valueStyle={{ color: '#7c3aed' }}
              prefix={<ThunderboltOutlined />}
              suffix={
                <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                  路
                </Typography.Text>
              }
            />
            <div style={{ marginTop: 8, fontSize: 12, color: '#64748b' }}>
              高负载告警 {data?.highLoadCount ?? highLoadList.length} 台
            </div>
          </ProCard>
        </Col>
      </Row>

      {/* 第二排：在线与审计趋势图（或实时健康概览柱状图） + 客户端版本分布图 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} lg={16}>
          <ProCard
            title={trendData.length > 0 ? '近 7 天在线终端与审计采集趋势' : '全网电脑实时运行健康分布'}
            subTitle={
              trendData.length > 0
                ? '每日在线电脑峰值与策略触发截屏趋势'
                : '纳管总量、实时在线、今日活跃、MCMS 绑定与高负载预警对比'
            }
            bordered
            loading={loading}
          >
            <div style={{ width: '100%', height: 290 }}>
              <ResponsiveContainer>
                {trendData.length > 0 ? (
                  <AreaChart data={trendData} margin={{ top: 10, right: 16, left: 0, bottom: 0 }}>
                    <defs>
                      <linearGradient id="pcmOnlineGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="#1677ff" stopOpacity={0.35} />
                        <stop offset="95%" stopColor="#1677ff" stopOpacity={0.02} />
                      </linearGradient>
                      <linearGradient id="pcmAuditGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="#8b5cf6" stopOpacity={0.3} />
                        <stop offset="95%" stopColor="#8b5cf6" stopOpacity={0.02} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                    <XAxis dataKey="date" tick={{ fontSize: 12 }} />
                    <YAxis tick={{ fontSize: 12 }} />
                    <Tooltip />
                    <Legend />
                    <Area
                      type="monotone"
                      dataKey="onlineDevices"
                      name="在线电脑数 (台)"
                      stroke="#1677ff"
                      fill="url(#pcmOnlineGrad)"
                      strokeWidth={2}
                    />
                    <Area
                      type="monotone"
                      dataKey="auditShots"
                      name="审计截屏数 (张)"
                      stroke="#8b5cf6"
                      fill="url(#pcmAuditGrad)"
                      strokeWidth={2}
                    />
                  </AreaChart>
                ) : (
                  <BarChart
                    data={snapshotBarData}
                    margin={{ top: 14, right: 20, left: 0, bottom: 0 }}
                  >
                    <CartesianGrid strokeDasharray="3 3" stroke="#e2e8f0" />
                    <XAxis dataKey="name" tick={{ fontSize: 12 }} />
                    <YAxis allowDecimals={false} tick={{ fontSize: 12 }} />
                    <Tooltip />
                    <Bar dataKey="count" name="电脑数 (台)" radius={[6, 6, 0, 0]} maxBarSize={54}>
                      {snapshotBarData.map((entry, idx) => (
                        <Cell key={idx} fill={entry.fill} />
                      ))}
                    </Bar>
                  </BarChart>
                )}
              </ResponsiveContainer>
            </div>
          </ProCard>
        </Col>

        <Col xs={24} lg={8}>
          <ProCard
            title="Windows 客户端版本分布"
            bordered
            loading={loading}
            extra={
              access.canViewOta && (
                <a onClick={() => history.push('/ota/releases')}>OTA 版本中心</a>
              )
            }
          >
            {versionData.length > 0 ? (
              <div style={{ width: '100%', height: 290 }}>
                <ResponsiveContainer>
                  <PieChart>
                    <Pie
                      data={versionData}
                      dataKey="count"
                      nameKey="version"
                      cx="50%"
                      cy="45%"
                      innerRadius={54}
                      outerRadius={88}
                      paddingAngle={3}
                      label={(entry: any) => `${entry.version || '未知'}: ${entry.count}`}
                    >
                      {versionData.map((_, idx) => (
                        <Cell key={idx} fill={PIE_COLORS[idx % PIE_COLORS.length]} />
                      ))}
                    </Pie>
                    <Tooltip />
                    <Legend />
                  </PieChart>
                </ResponsiveContainer>
              </div>
            ) : (
              <Empty description="暂无已上报客户端版本数据" style={{ padding: '48px 0' }} />
            )}
          </ProCard>
        </Col>
      </Row>

      {/* 第三排：高负载告警榜 + 实时事件流 */}
      <Row gutter={[16, 16]}>
        <Col xs={24} lg={13}>
          <ProCard
            title={
              <Space>
                <FireOutlined style={{ color: '#ef4444' }} />
                <span>高负载电脑告警榜（CPU/内存 ≥ 85% 或 C盘 ≥ 90%）</span>
              </Space>
            }
            bordered
            loading={loading}
            extra={<a onClick={() => history.push('/devices/list')}>全部设备台账</a>}
          >
            <Table<API.DashboardHighLoadAlert>
              size="small"
              rowKey="id"
              pagination={false}
              dataSource={highLoadList}
              locale={{ emptyText: '当前全网电脑资源负载健康，无高负载告警' }}
              columns={[
                {
                  title: '电脑名称 / 资产号',
                  dataIndex: 'machineName',
                  render: (_, r) => (
                    <Space size={6}>
                      <Badge status={r.online ? 'success' : 'default'} />
                      <a
                        style={{ fontWeight: 600 }}
                        onClick={() => history.push(`/devices/detail/${r.id}`)}
                      >
                        {r.machineName}
                      </a>
                      {r.mcmsAssetCode && (
                        <Tag color="blue" className="pcm-mono" style={{ fontSize: 11 }}>
                          {r.mcmsAssetCode}
                        </Tag>
                      )}
                    </Space>
                  ),
                },
                {
                  title: 'CPU',
                  dataIndex: 'cpuPercent',
                  width: 82,
                  render: (v: number) => (
                    <span style={{ color: metricColor(v), fontWeight: 600 }}>
                      {Math.round(v ?? 0)}%
                    </span>
                  ),
                },
                {
                  title: '内存',
                  dataIndex: 'memoryPercent',
                  width: 82,
                  render: (v: number) => (
                    <span style={{ color: metricColor(v), fontWeight: 600 }}>
                      {Math.round(v ?? 0)}%
                    </span>
                  ),
                },
                {
                  title: 'C 盘',
                  dataIndex: 'diskCPercent',
                  width: 115,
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

        <Col xs={24} lg={11}>
          <ProCard
            title={
              <Space>
                <AlertOutlined style={{ color: '#1677ff' }} />
                <span>实时运维与操作事件流</span>
              </Space>
            }
            bordered
            loading={loading}
            extra={
              access.canViewSystemAudit && (
                <a onClick={() => history.push('/system/logs')}>审计日志</a>
              )
            }
          >
            <List
              size="small"
              dataSource={recentEvents}
              locale={{ emptyText: '运行平稳，近期暂无操作事件' }}
              renderItem={(ev) => (
                <List.Item
                  key={ev.id}
                  extra={
                    <Typography.Text type="secondary" style={{ fontSize: 12 }}>
                      {formatRelativeTime(ev.createdAt)}
                    </Typography.Text>
                  }
                >
                  <List.Item.Meta
                    title={
                      <Space size={6}>
                        <Badge
                          status={
                            (ev.statusCode ?? 200) >= 400 ? 'error' : 'processing'
                          }
                        />
                        <Tag color="blue">{ev.username || 'system'}</Tag>
                        <span className="pcm-mono" style={{ fontSize: 12 }}>
                          {ev.action}
                        </span>
                      </Space>
                    }
                    description={ev.detail || ev.path || '-'}
                  />
                </List.Item>
              )}
            />
          </ProCard>
        </Col>
      </Row>
    </PageContainer>
  );
};

export default DashboardPage;

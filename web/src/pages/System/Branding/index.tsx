import {
  AppstoreOutlined,
  BulbOutlined,
  CheckCircleOutlined,
  CloseOutlined,
  DesktopOutlined,
  InfoCircleOutlined,
  MinusOutlined,
  ReloadOutlined,
  SendOutlined,
  SyncOutlined,
  UndoOutlined,
  WifiOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard } from '@ant-design/pro-components';
import {
  Alert,
  Badge,
  Button,
  Col,
  Descriptions,
  Divider,
  Form,
  Input,
  Row,
  Space,
  Switch,
  Tag,
  Typography,
  message,
} from 'antd';
import React, { useEffect, useState } from 'react';
import { getSystemBranding, updateSystemBranding } from '@/services/system';
import { formatTime } from '@/utils/format';

const EXAMPLE_BRANDS = ['星辰IT助手', '办公电脑管家', '企业运维中心', '信息技术服务台', '数智终端助手'];

const BrandingPage: React.FC = () => {
  const [form] = Form.useForm<{ agentBrandName: string }>();
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [branding, setBranding] = useState<API.SystemBranding>({
    agentBrandName: 'PCManager',
    defaultBrandName: 'PCManager',
    onlineDevices: 0,
  });
  const [lastPushResult, setLastPushResult] = useState<API.UpdateBrandingResult | null>(null);
  const [previewDark, setPreviewDark] = useState(true);

  const watchedName = Form.useWatch('agentBrandName', form);
  const defaultName = branding.defaultBrandName || 'PCManager';
  const livePreviewName = (watchedName ?? branding.agentBrandName ?? '').trim() || defaultName;

  const loadBranding = async () => {
    setLoading(true);
    try {
      const res = await getSystemBranding();
      setBranding(res);
      form.setFieldsValue({ agentBrandName: res.agentBrandName || res.defaultBrandName || 'PCManager' });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadBranding();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleSave = async (values: { agentBrandName: string }) => {
    const cleaned = (values.agentBrandName || '').replace(/[\r\n\t]/g, '').trim();
    const charLen = Array.from(cleaned).length;
    if (charLen > 32) {
      message.error('客户端软件名称不能超过 32 个字符');
      return;
    }
    setSaving(true);
    try {
      const res = await updateSystemBranding({ agentBrandName: cleaned });
      setLastPushResult(res);
      setBranding((prev) => ({
        ...prev,
        agentBrandName: res.agentBrandName,
        updatedAt: res.updatedAt,
      }));
      form.setFieldsValue({ agentBrandName: res.agentBrandName });
      message.success(
        `已保存客户端名称「${res.agentBrandName}」，并实时推送至 ${res.pushedOnlineCount} 台在线电脑`,
      );
    } finally {
      setSaving(false);
    }
  };

  const handleResetDefault = () => {
    form.setFieldsValue({ agentBrandName: defaultName });
    message.info(`已恢复为默认名称「${defaultName}」，点击「保存并立即下发全网客户端」即可生效`);
  };

  // 仿真预览色板（严格对标 Go+MyGo 纯 GPU 原生界面深浅双色体系，零 Emoji）
  const theme = previewDark
    ? {
        winBg: '#0f141e',
        captionBg: '#0b0f17',
        siderBg: '#121826',
        cardBg: '#171f2e',
        border: 'rgba(148, 163, 184, 0.16)',
        textPrimary: '#f1f5f9',
        textSecondary: '#94a3b8',
        accent: '#38bdf8',
        menuBg: '#141b29',
        menuHover: 'rgba(56, 189, 248, 0.16)',
        taskbarBg: '#0c111b',
      }
    : {
        winBg: '#f8fafc',
        captionBg: '#eef2f6',
        siderBg: '#ffffff',
        cardBg: '#ffffff',
        border: '#e2e8f0',
        textPrimary: '#0f172a',
        textSecondary: '#64748b',
        accent: '#1677ff',
        menuBg: '#ffffff',
        menuHover: '#e6f4ff',
        taskbarBg: '#e2e8f0',
      };

  return (
    <PageContainer
      title="客户端品牌定制"
      subTitle="统一自定义 Windows PC 客户端显示名称（窗口标题、托盘提示与右键菜单），保存后经 Smux 隧道实时热推送至全网电脑，免重编译"
      extra={[
        <Button key="reload" icon={<ReloadOutlined />} loading={loading} onClick={loadBranding}>
          刷新状态
        </Button>,
      ]}
    >
      <Row gutter={[20, 20]}>
        {/* 左侧：配置表单卡片 */}
        <Col xs={24} lg={11}>
          <ProCard
            title="客户端显示名称配置"
            bordered
            loading={loading}
            extra={
              <Tag color="green" icon={<WifiOutlined />}>
                当前在线 {branding.onlineDevices ?? 0} 台
              </Tag>
            }
          >
            <Descriptions
              size="small"
              bordered
              column={1}
              style={{ marginBottom: 18 }}
            >
              <Descriptions.Item label="当前全网生效名称">
                <Typography.Text strong style={{ fontSize: 14 }}>
                  {branding.agentBrandName || defaultName}
                </Typography.Text>
              </Descriptions.Item>
              <Descriptions.Item label="默认回退名称">
                <Tag className="pcm-mono">{defaultName}</Tag>
              </Descriptions.Item>
              <Descriptions.Item label="最近下发时间">
                {branding.updatedAt ? formatTime(branding.updatedAt) : '尚未自定义（使用默认名称）'}
              </Descriptions.Item>
            </Descriptions>

            {lastPushResult && (
              <Alert
                type="success"
                showIcon
                closable
                icon={<CheckCircleOutlined />}
                style={{ marginBottom: 16 }}
                message={`已保存客户端名称「${lastPushResult.agentBrandName}」，并实时推送至 ${lastPushResult.pushedOnlineCount} 台在线电脑`}
                description={`生效时间：${formatTime(lastPushResult.updatedAt)} · 离线电脑将在下次上线心跳时自动同步。`}
                onClose={() => setLastPushResult(null)}
              />
            )}

            <Form
              form={form}
              layout="vertical"
              onFinish={handleSave}
              initialValues={{ agentBrandName: branding.agentBrandName || defaultName }}
            >
              <Form.Item
                name="agentBrandName"
                label="客户端软件名称（Agent 显示名）"
                tooltip="留空保存将重置为默认名称 PCManager；最多 32 个字符，不支持换行或控制字符。"
                rules={[
                  {
                    validator: (_, value) => {
                      const str = (value || '').trim();
                      if (Array.from(str).length > 32) {
                        return Promise.reject(new Error('长度不能超过 32 个字符'));
                      }
                      if (/[\r\n\x00-\x1f]/.test(value || '')) {
                        return Promise.reject(new Error('不能包含换行符或控制字符'));
                      }
                      return Promise.resolve();
                    },
                  },
                ]}
              >
                <Input
                  size="large"
                  maxLength={32}
                  showCount
                  allowClear
                  placeholder={`例如：星辰IT助手（留空则重置为 ${defaultName}）`}
                />
              </Form.Item>

              <div style={{ marginBottom: 18 }}>
                <Typography.Text type="secondary" style={{ fontSize: 12, display: 'block', marginBottom: 8 }}>
                  常用企业命名示例（点击快速填入预览）：
                </Typography.Text>
                <Space wrap size={[6, 8]}>
                  {EXAMPLE_BRANDS.map((sample) => (
                    <Tag
                      key={sample}
                      color={livePreviewName === sample ? 'blue' : undefined}
                      style={{ cursor: 'pointer', padding: '2px 10px' }}
                      onClick={() => form.setFieldsValue({ agentBrandName: sample })}
                    >
                      {sample}
                    </Tag>
                  ))}
                </Space>
              </div>

              <Space size={10} wrap>
                <Button
                  type="primary"
                  size="large"
                  htmlType="submit"
                  icon={<SendOutlined />}
                  loading={saving}
                >
                  保存并立即下发全网客户端
                </Button>
                <Button
                  size="large"
                  icon={<UndoOutlined />}
                  onClick={handleResetDefault}
                  disabled={saving}
                >
                  恢复默认 ({defaultName})
                </Button>
              </Space>
            </Form>

            <Divider style={{ margin: '20px 0 16px' }} />

            <Alert
              type="info"
              showIcon
              icon={<InfoCircleOutlined />}
              message="热下发机制与稳定性说明"
              description={
                <ul style={{ margin: '6px 0 0', paddingLeft: 18, fontSize: 12.5, lineHeight: 1.75 }}>
                  <li>
                    <b>在线电脑毫秒级热生效</b>：保存后服务端立即经 Smux v2 隧道广播{' '}
                    <Typography.Text code>update_branding</Typography.Text>{' '}
                    事件，客户端无需重启即可在 1 秒内刷新主界面标题栏、系统托盘提示与右键菜单。
                  </li>
                  <li>
                    <b>离线与新机全链路兜底</b>：离线电脑下次重连心跳自动同步；新机装机脚本（
                    <Typography.Text code>install.ps1</Typography.Text>）与注册响应自动附带最新定制名称，无需重新编译客户端。
                  </li>
                  <li>
                    <b>底层标识恒定不失联</b>：Windows SCM 系统服务名（
                    <Typography.Text code>PCManagerService</Typography.Text>
                    ）、安装目录与 Named Pipe IPC 路径保持固定不变，改名绝不影响保活守护与防失联 OTA。
                  </li>
                </ul>
              }
            />
          </ProCard>
        </Col>

        {/* 右侧：实时可视化仿真预览卡片 */}
        <Col xs={24} lg={13}>
          <ProCard
            title={
              <Space size={8} style={{ whiteSpace: 'nowrap' }}>
                <DesktopOutlined style={{ color: '#1677ff' }} />
                <span>Windows 客户端实时视觉预览</span>
              </Space>
            }
            bordered
            extra={
              <Space size={6} style={{ flexShrink: 0, whiteSpace: 'nowrap' }}>
                <BulbOutlined style={{ color: previewDark ? '#facc15' : '#64748b' }} />
                <Switch
                  size="small"
                  checked={previewDark}
                  onChange={setPreviewDark}
                  checkedChildren="深色"
                  unCheckedChildren="浅色"
                />
              </Space>
            }
          >
            <Typography.Paragraph
              type="secondary"
              style={{ fontSize: 12.5, marginTop: -4, marginBottom: 14 }}
            >
              随左侧输入框实时联动预览客户端主窗口、系统托盘悬浮气泡与右键菜单。
            </Typography.Paragraph>
            {/* 预览 1：950x550 纯 GPU 原生客户端主窗口仿真 */}
            <div style={{ marginBottom: 10, fontSize: 12, fontWeight: 600, color: '#64748b' }}>
              1. 950×550 客户端主窗口左上角标题栏与系统标题
            </div>
            <div
              style={{
                borderRadius: 12,
                overflow: 'hidden',
                border: `1px solid ${theme.border}`,
                background: theme.winBg,
                boxShadow: '0 14px 32px rgba(15, 23, 42, 0.16)',
                marginBottom: 20,
              }}
            >
              {/* 原生 Win32 窗口标题栏 Caption */}
              <div
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  padding: '8px 12px',
                  background: theme.captionBg,
                  borderBottom: `1px solid ${theme.border}`,
                  fontSize: 12,
                  color: theme.textSecondary,
                }}
              >
                <Space size={8}>
                  <span
                    style={{
                      width: 14,
                      height: 14,
                      borderRadius: 4,
                      background: 'linear-gradient(135deg, #1677ff 0%, #0ea5e9 100%)',
                      display: 'inline-block',
                    }}
                  />
                  <span style={{ color: theme.textPrimary, fontWeight: 600 }}>
                    {livePreviewName} 企业电脑运维客户端
                  </span>
                </Space>
                <Space size={12} style={{ fontSize: 11, color: theme.textSecondary }}>
                  <MinusOutlined />
                  <CloseOutlined />
                </Space>
              </div>

              {/* 左侧 190px 导航栏 + 右侧宽屏配置看板缩略预览 */}
              <div style={{ display: 'flex', minHeight: 224 }}>
                {/* 左侧导航栏 */}
                <div
                  style={{
                    width: 196,
                    flexShrink: 0,
                    background: theme.siderBg,
                    borderRight: `1px solid ${theme.border}`,
                    padding: '14px 12px',
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                  }}
                >
                  <div>
                    {/* 客户端左上角品牌标题 + 翠绿「服务守护中」徽章 */}
                    <div style={{ marginBottom: 14 }}>
                      <div
                        style={{
                          display: 'flex',
                          alignItems: 'center',
                          gap: 8,
                          marginBottom: 8,
                        }}
                      >
                        <span
                          style={{
                            width: 10,
                            height: 10,
                            borderRadius: '50%',
                            background: '#22c55e',
                            boxShadow: '0 0 8px rgba(34, 197, 94, 0.7)',
                            flexShrink: 0,
                          }}
                        />
                        <span
                          style={{
                            color: theme.textPrimary,
                            fontWeight: 700,
                            fontSize: 15,
                            overflow: 'hidden',
                            textOverflow: 'ellipsis',
                            whiteSpace: 'nowrap',
                          }}
                          title={livePreviewName}
                        >
                          {livePreviewName}
                        </span>
                      </div>
                      <span
                        style={{
                          display: 'inline-flex',
                          alignItems: 'center',
                          gap: 5,
                          fontSize: 11,
                          fontWeight: 600,
                          padding: '2px 8px',
                          borderRadius: 999,
                          background: 'rgba(16, 185, 129, 0.16)',
                          color: '#10b981',
                          border: '1px solid rgba(16, 185, 129, 0.35)',
                        }}
                      >
                        <span
                          style={{
                            width: 6,
                            height: 6,
                            borderRadius: '50%',
                            background: '#10b981',
                          }}
                        />
                        服务守护中
                      </span>
                    </div>

                    {/* 模拟侧边菜单 */}
                    <div style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 12 }}>
                      <div
                        style={{
                          padding: '6px 10px',
                          borderRadius: 6,
                          background: theme.menuHover,
                          color: theme.accent,
                          fontWeight: 600,
                        }}
                      >
                        本机概览与配置
                      </div>
                      {['备份与还原', '目录迁移', '系统激活', '网络诊断', '服务器配置'].map(
                        (item) => (
                          <div
                            key={item}
                            style={{
                              padding: '5px 10px',
                              borderRadius: 6,
                              color: theme.textSecondary,
                            }}
                          >
                            {item}
                          </div>
                        ),
                      )}
                    </div>
                  </div>
                </div>

                {/* 右侧双栏硬件概览预览 */}
                <div style={{ flex: 1, padding: 14, display: 'flex', flexDirection: 'column', gap: 10 }}>
                  <div
                    style={{
                      display: 'flex',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                    }}
                  >
                    <div>
                      <div style={{ color: theme.textPrimary, fontWeight: 700, fontSize: 14 }}>
                        FIN-PC-018
                      </div>
                      <div style={{ color: theme.textSecondary, fontSize: 11 }} className="pcm-mono">
                        ZC-2026-0018 · 隧道在线 · 延迟 12ms
                      </div>
                    </div>
                    <span
                      style={{
                        fontSize: 11,
                        padding: '3px 9px',
                        borderRadius: 6,
                        border: `1px solid ${theme.border}`,
                        color: theme.textSecondary,
                      }}
                    >
                      一键复制配置单
                    </span>
                  </div>

                  <div
                    style={{
                      display: 'grid',
                      gridTemplateColumns: '1fr 1fr',
                      gap: 10,
                    }}
                  >
                    <div
                      style={{
                        background: theme.cardBg,
                        border: `1px solid ${theme.border}`,
                        borderRadius: 8,
                        padding: '10px 12px',
                        fontSize: 11.5,
                      }}
                    >
                      <div style={{ color: theme.textSecondary, marginBottom: 4 }}>硬件配置摘要</div>
                      <div style={{ color: theme.textPrimary, fontWeight: 600 }}>
                        Intel Core Ultra 7 155U
                      </div>
                      <div style={{ color: theme.textSecondary, marginTop: 2 }}>
                        32 GB DDR5 · NVMe 512 GB
                      </div>
                    </div>
                    <div
                      style={{
                        background: theme.cardBg,
                        border: `1px solid ${theme.border}`,
                        borderRadius: 8,
                        padding: '10px 12px',
                        fontSize: 11.5,
                      }}
                    >
                      <div style={{ color: theme.textSecondary, marginBottom: 4 }}>配置单导出首行</div>
                      <div
                        className="pcm-mono"
                        style={{
                          color: theme.accent,
                          fontWeight: 600,
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        [{livePreviewName}] 硬件配置单
                      </div>
                      <div style={{ color: theme.textSecondary, marginTop: 2 }}>
                        自动同步当前企业品牌名
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            </div>

            {/* 预览 2：Windows 任务栏系统托盘悬浮提示 + 右键菜单 */}
            <div style={{ marginBottom: 10, fontSize: 12, fontWeight: 600, color: '#64748b' }}>
              2. Windows 任务栏托盘悬浮气泡与右键菜单实时效果
            </div>
            <div
              style={{
                borderRadius: 12,
                border: `1px solid ${theme.border}`,
                background: previewDark
                  ? 'linear-gradient(180deg, #0d1320 0%, #111827 100%)'
                  : 'linear-gradient(180deg, #f1f5f9 0%, #e2e8f0 100%)',
                padding: '18px 18px 0',
                overflow: 'hidden',
              }}
            >
              <Row gutter={16} align="bottom" style={{ marginBottom: 14 }}>
                {/* 托盘右键菜单仿真 */}
                <Col xs={24} sm={13}>
                  <div
                    style={{
                      background: theme.menuBg,
                      border: `1px solid ${theme.border}`,
                      borderRadius: 10,
                      padding: 6,
                      boxShadow: '0 12px 28px rgba(15, 23, 42, 0.22)',
                      fontSize: 12.5,
                    }}
                  >
                    <div
                      style={{
                        padding: '7px 10px',
                        borderRadius: 6,
                        background: theme.menuHover,
                        color: theme.accent,
                        fontWeight: 600,
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                      }}
                    >
                      <AppstoreOutlined />
                      <span
                        style={{
                          overflow: 'hidden',
                          textOverflow: 'ellipsis',
                          whiteSpace: 'nowrap',
                        }}
                      >
                        打开 {livePreviewName} 主面板
                      </span>
                    </div>
                    <div
                      style={{
                        padding: '6px 10px',
                        color: theme.textPrimary,
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                      }}
                    >
                      <SyncOutlined style={{ color: theme.textSecondary }} />
                      <span>立即同步本机状态</span>
                    </div>
                    <div
                      style={{
                        padding: '6px 10px',
                        color: theme.textPrimary,
                        display: 'flex',
                        alignItems: 'center',
                        gap: 8,
                      }}
                    >
                      <CheckCircleOutlined style={{ color: '#10b981' }} />
                      <span>状态：服务守护中</span>
                    </div>
                    <div
                      style={{
                        height: 1,
                        background: theme.border,
                        margin: '4px 6px',
                      }}
                    />
                    <div style={{ padding: '6px 10px', color: theme.textSecondary }}>
                      检查客户端更新
                    </div>
                  </div>
                </Col>

                {/* 托盘悬浮提示气泡仿真 */}
                <Col xs={24} sm={11}>
                  <div
                    style={{
                      display: 'flex',
                      flexDirection: 'column',
                      alignItems: 'flex-end',
                      gap: 8,
                    }}
                  >
                    <div
                      style={{
                        background: theme.menuBg,
                        border: `1px solid ${theme.border}`,
                        borderRadius: 8,
                        padding: '8px 12px',
                        boxShadow: '0 8px 20px rgba(15, 23, 42, 0.18)',
                        color: theme.textPrimary,
                        fontSize: 12,
                        maxWidth: '100%',
                      }}
                    >
                      <Space size={6}>
                        <Badge status="success" />
                        <span style={{ fontWeight: 600 }}>{livePreviewName} · 在线</span>
                      </Space>
                      <div style={{ fontSize: 11, color: theme.textSecondary, marginTop: 2 }}>
                        服务守护中 · 双击打开主面板
                      </div>
                    </div>
                  </div>
                </Col>
              </Row>

              {/* Windows 任务栏右下角托盘条仿真 */}
              <div
                style={{
                  margin: '0 -18px',
                  padding: '8px 18px',
                  background: theme.taskbarBg,
                  borderTop: `1px solid ${theme.border}`,
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  fontSize: 11.5,
                  color: theme.textSecondary,
                }}
              >
                <span>Windows 系统任务栏</span>
                <Space size={12}>
                  <span
                    style={{
                      display: 'inline-flex',
                      alignItems: 'center',
                      gap: 5,
                      padding: '2px 8px',
                      borderRadius: 6,
                      background: theme.menuHover,
                      border: `1px solid ${theme.border}`,
                    }}
                  >
                    <span
                      style={{
                        width: 14,
                        height: 14,
                        borderRadius: 4,
                        background: 'linear-gradient(135deg, #1677ff 0%, #0ea5e9 100%)',
                        display: 'inline-block',
                      }}
                    />
                    <span style={{ color: theme.textPrimary, fontWeight: 600 }}>
                      {livePreviewName}
                    </span>
                  </span>
                  <span className="pcm-mono">14:30</span>
                </Space>
              </div>
            </div>
          </ProCard>
        </Col>
      </Row>
    </PageContainer>
  );
};

export default BrandingPage;

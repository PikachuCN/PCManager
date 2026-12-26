import {
  ApiOutlined,
  CheckCircleOutlined,
  DatabaseOutlined,
  SaveOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard, ProTable } from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import {
  Alert,
  Button,
  Col,
  Form,
  Input,
  InputNumber,
  Row,
  Space,
  Switch,
  Tag,
  message,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  getMcmsConfig,
  listMcmsSyncLogs,
  testMcmsConnection,
  triggerMcmsSync,
  updateMcmsConfig,
} from '@/services/integration';
import { formatTime } from '@/utils/format';

const McmsIntegrationPage: React.FC = () => {
  const [form] = Form.useForm();
  const logActionRef = useRef<ActionType>();
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [testing, setTesting] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [hasSavedSecret, setHasSavedSecret] = useState(false);

  const loadConfig = async () => {
    setLoading(true);
    try {
      const cfg = await getMcmsConfig();
      setHasSavedSecret(Boolean(cfg.hasSecretKey || cfg.secretKey));
      form.setFieldsValue({
        enabled: cfg.enabled,
        baseUrl: cfg.baseUrl,
        accessKey: cfg.accessKey,
        secretKey: '',
        externalSystem: 'pc-mgmt',
        syncIntervalMinutes: cfg.syncIntervalMinutes || 30,
        pushBackHardware: cfg.pushBackHardware,
        autoBindAssetCode: cfg.autoBindAssetCode ?? true,
      });
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadConfig();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleSave = async (values: any) => {
    setSaving(true);
    try {
      await updateMcmsConfig({
        enabled: values.enabled,
        baseUrl: values.baseUrl?.trim(),
        accessKey: values.accessKey?.trim(),
        secretKey: values.secretKey?.trim() || undefined,
        syncIntervalMinutes: values.syncIntervalMinutes,
        pushBackHardware: values.pushBackHardware,
        autoBindAssetCode: values.autoBindAssetCode,
      });
      message.success('MCMS V5 固定资产对接配置已保存（SecretKey 已 AES-256-GCM 加密存储）');
      loadConfig();
    } finally {
      setSaving(false);
    }
  };

  const handleTest = async () => {
    const values = form.getFieldsValue();
    setTesting(true);
    try {
      const res = await testMcmsConnection({
        baseUrl: values.baseUrl?.trim(),
        accessKey: values.accessKey?.trim(),
        secretKey: values.secretKey?.trim() || undefined,
      });
      if (res?.connected) {
        message.success(`MCMS V5 连通测试成功！远端 FixedAsset 台账共 ${res.remoteTotal ?? 0} 条`);
      } else {
        message.warning(res?.message || '连通测试未返回有效数据');
      }
    } finally {
      setTesting(false);
    }
  };

  const handleManualSync = async () => {
    setSyncing(true);
    try {
      const log = await triggerMcmsSync();
      message.success(
        log?.summary ||
          `固定资产对账完成：匹配 ${log?.matchedCount ?? 0} 台，更新 ${log?.updatedCount ?? 0} 台，未匹配 ${log?.unmatchedCount ?? 0} 台`,
      );
      logActionRef.current?.reload();
    } finally {
      setSyncing(false);
    }
  };

  const logColumns: ProColumns<API.McmsSyncLog>[] = [
    { title: 'ID', dataIndex: 'id', width: 70 },
    {
      title: '触发方式',
      dataIndex: 'triggerType',
      width: 105,
      render: (v) => <Tag>{v === 'manual' ? '手动对账' : '定时同步'}</Tag>,
    },
    {
      title: '结果',
      dataIndex: 'status',
      width: 95,
      render: (v) =>
        v === 'success' ? (
          <Tag color="green">成功</Tag>
        ) : v === 'partial' ? (
          <Tag color="orange">部分成功</Tag>
        ) : (
          <Tag color="red">{String(v || '失败')}</Tag>
        ),
    },
    { title: '远端资产数', dataIndex: 'totalRemote', width: 100 },
    { title: '匹配成功', dataIndex: 'matchedCount', width: 90 },
    { title: '更新台账', dataIndex: 'updatedCount', width: 90 },
    { title: '硬件回补', dataIndex: 'pushedBackCount', width: 90 },
    { title: '未匹配', dataIndex: 'unmatchedCount', width: 85 },
    { title: '耗时 (ms)', dataIndex: 'durationMs', width: 90 },
    { title: '对账摘要', dataIndex: 'summary', ellipsis: true },
    { title: '执行时间', dataIndex: 'createdAt', width: 165, render: (_, r) => formatTime(r.createdAt) },
  ];

  return (
    <PageContainer
      title="MCMS V5 固定资产台账对接"
      subTitle="遵循 MCMS V5 X-Access-Key / X-Secret-Key 开放协议，调用 /api/open/fixed-asset 按 HardwareUUID → SN → Hostname 双向对账 ZC-xxxx 资产号与保管人"
    >
      <ProCard
        title={
          <Space>
            <DatabaseOutlined style={{ color: '#1677ff' }} />
            <span>MCMS V5 连接参数与同步策略</span>
          </Space>
        }
        bordered
        loading={loading}
        style={{ marginBottom: 16 }}
        extra={
          <Space>
            <Button icon={<ApiOutlined />} loading={testing} onClick={handleTest}>
              连通性测试
            </Button>
            <Button
              type="primary"
              icon={<SyncOutlined />}
              loading={syncing}
              onClick={handleManualSync}
            >
              立即执行手动对账
            </Button>
          </Space>
        }
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 16 }}
          message="对账映射规则：按 ExternalSystem='pc-mgmt' + ExternalId(HardwareUUID) → SerialNumber(SN) → Hostname 优先级匹配 MCMS V5 FixedAsset，自动同步资产编号（ZC-xxxx）、领用人、存放位置与在用状态。"
        />

        <Form form={form} layout="vertical" onFinish={handleSave}>
          <Row gutter={16}>
            <Col xs={24} md={10}>
              <Form.Item
                name="baseUrl"
                label="MCMS V5 服务地址 (Base URL)"
                rules={[{ required: true, message: '请输入 MCMS V5 服务基础地址' }]}
              >
                <Input placeholder="https://mcms.yourcompany.com" />
              </Form.Item>
            </Col>
            <Col xs={24} md={5}>
              <Form.Item name="externalSystem" label="ExternalSystem 标识（固定）" initialValue="pc-mgmt">
                <Input className="pcm-mono" disabled />
              </Form.Item>
            </Col>
            <Col xs={24} md={4}>
              <Form.Item name="syncIntervalMinutes" label="自动同步周期 (分钟)">
                <InputNumber min={5} max={1440} style={{ width: '100%' }} />
              </Form.Item>
            </Col>
            <Col xs={8} md={5}>
              <Row gutter={8}>
                <Col span={8}>
                  <Form.Item name="enabled" label="定时同步" valuePropName="checked">
                    <Switch checkedChildren="开" unCheckedChildren="关" />
                  </Form.Item>
                </Col>
                <Col span={8}>
                  <Form.Item name="autoBindAssetCode" label="回填编号" valuePropName="checked">
                    <Switch checkedChildren="开" unCheckedChildren="关" />
                  </Form.Item>
                </Col>
                <Col span={8}>
                  <Form.Item name="pushBackHardware" label="硬件回补" valuePropName="checked">
                    <Switch checkedChildren="开" unCheckedChildren="关" />
                  </Form.Item>
                </Col>
              </Row>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item name="accessKey" label="X-Access-Key">
                <Input className="pcm-mono" placeholder="MCMS V5 颁发的 ak_..." />
              </Form.Item>
            </Col>
            <Col xs={24} md={12}>
              <Form.Item
                name="secretKey"
                label={
                  <Space size={6}>
                    <span>X-Secret-Key</span>
                    {hasSavedSecret && (
                      <Tag color="green" icon={<CheckCircleOutlined />}>
                        已加密保存（留空则保持不变）
                      </Tag>
                    )}
                  </Space>
                }
              >
                <Input.Password placeholder="输入新的 sk_... 以覆盖原密钥" />
              </Form.Item>
            </Col>
          </Row>

          <Button type="primary" htmlType="submit" icon={<SaveOutlined />} loading={saving}>
            保存 MCMS 对接配置
          </Button>
        </Form>
      </ProCard>

      <ProTable<API.McmsSyncLog>
        headerTitle="固定资产对账日志（最新倒序）"
        actionRef={logActionRef}
        rowKey="id"
        search={false}
        scroll={{ x: 1120 }}
        request={async (params) => {
          const res = await listMcmsSyncLogs({
            page: params.current || 1,
            pageSize: params.pageSize || 15,
          });
          const { items, total } = normalizePageData<API.McmsSyncLog>(res);
          return { data: items, total, success: true };
        }}
        columns={logColumns}
        pagination={{ defaultPageSize: 15 }}
      />
    </PageContainer>
  );
};

export default McmsIntegrationPage;

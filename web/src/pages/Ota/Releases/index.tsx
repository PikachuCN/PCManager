import {
  CheckCircleOutlined,
  CloudUploadOutlined,
  DeleteOutlined,
  GithubOutlined,
  RocketOutlined,
  SettingOutlined,
  SyncOutlined,
  UploadOutlined,
  WarningOutlined,
} from '@ant-design/icons';
import {
  DrawerForm,
  PageContainer,
  ProCard,
  ProFormDigit,
  ProFormSwitch,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { useAccess } from '@umijs/max';
import {
  Alert,
  Button,
  Col,
  Form,
  Input,
  Modal,
  Popconfirm,
  Progress,
  Radio,
  Row,
  Select,
  Space,
  Statistic,
  Tabs,
  Tag,
  Tooltip,
  Typography,
  Upload,
  message,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import { listDeviceGroups, listDevices } from '@/services/device';
import {
  activateOtaRelease,
  deleteOtaRelease,
  getOtaAutomationConfig,
  listOtaReleases,
  listOtaTasks,
  pushOtaUpgrade,
  syncOtaFromGithub,
  updateOtaAutomationConfig,
  uploadOtaRelease,
} from '@/services/ota';
import { formatBytes, formatTime } from '@/utils/format';

const TASK_PHASE_MAP: Record<string, { text: string; color: string }> = {
  PENDING: { text: '待下发', color: 'default' },
  DOWNLOADING: { text: '下载中', color: 'processing' },
  VERIFYING: { text: '签名校验中', color: 'cyan' },
  INSTALLING: { text: '原子替换中', color: 'blue' },
  INSTALLED: { text: '升级成功', color: 'green' },
  ROLLED_BACK: { text: '自检失败已回滚', color: 'orange' },
  FAILED: { text: '升级失败', color: 'red' },
};

const OtaReleasesPage: React.FC = () => {
  const access = useAccess();
  const relActionRef = useRef<ActionType>();
  const taskActionRef = useRef<ActionType>();

  const [releases, setReleases] = useState<API.AgentRelease[]>([]);
  const [groups, setGroups] = useState<API.DeviceGroup[]>([]);
  const [devices, setDevices] = useState<API.Device[]>([]);
  const [otaCfg, setOtaCfg] = useState<API.OtaAutomationConfig>({
    githubRepo: 'PikachuCN/PCManager',
    autoSyncEnabled: true,
    syncIntervalMinutes: 30,
    autoActivateOnSync: true,
    autoUpgradeEnabled: true,
    maxConsecutiveFailures: 3,
  });

  const [syncingGithub, setSyncingGithub] = useState(false);
  const [cfgDrawerOpen, setCfgDrawerOpen] = useState(false);

  // 本地上传 .exe
  const [uploadOpen, setUploadOpen] = useState(false);
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadVersion, setUploadVersion] = useState('');
  const [uploadChannel, setUploadChannel] = useState('stable');
  const [uploadArch, setUploadArch] = useState('amd64');
  const [uploadSignature, setUploadSignature] = useState('');
  const [uploadNotes, setUploadNotes] = useState('');
  const [uploading, setUploading] = useState(false);

  // 灰度/全量推送弹窗
  const [pushOpen, setPushOpen] = useState(false);
  const [pushTargetRelease, setPushTargetRelease] = useState<API.AgentRelease | null>(null);
  const [pushForm] = Form.useForm();
  const [pushing, setPushing] = useState(false);

  const loadMeta = async () => {
    const [cfg, grps, devs] = await Promise.all([
      getOtaAutomationConfig().catch(() => null),
      listDeviceGroups().catch(() => []),
      listDevices({ page: 1, pageSize: 200 }).catch(() => ({ items: [], total: 0 })),
    ]);
    if (cfg) setOtaCfg((prev) => ({ ...prev, ...cfg }));
    setGroups(Array.isArray(grps) ? grps : []);
    setDevices(normalizePageData<API.Device>(devs).items);
  };

  useEffect(() => {
    loadMeta();
  }, []);

  const activeStable = releases.find((r) => r.isActive && r.channel === 'stable');
  const activeBeta = releases.find((r) => r.isActive && r.channel === 'beta');

  const handleSyncGithub = async () => {
    setSyncingGithub(true);
    try {
      const res = await syncOtaFromGithub({ repo: otaCfg.githubRepo || 'PikachuCN/PCManager' });
      message.success(res?.message || '已完成 GitHub Release 同步检查与 SHA256/Ed25519 校验');
      relActionRef.current?.reload();
      loadMeta();
    } finally {
      setSyncingGithub(false);
    }
  };

  const handleUploadSubmit = async () => {
    if (!uploadFile || !uploadVersion.trim()) {
      message.warning('请选择客户端 .exe 文件并填写版本号（如 v1.0.1）');
      return;
    }
    setUploading(true);
    try {
      await uploadOtaRelease({
        file: uploadFile,
        version: uploadVersion.trim(),
        channel: uploadChannel,
        arch: uploadArch,
        signature: uploadSignature.trim() || undefined,
        releaseNotes: uploadNotes.trim() || undefined,
      });
      message.success('客户端安装包上传并入库成功');
      setUploadOpen(false);
      setUploadFile(null);
      setUploadVersion('');
      setUploadSignature('');
      setUploadNotes('');
      relActionRef.current?.reload();
    } finally {
      setUploading(false);
    }
  };

  const openPushModal = (rel: API.AgentRelease) => {
    setPushTargetRelease(rel);
    pushForm.resetFields();
    pushForm.setFieldsValue({
      targetType: 'all',
      force: false,
    });
    setPushOpen(true);
  };

  const handlePushSubmit = async () => {
    if (!pushTargetRelease) return;
    const values = await pushForm.validateFields();
    setPushing(true);
    try {
      const res = await pushOtaUpgrade({
        releaseId: pushTargetRelease.id,
        groupId: values.targetType === 'group' ? values.groupId : undefined,
        deviceIds: values.targetType === 'devices' ? values.deviceIds : undefined,
        channel: values.targetType === 'channel' ? values.channel : undefined,
        force: values.force,
      });
      message.success(
        `升级任务已创建 ${res?.targetCount ?? 0} 条（即时经隧道下发 ${res?.dispatchedNow ?? 0} 台在线电脑）`,
      );
      setPushOpen(false);
      taskActionRef.current?.reload();
    } finally {
      setPushing(false);
    }
  };

  const releaseColumns: ProColumns<API.AgentRelease>[] = [
    {
      title: '版本号',
      dataIndex: 'version',
      width: 140,
      render: (_, r) => (
        <Space size={6}>
          <b className="pcm-mono">{r.version}</b>
          {r.isActive && <Tag color="green">生效中</Tag>}
        </Space>
      ),
    },
    {
      title: '通道 / 架构',
      width: 140,
      render: (_, r) => (
        <Space size={4}>
          <Tag color={r.channel === 'beta' ? 'purple' : 'blue'}>{r.channel}</Tag>
          <Tag className="pcm-mono">{r.arch || 'amd64'}</Tag>
        </Space>
      ),
    },
    {
      title: '来源',
      dataIndex: 'source',
      width: 110,
      render: (_, r) =>
        r.source === 'github' ? (
          <Tag icon={<GithubOutlined />} color="geekblue">
            GitHub
          </Tag>
        ) : (
          <Tag icon={<UploadOutlined />}>本地上传</Tag>
        ),
    },
    {
      title: '体积',
      dataIndex: 'fileSize',
      width: 100,
      render: (_, r) => formatBytes(r.fileSize),
    },
    {
      title: 'SHA256 / 签名校验',
      dataIndex: 'sha256',
      width: 220,
      render: (_, r) => (
        <Space size={4}>
          <Tooltip title={r.sha256}>
            <Typography.Text code style={{ fontSize: 11 }}>
              {r.sha256 ? `${r.sha256.slice(0, 14)}...` : '-'}
            </Typography.Text>
          </Tooltip>
          {r.signature && <Tag color="cyan">Ed25519</Tag>}
        </Space>
      ),
    },
    { title: '发布说明', dataIndex: 'releaseNotes', ellipsis: true },
    { title: '发布时间', dataIndex: 'createdAt', width: 165, render: (_, r) => formatTime(r.createdAt) },
    {
      title: '操作',
      valueType: 'option',
      width: 235,
      fixed: 'right',
      render: (_, r) => [
        access.canPushOta && (
          <Button
            key="push"
            type="link"
            size="small"
            icon={<RocketOutlined />}
            onClick={() => openPushModal(r)}
          >
            推送升级
          </Button>
        ),
        access.canManageOtaRelease && !r.isActive && (
          <Button
            key="activate"
            type="link"
            size="small"
            icon={<CheckCircleOutlined />}
            onClick={async () => {
              await activateOtaRelease(r.id);
              message.success(`已将 ${r.version} 设为 ${r.channel} 通道当前生效版本`);
              relActionRef.current?.reload();
            }}
          >
            设为生效
          </Button>
        ),
        access.canManageOtaRelease && (
          <Popconfirm
            key="del"
            title={`确认删除版本 ${r.version}？`}
            onConfirm={async () => {
              await deleteOtaRelease(r.id);
              message.success('版本包已删除');
              relActionRef.current?.reload();
            }}
          >
            <Button type="link" size="small" danger icon={<DeleteOutlined />}>
              删除
            </Button>
          </Popconfirm>
        ),
      ],
    },
  ];

  const taskColumns: ProColumns<API.OtaTask>[] = [
    { title: '任务 ID', dataIndex: 'id', width: 80 },
    {
      title: '受管电脑',
      dataIndex: 'machineName',
      width: 175,
      render: (_, r) => r.deviceName || r.machineName || `设备 #${r.deviceId}`,
    },
    {
      title: '目标版本 / 通道',
      width: 165,
      render: (_, r) => (
        <Space size={4}>
          <b className="pcm-mono">{r.targetVersion || '-'}</b>
          {r.channel && <Tag>{r.channel}</Tag>}
        </Space>
      ),
    },
    {
      title: '升级阶段与熔断标识',
      dataIndex: 'phase',
      width: 215,
      render: (_, r) => {
        const phaseKey = (r.phase || 'PENDING').toUpperCase();
        const st = TASK_PHASE_MAP[phaseKey] || { text: phaseKey, color: 'default' };
        const broken =
          phaseKey === 'ROLLED_BACK' ||
          (r.errorMessage && r.errorMessage.includes('熔断'));
        return (
          <Space size={4} wrap>
            <Tag color={st.color}>{st.text}</Tag>
            {broken && (
              <Tooltip title="同一版本连续升级失败 3 次已自动熔断切入 manual 通道，防止死循环失联">
                <Tag color="red" icon={<WarningOutlined />}>
                  3次熔断/回滚保护
                </Tag>
              </Tooltip>
            )}
          </Space>
        );
      },
    },
    {
      title: '进度',
      width: 120,
      render: (_, r) => {
        const pct =
          r.status === 2 || r.phase === 'INSTALLED'
            ? 100
            : r.phase === 'INSTALLING'
            ? 80
            : r.phase === 'VERIFYING'
            ? 60
            : r.phase === 'DOWNLOADING'
            ? 35
            : 10;
        return (
          <Progress
            percent={pct}
            size="small"
            status={r.status === 3 || r.phase === 'FAILED' || r.phase === 'ROLLED_BACK' ? 'exception' : undefined}
          />
        );
      },
    },
    { title: '失败原因 / 回滚日志', dataIndex: 'errorMessage', ellipsis: true },
    {
      title: '更新时间',
      dataIndex: 'updatedAt',
      width: 165,
      render: (_, r) => formatTime(r.updatedAt || r.createdAt),
    },
  ];

  return (
    <PageContainer
      title="OTA 客户端版本发布与自动升级中心"
      subTitle="直连 PikachuCN/PCManager GitHub Releases 自动同步校验 .exe，支持通道生效管理、灰度推送与连续失败 3 次自动熔断保护"
      extra={[
        access.canManageOtaRelease && (
          <Button
            key="cfg"
            icon={<SettingOutlined />}
            onClick={() => setCfgDrawerOpen(true)}
          >
            GitHub 自动同步设置
          </Button>
        ),
        access.canManageOtaRelease && (
          <Button
            key="upload"
            icon={<CloudUploadOutlined />}
            onClick={() => setUploadOpen(true)}
          >
            本地上传 .exe
          </Button>
        ),
        access.canManageOtaRelease && (
          <Button
            key="github"
            type="primary"
            icon={<SyncOutlined />}
            loading={syncingGithub}
            onClick={handleSyncGithub}
          >
            一键同步 GitHub Release
          </Button>
        ),
      ]}
    >
      {/* 顶部通道状态总览 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} md={8}>
          <ProCard bordered className="pcm-stat-card">
            <Statistic
              title="正式版生效版本 (stable)"
              value={activeStable?.version || '暂未设置'}
              valueStyle={{ color: '#1677ff', fontFamily: 'monospace' }}
            />
            <div style={{ marginTop: 6, fontSize: 12, color: '#64748b' }}>
              {activeStable ? `架构 ${activeStable.arch} · ${formatBytes(activeStable.fileSize)}` : '请同步或上传安装包并激活'}
            </div>
          </ProCard>
        </Col>
        <Col xs={24} md={8}>
          <ProCard bordered className="pcm-stat-card">
            <Statistic
              title="灰度版生效版本 (beta)"
              value={activeBeta?.version || '暂未设置'}
              valueStyle={{ color: '#7c3aed', fontFamily: 'monospace' }}
            />
            <div style={{ marginTop: 6, fontSize: 12, color: '#64748b' }}>
              {activeBeta ? `架构 ${activeBeta.arch} · ${formatBytes(activeBeta.fileSize)}` : '用于少量电脑灰度验证'}
            </div>
          </ProCard>
        </Col>
        <Col xs={24} md={8}>
          <ProCard bordered className="pcm-stat-card">
            <Statistic
              title="GitHub 上游同步源"
              value={otaCfg.githubRepo || 'PikachuCN/PCManager'}
              valueStyle={{ fontSize: 18 }}
              prefix={<GithubOutlined />}
            />
            <div style={{ marginTop: 6, fontSize: 12, color: '#64748b' }}>
              自动同步：{otaCfg.autoSyncEnabled ? `每 ${otaCfg.syncIntervalMinutes} 分钟` : '已关闭'} ·
              熔断阈值：{otaCfg.maxConsecutiveFailures || 3} 次
            </div>
          </ProCard>
        </Col>
      </Row>

      <Tabs
        type="card"
        items={[
          {
            key: 'releases',
            label: '客户端版本库 (Releases)',
            children: (
              <ProTable<API.AgentRelease>
                actionRef={relActionRef}
                rowKey="id"
                search={false}
                scroll={{ x: 1180 }}
                request={async (params) => {
                  const res = await listOtaReleases({
                    page: params.current || 1,
                    pageSize: params.pageSize || 15,
                  });
                  const { items, total } = normalizePageData<API.AgentRelease>(res);
                  setReleases(items);
                  return { data: items, total, success: true };
                }}
                columns={releaseColumns}
                pagination={{ defaultPageSize: 15 }}
              />
            ),
          },
          {
            key: 'tasks',
            label: '升级推送任务与熔断追踪',
            children: (
              <ProTable<API.OtaTask>
                actionRef={taskActionRef}
                rowKey="id"
                search={false}
                scroll={{ x: 1100 }}
                request={async (params) => {
                  const res = await listOtaTasks({
                    page: params.current || 1,
                    pageSize: params.pageSize || 20,
                  });
                  const { items, total } = normalizePageData<API.OtaTask>(res);
                  return { data: items, total, success: true };
                }}
                columns={taskColumns}
                pagination={{ defaultPageSize: 20, showSizeChanger: true }}
              />
            ),
          },
        ]}
      />

      {/* 本地上传 .exe 弹窗 */}
      <Modal
        title="本地上传 Windows 客户端安装包 (.exe)"
        open={uploadOpen}
        onCancel={() => setUploadOpen(false)}
        onOk={handleUploadSubmit}
        confirmLoading={uploading}
        destroyOnClose
        width={520}
      >
        <Space direction="vertical" style={{ width: '100%', marginTop: 8 }} size={12}>
          <Upload.Dragger
            maxCount={1}
            accept=".exe"
            beforeUpload={(file) => {
              setUploadFile(file);
              const verMatch = file.name.match(/v?\d+\.\d+\.\d+(-[a-zA-Z0-9.]+)?/);
              if (verMatch && !uploadVersion) {
                setUploadVersion(verMatch[0].startsWith('v') ? verMatch[0] : `v${verMatch[0]}`);
              }
              return false;
            }}
            onRemove={() => setUploadFile(null)}
          >
            <p className="ant-upload-drag-icon">
              <CloudUploadOutlined />
            </p>
            <p className="ant-upload-text">点击或拖拽 pcmanager-agent.exe 到此处上传</p>
            <p className="ant-upload-hint">服务端将自动计算 SHA256 哈希供客户端原子替换前校验</p>
          </Upload.Dragger>

          <Row gutter={12}>
            <Col span={12}>
              <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>版本号 *</div>
              <Input
                className="pcm-mono"
                placeholder="例如 v1.1.0"
                value={uploadVersion}
                onChange={(e) => setUploadVersion(e.target.value)}
              />
            </Col>
            <Col span={6}>
              <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>发布通道</div>
              <Select
                style={{ width: '100%' }}
                value={uploadChannel}
                onChange={setUploadChannel}
                options={[
                  { label: 'stable', value: 'stable' },
                  { label: 'beta', value: 'beta' },
                ]}
              />
            </Col>
            <Col span={6}>
              <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>CPU 架构</div>
              <Select
                style={{ width: '100%' }}
                value={uploadArch}
                onChange={setUploadArch}
                options={[
                  { label: 'amd64', value: 'amd64' },
                  { label: 'arm64', value: 'arm64' },
                ]}
              />
            </Col>
          </Row>

          <div>
            <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>
              Ed25519 签名（.sig Base64，服务端配置 PCM_OTA_PUBLIC_KEY 时必填）
            </div>
            <Input
              className="pcm-mono"
              placeholder="可选：粘贴对应 .sig 文件中的 Base64 签名"
              value={uploadSignature}
              onChange={(e) => setUploadSignature(e.target.value)}
            />
          </div>

          <div>
            <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>发布更新说明</div>
            <Input.TextArea
              rows={3}
              placeholder="记录本版本修复与优化内容"
              value={uploadNotes}
              onChange={(e) => setUploadNotes(e.target.value)}
            />
          </div>
        </Space>
      </Modal>

      {/* 灰度/全量推送弹窗 */}
      <Modal
        title={`推送 OTA 升级 — ${pushTargetRelease?.version || ''} (${pushTargetRelease?.channel || ''})`}
        open={pushOpen}
        onCancel={() => setPushOpen(false)}
        onOk={handlePushSubmit}
        confirmLoading={pushing}
        okText="确认下发升级"
        destroyOnClose
        width={560}
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 14 }}
          message="免 UAC 原子升级保护：客户端由系统服务自动完成 SHA256/Ed25519 校验、备份 .old.exe、替换自检；若启动失败自动回滚，连续失败 3 次自动熔断切入 manual 通道。"
        />
        <Form form={pushForm} layout="vertical">
          <Form.Item name="targetType" label="推送目标范围">
            <Radio.Group>
              <Radio value="all">全部在线匹配电脑</Radio>
              <Radio value="group">按设备分组灰度</Radio>
              <Radio value="devices">指定单台/多台电脑</Radio>
              <Radio value="channel">按升级通道</Radio>
            </Radio.Group>
          </Form.Item>

          <Form.Item noStyle shouldUpdate={(p, c) => p.targetType !== c.targetType}>
            {({ getFieldValue }) => {
              const t = getFieldValue('targetType');
              if (t === 'group') {
                return (
                  <Form.Item
                    name="groupId"
                    label="选择目标设备分组"
                    rules={[{ required: true, message: '请选择目标分组' }]}
                  >
                    <Select
                      placeholder="请选择分组"
                      options={groups.map((g) => ({ label: g.name, value: g.id }))}
                    />
                  </Form.Item>
                );
              }
              if (t === 'devices') {
                return (
                  <Form.Item
                    name="deviceIds"
                    label="选择目标电脑"
                    rules={[{ required: true, message: '请至少选择一台电脑' }]}
                  >
                    <Select
                      mode="multiple"
                      showSearch
                      optionFilterProp="label"
                      placeholder="搜索并选择电脑"
                      options={devices.map((d) => ({
                        label: `${d.deviceName || d.machineName || d.hostname} (${d.clientVersion || '-'})`,
                        value: d.id,
                      }))}
                    />
                  </Form.Item>
                );
              }
              if (t === 'channel') {
                return (
                  <Form.Item
                    name="channel"
                    label="选择目标通道"
                    rules={[{ required: true, message: '请选择通道' }]}
                  >
                    <Select
                      options={[
                        { label: 'stable (正式版)', value: 'stable' },
                        { label: 'beta (灰度版)', value: 'beta' },
                      ]}
                    />
                  </Form.Item>
                );
              }
              return null;
            }}
          </Form.Item>
        </Form>
      </Modal>

      {/* GitHub 自动同步策略抽屉 */}
      <DrawerForm
        title="GitHub Auto-OTA 自动同步配置"
        open={cfgDrawerOpen}
        onOpenChange={setCfgDrawerOpen}
        initialValues={otaCfg}
        width={520}
        drawerProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          await updateOtaAutomationConfig(values);
          message.success('OTA 自动同步策略已更新');
          setCfgDrawerOpen(false);
          loadMeta();
          return true;
        }}
      >
        <ProFormText
          name="githubRepo"
          label="GitHub 仓库 (owner/repo)"
          rules={[{ required: true }]}
          placeholder="PikachuCN/PCManager"
        />
        <ProFormText.Password
          name="githubToken"
          label="GitHub Personal Access Token（可选，私有库或提升限额时填写）"
          placeholder="留空保持不变"
        />
        <ProFormSwitch name="autoSyncEnabled" label="开启定时轮询 GitHub Releases" />
        <ProFormDigit
          name="syncIntervalMinutes"
          label="轮询周期 (分钟)"
          min={5}
          max={1440}
        />
        <ProFormSwitch name="autoActivateOnSync" label="拉取到新正式版后自动设为生效版本" />
        <ProFormSwitch name="autoUpgradeEnabled" label="自动向对应通道在线电脑排程推送" />
        <ProFormDigit
          name="maxConsecutiveFailures"
          label="单机连续失败熔断次数阈值"
          min={1}
          max={10}
        />
      </DrawerForm>
    </PageContainer>
  );
};

export default OtaReleasesPage;

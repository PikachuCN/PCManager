import {
  CheckCircleOutlined,
  CodeOutlined,
  CopyOutlined,
  DeleteOutlined,
  DownloadOutlined,
  PlusOutlined,
  WindowsOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProCard,
  ProFormDateTimePicker,
  ProFormDigit,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import {
  Alert,
  Button,
  Col,
  Input,
  Popconfirm,
  Row,
  Select,
  Space,
  Steps,
  Tag,
  Typography,
  message,
} from 'antd';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import {
  createEnrollmentToken,
  deleteEnrollmentToken,
  listDeviceGroups,
  listEnrollmentTokens,
  updateEnrollmentToken,
} from '@/services/device';
import { copyText, formatTime } from '@/utils/format';

const ProvisionPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [groups, setGroups] = useState<API.DeviceGroup[]>([]);
  const [tokens, setTokens] = useState<API.EnrollmentToken[]>([]);
  const [createOpen, setCreateOpen] = useState(false);

  // 一键装机命令生成器状态
  const [serverOrigin, setServerOrigin] = useState(() =>
    typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:5000',
  );
  const [selectedTokenId, setSelectedTokenId] = useState<number | undefined>();

  const loadMeta = async () => {
    const [gList, tList] = await Promise.all([
      listDeviceGroups().catch(() => []),
      listEnrollmentTokens().catch(() => []),
    ]);
    const gArr = Array.isArray(gList) ? gList : [];
    const tArr = Array.isArray(tList) ? tList : [];
    setGroups(gArr);
    setTokens(tArr);
    if (!selectedTokenId && tArr.length > 0) {
      const active = tArr.find((t) => t.enabled) || tArr[0];
      setSelectedTokenId(active.id);
    }
  };

  useEffect(() => {
    loadMeta();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const currentToken = useMemo(
    () => tokens.find((t) => t.id === selectedTokenId) || tokens[0],
    [tokens, selectedTokenId],
  );

  const normalizedOrigin = serverOrigin.trim().replace(/\/+$/, '');
  const installScriptUrl = currentToken
    ? `${normalizedOrigin}/api/v1/provision/install.ps1?token=${encodeURIComponent(currentToken.token)}`
    : `${normalizedOrigin}/api/v1/provision/install.ps1?token=<请先创建注册口令>`;

  const oneLinerCmd = `irm "${installScriptUrl}" | iex`;
  const offlineCmd = `pcmanager-agent.exe --install --server-url "${normalizedOrigin}" --token "${
    currentToken?.token || '<TOKEN>'
  }"`;
  const latestExeUrl = `${normalizedOrigin}/api/v1/agent/releases/download-latest`;

  const columns: ProColumns<API.EnrollmentToken>[] = [
    { title: '口令名称', dataIndex: 'name', width: 170 },
    {
      title: '注册口令 (Token)',
      dataIndex: 'token',
      width: 240,
      render: (_, r) => (
        <Space size={4}>
          <Typography.Text code className="pcm-mono">
            {r.token}
          </Typography.Text>
          <Button
            type="link"
            size="small"
            icon={<CopyOutlined />}
            onClick={() => copyText(r.token, '注册口令已复制')}
          />
        </Space>
      ),
    },
    {
      title: '自动归属分组',
      dataIndex: 'groupName',
      width: 130,
      render: (_, r) => (r.groupName ? <Tag color="blue">{r.groupName}</Tag> : <Tag>默认分组</Tag>),
    },
    {
      title: '使用次数',
      width: 110,
      render: (_, r) => (
        <span className="pcm-mono">
          <b>{r.usedCount}</b> / {r.maxUses > 0 ? r.maxUses : '不限'}
        </span>
      ),
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 90,
      render: (_, r) => (r.enabled ? <Tag color="green">启用</Tag> : <Tag>停用</Tag>),
    },
    {
      title: '过期时间',
      dataIndex: 'expiresAt',
      width: 165,
      render: (_, r) => (r.expiresAt ? formatTime(r.expiresAt) : '长期有效'),
    },
    { title: '备注', dataIndex: 'remark', ellipsis: true },
    {
      title: '操作',
      valueType: 'option',
      width: 210,
      render: (_, r) => [
        <Button
          key="use"
          type="link"
          size="small"
          onClick={() => {
            setSelectedTokenId(r.id);
            message.info(`已切换上方装机命令至口令「${r.name}」`);
          }}
        >
          生成命令
        </Button>,
        <Button
          key="toggle"
          type="link"
          size="small"
          onClick={async () => {
            await updateEnrollmentToken(r.id, { enabled: !r.enabled });
            message.success(r.enabled ? '口令已停用' : '口令已启用');
            actionRef.current?.reload();
            loadMeta();
          }}
        >
          {r.enabled ? '停用' : '启用'}
        </Button>,
        <Popconfirm
          key="del"
          title="确认删除该注册口令？已上线电脑不受影响。"
          onConfirm={async () => {
            await deleteEnrollmentToken(r.id);
            message.success('注册口令已删除');
            actionRef.current?.reload();
            loadMeta();
          }}
        >
          <Button type="link" size="small" danger icon={<DeleteOutlined />}>
            删除
          </Button>
        </Popconfirm>,
      ],
    },
  ];

  return (
    <PageContainer
      title="新机一键入库与装机中心"
      subTitle="创建按部门分组的注册口令，生成一行 PowerShell 静默装机命令：自动下载校验客户端、注册 Windows 系统服务并绑定分组上线"
    >
      {/* PowerShell 一键静默装机命令生成器 */}
      <Row gutter={[16, 16]} style={{ marginBottom: 16 }}>
        <Col xs={24} lg={16}>
          <ProCard
            title={
              <Space>
                <CodeOutlined style={{ color: '#1677ff' }} />
                <span>PowerShell 一键静默装机命令生成器</span>
              </Space>
            }
            bordered
            extra={
              <Button
                type="primary"
                icon={<CopyOutlined />}
                onClick={() => copyText(oneLinerCmd, 'PowerShell 一键装机命令已复制')}
              >
                复制一键装机命令
              </Button>
            }
          >
            <Row gutter={12} style={{ marginBottom: 14 }}>
              <Col xs={24} md={12}>
                <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>
                  1. 选择注册口令（决定新电脑自动加入的分组）
                </div>
                <Select
                  style={{ width: '100%' }}
                  placeholder="请先在下方创建并选择注册口令"
                  value={currentToken?.id}
                  onChange={setSelectedTokenId}
                  options={tokens.map((t) => ({
                    label: `${t.name} (${t.groupName || '默认分组'}${t.enabled ? '' : ' · 已停用'})`,
                    value: t.id,
                  }))}
                />
              </Col>
              <Col xs={24} md={12}>
                <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>
                  2. 服务端可达地址（新电脑将向此地址建立 Smux 隧道）
                </div>
                <Input
                  className="pcm-mono"
                  value={serverOrigin}
                  onChange={(e) => setServerOrigin(e.target.value)}
                  placeholder="https://pc.yourcompany.com"
                />
              </Col>
            </Row>

            <Alert
              type="info"
              showIcon
              style={{ marginBottom: 12 }}
              message="在新电脑上以「管理员身份」打开 Windows PowerShell，粘贴下方单行命令回车即可全自动部署："
            />

            <div className="pcm-terminal" style={{ marginBottom: 12, fontSize: 13 }}>
              {oneLinerCmd}
            </div>

            <Space wrap>
              <Button
                size="small"
                icon={<CopyOutlined />}
                onClick={() => copyText(oneLinerCmd, '在线装机命令已复制')}
              >
                复制在线脚本命令
              </Button>
              <Button
                size="small"
                icon={<CopyOutlined />}
                onClick={() => copyText(offlineCmd, '离线安装参数已复制')}
              >
                复制离线包安装命令
              </Button>
              <Button
                size="small"
                icon={<DownloadOutlined />}
                href={latestExeUrl}
                target="_blank"
              >
                下载最新离线客户端 (.exe)
              </Button>
            </Space>
          </ProCard>
        </Col>

        <Col xs={24} lg={8}>
          <ProCard
            title={
              <Space>
                <WindowsOutlined style={{ color: '#0ea5e9' }} />
                <span>静默装机全流程说明</span>
              </Space>
            }
            bordered
          >
            <Steps
              direction="vertical"
              size="small"
              current={3}
              items={[
                {
                  title: '拉取校验客户端二进制',
                  description: '脚本自动从服务端下载最新签名 pcmanager-agent.exe 并校验 SHA256。',
                  icon: <CheckCircleOutlined />,
                },
                {
                  title: '一机一密安全入库',
                  description: '采集 HardwareUUID 换取唯一 DeviceSecret，自动归入对应部门分组。',
                  icon: <CheckCircleOutlined />,
                },
                {
                  title: '注册双角色守护服务',
                  description: '安装 PCManagerService 系统服务与桌面托盘，开机未登录即在线。',
                  icon: <CheckCircleOutlined />,
                },
              ]}
            />
          </ProCard>
        </Col>
      </Row>

      {/* 注册口令管理表 */}
      <ProTable<API.EnrollmentToken>
        headerTitle="新机注册口令列表"
        actionRef={actionRef}
        rowKey="id"
        search={false}
        toolBarRender={() => [
          <Button
            key="add"
            type="primary"
            icon={<PlusOutlined />}
            onClick={() => setCreateOpen(true)}
          >
            新建注册口令
          </Button>,
        ]}
        request={async () => {
          const list = await listEnrollmentTokens();
          const arr = Array.isArray(list) ? list : [];
          setTokens(arr);
          return { data: arr, total: arr.length, success: true };
        }}
        columns={columns}
        pagination={false}
      />

      <ModalForm
        title="新建注册口令"
        open={createOpen}
        onOpenChange={setCreateOpen}
        grid
        rowProps={{ gutter: 16 }}
        width={620}
        modalProps={{ destroyOnClose: true }}
        initialValues={{ enabled: true, maxUses: 0 }}
        onFinish={async (values) => {
          await createEnrollmentToken(values);
          message.success('新机注册口令已创建');
          setCreateOpen(false);
          actionRef.current?.reload();
          loadMeta();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="口令名称"
          colProps={{ span: 12 }}
          rules={[{ required: true, message: '请输入口令名称' }]}
          placeholder="例如：华南销售部新机入库"
        />
        <ProFormSelect
          name="groupId"
          label="自动归属设备分组"
          colProps={{ span: 12 }}
          options={groups.map((g) => ({ label: g.name, value: g.id }))}
          placeholder="不选则进入默认分组"
        />
        <ProFormDigit
          name="maxUses"
          label="最大可用次数 (0 表示不限)"
          colProps={{ span: 12 }}
          min={0}
        />
        <ProFormDateTimePicker
          name="expiresAt"
          label="过期时间（可选）"
          colProps={{ span: 12 }}
        />
        <ProFormSwitch name="enabled" label="创建后立即启用" colProps={{ span: 12 }} />
        <ProFormTextArea name="remark" label="备注说明" colProps={{ span: 24 }} />
      </ModalForm>
    </PageContainer>
  );
};

export default ProvisionPage;

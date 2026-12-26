import {
  CopyOutlined,
  DeleteOutlined,
  EditOutlined,
  KeyOutlined,
  PlusOutlined,
  SyncOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormCheckbox,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { Alert, Button, Modal, Popconfirm, Space, Tabs, Tag, Typography, message } from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  createOpenApiKey,
  deleteOpenApiKey,
  getCrmIntegrationStatus,
  getOpenApiKeyById,
  listOpenApiKeys,
  listOpenApiLogs,
  listOpenApiPermissions,
  rotateOpenApiKeySecret,
  updateOpenApiKey,
} from '@/services/integration';
import { copyText, formatTime } from '@/utils/format';

const DEFAULT_OPENAPI_PERMS: API.OpenApiPermissionDef[] = [
  { code: 'openapi:device:list', name: '查询电脑台账列表', module: '设备接口', description: '分页查询托管电脑状态与资产信息' },
  { code: 'openapi:device:detail', name: '查询电脑设备详情', module: '设备接口', description: '按 ID/UUID/资产号查询单台详情' },
  { code: 'openapi:wechat:stats', name: '查询微信数字资产统计', module: '微信资产', description: '查询受管号、去重客户与撞单统计' },
];

function extractPermissionList(r: API.OpenApiKey): string[] {
  if (Array.isArray(r.permissionList)) return r.permissionList;
  if (Array.isArray(r.permissions)) return r.permissions;
  if (typeof r.permissions === 'string' && r.permissions.trim()) {
    try {
      const parsed = JSON.parse(r.permissions);
      if (Array.isArray(parsed)) return parsed;
    } catch {}
  }
  return [];
}

const OpenApiPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [permDefs, setPermDefs] = useState<API.OpenApiPermissionDef[]>(DEFAULT_OPENAPI_PERMS);
  const [crmStatus, setCrmStatus] = useState<{ configured: boolean; endpoint?: string } | null>(
    null,
  );
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<API.OpenApiKey | null>(null);
  const [revealPair, setRevealPair] = useState<{ accessKey: string; secretKey: string } | null>(
    null,
  );

  useEffect(() => {
    listOpenApiPermissions()
      .then((list) => {
        if (Array.isArray(list) && list.length > 0) setPermDefs(list);
      })
      .catch(() => {});
    getCrmIntegrationStatus()
      .then((st) => setCrmStatus(st))
      .catch(() => {});
  }, []);

  const openEdit = async (record: API.OpenApiKey) => {
    let fresh = record;
    try {
      fresh = await getOpenApiKeyById(record.id);
    } catch {}
    setEditing(fresh);
    setModalOpen(true);
  };

  const columns: ProColumns<API.OpenApiKey>[] = [
    { title: '应用名称', dataIndex: 'name', width: 170 },
    {
      title: 'AccessKey (ak_)',
      dataIndex: 'accessKeyId',
      width: 255,
      render: (_, r) => (
        <Space size={4}>
          <Typography.Text code className="pcm-mono">
            {r.accessKeyId}
          </Typography.Text>
          {r.accessKeyId && (
            <Button
              type="link"
              size="small"
              icon={<CopyOutlined />}
              onClick={() => copyText(r.accessKeyId, 'AccessKey 已复制')}
            />
          )}
        </Space>
      ),
    },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 85,
      render: (_, r) => (r.enabled ? <Tag color="green">启用</Tag> : <Tag>停用</Tag>),
    },
    {
      title: '已授 OpenAPI 权限',
      render: (_, r) => (
        <Space size={4} wrap>
          {extractPermissionList(r).map((p) => (
            <Tag key={p} color="blue" className="pcm-mono" style={{ fontSize: 11 }}>
              {p}
            </Tag>
          ))}
        </Space>
      ),
    },
    { title: '累计调用', dataIndex: 'callCount', width: 95, render: (v) => v ?? 0 },
    { title: '最近来源 IP', dataIndex: 'lastUsedIp', width: 130, render: (v) => v || '—' },
    { title: '最近调用', dataIndex: 'lastUsedAt', width: 165, render: (_, r) => formatTime(r.lastUsedAt) },
    {
      title: '操作',
      valueType: 'option',
      width: 210,
      fixed: 'right',
      render: (_, r) => [
        <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEdit(r)}>
          编辑
        </Button>,
        <Popconfirm
          key="rotate"
          title="轮换 SecretKey 后旧 sk_ 将立即失效，是否继续？"
          onConfirm={async () => {
            const pair = await rotateOpenApiKeySecret(r.id);
            setRevealPair(pair);
            actionRef.current?.reload();
          }}
        >
          <Button type="link" size="small" icon={<SyncOutlined />}>
            轮换密钥
          </Button>
        </Popconfirm>,
        <Popconfirm
          key="del"
          title="确认永久吊销并删除该 OpenAPI 密钥？"
          onConfirm={async () => {
            await deleteOpenApiKey(r.id);
            message.success('OpenAPI 密钥已吊销删除');
            actionRef.current?.reload();
          }}
        >
          <Button type="link" size="small" danger icon={<DeleteOutlined />}>
            删除
          </Button>
        </Popconfirm>,
      ],
    },
  ];

  const logColumns: ProColumns<API.OpenApiLog>[] = [
    { title: '时间', dataIndex: 'createdAt', width: 165, render: (_, r) => formatTime(r.createdAt) },
    { title: 'AccessKey', dataIndex: 'accessKeyId', width: 220, render: (v) => <span className="pcm-mono">{String(v)}</span> },
    { title: '方法', dataIndex: 'method', width: 80, render: (v) => <Tag color="blue">{String(v)}</Tag> },
    { title: '接口路径', dataIndex: 'endpoint', render: (v) => <span className="pcm-mono">{String(v)}</span> },
    {
      title: '状态码',
      dataIndex: 'statusCode',
      width: 85,
      render: (_, r) => <Tag color={r.statusCode < 400 ? 'green' : 'red'}>{r.statusCode}</Tag>,
    },
    { title: '来源 IP', dataIndex: 'clientIp', width: 130 },
    { title: '耗时 (ms)', dataIndex: 'durationMs', width: 90 },
  ];

  return (
    <PageContainer
      title="PCManager 开放平台 OpenAPI 密钥管理"
      subTitle="统一管理对外 ak_ / sk_ 认证凭据，支持 MCMS V5 与企业 CRM 系统经由 X-Access-Key / X-Secret-Key 安全集成"
    >
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 16 }}
        message={
          <Space wrap>
            <span>
              开放接口：/api/open/v1/&#123;devices, devices/:id, wechat/stats&#125;（X-Access-Key + X-Secret-Key）
            </span>
            {crmStatus && (
              <Tag color={crmStatus.configured ? 'green' : 'default'}>
                CRM 兼容接口 (/api/crm/*)：{crmStatus.configured ? '已配置 X-Api-Key' : '未启用'}
              </Tag>
            )}
          </Space>
        }
      />

      <Tabs
        type="card"
        items={[
          {
            key: 'keys',
            label: 'OpenAPI 凭据管理 (ak_/sk_)',
            children: (
              <ProTable<API.OpenApiKey>
                actionRef={actionRef}
                rowKey="id"
                search={false}
                scroll={{ x: 1180 }}
                toolBarRender={() => [
                  <Button
                    key="add"
                    type="primary"
                    icon={<PlusOutlined />}
                    onClick={() => {
                      setEditing(null);
                      setModalOpen(true);
                    }}
                  >
                    创建 OpenAPI 密钥
                  </Button>,
                ]}
                request={async () => {
                  const list = await listOpenApiKeys();
                  const arr = Array.isArray(list) ? list : [];
                  return { data: arr, total: arr.length, success: true };
                }}
                columns={columns}
                pagination={false}
              />
            ),
          },
          {
            key: 'logs',
            label: 'OpenAPI 调用审计日志',
            children: (
              <ProTable<API.OpenApiLog>
                rowKey="id"
                search={false}
                scroll={{ x: 1000 }}
                request={async (params) => {
                  const res = await listOpenApiLogs({
                    page: params.current || 1,
                    pageSize: params.pageSize || 20,
                  });
                  const { items, total } = normalizePageData<API.OpenApiLog>(res);
                  return { data: items, total, success: true };
                }}
                columns={logColumns}
                pagination={{ defaultPageSize: 20 }}
              />
            ),
          },
        ]}
      />

      <ModalForm
        title={editing ? `编辑 OpenAPI 密钥 — ${editing.name}` : '创建新的 OpenAPI 密钥 (ak_/sk_)'}
        open={modalOpen}
        onOpenChange={setModalOpen}
        initialValues={
          editing
            ? {
                name: editing.name,
                permissions: extractPermissionList(editing),
                enabled: editing.enabled,
                remark: editing.remark,
              }
            : {
                enabled: true,
                permissions: permDefs.map((p) => p.code),
              }
        }
        width={600}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (editing) {
            await updateOpenApiKey(editing.id, values as any);
            message.success('OpenAPI 密钥配置已更新');
          } else {
            const created = await createOpenApiKey(values as any);
            setRevealPair({ accessKey: created.accessKey, secretKey: created.secretKey });
          }
          setModalOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="调用方系统名称"
          rules={[{ required: true, message: '请输入应用名称' }]}
          placeholder="例如：MCMS V5 固定资产平台 / 企业 CRM"
        />
        <ProFormCheckbox.Group
          name="permissions"
          label="勾选授权接口范围"
          options={permDefs.map((p) => ({
            label: `${p.name} (${p.code})`,
            value: p.code,
          }))}
          rules={[{ required: true, message: '请至少勾选一项 OpenAPI 权限' }]}
        />
        <ProFormSwitch name="enabled" label="立即启用" />
        <ProFormTextArea name="remark" label="备注说明" />
      </ModalForm>

      {/* Secret 一次性展示弹窗 */}
      <Modal
        title={
          <Space>
            <KeyOutlined style={{ color: '#1677ff' }} />
            <span>请立即妥善保存 SecretKey（仅展示这一次）</span>
          </Space>
        }
        open={!!revealPair}
        onOk={() => setRevealPair(null)}
        onCancel={() => setRevealPair(null)}
        cancelButtonProps={{ style: { display: 'none' } }}
        okText="我已复制保存"
        destroyOnClose
        width={560}
      >
        <Alert
          type="warning"
          showIcon
          style={{ marginBottom: 16 }}
          message="安全规范：服务端仅落库 SecretKey 的 SHA256 哈希，关闭本弹窗后无法再次查看明文；如遗失请点击「轮换密钥」。"
        />
        <Space direction="vertical" style={{ width: '100%' }} size={14}>
          <div>
            <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>X-Access-Key</div>
            <Space>
              <Typography.Text code className="pcm-mono">
                {revealPair?.accessKey}
              </Typography.Text>
              <Button
                size="small"
                icon={<CopyOutlined />}
                onClick={() =>
                  revealPair?.accessKey && copyText(revealPair.accessKey, 'AccessKey 已复制')
                }
              >
                复制
              </Button>
            </Space>
          </div>
          <div>
            <div style={{ fontSize: 12, color: '#64748b', marginBottom: 4 }}>X-Secret-Key</div>
            <Space>
              <Typography.Text code className="pcm-mono">
                {revealPair?.secretKey}
              </Typography.Text>
              <Button
                size="small"
                type="primary"
                icon={<CopyOutlined />}
                onClick={() =>
                  revealPair?.secretKey && copyText(revealPair.secretKey, 'SecretKey 已复制')
                }
              >
                复制 SecretKey
              </Button>
            </Space>
          </div>
        </Space>
      </Modal>
    </PageContainer>
  );
};

export default OpenApiPage;

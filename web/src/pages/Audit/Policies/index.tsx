import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormDigit,
  ProFormSwitch,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { Button, Popconfirm, Tag, Tooltip, message } from 'antd';
import React, { useRef, useState } from 'react';
import {
  createAuditPolicy,
  deleteAuditPolicy,
  listAuditPolicies,
  updateAuditPolicy,
} from '@/services/audit';

const AuditPoliciesPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<API.AuditPolicy | null>(null);

  const openCreate = () => {
    setEditing(null);
    setModalOpen(true);
  };

  const openEdit = async (record: API.AuditPolicy) => {
    try {
      const all = await listAuditPolicies();
      const fresh = (Array.isArray(all) ? all : []).find((p) => p.id === record.id);
      setEditing(fresh || record);
    } catch {
      setEditing(record);
    }
    setModalOpen(true);
  };

  const columns: ProColumns<API.AuditPolicy>[] = [
    { title: '策略名称', dataIndex: 'name', width: 175, ellipsis: true },
    {
      title: '状态',
      dataIndex: 'enabled',
      width: 85,
      render: (_, r) => (r.enabled ? <Tag color="green">启用</Tag> : <Tag>停用</Tag>),
    },
    {
      title: '定时截屏',
      dataIndex: 'screenshotInterval',
      width: 115,
      render: (_, r) =>
        r.screenshotInterval > 0 ? (
          `每 ${r.screenshotInterval} 秒`
        ) : (
          <span style={{ color: '#94a3b8' }}>关闭</span>
        ),
    },
    {
      title: '敏感前台窗口关键字',
      dataIndex: 'watchWindows',
      ellipsis: true,
      render: (_, r) =>
        r.watchWindows ? (
          <Tooltip title={r.watchWindows}>
            {r.watchWindows
              .split(/[\n,，]/)
              .filter(Boolean)
              .slice(0, 3)
              .map((kw) => (
                <Tag key={kw}>{kw.trim()}</Tag>
              ))}
          </Tooltip>
        ) : (
          <span style={{ color: '#94a3b8' }}>—</span>
        ),
    },
    {
      title: '窗口触发间隔',
      dataIndex: 'watchInterval',
      width: 115,
      render: (_, r) => (r.watchInterval > 0 ? `${r.watchInterval} 秒` : '—'),
    },
    { title: '画质', dataIndex: 'imageQuality', width: 70 },
    {
      title: '保留天数',
      dataIndex: 'retentionDays',
      width: 95,
      render: (_, r) => (r.retentionDays > 0 ? `${r.retentionDays} 天` : '不限'),
    },
    {
      title: '微信活动审计',
      dataIndex: 'activityAudit',
      width: 110,
      render: (_, r) => (r.activityAudit ? <Tag color="processing">开启</Tag> : <Tag>关闭</Tag>),
    },
    {
      title: '远控警示条',
      dataIndex: 'forceControlBanner',
      width: 105,
      render: (_, r) => (r.forceControlBanner ? <Tag color="red">强制显示</Tag> : <Tag>按控制态</Tag>),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 145,
      fixed: 'right',
      render: (_, r) => [
        <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEdit(r)}>
          编辑
        </Button>,
        <Popconfirm
          key="del"
          title="确认删除该审计策略？已绑定的设备分组将自动解绑。"
          onConfirm={async () => {
            await deleteAuditPolicy(r.id);
            message.success('审计策略已删除');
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

  return (
    <PageContainer
      title="行为审计策略配置"
      subTitle="创建定时截屏、前台敏感窗口触发截屏、微信 UIA 活动审计与远控合规提示条策略（在「设备分组」中为各部门按需绑定）"
    >
      <ProTable<API.AuditPolicy>
        actionRef={actionRef}
        rowKey="id"
        search={false}
        scroll={{ x: 1180 }}
        toolBarRender={() => [
          <Button key="add" type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新建审计策略
          </Button>,
        ]}
        request={async () => {
          const list = await listAuditPolicies();
          const arr = Array.isArray(list) ? list : [];
          return { data: arr, total: arr.length, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20 }}
      />

      <ModalForm
        title={editing ? `编辑审计策略 — ${editing.name}` : '新建审计策略'}
        open={modalOpen}
        onOpenChange={setModalOpen}
        initialValues={
          editing || {
            enabled: true,
            screenshotInterval: 300,
            watchInterval: 60,
            imageQuality: 65,
            retentionDays: 30,
            activityAudit: true,
            forceControlBanner: true,
          }
        }
        grid
        rowProps={{ gutter: 16 }}
        width={700}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (editing) {
            await updateAuditPolicy(editing.id, values);
            message.success('审计策略已保存并即时推送给关联分组在线电脑');
          } else {
            await createAuditPolicy(values);
            message.success('审计策略已创建');
          }
          setModalOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="策略名称"
          colProps={{ span: 12 }}
          rules={[{ required: true, message: '请输入策略名称' }]}
          placeholder="例如：销售部门标准合规审计"
        />
        <ProFormDigit
          name="screenshotInterval"
          label="定时截屏间隔 (秒，0=关闭)"
          colProps={{ span: 12 }}
          min={0}
          max={86400}
        />
        <ProFormDigit
          name="watchInterval"
          label="前台敏感窗口触发间隔 (秒)"
          colProps={{ span: 8 }}
          min={5}
          max={3600}
        />
        <ProFormDigit
          name="imageQuality"
          label="截屏 JPEG 画质 (20-95)"
          colProps={{ span: 8 }}
          min={20}
          max={95}
        />
        <ProFormDigit
          name="retentionDays"
          label="截屏保留天数"
          colProps={{ span: 8 }}
          min={1}
          max={365}
        />
        <ProFormSwitch name="enabled" label="启用策略" colProps={{ span: 8 }} />
        <ProFormSwitch name="activityAudit" label="微信活动审计 (UIA)" colProps={{ span: 8 }} />
        <ProFormSwitch name="forceControlBanner" label="远控强制警示条" colProps={{ span: 8 }} />
        <ProFormTextArea
          name="watchWindows"
          label="前台监控窗口关键字（每行或逗号分隔，匹配窗口标题或进程名）"
          colProps={{ span: 24 }}
          fieldProps={{ rows: 3, placeholder: '微信\nChrome\nExcel\n网盘' }}
        />
        <ProFormTextArea name="remark" label="策略备注" colProps={{ span: 24 }} />
      </ModalForm>
    </PageContainer>
  );
};

export default AuditPoliciesPage;

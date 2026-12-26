import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { Button, Popconfirm, Tag, message } from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { listAuditPolicies } from '@/services/audit';
import {
  createDeviceGroup,
  deleteDeviceGroup,
  listDeviceGroups,
  updateDeviceGroup,
} from '@/services/device';
import { formatTime } from '@/utils/format';

const DeviceGroupsPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [policies, setPolicies] = useState<API.AuditPolicy[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<API.DeviceGroup | null>(null);

  useEffect(() => {
    listAuditPolicies()
      .then((list) => setPolicies(Array.isArray(list) ? list : []))
      .catch(() => {});
  }, []);

  const openCreate = () => {
    setEditing(null);
    setModalOpen(true);
  };

  const openEdit = async (record: API.DeviceGroup) => {
    try {
      const all = await listDeviceGroups();
      const fresh = (Array.isArray(all) ? all : []).find((g) => g.id === record.id);
      setEditing(fresh || record);
    } catch {
      setEditing(record);
    }
    setModalOpen(true);
  };

  const columns: ProColumns<API.DeviceGroup>[] = [
    { title: 'ID', dataIndex: 'id', width: 70 },
    { title: '分组名称', dataIndex: 'name', width: 180 },
    {
      title: '分组编码 (code)',
      dataIndex: 'code',
      width: 150,
      render: (v) => <Tag color="blue" className="pcm-mono">{String(v || '-')}</Tag>,
    },
    {
      title: '关联审计策略',
      dataIndex: 'policyName',
      width: 160,
      render: (_, r) =>
        r.policyName ? <Tag color="purple">{r.policyName}</Tag> : <Tag>未绑定策略</Tag>,
    },
    {
      title: '纳管电脑',
      width: 120,
      render: (_, r) => (
        <span>
          <b>{r.deviceCount ?? 0}</b> 台
          {r.onlineCount != null ? `（在线 ${r.onlineCount}）` : ''}
        </span>
      ),
    },
    { title: '说明', dataIndex: 'description', ellipsis: true },
    { title: '创建时间', dataIndex: 'createdAt', width: 165, render: (_, r) => formatTime(r.createdAt) },
    {
      title: '操作',
      valueType: 'option',
      width: 145,
      render: (_, r) => [
        <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEdit(r)}>
          编辑
        </Button>,
        <Popconfirm
          key="del"
          title="确认删除该设备分组？该组下电脑将转为未分组状态。"
          onConfirm={async () => {
            await deleteDeviceGroup(r.id);
            message.success('设备分组已删除');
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
      title="部门与设备分组管理"
      subTitle="分组同时决定 RBAC 角色的行级数据范围（DataScope）与差异化审计截屏策略"
    >
      <ProTable<API.DeviceGroup>
        actionRef={actionRef}
        rowKey="id"
        search={false}
        toolBarRender={() => [
          <Button key="add" type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新建设备分组
          </Button>,
        ]}
        request={async () => {
          const list = await listDeviceGroups();
          return { data: Array.isArray(list) ? list : [], success: true };
        }}
        columns={columns}
        pagination={false}
      />

      <ModalForm
        title={editing ? `编辑设备分组 — ${editing.name}` : '新建设备分组'}
        open={modalOpen}
        onOpenChange={setModalOpen}
        initialValues={editing || undefined}
        width={500}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (editing) {
            await updateDeviceGroup(editing.id, values);
            message.success('设备分组已更新');
          } else {
            await createDeviceGroup(values);
            message.success('设备分组已创建');
          }
          setModalOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="分组名称"
          rules={[{ required: true, message: '请输入分组名称' }]}
          placeholder="例如：华南销售一区"
        />
        <ProFormText
          name="code"
          label="分组编码"
          rules={[{ required: true, message: '请输入唯一编码' }]}
          placeholder="例如：sales_south_1"
        />
        <ProFormSelect
          name="policyId"
          label="绑定审计策略（可选）"
          options={policies.map((p) => ({
            label: `${p.name}${p.enabled ? '' : ' (已停用)'}`,
            value: p.id,
          }))}
          placeholder="选择该分组下电脑应用的审计策略"
        />
        <ProFormTextArea name="description" label="分组说明" />
      </ModalForm>
    </PageContainer>
  );
};

export default DeviceGroupsPage;

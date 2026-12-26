import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';
import { PageContainer, ProTable } from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import {
  Button,
  Col,
  Form,
  Input,
  Modal,
  Popconfirm,
  Radio,
  Row,
  Select,
  Space,
  Tag,
  Tree,
  message,
} from 'antd';
import type { DataNode } from 'antd/es/tree';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { ALL_PERMISSION_CATALOG } from '@/access';
import { listDeviceGroups } from '@/services/device';
import {
  createRole,
  deleteRole,
  getRoleById,
  listPermissions,
  listRoles,
  updateRole,
} from '@/services/system';

const RolesPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [form] = Form.useForm();
  const [permissions, setPermissions] = useState<API.PermissionItem[]>(ALL_PERMISSION_CATALOG);
  const [groups, setGroups] = useState<API.DeviceGroup[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<API.SysRole | null>(null);
  const [checkedPerms, setCheckedPerms] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    Promise.all([
      listPermissions().catch(() => []),
      listDeviceGroups().catch(() => []),
    ]).then(([p, g]) => {
      if (Array.isArray(p) && p.length > 0) setPermissions(p);
      setGroups(Array.isArray(g) ? g : []);
    });
  }, []);

  const permTreeData: DataNode[] = useMemo(() => {
    const byModule = new Map<string, API.PermissionItem[]>();
    permissions.forEach((p) => {
      const m = p.module || '通用模块';
      if (!byModule.has(m)) byModule.set(m, []);
      byModule.get(m)!.push(p);
    });
    return Array.from(byModule.entries()).map(([mod, list]) => ({
      key: `mod:${mod}`,
      title: <b>{mod}</b>,
      children: list.map((item) => ({
        key: item.code,
        title: (
          <Space size={6}>
            <span>{item.name}</span>
            <Tag className="pcm-mono" style={{ fontSize: 11 }}>
              {item.code}
            </Tag>
          </Space>
        ),
      })),
    }));
  }, [permissions]);

  const allPermCodes = useMemo(() => new Set(permissions.map((p) => p.code)), [permissions]);

  const openCreate = () => {
    setEditing(null);
    setCheckedPerms([]);
    form.resetFields();
    form.setFieldsValue({ dataScope: 'all', groupIds: [] });
    setModalOpen(true);
  };

  const openEdit = async (record: API.SysRole) => {
    let fresh = record;
    try {
      fresh = await getRoleById(record.id);
    } catch {}
    setEditing(fresh);
    setCheckedPerms(fresh.permissionCodes || fresh.permissions || []);
    form.setFieldsValue({
      name: fresh.name,
      code: fresh.code,
      description: fresh.description,
      dataScope: fresh.dataScope || 'all',
      groupIds: fresh.groupIds || [],
    });
    setModalOpen(true);
  };

  const handleSave = async () => {
    const values = await form.validateFields();
    setSaving(true);
    try {
      const cleanPerms = checkedPerms.filter((k) => allPermCodes.has(k));
      const payload: Partial<API.SysRole> = {
        ...values,
        permissionCodes: cleanPerms,
        permissions: cleanPerms,
        groupIds: values.dataScope === 'custom_groups' ? values.groupIds || [] : [],
      };
      if (editing) {
        await updateRole(editing.id, payload);
        message.success('角色功能权限与分组数据范围已更新');
      } else {
        await createRole(payload);
        message.success('自定义角色已创建');
      }
      setModalOpen(false);
      actionRef.current?.reload();
    } finally {
      setSaving(false);
    }
  };

  const columns: ProColumns<API.SysRole>[] = [
    { title: '角色名称', dataIndex: 'name', width: 170 },
    {
      title: '角色编码',
      dataIndex: 'code',
      width: 150,
      render: (v) => <Tag className="pcm-mono">{String(v)}</Tag>,
    },
    {
      title: '设备数据范围 (DataScope)',
      dataIndex: 'dataScope',
      width: 195,
      render: (_, r) =>
        r.dataScope === 'custom_groups' ? (
          <Tag color="orange">指定设备分组 ({(r.groupIds || []).length} 组)</Tag>
        ) : (
          <Tag color="green">全部受管电脑</Tag>
        ),
    },
    {
      title: '已授功能权限',
      width: 135,
      render: (_, r) => {
        const count = (r.permissionCodes || r.permissions || []).length;
        return <Tag color="blue">{r.code === 'super_admin' ? '全部 29 项' : `${count} 项权限`}</Tag>;
      },
    },
    { title: '职责说明', dataIndex: 'description', ellipsis: true },
    {
      title: '操作',
      valueType: 'option',
      width: 155,
      render: (_, r) => [
        <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEdit(r)}>
          配置权限
        </Button>,
        !r.isSystem && r.code !== 'super_admin' && (
          <Popconfirm
            key="del"
            title={`确认删除角色「${r.name}」？`}
            onConfirm={async () => {
              await deleteRole(r.id);
              message.success('角色已删除');
              actionRef.current?.reload();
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

  return (
    <PageContainer
      title="角色权限树与分组数据范围 (DataScope)"
      subTitle="内置 4 套企业预设角色（超级管理员 / IT 运维 / 数字资产审计 / 大屏只读巡检），支持 29 项三级权限码与按设备分组的行级数据隔离"
    >
      <ProTable<API.SysRole>
        actionRef={actionRef}
        rowKey="id"
        search={false}
        toolBarRender={() => [
          <Button key="add" type="primary" icon={<PlusOutlined />} onClick={openCreate}>
            新建自定义角色
          </Button>,
        ]}
        request={async () => {
          const list = await listRoles();
          const arr = Array.isArray(list) ? list : [];
          return { data: arr, total: arr.length, success: true };
        }}
        columns={columns}
        pagination={false}
      />

      <Modal
        title={editing ? `配置角色权限与数据范围 — ${editing.name}` : '新建自定义角色'}
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={handleSave}
        confirmLoading={saving}
        width={780}
        destroyOnClose
      >
        <Form form={form} layout="vertical" style={{ marginTop: 8 }}>
          <Row gutter={16}>
            <Col span={12}>
              <Form.Item name="name" label="角色名称" rules={[{ required: true, message: '请输入角色名称' }]}>
                <Input placeholder="例如：华南区销售主管" />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="code" label="角色编码" rules={[{ required: true, message: '请输入角色编码' }]}>
                <Input
                  className="pcm-mono"
                  placeholder="例如：south_sales_lead"
                  disabled={editing?.isSystem || editing?.code === 'super_admin'}
                />
              </Form.Item>
            </Col>
            <Col span={24}>
              <Form.Item name="description" label="角色职责说明">
                <Input placeholder="描述该角色适用的岗位权限范围" />
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item name="dataScope" label="设备数据访问范围 (DataScope 行级隔离)">
                <Radio.Group>
                  <Radio value="all">全部设备</Radio>
                  <Radio value="custom_groups">仅指定设备分组</Radio>
                </Radio.Group>
              </Form.Item>
            </Col>
            <Col span={12}>
              <Form.Item noStyle shouldUpdate={(p, c) => p.dataScope !== c.dataScope}>
                {({ getFieldValue }) =>
                  getFieldValue('dataScope') === 'custom_groups' ? (
                    <Form.Item
                      name="groupIds"
                      label="授权可访问设备分组"
                      rules={[{ required: true, message: '请至少勾选一个设备分组' }]}
                    >
                      <Select
                        mode="multiple"
                        placeholder="选择授权设备分组"
                        options={groups.map((g) => ({ label: g.name, value: g.id }))}
                      />
                    </Form.Item>
                  ) : null
                }
              </Form.Item>
            </Col>
          </Row>

          <Form.Item
            label={`三级功能权限树（已选 ${
              checkedPerms.filter((k) => allPermCodes.has(k)).length
            } / ${permissions.length} 项）`}
          >
            <div
              style={{
                border: '1px solid #e2e8f0',
                borderRadius: 8,
                padding: 12,
                maxHeight: 310,
                overflow: 'auto',
                background: '#fafafa',
              }}
            >
              <Tree
                checkable
                defaultExpandAll
                treeData={permTreeData}
                checkedKeys={checkedPerms}
                onCheck={(keys) => {
                  const arr = Array.isArray(keys) ? keys : keys.checked;
                  setCheckedPerms(arr.map(String));
                }}
              />
            </div>
          </Form.Item>
        </Form>
      </Modal>
    </PageContainer>
  );
};

export default RolesPage;

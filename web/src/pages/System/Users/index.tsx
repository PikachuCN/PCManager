import { DeleteOutlined, EditOutlined, KeyOutlined, PlusOutlined } from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormText,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { Button, Input, Modal, Popconfirm, Space, Tag, message } from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  createUser,
  deleteUser,
  getUserById,
  listRoles,
  listUsers,
  resetUserPassword,
  updateUser,
} from '@/services/system';
import { formatTime } from '@/utils/format';

const UsersPage: React.FC = () => {
  const actionRef = useRef<ActionType>();
  const [roles, setRoles] = useState<API.SysRole[]>([]);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<API.CurrentUser | null>(null);
  const [resetTarget, setResetTarget] = useState<API.CurrentUser | null>(null);
  const [newPwd, setNewPwd] = useState('');

  useEffect(() => {
    listRoles()
      .then((list) => setRoles(Array.isArray(list) ? list : []))
      .catch(() => {});
  }, []);

  const openEdit = async (record: API.CurrentUser) => {
    let fresh = record;
    try {
      fresh = await getUserById(record.id);
    } catch {}
    setEditing(fresh);
    setModalOpen(true);
  };

  const columns: ProColumns<API.CurrentUser>[] = [
    { title: 'ID', dataIndex: 'id', width: 65 },
    { title: '登录用户名', dataIndex: 'username', width: 140 },
    { title: '姓名 / 显示名', dataIndex: 'displayName', width: 145 },
    {
      title: '绑定角色',
      dataIndex: 'roleIds',
      render: (_, r) => {
        const list =
          r.roles && r.roles.length > 0
            ? r.roles.map((role: any) =>
                typeof role === 'string'
                  ? { code: role, name: role }
                  : { code: role.code, name: role.name || role.code },
              )
            : (r.roleIds || []).map((rid) => {
                const found = roles.find((x) => x.id === rid);
                return found
                  ? { code: found.code, name: found.name }
                  : { code: String(rid), name: `角色 #${rid}` };
              });
        return (
          <Space size={4} wrap>
            {list.map((role) => (
              <Tag
                key={role.code}
                color={role.code === 'super_admin' || role.code === 'superadmin' ? 'purple' : 'blue'}
              >
                {role.name}
              </Tag>
            ))}
          </Space>
        );
      },
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 90,
      render: (_, r) => (r.status === 1 ? <Tag color="green">正常</Tag> : <Tag>已禁用</Tag>),
    },
    {
      title: '邮箱 / 手机',
      width: 200,
      render: (_, r) => [r.email, r.phone].filter(Boolean).join(' / ') || '—',
    },
    { title: '最近登录', dataIndex: 'lastLoginAt', width: 165, render: (_, r) => formatTime(r.lastLoginAt) },
    {
      title: '操作',
      valueType: 'option',
      width: 205,
      fixed: 'right',
      render: (_, r) => [
        <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEdit(r)}>
          编辑
        </Button>,
        <Button
          key="pwd"
          type="link"
          size="small"
          icon={<KeyOutlined />}
          onClick={() => {
            setResetTarget(r);
            setNewPwd('');
          }}
        >
          重置密码
        </Button>,
        !r.isSuperAdmin && r.username !== 'admin' && (
          <Popconfirm
            key="del"
            title={`确认删除用户 ${r.username}？`}
            onConfirm={async () => {
              await deleteUser(r.id);
              message.success('用户已删除');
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
      title="系统用户管理"
      subTitle="支持多管理员与多部门专员分级登录，每个账号可绑定多个 RBAC 角色与 Passkey 通行密钥"
    >
      <ProTable<API.CurrentUser>
        actionRef={actionRef}
        rowKey="id"
        search={false}
        scroll={{ x: 1080 }}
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
            新建系统用户
          </Button>,
        ]}
        request={async (params) => {
          const res = await listUsers({
            page: params.current || 1,
            pageSize: params.pageSize || 20,
          });
          const { items, total } = normalizePageData<API.CurrentUser>(res);
          return { data: items, total, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20 }}
      />

      <ModalForm
        title={editing ? `编辑系统用户 — ${editing.username}` : '新建系统用户'}
        open={modalOpen}
        onOpenChange={setModalOpen}
        initialValues={editing || { status: 1 }}
        grid
        rowProps={{ gutter: 16 }}
        width={640}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (editing) {
            await updateUser(editing.id, values);
            message.success('用户信息已更新');
          } else {
            await createUser(values);
            message.success('系统用户已创建');
          }
          setModalOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="username"
          label="登录用户名"
          colProps={{ span: 12 }}
          rules={[{ required: true, message: '请输入登录用户名' }]}
          disabled={!!editing}
        />
        {!editing && (
          <ProFormText.Password
            name="password"
            label="初始密码"
            colProps={{ span: 12 }}
            rules={[
              { required: true, message: '请输入初始密码' },
              { min: 6, message: '密码至少 6 位' },
            ]}
          />
        )}
        <ProFormText name="displayName" label="姓名 / 显示名称" colProps={{ span: 12 }} />
        <ProFormSelect
          name="status"
          label="账号状态"
          colProps={{ span: 12 }}
          options={[
            { label: '正常启用', value: 1 },
            { label: '停用', value: 0 },
          ]}
        />
        <ProFormText name="email" label="邮箱" colProps={{ span: 12 }} />
        <ProFormText name="phone" label="手机号" colProps={{ span: 12 }} />
        <ProFormSelect
          name="roleIds"
          label="分配角色（多选）"
          colProps={{ span: 24 }}
          mode="multiple"
          rules={[{ required: true, message: '请至少分配一个角色' }]}
          options={roles.map((r) => ({ label: `${r.name} (${r.code})`, value: r.id }))}
        />
      </ModalForm>

      <Modal
        title={`重置登录密码 — ${resetTarget?.username || ''}`}
        open={!!resetTarget}
        onCancel={() => setResetTarget(null)}
        destroyOnClose
        onOk={async () => {
          if (!resetTarget || newPwd.length < 6) {
            message.warning('新密码长度至少为 6 位');
            return;
          }
          await resetUserPassword(resetTarget.id, newPwd);
          message.success('用户密码已重置');
          setResetTarget(null);
        }}
      >
        <Input.Password
          style={{ marginTop: 8 }}
          placeholder="请输入新的登录密码（至少 6 位）"
          value={newPwd}
          onChange={(e) => setNewPwd(e.target.value)}
        />
      </Modal>
    </PageContainer>
  );
};

export default UsersPage;

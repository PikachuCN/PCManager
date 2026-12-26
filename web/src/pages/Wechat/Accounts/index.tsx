import {
  DeleteOutlined,
  DesktopOutlined,
  EditOutlined,
  MessageOutlined,
  SyncOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { history, useAccess } from '@umijs/max';
import { Avatar, Button, Popconfirm, Space, Tag, Tooltip, message } from 'antd';
import React, { useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  deleteWxAccount,
  listWxAccounts,
  syncWxAccountChats,
  syncWxAccountContacts,
  updateWxAccount,
} from '@/services/wechat';
import { formatTime } from '@/utils/format';

const WxAccountsPage: React.FC = () => {
  const access = useAccess();
  const actionRef = useRef<ActionType>();
  const [editOpen, setEditOpen] = useState(false);
  const [editing, setEditing] = useState<API.WxAccount | null>(null);

  const handleSyncContacts = async (record: API.WxAccount) => {
    await syncWxAccountContacts(record.id);
    message.success(
      record.machineName
        ? `已通过隧道向电脑「${record.machineName}」下发联系人同步指令`
        : '已下发远程联系人同步指令',
    );
  };

  const handleSyncChats = async (record: API.WxAccount) => {
    await syncWxAccountChats(record.id);
    message.success(
      record.machineName
        ? `已向电脑「${record.machineName}」下发待同步客户聊天记录提取指令`
        : '已下发远程聊天同步指令',
    );
  };

  const columns: ProColumns<API.WxAccount>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '昵称 / 微信号 / 原始 wxId / 销售备注 / 采集电脑' },
    },
    {
      title: '受管微信号',
      dataIndex: 'nickName',
      width: 230,
      fixed: 'left',
      search: false,
      render: (_, r) => (
        <Space>
          <Avatar src={r.avatar || undefined} icon={<UserOutlined />} size={34} />
          <div>
            <div style={{ fontWeight: 600 }}>{r.nickName || '(未获取昵称)'}</div>
            <div style={{ fontSize: 12, color: '#64748b' }}>
              {r.alias ? `微信号: ${r.alias}` : r.wxId}
            </div>
          </div>
        </Space>
      ),
    },
    {
      title: '原始 wxId',
      dataIndex: 'wxId',
      width: 175,
      search: false,
      ellipsis: true,
      render: (_, r) => (
        <Tooltip title={r.wxId}>
          <span className="pcm-mono" style={{ fontSize: 12, color: '#64748b' }}>
            {r.wxId}
          </span>
        </Tooltip>
      ),
    },
    {
      title: '微信版本',
      dataIndex: 'weChatVersion',
      width: 115,
      search: false,
      render: (_, r) =>
        r.weChatVersion ? <Tag color="green">微信 {r.weChatVersion}.x</Tag> : '-',
    },
    {
      title: '好友总数',
      dataIndex: 'friendCount',
      width: 95,
      search: false,
      render: (_, r) => <b>{r.friendCount ?? 0}</b>,
    },
    {
      title: '归属销售 / 备注',
      dataIndex: 'remark',
      width: 185,
      search: false,
      ellipsis: true,
      render: (_, r) =>
        r.remark ? (
          <Tag color="geekblue">{r.remark}</Tag>
        ) : (
          <span style={{ color: '#94a3b8' }}>未标注</span>
        ),
    },
    {
      title: '最近采集电脑',
      dataIndex: 'machineName',
      width: 160,
      search: false,
      render: (_, r) => {
        const host = r.machineName;
        if (!host) return <span style={{ color: '#94a3b8' }}>—</span>;
        return r.deviceId ? (
          <a onClick={() => history.push(`/devices/detail/${r.deviceId}`)}>
            <DesktopOutlined style={{ marginRight: 4 }} />
            {host}
          </a>
        ) : (
          <span>
            <DesktopOutlined style={{ marginRight: 4 }} />
            {host}
          </span>
        );
      },
    },
    {
      title: '最近同步时间',
      dataIndex: 'lastSyncAt',
      width: 165,
      search: false,
      render: (_, r) => formatTime(r.lastSyncAt),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 260,
      fixed: 'right',
      render: (_, r) => [
        access.canManageWxAccount && (
          <Tooltip key="sc" title="通过隧道远程触发采集电脑只读扫描最新微信好友">
            <Button
              type="link"
              size="small"
              icon={<SyncOutlined />}
              onClick={() => handleSyncContacts(r)}
            >
              同步联系人
            </Button>
          </Tooltip>
        ),
        access.canManageWxAccount && (
          <Tooltip key="sch" title="触发采集电脑同步该号已请求同步聊天的客户记录">
            <Button
              type="link"
              size="small"
              icon={<MessageOutlined />}
              onClick={() => handleSyncChats(r)}
            >
              同步聊天
            </Button>
          </Tooltip>
        ),
        access.canManageWxAccount && (
          <Button
            key="edit"
            type="link"
            size="small"
            icon={<EditOutlined />}
            onClick={() => {
              setEditing(r);
              setEditOpen(true);
            }}
          >
            编辑
          </Button>
        ),
        access.canManageWxAccount && (
          <Popconfirm
            key="del"
            title="确认删除该受管微信号？"
            description="将级联清理其好友关系并重算相关客户撞单数（保留客户主档）。"
            onConfirm={async () => {
              await deleteWxAccount(r.id);
              message.success('受管微信号已删除');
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
      title="受管微信号台账"
      subTitle="公司销售在用微信工作号资产总览，以永不变的原始 wxId 识别身份，支持一键远程触发只读同步联系人与聊天记录"
    >
      <ProTable<API.WxAccount>
        actionRef={actionRef}
        rowKey="id"
        scroll={{ x: 1320 }}
        search={{ labelWidth: 'auto' }}
        request={async (params) => {
          const { current, pageSize, ...rest } = params;
          const res = await listWxAccounts({
            page: current || 1,
            pageSize: pageSize || 20,
            ...rest,
          });
          const { items, total } = normalizePageData<API.WxAccount>(res);
          return { data: items, total, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20, showSizeChanger: true }}
      />

      <ModalForm
        title={`编辑受管微信号 — ${editing?.nickName || editing?.wxId || ''}`}
        open={editOpen}
        onOpenChange={setEditOpen}
        initialValues={editing || undefined}
        width={480}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (!editing) return false;
          await updateWxAccount(editing.id, values);
          message.success('销售归属备注已保存');
          setEditOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormTextArea
          name="remark"
          label="归属销售与备注（随微信号走，与登录电脑无关）"
          placeholder="例如：销售-张三 / 华南大区"
        />
      </ModalForm>
    </PageContainer>
  );
};

export default WxAccountsPage;

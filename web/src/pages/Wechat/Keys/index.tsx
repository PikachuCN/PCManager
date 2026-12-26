import { DesktopOutlined, LockOutlined, WechatOutlined } from '@ant-design/icons';
import { PageContainer, ProTable } from '@ant-design/pro-components';
import type { ProColumns } from '@ant-design/pro-components';
import { Alert, Space, Tag, Tooltip } from 'antd';
import React from 'react';
import { normalizePageData } from '@/services/api';
import { listWxDbKeys } from '@/services/wechat';
import { formatTime } from '@/utils/format';

const WxKeysPage: React.FC = () => {
  const columns: ProColumns<API.WxDbKey>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '受管微信号 / 电脑名 / 微信版本 / 账号目录' },
    },
    {
      title: '受管微信号',
      dataIndex: 'account',
      width: 220,
      search: false,
      render: (_, r) => (
        <Space>
          <WechatOutlined style={{ color: '#07c160' }} />
          <span>{r.account || '—'}</span>
        </Space>
      ),
    },
    {
      title: '所属电脑',
      dataIndex: 'machineName',
      width: 190,
      search: false,
      render: (_, r) => (
        <span>
          <DesktopOutlined style={{ marginRight: 6, color: '#1677ff' }} />
          {r.deviceName || r.machineName || '—'}
        </span>
      ),
    },
    {
      title: '微信版本',
      dataIndex: 'weChatFullVersion',
      width: 145,
      search: false,
      render: (_, r) =>
        r.weChatFullVersion ? (
          <Tag color="blue">{r.weChatFullVersion}</Tag>
        ) : r.weChatVersion ? (
          <Tag>微信 {r.weChatVersion}.x</Tag>
        ) : (
          '—'
        ),
    },
    {
      title: '账号目录',
      dataIndex: 'accountDir',
      width: 170,
      ellipsis: true,
      search: false,
      render: (v) => <span className="pcm-mono" style={{ fontSize: 12, color: '#64748b' }}>{String(v || '—')}</span>,
    },
    {
      title: '托管密钥（AES-256-GCM 密文落库掩码）',
      dataIndex: 'keyMask',
      width: 240,
      search: false,
      render: (_, r) => (
        <Space>
          <Tooltip
            title={
              r.encrypted
                ? '已使用服务端独立主密钥 AES-256-GCM (enc:v1:) 加密存储'
                : '待加密迁移'
            }
          >
            <Tag
              color={r.encrypted ? 'green' : 'warning'}
              icon={<LockOutlined />}
              style={{ marginInlineEnd: 0 }}
            >
              {r.encrypted ? 'AES-GCM' : '待加密'}
            </Tag>
          </Tooltip>
          <span className="pcm-mono">{r.keyMask || '****'}</span>
        </Space>
      ),
    },
    {
      title: '最近复用/刷新',
      dataIndex: 'updatedAt',
      width: 165,
      search: false,
      render: (_, r) => formatTime(r.updatedAt),
    },
    {
      title: '首次取得时间',
      dataIndex: 'createdAt',
      width: 165,
      search: false,
      render: (_, r) => formatTime(r.createdAt),
    },
  ];

  return (
    <PageContainer
      title="AES-256-GCM 托管解密密钥审计"
      subTitle="用于客户端二次同步时 ~0.5s 快速验证并复用本机 SQLCipher-4 只读解密密钥，服务端全量采用 AES-256-GCM 加密存储且界面永不暴露明文"
    >
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 16 }}
        message="零明文展示红线：所有微信数据库解密密钥均以 enc:v1:... 格式经 AES-256-GCM 加密落库，仅对持有合法 DeviceSecret 的原机客户端按需下发复用。"
      />

      <ProTable<API.WxDbKey>
        rowKey="id"
        scroll={{ x: 1200 }}
        search={{ labelWidth: 'auto' }}
        request={async (params) => {
          const { current, pageSize, ...rest } = params;
          const res = await listWxDbKeys({
            page: current || 1,
            pageSize: pageSize || 20,
            ...rest,
          });
          const { items, total } = normalizePageData<API.WxDbKey>(res);
          return { data: items, total, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20, showSizeChanger: true }}
      />
    </PageContainer>
  );
};

export default WxKeysPage;

import {
  CloudDownloadOutlined,
  CloudServerOutlined,
  DatabaseOutlined,
  DeleteOutlined,
  FileTextOutlined,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { PageContainer, ProCard, ProTable } from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { useAccess } from '@umijs/max';
import { Button, Descriptions, Popconfirm, Space, Tabs, Tag, message } from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  createBackup,
  deleteBackup,
  downloadBackup,
  getServerInfo,
  listAuditLogs,
  listBackups,
} from '@/services/system';
import { formatBytes, formatTime, formatUptime } from '@/utils/format';

const SystemLogsAndBackupPage: React.FC = () => {
  const access = useAccess();
  const backupRef = useRef<ActionType>();
  const [creatingBackup, setCreatingBackup] = useState(false);
  const [serverInfo, setServerInfo] = useState<API.ServerInfo | null>(null);

  const loadServerInfo = () => {
    getServerInfo()
      .then((info) => setServerInfo(info))
      .catch(() => {});
  };

  useEffect(() => {
    loadServerInfo();
  }, []);

  const handleCreateBackup = async () => {
    setCreatingBackup(true);
    try {
      await createBackup();
      message.success('数据库在线热备份快照已生成');
      backupRef.current?.reload();
    } finally {
      setCreatingBackup(false);
    }
  };

  const logColumns: ProColumns<API.AuditLog>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '操作人 / 动作 / 路径 / 详情' },
    },
    { title: '时间', dataIndex: 'createdAt', width: 170, search: false, render: (_, r) => formatTime(r.createdAt) },
    { title: '操作人', dataIndex: 'username', width: 125 },
    {
      title: '操作动作',
      dataIndex: 'action',
      width: 170,
      render: (v) => <Tag color="blue">{String(v || '-')}</Tag>,
    },
    {
      title: '接口路径',
      width: 260,
      search: false,
      render: (_, r) => (
        <span className="pcm-mono" style={{ fontSize: 12 }}>
          <Tag>{r.method || 'API'}</Tag>
          {r.path || r.resource || '-'}
        </span>
      ),
    },
    {
      title: '状态码',
      dataIndex: 'statusCode',
      width: 85,
      search: false,
      render: (_, r) =>
        r.statusCode ? <Tag color={r.statusCode < 400 ? 'green' : 'red'}>{r.statusCode}</Tag> : '—',
    },
    { title: '来源 IP', dataIndex: 'clientIp', width: 130, search: false },
    { title: '详情', dataIndex: 'detail', ellipsis: true, search: false },
  ];

  const backupColumns: ProColumns<API.BackupItem>[] = [
    {
      title: '备份文件名',
      dataIndex: 'fileName',
      render: (v) => <b className="pcm-mono">{String(v)}</b>,
    },
    {
      title: '数据库引擎',
      dataIndex: 'driver',
      width: 120,
      render: (v) => <Tag color="blue">{String(v || 'sqlite')}</Tag>,
    },
    {
      title: '文件大小',
      dataIndex: 'size',
      width: 120,
      render: (_, r) => formatBytes(r.size),
    },
    {
      title: '创建时间',
      dataIndex: 'createdAt',
      width: 180,
      render: (_, r) => formatTime(r.createdAt),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 170,
      render: (_, r) => [
        <Button
          key="dl"
          type="link"
          size="small"
          icon={<CloudDownloadOutlined />}
          onClick={() => downloadBackup(r.fileName)}
        >
          下载快照
        </Button>,
        <Popconfirm
          key="del"
          title={`确认删除备份文件 ${r.fileName}？`}
          onConfirm={async () => {
            await deleteBackup(r.fileName);
            message.success('备份文件已删除');
            backupRef.current?.reload();
          }}
        >
          <Button type="link" size="small" danger icon={<DeleteOutlined />}>
            删除
          </Button>
        </Popconfirm>,
      ],
    },
  ];

  const tabItems = [
    ...(access.canViewSystemAudit
      ? [
          {
            key: 'audit',
            label: (
              <Space size={6}>
                <FileTextOutlined />
                <span>操作审计日志</span>
              </Space>
            ),
            children: (
              <ProTable<API.AuditLog>
                rowKey="id"
                search={{ labelWidth: 'auto' }}
                scroll={{ x: 1120 }}
                request={async (params) => {
                  const res = await listAuditLogs({
                    page: params.current || 1,
                    pageSize: params.pageSize || 20,
                    keyword: params.keyword,
                    username: params.username,
                    action: params.action,
                  });
                  const { items, total } = normalizePageData<API.AuditLog>(res);
                  return { data: items, total, success: true };
                }}
                columns={logColumns}
                pagination={{ defaultPageSize: 20, showSizeChanger: true }}
              />
            ),
          },
        ]
      : []),
    ...(access.canManageBackup
      ? [
          {
            key: 'backup',
            label: (
              <Space size={6}>
                <DatabaseOutlined />
                <span>数据库在线热备份</span>
              </Space>
            ),
            children: (
              <ProTable<API.BackupItem>
                actionRef={backupRef}
                rowKey="fileName"
                search={false}
                toolBarRender={() => [
                  <Button
                    key="create"
                    type="primary"
                    icon={<PlusOutlined />}
                    loading={creatingBackup}
                    onClick={handleCreateBackup}
                  >
                    立即创建在线热备份
                  </Button>,
                ]}
                request={async () => {
                  const list = await listBackups();
                  const arr = Array.isArray(list) ? list : [];
                  return { data: arr, total: arr.length, success: true };
                }}
                columns={backupColumns}
                pagination={false}
              />
            ),
          },
        ]
      : []),
    {
      key: 'runtime',
      label: (
        <Space size={6}>
          <CloudServerOutlined />
          <span>服务端运行态</span>
        </Space>
      ),
      children: (
        <ProCard
          title="PCManager 一体化 Go 服务端运行指标"
          bordered
          extra={
            <Button size="small" icon={<ReloadOutlined />} onClick={loadServerInfo}>
              刷新状态
            </Button>
          }
        >
          <Descriptions bordered size="small" column={{ xs: 1, sm: 2, md: 3 }}>
            <Descriptions.Item label="服务端版本">{serverInfo?.version || 'v1.0.0'}</Descriptions.Item>
            <Descriptions.Item label="数据库驱动">{serverInfo?.dbDriver || 'sqlite'}</Descriptions.Item>
            <Descriptions.Item label="运行时间">{formatUptime(serverInfo?.uptimeSec)}</Descriptions.Item>
            <Descriptions.Item label="Go Runtime">{serverInfo?.goVersion || '-'}</Descriptions.Item>
            <Descriptions.Item label="平台架构">
              {serverInfo?.os || '-'} / {serverInfo?.arch || '-'} ({serverInfo?.numCpu || '-'} 核)
            </Descriptions.Item>
            <Descriptions.Item label="协程数 (Goroutines)">
              {serverInfo?.goroutines ?? '-'}
            </Descriptions.Item>
            <Descriptions.Item label="堆内存 / 系统内存">
              {serverInfo?.memAllocMB != null ? `${serverInfo.memAllocMB.toFixed(1)} MB` : '-'} /{' '}
              {serverInfo?.memSysMB != null ? `${serverInfo.memSysMB.toFixed(1)} MB` : '-'}
            </Descriptions.Item>
            <Descriptions.Item label="在线 Smux 隧道数">
              {serverInfo?.onlineTunnels ?? 0}
            </Descriptions.Item>
            <Descriptions.Item label="活跃多路复用流">
              {serverInfo?.totalSmuxStreams ?? 0}
            </Descriptions.Item>
          </Descriptions>
        </ProCard>
      ),
    },
  ];

  return (
    <PageContainer
      title="系统操作审计日志与数据库热备份"
      subTitle="全量记录登录、远控接入、命令下发、微信查看与权限变更审计流水，支持 SQLite VACUUM INTO 热备份与多库快照下载"
    >
      <Tabs type="card" items={tabItems} />
    </PageContainer>
  );
};

export default SystemLogsAndBackupPage;

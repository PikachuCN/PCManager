import {
  AppstoreOutlined,
  CameraOutlined,
  CodeOutlined,
  DeleteOutlined,
  DesktopOutlined,
  EditOutlined,
  EyeOutlined,
  PlusOutlined,
  SwapOutlined,
  WechatOutlined,
  WindowsOutlined,
} from '@ant-design/icons';
import {
  ModalForm,
  PageContainer,
  ProFormSelect,
  ProFormText,
  ProFormTextArea,
  ProTable,
} from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { history, useAccess } from '@umijs/max';
import {
  Alert,
  Badge,
  Button,
  Dropdown,
  Input,
  Modal,
  Progress,
  Radio,
  Select,
  Space,
  Tag,
  Tooltip,
  Typography,
  message,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  captureWallSnapshots,
  deleteDevice,
  getDeviceById,
  listDeviceGroups,
  listDevices,
  sendBatchDeviceCommand,
  updateDevice,
} from '@/services/device';
import {
  formatRelativeTime,
  KMS_STATUS_MAP,
  MCMS_STATUS_MAP,
  metricColor,
} from '@/utils/format';

const DeviceListPage: React.FC = () => {
  const access = useAccess();
  const actionRef = useRef<ActionType>();
  const [groups, setGroups] = useState<API.DeviceGroup[]>([]);
  const [selectedRowKeys, setSelectedRowKeys] = useState<number[]>([]);

  // 编辑弹窗（先拉最新详情回填）
  const [editOpen, setEditOpen] = useState(false);
  const [editingDevice, setEditingDevice] = useState<API.Device | null>(null);

  // 高危永久删除弹窗（二次输入 DELETE 确认）
  const [deleteTarget, setDeleteTarget] = useState<API.Device | null>(null);
  const [deleteMode, setDeleteMode] = useState<'disable' | 'permanent'>('disable');
  const [deleteConfirmText, setDeleteConfirmText] = useState('');
  const [deleting, setDeleting] = useState(false);

  // 批量远程命令 / 分组 / OTA 通道弹窗
  const [batchCmdOpen, setBatchCmdOpen] = useState(false);
  const [batchCmdText, setBatchCmdText] = useState('');
  const [batchCmdLoading, setBatchCmdLoading] = useState(false);

  const [batchGroupOpen, setBatchGroupOpen] = useState(false);
  const [targetGroupId, setTargetGroupId] = useState<number | undefined>();

  const [batchChannelOpen, setBatchChannelOpen] = useState(false);
  const [targetChannel, setTargetChannel] = useState<string>('stable');

  useEffect(() => {
    listDeviceGroups()
      .then((list) => setGroups(Array.isArray(list) ? list : []))
      .catch(() => {});
  }, []);

  const openEditModal = async (record: API.Device) => {
    const fresh = await getDeviceById(record.id);
    setEditingDevice(fresh);
    setEditOpen(true);
  };

  const handleBatchCapture = async () => {
    if (selectedRowKeys.length === 0) return;
    const res = await captureWallSnapshots({ deviceIds: selectedRowKeys, force: true });
    message.success(`批量抓拍完成：成功 ${res?.captured ?? 0} 台，跳过 ${res?.skipped ?? 0} 台`);
    setSelectedRowKeys([]);
  };

  const handleBatchExecCommand = async () => {
    if (!batchCmdText.trim() || selectedRowKeys.length === 0) {
      message.warning('请输入要执行的命令');
      return;
    }
    setBatchCmdLoading(true);
    try {
      const res = await sendBatchDeviceCommand({
        deviceIds: selectedRowKeys,
        action: 'exec_shell',
        payload: { command: batchCmdText.trim() },
      });
      message.success(`已向 ${res?.dispatched ?? 0} / ${res?.total ?? selectedRowKeys.length} 台在线电脑下发命令`);
      setBatchCmdOpen(false);
      setBatchCmdText('');
      setSelectedRowKeys([]);
    } finally {
      setBatchCmdLoading(false);
    }
  };

  const handleBatchAssignGroup = async () => {
    if (!targetGroupId || selectedRowKeys.length === 0) {
      message.warning('请选择目标分组');
      return;
    }
    await Promise.all(selectedRowKeys.map((id) => updateDevice(id, { groupId: targetGroupId })));
    message.success(`已将 ${selectedRowKeys.length} 台电脑移至新分组`);
    setBatchGroupOpen(false);
    setTargetGroupId(undefined);
    setSelectedRowKeys([]);
    actionRef.current?.reload();
  };

  const handleBatchChannel = async () => {
    if (selectedRowKeys.length === 0) return;
    await Promise.all(
      selectedRowKeys.map((id) => updateDevice(id, { otaChannel: targetChannel })),
    );
    message.success(`已将 ${selectedRowKeys.length} 台电脑 OTA 通道切换为 ${targetChannel}`);
    setBatchChannelOpen(false);
    setSelectedRowKeys([]);
    actionRef.current?.reload();
  };

  const handleConfirmDelete = async () => {
    if (!deleteTarget) return;
    if (deleteMode === 'permanent' && deleteConfirmText.trim() !== 'DELETE') {
      message.error('永久删除必须完整输入 DELETE 进行二次确认');
      return;
    }
    setDeleting(true);
    try {
      await deleteDevice(deleteTarget.id, deleteMode === 'permanent');
      message.success(deleteMode === 'permanent' ? '电脑记录及关联数据已永久删除' : '设备已停用');
      setDeleteTarget(null);
      setDeleteMode('disable');
      setDeleteConfirmText('');
      actionRef.current?.reload();
    } finally {
      setDeleting(false);
    }
  };

  const groupValueEnum = groups.reduce<Record<string, { text: string }>>((acc, g) => {
    acc[String(g.id)] = { text: g.name };
    return acc;
  }, {});

  const columns: ProColumns<API.Device>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '电脑名 / 资产号 / 保管人 / IP / 序列号 / UUID' },
    },
    {
      title: '电脑名称 / 资产标识',
      dataIndex: 'hostname',
      width: 240,
      fixed: 'left',
      search: false,
      render: (_, r) => (
        <div>
          <Space size={6}>
            <Badge status={r.online ? 'success' : 'default'} />
            <a
              style={{ fontWeight: 600 }}
              onClick={() => history.push(`/devices/detail/${r.id}`)}
            >
              {r.deviceName || r.machineName || r.hostname}
            </a>
            {r.hardwareAlert && (
              <Tag color="red" style={{ marginInlineEnd: 0, fontSize: 10 }}>
                硬件变更
              </Tag>
            )}
          </Space>
          <div style={{ fontSize: 12, color: '#64748b', marginTop: 2 }}>
            <span className="pcm-mono">{r.machineName || r.hostname}</span>
            {r.mcmsAssetCode && (
              <Tag color="geekblue" className="pcm-mono" style={{ marginLeft: 6, fontSize: 11 }}>
                {r.mcmsAssetCode}
              </Tag>
            )}
          </div>
        </div>
      ),
    },
    {
      title: '在线状态',
      dataIndex: 'online',
      hideInTable: true,
      valueType: 'select',
      valueEnum: {
        true: { text: '在线' },
        false: { text: '离线' },
      },
    },
    {
      title: '所属分组',
      dataIndex: 'groupId',
      width: 125,
      valueType: 'select',
      valueEnum: groupValueEnum,
      render: (_, r) => (r.groupName ? <Tag color="blue">{r.groupName}</Tag> : <Tag>未分组</Tag>),
    },
    {
      title: '保管人 / 登录用户',
      dataIndex: 'userName',
      width: 135,
      search: false,
      render: (_, r) => (
        <div style={{ fontSize: 12 }}>
          <div style={{ fontWeight: 500 }}>{r.mcmsCustodianName || r.userName || '-'}</div>
          {r.mcmsLocation && <div style={{ color: '#94a3b8' }}>{r.mcmsLocation}</div>}
        </div>
      ),
    },
    {
      title: '资源负载 (CPU / 内存 / C盘)',
      width: 205,
      search: false,
      render: (_, r) => (
        <div style={{ fontSize: 11.5, lineHeight: 1.5 }}>
          <Space size={8} className="pcm-mono">
            <span>
              CPU{' '}
              <b style={{ color: metricColor(r.cpuPercent) }}>{Math.round(r.cpuPercent ?? 0)}%</b>
            </span>
            <span>
              MEM{' '}
              <b style={{ color: metricColor(r.memoryPercent) }}>
                {Math.round(r.memoryPercent ?? 0)}%
              </b>
            </span>
          </Space>
          <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 2 }}>
            <span style={{ color: '#64748b', width: 24 }}>C:</span>
            <Progress
              percent={Math.round(r.diskCPercent ?? 0)}
              size="small"
              strokeColor={metricColor(r.diskCPercent)}
              style={{ flex: 1, margin: 0 }}
            />
          </div>
        </div>
      ),
    },
    {
      title: '网络与归属地',
      width: 175,
      search: false,
      render: (_, r) => (
        <div style={{ fontSize: 12 }}>
          <div className="pcm-mono" style={{ color: '#334155' }}>
            {r.localIp || '-'}
          </div>
          {r.publicIp && (
            <div className="pcm-mono" style={{ color: '#64748b', fontSize: 11 }}>
              {r.publicIp} {r.ipLocation ? `· ${r.ipLocation}` : ''}
            </div>
          )}
        </div>
      ),
    },
    {
      title: '系统与激活',
      dataIndex: 'kmsStatus',
      width: 150,
      search: false,
      render: (_, r) => {
        const kms = KMS_STATUS_MAP[r.kmsStatus || 'unknown'] || KMS_STATUS_MAP.unknown;
        return (
          <div style={{ fontSize: 12 }}>
            <div>
              <WindowsOutlined style={{ color: '#1677ff', marginRight: 4 }} />
              {(r.os || 'Windows').replace('Microsoft ', '')}
            </div>
            <Tag color={kms.color} style={{ marginTop: 2, fontSize: 11 }}>
              KMS: {kms.text}
            </Tag>
          </div>
        );
      },
    },
    {
      title: '客户端 / 通道 / 微信',
      dataIndex: 'otaChannel',
      width: 155,
      valueType: 'select',
      valueEnum: {
        stable: { text: 'stable 正式版' },
        beta: { text: 'beta 灰度版' },
        manual: { text: 'manual 手动/熔断' },
      },
      render: (_, r) => (
        <div style={{ fontSize: 12 }}>
          <Space size={4}>
            <span className="pcm-mono">{r.clientVersion || '-'}</span>
            <Tag
              color={
                r.otaChannel === 'manual'
                  ? 'orange'
                  : r.otaChannel === 'beta'
                  ? 'purple'
                  : 'blue'
              }
              style={{ marginInlineEnd: 0, fontSize: 10 }}
            >
              {r.otaChannel || 'stable'}
            </Tag>
          </Space>
          <div style={{ marginTop: 3 }}>
            <Tag
              color={(r.wxAccountCount ?? 0) > 0 ? 'green' : 'default'}
              icon={<WechatOutlined />}
              style={{ fontSize: 11 }}
            >
              {r.wxAccountCount ?? 0} 个受管号
            </Tag>
          </div>
        </div>
      ),
    },
    {
      title: 'MCMS 资产状态',
      dataIndex: 'mcmsAssetStatus',
      width: 125,
      search: false,
      render: (_, r) => {
        if (!r.mcmsAssetCode) return <Typography.Text type="secondary">未关联</Typography.Text>;
        const st = MCMS_STATUS_MAP[r.mcmsAssetStatus || ''] || {
          text: r.mcmsAssetStatus || '已关联',
          color: 'blue',
        };
        return <Tag color={st.color}>{st.text}</Tag>;
      },
    },
    {
      title: '最近在线',
      dataIndex: 'lastOnlineAt',
      width: 115,
      search: false,
      render: (_, r) => (
        <Tooltip title={r.lastOnlineAt || r.lastReportAt || '-'}>
          <span style={{ fontSize: 12, color: '#64748b' }}>
            {formatRelativeTime(r.lastOnlineAt || r.lastReportAt)}
          </span>
        </Tooltip>
      ),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 185,
      fixed: 'right',
      render: (_, r) => [
        <Button
          key="detail"
          type="link"
          size="small"
          icon={<EyeOutlined />}
          onClick={() => history.push(`/devices/detail/${r.id}`)}
        >
          详情
        </Button>,
        access.canRemoteObserve && (
          <Button
            key="remote"
            type="link"
            size="small"
            icon={<DesktopOutlined />}
            disabled={!r.online}
            onClick={() => history.push(`/remote/desktop/${r.id}`)}
          >
            远控
          </Button>
        ),
        <Dropdown
          key="more"
          menu={{
            items: [
              {
                key: 'edit',
                label: '编辑档案',
                icon: <EditOutlined />,
                disabled: !access.canEditDevice,
                onClick: () => openEditModal(r),
              },
              {
                key: 'delete',
                label: '停用 / 永久删除',
                icon: <DeleteOutlined />,
                danger: true,
                disabled: !access.canDeleteDevice,
                onClick: () => {
                  setDeleteTarget(r);
                  setDeleteMode('disable');
                  setDeleteConfirmText('');
                },
              },
            ],
          }}
        >
          <Button type="link" size="small">
            更多
          </Button>
        </Dropdown>,
      ],
    },
  ];

  return (
    <PageContainer
      title="电脑设备台账"
      subTitle="全公司受管电脑统一资产视图，默认按最新入库倒序，支持多维检索、批量远程命令、批量抓拍与 OTA 通道切换"
    >
      <ProTable<API.Device>
        actionRef={actionRef}
        rowKey="id"
        size="middle"
        scroll={{ x: 1500 }}
        search={{ labelWidth: 'auto', defaultCollapsed: false }}
        rowSelection={{
          selectedRowKeys,
          onChange: (keys) => setSelectedRowKeys(keys as number[]),
        }}
        tableAlertRender={({ selectedRowKeys: keys, onCleanSelected }) => (
          <Space size={12}>
            <span>
              已选择 <b>{keys.length}</b> 台电脑
            </span>
            <a onClick={onCleanSelected}>取消选择</a>
          </Space>
        )}
        tableAlertOptionRender={() => (
          <Space size={8} wrap>
            {access.canWallCapture && (
              <Button size="small" icon={<CameraOutlined />} onClick={handleBatchCapture}>
                批量抓拍画面
              </Button>
            )}
            {access.canDeviceCommand && (
              <Button
                size="small"
                icon={<CodeOutlined />}
                onClick={() => {
                  setBatchCmdText('');
                  setBatchCmdOpen(true);
                }}
              >
                批量执行命令
              </Button>
            )}
            {access.canEditDevice && (
              <>
                <Button
                  size="small"
                  icon={<SwapOutlined />}
                  onClick={() => setBatchGroupOpen(true)}
                >
                  分配分组
                </Button>
                <Button size="small" onClick={() => setBatchChannelOpen(true)}>
                  切换 OTA 通道
                </Button>
              </>
            )}
          </Space>
        )}
        toolBarRender={() => [
          access.canViewWall && (
            <Button
              key="wall"
              icon={<AppstoreOutlined />}
              onClick={() => history.push('/devices/wall')}
            >
              仿真设备墙
            </Button>
          ),
          access.canManageEnrollment && (
            <Button
              key="provision"
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => history.push('/devices/provision')}
            >
              新机一键入库
            </Button>
          ),
        ]}
        request={async (params) => {
          const { current, pageSize, ...rest } = params;
          const res = await listDevices({
            page: current || 1,
            pageSize: pageSize || 20,
            ...rest,
          });
          const { items, total } = normalizePageData<API.Device>(res);
          return { data: items, total, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20, showSizeChanger: true }}
      />

      {/* 编辑电脑档案弹窗：先拉最新详情回填 + >=6 字段采用两列栅格 + destroyOnClose */}
      <ModalForm
        title={`编辑电脑档案${editingDevice ? ` — ${editingDevice.machineName || editingDevice.hostname}` : ''}`}
        open={editOpen}
        onOpenChange={setEditOpen}
        initialValues={editingDevice || undefined}
        grid
        rowProps={{ gutter: 16 }}
        width={680}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (!editingDevice) return false;
          await updateDevice(editingDevice.id, values);
          message.success('设备档案已更新');
          setEditOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="deviceName"
          label="设备显示名称"
          colProps={{ span: 12 }}
          placeholder="如：研发部-张三主力机"
        />
        <ProFormSelect
          name="groupId"
          label="所属设备分组"
          colProps={{ span: 12 }}
          options={groups.map((g) => ({ label: g.name, value: g.id }))}
        />
        <ProFormText
          name="mcmsAssetCode"
          label="MCMS 固定资产编号"
          colProps={{ span: 12 }}
          placeholder="如 ZC-2026-0001"
        />
        <ProFormSelect
          name="otaChannel"
          label="OTA 升级通道"
          colProps={{ span: 12 }}
          options={[
            { label: 'stable (正式版)', value: 'stable' },
            { label: 'beta (灰度版)', value: 'beta' },
            { label: 'manual (手动/已熔断)', value: 'manual' },
          ]}
        />
        <ProFormText
          name="tags"
          label="管理标签（逗号分隔）"
          colProps={{ span: 12 }}
          placeholder="如 销售,重点审计"
        />
        <ProFormSelect
          name="hardwareAlert"
          label="硬件变更告警状态"
          colProps={{ span: 12 }}
          options={[
            { label: '正常（已确认）', value: false },
            { label: '存在变更告警', value: true },
          ]}
        />
        <ProFormTextArea name="remark" label="备注说明" colProps={{ span: 24 }} />
      </ModalForm>

      {/* 批量远程命令 */}
      <Modal
        title={`批量下发远程命令（已选 ${selectedRowKeys.length} 台电脑）`}
        open={batchCmdOpen}
        onCancel={() => setBatchCmdOpen(false)}
        onOk={handleBatchExecCommand}
        confirmLoading={batchCmdLoading}
        okText="下发执行"
        destroyOnClose
        width={560}
      >
        <Alert
          type="info"
          showIcon
          style={{ marginBottom: 12 }}
          message="命令将通过 PC-Tunnel Smux v2 通道并发下发至在线电脑的 System 服务执行。"
        />
        <Input.TextArea
          rows={4}
          className="pcm-mono"
          placeholder="例如：ipconfig /flushdns 或 powershell -Command Get-ComputerInfo"
          value={batchCmdText}
          onChange={(e) => setBatchCmdText(e.target.value)}
        />
      </Modal>

      {/* 批量分配分组 */}
      <Modal
        title={`批量分配分组（已选 ${selectedRowKeys.length} 台电脑）`}
        open={batchGroupOpen}
        onCancel={() => setBatchGroupOpen(false)}
        onOk={handleBatchAssignGroup}
        destroyOnClose
      >
        <Select
          style={{ width: '100%', marginTop: 8 }}
          placeholder="请选择目标设备分组"
          value={targetGroupId}
          onChange={setTargetGroupId}
          options={groups.map((g) => ({ label: g.name, value: g.id }))}
        />
      </Modal>

      {/* 批量切换 OTA 通道 */}
      <Modal
        title={`批量切换 OTA 通道（已选 ${selectedRowKeys.length} 台电脑）`}
        open={batchChannelOpen}
        onCancel={() => setBatchChannelOpen(false)}
        onOk={handleBatchChannel}
        destroyOnClose
      >
        <Radio.Group
          value={targetChannel}
          onChange={(e) => setTargetChannel(e.target.value)}
          style={{ display: 'flex', flexDirection: 'column', gap: 10, marginTop: 8 }}
        >
          <Radio value="stable">
            <b>stable</b> — 正式生产通道（自动跟进最新稳定版）
          </Radio>
          <Radio value="beta">
            <b>beta</b> — 灰度测试通道（优先验证新版本）
          </Radio>
          <Radio value="manual">
            <b>manual</b> — 仅手动升级（暂停自动推送）
          </Radio>
        </Radio.Group>
      </Modal>

      {/* 停用或高危永久删除弹窗（强制二次输入 DELETE） */}
      <Modal
        title={`停用或永久删除电脑：${deleteTarget?.deviceName || deleteTarget?.machineName || deleteTarget?.hostname || ''}`}
        open={!!deleteTarget}
        onCancel={() => setDeleteTarget(null)}
        onOk={handleConfirmDelete}
        confirmLoading={deleting}
        okButtonProps={{ danger: deleteMode === 'permanent' }}
        okText={deleteMode === 'permanent' ? '确认永久删除' : '确认停用'}
        destroyOnClose
      >
        <Radio.Group
          value={deleteMode}
          onChange={(e) => setDeleteMode(e.target.value)}
          style={{ display: 'flex', flexDirection: 'column', gap: 12, marginTop: 8 }}
        >
          <Radio value="disable">
            <b>仅停用归档（推荐）</b> — 保留电脑档案、命令历史与关联审计记录
          </Radio>
          <Radio value="permanent">
            <span style={{ color: '#ef4444', fontWeight: 600 }}>永久删除（不可恢复）</span> —
            彻底清除该电脑记录、设备凭证哈希及关联命令/快照数据
          </Radio>
        </Radio.Group>

        {deleteMode === 'permanent' && (
          <div style={{ marginTop: 16 }}>
            <Alert
              type="error"
              showIcon
              style={{ marginBottom: 10 }}
              message="高危操作二次确认：请在下方输入框完整键入 DELETE 后点击确认"
            />
            <Input
              placeholder="请输入 DELETE"
              value={deleteConfirmText}
              onChange={(e) => setDeleteConfirmText(e.target.value)}
            />
          </div>
        )}
      </Modal>
    </PageContainer>
  );
};

export default DeviceListPage;

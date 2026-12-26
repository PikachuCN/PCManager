import {
  CloudDownloadOutlined,
  DesktopOutlined,
  EditOutlined,
  EyeOutlined,
  MessageOutlined,
  PictureOutlined,
  PlusOutlined,
  RobotOutlined,
  SoundOutlined,
  SyncOutlined,
  UserOutlined,
  WarningOutlined,
  WechatOutlined,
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
import { useAccess } from '@umijs/max';
import {
  Alert,
  Avatar,
  Button,
  Checkbox,
  Descriptions,
  Drawer,
  Empty,
  Image,
  Input,
  Modal,
  Segmented,
  Select,
  Space,
  Spin,
  Table,
  Tag,
  Timeline,
  Tooltip,
  Typography,
  message,
} from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import { downloadWithAuth, normalizePageData } from '@/services/api';
import {
  batchUpdateWxContacts,
  buildWxMediaUrl,
  createWxContact,
  generateWxChatSummary,
  getWxContactDetail,
  getWxContactMedia,
  listWxAccounts,
  listWxContactMessages,
  listWxContacts,
  requestWxContactChatSync,
  requestWxContactMediaFetch,
  updateWxContact,
} from '@/services/wechat';
import { formatTime, WX_LEVELS, WX_LEVEL_COLOR } from '@/utils/format';
import { playWechatVoice } from '@/utils/silkPlayer';

const renderGender = (g?: number) =>
  g === 1 ? (
    <Tag color="blue">男</Tag>
  ) : g === 2 ? (
    <Tag color="magenta">女</Tag>
  ) : (
    <span style={{ color: '#94a3b8' }}>—</span>
  );

const WxContactsPage: React.FC = () => {
  const access = useAccess();
  const actionRef = useRef<ActionType>();

  const [accounts, setAccounts] = useState<API.WxAccount[]>([]);
  const [scope, setScope] = useState<'all' | 'overlap'>('all');
  const [accountFilter, setAccountFilter] = useState<string | undefined>();
  const [selectedRowKeys, setSelectedRowKeys] = useState<number[]>([]);

  // 客户详情抽屉（多销售备注对比 + 身份变更时间线）
  const [detailOpen, setDetailOpen] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detail, setDetail] = useState<API.WxContactDetail | null>(null);

  // 编辑 / 新建 / 批量修改等级与标签
  const [editOpen, setEditOpen] = useState(false);
  const [editing, setEditing] = useState<API.WxContact | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [batchOpen, setBatchOpen] = useState(false);
  const [batchLevel, setBatchLevel] = useState<string | undefined>();
  const [batchTags, setBatchTags] = useState('');
  const [batchSaving, setBatchSaving] = useState(false);

  // 按需聊天记录 + 图片缓存 + SILK 语音 + AI 会话概览抽屉
  const [chatOpen, setChatOpen] = useState(false);
  const [chatContact, setChatContact] = useState<API.WxContact | null>(null);
  const [chatMsgs, setChatMsgs] = useState<API.WxMessage[]>([]);
  const [chatLoading, setChatLoading] = useState(false);
  const [chatSyncing, setChatSyncing] = useState(false);
  const [includeMedia, setIncludeMedia] = useState(false);
  const [mediaInfo, setMediaInfo] = useState<API.WxMediaInfo | null>(null);
  const [mediaFetching, setMediaFetching] = useState(false);
  const [playingVoiceId, setPlayingVoiceId] = useState<string | null>(null);
  const audioRef = useRef<HTMLAudioElement | null>(null);

  // AI 会话摘要
  const [aiLoading, setAiLoading] = useState(false);
  const [aiSummary, setAiSummary] = useState<string | null>(null);

  useEffect(() => {
    listWxAccounts({ page: 1, pageSize: 200 })
      .then((res) => setAccounts(normalizePageData<API.WxAccount>(res).items))
      .catch(() => {});
  }, []);

  useEffect(() => {
    actionRef.current?.reload();
  }, [scope, accountFilter]);

  const openDetailDrawer = async (record: API.WxContact) => {
    setDetailOpen(true);
    setDetail(null);
    setDetailLoading(true);
    try {
      const res = await getWxContactDetail(record.id);
      setDetail(res);
    } finally {
      setDetailLoading(false);
    }
  };

  const openEditModal = async (record: API.WxContact) => {
    let fresh = record;
    try {
      const d = await getWxContactDetail(record.id);
      if (d?.contact) fresh = d.contact;
    } catch {}
    setEditing(fresh);
    setEditOpen(true);
  };

  const loadChatAndMedia = async (contactId: number) => {
    setChatLoading(true);
    try {
      const [msgRes, medRes] = await Promise.all([
        listWxContactMessages(contactId, { take: 200 }),
        getWxContactMedia(contactId).catch(() => null),
      ]);
      setChatMsgs(msgRes?.messages || []);
      if (msgRes?.contact) setChatContact(msgRes.contact);
      setMediaInfo(medRes);
    } finally {
      setChatLoading(false);
    }
  };

  const openChatDrawer = async (record: API.WxContact) => {
    setChatContact(record);
    setChatOpen(true);
    setChatMsgs([]);
    setMediaInfo(null);
    setAiSummary(null);
    await loadChatAndMedia(record.id);
  };

  const handleRequestChatSync = async () => {
    if (!chatContact) return;
    setChatSyncing(true);
    try {
      await requestWxContactChatSync(chatContact.id, includeMedia);
      message.success('已向归属电脑下发按需聊天记录同步指令，请稍后刷新查看');
      await loadChatAndMedia(chatContact.id);
    } finally {
      setChatSyncing(false);
    }
  };

  const handleFetchMedia = async () => {
    if (!chatContact) return;
    setMediaFetching(true);
    try {
      await requestWxContactMediaFetch(chatContact.id);
      message.success('已请求远程解密并缓存该客户聊天图片与语音（临时缓存 7 天自动清理）');
      await loadChatAndMedia(chatContact.id);
    } finally {
      setMediaFetching(false);
    }
  };

  const handlePlayVoice = async (svrId: string, rawUrl: string) => {
    if (audioRef.current) {
      audioRef.current.pause();
      audioRef.current = null;
    }
    if (playingVoiceId === svrId) {
      setPlayingVoiceId(null);
      return;
    }
    setPlayingVoiceId(svrId);
    try {
      const url = buildWxMediaUrl(rawUrl);
      const res = await playWechatVoice(url, () => setPlayingVoiceId(null));
      if (res.audio) {
        audioRef.current = res.audio;
      } else if (res.fallbackDownload) {
        message.info(res.reason || '当前语音为 SILK 编码，正在下载原始文件供本地播放');
        await downloadWithAuth(rawUrl, `voice_${svrId}.silk`);
      }
    } catch (e: any) {
      message.error(e?.message || '语音播放失败');
      setPlayingVoiceId(null);
    }
  };

  const handleAiSummary = async () => {
    if (!chatContact) return;
    setAiLoading(true);
    try {
      const res = await generateWxChatSummary({ contactId: chatContact.id, hours: 720, limit: 200 });
      if (res.configured === false) {
        message.info(res.message || '服务端尚未配置 AI ApiKey');
        setAiSummary(res.message || 'AI 会话概览功能尚未在服务端配置 PCM_AI_API_KEY。');
      } else {
        setAiSummary(res.summary || res.message || '暂无摘要内容');
      }
    } finally {
      setAiLoading(false);
    }
  };

  const handleBatchSave = async () => {
    if (selectedRowKeys.length === 0) return;
    if (!batchLevel && !batchTags.trim()) {
      message.warning('请至少选择客户等级或填写管理标签');
      return;
    }
    setBatchSaving(true);
    try {
      await batchUpdateWxContacts({
        ids: selectedRowKeys,
        level: batchLevel,
        manageTags: batchTags.trim() || undefined,
      });
      message.success(`已批量更新 ${selectedRowKeys.length} 位客户管理字段`);
      setBatchOpen(false);
      setBatchLevel(undefined);
      setBatchTags('');
      setSelectedRowKeys([]);
      actionRef.current?.reload();
    } finally {
      setBatchSaving(false);
    }
  };

  const voiceMap = (mediaInfo?.voices || []).reduce<Record<string, string>>((acc, v) => {
    const key = String(v.svrId ?? v.serverId ?? '');
    if (key) acc[key] = v.url;
    return acc;
  }, {});

  const columns: ProColumns<API.WxContact>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '昵称 / 微信号 / wxId / 手机 / 管理备注 / 标签' },
    },
    {
      title: '客户昵称 / 身份',
      dataIndex: 'nickName',
      width: 230,
      fixed: 'left',
      search: false,
      render: (_, r) => (
        <Space>
          <Avatar src={r.avatar || undefined} icon={<UserOutlined />} size={34} />
          <div style={{ minWidth: 0 }}>
            <Space size={4}>
              <a style={{ fontWeight: 600 }} onClick={() => openDetailDrawer(r)}>
                {r.nickName || '(无昵称)'}
              </a>
              {r.salesCount > 1 && (
                <Tag color="error" icon={<WarningOutlined />} style={{ marginInlineEnd: 0 }}>
                  撞单×{r.salesCount}
                </Tag>
              )}
            </Space>
            <div style={{ fontSize: 12, color: '#64748b' }}>
              {r.alias ? `微信号: ${r.alias}` : r.wxId}
            </div>
          </div>
        </Space>
      ),
    },
    {
      title: '客户等级',
      dataIndex: 'level',
      width: 105,
      valueType: 'select',
      valueEnum: WX_LEVELS.reduce<Record<string, { text: string }>>((acc, lv) => {
        acc[lv] = { text: lv };
        return acc;
      }, {}),
      render: (_, r) =>
        r.level ? (
          <Tag color={WX_LEVEL_COLOR[r.level] || 'default'}>{r.level}</Tag>
        ) : (
          <span style={{ color: '#94a3b8' }}>未分级</span>
        ),
    },
    {
      title: '所属受管微信号（销售关联）',
      dataIndex: 'accounts',
      width: 240,
      search: false,
      render: (_, r) =>
        r.accounts && r.accounts.length > 0 ? (
          <Space size={4} wrap>
            {r.accounts.map((o, idx) => {
              const idKey = o.accountWxId || o.wxId || String(idx);
              const label = o.accountNick || o.nickName || o.nick || idKey;
              const salesNote = o.sales || o.remark;
              return (
                <Tooltip
                  key={idKey}
                  title={`原始ID: ${idKey}${salesNote ? ` · 销售/备注: ${salesNote}` : ''}`}
                >
                  <Tag icon={<WechatOutlined />} color="green">
                    {label}
                  </Tag>
                </Tooltip>
              );
            })}
          </Space>
        ) : (
          <span style={{ color: '#94a3b8' }}>手动录入</span>
        ),
    },
    {
      title: '关联销售数',
      dataIndex: 'salesCount',
      width: 100,
      search: false,
      render: (_, r) =>
        r.salesCount > 1 ? (
          <Tag color="red">
            <b>{r.salesCount}</b> 位销售
          </Tag>
        ) : (
          <span>{r.salesCount}</span>
        ),
    },
    {
      title: '性别 / 地区',
      width: 145,
      search: false,
      render: (_, r) => (
        <Space size={4}>
          {renderGender(r.gender)}
          <span style={{ fontSize: 12, color: '#64748b' }}>
            {[r.province, r.city].filter(Boolean).join(' ') || r.country || '—'}
          </span>
        </Space>
      ),
    },
    {
      title: '管理标签 / 备注',
      width: 210,
      search: false,
      render: (_, r) => (
        <div>
          {r.manageTags && (
            <Space size={3} wrap style={{ marginBottom: 2 }}>
              {r.manageTags
                .split(/[,，]/)
                .filter(Boolean)
                .map((t) => (
                  <Tag key={t} color="blue" style={{ fontSize: 11 }}>
                    {t.trim()}
                  </Tag>
                ))}
            </Space>
          )}
          {r.manageRemark && (
            <div style={{ fontSize: 12, color: '#64748b' }} title={r.manageRemark}>
              {r.manageRemark}
            </div>
          )}
          {!r.manageTags && !r.manageRemark && <span style={{ color: '#94a3b8' }}>—</span>}
        </div>
      ),
    },
    {
      title: '最近活跃',
      dataIndex: 'lastSeenAt',
      width: 160,
      search: false,
      render: (_, r) => formatTime(r.lastSeenAt),
    },
    {
      title: '操作',
      valueType: 'option',
      width: 190,
      fixed: 'right',
      render: (_, r) => [
        <Button key="detail" type="link" size="small" icon={<EyeOutlined />} onClick={() => openDetailDrawer(r)}>
          撞单/详情
        </Button>,
        access.canViewWxChat && (
          <Button key="chat" type="link" size="small" icon={<MessageOutlined />} onClick={() => openChatDrawer(r)}>
            聊天
          </Button>
        ),
        access.canManageWxContact && (
          <Button key="edit" type="link" size="small" icon={<EditOutlined />} onClick={() => openEditModal(r)}>
            分级
          </Button>
        ),
      ],
    },
  ];

  return (
    <PageContainer
      title="全公司微信去重客户库"
      subTitle="按原始 wxId 全局去重沉淀企业客户资产，自动标记多销售重合撞单（SalesCount > 1），管理层分级与标签永不被同步覆盖"
    >
      <ProTable<API.WxContact>
        actionRef={actionRef}
        rowKey="id"
        scroll={{ x: 1460 }}
        search={{ labelWidth: 'auto' }}
        rowSelection={
          access.canManageWxContact
            ? {
                selectedRowKeys,
                onChange: (keys) => setSelectedRowKeys(keys as number[]),
              }
            : undefined
        }
        tableAlertRender={({ selectedRowKeys: keys, onCleanSelected }) => (
          <Space size={12}>
            <span>
              已选 <b>{keys.length}</b> 位客户
            </span>
            <a onClick={onCleanSelected}>取消选择</a>
          </Space>
        )}
        tableAlertOptionRender={() => (
          <Button size="small" type="primary" onClick={() => setBatchOpen(true)}>
            批量设置等级 / 标签
          </Button>
        )}
        toolBarRender={() => [
          <Segmented
            key="scope"
            value={scope}
            onChange={(v) => setScope(v as 'all' | 'overlap')}
            options={[
              { label: '全部客户', value: 'all' },
              {
                label: (
                  <Space size={4}>
                    <WarningOutlined style={{ color: '#ef4444' }} />
                    <span>仅看撞单 (SalesCount &gt; 1)</span>
                  </Space>
                ),
                value: 'overlap',
              },
            ]}
          />,
          <Select
            key="acct"
            allowClear
            placeholder="按受管微信号筛选"
            style={{ width: 200 }}
            value={accountFilter}
            onChange={setAccountFilter}
            options={accounts.map((a) => ({
              label: a.nickName ? `${a.nickName} (${a.alias || a.wxId})` : a.wxId,
              value: a.wxId,
            }))}
          />,
          access.canManageWxContact && (
            <Button
              key="create"
              type="primary"
              icon={<PlusOutlined />}
              onClick={() => setCreateOpen(true)}
            >
              手动录入客户
            </Button>
          ),
        ]}
        request={async (params) => {
          const { current, pageSize, ...rest } = params;
          const res = await listWxContacts({
            page: current || 1,
            pageSize: pageSize || 20,
            overlap: scope === 'overlap' ? 'true' : undefined,
            account: accountFilter,
            ...rest,
          });
          const { items, total } = normalizePageData<API.WxContact>(res);
          return { data: items, total, success: true };
        }}
        columns={columns}
        pagination={{ defaultPageSize: 20, showSizeChanger: true }}
      />

      {/* 客户档案详情抽屉（多销售备注对比 + 身份变更时间线） */}
      <Drawer
        title="客户数字资产档案与多销售备注对比"
        width={680}
        open={detailOpen}
        onClose={() => setDetailOpen(false)}
        destroyOnClose
      >
        <Spin spinning={detailLoading}>
          {detail && (
            <Space direction="vertical" size={18} style={{ width: '100%' }}>
              <Space size={14}>
                <Avatar src={detail.contact.avatar || undefined} icon={<UserOutlined />} size={56} />
                <div>
                  <Space>
                    <span style={{ fontSize: 16, fontWeight: 700 }}>
                      {detail.contact.nickName || '(无昵称)'}
                    </span>
                    {detail.contact.level && (
                      <Tag color={WX_LEVEL_COLOR[detail.contact.level] || 'blue'}>
                        {detail.contact.level}
                      </Tag>
                    )}
                    {detail.contact.salesCount > 1 && (
                      <Tag color="error" icon={<WarningOutlined />}>
                        撞单客户 ({detail.contact.salesCount} 位销售跟进)
                      </Tag>
                    )}
                  </Space>
                  <div style={{ color: '#64748b', fontSize: 12, marginTop: 4 }} className="pcm-mono">
                    原始 ID: {detail.contact.wxId}
                    {detail.contact.alias ? ` · 微信号: ${detail.contact.alias}` : ''}
                  </div>
                </div>
              </Space>

              <Descriptions bordered size="small" column={2}>
                <Descriptions.Item label="性别">{renderGender(detail.contact.gender)}</Descriptions.Item>
                <Descriptions.Item label="联系电话">{detail.contact.phone || '—'}</Descriptions.Item>
                <Descriptions.Item label="地区" span={2}>
                  {[detail.contact.country, detail.contact.province, detail.contact.city]
                    .filter(Boolean)
                    .join(' ') || '—'}
                </Descriptions.Item>
                <Descriptions.Item label="管理标签" span={2}>
                  {detail.contact.manageTags
                    ? detail.contact.manageTags
                        .split(/[,，]/)
                        .filter(Boolean)
                        .map((t) => (
                          <Tag key={t} color="blue">
                            {t.trim()}
                          </Tag>
                        ))
                    : '—'}
                </Descriptions.Item>
                <Descriptions.Item label="管理备注" span={2}>
                  {detail.contact.manageRemark || '—'}
                </Descriptions.Item>
              </Descriptions>

              <div>
                <div style={{ fontWeight: 600, marginBottom: 8 }}>
                  多销售好友关系与备注对比（{detail.friendships.length} 条）
                </div>
                <Table<API.WxFriendship>
                  size="small"
                  rowKey="id"
                  pagination={false}
                  dataSource={detail.friendships}
                  columns={[
                    {
                      title: '受管微信号',
                      dataIndex: 'accountNick',
                      render: (_, r) => (
                        <div>
                          <b>{r.accountNick || r.accountWxId}</b>
                          {r.accountRemark && (
                            <div style={{ fontSize: 11, color: '#64748b' }}>{r.accountRemark}</div>
                          )}
                        </div>
                      ),
                    },
                    { title: '销售对该客户备注', dataIndex: 'remark', render: (v) => v || '—' },
                    { title: '备注电话', dataIndex: 'remarkPhone', render: (v) => v || '—' },
                    {
                      title: '采集电脑',
                      dataIndex: 'accountMachine',
                      render: (v) =>
                        v ? (
                          <Tag icon={<DesktopOutlined />}>{v}</Tag>
                        ) : (
                          '—'
                        ),
                    },
                    { title: '更新时间', dataIndex: 'updatedAt', render: (v) => formatTime(v) },
                  ]}
                />
              </div>

              <div>
                <div style={{ fontWeight: 600, marginBottom: 8 }}>
                  身份字段变更留痕时间线（{detail.history.length} 条）
                </div>
                {detail.history.length > 0 ? (
                  <Timeline
                    items={detail.history.map((h, idx) => ({
                      key: h.id ?? idx,
                      children: (
                        <div>
                          <Tag color="blue">{h.field}</Tag>
                          <span
                            style={{
                              color: '#ef4444',
                              textDecoration: 'line-through',
                              margin: '0 6px',
                            }}
                          >
                            {h.oldValue || '(空)'}
                          </span>
                          → <b style={{ marginLeft: 4 }}>{h.newValue || '(空)'}</b>
                          <div style={{ color: '#94a3b8', fontSize: 12, marginTop: 2 }}>
                            {formatTime(h.changedAt || h.createdAt)}
                            {h.observedBy ? ` · 来源 ${h.observedBy}` : ''}
                          </div>
                        </div>
                      ),
                    }))}
                  />
                ) : (
                  <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="暂无身份字段变更历史" />
                )}
              </div>
            </Space>
          )}
        </Spin>
      </Drawer>

      {/* 按需聊天记录 / 媒体预览 / SILK 语音 / AI 会话概览抽屉 */}
      <Drawer
        title={`按需聊天记录 · ${chatContact?.nickName || chatContact?.wxId || ''}`}
        width={620}
        open={chatOpen}
        onClose={() => {
          if (audioRef.current) {
            audioRef.current.pause();
            audioRef.current = null;
          }
          setPlayingVoiceId(null);
          setChatOpen(false);
        }}
        destroyOnClose
        extra={
          <Space>
            <Checkbox checked={includeMedia} onChange={(e) => setIncludeMedia(e.target.checked)}>
              含媒体
            </Checkbox>
            <Button
              type="primary"
              size="small"
              icon={<SyncOutlined />}
              loading={chatSyncing}
              onClick={handleRequestChatSync}
            >
              同步聊天
            </Button>
            {access.canUseWxAi && (
              <Button
                size="small"
                icon={<RobotOutlined />}
                loading={aiLoading}
                disabled={chatMsgs.length === 0}
                onClick={handleAiSummary}
              >
                AI 会话概览
              </Button>
            )}
          </Space>
        }
      >
        <Spin spinning={chatLoading}>
          {aiSummary && (
            <Alert
              type="info"
              showIcon
              closable
              icon={<RobotOutlined />}
              style={{ marginBottom: 14 }}
              message="AI 会话智能概览"
              description={<div style={{ whiteSpace: 'pre-wrap' }}>{aiSummary}</div>}
              onClose={() => setAiSummary(null)}
            />
          )}

          {chatMsgs.length === 0 ? (
            <Empty
              image={Empty.PRESENTED_IMAGE_SIMPLE}
              description="暂无已同步的聊天记录，可点击右上角「同步聊天」按需向采集电脑拉取"
            />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              <div style={{ textAlign: 'center', fontSize: 12, color: '#94a3b8' }}>
                共 {chatMsgs.length} 条记录 · 64 位消息类型及 zstd XML 已自动摘要解析
              </div>
              {chatMsgs.map((m) => {
                const voiceUrl = m.serverId ? voiceMap[String(m.serverId)] : undefined;
                return (
                  <div
                    key={m.id}
                    style={{ display: 'flex', justifyContent: m.isSender ? 'flex-end' : 'flex-start' }}
                  >
                    <div style={{ maxWidth: '78%' }}>
                      <div
                        style={{
                          background: m.isSender ? '#d9f7be' : '#f8fafc',
                          border: `1px solid ${m.isSender ? '#b7eb8f' : '#e2e8f0'}`,
                          borderRadius: 10,
                          padding: '7px 11px',
                          wordBreak: 'break-word',
                          whiteSpace: 'pre-wrap',
                          fontSize: 13,
                        }}
                      >
                        {m.msgType === 34 ? (
                          voiceUrl ? (
                            <Space size={8}>
                              <Button
                                size="small"
                                type="link"
                                style={{ padding: 0 }}
                                icon={<SoundOutlined />}
                                onClick={() => handlePlayVoice(String(m.serverId || m.id), voiceUrl)}
                              >
                                {playingVoiceId === String(m.serverId || m.id)
                                  ? '停止播放'
                                  : '播放语音 (.silk)'}
                              </Button>
                              <Tooltip title="下载原始 SILK 音频">
                                <Button
                                  size="small"
                                  type="text"
                                  icon={<CloudDownloadOutlined />}
                                  onClick={() =>
                                    downloadWithAuth(voiceUrl, `voice_${m.serverId || m.id}.silk`)
                                  }
                                />
                              </Tooltip>
                            </Space>
                          ) : (
                            <span style={{ color: '#64748b' }}>
                              <SoundOutlined style={{ marginRight: 4 }} />
                              [语音消息] 点击下方「远程取媒体缓存」后可播放/下载
                            </span>
                          )
                        ) : (
                          m.content
                        )}
                      </div>
                      <div
                        style={{
                          color: '#94a3b8',
                          fontSize: 11,
                          marginTop: 2,
                          textAlign: m.isSender ? 'right' : 'left',
                        }}
                      >
                        {formatTime(m.msgTime)}
                        {m.accountNick ? ` · ${m.accountNick}` : ''}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          )}

          {/* 临时媒体缓存画廊（图片与语音） */}
          <div style={{ marginTop: 20, borderTop: '1px solid #e2e8f0', paddingTop: 14 }}>
            <Space style={{ marginBottom: 10 }} wrap>
              <PictureOutlined style={{ color: '#1677ff' }} />
              <b>按需解密图片缓存（7 天自动过期）</b>
              <Button size="small" loading={mediaFetching} onClick={handleFetchMedia}>
                远程取媒体缓存
              </Button>
            </Space>

            {mediaInfo?.images && mediaInfo.images.length > 0 ? (
              <Image.PreviewGroup>
                <Space wrap size={8}>
                  {mediaInfo.images.map((im, idx) => (
                    <Image
                      key={im.id ?? im.name ?? im.fileName ?? idx}
                      src={buildWxMediaUrl(im.url)}
                      width={82}
                      height={82}
                      style={{ objectFit: 'cover', borderRadius: 6, border: '1px solid #e2e8f0' }}
                    />
                  ))}
                </Space>
              </Image.PreviewGroup>
            ) : (
              <Typography.Text type="secondary" style={{ fontSize: 12, display: 'block' }}>
                暂无缓存图片，点击「远程取媒体缓存」由受管电脑按需 XOR 解密上传。
              </Typography.Text>
            )}
          </div>
        </Spin>
      </Drawer>

      {/* 编辑客户管理字段弹窗 */}
      <ModalForm
        title={`编辑客户管理字段 — ${editing?.nickName || editing?.wxId || ''}`}
        open={editOpen}
        onOpenChange={setEditOpen}
        initialValues={editing || undefined}
        width={500}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          if (!editing) return false;
          await updateWxContact(editing.id, values);
          message.success('客户分级与管理字段已保存');
          setEditOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormSelect
          name="level"
          label="客户等级"
          options={WX_LEVELS.map((lv) => ({ label: lv, value: lv }))}
        />
        <ProFormText
          name="manageTags"
          label="管理标签（逗号分隔）"
          placeholder="如：华南区,高意向,大客户"
        />
        <ProFormTextArea
          name="manageRemark"
          label="管理备注"
          placeholder="记录商机进展与归属说明（不被自动同步覆盖）"
        />
      </ModalForm>

      {/* 手动录入客户弹窗 */}
      <ModalForm
        title="手动录入微信客户"
        open={createOpen}
        onOpenChange={setCreateOpen}
        width={500}
        modalProps={{ destroyOnClose: true }}
        onFinish={async (values) => {
          await createWxContact(values as any);
          message.success('客户档案已创建');
          setCreateOpen(false);
          actionRef.current?.reload();
          return true;
        }}
      >
        <ProFormText
          name="wxId"
          label="微信原始 ID"
          rules={[{ required: true, message: '请输入唯一 wxId' }]}
          placeholder="wxid_xxx 或早期自定义原始号"
        />
        <ProFormText name="nickName" label="客户昵称" />
        <ProFormSelect
          name="level"
          label="客户等级"
          options={WX_LEVELS.map((lv) => ({ label: lv, value: lv }))}
        />
        <ProFormText name="manageTags" label="管理标签（逗号分隔）" />
        <ProFormTextArea name="manageRemark" label="管理备注" />
      </ModalForm>

      {/* 批量更新客户等级/标签 */}
      <Modal
        title={`批量设置客户等级与标签（已选 ${selectedRowKeys.length} 位）`}
        open={batchOpen}
        onCancel={() => setBatchOpen(false)}
        onOk={handleBatchSave}
        confirmLoading={batchSaving}
        destroyOnClose
      >
        <Space direction="vertical" style={{ width: '100%', marginTop: 8 }} size={12}>
          <div>
            <div style={{ marginBottom: 4, fontSize: 12, color: '#64748b' }}>客户等级（不选则保持原值）</div>
            <Select
              allowClear
              style={{ width: '100%' }}
              placeholder="选择统一设置的等级"
              value={batchLevel}
              onChange={setBatchLevel}
              options={WX_LEVELS.map((lv) => ({ label: lv, value: lv }))}
            />
          </div>
          <div>
            <div style={{ marginBottom: 4, fontSize: 12, color: '#64748b' }}>管理标签（逗号分隔，留空则不覆盖）</div>
            <Input
              placeholder="如：Q4重点,高潜"
              value={batchTags}
              onChange={(e) => setBatchTags(e.target.value)}
            />
          </div>
        </Space>
      </Modal>
    </PageContainer>
  );
};

export default WxContactsPage;

import { DesktopOutlined } from '@ant-design/icons';
import { PageContainer, ProTable } from '@ant-design/pro-components';
import type { ActionType, ProColumns } from '@ant-design/pro-components';
import { useAccess } from '@umijs/max';
import { Button, Popconfirm, Tabs, Tag, message } from 'antd';
import React, { useMemo, useRef, useState } from 'react';
import { normalizePageData } from '@/services/api';
import {
  clearWxActivities,
  clearWxUiContacts,
  listWxActivities,
  listWxUiContacts,
} from '@/services/wechat';
import { formatTime } from '@/utils/format';

const WxActivitiesPage: React.FC = () => {
  const access = useAccess();
  const actRef = useRef<ActionType>();
  const uiRef = useRef<ActionType>();
  const [uiSnapshot, setUiSnapshot] = useState<API.WxUiContact[]>([]);

  // 同名跨设备撞单弱线索计算
  const overlapNames = useMemo(() => {
    const map = new Map<string, Set<string>>();
    uiSnapshot.forEach((c) => {
      const name = (c.displayName || '').trim();
      if (!name) return;
      const dev = c.deviceName || c.machineName || String(c.deviceId || '');
      if (!map.has(name)) map.set(name, new Set());
      map.get(name)!.add(dev);
    });
    return new Set(
      Array.from(map.entries())
        .filter(([, devs]) => devs.size > 1)
        .map(([k]) => k),
    );
  }, [uiSnapshot]);

  const activityColumns: ProColumns<API.WxActivity>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '搜索会话对象 / 电脑名 / 窗口标题' },
    },
    {
      title: '记录时间',
      dataIndex: 'createdAt',
      width: 170,
      search: false,
      render: (_, r) => formatTime(r.createdAt),
    },
    {
      title: '受管电脑',
      dataIndex: 'machineName',
      width: 180,
      search: false,
      render: (_, r) => (
        <span>
          <DesktopOutlined style={{ marginRight: 5, color: '#1677ff' }} />
          {r.deviceName || r.machineName || '-'}
        </span>
      ),
    },
    {
      title: '会话对象',
      dataIndex: 'chat',
      search: false,
      render: (_, r) => <b>{r.chat || '—'}</b>,
    },
    {
      title: '类别',
      dataIndex: 'category',
      width: 100,
      search: false,
      render: (_, r) => <Tag color="green">{r.category || '聊天'}</Tag>,
    },
    {
      title: '窗口标题',
      dataIndex: 'windowTitle',
      ellipsis: true,
      search: false,
    },
  ];

  const uiColumns: ProColumns<API.WxUiContact>[] = [
    {
      title: '关键词',
      dataIndex: 'keyword',
      hideInTable: true,
      fieldProps: { placeholder: '搜索显示名 / 电脑名' },
    },
    {
      title: '界面显示名（备注/昵称）',
      dataIndex: 'displayName',
      search: false,
      render: (_, r) => (
        <span>
          <b>{r.displayName || '—'}</b>
          {r.displayName && overlapNames.has(r.displayName.trim()) && (
            <Tag color="volcano" style={{ marginLeft: 8 }}>
              多设备重合线索
            </Tag>
          )}
        </span>
      ),
    },
    {
      title: '采集电脑',
      dataIndex: 'machineName',
      width: 185,
      search: false,
      render: (_, r) => (
        <span>
          <DesktopOutlined style={{ marginRight: 5, color: '#1677ff' }} />
          {r.deviceName || r.machineName || '-'}
        </span>
      ),
    },
    {
      title: '类别',
      dataIndex: 'category',
      width: 100,
      search: false,
      render: (_, r) => <Tag>{r.category || '会话'}</Tag>,
    },
    { title: '出现次数', dataIndex: 'sightings', width: 100, search: false },
    {
      title: '首次见到',
      dataIndex: 'firstSeenAt',
      width: 165,
      search: false,
      render: (_, r) => formatTime(r.firstSeenAt),
    },
    {
      title: '最近见到',
      dataIndex: 'lastSeenAt',
      width: 165,
      search: false,
      render: (_, r) => formatTime(r.lastSeenAt),
    },
  ];

  return (
    <PageContainer
      title="微信活动时间线与 UIA 被动名录"
      subTitle="受分组策略「微信活动审计」开关控制：仅被动读取微信窗口会话标题形成活动时间线与 UIA 名录对账线索"
    >
      <Tabs
        type="card"
        items={[
          {
            key: 'activities',
            label: '微信活动时间线',
            children: (
              <ProTable<API.WxActivity>
                actionRef={actRef}
                rowKey="id"
                search={{ labelWidth: 'auto' }}
                toolBarRender={() =>
                  access.canManageWxContact
                    ? [
                        <Popconfirm
                          key="clear"
                          title="确认清空全部微信活动时间线记录？"
                          onConfirm={async () => {
                            await clearWxActivities();
                            message.success('已清空活动时间线');
                            actRef.current?.reload();
                          }}
                        >
                          <Button danger>清空活动记录</Button>
                        </Popconfirm>,
                      ]
                    : []
                }
                request={async (params) => {
                  const { current, pageSize, ...rest } = params;
                  const res = await listWxActivities({
                    page: current || 1,
                    pageSize: pageSize || 20,
                    ...rest,
                  });
                  const { items, total } = normalizePageData<API.WxActivity>(res);
                  return { data: items, total, success: true };
                }}
                columns={activityColumns}
                pagination={{ defaultPageSize: 20, showSizeChanger: true }}
              />
            ),
          },
          {
            key: 'uicontacts',
            label: 'UIA 被动采集名录',
            children: (
              <ProTable<API.WxUiContact>
                actionRef={uiRef}
                rowKey="id"
                search={{ labelWidth: 'auto' }}
                toolBarRender={() =>
                  access.canManageWxContact
                    ? [
                        <Popconfirm
                          key="clear"
                          title="确认清空全部 UIA 名录？"
                          onConfirm={async () => {
                            await clearWxUiContacts();
                            message.success('已清空 UIA 名录');
                            uiRef.current?.reload();
                          }}
                        >
                          <Button danger>清空名录</Button>
                        </Popconfirm>,
                      ]
                    : []
                }
                request={async (params) => {
                  const { current, pageSize, ...rest } = params;
                  const res = await listWxUiContacts({
                    page: current || 1,
                    pageSize: pageSize || 20,
                    ...rest,
                  });
                  const { items, total } = normalizePageData<API.WxUiContact>(res);
                  setUiSnapshot(items);
                  return { data: items, total, success: true };
                }}
                columns={uiColumns}
                pagination={{ defaultPageSize: 20, showSizeChanger: true }}
              />
            ),
          },
        ]}
      />
    </PageContainer>
  );
};

export default WxActivitiesPage;

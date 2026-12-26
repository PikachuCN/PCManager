import { CameraOutlined, DesktopOutlined, ReloadOutlined } from '@ant-design/icons';
import { PageContainer } from '@ant-design/pro-components';
import { history } from '@umijs/max';
import {
  Button,
  Empty,
  Image,
  Pagination,
  Select,
  Space,
  Spin,
  Tag,
  Typography,
} from 'antd';
import React, { useCallback, useEffect, useState } from 'react';
import { normalizePageData } from '@/services/api';
import { buildAuditShotUrl, listAuditShots } from '@/services/audit';
import { listDevices } from '@/services/device';
import { formatBytes, formatTime } from '@/utils/format';

const TRIGGER_LABEL: Record<string, { text: string; color: string }> = {
  interval: { text: '定时截屏', color: 'blue' },
  timer: { text: '定时截屏', color: 'blue' },
  window: { text: '窗口触发', color: 'orange' },
  manual: { text: '手动抓拍', color: 'purple' },
};

const AuditShotsPage: React.FC = () => {
  const [shots, setShots] = useState<API.AuditShot[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(24);
  const [loading, setLoading] = useState(false);

  const [devices, setDevices] = useState<API.Device[]>([]);
  const [deviceId, setDeviceId] = useState<number | undefined>();
  const [triggerType, setTriggerType] = useState<string | undefined>();

  useEffect(() => {
    listDevices({ page: 1, pageSize: 200 })
      .then((res) => setDevices(normalizePageData<API.Device>(res).items))
      .catch(() => {});
  }, []);

  const loadShots = useCallback(async () => {
    setLoading(true);
    try {
      const res = await listAuditShots({
        page,
        pageSize,
        deviceId,
        triggerType,
      });
      const parsed = normalizePageData<API.AuditShot>(res);
      setShots(parsed.items);
      setTotal(parsed.total);
    } finally {
      setLoading(false);
    }
  }, [page, pageSize, deviceId, triggerType]);

  useEffect(() => {
    loadShots();
  }, [loadShots]);

  return (
    <PageContainer
      title="审计截屏时间轴画廊"
      subTitle="按时间倒序展示策略定时截屏与前台敏感窗口触发截屏，支持高清大图连续预览"
      extra={[
        <Button key="refresh" icon={<ReloadOutlined />} loading={loading} onClick={loadShots}>
          刷新画廊
        </Button>,
      ]}
    >
      <div
        style={{
          background: '#fff',
          border: '1px solid #e2e8f0',
          borderRadius: 10,
          padding: '12px 16px',
          marginBottom: 16,
          display: 'flex',
          flexWrap: 'wrap',
          justifyContent: 'space-between',
          alignItems: 'center',
          gap: 12,
        }}
      >
        <Space wrap>
          <Select
            allowClear
            showSearch
            optionFilterProp="label"
            placeholder="按受管电脑筛选"
            style={{ width: 240 }}
            value={deviceId}
            onChange={(v) => {
              setDeviceId(v);
              setPage(1);
            }}
            options={devices.map((d) => ({
              label: d.deviceName ? `${d.deviceName} (${d.machineName || d.hostname})` : d.machineName || d.hostname,
              value: d.id,
            }))}
          />
          <Select
            allowClear
            placeholder="触发方式"
            style={{ width: 140 }}
            value={triggerType}
            onChange={(v) => {
              setTriggerType(v);
              setPage(1);
            }}
            options={[
              { label: '定时截屏', value: 'timer' },
              { label: '窗口触发', value: 'window' },
              { label: '手动抓拍', value: 'manual' },
            ]}
          />
        </Space>

        <Typography.Text type="secondary">
          <CameraOutlined style={{ marginRight: 6 }} />共 <b>{total}</b> 张审计截屏
        </Typography.Text>
      </div>

      <Spin spinning={loading}>
        {shots.length === 0 ? (
          <div style={{ background: '#fff', borderRadius: 10, padding: '64px 0', border: '1px solid #e2e8f0' }}>
            <Empty description="当前筛选条件下暂无审计截屏记录（请为分组启用含截屏的审计策略）" />
          </div>
        ) : (
          <>
            <Image.PreviewGroup>
              <div
                style={{
                  display: 'grid',
                  gridTemplateColumns: 'repeat(auto-fill, minmax(250px, 1fr))',
                  gap: 16,
                }}
              >
                {shots.map((s) => {
                  const trg = TRIGGER_LABEL[s.trigger || ''] || {
                    text: s.trigger || '审计',
                    color: 'default',
                  };
                  return (
                    <div
                      key={s.id}
                      style={{
                        border: '1px solid #e2e8f0',
                        borderRadius: 10,
                        overflow: 'hidden',
                        background: '#ffffff',
                        boxShadow: '0 2px 8px rgba(15, 23, 42, 0.04)',
                      }}
                    >
                      <div
                        style={{
                          aspectRatio: '16 / 10',
                          background: '#0b1120',
                          display: 'flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          overflow: 'hidden',
                        }}
                      >
                        <Image
                          src={buildAuditShotUrl(s)}
                          width="100%"
                          height="100%"
                          style={{ objectFit: 'cover' }}
                        />
                      </div>
                      <div style={{ padding: '10px 12px' }}>
                        <div
                          style={{
                            display: 'flex',
                            alignItems: 'center',
                            justifyContent: 'space-between',
                            gap: 6,
                            marginBottom: 4,
                          }}
                        >
                          <a
                            style={{
                              fontWeight: 600,
                              fontSize: 13,
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                            onClick={() => history.push(`/devices/detail/${s.deviceId}`)}
                          >
                            <DesktopOutlined style={{ marginRight: 4 }} />
                            {s.deviceName || s.machineName || `设备 #${s.deviceId}`}
                          </a>
                          <Tag color={trg.color} style={{ marginInlineEnd: 0, flexShrink: 0 }}>
                            {trg.text}
                          </Tag>
                        </div>
                        {(s.processName || s.windowTitle) && (
                          <div
                            style={{
                              fontSize: 12,
                              color: '#475569',
                              overflow: 'hidden',
                              textOverflow: 'ellipsis',
                              whiteSpace: 'nowrap',
                            }}
                            title={`${s.processName || ''} ${s.windowTitle || ''}`}
                          >
                            {s.processName ? <b>[{s.processName}]</b> : null} {s.windowTitle}
                          </div>
                        )}
                        <div
                          style={{
                            marginTop: 6,
                            display: 'flex',
                            justifyContent: 'space-between',
                            fontSize: 11.5,
                            color: '#94a3b8',
                          }}
                        >
                          <span>{formatTime(s.createdAt)}</span>
                          <span className="pcm-mono">{formatBytes(s.fileSize)}</span>
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </Image.PreviewGroup>

            <div style={{ marginTop: 20, textAlign: 'right' }}>
              <Pagination
                current={page}
                pageSize={pageSize}
                total={total}
                showSizeChanger
                pageSizeOptions={[12, 24, 48, 96]}
                onChange={(p, ps) => {
                  setPage(p);
                  setPageSize(ps);
                }}
              />
            </div>
          </>
        )}
      </Spin>
    </PageContainer>
  );
};

export default AuditShotsPage;

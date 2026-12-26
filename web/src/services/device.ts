import { apiDelete, apiGet, apiPost, apiPut, buildAuthedUrl, buildWsUrl } from './api';

export function listDevices(params?: Record<string, any>) {
  return apiGet<API.PageData<API.Device>>('/api/v1/devices', params);
}

export function getDeviceWall(params?: Record<string, any>) {
  return apiGet<API.DeviceWallResponse>('/api/v1/devices/wall', params);
}

export function captureWallSnapshots(payload?: {
  deviceIds?: number[];
  groupId?: number;
  width?: number;
  quality?: number;
  force?: boolean;
}) {
  return apiPost<{
    requested: number;
    captured: number;
    failed: number;
    skipped: number;
  }>('/api/v1/devices/wall/capture', {
    width: 640,
    quality: 68,
    ...payload,
  });
}

export function captureDeviceSnapshot(id: number | string) {
  return apiPost(`/api/v1/devices/${id}/snapshot`);
}

export function buildDeviceSnapshotUrl(dev: API.Device, bustKey?: number | string): string {
  const base = `/api/v1/devices/${dev.id}/snapshot`;
  const ts = bustKey
    ? `${dev.snapshotUpdatedAt || ''}_${bustKey}`
    : dev.snapshotUpdatedAt || '';
  return buildAuthedUrl(base, { t: ts });
}

export function buildDesktopWsUrl(
  deviceId: number | string,
  opts: { mode?: 'observe' | 'control'; quality?: number; fps?: number; monitor?: number } = {},
): string {
  return buildWsUrl(`/api/v1/devices/${deviceId}/desktop/ws`, {
    mode: opts.mode || 'observe',
    quality: opts.quality,
    fps: opts.fps,
    monitor: opts.monitor,
  });
}

export async function getDeviceById(id: number | string): Promise<API.Device> {
  const raw = await apiGet<any>(`/api/v1/devices/${id}`);
  if (raw && raw.device) {
    return {
      ...raw.device,
      groupName: raw.groupName ?? raw.device.groupName,
      online: Boolean(raw.online),
      hasSnapshot: Boolean(raw.hasSnapshot),
      snapshotUpdatedAt: raw.snapshotUpdatedAt,
      wxAccounts: Array.isArray(raw.wxAccounts) ? raw.wxAccounts : [],
      wxAccountCount: Array.isArray(raw.wxAccounts)
        ? raw.wxAccounts.length
        : raw.device.wxAccountCount ?? 0,
    };
  }
  return raw as API.Device;
}

export function updateDevice(id: number | string, data: Partial<API.Device>) {
  return apiPut<API.Device>(`/api/v1/devices/${id}`, data);
}

export function deleteDevice(id: number | string, permanent = false) {
  return apiDelete(`/api/v1/devices/${id}`, { permanent: permanent ? 'true' : 'false' });
}

export function sendDeviceCommand(
  id: number | string,
  payload: { action: string; type?: string; payload?: any; wait?: boolean },
) {
  return apiPost<{ command: API.DeviceCommand; online: boolean; dispatched: boolean }>(
    `/api/v1/devices/${id}/command`,
    payload,
  );
}

export function listDeviceCommands(id: number | string, params?: Record<string, any>) {
  return apiGet<API.PageData<API.DeviceCommand>>(`/api/v1/devices/${id}/commands`, params);
}

export function diagnoseDeviceNetwork(id: number | string, data: API.NetDiagnoseRequest) {
  return apiPost<API.NetDiagnoseReport>(`/api/v1/devices/${id}/net-diagnose`, data, {
    timeout: 60000,
  });
}

export function sendBatchDeviceCommand(payload: {
  deviceIds?: number[];
  groupId?: number;
  action: string;
  payload?: any;
}) {
  return apiPost<{ total: number; dispatched: number }>('/api/v1/devices/batch-command', payload);
}

// ===== 设备分组 (/api/v1/device-groups) =====
export function listDeviceGroups() {
  return apiGet<API.DeviceGroup[]>('/api/v1/device-groups');
}

export function getDeviceGroupById(id: number) {
  return apiGet<API.DeviceGroup>(`/api/v1/device-groups/${id}`);
}

export function createDeviceGroup(data: Partial<API.DeviceGroup>) {
  return apiPost<API.DeviceGroup>('/api/v1/device-groups', data);
}

export function updateDeviceGroup(id: number, data: Partial<API.DeviceGroup>) {
  return apiPut<API.DeviceGroup>(`/api/v1/device-groups/${id}`, data);
}

export function deleteDeviceGroup(id: number) {
  return apiDelete(`/api/v1/device-groups/${id}`);
}

// ===== 新机注册口令 (/api/v1/enrollment-tokens) =====
export function listEnrollmentTokens() {
  return apiGet<API.EnrollmentToken[]>('/api/v1/enrollment-tokens');
}

export function createEnrollmentToken(data: Partial<API.EnrollmentToken>) {
  return apiPost<API.EnrollmentToken>('/api/v1/enrollment-tokens', data);
}

export function updateEnrollmentToken(id: number, data: Partial<API.EnrollmentToken>) {
  return apiPut<API.EnrollmentToken>(`/api/v1/enrollment-tokens/${id}`, data);
}

export function deleteEnrollmentToken(id: number) {
  return apiDelete(`/api/v1/enrollment-tokens/${id}`);
}

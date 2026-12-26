import { apiDelete, apiGet, apiPost, apiPut } from './api';

export function listOtaReleases(params?: Record<string, any>) {
  return apiGet<API.PageData<API.AgentRelease> | API.AgentRelease[]>('/api/v1/ota/releases', params);
}

export function syncOtaFromGithub(payload?: {
  repo?: string;
  channel?: string;
  token?: string;
}) {
  return apiPost<{ synced?: number; release?: API.AgentRelease; message?: string; status?: string }>(
    '/api/v1/ota/releases/sync-github',
    payload || {},
  );
}

export function uploadOtaRelease(data: {
  file: File;
  version: string;
  channel: string;
  arch: string;
  signature?: string;
  releaseNotes?: string;
}) {
  const fd = new FormData();
  fd.append('file', data.file);
  fd.append('version', data.version);
  fd.append('channel', data.channel);
  fd.append('arch', data.arch);
  if (data.signature) fd.append('signature', data.signature);
  if (data.releaseNotes) fd.append('releaseNotes', data.releaseNotes);
  return apiPost<API.AgentRelease>('/api/v1/ota/releases', fd);
}

export function activateOtaRelease(id: number) {
  return apiPost<API.AgentRelease>(`/api/v1/ota/releases/${id}/activate`);
}

export function deleteOtaRelease(id: number) {
  return apiDelete(`/api/v1/ota/releases/${id}`);
}

export function getOtaDashboard() {
  return apiGet<Record<string, any>>('/api/v1/ota/dashboard', undefined, { silent: true });
}

export function pushOtaUpgrade(payload: {
  releaseId: number;
  deviceIds?: number[];
  groupId?: number;
  channel?: string;
  force?: boolean;
}) {
  return apiPost<{
    targetCount: number;
    dispatchedNow: number;
    skippedCount?: number;
  }>('/api/v1/ota/push', payload);
}

export function listOtaTasks(params?: Record<string, any>) {
  return apiGet<API.PageData<API.OtaTask>>('/api/v1/ota/tasks', params);
}

export function getOtaAutomationConfig() {
  return apiGet<API.OtaAutomationConfig>('/api/v1/ota/automation-config', undefined, {
    silent: true,
  });
}

export function updateOtaAutomationConfig(data: Partial<API.OtaAutomationConfig>) {
  return apiPut<API.OtaAutomationConfig>('/api/v1/ota/automation-config', data);
}

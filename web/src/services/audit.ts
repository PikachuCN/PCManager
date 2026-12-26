import { apiDelete, apiGet, apiPost, apiPut, buildAuthedUrl } from './api';

export function listAuditPolicies() {
  return apiGet<API.AuditPolicy[]>('/api/v1/audit/policies');
}

export function createAuditPolicy(data: Partial<API.AuditPolicy>) {
  return apiPost<API.AuditPolicy>('/api/v1/audit/policies', data);
}

export function updateAuditPolicy(id: number, data: Partial<API.AuditPolicy>) {
  return apiPut<API.AuditPolicy>(`/api/v1/audit/policies/${id}`, data);
}

export function deleteAuditPolicy(id: number) {
  return apiDelete(`/api/v1/audit/policies/${id}`);
}

export function listAuditShots(params?: Record<string, any>) {
  return apiGet<API.PageData<API.AuditShot>>('/api/v1/audit/shots', params);
}

export function deleteAuditShot(id: number) {
  return apiDelete(`/api/v1/audit/shots/${id}`);
}

export function buildAuditShotUrl(shot: API.AuditShot): string {
  return buildAuthedUrl(`/api/v1/audit/shots/${shot.id}/image`);
}

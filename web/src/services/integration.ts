import { apiDelete, apiGet, apiPost, apiPut } from './api';

// ===== MCMS V5 固定资产对接 =====
export function getMcmsConfig() {
  return apiGet<API.McmsConfig>('/api/v1/integration/mcms/config');
}

export function updateMcmsConfig(data: Partial<API.McmsConfig>) {
  return apiPut<API.McmsConfig>('/api/v1/integration/mcms/config', data);
}

export function testMcmsConnection(data?: Partial<API.McmsConfig>) {
  return apiPost<{ connected: boolean; remoteTotal?: number; message?: string }>(
    '/api/v1/integration/mcms/test',
    data || {},
  );
}

export function triggerMcmsSync() {
  return apiPost<API.McmsSyncLog>('/api/v1/integration/mcms/sync');
}

export function listMcmsSyncLogs(params?: Record<string, any>) {
  return apiGet<API.PageData<API.McmsSyncLog>>('/api/v1/integration/mcms/logs', params);
}

// ===== PCManager OpenAPI 密钥 (/api/v1/integration/openapi) =====
export function listOpenApiPermissions() {
  return apiGet<API.OpenApiPermissionDef[]>('/api/v1/integration/openapi/permissions');
}

export function listOpenApiKeys() {
  return apiGet<API.OpenApiKey[]>('/api/v1/integration/openapi');
}

export function getOpenApiKeyById(id: number) {
  return apiGet<API.OpenApiKey>(`/api/v1/integration/openapi/${id}`);
}

export function createOpenApiKey(data: {
  name: string;
  permissions: string[];
  enabled?: boolean;
  expiresAt?: string;
  remark?: string;
}) {
  return apiPost<{ key?: API.OpenApiKey; accessKey: string; secretKey: string }>(
    '/api/v1/integration/openapi',
    data,
  );
}

export function updateOpenApiKey(
  id: number,
  data: {
    name?: string;
    permissions?: string[];
    enabled?: boolean;
    expiresAt?: string;
    remark?: string;
  },
) {
  return apiPut<API.OpenApiKey>(`/api/v1/integration/openapi/${id}`, data);
}

export function rotateOpenApiKeySecret(id: number) {
  return apiPost<{ accessKey: string; secretKey: string }>(
    `/api/v1/integration/openapi/${id}/refresh-secret`,
  );
}

export function deleteOpenApiKey(id: number) {
  return apiDelete(`/api/v1/integration/openapi/${id}`);
}

export function listOpenApiLogs(params?: Record<string, any>) {
  return apiGet<API.PageData<API.OpenApiLog>>('/api/v1/integration/openapi/logs', params);
}

export function getCrmIntegrationStatus() {
  return apiGet<{ configured: boolean; endpoint?: string }>(
    '/api/v1/integration/openapi/crm-status',
    undefined,
    { silent: true },
  );
}

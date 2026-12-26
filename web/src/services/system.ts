import { apiDelete, apiGet, apiPost, apiPut, downloadWithAuth } from './api';

export function getSystemVersion(silent = true) {
  return apiGet<API.VersionInfo>('/api/v1/system/version', undefined, { silent });
}

export function getServerInfo() {
  return apiGet<API.ServerInfo>('/api/v1/system/server-info', undefined, { silent: true });
}

// ===== 客户端品牌定制 (/api/v1/system/branding) =====
export function getSystemBranding() {
  return apiGet<API.SystemBranding>('/api/v1/system/branding');
}

export function updateSystemBranding(data: { agentBrandName: string }) {
  return apiPut<API.UpdateBrandingResult>('/api/v1/system/branding', data);
}

// ===== 用户管理 (/api/v1/users) =====
export function listUsers(params?: Record<string, any>) {
  return apiGet<API.PageData<API.CurrentUser> | API.CurrentUser[]>('/api/v1/users', params);
}

export function getUserById(id: number) {
  return apiGet<API.CurrentUser>(`/api/v1/users/${id}`);
}

export function createUser(data: Record<string, any>) {
  return apiPost<API.CurrentUser>('/api/v1/users', data);
}

export function updateUser(id: number, data: Record<string, any>) {
  return apiPut<API.CurrentUser>(`/api/v1/users/${id}`, data);
}

export function deleteUser(id: number) {
  return apiDelete(`/api/v1/users/${id}`);
}

export function resetUserPassword(id: number, newPassword: string) {
  return apiPost(`/api/v1/users/${id}/reset-password`, { newPassword });
}

// ===== 角色与权限 (/api/v1/roles, /api/v1/permissions) =====
export function listRoles() {
  return apiGet<API.SysRole[]>('/api/v1/roles');
}

export function getRoleById(id: number) {
  return apiGet<API.SysRole>(`/api/v1/roles/${id}`);
}

export function createRole(data: Partial<API.SysRole>) {
  return apiPost<API.SysRole>('/api/v1/roles', data);
}

export function updateRole(id: number, data: Partial<API.SysRole>) {
  return apiPut<API.SysRole>(`/api/v1/roles/${id}`, data);
}

export function deleteRole(id: number) {
  return apiDelete(`/api/v1/roles/${id}`);
}

export function listPermissions() {
  return apiGet<API.PermissionItem[]>('/api/v1/permissions');
}

// ===== 操作审计日志 (/api/v1/audit-logs) =====
export function listAuditLogs(params?: Record<string, any>) {
  return apiGet<API.PageData<API.AuditLog>>('/api/v1/audit-logs', params);
}

// ===== 数据库热备份 (/api/v1/backups) =====
export function listBackups() {
  return apiGet<API.BackupItem[]>('/api/v1/backups');
}

export function createBackup() {
  return apiPost<API.BackupItem>('/api/v1/backups');
}

export function deleteBackup(fileName: string) {
  return apiDelete(`/api/v1/backups/${encodeURIComponent(fileName)}`);
}

export function downloadBackup(fileName: string) {
  return downloadWithAuth(
    `/api/v1/backups/${encodeURIComponent(fileName)}/download`,
    fileName,
  );
}

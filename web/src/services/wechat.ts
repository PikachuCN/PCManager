import { apiDelete, apiGet, apiPost, apiPut, buildAuthedUrl } from './api';

export function getWxStats() {
  return apiGet<Record<string, any>>('/api/v1/wechat/stats');
}

// ===== 受管微信号 =====
export function listWxAccounts(params?: Record<string, any>) {
  return apiGet<API.PageData<API.WxAccount> | API.WxAccount[]>('/api/v1/wechat/accounts', params);
}

export function updateWxAccount(id: number, data: { remark?: string }) {
  return apiPut<API.WxAccount>(`/api/v1/wechat/accounts/${id}`, data);
}

export function deleteWxAccount(id: number) {
  return apiDelete(`/api/v1/wechat/accounts/${id}`);
}

export function batchDeleteWxAccounts(ids: number[]) {
  return apiPost('/api/v1/wechat/accounts/batch-delete', { ids });
}

export function syncWxAccountContacts(id: number) {
  return apiPost<{ dispatched?: boolean; queued?: boolean; machine?: string }>(
    `/api/v1/wechat/accounts/${id}/sync-contacts`,
  );
}

export function syncWxAccountChats(id: number) {
  return apiPost<{ dispatched?: boolean; queued?: boolean; machine?: string }>(
    `/api/v1/wechat/accounts/${id}/sync-chats`,
  );
}

// ===== 去重客户库 =====
export function listWxContacts(params?: Record<string, any>) {
  return apiGet<API.PageData<API.WxContact> | API.WxContact[]>('/api/v1/wechat/contacts', params);
}

export function getWxContactDetail(id: number) {
  return apiGet<API.WxContactDetail>(`/api/v1/wechat/contacts/${id}`);
}

export function createWxContact(data: {
  wxId: string;
  nickName?: string;
  level?: string;
  manageTags?: string;
  manageRemark?: string;
}) {
  return apiPost<API.WxContact>('/api/v1/wechat/contacts', data);
}

export function updateWxContact(
  id: number,
  data: { level?: string; manageTags?: string; manageRemark?: string },
) {
  return apiPut<API.WxContact>(`/api/v1/wechat/contacts/${id}`, data);
}

export function batchUpdateWxContacts(data: {
  ids: number[];
  level?: string;
  manageTags?: string;
}) {
  return apiPost('/api/v1/wechat/contacts/batch-update', data);
}

export function deleteWxContact(id: number) {
  return apiDelete(`/api/v1/wechat/contacts/${id}`);
}

// ===== 聊天记录与媒体 =====
export function listWxContactMessages(id: number, params?: Record<string, any>) {
  return apiGet<{
    contact?: API.WxContact;
    messages: API.WxMessage[];
    total?: number;
  }>(`/api/v1/wechat/contacts/${id}/messages`, params);
}

export function requestWxContactChatSync(id: number, includeMedia = false) {
  return apiPost(`/api/v1/wechat/contacts/${id}/request-chat`, { includeMedia });
}

export function getWxContactMedia(id: number) {
  return apiGet<API.WxMediaInfo>(`/api/v1/wechat/contacts/${id}/media`);
}

export function requestWxContactMediaFetch(id: number) {
  return apiPost(`/api/v1/wechat/contacts/${id}/fetch-media`);
}

export function generateWxChatSummary(payload: {
  contactId?: number;
  wxId?: string;
  accountWxId?: string;
  hours?: number;
  limit?: number;
}) {
  return apiPost<{
    summary: string;
    model?: string;
    configured?: boolean;
    message?: string;
    messageCount?: number;
  }>('/api/v1/wechat/chat-summary', payload);
}

export function buildWxMediaUrl(url: string): string {
  return buildAuthedUrl(url);
}

// ===== UIA 名录 / 活动时间线 / 托管密钥 =====
export function listWxUiContacts(params?: Record<string, any>) {
  return apiGet<API.PageData<API.WxUiContact> | API.WxUiContact[]>(
    '/api/v1/wechat/ui-contacts',
    params,
  );
}

export function clearWxUiContacts() {
  return apiPost('/api/v1/wechat/ui-contacts/clear');
}

export function listWxActivities(params?: Record<string, any>) {
  return apiGet<API.PageData<API.WxActivity> | API.WxActivity[]>(
    '/api/v1/wechat/activities',
    params,
  );
}

export function clearWxActivities() {
  return apiPost('/api/v1/wechat/activities/clear');
}

export function listWxDbKeys(params?: Record<string, any>) {
  return apiGet<API.PageData<API.WxDbKey> | API.WxDbKey[]>('/api/v1/wechat/db-keys', params);
}

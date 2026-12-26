import { history } from '@umijs/max';
import { message } from 'antd';

export const TOKEN_KEY = 'pcm_token';

export function getToken(): string {
  return localStorage.getItem(TOKEN_KEY) || '';
}

export function setToken(token: string) {
  localStorage.setItem(TOKEN_KEY, token);
}

export function clearToken() {
  localStorage.removeItem(TOKEN_KEY);
}

export interface RequestOptions extends Omit<RequestInit, 'body'> {
  params?: Record<string, any>;
  data?: any;
  body?: BodyInit | null;
  silent?: boolean;
  rawResponse?: boolean;
  timeout?: number;
}

function buildUrl(url: string, params?: Record<string, any>): string {
  if (!params) return url;
  const sp = new URLSearchParams();
  Object.entries(params).forEach(([k, v]) => {
    if (v === undefined || v === null || v === '') return;
    if (Array.isArray(v)) {
      v.forEach((item) => sp.append(k, String(item)));
    } else {
      sp.append(k, String(v));
    }
  });
  const qs = sp.toString();
  if (!qs) return url;
  return url.includes('?') ? `${url}&${qs}` : `${url}?${qs}`;
}

export async function apiRequest<T = any>(
  url: string,
  options: RequestOptions = {},
): Promise<T> {
  const { params, data, body, silent, rawResponse, timeout, headers: customHeaders, ...rest } =
    options;
  const fullUrl = buildUrl(url, params);

  const headers: Record<string, string> = {};
  const token = getToken();
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }

  let fetchBody: BodyInit | undefined = body ?? undefined;
  if (data !== undefined) {
    if (data instanceof FormData) {
      fetchBody = data;
    } else {
      headers['Content-Type'] = 'application/json';
      fetchBody = JSON.stringify(data);
    }
  }

  const mergedHeaders = {
    ...headers,
    ...(customHeaders as Record<string, string> | undefined),
  };

  const controller = timeout && timeout > 0 && !rest.signal ? new AbortController() : null;
  const timerId = controller ? window.setTimeout(() => controller.abort(), timeout) : undefined;

  let resp: Response;
  try {
    resp = await fetch(fullUrl, {
      ...rest,
      signal: rest.signal ?? controller?.signal,
      headers: mergedHeaders,
      body: fetchBody,
    });
  } catch (err: any) {
    if (controller && err?.name === 'AbortError') {
      const errMsg = '请求超时，请检查目标电脑网络状态后重试';
      if (!silent) message.error(errMsg);
      throw new Error(errMsg);
    }
    throw err;
  } finally {
    if (timerId !== undefined) window.clearTimeout(timerId);
  }

  if (resp.status === 401) {
    clearToken();
    if (window.location.pathname !== '/user/login' && window.location.pathname !== '/login') {
      history.push('/user/login');
    }
    const errMsg = '登录状态已过期，请重新登录';
    if (!silent) message.warning(errMsg);
    throw new Error(errMsg);
  }

  if (rawResponse) {
    if (!resp.ok) {
      throw new Error(`HTTP ${resp.status}`);
    }
    return resp as unknown as T;
  }

  let json: API.Response<T>;
  try {
    json = await resp.json();
  } catch {
    const errMsg = `服务响应异常 (HTTP ${resp.status})`;
    if (!silent) message.error(errMsg);
    throw new Error(errMsg);
  }

  if (!resp.ok || (typeof json.code === 'number' && json.code !== 0)) {
    const errMsg = json.message || `请求失败 (HTTP ${resp.status})`;
    if (!silent) message.error(errMsg);
    throw new Error(errMsg);
  }

  return json.data;
}

export function apiGet<T = any>(
  url: string,
  params?: Record<string, any>,
  options?: Omit<RequestOptions, 'params' | 'method'>,
) {
  return apiRequest<T>(url, { ...options, method: 'GET', params });
}

export function apiPost<T = any>(
  url: string,
  data?: any,
  options?: Omit<RequestOptions, 'data' | 'method'>,
) {
  return apiRequest<T>(url, { ...options, method: 'POST', data });
}

export function apiPut<T = any>(
  url: string,
  data?: any,
  options?: Omit<RequestOptions, 'data' | 'method'>,
) {
  return apiRequest<T>(url, { ...options, method: 'PUT', data });
}

export function apiDelete<T = any>(
  url: string,
  params?: Record<string, any>,
  options?: Omit<RequestOptions, 'params' | 'method'>,
) {
  return apiRequest<T>(url, { ...options, method: 'DELETE', params });
}

/** 兼容 { items, total } / { list, total } / 数组 三种列表响应格式 */
export function normalizePageData<T>(res: API.PageData<T> | T[] | null | undefined): {
  items: T[];
  total: number;
} {
  if (!res) return { items: [], total: 0 };
  if (Array.isArray(res)) return { items: res, total: res.length };
  const items = res.items ?? res.list ?? [];
  return {
    items,
    total: typeof res.total === 'number' ? res.total : items.length,
  };
}

export function buildWsUrl(
  path: string,
  query: Record<string, string | number | undefined> = {},
): string {
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const sp = new URLSearchParams();
  const token = getToken();
  if (token && !query.token) {
    sp.set('token', token);
  }
  Object.entries(query).forEach(([k, v]) => {
    if (v !== undefined && v !== null && v !== '') {
      sp.set(k, String(v));
    }
  });
  const qs = sp.toString();
  return `${proto}//${window.location.host}${path}${qs ? `?${qs}` : ''}`;
}

export function buildAuthedUrl(
  path: string,
  extraParams?: Record<string, string | number | undefined>,
): string {
  const sp = new URLSearchParams();
  const token = getToken();
  if (token) sp.set('token', token);
  if (extraParams) {
    Object.entries(extraParams).forEach(([k, v]) => {
      if (v !== undefined && v !== null && v !== '') {
        sp.set(k, String(v));
      }
    });
  }
  const qs = sp.toString();
  if (!qs) return path;
  return path.includes('?') ? `${path}&${qs}` : `${path}?${qs}`;
}

export async function downloadWithAuth(url: string, fallbackFilename: string) {
  const resp = await apiRequest<Response>(url, { method: 'GET', rawResponse: true });
  const blob = await resp.blob();
  const cd = resp.headers.get('content-disposition') || '';
  const match = cd.match(/filename\*?=(?:UTF-8'')?"?([^";]+)"?/i);
  const filename = match ? decodeURIComponent(match[1]) : fallbackFilename;
  const objUrl = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = objUrl;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(objUrl);
}

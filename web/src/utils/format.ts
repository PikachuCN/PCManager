import dayjs from 'dayjs';
import relativeTime from 'dayjs/plugin/relativeTime';
import 'dayjs/locale/zh-cn';
import { message } from 'antd';

dayjs.extend(relativeTime);
dayjs.locale('zh-cn');

export function formatBytes(bytes?: number | null, decimals = 1): string {
  if (bytes == null || Number.isNaN(bytes) || bytes < 0) return '-';
  if (bytes === 0) return '0 B';
  const k = 1024;
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB'];
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(k)), sizes.length - 1);
  return `${(bytes / Math.pow(k, i)).toFixed(i === 0 ? 0 : decimals)} ${sizes[i]}`;
}

export function formatGb(gb?: number | null): string {
  if (gb == null || Number.isNaN(gb) || gb <= 0) return '-';
  if (gb >= 1024) return `${(gb / 1024).toFixed(2)} TB`;
  return `${gb.toFixed(1)} GB`;
}

export function formatPercent(val?: number | null): string {
  if (val == null || Number.isNaN(val)) return '-';
  return `${Math.max(0, Math.min(100, Math.round(val)))}%`;
}

export function formatTime(val?: string | number | null, fmt = 'YYYY-MM-DD HH:mm:ss'): string {
  if (!val) return '-';
  const d = dayjs(val);
  return d.isValid() ? d.format(fmt) : String(val);
}

export function formatRelativeTime(val?: string | number | null): string {
  if (!val) return '-';
  const d = dayjs(val);
  return d.isValid() ? d.fromNow() : String(val);
}

export function formatUptime(seconds?: number | null): string {
  if (!seconds || seconds < 0) return '-';
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = Math.floor(seconds % 60);
  const parts: string[] = [];
  if (d > 0) parts.push(`${d}天`);
  if (h > 0) parts.push(`${h}小时`);
  if (m > 0) parts.push(`${m}分`);
  if (parts.length === 0) parts.push(`${s}秒`);
  return parts.join(' ');
}

export async function copyText(text: string, tip = '已复制到剪贴板') {
  try {
    await navigator.clipboard.writeText(text);
    message.success(tip);
  } catch {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    document.execCommand('copy');
    document.body.removeChild(ta);
    message.success(tip);
  }
}

export function metricColor(pct?: number | null): string {
  if (pct == null || Number.isNaN(pct)) return '#64748b';
  if (pct >= 85) return '#ef4444';
  if (pct >= 70) return '#f59e0b';
  return '#22c55e';
}

export const MCMS_STATUS_MAP: Record<string, { text: string; color: string }> = {
  in_stock: { text: '在库闲置', color: 'blue' },
  in_use: { text: '在用领用', color: 'green' },
  repairing: { text: '维修中', color: 'orange' },
  lost: { text: '已遗失', color: 'red' },
  retired: { text: '已报废', color: 'default' },
  scrapped: { text: '已报废', color: 'default' },
};

export const KMS_STATUS_MAP: Record<string, { text: string; color: string }> = {
  activated: { text: '已激活', color: 'green' },
  licensed: { text: '已激活', color: 'green' },
  grace: { text: '宽限期', color: 'orange' },
  unlicensed: { text: '未激活', color: 'red' },
  unknown: { text: '未知', color: 'default' },
};

export const WX_LEVEL_COLOR: Record<string, string> = {
  重要客户: 'red',
  普通客户: 'blue',
  潜在客户: 'gold',
  黑名单: 'volcano',
};

export const WX_LEVELS = ['重要客户', '普通客户', '潜在客户', '黑名单'];

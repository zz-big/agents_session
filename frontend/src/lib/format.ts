import { format, labels } from './i18n.ts';

const minute = 60_000, hour = 60 * minute, day = 24 * hour;
export function relativeTime(iso: string | null, now: number): string {
  if (!iso) return '';
  const at = Date.parse(iso);
  if (Number.isNaN(at)) throw new Error('time: invalid timestamp');
  const elapsed = Math.max(0, now - at);
  if (elapsed < minute) return labels.time.now;
  if (elapsed < hour) return format(labels.time.minutes, { n: Math.floor(elapsed / minute) });
  if (elapsed < day) return format(labels.time.hours, { n: Math.floor(elapsed / hour) });
  if (elapsed < 7 * day) return format(labels.time.days, { n: Math.floor(elapsed / day) });
  const date = new Date(at), current = new Date(now);
  return date.getFullYear() === current.getFullYear() ? `${date.getMonth() + 1}/${date.getDate()}` : `${date.getFullYear()}/${date.getMonth() + 1}/${date.getDate()}`;
}
export function fullTime(iso: string | null): string {
  if (!iso) return labels.unknown;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) throw new Error('time: invalid timestamp');
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}
export function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${(value / 1024 / 1024).toFixed(1)} MB`;
}
export function formatTokens(value: number): string {
  return value >= 1_000_000 ? `${(value / 1_000_000).toFixed(1)}M` : value >= 1000 ? `${(value / 1000).toFixed(1)}k` : String(value);
}
export function folderName(path: string): string {
  return path.split('/').filter(Boolean).at(-1) ?? path;
}

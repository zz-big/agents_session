import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };

const minute = 60_000, hour = 60 * minute, day = 24 * hour;
export function relativeTime(iso: string | null, now: number): string {
  if (!iso) return '';
  const at = Date.parse(iso);
  if (Number.isNaN(at)) throw new Error('time: invalid timestamp');
  const elapsed = Math.max(0, now - at);
  if (elapsed < minute) return labels.time.now;
  if (elapsed < hour) return labels.time.minutes.replace('{n}', String(Math.floor(elapsed / minute)));
  if (elapsed < day) return labels.time.hours.replace('{n}', String(Math.floor(elapsed / hour)));
  if (elapsed < 7 * day) return labels.time.days.replace('{n}', String(Math.floor(elapsed / day)));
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

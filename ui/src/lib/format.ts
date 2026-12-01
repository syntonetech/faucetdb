import { i18n } from '../i18n';

/** "3 minutes ago", "2 days ago", or a date for anything older than a month. */
export function timeAgo(iso?: string | null): string {
  const zh = i18n.language === 'zh-CN';
  if (!iso) return zh ? '从未' : 'Never';
  const then = new Date(iso).getTime();
  if (Number.isNaN(then)) return zh ? '从未' : 'Never';
  const s = Math.round((Date.now() - then) / 1000);
  if (s < 45) return zh ? '刚刚' : 'Just now';
  const m = Math.round(s / 60);
  if (m < 60) return zh ? `${m} 分钟前` : `${m} min ago`;
  const h = Math.round(m / 60);
  if (h < 24) return zh ? `${h} 小时前` : `${h} ${h === 1 ? 'hour' : 'hours'} ago`;
  const d = Math.round(h / 24);
  if (d < 30) return zh ? `${d} 天前` : `${d} ${d === 1 ? 'day' : 'days'} ago`;
  return formatDate(iso);
}

export function formatDate(iso?: string | null): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleDateString(i18n.language, { year: 'numeric', month: 'short', day: 'numeric' });
}

export function plural(n: number, one: string, many = one + 's'): string {
  return `${n} ${n === 1 ? one : many}`;
}

/** Origin the browser used to reach Faucet, for copy-paste snippets. */
export function serverOrigin(): string {
  return window.location.origin;
}

/** Quote a value for a POSIX shell single-quoted string. */
export function shellQuote(s: string): string {
  return `'${s.replace(/'/g, `'\\''`)}'`;
}

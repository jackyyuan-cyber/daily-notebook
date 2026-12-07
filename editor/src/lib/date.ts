const pad = (n: number) => String(n).padStart(2, "0");

/** A local calendar date as YYYY-MM-DD. */
export function toISODate(d: Date = new Date()): string {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function parseISODate(s: string): Date {
  const [y, m, d] = s.split("-").map(Number);
  return new Date(y!, (m ?? 1) - 1, d ?? 1);
}

export function today(): string {
  return toISODate();
}

export function addDays(iso: string, days: number): string {
  const d = parseISODate(iso);
  d.setDate(d.getDate() + days);
  return toISODate(d);
}

/** YYYY-MM of a date. */
export function monthOf(iso: string): string {
  return iso.slice(0, 7);
}

export function addMonths(month: string, delta: number): string {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y!, m! - 1 + delta, 1);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`;
}

export function daysInMonth(month: string): number {
  const [y, m] = month.split("-").map(Number);
  return new Date(y!, m!, 0).getDate();
}

const WEEKDAYS = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

export function weekday(iso: string): string {
  return WEEKDAYS[parseISODate(iso).getDay()]!;
}

/** 今天 / 昨天 / 明天 / 11月3日 / 2024年11月3日 */
export function friendlyDate(iso: string): string {
  const t = today();
  if (iso === t) return "今天";
  if (iso === addDays(t, -1)) return "昨天";
  if (iso === addDays(t, 1)) return "明天";
  const d = parseISODate(iso);
  const md = `${d.getMonth() + 1}月${d.getDate()}日`;
  return d.getFullYear() === new Date().getFullYear() ? md : `${d.getFullYear()}年${md}`;
}

export function longDate(iso: string): string {
  const d = parseISODate(iso);
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 ${weekday(iso)}`;
}

/** Relative time for list rows: 刚刚 / 5 分钟前 / 14:32 / 昨天 / 11月3日 */
export function relativeTime(ms: number): string {
  const diff = Date.now() - ms;
  if (diff < 60_000) return "刚刚";
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`;
  const d = new Date(ms);
  const iso = toISODate(d);
  if (iso === today()) return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
  return friendlyDate(iso);
}

export function monthLabel(month: string): string {
  const [y, m] = month.split("-").map(Number);
  return `${y}年${m}月`;
}

/** A day named in the query: 今天 / 昨天 / 前天 / 明天, 11-28, 11月28日, 2026-11-28. */
export function parseDay(q: string): string | null {
  const s = q.trim();
  const rel: Record<string, number> = { 今天: 0, 昨天: -1, 前天: -2, 明天: 1 };
  if (s in rel) return addDays(today(), rel[s]!);
  let m = /^(\d{4})[-/.年](\d{1,2})[-/.月](\d{1,2})日?$/.exec(s);
  const y = m ? Number(m[1]) : Number(today().slice(0, 4));
  if (!m) m = /^()(\d{1,2})[-/.月](\d{1,2})日?$/.exec(s);
  if (!m) return null;
  const d = new Date(y, Number(m[2]) - 1, Number(m[3]));
  if (d.getMonth() !== Number(m[2]) - 1) return null;
  return toISODate(d);
}

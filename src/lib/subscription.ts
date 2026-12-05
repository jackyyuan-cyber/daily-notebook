// Subscriptions: a fixed amount charged on a schedule. Each charge becomes an
// ordinary ledger record (transactions.sub_id), so the monthly view counts it.
import { addDays, daysInMonth, parseISODate } from "./date";

export type CycleUnit = "week" | "month" | "year";

export interface Cycle {
  unit: CycleUnit;
  /** Every how many units: 3 months is a quarter. */
  every: number;
}

/** The cycles the form offers. */
export const CYCLES: { label: string; unit: CycleUnit; every: number }[] = [
  { label: "每周", unit: "week", every: 1 },
  { label: "每月", unit: "month", every: 1 },
  { label: "每季度", unit: "month", every: 3 },
  { label: "每半年", unit: "month", every: 6 },
  { label: "每年", unit: "year", every: 1 },
];

export function cycleLabel(c: Cycle): string {
  const preset = CYCLES.find((p) => p.unit === c.unit && p.every === c.every);
  if (preset) return preset.label;
  return `每 ${c.every} ${c.unit === "week" ? "周" : c.unit === "month" ? "个月" : "年"}`;
}

/** "月" / "季" / "年": what one charge pays for, for "¥25/月". */
export function cycleShort(c: Cycle): string {
  if (c.unit === "week") return c.every === 1 ? "周" : `${c.every}周`;
  if (c.unit === "year") return c.every === 1 ? "年" : `${c.every}年`;
  return c.every === 1 ? "月" : c.every === 3 ? "季" : c.every === 6 ? "半年" : `${c.every}个月`;
}

const pad = (n: number) => String(n).padStart(2, "0");

/**
 * The k-th charge (k = 0 is the first). Monthly and yearly charges keep the
 * first one's day of month, falling back to the month's last day: a plan
 * started on Jan 31 charges Feb 28, then Mar 31.
 */
export function chargeDate(start: string, c: Cycle, k: number): string {
  if (c.unit === "week") return addDays(start, 7 * c.every * k);
  const months = (c.unit === "year" ? 12 : 1) * c.every * k;
  const d = parseISODate(start);
  const total = d.getMonth() + months;
  const y = d.getFullYear() + Math.floor(total / 12);
  const m = (total % 12) + 1;
  const day = Math.min(d.getDate(), daysInMonth(`${y}-${pad(m)}`));
  return `${y}-${pad(m)}-${pad(day)}`;
}

/** Charges from `from` through `to`, both included, oldest first. */
export function chargesBetween(start: string, c: Cycle, from: string, to: string): string[] {
  const out: string[] = [];
  for (let k = 0; k < 5000; k++) {
    const d = chargeDate(start, c, k);
    if (d > to) break;
    if (d >= from) out.push(d);
  }
  return out;
}

/** The first charge on or after `day`. */
export function nextCharge(start: string, c: Cycle, day: string): string {
  for (let k = 0; ; k++) {
    const d = chargeDate(start, c, k);
    if (d >= day || k > 5000) return d;
  }
}

/**
 * The next charge still to come: from today on, but after `last` (the latest
 * recorded one), so a charge already recorded today points to the one after.
 */
export function upcomingCharge(start: string, c: Cycle, today: string, last: string | null | undefined): string {
  return nextCharge(start, c, last && last >= today ? addDays(last, 1) : today);
}

/** What a subscription costs per month on average, in cents. */
export function monthlyCost(amount: number, c: Cycle): number {
  const perUnit = c.unit === "week" ? (amount * 52) / 12 : c.unit === "year" ? amount / 12 : amount;
  return Math.round(perUnit / c.every);
}

export function yearlyCost(amount: number, c: Cycle): number {
  const perUnit = c.unit === "week" ? amount * 52 : c.unit === "year" ? amount : amount * 12;
  return Math.round(perUnit / c.every);
}

export interface Schedule extends Cycle {
  start_date: string;
  /** Charges before this day are not recorded automatically. */
  track_from: string;
  /** Stopped on this day: no charges on or after it. */
  end_date: string | null;
}

/**
 * Charges that are due by `today` and not recorded yet. `last` is the latest
 * charge ever recorded for it, deleted ones included, so a charge the user
 * removed never comes back and a changed schedule never doubles up.
 */
export function dueCharges(s: Schedule, last: string | null, today: string): string[] {
  const from = [s.start_date, s.track_from].sort()[1]!;
  let to = today;
  if (s.end_date && s.end_date <= to) to = addDays(s.end_date, -1);
  return chargesBetween(s.start_date, s, from, to).filter((d) => !last || d > last);
}

/**
 * The id of the record for one charge. The same on every device, so two
 * devices recording the same charge before they sync make one row, not two.
 */
export const chargeId = (subId: string, date: string) => `${subId}-${date.replaceAll("-", "")}`;

/** "今天" / "明天" / "3 天后" / "12 天前". */
export function daysFrom(today: string, day: string): string {
  const n = Math.round((+parseISODate(day) - +parseISODate(today)) / 86400000);
  if (n === 0) return "今天";
  if (n === 1) return "明天";
  return n > 0 ? `${n} 天后` : `${-n} 天前`;
}

/** How long since the first charge: "3 年 2 个月", "5 个月", "12 天". */
export function since(start: string, today: string): string {
  const a = parseISODate(start);
  const b = parseISODate(today);
  let months = (b.getFullYear() - a.getFullYear()) * 12 + b.getMonth() - a.getMonth();
  if (b.getDate() < a.getDate()) months--;
  if (months < 1) return `${Math.max(0, Math.round((+b - +a) / 86400000))} 天`;
  const y = Math.floor(months / 12);
  const m = months % 12;
  return [y && `${y} 年`, m && `${m} 个月`].filter(Boolean).join(" ");
}

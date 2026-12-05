// Trip money math: currencies, AA shares and who owes whom. Pure functions,
// so the ledger rows (my share) and the trip page (everyone's) always agree.
//
// Amounts are integers in hundredths of their currency (cents for CNY, and
// likewise for JPY even though yen have no fraction), so parseMoney works
// for every currency. A trip's rate is CNY per one unit of its currency.

export const ME = "me";

export interface Member {
  id: string;
  name: string;
}

export type Split =
  /** Even shares among these members. */
  | { mode: "equal"; ids: string[] }
  /** Explicit shares in the expense's currency; they sum to its amount. */
  | { mode: "amount"; amounts: Record<string, number> };

export interface Currency {
  code: string;
  label: string;
  symbol: string;
  /** No fractional unit in everyday use (¥1500, not ¥1500.00). */
  whole?: boolean;
}

export const CURRENCIES: Currency[] = [
  { code: "JPY", label: "日元", symbol: "円", whole: true },
  { code: "USD", label: "美元", symbol: "$" },
  { code: "EUR", label: "欧元", symbol: "€" },
  { code: "HKD", label: "港币", symbol: "HK$" },
  { code: "MOP", label: "澳门元", symbol: "MOP$" },
  { code: "TWD", label: "新台币", symbol: "NT$", whole: true },
  { code: "KRW", label: "韩元", symbol: "₩", whole: true },
  { code: "THB", label: "泰铢", symbol: "฿" },
  { code: "SGD", label: "新加坡元", symbol: "S$" },
  { code: "MYR", label: "林吉特", symbol: "RM" },
  { code: "VND", label: "越南盾", symbol: "₫", whole: true },
  { code: "GBP", label: "英镑", symbol: "£" },
  { code: "AUD", label: "澳元", symbol: "A$" },
  { code: "CAD", label: "加元", symbol: "C$" },
  { code: "CHF", label: "瑞士法郎", symbol: "CHF " },
];

const CNY: Currency = { code: "", label: "人民币", symbol: "¥" };

/** "" (or null) is CNY. */
export function currency(code: string | null | undefined): Currency {
  if (!code) return CNY;
  return CURRENCIES.find((c) => c.code === code) ?? { code, label: code, symbol: code + " " };
}

/** "円1,500" / "$12.50" / "¥72.50": an amount in its own currency. */
export function formatCur(amount: number, code: string | null | undefined): string {
  const c = currency(code);
  const abs = Math.abs(amount) / 100;
  const whole = c.whole && amount % 100 === 0;
  const s = abs.toLocaleString("zh-CN", {
    minimumFractionDigits: whole ? 0 : 2,
    maximumFractionDigits: whole ? 0 : 2,
  });
  const n = (amount < 0 ? "-" : "") + (c.code === "JPY" ? s + " 円" : c.symbol + s);
  return n;
}

/** An amount in `code` as CNY cents at `rate`; CNY passes through. */
export function toCny(amount: number, code: string | null | undefined, rate: number): number {
  return code ? Math.round(amount * rate) : amount;
}

/**
 * Splits `total` into integer parts proportional to `weights`, summing to
 * exactly `total` (largest remainder; ties go to the earlier weight).
 */
export function allocate(total: number, weights: number[]): number[] {
  const sum = weights.reduce((a, b) => a + b, 0);
  if (!weights.length) return [];
  if (sum <= 0) return weights.map((_, i) => (i === 0 ? total : 0));
  const exact = weights.map((w) => (total * w) / sum);
  const parts = exact.map(Math.floor);
  let left = total - parts.reduce((a, b) => a + b, 0);
  const order = exact.map((x, i) => ({ i, r: x - Math.floor(x) })).sort((a, b) => b.r - a.r || a.i - b.i);
  for (let k = 0; left > 0; k = (k + 1) % order.length, left--) parts[order[k]!.i]!++;
  return parts;
}

/** Each member's share of `amount`, in the expense's currency. */
export function sharesOf(amount: number, split: Split): Map<string, number> {
  if (split.mode === "amount") {
    return new Map(Object.entries(split.amounts).filter(([, v]) => v > 0));
  }
  const ids = [...new Set(split.ids)];
  const parts = allocate(amount, ids.map(() => 1));
  return new Map(ids.map((id, i) => [id, parts[i]!]));
}

/** Each member's share in CNY cents; they sum to the expense's CNY total. */
export function cnySharesOf(amount: number, code: string | null | undefined, rate: number, split: Split) {
  const shares = sharesOf(amount, split);
  const ids = [...shares.keys()];
  const parts = allocate(
    toCny(amount, code, rate),
    ids.map((id) => shares.get(id)!),
  );
  return new Map(ids.map((id, i) => [id, parts[i]!]));
}

/** A custom split is complete when its parts add up to the amount. */
export function splitError(amount: number, split: Split): string | null {
  if (split.mode === "equal") return split.ids.length ? null : "至少选一个人分摊";
  const sum = Object.values(split.amounts).reduce((a, b) => a + b, 0);
  if (sum === 0) return "填写每个人分摊的金额";
  if (sum !== amount) return sum < amount ? "分摊合计少于总额" : "分摊合计超过总额";
  return null;
}

export function parseSplit(json: string | null | undefined, fallback: string[] = [ME]): Split {
  try {
    const v = JSON.parse(json ?? "") as Split;
    if (v?.mode === "equal" && Array.isArray(v.ids)) return v;
    if (v?.mode === "amount" && v.amounts && typeof v.amounts === "object") return v;
  } catch {
    /* fall through */
  }
  return { mode: "equal", ids: fallback };
}

export function parseMembers(json: string | null | undefined): Member[] {
  try {
    const v = JSON.parse(json ?? "[]") as Member[];
    return Array.isArray(v) ? v.filter((m) => m && typeof m.id === "string" && m.id !== ME) : [];
  } catch {
    return [];
  }
}

export interface SplitExpense {
  amount: number;
  cur: string | null;
  payer: string;
  split: Split;
}

export interface Settlement {
  from_id: string;
  to_id: string;
  /** CNY cents. */
  amount: number;
}

export interface Balance {
  id: string;
  /** What they paid for the group, CNY cents. */
  paid: number;
  /** Their share of everything, CNY cents. */
  owed: number;
  /** Positive: the group owes them; negative: they owe. Settlements included. */
  net: number;
}

export function balances(ids: string[], expenses: SplitExpense[], settlements: Settlement[], rate: number) {
  const m = new Map<string, Balance>(ids.map((id) => [id, { id, paid: 0, owed: 0, net: 0 }]));
  const at = (id: string) => {
    let b = m.get(id);
    if (!b) m.set(id, (b = { id, paid: 0, owed: 0, net: 0 }));
    return b;
  };
  for (const e of expenses) {
    at(e.payer).paid += toCny(e.amount, e.cur, rate);
    for (const [id, share] of cnySharesOf(e.amount, e.cur, rate, e.split)) at(id).owed += share;
  }
  for (const b of m.values()) b.net = b.paid - b.owed;
  for (const s of settlements) {
    at(s.from_id).net += s.amount;
    at(s.to_id).net -= s.amount;
  }
  return [...m.values()];
}

/**
 * The fewest-ish transfers that zero every balance: the largest debtor pays
 * the largest creditor until one side is even, repeated.
 */
export function settleUp(list: Balance[]): Settlement[] {
  const debt = list.filter((b) => b.net < 0).map((b) => ({ id: b.id, v: -b.net }));
  const cred = list.filter((b) => b.net > 0).map((b) => ({ id: b.id, v: b.net }));
  const out: Settlement[] = [];
  while (debt.length && cred.length) {
    debt.sort((a, b) => b.v - a.v);
    cred.sort((a, b) => b.v - a.v);
    const d = debt[0]!;
    const c = cred[0]!;
    const v = Math.min(d.v, c.v);
    out.push({ from_id: d.id, to_id: c.id, amount: v });
    d.v -= v;
    c.v -= v;
    if (!d.v) debt.shift();
    if (!c.v) cred.shift();
  }
  return out;
}

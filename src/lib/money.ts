/** Amounts are stored as integer cents to avoid floating point drift. */
export function formatMoney(cents: number, opts: { sign?: boolean } = {}): string {
  const abs = Math.abs(cents) / 100;
  const s = abs.toLocaleString("zh-CN", { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  if (!opts.sign) return (cents < 0 ? "-" : "") + s;
  return (cents < 0 ? "-" : "+") + s;
}

/** Parses user input such as "12.5" or "1,200" into cents; null when invalid. */
export function parseMoney(input: string): number | null {
  const cleaned = input.replace(/[,，\s¥￥]/g, "");
  if (!/^\d+(\.\d{0,2})?$/.test(cleaned)) return null;
  return Math.round(Number(cleaned) * 100);
}

/** "¥1,234.50", with the sign before the currency: "-¥72.50". */
export function yuan(cents: number): string {
  return (cents < 0 ? "-" : "") + "¥" + formatMoney(Math.abs(cents));
}

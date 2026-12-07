// Spreadsheets (.xlsx, .xls, .csv, .ods) read into a display snapshot that
// lives in the note: formatted cell text, capped per sheet, so it renders
// and searches without the original file. SheetJS loads only when needed.

export const SHEET_EXT = /\.(xlsx|xlsm|xls|csv|ods)$/i;
export const isSpreadsheet = (f: File) => SHEET_EXT.test(f.name);

export const MAX_ROWS = 1000;
export const MAX_COLS = 50;
const MAX_SHEETS = 20;

export interface SheetSnapshot {
  name: string;
  /** Formatted cell text as Excel shows it, row by row. */
  rows: string[][];
  totalRows: number;
  totalCols: number;
}

export interface WorkbookSnapshot {
  sheets: SheetSnapshot[];
}

/** "A", "B", … "Z", "AA" … */
export function columnName(i: number): string {
  let s = "";
  for (let n = i + 1; n > 0; n = Math.floor((n - 1) / 26)) s = String.fromCharCode(65 + ((n - 1) % 26)) + s;
  return s;
}

/** Wraps bare currency signs of a number format in quotes, outside quotes and brackets. */
export function quoteCurrency(fmt: string): string {
  let out = "";
  let quoted = false;
  let bracket = false;
  for (const ch of fmt) {
    if (ch === '"' && !bracket) quoted = !quoted;
    else if (ch === "[" && !quoted) bracket = true;
    else if (ch === "]" && !quoted) bracket = false;
    out += !quoted && !bracket && "¥￥€£₩".includes(ch) ? `"${ch}"` : ch;
  }
  return out;
}

export async function readWorkbook(file: File): Promise<WorkbookSnapshot> {
  const XLSX = await import("xlsx");
  const wb = XLSX.read(await file.arrayBuffer(), { type: "array", dense: true, cellNF: true });
  const sheets: SheetSnapshot[] = [];
  for (const name of wb.SheetNames.slice(0, MAX_SHEETS)) {
    const ws = wb.Sheets[name]!;
    // SheetJS leaves a cell unformatted when its number format has a bare
    // currency sign ("¥#,##0.00", common in Chinese Excel): quote the sign
    // and format it again so amounts show as Excel shows them.
    for (const row of (ws["!data"] ?? []) as (
      { t?: string; v?: unknown; z?: string | number; w?: string } | undefined
    )[][]) {
      for (const cell of row ?? []) {
        if (!cell || cell.w !== undefined || cell.t !== "n" || typeof cell.z !== "string") continue;
        try {
          cell.w = XLSX.SSF.format(quoteCurrency(cell.z), cell.v as number);
        } catch {
          // Leave it raw.
        }
      }
    }
    const all = XLSX.utils.sheet_to_json<unknown[]>(ws, { header: 1, raw: false, defval: "", blankrows: true });
    // Drop trailing empty rows and columns.
    let lastRow = all.length - 1;
    while (lastRow >= 0 && all[lastRow]!.every((c) => c === "")) lastRow--;
    const rowsAll = all.slice(0, lastRow + 1).map((r) => r.map((c) => String(c ?? "")));
    let cols = 0;
    for (const r of rowsAll) {
      for (let c = r.length - 1; c >= 0; c--) {
        if (r[c] !== "") {
          cols = Math.max(cols, c + 1);
          break;
        }
      }
    }
    sheets.push({
      name,
      rows: rowsAll
        .slice(0, MAX_ROWS)
        .map((r) => Array.from({ length: Math.min(cols, MAX_COLS) }, (_, i) => r[i] ?? "")),
      totalRows: rowsAll.length,
      totalCols: cols,
    });
  }
  return { sheets };
}

/** Cell text for search and the list preview: every visible cell, capped. */
export function workbookText(wb: WorkbookSnapshot, limit = 20000): string {
  const parts: string[] = [];
  let n = 0;
  for (const s of wb.sheets) {
    for (const r of s.rows) {
      const line = r.filter(Boolean).join(" ");
      if (!line) continue;
      parts.push(line);
      n += line.length;
      if (n > limit) return parts.join("\n");
    }
  }
  return parts.join("\n");
}

/** The first sheet as a Markdown table (for 复制为 Markdown). */
export function sheetMarkdown(wb: WorkbookSnapshot, title: string): string {
  const s = wb.sheets[0];
  if (!s || !s.rows.length) return `[表格：${title}]`;
  const esc = (c: string) => c.replace(/\|/g, "\\|").replace(/\n/g, " ");
  const rows = s.rows.slice(0, 100);
  const head = `| ${rows[0]!.map(esc).join(" | ")} |`;
  const sep = `| ${rows[0]!.map(() => "---").join(" | ")} |`;
  const body = rows.slice(1).map((r) => `| ${r.map(esc).join(" | ")} |`);
  return [head, sep, ...body].join("\n");
}

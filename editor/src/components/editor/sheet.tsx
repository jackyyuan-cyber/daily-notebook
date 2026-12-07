// Spreadsheet blocks: an Excel / CSV file shown as a read-only grid. The
// parsed snapshot lives in the note (so it renders, searches and syncs as
// text); the original file is kept as media to open in Excel or save again.
import { Node, type Editor } from "@tiptap/core";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useState } from "react";
import { Download, Eye, FileSpreadsheet, LoaderCircle, SquareArrowOutUpRight } from "lucide-react";
import { Media } from "../../mygo";
import { importFile, mediaAvailable } from "../../lib/media";
import {
  MAX_COLS,
  MAX_ROWS,
  columnName,
  isSpreadsheet,
  readWorkbook,
  sheetMarkdown,
  workbookText,
  type WorkbookSnapshot,
} from "../../lib/sheets";
import { toast } from "../Toast";

const fmtSize = (n: number) =>
  n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`;

const NUMERIC = /^[-+(]?[¥$€£]?[\d,]*\.?\d+%?\)?$/;

function findByKey(editor: Editor, key: string): number | null {
  let found: number | null = null;
  editor.state.doc.descendants((node, pos) => {
    if (found !== null) return false;
    if (node.type.name === "sheet" && node.attrs.uploadKey === key) found = pos;
    return true;
  });
  return found;
}

let seq = 0;

/** Parses spreadsheet files, inserts them, and keeps the originals. */
export async function insertSheets(editor: Editor, files: File[], pos?: number) {
  const sheets = files.filter(isSpreadsheet);
  let at = pos ?? editor.state.selection.to;
  for (const file of sheets) {
    let data: WorkbookSnapshot;
    try {
      data = await readWorkbook(file);
    } catch (e) {
      toast(`无法读取「${file.name}」：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
      continue;
    }
    if (editor.isDestroyed) return;
    const key = mediaAvailable() ? `sh${++seq}` : null;
    editor
      .chain()
      .insertContentAt(at, { type: "sheet", attrs: { name: file.name, size: file.size, data, uploadKey: key } })
      .run();
    at = editor.state.selection.to;
    if (!key) continue; // browser preview: the grid only
    void importFile(file, () => {}).then(
      (done) => {
        const p = findByKey(editor, key);
        if (p === null || editor.isDestroyed) return;
        editor.view.dispatch(
          editor.state.tr.setNodeMarkup(p, undefined, {
            ...editor.state.doc.nodeAt(p)!.attrs,
            uploadKey: null,
            media: done.id,
            file: done.file,
          }),
        );
      },
      (e: unknown) => {
        toast(`原文件未能保存：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
        const p = findByKey(editor, key);
        if (p !== null && !editor.isDestroyed) {
          editor.view.dispatch(
            editor.state.tr.setNodeMarkup(p, undefined, { ...editor.state.doc.nodeAt(p)!.attrs, uploadKey: null }),
          );
        }
      },
    );
  }
}

export function pickSheets(editor: Editor) {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = ".xlsx,.xlsm,.xls,.csv,.ods";
  input.multiple = true;
  input.onchange = () => void insertSheets(editor, [...(input.files ?? [])]);
  input.click();
}

export const SheetBlock = Node.create({
  name: "sheet",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      media: { default: null },
      file: { default: null },
      name: { default: "" },
      size: { default: 0 },
      data: { default: { sheets: [] } },
      active: { default: 0 },
      uploadKey: { default: null, rendered: false },
    };
  },

  parseHTML() {
    return [{ tag: "div[data-sheet]" }];
  },

  renderHTML({ node }) {
    return ["div", { "data-sheet": node.attrs.name as string }];
  },

  // Cell text counts as the note's text: search and previews find it.
  renderText: ({ node }) => workbookText(node.attrs.data as WorkbookSnapshot),

  renderMarkdown: (node) =>
    sheetMarkdown((node.attrs?.data as WorkbookSnapshot) ?? { sheets: [] }, (node.attrs?.name as string) ?? ""),

  addNodeView() {
    return ReactNodeViewRenderer(SheetView, {
      // Tabs and buttons act; the grid scrolls; neither selects the block.
      stopEvent: ({ event }) =>
        !!(event.target as HTMLElement | null)?.closest?.(".sheet-tabs, .sheet-actions, .sheet-scroll"),
    });
  },
});

function SheetView({ node, selected, updateAttributes }: ReactNodeViewProps) {
  const a = node.attrs as {
    file: string | null;
    name: string;
    size: number;
    data: WorkbookSnapshot;
    active: number;
    uploadKey: string | null;
  };
  const sheets = a.data?.sheets ?? [];
  const index = Math.min(a.active, Math.max(sheets.length - 1, 0));
  const sheet = sheets[index];
  const [busy, setBusy] = useState(false);

  const act = async (fn: () => Promise<unknown>) => {
    if (!a.file) return;
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  const fileReady = !!a.file && mediaAvailable();
  const noFile = a.uploadKey ? "正在保存原文件…" : mediaAvailable() ? "原文件不可用" : "浏览器预览不保存原文件";

  const cols = sheet ? Math.max(0, ...sheet.rows.map((r) => r.length)) : 0;
  const truncated = sheet && (sheet.totalRows > MAX_ROWS || sheet.totalCols > MAX_COLS);

  return (
    <NodeViewWrapper className={"sheet-block" + (selected ? " selected" : "")}>
      <div className="sheet-head" contentEditable={false}>
        <FileSpreadsheet size={14} className="sheet-icon" />
        <span className="sheet-name" title={a.name}>
          {a.name}
        </span>
        <span className="sheet-size">{fmtSize(a.size)}</span>
        <span style={{ flex: 1 }} />
        <span className="sheet-actions">
          {a.uploadKey && <LoaderCircle size={14} className="spin" style={{ color: "var(--text-3)" }} />}
          <button
            className="html-btn"
            disabled={!fileReady || busy}
            title={fileReady ? "快速查看" : noFile}
            onClick={() => act(() => Media.quickLook(a.file!, a.name))}
          >
            <Eye size={14} />
          </button>
          <button
            className="html-btn"
            disabled={!fileReady || busy}
            title={fileReady ? "用 Excel 打开副本" : noFile}
            onClick={() => act(() => Media.openCopy(a.file!, a.name))}
          >
            <SquareArrowOutUpRight size={14} />
          </button>
          <button
            className="html-btn"
            disabled={!fileReady || busy}
            title={fileReady ? "另存为…" : noFile}
            onClick={() =>
              act(async () => {
                const p = await Media.saveAs(a.file!, a.name);
                if (p) toast("已另存");
              })
            }
          >
            <Download size={14} />
          </button>
        </span>
      </div>
      {sheets.length > 1 && (
        <div className="sheet-tabs" contentEditable={false}>
          {sheets.map((s, i) => (
            <button key={i} className={i === index ? "on" : ""} onClick={() => updateAttributes({ active: i })}>
              {s.name}
            </button>
          ))}
        </div>
      )}
      <div className="sheet-scroll" contentEditable={false}>
        {sheet && sheet.rows.length ? (
          <table className="sheet-grid">
            <thead>
              <tr>
                <th className="corner" />
                {Array.from({ length: cols }, (_, c) => (
                  <th key={c}>{columnName(c)}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {sheet.rows.map((r, ri) => (
                <tr key={ri}>
                  <th>{ri + 1}</th>
                  {Array.from({ length: cols }, (_, c) => {
                    const v = r[c] ?? "";
                    return (
                      <td
                        key={c}
                        className={NUMERIC.test(v.trim()) ? "num" : undefined}
                        title={v.length > 40 ? v : undefined}
                      >
                        {v}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <div className="sheet-empty">空工作表</div>
        )}
      </div>
      {truncated && (
        <div className="sheet-foot" contentEditable={false}>
          前 {Math.min(sheet.totalRows, MAX_ROWS)} 行 × {Math.min(sheet.totalCols, MAX_COLS)} 列，共 {sheet.totalRows}{" "}
          行 × {sheet.totalCols} 列
        </div>
      )}
    </NodeViewWrapper>
  );
}

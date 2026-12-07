// Every file pasted or dropped into a note goes through here:
//   images → image blocks          videos → video blocks
//   .xlsx/.csv… → spreadsheets      .pdf → PDF viewer blocks
//   .html → HTML blocks             .txt → text of the note
//   .md → asks: text of the note, or an attachment card (mdChoice.tsx)
//   anything else → an attachment card (Quick Look, open, save as)
// Folders are expanded into their files (see lib/folders.ts); text files
// from inside a folder stay attachment cards.
import { Node, type Editor } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useEffect, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  Download,
  Eye,
  File as FileIcon,
  FileArchive,
  FileAudio,
  FileCode2,
  FileText,
  FileType2,
  LoaderCircle,
  Presentation,
  SquareArrowOutUpRight,
} from "lucide-react";
import { Media } from "../../mygo";
import { ensureFile, importFile, isVideo, mediaAvailable, mediaUrl } from "../../lib/media";
import { isImage } from "../../lib/images";
import { isSpreadsheet } from "../../lib/sheets";
import { isPdf, readPdf } from "../../lib/pdf";
import { expandEntries, folderEntries, FOLDER_LIMITS, type Dropped, type FsEntry } from "../../lib/folders";
import { insertImages } from "./image";
import { insertVideos } from "./video";
import { insertSheets } from "./sheet";
import { chooseMarkdown } from "./mdChoice";
import { parseMarkdown } from "./content";
import { toast } from "../Toast";

export const fmtSize = (n: number) =>
  n < 1024 ? `${n} B` : n < 1024 * 1024 ? `${(n / 1024).toFixed(0)} KB` : `${(n / 1024 / 1024).toFixed(1)} MB`;

const TEXT_LIMIT = 2 * 1024 * 1024;
const isHtml = (f: File) => /\.html?$/i.test(f.name) || f.type === "text/html";
const isMarkdown = (f: File) => /\.(md|markdown)$/i.test(f.name);
const isText = (f: File) => /\.txt$/i.test(f.name) || f.type === "text/plain";

// ---------- Routing ----------

/** Where the question about Markdown files goes when nothing was dropped: under the caret. */
function caretPoint(editor: Editor) {
  const c = editor.view.coordsAtPos(editor.state.selection.to);
  return { x: c.left, y: c.bottom + 4 };
}

/**
 * Inserts files of any kind (and folder headings) at pos (default: the
 * selection), in order. Markdown files ask first, at `point` (default: the
 * caret), whether to become text or attachments; dismissing inserts nothing.
 */
export async function insertFiles(editor: Editor, files: Dropped[], pos?: number, point?: { x: number; y: number }) {
  const md = files.filter((f) => f instanceof File && isMarkdown(f) && f.size <= TEXT_LIMIT).length;
  let attachMd = false;
  if (md) {
    const choice = await chooseMarkdown(point ?? caretPoint(editor), md);
    if (!choice || editor.isDestroyed) return;
    attachMd = choice === "attach";
  }
  let at = pos;
  let first = true;
  const next = () => {
    let p = at ?? editor.state.selection.to;
    // Later files go after the block the previous one ended in (pasted
    // Markdown may leave the caret inside a list or quote).
    if (!first && at === undefined) {
      const $p = editor.state.doc.resolve(p);
      if ($p.depth > 0) p = $p.after(1);
    }
    first = false;
    at = undefined;
    return p;
  };
  for (const f of files) {
    if (editor.isDestroyed) return;
    if ("heading" in f) {
      editor
        .chain()
        .insertContentAt(next(), { type: "heading", attrs: { level: 3 }, content: [{ type: "text", text: f.heading }] })
        .run();
      continue;
    }
    const file = f instanceof File ? f : f.fromFolder;
    try {
      await insertOne(editor, file, next, !(f instanceof File) || (attachMd && isMarkdown(file)));
    } catch (e) {
      // One bad file should not stop the rest.
      toast(`无法插入「${file.name}」：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
    }
  }
}

/** `asFile`: text files become attachment cards rather than note text. */
async function insertOne(editor: Editor, f: File, next: () => number, asFile = false) {
  if (isImage(f)) await insertImages(editor, [f], next());
  else if (isVideo(f)) await insertVideos(editor, [f], next());
  else if (isSpreadsheet(f)) await insertSheets(editor, [f], next());
  else if (asFile) await insertStored(editor, f, next());
  else if (isHtml(f) && f.size <= TEXT_LIMIT) {
    const code = await f.text();
    editor.chain().insertContentAt(next(), { type: "htmlBlock", attrs: { code } }).run();
  } else if ((isMarkdown(f) || isText(f)) && f.size <= TEXT_LIMIT) {
    const text = await f.text();
    if (isMarkdown(f)) editor.chain().insertContentAt(next(), parseMarkdown(editor, text)).run();
    else {
      const paragraphs = text.split(/\r?\n/).map((line) => ({
        type: "paragraph",
        content: line ? [{ type: "text", text: line }] : [],
      }));
      editor.chain().insertContentAt(next(), paragraphs).run();
    }
  } else await insertStored(editor, f, next());
}

let seq = 0;

function findByKey(editor: Editor, key: string): number | null {
  let found: number | null = null;
  editor.state.doc.descendants((node, pos) => {
    if (found !== null) return false;
    if (node.attrs.uploadKey === key) found = pos;
    return true;
  });
  return found;
}

/** Background tasks left per inserted file: the key clears at zero. */
const pending = new Map<string, number>();

/** Files kept as originals: PDFs (with a viewer) and attachments. */
async function insertStored(editor: Editor, file: File, pos: number) {
  const pdf = isPdf(file);
  const key = `f${++seq}`;
  const stored = mediaAvailable();
  // Browser preview: nothing is stored; show it for this session only.
  if (!stored) previews.set(key, URL.createObjectURL(file));
  pending.set(key, (pdf ? 1 : 0) + (stored ? 1 : 0));
  editor
    .chain()
    .insertContentAt(pos, {
      type: pdf ? "pdf" : "attachment",
      attrs: { name: file.name, size: file.size, mime: file.type, uploadKey: key },
    })
    .run();

  if (pdf) {
    // Text for search, read in the background.
    void readPdf(file).then(
      ({ pages, text }) => settle(editor, key, { pages, text }),
      () => settle(editor, key, { pages: 0 }),
    );
  }
  if (!stored) return;
  try {
    const done = await importFile(file, () => {});
    settle(editor, key, { media: done.id, file: done.file });
  } catch (e) {
    toast(`无法保存「${file.name}」：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
    pending.delete(key);
    const p = findByKey(editor, key);
    if (p !== null && !editor.isDestroyed) {
      editor.view.dispatch(editor.state.tr.delete(p, p + editor.state.doc.nodeAt(p)!.nodeSize));
    }
  }
}

/** Applies one finished task's attributes; the last one clears the key. */
function settle(editor: Editor, key: string, attrs: Record<string, unknown>) {
  const left = (pending.get(key) ?? 1) - 1;
  pending.set(key, left);
  const p = findByKey(editor, key);
  if (p === null || editor.isDestroyed) return;
  // In the browser preview the key also finds the session's blob URL: keep it.
  const clear = left <= 0 && mediaAvailable();
  if (left <= 0) pending.delete(key);
  editor.view.dispatch(
    editor.state.tr.setNodeMarkup(p, undefined, {
      ...editor.state.doc.nodeAt(p)!.attrs,
      ...attrs,
      uploadKey: clear ? null : key,
    }),
  );
}

/** Blob URLs of files shown in the browser preview (not stored). */
const previews = new Map<string, string>();

export function pickFiles(editor: Editor, accept = "") {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = accept;
  input.multiple = true;
  input.onchange = () => void insertFiles(editor, [...(input.files ?? [])]);
  input.click();
}

/** Expands dropped folders, then inserts everything; says what it left out. */
async function insertFolders(editor: Editor, entries: FsEntry[], pos?: number, point?: { x: number; y: number }) {
  let expanded;
  try {
    expanded = await expandEntries(entries);
  } catch (e) {
    toast(`无法读取文件夹：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
    return;
  }
  const { items, skipped, folders } = expanded;
  const names = folders.map((n) => `「${n}」`).join("");
  const count = items.filter((i) => !("heading" in i)).length;
  if (!count) {
    toast(`文件夹${names}里没有可插入的文件`);
    return;
  }
  if (skipped) {
    toast(
      `文件夹${names}只插入了 ${count} 个文件，另有 ${skipped} 个超出上限（${FOLDER_LIMITS.files} 个文件、${FOLDER_LIMITS.depth} 层）`,
    );
  } else if (count > 1) toast(`正在插入文件夹${names}里的 ${count} 个文件…`);
  await insertFiles(editor, items, pos, point);
}

/** The one paste / drop handler for files. */
export const FileInput = new Plugin({
  key: new PluginKey("fileInput"),
  props: {
    handlePaste(view, event) {
      const editor = (view.dom as HTMLElement & { editor?: Editor }).editor;
      if (!editor) return false;
      // Entries must be taken now: the clipboard data is emptied after the event.
      const entries = folderEntries(event.clipboardData);
      if (entries) {
        void insertFolders(editor, entries);
        return true;
      }
      const files = [...(event.clipboardData?.files ?? [])];
      if (!files.length) return false;
      void insertFiles(editor, files);
      return true;
    },
    handleDrop(view, event, _slice, moved) {
      if (moved) return false; // a block being re-ordered inside the note
      const entries = folderEntries(event.dataTransfer);
      const files = [...(event.dataTransfer?.files ?? [])];
      if (!entries && !files.length) return false;
      const editor = (view.dom as HTMLElement & { editor?: Editor }).editor;
      if (!editor) return false;
      const at = view.posAtCoords({ left: event.clientX, top: event.clientY });
      let pos = at?.pos;
      if (pos !== undefined) {
        const $pos = view.state.doc.resolve(pos);
        pos = $pos.depth > 0 ? $pos.after(1) : pos;
      }
      event.preventDefault();
      const point = { x: event.clientX, y: event.clientY };
      if (entries) void insertFolders(editor, entries, pos, point);
      else void insertFiles(editor, files, pos, point);
      return true;
    },
  },
});

// ---------- Shared pieces ----------

/** Quick Look / open a copy / save as, for a stored original. */
export function FileActions({ file, name, pending }: { file: string | null; name: string; pending: boolean }) {
  const [busy, setBusy] = useState(false);
  const ready = !!file && mediaAvailable();
  const why = pending ? "正在保存原文件…" : mediaAvailable() ? "原文件不可用" : "浏览器预览不保存原文件";
  const act = async (fn: () => Promise<unknown>) => {
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      toast(e instanceof Error ? e.message : String(e), { tone: "error" });
    } finally {
      setBusy(false);
    }
  };
  return (
    <span className="sheet-actions">
      {pending && <LoaderCircle size={14} className="spin" style={{ color: "var(--text-3)" }} />}
      <button
        className="html-btn"
        disabled={!ready || busy}
        title={ready ? "快速查看" : why}
        onClick={() => act(() => Media.quickLook(file!, name))}
      >
        <Eye size={14} />
      </button>
      <button
        className="html-btn"
        disabled={!ready || busy}
        title={ready ? "用默认应用打开副本" : why}
        onClick={() => act(() => Media.openCopy(file!, name))}
      >
        <SquareArrowOutUpRight size={14} />
      </button>
      <button
        className="html-btn"
        disabled={!ready || busy}
        title={ready ? "另存为…" : why}
        onClick={() =>
          act(async () => {
            if (await Media.saveAs(file!, name)) toast("已另存");
          })
        }
      >
        <Download size={14} />
      </button>
    </span>
  );
}

function iconFor(name: string) {
  const ext = name.split(".").pop()?.toLowerCase() ?? "";
  if (["zip", "rar", "7z", "gz", "tar", "tgz"].includes(ext)) return FileArchive;
  if (["mp3", "m4a", "wav", "flac", "aac", "ogg"].includes(ext)) return FileAudio;
  if (["ppt", "pptx", "key"].includes(ext)) return Presentation;
  if (["doc", "docx", "pages", "rtf", "odt"].includes(ext)) return FileType2;
  if (["js", "ts", "json", "py", "go", "java", "c", "cpp", "rs", "sh", "css", "xml", "yaml", "yml"].includes(ext))
    return FileCode2;
  if (["txt", "md", "log"].includes(ext)) return FileText;
  return FileIcon;
}

const storedAttrs = () => ({
  media: { default: null },
  file: { default: null },
  name: { default: "" },
  size: { default: 0 },
  mime: { default: "" },
  uploadKey: { default: null, rendered: false },
});

const stopInside = (selector: string) => ({
  stopEvent: ({ event }: { event: Event }) => !!(event.target as HTMLElement | null)?.closest?.(selector),
});

// ---------- PDF ----------

export const PdfBlock = Node.create({
  name: "pdf",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      ...storedAttrs(),
      /** page count; null until read */
      pages: { default: null },
      /** extracted text, for search (capped) */
      text: { default: "" },
      collapsed: { default: false },
    };
  },

  parseHTML() {
    return [{ tag: "div[data-pdf]" }];
  },

  renderHTML({ node }) {
    return ["div", { "data-pdf": node.attrs.name as string }];
  },

  renderText: ({ node }) => `${node.attrs.name as string}\n${node.attrs.text as string}`,

  renderMarkdown: (node) => `[PDF：${(node.attrs?.name as string) ?? ""}](media:${(node.attrs?.file as string) ?? ""})`,

  addNodeView() {
    return ReactNodeViewRenderer(PdfView, stopInside(".sheet-actions, .pdf-toggle, .pdf-frame"));
  },
});

function PdfView({ node, selected, updateAttributes }: ReactNodeViewProps) {
  const a = node.attrs as {
    file: string | null;
    name: string;
    size: number;
    pages: number | null;
    collapsed: boolean;
    uploadKey: string | null;
  };
  const [state, setState] = useState<"checking" | "ready" | "missing">("checking");
  useEffect(() => {
    if (!a.file) return setState("missing");
    let alive = true;
    ensureFile(a.file).then(
      (ok) => alive && setState(ok ? "ready" : "missing"),
      () => alive && setState("missing"),
    );
    return () => {
      alive = false;
    };
  }, [a.file]);
  const preview = a.uploadKey ? previews.get(a.uploadKey) : undefined;
  const src = a.file && state === "ready" ? mediaUrl(a.file) : preview;

  return (
    <NodeViewWrapper
      className={"sheet-block pdf-block" + (selected ? " selected" : "") + (a.collapsed ? " collapsed" : "")}
    >
      <div className="sheet-head" contentEditable={false}>
        <button
          className="html-btn pdf-toggle"
          title={a.collapsed ? "展开" : "收起"}
          onClick={() => updateAttributes({ collapsed: !a.collapsed })}
        >
          {a.collapsed ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
        </button>
        <FileText size={14} className="pdf-icon" />
        <span className="sheet-name" title={a.name}>
          {a.name}
        </span>
        <span className="sheet-size">
          {a.pages ? `${a.pages} 页 · ` : ""}
          {fmtSize(a.size)}
        </span>
        <span style={{ flex: 1 }} />
        <FileActions file={a.file} name={a.name} pending={!!a.uploadKey && !a.file} />
      </div>
      {!a.collapsed &&
        (src ? (
          <iframe className="pdf-frame" src={`${src}#view=FitH`} title={a.name} />
        ) : (
          <div className="sheet-empty" contentEditable={false}>
            {a.uploadKey && mediaAvailable()
              ? "正在保存…"
              : mediaAvailable()
                ? "文件未同步到这台设备"
                : "浏览器预览不保存原文件"}
          </div>
        ))}
    </NodeViewWrapper>
  );
}

// ---------- Any other file ----------

export const AttachmentBlock = Node.create({
  name: "attachment",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return storedAttrs();
  },

  parseHTML() {
    return [{ tag: "div[data-attachment-file]" }];
  },

  renderHTML({ node }) {
    return ["div", { "data-attachment-file": node.attrs.name as string }];
  },

  renderText: ({ node }) => node.attrs.name as string,

  renderMarkdown: (node) =>
    `[附件：${(node.attrs?.name as string) ?? ""}](media:${(node.attrs?.file as string) ?? ""})`,

  addNodeView() {
    return ReactNodeViewRenderer(AttachmentView, stopInside(".sheet-actions"));
  },
});

function AttachmentView({ node, selected }: ReactNodeViewProps) {
  const a = node.attrs as { file: string | null; name: string; size: number; uploadKey: string | null };
  const Icon = iconFor(a.name);
  const ext = a.name.includes(".") ? a.name.split(".").pop()!.toUpperCase() : "文件";
  return (
    <NodeViewWrapper className={"attachment-card" + (selected ? " selected" : "")}>
      <span className="attachment-icon">
        <Icon size={16} />
      </span>
      <span className="attachment-text">
        <span className="sheet-name" title={a.name}>
          {a.name}
        </span>
        <span className="sheet-size">
          {ext} · {fmtSize(a.size)}
        </span>
      </span>
      <FileActions file={a.file} name={a.name} pending={!!a.uploadKey && !a.file} />
    </NodeViewWrapper>
  );
}

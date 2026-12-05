// A note as a static web page for the share server: the document's JSON
// walked into plain HTML (no editor, no scripts of its own), plus the files
// it needs. Images become files, stored files (videos, PDFs, spreadsheets,
// attachments) are sent from the media folder, and HTML blocks become
// sandboxed pages of their own. Everything is escaped here: the page's CSP
// runs no inline script, but nothing should rely on that alone.
import type { JSONContent } from "@tiptap/core";
import { common, createLowlight } from "lowlight";
import { frameDoc } from "../components/editor/html";
import { columnName, MAX_COLS, MAX_ROWS, type WorkbookSnapshot } from "../lib/sheets";
import { longDate } from "../lib/date";
import { SHARE_CSS } from "./style";

export interface ShareFile {
  name: string;
  /** A file in the media folder, sent from disk. */
  media?: string;
  /** Bytes of a file made here (images, HTML blocks). */
  data?: Uint8Array;
}

export interface ShareNote {
  title: string;
  kind: "note" | "journal";
  journal_date: string | null;
  content: string;
  updated_at: number;
}

export interface ShareDeps {
  attachment(id: string): Promise<{ mime: string; data: Uint8Array } | undefined>;
}

export interface RenderedShare {
  html: string;
  files: ShareFile[];
  /** Things that could not be included, to tell the user. */
  warnings: string[];
}

const lowlight = createLowlight(common);

export const esc = (s: unknown) =>
  String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);

/** Only web and mail links leave the page; anything else (javascript:, file:) is dropped. */
export function safeHref(href: unknown): string | null {
  const s = String(href ?? "").trim();
  if (!s) return null;
  try {
    const u = new URL(s);
    return /^(https?|mailto):$/.test(u.protocol) ? u.href : null;
  } catch {
    return null;
  }
}

const safeHttps = (href: unknown) => {
  const h = safeHref(href);
  return h && /^https?:/.test(h) ? h : null;
};

const MIME_EXT: Record<string, string> = {
  "image/png": "png",
  "image/jpeg": "jpg",
  "image/gif": "gif",
  "image/webp": "webp",
  "image/svg+xml": "svg",
  "image/avif": "avif",
  "image/heic": "heic",
};

const NUMERIC = /^[-+(]?[¥$€£]?[\d,]*\.?\d+%?\)?$/;
const NAME_OK = /^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/;

function fmtSize(n: number): string {
  if (!n) return "";
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

function embedSrc(embed: unknown, id: unknown): string | null {
  const v = String(id ?? "");
  if (!v) return null;
  if (embed === "youtube") return `https://www.youtube-nocookie.com/embed/${encodeURIComponent(v)}`;
  if (embed === "bilibili") {
    const q = /^av/i.test(v) ? `aid=${encodeURIComponent(v.slice(2))}` : `bvid=${encodeURIComponent(v)}`;
    return `https://player.bilibili.com/player.html?${q}&autoplay=0&high_quality=1&danmaku=0`;
  }
  return null;
}

type Hast = { type: string; value?: string; tagName?: string; properties?: { className?: string[] }; children?: Hast[] };

function hastHtml(n: Hast): string {
  if (n.type === "text") return esc(n.value);
  const inner = (n.children ?? []).map(hastHtml).join("");
  if (n.type === "element") {
    const cls = n.properties?.className?.join(" ");
    return `<span${cls ? ` class="${esc(cls)}"` : ""}>${inner}</span>`;
  }
  return inner;
}

function highlight(code: string, language: string | null): string {
  try {
    const tree = language && lowlight.registered(language) ? lowlight.highlight(language, code) : lowlight.highlightAuto(code);
    return hastHtml(tree as unknown as Hast);
  } catch {
    return esc(code);
  }
}

async function sha(text: string): Promise<string> {
  const buf = await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text));
  return Array.from(new Uint8Array(buf).slice(0, 8), (b) => b.toString(16).padStart(2, "0")).join("");
}

class Renderer {
  files = new Map<string, ShareFile>();
  warnings: string[] = [];
  constructor(private deps: ShareDeps) {}

  private addMedia(file: unknown): string | null {
    const f = String(file ?? "");
    if (!NAME_OK.test(f)) return null;
    this.files.set(f, { name: f, media: f });
    return `f/${f}`;
  }

  marks(text: string, marks: JSONContent["marks"]): string {
    let out = esc(text).replace(/\n/g, "<br>");
    for (const m of marks ?? []) {
      switch (m.type) {
        case "bold":
          out = `<strong>${out}</strong>`;
          break;
        case "italic":
          out = `<em>${out}</em>`;
          break;
        case "strike":
          out = `<s>${out}</s>`;
          break;
        case "underline":
          out = `<u>${out}</u>`;
          break;
        case "code":
          out = `<code>${out}</code>`;
          break;
        case "highlight":
          out = `<mark>${out}</mark>`;
          break;
        case "link": {
          const href = safeHref(m.attrs?.href);
          if (href) out = `<a href="${esc(href)}" target="_blank" rel="noopener noreferrer">${out}</a>`;
          break;
        }
      }
    }
    return out;
  }

  async children(n: JSONContent): Promise<string> {
    let out = "";
    for (const c of n.content ?? []) out += await this.node(c);
    return out;
  }

  async node(n: JSONContent): Promise<string> {
    const a = (n.attrs ?? {}) as Record<string, unknown>;
    switch (n.type) {
      case "doc":
        return this.children(n);
      case "text":
        return this.marks(n.text ?? "", n.marks);
      case "paragraph": {
        const inner = await this.children(n);
        return `<p>${inner || "<br>"}</p>`;
      }
      case "heading": {
        const l = Math.min(3, Math.max(1, Number(a.level) || 1)) + 1; // the page title is the h1
        return `<h${l}>${await this.children(n)}</h${l}>`;
      }
      case "hardBreak":
        return "<br>";
      case "horizontalRule":
        return "<hr>";
      case "blockquote":
        return `<blockquote>${await this.children(n)}</blockquote>`;
      case "bulletList":
        return `<ul>${await this.children(n)}</ul>`;
      case "orderedList": {
        const start = Number(a.start) || 1;
        return `<ol${start !== 1 ? ` start="${start}"` : ""}>${await this.children(n)}</ol>`;
      }
      case "listItem":
        return `<li>${await this.children(n)}</li>`;
      case "taskList":
        return `<ul class="tasks">${await this.children(n)}</ul>`;
      case "taskItem": {
        const done = !!a.checked;
        return `<li class="task${done ? " done" : ""}"><span class="box" aria-label="${done ? "已完成" : "未完成"}">${done ? "✓" : ""}</span><div>${await this.children(n)}</div></li>`;
      }
      case "codeBlock": {
        const code = (n.content ?? []).map((c) => c.text ?? "").join("");
        const lang = typeof a.language === "string" ? a.language : null;
        return `<pre${lang ? ` data-lang="${esc(lang)}"` : ""}><code>${highlight(code, lang)}</code></pre>`;
      }
      case "table":
        return `<div class="table"><table>${await this.children(n)}</table></div>`;
      case "tableRow":
        return `<tr>${await this.children(n)}</tr>`;
      case "tableHeader":
      case "tableCell": {
        const tag = n.type === "tableHeader" ? "th" : "td";
        const span = `${Number(a.colspan) > 1 ? ` colspan="${Number(a.colspan)}"` : ""}${Number(a.rowspan) > 1 ? ` rowspan="${Number(a.rowspan)}"` : ""}`;
        return `<${tag}${span}>${await this.children(n)}</${tag}>`;
      }
      case "image":
        return this.image(a);
      case "video":
        return this.video(a);
      case "htmlBlock":
        return this.htmlBlock(String(a.code ?? ""));
      case "sheet":
        return this.sheet(a);
      case "pdf":
        return this.pdf(a);
      case "attachment":
        return this.attachment(a);
      case "linkCard":
        return this.linkCard(a);
      default:
        // Unknown nodes keep their text.
        return this.children(n);
    }
  }

  /** Adds a stored image to the page's files and returns its address there. */
  async attachmentFile(id: string): Promise<string | null> {
    const att = await this.deps.attachment(id);
    if (!att || !att.data.byteLength || !/^[A-Za-z0-9_-]+$/.test(id)) {
      this.warnings.push("有一张图片不在这台设备上，没有包含");
      return null;
    }
    const name = `${id}.${MIME_EXT[att.mime] ?? "bin"}`;
    this.files.set(name, { name, data: att.data });
    return `f/${name}`;
  }

  async image(a: Record<string, unknown>): Promise<string> {
    let src: string | null = null;
    if (a.attachment) {
      src = await this.attachmentFile(String(a.attachment));
    } else {
      src = safeHttps(a.src);
    }
    if (!src) return "";
    const w = Number(a.width) || 0;
    const h = Number(a.height) || 0;
    const pct = Number(a.widthPct) || 0;
    const style = pct ? ` style="width:${Math.min(100, pct)}%"` : "";
    const size = w && h ? ` width="${w}" height="${h}"` : "";
    const img = `<img src="${esc(src)}" alt="${esc(a.alt)}"${size}${style} loading="lazy">`;
    return `<figure class="image">${src.startsWith("f/") ? `<a href="${esc(src)}" target="_blank">${img}</a>` : img}</figure>`;
  }

  video(a: Record<string, unknown>): string {
    const pct = Number(a.widthPct) || 0;
    const style = pct ? ` style="width:${Math.min(100, pct)}%"` : "";
    const embed = embedSrc(a.embed, a.embedId);
    if (embed) {
      return `<div class="video embed"${style}><iframe src="${esc(embed)}" allow="fullscreen; picture-in-picture" allowfullscreen referrerpolicy="no-referrer" loading="lazy" title="${esc(a.name || "视频")}"></iframe></div>`;
    }
    const src = a.file ? this.addMedia(a.file) : safeHttps(a.src);
    if (!src) return "";
    return `<div class="video"${style}><video src="${esc(src)}" controls preload="metadata" playsinline></video></div>`;
  }

  async htmlBlock(code: string): Promise<string> {
    if (!code.trim()) return "";
    const name = `h-${await sha(code)}.html`;
    // The reporter in frameDoc posts the height; /_/share.js applies it.
    const doc = frameDoc(code, name);
    this.files.set(name, { name, data: new TextEncoder().encode(doc) });
    return `<div class="html-block"><iframe data-dn-html src="f/${name}" sandbox="allow-scripts allow-popups allow-forms allow-modals" loading="lazy" title="HTML"></iframe></div>`;
  }

  fileHead(icon: string, name: string, meta: string, href: string | null): string {
    const dl = href ? `<a class="dl" href="${esc(href)}" download="${esc(name)}">下载</a>` : "";
    return `<div class="file-head"><span class="file-icon">${icon}</span><span class="file-name">${esc(name)}</span><span class="file-meta">${esc(meta)}</span>${dl}</div>`;
  }

  sheet(a: Record<string, unknown>): string {
    const wb = (a.data as WorkbookSnapshot | undefined) ?? { sheets: [] };
    const sheets = wb.sheets ?? [];
    const href = a.file ? this.addMedia(a.file) : null;
    const active = Math.min(Number(a.active) || 0, Math.max(sheets.length - 1, 0));
    let out = `<div class="sheet-block">${this.fileHead("▦", String(a.name ?? ""), fmtSize(Number(a.size)), href)}`;
    if (sheets.length > 1) {
      out += `<div class="sheet-tabs">${sheets
        .map((s, i) => `<button type="button" data-i="${i}"${i === active ? ' class="on"' : ""}>${esc(s.name)}</button>`)
        .join("")}</div>`;
    }
    sheets.forEach((s, i) => {
      const cols = Math.max(0, ...s.rows.map((r) => r.length));
      let t = `<div class="sheet-pane" data-i="${i}"${i === active ? "" : " hidden"}><div class="sheet-scroll"><table class="grid"><thead><tr><th></th>`;
      for (let c = 0; c < cols; c++) t += `<th>${columnName(c)}</th>`;
      t += `</tr></thead><tbody>`;
      s.rows.forEach((r, ri) => {
        t += `<tr><th>${ri + 1}</th>`;
        for (let c = 0; c < cols; c++) {
          const v = r[c] ?? "";
          t += `<td${NUMERIC.test(v.trim()) ? ' class="num"' : ""}>${esc(v)}</td>`;
        }
        t += `</tr>`;
      });
      t += `</tbody></table></div>`;
      if (s.totalRows > MAX_ROWS || s.totalCols > MAX_COLS) {
        t += `<div class="sheet-foot">只显示前 ${Math.min(s.totalRows, MAX_ROWS)} 行 × ${Math.min(s.totalCols, MAX_COLS)} 列（共 ${s.totalRows} 行 × ${s.totalCols} 列）${href ? "，完整内容请下载原文件" : ""}</div>`;
      }
      out += t + `</div>`;
    });
    if (!sheets.length) out += `<div class="sheet-foot">这个表格是空的</div>`;
    return out + `</div>`;
  }

  pdf(a: Record<string, unknown>): string {
    const href = a.file ? this.addMedia(a.file) : null;
    const meta = [a.pages ? `${Number(a.pages)} 页` : "", fmtSize(Number(a.size))].filter(Boolean).join(" · ");
    const name = String(a.name ?? "PDF");
    let out = `<div class="pdf-block">${this.fileHead("▤", name, meta, href)}`;
    if (href) out += `<iframe class="pdf-frame" src="${esc(href)}#view=FitH" title="${esc(name)}" loading="lazy"></iframe>`;
    return out + `</div>`;
  }

  attachment(a: Record<string, unknown>): string {
    const href = a.file ? this.addMedia(a.file) : null;
    return `<div class="attachment">${this.fileHead("▢", String(a.name ?? "附件"), fmtSize(Number(a.size)), href)}</div>`;
  }

  async linkCard(a: Record<string, unknown>): Promise<string> {
    const href = safeHref(a.href);
    if (!href) return "";
    const title = String(a.title || a.site || href);
    if (a.view === "embed" && /^https?:/.test(href)) {
      const h = Math.min(Math.max(Number(a.height) || 480, 120), 2000);
      return `<div class="link-embed"><a class="link-embed-head" href="${esc(href)}" target="_blank" rel="noopener noreferrer">${esc(title)}<span>${esc(a.site)}</span></a><iframe src="${esc(href)}" style="height:${h}px" sandbox="allow-scripts allow-same-origin allow-popups allow-forms allow-presentation" allow="fullscreen" referrerpolicy="no-referrer" loading="lazy" title="${esc(title)}"></iframe></div>`;
    }
    const image = a.imageAttachment ? await this.attachmentFile(String(a.imageAttachment)) : safeHttps(a.image);
    return `<a class="link-card" href="${esc(href)}" target="_blank" rel="noopener noreferrer"><span class="link-text"><span class="link-title">${esc(title)}</span>${a.description ? `<span class="link-desc">${esc(a.description)}</span>` : ""}<span class="link-url">${esc(href)}</span></span>${image ? `<img src="${esc(image)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ""}</a>`;
  }
}

function pageTitle(note: ShareNote): string {
  if (note.kind === "journal" && note.journal_date) return note.title.trim() || longDate(note.journal_date);
  return note.title.trim() || "无标题";
}

function stamp(ms: number): string {
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** Plain text for the description meta tag (link previews in chat apps). */
function summary(doc: JSONContent): string {
  const parts: string[] = [];
  const walk = (n: JSONContent) => {
    if (parts.join("").length > 200) return;
    if (n.text) parts.push(n.text);
    n.content?.forEach(walk);
    if (n.type === "paragraph" || n.type === "heading") parts.push(" ");
  };
  walk(doc);
  return parts.join("").replace(/\s+/g, " ").trim().slice(0, 160);
}

/** The page for a note shared at /s/<slug>, and the files it uses. */
export async function renderShare(note: ShareNote, slug: string, deps: ShareDeps): Promise<RenderedShare> {
  let doc: JSONContent;
  try {
    doc = note.content ? (JSON.parse(note.content) as JSONContent) : { type: "doc", content: [] };
  } catch {
    // Content saved before the editor stored JSON: plain text.
    doc = { type: "doc", content: note.content.split("\n").map((t) => ({ type: "paragraph", content: t ? [{ type: "text", text: t }] : [] })) };
  }
  const r = new Renderer(deps);
  const body = await r.node(doc);
  const title = pageTitle(note);
  const sub = note.kind === "journal" && note.journal_date && note.title.trim() ? longDate(note.journal_date) : "";
  const html = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<meta name="referrer" content="no-referrer">
<meta name="color-scheme" content="light dark">
<base href="/s/${esc(slug)}/">
<link rel="icon" href="/favicon.ico" sizes="16x16 32x32 48x48">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<title>${esc(title)}</title>
<meta property="og:title" content="${esc(title)}">
<meta name="description" content="${esc(summary(doc))}">
<style>${SHARE_CSS}</style>
</head>
<body>
<main>
<header><h1>${esc(title)}</h1>${sub ? `<div class="sub">${esc(sub)}</div>` : ""}</header>
<article class="prose">
${body}
</article>
<footer>更新于 ${esc(stamp(note.updated_at))}</footer>
</main>
<script src="/_/share.js"></script>
</body>
</html>
`;
  return { html, files: [...r.files.values()], warnings: [...new Set(r.warnings)] };
}

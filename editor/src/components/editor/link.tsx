// How a link shows in a note. A link starts as text (the URL); from the
// link bubble it can become
//   标题 — the same link, its text replaced by the page's title
//   卡片 — a bookmark card: title, description, site icon, preview image
//   嵌入 — the page itself in a frame (Bilibili / YouTube become the player)
// and back. Page details come from Go (Web.Preview) only when asked for.
import { Node, getMarkRange, type Editor } from "@tiptap/core";
import { NodeSelection, TextSelection, type EditorState } from "@tiptap/pm/state";
import type { Node as PMNode } from "@tiptap/pm/model";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useEffect, useState } from "react";
import { Globe, SquareArrowOutUpRight } from "lucide-react";
import { inApp } from "../../lib/env";
import { Web, type LinkPreview } from "../../mygo";
import { linkAttrs, parseVideoUrl } from "./video";
import { toast } from "../Toast";
import { attachmentUrl, forgetAttachment } from "../../lib/images";
import { useSync } from "../../sync/service";
import { autoLocalizeCard } from "./autoLocalize";

export type LinkView = "url" | "title" | "card" | "embed";

// ---------- Page details ----------

const cache = new Map<string, Promise<LinkPreview>>();

function fallback(href: string): LinkPreview {
  let site = href;
  let icon = "";
  try {
    const u = new URL(href);
    site = u.hostname.replace(/^www\./, "");
    icon = `${u.origin}/favicon.ico`;
  } catch {
    /* keep the raw text */
  }
  return { url: href, title: "", description: "", site, image: "", icon, embeddable: true };
}

/** The page's title, description and images; a bare one if it can't be read. */
export async function fetchPreview(href: string): Promise<{ preview: LinkPreview; ok: boolean }> {
  // The browser preview has no Go side, and other sites refuse cross-origin reads.
  if (!inApp()) return { preview: fallback(href), ok: false };
  let p = cache.get(href);
  if (!p) {
    p = Web.preview(href);
    cache.set(href, p);
    p.catch(() => cache.delete(href));
  }
  try {
    return { preview: await p, ok: true };
  } catch {
    return { preview: fallback(href), ok: false };
  }
}

const cardAttrs = (href: string, p: LinkPreview) => ({
  href,
  title: p.title,
  description: p.description,
  site: p.site,
  image: p.image,
  icon: p.icon,
  embeddable: p.embeddable,
});

// ---------- Where the caret is ----------

export interface InlineLink {
  from: number;
  to: number;
  href: string;
  text: string;
  /** The link is all there is in a top-level paragraph: it can become a block. */
  lone: boolean;
}

/** The link the (collapsed) caret is in or right after. */
export function linkAtCaret(state: EditorState): InlineLink | null {
  const { selection, schema, doc } = state;
  if (!selection.empty) return null;
  const type = schema.marks.link!;
  const $pos = selection.$from;
  // At a link's end the caret is outside it (links are not inclusive):
  // look at the character before as well as after.
  const inAfter = $pos.nodeAfter && type.isInSet($pos.nodeAfter.marks);
  const inBefore = $pos.nodeBefore && type.isInSet($pos.nodeBefore.marks);
  const at = inAfter ? $pos : inBefore ? doc.resolve($pos.pos - 1) : null;
  if (!at) return null;
  const range = getMarkRange(at, type);
  if (!range) return null;
  const mark = (inAfter ? $pos.nodeAfter! : $pos.nodeBefore!).marks.find((m) => m.type === type)!;
  const para = $pos.parent;
  const text = doc.textBetween(range.from, range.to);
  return {
    ...range,
    href: mark.attrs.href as string,
    text,
    lone: $pos.depth === 1 && para.type.name === "paragraph" && para.textContent.trim() === text.trim(),
  };
}

// ---------- Switching ----------

/** The page a video block came from (Bilibili / YouTube / a video URL). */
export function videoHref(attrs: Record<string, unknown>): string | null {
  const id = attrs.embedId as string | null;
  if (attrs.embed === "youtube" && id) return `https://www.youtube.com/watch?v=${encodeURIComponent(id)}`;
  if (attrs.embed === "bilibili" && id) return `https://www.bilibili.com/video/${encodeURIComponent(id)}`;
  return (attrs.src as string | null) || null;
}

type Picked = { kind: "block"; pos: number; node: PMNode; href: string } | { kind: "inline"; link: InlineLink };

/** The selected link card / linked video, or the link at the caret. */
export function pickLink(state: EditorState): Picked | null {
  const sel = state.selection;
  if (sel instanceof NodeSelection) {
    const node = sel.node;
    const href =
      node.type.name === "linkCard" ? (node.attrs.href as string) : node.type.name === "video" ? videoHref(node.attrs) : null;
    return href ? { kind: "block", pos: sel.from, node, href } : null;
  }
  const link = linkAtCaret(state);
  return link ? { kind: "inline", link } : null;
}

const hrefOf = (p: Picked) => (p.kind === "block" ? p.href : p.link.href);

const busy = new Set<string>();

/** Changes how the link at the caret, or the selected card or video, shows. */
export async function setLinkView(editor: Editor, view: LinkView) {
  const picked = pickLink(editor.state);
  if (!picked) return;
  const href = hrefOf(picked);
  if (busy.has(href)) return;

  // Bilibili / YouTube / video files: embedding means the video player.
  const video = view === "embed" ? parseVideoUrl(href) : null;
  const card = picked.kind === "block" && picked.node.type.name === "linkCard" ? picked.node : null;

  // A card switching between card and embed needs nothing new.
  if (card && !video && (view === "card" || view === "embed")) {
    if (view === "embed" && card.attrs.embeddable === false) {
      toast("这个网站不允许被嵌入，只能显示为卡片");
      return;
    }
    editor.chain().focus().updateAttributes("linkCard", { view }).run();
    return;
  }

  let preview: LinkPreview | null = null;
  if (!video && view !== "url") {
    busy.add(href);
    try {
      const got = await fetchPreview(href);
      preview = got.preview;
      if (!got.ok && inApp()) toast("无法读取这个网页的信息，只显示了网址");
    } finally {
      busy.delete(href);
    }
    if (editor.isDestroyed) return;
  }

  // The document may have moved on while the page loaded: find the link again.
  const now = pickLink(editor.state);
  if (!now || hrefOf(now) !== href) return;

  const { schema, tr } = editor.state;
  const $before = (pos: number) => editor.state.doc.resolve(pos).before(1);
  const linked = (text: string) => schema.text(text, [schema.marks.link!.create({ href })]);
  const text = view === "title" && preview?.title ? preview.title : href;
  const embeddable = preview?.embeddable !== false;
  const block = () =>
    video
      ? schema.nodes.video!.create(linkAttrs(video))
      : schema.nodes.linkCard!.create({ ...cardAttrs(href, preview!), view: view === "embed" && !embeddable ? "card" : view });

  if (now.kind === "block") {
    const to = now.pos + now.node.nodeSize;
    if (view === "url" || view === "title")
      tr.replaceWith(now.pos, to, schema.nodes.paragraph!.create(null, linked(text)));
    else tr.replaceWith(now.pos, to, block());
  } else if (view === "url" || view === "title") {
    tr.replaceWith(now.link.from, now.link.to, linked(text));
  } else {
    if (!now.link.lone) return;
    const $p = editor.state.doc.resolve(now.link.from);
    tr.replaceWith($p.before(1), $p.after(1), block());
  }
  // Keep the link selected (the new block, or the caret at the link's end)
  // so its bubble stays for another switch.
  const start = now.kind === "block" ? now.pos : view === "url" || view === "title" ? null : $before(now.link.from);
  if (start !== null) {
    const node = tr.doc.nodeAt(start);
    if (node?.isAtom) tr.setSelection(NodeSelection.create(tr.doc, start));
    else tr.setSelection(TextSelection.create(tr.doc, start + 1 + text.length));
  } else if (now.kind === "inline") {
    tr.setSelection(TextSelection.create(tr.doc, now.link.from + text.length));
  }
  editor.view.dispatch(tr.scrollIntoView());
  editor.commands.focus();
  if (start !== null && tr.doc.nodeAt(start)?.type.name === "linkCard") autoLocalizeCard(editor, tr.doc.nodeAt(start)!);
  if (view === "embed" && !video && !embeddable) toast("这个网站不允许被嵌入，已显示为卡片");
}

/** Opens a link in the default browser. */
export const openLink = (href: string) => window.open(href, "_blank", "noopener");

// ---------- The node ----------

export const LinkCard = Node.create({
  name: "linkCard",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      href: { default: "" },
      view: { default: "card" },
      title: { default: "" },
      description: { default: "" },
      site: { default: "" },
      image: { default: "" },
      /** the preview image kept in the note (下载外链资源); then image is "" */
      imageAttachment: { default: null },
      icon: { default: "" },
      embeddable: { default: true },
      /** embed height in px */
      height: { default: 480 },
    };
  },

  parseHTML() {
    return [{ tag: "div[data-link-card]" }];
  },

  renderHTML({ node, HTMLAttributes }) {
    // A plain link inside, so copying the card elsewhere still gives a link.
    const a = node.attrs as { href: string; title: string };
    return ["div", { ...HTMLAttributes, "data-link-card": "" }, ["a", { href: a.href }, a.title || a.href]];
  },

  renderText: ({ node }) =>
    [node.attrs.title, node.attrs.href, node.attrs.description].filter(Boolean).join("\n"),

  renderMarkdown: (node) => {
    const a = (node.attrs ?? {}) as { href?: string; title?: string };
    return `[${(a.title || a.href || "").replace(/([[\]])/g, "\\$1")}](${a.href ?? ""})`;
  },

  addNodeView() {
    return ReactNodeViewRenderer(LinkCardView);
  },
});

function Favicon({ src }: { src: string }) {
  const [bad, setBad] = useState(false);
  if (!src || bad) return <Globe size={14} className="link-icon" />;
  return <img className="link-icon" src={src} alt="" referrerPolicy="no-referrer" onError={() => setBad(true)} />;
}

/** A blob: URL for a stored picture, fetched again when a sync brings it. */
function useStoredImage(id: string | null): string {
  const version = useSync((s) => (id ? (s.versions[id] ?? 0) : 0));
  const [url, setUrl] = useState("");
  const retry = useSync((s) => (id && !url ? s.epoch : 0));
  useEffect(() => {
    if (!id) return;
    let alive = true;
    if (version || retry) forgetAttachment(id);
    void attachmentUrl(id).then((u) => alive && setUrl(u ?? ""));
    return () => {
      alive = false;
    };
  }, [id, version, retry]);
  return url;
}

function LinkCardView({ node, selected }: ReactNodeViewProps) {
  const a = node.attrs as {
    href: string;
    view: "card" | "embed";
    title: string;
    description: string;
    site: string;
    image: string;
    imageAttachment: string | null;
    icon: string;
    height: number;
  };
  const stored = useStoredImage(a.imageAttachment);
  const image = a.imageAttachment ? stored : a.image;
  // Some sites make the preview image on first request (GitHub): a failed
  // load is tried once more before the image is given up on.
  // 0 first try · 1 waiting (hidden) · 2 second try · 3 gave up
  const [imageTry, setImageTry] = useState(0);
  // A click selects the card (for its bubble); ⌘-click or a double-click opens it.
  const open = (e: React.MouseEvent) => {
    if (e.type === "dblclick" || e.metaKey || e.ctrlKey) {
      e.preventDefault();
      openLink(a.href);
    }
  };

  if (a.view === "embed") {
    return (
      <NodeViewWrapper className={"link-embed" + (selected ? " selected" : "")}>
        <div className="link-embed-head" data-drag-handle onDoubleClick={open}>
          <Favicon src={a.icon} />
          <span className="link-embed-title" title={a.href}>
            {a.title || a.site || a.href}
          </span>
          <span className="link-embed-site">{a.site}</span>
          <button className="html-btn" title="在浏览器打开" onClick={() => openLink(a.href)}>
            <SquareArrowOutUpRight size={14} />
          </button>
        </div>
        <iframe
          src={a.href}
          title={a.title || a.href}
          style={{ height: a.height }}
          // The page runs as its own origin; it cannot reach the note, and
          // MyGo never lets frames call Go.
          sandbox="allow-scripts allow-same-origin allow-popups allow-forms allow-presentation"
          allow="fullscreen; clipboard-write"
          referrerPolicy="no-referrer"
          loading="lazy"
        />
      </NodeViewWrapper>
    );
  }

  return (
    <NodeViewWrapper
      className={"link-card" + (selected ? " selected" : "")}
      data-drag-handle
      onClick={open}
      onDoubleClick={open}
      title={`${a.href}\n⌘+点击或双击打开`}
    >
      <div className="link-card-text">
        <div className="link-card-title">{a.title || a.site || a.href}</div>
        {a.description && <div className="link-card-desc">{a.description}</div>}
        <div className="link-card-url">
          <Favicon src={a.icon} />
          <span>{a.href}</span>
        </div>
      </div>
      {image && (imageTry === 0 || imageTry === 2) && (
        <img
          key={imageTry}
          className="link-card-image"
          src={image}
          alt=""
          referrerPolicy="no-referrer"
          draggable={false}
          onError={() => {
            if (imageTry === 0) {
              setImageTry(1);
              setTimeout(() => setImageTry((t) => (t === 1 ? 2 : t)), 3000);
            } else setImageTry(3);
          }}
        />
      )}
    </NodeViewWrapper>
  );
}

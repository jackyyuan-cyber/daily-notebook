// Videos as blocks: local files (copied into the app's media folder and
// synced), direct video links, and Bilibili / YouTube embeds.
import { Node, type Editor } from "@tiptap/core";
import { Plugin, PluginKey } from "@tiptap/pm/state";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useEffect, useState } from "react";
import { create } from "zustand";
import { Film, Link2, LoaderCircle } from "lucide-react";
import { ensureVideo, importVideo, isVideo, mediaAvailable, mediaUrl } from "../../lib/media";
import { toast } from "../Toast";

// ---------- Links ----------

export type VideoLink =
  { kind: "youtube"; id: string } | { kind: "bilibili"; id: string } | { kind: "direct"; url: string };

/** Recognises a Bilibili / YouTube page or a direct video file URL. */
export function parseVideoUrl(raw: string): VideoLink | null {
  let u: URL;
  try {
    u = new URL(raw.trim());
  } catch {
    return null;
  }
  if (!/^https?:$/.test(u.protocol)) return null;
  const host = u.hostname.replace(/^(www|m)\./, "");
  if (host === "youtu.be") {
    const id = u.pathname.slice(1).split("/")[0];
    return id ? { kind: "youtube", id } : null;
  }
  if (host === "youtube.com" || host === "youtube-nocookie.com") {
    const id = u.searchParams.get("v") ?? /^\/(?:shorts|embed|live)\/([\w-]+)/.exec(u.pathname)?.[1] ?? null;
    return id ? { kind: "youtube", id } : null;
  }
  if (host === "bilibili.com") {
    const id = /\/video\/(BV[\w]+|av\d+)/i.exec(u.pathname)?.[1];
    return id ? { kind: "bilibili", id } : null;
  }
  if (/\.(mp4|webm|mov|m4v|ogv)$/i.test(u.pathname)) return { kind: "direct", url: u.href };
  return null;
}

function embedSrc(attrs: { embed: string | null; embedId: string | null }): string | null {
  if (attrs.embed === "youtube") return `https://www.youtube-nocookie.com/embed/${encodeURIComponent(attrs.embedId!)}`;
  if (attrs.embed === "bilibili") {
    const id = attrs.embedId!;
    const q = /^av/i.test(id) ? `aid=${id.slice(2)}` : `bvid=${id}`;
    return `https://player.bilibili.com/player.html?${q}&autoplay=0&high_quality=1&danmaku=0`;
  }
  return null;
}

export function linkAttrs(link: VideoLink) {
  return link.kind === "direct"
    ? { src: link.url, embed: null, embedId: null }
    : { src: null, embed: link.kind, embedId: link.id };
}

// ---------- Imports in progress ----------

const useUploads = create<{ progress: Record<string, number> }>(() => ({ progress: {} }));
let uploadSeq = 0;

function findUpload(editor: Editor, key: string): number | null {
  let found: number | null = null;
  editor.state.doc.descendants((node, pos) => {
    if (found !== null) return false;
    if (node.type.name === "video" && node.attrs.uploadKey === key) found = pos;
    return true;
  });
  return found;
}

/** Imports video files and inserts them at pos, showing progress in place. */
export async function insertVideos(editor: Editor, files: File[], pos?: number) {
  const videos = files.filter(isVideo);
  if (!videos.length) return;
  if (!mediaAvailable()) {
    toast("视频需要在应用里添加（浏览器预览不支持）");
    return;
  }
  let at = pos ?? editor.state.selection.to;
  for (const file of videos) {
    const key = `up${++uploadSeq}`;
    editor
      .chain()
      .insertContentAt(at, { type: "video", attrs: { uploadKey: key, name: file.name } })
      .run();
    at = editor.state.selection.to;
    void (async () => {
      try {
        const v = await importVideo(file, (p) =>
          useUploads.setState((s) => ({ progress: { ...s.progress, [key]: p } })),
        );
        const p = findUpload(editor, key);
        if (p === null || editor.isDestroyed) return;
        editor.view.dispatch(
          editor.state.tr.setNodeMarkup(p, undefined, {
            ...editor.state.doc.nodeAt(p)!.attrs,
            uploadKey: null,
            media: v.id,
            file: v.file,
            width: v.width,
            height: v.height,
            name: v.name,
          }),
        );
      } catch (e) {
        toast(`无法导入「${file.name}」：${e instanceof Error ? e.message : String(e)}`, { tone: "error" });
        const p = findUpload(editor, key);
        if (p !== null && !editor.isDestroyed) {
          editor.view.dispatch(editor.state.tr.delete(p, p + editor.state.doc.nodeAt(p)!.nodeSize));
        }
      } finally {
        useUploads.setState((s) => {
          const { [key]: _, ...rest } = s.progress;
          return { progress: rest };
        });
      }
    })();
  }
}

export function pickVideos(editor: Editor) {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "video/*";
  input.multiple = true;
  input.onchange = () => void insertVideos(editor, [...(input.files ?? [])]);
  input.click();
}

// ---------- The node ----------

export const VideoBlock = Node.create({
  name: "video",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      /** media row id (local files) */
      media: { default: null },
      file: { default: null },
      /** a direct video URL */
      src: { default: null },
      embed: { default: null },
      embedId: { default: null },
      name: { default: "" },
      width: { default: 0 },
      height: { default: 0 },
      widthPct: { default: null },
      /** set while importing; never saved once done */
      uploadKey: { default: null, rendered: false },
    };
  },

  parseHTML() {
    return [
      { tag: "div[data-video]" },
      {
        // HTML's own video, as pasted or written in Markdown: its src, or its
        // first <source>'s.
        tag: "video",
        getAttrs: (el) => {
          const src = el.getAttribute("src") ?? el.querySelector("source[src]")?.getAttribute("src") ?? "";
          if (!/^https?:\/\//i.test(src)) return false;
          const size = (k: string) => Math.max(0, parseInt(el.getAttribute(k) ?? "", 10) || 0);
          return {
            ...linkAttrs(parseVideoUrl(src) ?? { kind: "direct", url: src }),
            name: el.getAttribute("title") ?? "",
            width: size("width"),
            height: size("height"),
          };
        },
      },
    ];
  },

  renderHTML({ node }) {
    const a = node.attrs;
    return ["div", { "data-video": a.media ?? a.src ?? a.embedId ?? "" }];
  },

  renderMarkdown: (node) => {
    const a = node.attrs ?? {};
    const src = embedSrc(a as { embed: string | null; embedId: string | null }) ?? a.src ?? `media:${a.file}`;
    return `[视频：${(a.name as string) || "video"}](${src as string})`;
  },

  addNodeView() {
    return ReactNodeViewRenderer(VideoView, {
      // Let the link field take its own keys and clicks.
      stopEvent: ({ event }) => !!(event.target as HTMLElement | null)?.closest?.(".video-link-form"),
    });
  },

  addProseMirrorPlugins() {
    const editor = this.editor;
    return [
      new Plugin({
        key: new PluginKey("videoInput"),
        props: {
          handlePaste(view, event) {
            if (event.clipboardData?.files.length) return false; // files: FileInput
            // A lone video link on an empty line becomes a player.
            const text = event.clipboardData?.getData("text/plain")?.trim() ?? "";
            const { $from, empty } = view.state.selection;
            if (
              !text ||
              /\s/.test(text) ||
              !empty ||
              $from.parent.content.size ||
              $from.parent.type.name !== "paragraph"
            )
              return false;
            const link = parseVideoUrl(text);
            if (!link) return false;
            editor
              .chain()
              .focus()
              .insertContent({ type: "video", attrs: linkAttrs(link) })
              .run();
            return true;
          },
        },
      }),
    ];
  },
});

function VideoView({ node, selected, updateAttributes }: ReactNodeViewProps) {
  const a = node.attrs as {
    media: string | null;
    file: string | null;
    src: string | null;
    embed: string | null;
    embedId: string | null;
    name: string;
    width: number;
    height: number;
    widthPct: number | null;
    uploadKey: string | null;
  };
  const progress = useUploads((s) => (a.uploadKey ? (s.progress[a.uploadKey] ?? 0) : 0));
  const [local, setLocal] = useState<"checking" | "ready" | "missing" | "error">("checking");
  const [error, setError] = useState("");

  useEffect(() => {
    if (!a.file) return;
    let alive = true;
    setLocal("checking");
    ensureVideo(a.file).then(
      (ok) => alive && setLocal(ok ? "ready" : "missing"),
      (e: unknown) => {
        if (!alive) return;
        setError(e instanceof Error ? e.message : String(e));
        setLocal("error");
      },
    );
    return () => {
      alive = false;
    };
  }, [a.file]);

  const ratio = a.width && a.height ? `${a.width} / ${a.height}` : "16 / 9";
  const style = { width: a.widthPct ? `${a.widthPct}%` : "100%", aspectRatio: ratio };
  const embed = embedSrc(a);
  let body;

  if (a.uploadKey) {
    body = (
      <div className="video-placeholder" style={style}>
        <LoaderCircle size={16} className="spin" />
        <span>
          正在导入「{a.name}」· {Math.round(progress * 100)}%
        </span>
        <span className="video-progress">
          <i style={{ width: `${progress * 100}%` }} />
        </span>
      </div>
    );
  } else if (a.file) {
    body =
      local === "ready" ? (
        <video src={mediaUrl(a.file)} controls preload="metadata" playsInline style={style} />
      ) : (
        <div className="video-placeholder" style={style}>
          {local === "checking" ? <LoaderCircle size={16} className="spin" /> : <Film size={16} />}
          <span>
            {local === "checking"
              ? "正在准备视频…"
              : local === "missing"
                ? "视频未同步到这台设备"
                : `视频下载失败：${error}`}
          </span>
        </div>
      );
  } else if (embed) {
    body = (
      <iframe
        src={embed}
        style={{ ...style, aspectRatio: "16 / 9" }}
        allow="fullscreen; picture-in-picture; encrypted-media"
        allowFullScreen
        referrerPolicy="strict-origin-when-cross-origin"
        title={a.name || "视频"}
      />
    );
  } else if (a.src) {
    body = <video src={a.src} controls preload="metadata" playsInline style={style} />;
  } else {
    body = <LinkForm onLink={(link) => updateAttributes(linkAttrs(link))} />;
  }

  return (
    <NodeViewWrapper className={"video-block" + (selected ? " selected" : "")} data-drag-handle>
      {body}
    </NodeViewWrapper>
  );
}

function LinkForm({ onLink }: { onLink: (l: VideoLink) => void }) {
  const [value, setValue] = useState("");
  const [bad, setBad] = useState(false);
  return (
    <form
      className="video-link-form"
      onSubmit={(e) => {
        e.preventDefault();
        const link = parseVideoUrl(value);
        if (link) onLink(link);
        else setBad(true);
      }}
    >
      <Link2 size={14} />
      <input
        autoFocus
        placeholder="粘贴视频链接"
        title="B 站、YouTube 或 mp4 等视频地址"
        value={value}
        onChange={(e) => {
          setValue(e.target.value);
          setBad(false);
        }}
      />
      {bad && <span className="video-link-bad">无法识别这个链接</span>}
    </form>
  );
}

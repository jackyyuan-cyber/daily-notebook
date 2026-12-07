// Images as blocks: pasted, dropped from Finder, or picked with "/图片".
// Local images are attachments (bytes in SQLite, synced); images pasted from
// a web page keep their http(s) src.
import { mergeAttributes, Node, type Editor } from "@tiptap/core";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useEffect, useState } from "react";
import { createPortal } from "react-dom";
import { ImageOff } from "lucide-react";
import { attachmentUrl, forgetAttachment, isImage, storeImage } from "../../lib/images";
import { useSync } from "../../sync/service";
import { imageFromToken, imageToMarkdown } from "./markdownImages";
import { toast } from "../Toast";

declare module "@tiptap/core" {
  interface Commands<ReturnType> {
    image: {
      setImageWidth: (pct: number | null) => ReturnType;
    };
  }
}

/** Stores image files and inserts them at pos (default: the selection). */
export async function insertImages(editor: Editor, files: File[], pos?: number) {
  const images = files.filter(isImage);
  if (!images.length) {
    if (files.length) toast("暂时只支持插入图片");
    return;
  }
  const nodes = [];
  for (const f of images) {
    try {
      const { id, width, height } = await storeImage(f);
      nodes.push({ type: "image", attrs: { attachment: id, width, height, alt: f.name.replace(/\.[^.]+$/, "") } });
    } catch {
      toast(`无法读取图片「${f.name}」`, { tone: "error" });
    }
  }
  if (!nodes.length || editor.isDestroyed) return;
  const at = pos ?? editor.state.selection.to;
  editor.chain().focus().insertContentAt(at, nodes).run();
}

/** Opens the system file picker for images. */
export function pickImages(editor: Editor) {
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "image/*";
  input.multiple = true;
  input.onchange = () => void insertImages(editor, [...(input.files ?? [])]);
  input.click();
}

export const ImageBlock = Node.create({
  name: "image",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      attachment: { default: null, parseHTML: (el) => el.getAttribute("data-attachment") },
      src: { default: null },
      alt: { default: "" },
      width: { default: 0, parseHTML: (el) => Number(el.getAttribute("width")) || 0 },
      height: { default: 0, parseHTML: (el) => Number(el.getAttribute("height")) || 0 },
      /** Display width in % of the column; null shows it at natural size (capped). */
      widthPct: { default: null, parseHTML: (el) => Number(el.getAttribute("data-width")) || null },
    };
  },

  parseHTML() {
    return [{ tag: "img[data-attachment]" }, { tag: "img[src]" }];
  },

  renderHTML({ node, HTMLAttributes }) {
    const { attachment, src, widthPct, ...rest } = HTMLAttributes as Record<string, unknown>;
    return [
      "img",
      mergeAttributes(rest, {
        src: src ?? "",
        "data-attachment": attachment ?? undefined,
        "data-width": widthPct ?? undefined,
        alt: node.attrs.alt,
      }),
    ];
  },

  // Inline in Markdown: parseMarkdown (content.ts) lifts it out of its paragraph.
  markdownTokenName: "image",
  parseMarkdown: (token) => imageFromToken(token),
  renderMarkdown: (node) => imageToMarkdown(node.attrs ?? {}),

  addCommands() {
    return {
      setImageWidth:
        (pct) =>
        ({ commands }) =>
          commands.updateAttributes("image", { widthPct: pct }),
    };
  },

  addNodeView() {
    return ReactNodeViewRenderer(ImageView);
  },
});

function ImageView({ node, selected }: ReactNodeViewProps) {
  const { attachment, src, alt, width, height, widthPct } = node.attrs as {
    attachment: string | null;
    src: string | null;
    alt: string;
    width: number;
    height: number;
    widthPct: number | null;
  };
  // Re-fetch when a sync brings this attachment (or replaces it).
  const version = useSync((s) => (attachment ? (s.versions[attachment] ?? 0) : 0));
  const [url, setUrl] = useState<string | null | undefined>(src ?? undefined);
  // A missing one is tried again after each sync that brought something.
  const retry = useSync((s) => (url === null ? s.epoch : 0));
  const [zoom, setZoom] = useState(false);

  useEffect(() => {
    if (!attachment) return;
    let alive = true;
    if (version || retry) forgetAttachment(attachment);
    void attachmentUrl(attachment).then((u) => alive && setUrl(u));
    return () => {
      alive = false;
    };
  }, [attachment, version, retry]);

  const ratio = width && height ? `${width} / ${height}` : undefined;
  const style = {
    width: widthPct ? `${widthPct}%` : width ? `min(${width}px, 100%)` : undefined,
    aspectRatio: ratio,
  };

  return (
    <NodeViewWrapper className={"image-block" + (selected ? " selected" : "")} data-drag-handle>
      {url ? (
        <img src={url} alt={alt} style={style} draggable={false} onDoubleClick={() => setZoom(true)} title="双击放大" />
      ) : url === null ? (
        <div className="image-missing" style={style}>
          <ImageOff size={16} />
          图片未同步
        </div>
      ) : (
        <div className="image-loading" style={style} />
      )}
      {zoom && url && <Lightbox src={url} alt={alt} onClose={() => setZoom(false)} />}
    </NodeViewWrapper>
  );
}

function Lightbox({ src, alt, onClose }: { src: string; alt: string; onClose: () => void }) {
  useEffect(() => {
    const key = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [onClose]);
  return createPortal(
    <div className="lightbox" onMouseDown={onClose}>
      <img src={src} alt={alt} />
    </div>,
    document.body,
  );
}

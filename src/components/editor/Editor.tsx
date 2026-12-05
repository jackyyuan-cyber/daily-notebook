import { useEffect, useRef, useState, type ReactNode } from "react";
import { Extension } from "@tiptap/core";
import { EditorContent, useEditor, useEditorState, type Editor, type JSONContent } from "@tiptap/react";
import { BubbleMenu } from "@tiptap/react/menus";
import { Placeholder } from "@tiptap/extensions";
import { Markdown } from "@tiptap/markdown";
import {
  Bold,
  Code,
  Copy,
  ExternalLink,
  Heading1,
  Heading2,
  Highlighter,
  Italic,
  Link2,
  Strikethrough,
  Trash2,
  Underline,
} from "lucide-react";
import { AutoLocalize } from "./autoLocalize";
import { MarkdownPaste } from "./markdownPaste";
import { WritingKeys, focusEnd } from "./keys";
import { FileInput } from "./files";
import { SlashCommand } from "./slash";
import { openLink, pickLink, setLinkView, type LinkView } from "./link";
import { parseVideoUrl } from "./video";
import { TagHighlight } from "./tags";
import { changeOf, contentExtensions, type EditorChange } from "./content";
import { toast } from "../Toast";

export type { EditorChange };

function parse(content: string): JSONContent | string {
  if (!content) return "";
  try {
    return JSON.parse(content) as JSONContent;
  } catch {
    return content;
  }
}

export function snapshot(editor: Editor): EditorChange {
  return changeOf(editor.state.doc, editor.schema);
}

interface Props {
  content: string;
  placeholder?: string;
  editable?: boolean;
  autofocus?: boolean;
  onChange?: (change: EditorChange) => void;
  onReady?: (editor: Editor) => void;
  /** The caret left the top of the document (↑ or ⌫): focus the title. */
  onExitTop?: () => void;
}

// An open editor keeps the node schema it was created with. Hot-swapping a
// node view over it drops any new attribute without a word (a new toggle that
// does nothing), so in development an editor change reloads the page instead.
if (import.meta.hot) {
  import.meta.hot.on("vite:beforeUpdate", ({ updates }) => {
    if (updates.some((u) => u.path.includes("/components/editor/"))) location.reload();
  });
}

function linkAt(view: Editor["view"], pos: number): string | null {
  const $pos = view.state.doc.resolve(pos);
  const mark = $pos.marks().find((m) => m.type.name === "link");
  return (mark?.attrs.href as string | undefined) ?? null;
}

export function NoteEditor({
  content,
  placeholder = "写点什么，/ 插入",
  editable = true,
  autofocus,
  onChange,
  onReady,
  onExitTop,
}: Props) {
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const exitRef = useRef(onExitTop);
  exitRef.current = onExitTop;

  const editor = useEditor({
    extensions: [
      ...contentExtensions(),
      Extension.create({ name: "fileInput", addProseMirrorPlugins: () => [FileInput] }),
      Markdown,
      MarkdownPaste,
      AutoLocalize,
      Placeholder.configure({
        showOnlyCurrent: true,
        includeChildren: true,
        placeholder: ({ node, pos, editor }) => {
          if (node.type.name === "heading") return `标题 ${node.attrs.level as number}`;
          if (node.type.name === "codeBlock") return "";
          // Inside lists, tables and quotes the long hint is noise. Decorations
          // are computed before editor.state moves to the new document, so a
          // position may not exist in it yet: then fall back to no hint.
          const doc = editor.state.doc;
          if (pos < 0 || pos > doc.content.size) return "";
          let parent: string;
          try {
            parent = doc.resolve(pos).parent.type.name;
          } catch {
            return "";
          }
          if (parent === "taskItem") return "待办事项";
          if (parent !== "doc") return "";
          return placeholder;
        },
      }),
      WritingKeys.configure({ onExitTop: () => exitRef.current?.() }),
      SlashCommand,
      TagHighlight,
    ],
    content: parse(content),
    editable,
    autofocus: autofocus ? "end" : false,
    editorProps: {
      attributes: { class: "prose", spellcheck: "false" },
      // Keep the caret clear of the window edges and the word count.
      scrollThreshold: { top: 60, bottom: 90, left: 0, right: 0 },
      scrollMargin: { top: 60, bottom: 90, left: 0, right: 0 },
      // ⌘-click opens a link in the browser.
      handleClick: (view, pos, event) => {
        if (!(event.metaKey || event.ctrlKey)) return false;
        const href = linkAt(view as Editor["view"], pos);
        if (!href) return false;
        openLink(href);
        return true;
      },
    },
    onUpdate: ({ editor }) => onChangeRef.current?.(snapshot(editor)),
  });

  useEffect(() => {
    if (editor) onReady?.(editor);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editor]);

  if (!editor) return null;
  return (
    <>
      <EditorContent editor={editor} className="editor-root" />
      {editable && (
        // The empty space below the text: a click continues writing at the end.
        <div
          className="editor-tail"
          onMouseDown={(e) => {
            e.preventDefault();
            focusEnd(editor);
          }}
        />
      )}
      {editable && <FormatBubble editor={editor} />}
      {editable && <TableBubble editor={editor} />}
      {editable && <ImageBubble editor={editor} />}
      {editable && <LinkBubble editor={editor} />}
    </>
  );
}

function BubbleButton({
  active,
  onClick,
  title,
  children,
}: {
  active?: boolean;
  onClick: () => void;
  title: string;
  children: ReactNode;
}) {
  return (
    <button
      className={"bubble-btn" + (active ? " on" : "")}
      title={title}
      onMouseDown={(e) => {
        e.preventDefault();
        onClick();
      }}
    >
      {children}
    </button>
  );
}

function FormatBubble({ editor }: { editor: Editor }) {
  const [linking, setLinking] = useState(false);
  const [href, setHref] = useState("");
  const c = () => editor.chain().focus();
  // The editor does not re-render React on each transaction: subscribe to
  // exactly the state the buttons show.
  const on = useEditorState({
    editor,
    selector: ({ editor: e }) => ({
      h1: e.isActive("heading", { level: 1 }),
      h2: e.isActive("heading", { level: 2 }),
      bold: e.isActive("bold"),
      italic: e.isActive("italic"),
      underline: e.isActive("underline"),
      strike: e.isActive("strike"),
      highlight: e.isActive("highlight"),
      code: e.isActive("code"),
      link: e.isActive("link"),
    }),
  });

  const startLink = () => {
    setHref((editor.getAttributes("link").href as string | undefined) ?? "");
    setLinking(true);
  };
  const applyLink = () => {
    const url = href.trim();
    if (!url) c().extendMarkRange("link").unsetLink().run();
    else
      c()
        .extendMarkRange("link")
        .setLink({ href: /^[a-z]+:/i.test(url) ? url : `https://${url}` })
        .run();
    setLinking(false);
  };

  return (
    <BubbleMenu
      editor={editor}
      className="bubble"
      options={{ placement: "top", offset: 8 }}
      shouldShow={({ editor, from, to }) =>
        from !== to &&
        !editor.isActive("codeBlock") &&
        !editor.isActive("image") &&
        !editor.isActive("video") &&
        !editor.isActive("htmlBlock") &&
        !editor.isActive("sheet") &&
        !editor.isActive("pdf") &&
        !editor.isActive("attachment") &&
        !editor.isActive("linkCard")
      }
    >
      {linking ? (
        <form
          className="bubble-link"
          onSubmit={(e) => {
            e.preventDefault();
            applyLink();
          }}
        >
          <Link2 size={14} />
          <input
            autoFocus
            onFocus={(e) => e.currentTarget.select()}
            placeholder="粘贴或输入链接"
            value={href}
            onChange={(e) => setHref(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                e.preventDefault();
                setLinking(false);
                editor.commands.focus();
              }
            }}
            onBlur={() => setLinking(false)}
          />
        </form>
      ) : (
        <>
          <BubbleButton active={on.h1} onClick={() => c().toggleHeading({ level: 1 }).run()} title="一级标题">
            <Heading1 size={15} />
          </BubbleButton>
          <BubbleButton active={on.h2} onClick={() => c().toggleHeading({ level: 2 }).run()} title="二级标题">
            <Heading2 size={15} />
          </BubbleButton>
          <span className="bubble-sep" />
          <BubbleButton active={on.bold} onClick={() => c().toggleBold().run()} title="加粗 ⌘B">
            <Bold size={15} />
          </BubbleButton>
          <BubbleButton active={on.italic} onClick={() => c().toggleItalic().run()} title="斜体 ⌘I">
            <Italic size={15} />
          </BubbleButton>
          <BubbleButton active={on.underline} onClick={() => c().toggleUnderline().run()} title="下划线 ⌘U">
            <Underline size={15} />
          </BubbleButton>
          <BubbleButton active={on.strike} onClick={() => c().toggleStrike().run()} title="删除线 ⌘⇧S">
            <Strikethrough size={15} />
          </BubbleButton>
          <BubbleButton active={on.highlight} onClick={() => c().toggleHighlight().run()} title="高亮 ⌘⇧H">
            <Highlighter size={15} />
          </BubbleButton>
          <BubbleButton active={on.code} onClick={() => c().toggleCode().run()} title="行内代码 ⌘E">
            <Code size={15} />
          </BubbleButton>
          <span className="bubble-sep" />
          <BubbleButton active={on.link} onClick={startLink} title="链接">
            <Link2 size={15} />
          </BubbleButton>
          {on.link && (
            <BubbleButton
              onClick={() => openLink(editor.getAttributes("link").href as string)}
              title="在浏览器打开（⌘+点击）"
            >
              <ExternalLink size={14} />
            </BubbleButton>
          )}
        </>
      )}
    </BubbleMenu>
  );
}

/** Row and column controls while the caret is inside a table. */
function TableBubble({ editor }: { editor: Editor }) {
  const c = () => editor.chain().focus();
  return (
    <BubbleMenu
      editor={editor}
      pluginKey="tableBubble"
      className="bubble"
      options={{ placement: "top-end", offset: 6 }}
      shouldShow={({ editor, from, to }) => from === to && editor.isActive("table")}
      getReferencedVirtualElement={() => {
        // Anchor to the table rather than the caret so the bar stays put.
        const { $from } = editor.state.selection;
        for (let d = $from.depth; d > 0; d--) {
          if ($from.node(d).type.name === "table") {
            const dom = editor.view.nodeDOM($from.before(d)) as HTMLElement | null;
            if (dom) return { getBoundingClientRect: () => dom.getBoundingClientRect() };
          }
        }
        return null;
      }}
    >
      <BubbleButton onClick={() => c().addRowAfter().run()} title="在下方插入行">
        <span className="bubble-text">+ 行</span>
      </BubbleButton>
      <BubbleButton onClick={() => c().addColumnAfter().run()} title="在右侧插入列">
        <span className="bubble-text">+ 列</span>
      </BubbleButton>
      <span className="bubble-sep" />
      <BubbleButton onClick={() => c().deleteRow().run()} title="删除当前行">
        <span className="bubble-text">删行</span>
      </BubbleButton>
      <BubbleButton onClick={() => c().deleteColumn().run()} title="删除当前列">
        <span className="bubble-text">删列</span>
      </BubbleButton>
      <span className="bubble-sep" />
      <BubbleButton onClick={() => c().deleteTable().run()} title="删除表格">
        <Trash2 size={14} />
      </BubbleButton>
    </BubbleMenu>
  );
}

/** Size and delete controls for the selected image or video. */
function ImageBubble({ editor }: { editor: Editor }) {
  const sel = useEditorState({
    editor,
    selector: ({ editor: e }) => {
      const type = e.isActive("image") ? "image" : e.isActive("video") ? "video" : null;
      return { type, pct: type ? ((e.getAttributes(type).widthPct as number | null) ?? null) : null };
    },
  });
  const size = (label: string, value: number | null, title: string) => (
    <BubbleButton
      active={sel.pct === value}
      onClick={() => sel.type && editor.chain().focus().updateAttributes(sel.type, { widthPct: value }).run()}
      title={title}
    >
      <span className="bubble-text">{label}</span>
    </BubbleButton>
  );
  return (
    <BubbleMenu
      editor={editor}
      pluginKey="imageBubble"
      className="bubble"
      // Inside the media's top-left corner, covering no text.
      options={{ placement: "top-start", offset: { mainAxis: -42, crossAxis: 8 }, flip: false }}
      shouldShow={({ editor }) => editor.isActive("image") || editor.isActive("video")}
      getReferencedVirtualElement={() => {
        // The picture or player itself, not the full-width block around it.
        const dom = editor.view.nodeDOM(editor.state.selection.from) as HTMLElement | null;
        const pic = dom?.querySelector("img, video, iframe, .image-missing, .image-loading, .video-placeholder");
        return pic ? { getBoundingClientRect: () => pic.getBoundingClientRect() } : null;
      }}
    >
      {size("原始", null, sel.type === "video" ? "铺满栏宽" : "原始大小")}
      {size("小", 33, "三分之一宽")}
      {size("中", 50, "一半宽")}
      {sel.type === "image" && size("全宽", 100, "铺满栏宽")}
      <span className="bubble-sep" />
      <BubbleButton onClick={() => editor.chain().focus().deleteSelection().run()} title="删除">
        <Trash2 size={14} />
      </BubbleButton>
    </BubbleMenu>
  );
}

/**
 * How a link shows: its address, the page's title, a card, or the page
 * embedded. Shows with the caret in (or right after) a link, or with a link
 * card or a linked video selected.
 */
function LinkBubble({ editor }: { editor: Editor }) {
  const [loading, setLoading] = useState<LinkView | null>(null);
  const s = useEditorState({
    editor,
    selector: ({ editor: e }) => {
      const p = pickLink(e.state);
      if (!p) return null;
      if (p.kind === "inline") {
        const l = p.link;
        return {
          href: l.href,
          view: (l.text === l.href ? "url" : "title") as LinkView,
          block: false,
          canBlock: l.lone,
          embeddable: true,
        };
      }
      const card = p.node.type.name === "linkCard";
      return {
        href: p.href,
        view: (card ? p.node.attrs.view : "embed") as LinkView,
        block: true,
        canBlock: true,
        embeddable: !card || p.node.attrs.embeddable !== false,
      };
    },
  });

  const pick = async (view: LinkView) => {
    if (!s || view === s.view || loading) return;
    setLoading(view);
    try {
      await setLinkView(editor, view);
    } finally {
      setLoading(null);
    }
  };
  const option = (view: LinkView, label: string, title: string) => (
    <BubbleButton active={s?.view === view} onClick={() => void pick(view)} title={title}>
      <span className={"bubble-text" + (loading === view ? " loading" : "")}>{label}</span>
    </BubbleButton>
  );
  const isVideo = !!s && !!parseVideoUrl(s.href);

  return (
    <BubbleMenu
      editor={editor}
      pluginKey="linkBubble"
      className="bubble"
      options={{ placement: "bottom-start", offset: 6 }}
      shouldShow={({ editor, view }) => view.hasFocus() && editor.isEditable && !!pickLink(editor.state)}
      getReferencedVirtualElement={() => {
        const p = pickLink(editor.state);
        if (!p) return null;
        if (p.kind === "block") {
          const dom = editor.view.nodeDOM(p.pos) as HTMLElement | null;
          const embed = dom?.querySelector(".link-embed");
          if (embed) {
            // Above an embedded page rather than over its first lines.
            return {
              getBoundingClientRect: () => {
                const r = embed.getBoundingClientRect();
                return new DOMRect(r.left, r.top - 46, r.width, 0);
              },
            };
          }
          const box = dom?.querySelector(".link-card, iframe, video") ?? dom;
          return box ? { getBoundingClientRect: () => box.getBoundingClientRect() } : null;
        }
        // Under the whole link (its first line when it wraps).
        const a = editor.view.coordsAtPos(p.link.from, 1);
        const b = editor.view.coordsAtPos(p.link.to, -1);
        const right = b.top === a.top ? b.right : a.right;
        return { getBoundingClientRect: () => new DOMRect(a.left, a.top, right - a.left, a.bottom - a.top) };
      }}
    >
      {s && (
        <>
          {option("url", "网址", "显示网址")}
          {option("title", "标题", "显示网页标题")}
          {s.canBlock && option("card", "卡片", "显示为卡片")}
          {s.canBlock &&
            (s.embeddable || s.view === "embed") &&
            option("embed", isVideo ? "播放器" : "嵌入", isVideo ? "显示为播放器" : "嵌入网页")}
          <span className="bubble-sep" />
          <BubbleButton onClick={() => openLink(s.href)} title="在浏览器打开（⌘+点击）">
            <ExternalLink size={14} />
          </BubbleButton>
          <BubbleButton
            onClick={() => void navigator.clipboard.writeText(s.href).then(() => toast("已复制链接"))}
            title="复制链接"
          >
            <Copy size={14} />
          </BubbleButton>
          {s.block && (
            <BubbleButton onClick={() => editor.chain().focus().deleteSelection().run()} title="删除">
              <Trash2 size={14} />
            </BubbleButton>
          )}
        </>
      )}
    </BubbleMenu>
  );
}

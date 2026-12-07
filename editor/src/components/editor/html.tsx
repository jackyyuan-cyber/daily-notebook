// HTML blocks: HTML / CSS / JS written in the note and rendered live.
//
// The preview is an iframe with sandbox="allow-scripts" and no
// allow-same-origin: its scripts run in an opaque origin, so they cannot
// reach the note, the app's storage or its DOM, and MyGo never lets frames
// call Go. The only channel back is a postMessage with the content height.
import { Node } from "@tiptap/core";
import { NodeViewWrapper, ReactNodeViewRenderer, type ReactNodeViewProps } from "@tiptap/react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Check, ChevronDown, ChevronRight, Code2, Maximize2, RotateCw } from "lucide-react";

export const HTML_TEMPLATE = `<div class="card">
  <h3>Hello</h3>
  <p>在这里写 HTML、CSS 和 JS，右侧实时预览。</p>
  <button onclick="this.textContent = '点了 ' + (++n) + ' 次'">点我</button>
</div>

<style>
  .card { padding: 16px; border-radius: 8px; background: #f4f4f6; }
  button { padding: 4px 12px; }
</style>

<script>
  let n = 0;
</script>`;

let frameSeq = 0;

/** The document the sandbox renders: the code plus a height reporter. */
export function frameDoc(code: string, key: string): string {
  const reporter = `<script>(function(){var k=${JSON.stringify(key)};function post(){parent.postMessage({__dnHtml:k,h:Math.ceil(document.documentElement.getBoundingClientRect().height)},"*")}new ResizeObserver(post).observe(document.documentElement);addEventListener("load",post);post()})()</script>`;
  const base = `<meta charset="utf-8"><base target="_blank"><meta name="color-scheme" content="light dark"><style>html,body{margin:0}body{padding:12px;font:14px/1.5 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif}</style>`;
  if (/<html[\s>]/i.test(code)) {
    // A whole document: keep it, add the reporter at the end.
    return code.replace(/<\/body>/i, `${reporter}</body>`) + (/<\/body>/i.test(code) ? "" : reporter);
  }
  return `<!doctype html><html><head>${base}</head><body>${code}${reporter}</body></html>`;
}

export const HtmlBlock = Node.create({
  name: "htmlBlock",
  group: "block",
  atom: true,
  draggable: true,
  selectable: true,

  addAttributes() {
    return {
      code: { default: "" },
      /** open in the code view right after insertion */
      editing: { default: false, rendered: false },
      /** only the header bar shows */
      collapsed: { default: false, rendered: false },
    };
  },

  parseHTML() {
    return [{ tag: "div[data-html-block]", getAttrs: (el) => ({ code: (el as HTMLElement).textContent ?? "" }) }];
  },

  renderHTML({ node }) {
    return ["div", { "data-html-block": "" }, node.attrs.code as string];
  },

  renderMarkdown: (node) => "```html\n" + ((node.attrs?.code as string) ?? "") + "\n```",

  addNodeView() {
    return ReactNodeViewRenderer(HtmlView, {
      // The code editor handles its own keys, selection and paste.
      stopEvent: ({ event }) => !!(event.target as HTMLElement | null)?.closest?.(".html-code, .html-bar, .html-zoom"),
    });
  },
});

function HtmlView({ node, selected, updateAttributes }: ReactNodeViewProps) {
  const code = node.attrs.code as string;
  const collapsed = !!node.attrs.collapsed;
  const [editing, setEditing] = useState<boolean>(!!node.attrs.editing);
  const [draft, setDraft] = useState(code);
  const [shown, setShown] = useState(code); // what the preview renders (debounced)
  const [height, setHeight] = useState(80);
  const [run, setRun] = useState(0); // bump to re-run scripts
  const [zoom, setZoom] = useState(false);
  const key = useMemo(() => `h${++frameSeq}`, []);
  const frame = useRef<HTMLIFrameElement>(null);
  const timer = useRef<number | undefined>(undefined);

  // Follow changes made elsewhere (undo, sync) while not typing here.
  useEffect(() => {
    if (!editing) {
      setDraft(code);
      setShown(code);
    }
  }, [code, editing]);

  useEffect(() => {
    const onMsg = (e: MessageEvent) => {
      const d = e.data as { __dnHtml?: string; h?: number } | null;
      if (d?.__dnHtml !== key || e.source !== frame.current?.contentWindow) return;
      setHeight(Math.max(40, Math.min(1200, Number(d.h) || 0)));
    };
    window.addEventListener("message", onMsg);
    return () => window.removeEventListener("message", onMsg);
  }, [key]);

  const change = (v: string) => {
    setDraft(v);
    clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      setShown(v);
      updateAttributes({ code: v });
    }, 400);
  };

  const finish = () => {
    clearTimeout(timer.current);
    setShown(draft);
    updateAttributes({ code: draft, editing: false });
    setEditing(false);
  };

  const toggle = () => {
    if (collapsed) return updateAttributes({ collapsed: false });
    // Folding away the code view saves what was typed.
    clearTimeout(timer.current);
    if (editing) setShown(draft);
    setEditing(false);
    updateAttributes(editing ? { code: draft, editing: false, collapsed: true } : { collapsed: true });
  };

  const lines = code ? code.split("\n").length : 0;

  const srcDoc = useMemo(() => frameDoc(shown, key), [shown, key, run]); // eslint-disable-line react-hooks/exhaustive-deps

  return (
    <NodeViewWrapper
      className={
        "html-block" + (selected ? " selected" : "") + (editing ? " editing" : "") + (collapsed ? " collapsed" : "")
      }
    >
      <div className="html-bar" contentEditable={false}>
        <button
          className="html-btn html-toggle"
          title={collapsed ? "展开" : "收起"}
          onMouseDown={(e) => e.preventDefault()}
          onClick={toggle}
        >
          {collapsed ? <ChevronRight size={14} /> : <ChevronDown size={14} />}
        </button>
        <span className="html-label">HTML</span>
        {collapsed && <span className="html-meta">{lines} 行</span>}
        <span style={{ flex: 1 }} />
        {!collapsed && (
          <button
            className="html-btn"
            title="重新运行"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => setRun((r) => r + 1)}
          >
            <RotateCw size={14} />
          </button>
        )}
        <button className="html-btn" title="放大" onMouseDown={(e) => e.preventDefault()} onClick={() => setZoom(true)}>
          <Maximize2 size={14} />
        </button>
        {editing ? (
          <button className="html-btn text" onMouseDown={(e) => e.preventDefault()} onClick={finish}>
            <Check size={14} /> 完成
          </button>
        ) : (
          <button
            className="html-btn text"
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              if (collapsed) updateAttributes({ collapsed: false });
              setEditing(true);
            }}
          >
            <Code2 size={14} /> 编辑
          </button>
        )}
      </div>
      {!collapsed && (
        <div className="html-body">
          {editing && (
            <textarea
              className="html-code"
              autoFocus={!!node.attrs.editing}
              spellCheck={false}
              value={draft}
              onChange={(e) => change(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Tab") {
                  e.preventDefault();
                  const el = e.currentTarget;
                  const { selectionStart: a, selectionEnd: b } = el;
                  change(draft.slice(0, a) + "  " + draft.slice(b));
                  requestAnimationFrame(() => el.setSelectionRange(a + 2, a + 2));
                }
                if (e.key === "Escape" || (e.key === "Enter" && (e.metaKey || e.ctrlKey))) {
                  e.preventDefault();
                  finish();
                }
              }}
            />
          )}
          <iframe
            ref={frame}
            key={run}
            className="html-frame"
            title="HTML 预览"
            sandbox="allow-scripts allow-popups allow-forms allow-modals"
            srcDoc={srcDoc}
            style={{ height }}
          />
        </div>
      )}
      {zoom && (
        <div className="html-zoom" onMouseDown={(e) => e.target === e.currentTarget && setZoom(false)}>
          <iframe
            title="HTML 放大预览"
            sandbox="allow-scripts allow-popups allow-forms allow-modals"
            srcDoc={frameDoc(shown, `${key}z`)}
          />
          <ZoomEsc onClose={() => setZoom(false)} />
        </div>
      )}
    </NodeViewWrapper>
  );
}

function ZoomEsc({ onClose }: { onClose: () => void }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [onClose]);
  return null;
}

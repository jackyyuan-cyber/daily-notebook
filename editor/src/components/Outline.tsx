import { useEffect, useState, type RefObject } from "react";
import type { Editor } from "@tiptap/react";

interface Heading {
  pos: number;
  level: number;
  text: string;
}

function readHeadings(editor: Editor): Heading[] {
  const out: Heading[] = [];
  editor.state.doc.descendants((node, pos) => {
    if (node.type.name !== "heading") return true;
    const text = node.textContent.trim();
    if (text) out.push({ pos, level: node.attrs.level as number, text });
    return false;
  });
  return out;
}

const same = (a: Heading[], b: Heading[]) =>
  a.length === b.length && a.every((h, i) => h.pos === b[i]!.pos && h.level === b[i]!.level && h.text === b[i]!.text);

/** How far below the top of the scroller a heading still counts as "current". */
const READ_LINE = 80;

/**
 * The note's headings, to the right of the text. Follows the scroll position
 * and jumps to a heading when clicked.
 */
export function Outline({ editor, scroller }: { editor: Editor | null; scroller: RefObject<HTMLDivElement | null> }) {
  const [headings, setHeadings] = useState<Heading[]>(() => (editor ? readHeadings(editor) : []));
  const [current, setCurrent] = useState(-1);

  useEffect(() => {
    if (!editor) return;
    const update = () =>
      setHeadings((prev) => {
        const next = readHeadings(editor);
        return same(prev, next) ? prev : next;
      });
    update();
    editor.on("update", update);
    return () => {
      editor.off("update", update);
    };
  }, [editor]);

  useEffect(() => {
    const box = scroller.current;
    if (!editor || !box) return;
    let frame = 0;
    const measure = () => {
      frame = 0;
      const top = box.getBoundingClientRect().top + READ_LINE;
      let at = -1;
      headings.forEach((h, i) => {
        const el = editor.view.nodeDOM(h.pos) as HTMLElement | null;
        if (el && el.getBoundingClientRect().top <= top) at = i;
      });
      setCurrent(at);
    };
    const onScroll = () => {
      if (!frame) frame = requestAnimationFrame(measure);
    };
    measure();
    box.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      box.removeEventListener("scroll", onScroll);
      cancelAnimationFrame(frame);
    };
  }, [editor, headings, scroller]);

  const jump = (h: Heading) => {
    const box = scroller.current;
    const el = editor?.view.nodeDOM(h.pos) as HTMLElement | null;
    if (!box || !el) return;
    const y = box.scrollTop + el.getBoundingClientRect().top - box.getBoundingClientRect().top - 24;
    box.scrollTo({ top: Math.max(0, y), behavior: "smooth" });
    el.classList.remove("outline-flash");
    void el.offsetWidth; // restart the animation on a repeat click
    el.classList.add("outline-flash");
    el.addEventListener("animationend", () => el.classList.remove("outline-flash"), { once: true });
  };

  const base = Math.min(...headings.map((h) => h.level));

  return (
    <aside className="outline" aria-label="目录">
      <div className="outline-head">目录</div>
      {headings.length ? (
        <nav className="outline-list">
          {headings.map((h, i) => (
            <button
              key={h.pos}
              className={"outline-item" + (i === current ? " on" : "")}
              style={{ paddingLeft: 8 + (h.level - base) * 12 }}
              title={h.text}
              onClick={() => jump(h)}
            >
              {h.text}
            </button>
          ))}
        </nav>
      ) : (
        <div className="outline-empty" title="用 / 插入标题后显示在这里">
          没有标题
        </div>
      )}
    </aside>
  );
}

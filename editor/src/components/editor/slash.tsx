// "/" command menu: type "/" at the start of a word to insert blocks.
import { Extension, type Editor, type Range } from "@tiptap/core";
import { ReactRenderer } from "@tiptap/react";
import Suggestion, { type SuggestionKeyDownProps, type SuggestionProps } from "@tiptap/suggestion";
import { PluginKey } from "@tiptap/pm/state";
import { longDate, today } from "../../lib/date";
import { pickImages } from "./image";
import { pickVideos } from "./video";
import { HTML_TEMPLATE } from "./html";
import { pickSheets } from "./sheet";
import { pickFiles } from "./files";
import { forwardRef, useEffect, useImperativeHandle, useRef, useState, type ComponentType } from "react";
import {
  FileText,
  Paperclip,
  FileSpreadsheet,
  Film,
  FileCode2,
  MonitorPlay,
  Image as ImageIcon,
  CalendarDays,
  Clock,
  Table2,
  Code2,
  Heading1,
  Heading2,
  Heading3,
  List,
  ListChecks,
  ListOrdered,
  Minus,
  Pilcrow,
  Quote,
} from "lucide-react";

interface SlashItem {
  title: string;
  hint: string;
  keywords: string;
  icon: ComponentType<{ size?: number }>;
  run: (editor: Editor, range: Range) => void;
}

const chain = (e: Editor, r: Range) => e.chain().focus().deleteRange(r);

const ITEMS: SlashItem[] = [
  {
    title: "正文",
    hint: "",
    keywords: "text paragraph zhengwen p",
    icon: Pilcrow,
    run: (e, r) => chain(e, r).setParagraph().run(),
  },
  {
    title: "一级标题",
    hint: "#",
    keywords: "h1 heading biaoti",
    icon: Heading1,
    run: (e, r) => chain(e, r).setHeading({ level: 1 }).run(),
  },
  {
    title: "二级标题",
    hint: "##",
    keywords: "h2 heading biaoti",
    icon: Heading2,
    run: (e, r) => chain(e, r).setHeading({ level: 2 }).run(),
  },
  {
    title: "三级标题",
    hint: "###",
    keywords: "h3 heading biaoti",
    icon: Heading3,
    run: (e, r) => chain(e, r).setHeading({ level: 3 }).run(),
  },
  {
    title: "待办清单",
    hint: "[ ]",
    keywords: "todo task check daiban",
    icon: ListChecks,
    run: (e, r) => chain(e, r).toggleTaskList().run(),
  },
  {
    title: "无序列表",
    hint: "-",
    keywords: "bullet list ul liebiao",
    icon: List,
    run: (e, r) => chain(e, r).toggleBulletList().run(),
  },
  {
    title: "有序列表",
    hint: "1.",
    keywords: "ordered number list ol liebiao",
    icon: ListOrdered,
    run: (e, r) => chain(e, r).toggleOrderedList().run(),
  },
  {
    title: "引用",
    hint: ">",
    keywords: "quote blockquote yinyong",
    icon: Quote,
    run: (e, r) => chain(e, r).toggleBlockquote().run(),
  },
  {
    title: "代码块",
    hint: "```",
    keywords: "code block daima",
    icon: Code2,
    run: (e, r) => chain(e, r).toggleCodeBlock().run(),
  },
  {
    title: "图片",
    hint: "",
    keywords: "image picture photo tupian zhaopian",
    icon: ImageIcon,
    run: (e, r) => {
      chain(e, r).run();
      pickImages(e);
    },
  },
  {
    title: "视频",
    hint: "",
    keywords: "video shipin movie mp4 file",
    icon: Film,
    run: (e, r) => {
      chain(e, r).run();
      pickVideos(e);
    },
  },
  {
    title: "视频链接",
    hint: "B 站 / YouTube",
    keywords: "video link shipin lianjie bilibili youtube embed",
    icon: MonitorPlay,
    run: (e, r) => chain(e, r).insertContent({ type: "video" }).run(),
  },
  {
    title: "Excel",
    hint: "xlsx / csv",
    keywords: "excel xlsx xls csv sheet biaoge dianzibiaoge spreadsheet",
    icon: FileSpreadsheet,
    run: (e, r) => {
      chain(e, r).run();
      pickSheets(e);
    },
  },
  {
    title: "PDF",
    hint: "",
    keywords: "pdf wendang document",
    icon: FileText,
    run: (e, r) => {
      chain(e, r).run();
      pickFiles(e, ".pdf,application/pdf");
    },
  },
  {
    title: "文件",
    hint: "",
    keywords: "file attachment fujian wenjian upload",
    icon: Paperclip,
    run: (e, r) => {
      chain(e, r).run();
      pickFiles(e);
    },
  },
  {
    title: "HTML",
    hint: "",
    keywords: "html web code js css wangye daima",
    icon: FileCode2,
    run: (e, r) =>
      chain(e, r)
        .insertContent({ type: "htmlBlock", attrs: { code: HTML_TEMPLATE, editing: true } })
        .run(),
  },
  {
    title: "表格",
    hint: "3×3",
    keywords: "table biaoge grid",
    icon: Table2,
    run: (e, r) => chain(e, r).insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(),
  },
  {
    title: "今天日期",
    hint: "",
    keywords: "date today riqi jintian",
    icon: CalendarDays,
    run: (e, r) =>
      chain(e, r)
        .insertContent(longDate(today()) + " ")
        .run(),
  },
  {
    title: "当前时间",
    hint: "",
    keywords: "time now shijian",
    icon: Clock,
    run: (e, r) => {
      const d = new Date();
      const hm = `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
      chain(e, r)
        .insertContent(hm + " ")
        .run();
    },
  },
  {
    title: "分割线",
    hint: "---",
    keywords: "divider hr rule fengexian",
    icon: Minus,
    run: (e, r) => chain(e, r).setHorizontalRule().run(),
  },
];

interface MenuHandle {
  onKeyDown(props: SuggestionKeyDownProps): boolean;
}

type MenuProps = SuggestionProps<SlashItem, SlashItem>;

const SlashMenu = forwardRef<MenuHandle, MenuProps>(function SlashMenu(props, ref) {
  const [index, setIndex] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  useEffect(() => setIndex(0), [props.items]);
  useEffect(() => {
    listRef.current?.querySelector(".menu-item.active")?.scrollIntoView({ block: "nearest" });
  }, [index]);

  useImperativeHandle(ref, () => ({
    onKeyDown: ({ event }) => {
      const n = props.items.length;
      if (!n) return false;
      if (event.key === "ArrowDown") {
        setIndex((i) => (i + 1) % n);
        return true;
      }
      if (event.key === "ArrowUp") {
        setIndex((i) => (i + n - 1) % n);
        return true;
      }
      if (event.key === "Enter" || event.key === "Tab") {
        const item = props.items[index];
        if (item) props.command(item);
        return true;
      }
      return false;
    },
  }));

  const rect = props.clientRect?.();
  if (!rect || !props.items.length) return null;
  const top =
    rect.bottom + 6 + 320 > window.innerHeight
      ? rect.top - 6 - Math.min(320, props.items.length * 32 + 8)
      : rect.bottom + 6;

  return (
    <div className="menu slash-menu" style={{ left: rect.left, top }} ref={listRef}>
      {props.items.map((item, i) => (
        <button
          key={item.title}
          className={"menu-item" + (i === index ? " active" : "")}
          onMouseEnter={() => setIndex(i)}
          onMouseDown={(e) => {
            e.preventDefault();
            props.command(item);
          }}
        >
          <item.icon size={15} />
          {item.title}
          {item.hint && <span className="menu-hint">{item.hint}</span>}
        </button>
      ))}
    </div>
  );
});

export const SlashCommand = Extension.create({
  name: "slashCommand",
  addProseMirrorPlugins() {
    return [
      Suggestion<SlashItem, SlashItem>({
        editor: this.editor,
        pluginKey: new PluginKey("slashCommand"),
        char: "/",
        startOfLine: false,
        allow: ({ state, range }) => {
          // Not inside code blocks.
          const $from = state.doc.resolve(range.from);
          return $from.parent.type.name !== "codeBlock";
        },
        items: ({ query }) => {
          // Pinyin is often typed run together ("shipinlianjie"): ignore spaces.
          const q = query.toLowerCase().replace(/\s+/g, "");
          if (!q) return ITEMS;
          return ITEMS.filter(
            (i) => i.title.toLowerCase().replace(/\s+/g, "").includes(q) || i.keywords.replace(/\s+/g, "").includes(q),
          );
        },
        command: ({ editor, range, props }) => props.run(editor, range),
        render: () => {
          let renderer: ReactRenderer<MenuHandle, MenuProps> | undefined;
          return {
            onStart: (props) => {
              renderer = new ReactRenderer(SlashMenu, { props, editor: props.editor });
              document.body.appendChild(renderer.element);
            },
            onUpdate: (props) => renderer?.updateProps(props),
            onKeyDown: (props) => {
              if (props.event.key === "Escape") {
                renderer?.destroy();
                renderer?.element.remove();
                renderer = undefined;
                return true;
              }
              return renderer?.ref?.onKeyDown(props) ?? false;
            },
            onExit: () => {
              renderer?.destroy();
              renderer?.element.remove();
              renderer = undefined;
            },
          };
        },
      }),
    ];
  },
});

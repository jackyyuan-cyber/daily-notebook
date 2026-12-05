import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { CalendarDays, ChevronRight, CircleCheck, FileText, Search, Wallet, type LucideIcon } from "lucide-react";
import * as repo from "../db/repo";
import { tabKey, useUI, type Tab } from "../store/ui";
import { friendlyDate, monthOf, parseDay } from "../lib/date";
import { COMMANDS, matchCommand, recentCommands, runCommand } from "../commands";
import { tabLabel, useTabTitles } from "./TabBar";
import { fullLabel, keysNamed } from "../features/ledger/categories";
import { CatIcon } from "../features/ledger/CatIcon";

const ICONS = { note: FileText, journal: CalendarDays, todo: CircleCheck, transaction: Wallet };
const TYPE_LABEL = { note: "笔记", journal: "日记", todo: "待办", transaction: "账目" };

function highlight(text: string, q: string) {
  if (!q) return text;
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  if (i < 0) return text;
  return (
    <>
      {text.slice(0, i)}
      <mark>{text.slice(i, i + q.length)}</mark>
      {text.slice(i + q.length)}
    </>
  );
}

interface Item {
  key: string;
  group: string;
  icon: LucideIcon;
  /** Drawn instead of `icon`, e.g. a transaction's colored category icon. */
  glyph?: ReactNode;
  title: ReactNode;
  sub?: ReactNode;
  right?: ReactNode;
  run(): void;
  /** ⌘↵: open in the split pane instead. */
  runSplit?(): void;
}

/**
 * ⌘K: search everything, or type ">" for commands. Opened for the split
 * pane, it only offers documents and opens the pick on the right.
 */
export function SearchPalette() {
  const ui = useUI();
  const [q, setQ] = useState(ui.searchSeed);
  const [hits, setHits] = useState<repo.SearchHit[]>([]);
  const [index, setIndex] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  const forSplit = ui.searchTarget === "split";
  const cmdMode = !forSplit && q.startsWith(">");
  const query = (cmdMode ? q.slice(1) : q).trim();
  const titles = useTabTitles(ui.tabs);

  useEffect(() => {
    if (cmdMode || !query) return setHits([]);
    const t = setTimeout(() => void repo.search(query, keysNamed(query), fullLabel).then(setHits), 100);
    return () => clearTimeout(t);
  }, [query, cmdMode]);

  useEffect(() => setIndex(0), [q, hits]);

  useEffect(() => {
    listRef.current?.querySelector(".palette-hit.active")?.scrollIntoView({ block: "nearest" });
  }, [index]);

  const close = () => ui.setSearchOpen(false);

  const openDoc = (t: Tab, where: "main" | "split") => {
    const s = useUI.getState();
    if (where === "split") return s.openSplit(t);
    if (t.kind === "note") {
      s.showNotes({});
      s.openNote(t.id);
    } else s.openJournal(t.date);
  };

  const items = useMemo<Item[]>(() => {
    const out: Item[] = [];
    const docItem = (t: Tab, group: string, title: ReactNode, sub?: ReactNode, right?: ReactNode): Item => ({
      key: group + tabKey(t),
      group,
      icon: t.kind === "note" ? FileText : CalendarDays,
      title,
      sub,
      right,
      run: () => openDoc(t, forSplit ? "split" : "main"),
      runSplit: () => openDoc(t, "split"),
    });
    const cmdItem = (id: string, group: string): Item | null => {
      const c = COMMANDS.find((x) => x.id === id);
      if (!c || (c.when && !c.when())) return null;
      return {
        key: group + c.id,
        group,
        icon: c.icon,
        title: highlight(c.label, query),
        right: c.keys && <kbd>{c.keys}</kbd>,
        run: () => runCommand(c.id),
      };
    };

    if (cmdMode) {
      const recent = recentCommands();
      const list = COMMANDS.filter((c) => (!c.when || c.when()) && matchCommand(c, query));
      if (!query) list.sort((a, b) => rank(recent, a.id) - rank(recent, b.id));
      for (const c of list) out.push(cmdItem(c.id, "命令")!);
      return out;
    }

    if (!query) {
      const s = useUI.getState();
      s.tabs.forEach((t, i) => {
        if (i !== s.tab || forSplit) out.push(docItem(t, "标签页", tabLabel(t, titles), undefined, i < 9 && <kbd>⌘{i + 1}</kbd>));
      });
      if (!forSplit) for (const id of recentCommands().slice(0, 4)) {
        const it = cmdItem(id, "最近使用");
        if (it) out.push(it);
      }
      return out;
    }

    const day = parseDay(query);
    if (day) out.push(docItem({ kind: "journal", date: day }, "跳转", `${friendlyDate(day)}的日记`, undefined, day));

    for (const h of hits) {
      if (forSplit && (h.type === "todo" || h.type === "transaction")) continue;
      const Icon = ICONS[h.type];
      const title = h.type === "journal" ? `${friendlyDate(h.date!)}的日记` : h.title || "无标题";
      const right = (
        <>
          {TYPE_LABEL[h.type]}
          {h.date && h.type !== "journal" ? ` · ${friendlyDate(h.date)}` : ""}
        </>
      );
      const sub = h.snippet && highlight(h.snippet, query);
      if (h.type === "note" || h.type === "journal") {
        const t: Tab = h.type === "note" ? { kind: "note", id: h.id } : { kind: "journal", date: h.date! };
        out.push({ ...docItem(t, "内容", highlight(title, query), sub, right), icon: Icon });
        continue;
      }
      out.push({
        key: h.type + h.id,
        group: "内容",
        icon: Icon,
        glyph: h.category ? <CatIcon cat={h.category} size="sm" /> : undefined,
        title: highlight(title, query),
        sub,
        right,
        run: () => {
          const s = useUI.getState();
          if (h.type === "todo") {
            s.go("todos");
            s.setTodoFilter("all");
            s.openTodo(h.id);
          } else {
            s.go("ledger");
            s.setLedgerMonth(monthOf(h.date!));
            s.openTx(h.id);
          }
        },
      });
    }

    if (!forSplit) {
      for (const c of COMMANDS.filter((c) => (!c.when || c.when()) && matchCommand(c, query)).slice(0, 3)) {
        out.push(cmdItem(c.id, "命令")!);
      }
    }
    return out;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cmdMode, query, hits, forSplit, titles]);

  const pick = (it: Item, split: boolean) => {
    close();
    if (split && it.runSplit) it.runSplit();
    else it.run();
  };

  const placeholder = forSplit ? "搜索笔记、日记或日期" : "搜索或输入 > 执行命令";
  let lastGroup = "";

  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div className="palette">
        <div className="palette-input">
          {cmdMode ? <ChevronRight size={18} className="palette-mode" /> : <Search size={17} />}
          <input
            autoFocus
            placeholder={placeholder}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.nativeEvent.isComposing) return;
              if (e.key === "Escape") close();
              if (e.key === "Backspace" && q === ">") setQ("");
              if (e.key === "ArrowDown" || (e.ctrlKey && e.key === "n")) {
                e.preventDefault();
                setIndex((i) => Math.min(i + 1, items.length - 1));
              }
              if (e.key === "ArrowUp" || (e.ctrlKey && e.key === "p")) {
                e.preventDefault();
                setIndex((i) => Math.max(i - 1, 0));
              }
              if (e.key === "Enter" && items[index]) {
                e.preventDefault();
                pick(items[index]!, e.metaKey || e.ctrlKey);
              }
            }}
          />
          {forSplit && <span className="palette-badge">右侧</span>}
        </div>
        <div className="scroll" ref={listRef}>
          {items.map((it, i) => {
            const head = it.group !== lastGroup ? it.group : null;
            lastGroup = it.group;
            return (
              <div key={it.key}>
                {head && <div className="palette-group">{head}</div>}
                <button
                  className={"palette-hit" + (i === index ? " active" : "")}
                  onMouseMove={() => i !== index && setIndex(i)}
                  onClick={(e) => pick(it, e.metaKey || e.ctrlKey)}
                >
                  {it.glyph ?? (
                    <span className="palette-ico">
                      <it.icon size={15} />
                    </span>
                  )}
                  <div className="palette-text">
                    <div className="t">{it.title}</div>
                    {it.sub && <div className="s">{it.sub}</div>}
                  </div>
                  {it.right && <span className="d">{it.right}</span>}
                </button>
              </div>
            );
          })}
          {!items.length && (query || cmdMode) && (
            <div className="palette-empty">{cmdMode ? "没有匹配的命令" : `没有找到「${query}」`}</div>
          )}
        </div>
        <div className="palette-footer">
          <span>
            <kbd>↵</kbd> 打开
          </span>
          {!cmdMode && !forSplit && (
            <span>
              <kbd>⌘↵</kbd> 右侧打开
            </span>
          )}
          {!forSplit && !cmdMode && (
            <span>
              <kbd>&gt;</kbd> 命令
            </span>
          )}
        </div>
      </div>
    </div>
  );
}

const rank = (recent: string[], id: string) => {
  const i = recent.indexOf(id);
  return i < 0 ? 99 : i;
};

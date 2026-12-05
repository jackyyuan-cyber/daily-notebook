import { useRef, useState } from "react";
import { CalendarDays, FileText, X } from "lucide-react";
import { tabKey, useUI, type Tab } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { friendlyDate, today } from "../lib/date";

/** Titles for every open note tab, refreshed after each write. */
export function useTabTitles(tabs: (Tab | null)[]) {
  const ids = tabs.flatMap((t) => (t?.kind === "note" ? [t.id] : []));
  return useAsync(() => repo.noteTitles(ids), [ids.join(",")], new Map<string, { title: string; deleted: boolean }>());
}

export function tabLabel(t: Tab, titles: Map<string, { title: string }>) {
  if (t.kind === "journal") return t.date === today() ? "今天" : friendlyDate(t.date);
  return titles.get(t.id)?.title || "无标题";
}

/**
 * Open documents across notes and journal. ⌘1–9 jump, ⌘W closes, drag to
 * reorder, middle-click closes.
 */
export function TabBar() {
  const { tabs, tab, section, activateTab, closeTab, moveTab } = useUI();
  const titles = useTabTitles(tabs);
  const drag = useRef<number | null>(null);
  const [over, setOver] = useState<number | null>(null);

  return (
    <div className="tabbar" role="tablist">
      {tabs.map((t, i) => {
        const Icon = t.kind === "note" ? FileText : CalendarDays;
        // The active tab only lights up in its own section.
        const on = i === tab && (t.kind === "note") === (section === "notes");
        return (
          <div
            key={tabKey(t)}
            role="tab"
            aria-selected={on}
            className={"doc-tab" + (on ? " on" : "") + (over === i ? " over" : "")}
            title={i < 9 ? `${tabLabel(t, titles)}  ⌘${i + 1}` : tabLabel(t, titles)}
            draggable
            onMouseDown={(e) => {
              if (e.button === 1) {
                e.preventDefault();
                closeTab(i);
              }
            }}
            onClick={() => activateTab(i)}
            onDragStart={(e) => {
              drag.current = i;
              e.dataTransfer.effectAllowed = "move";
              e.dataTransfer.setData("text/plain", tabLabel(t, titles));
            }}
            onDragOver={(e) => {
              if (drag.current === null) return;
              e.preventDefault();
              setOver(i);
            }}
            onDragLeave={() => setOver((o) => (o === i ? null : o))}
            onDrop={(e) => {
              e.preventDefault();
              if (drag.current !== null) moveTab(drag.current, i);
              drag.current = null;
              setOver(null);
            }}
            onDragEnd={() => {
              drag.current = null;
              setOver(null);
            }}
          >
            <Icon size={13} />
            <span className="doc-tab-name">{tabLabel(t, titles)}</span>
            <button
              className="doc-tab-x"
              title="关闭  ⌘W"
              onClick={(e) => {
                e.stopPropagation();
                closeTab(i);
              }}
            >
              <X size={12} />
            </button>
          </div>
        );
      })}
      <div className="tabbar-fill" />
    </div>
  );
}

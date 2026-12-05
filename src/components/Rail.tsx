import { useState } from "react";
import { BookOpen, CalendarDays, CircleCheck, Monitor, Moon, Search, Settings, Sun, Trash2, Wallet } from "lucide-react";
import { useUI, type Section, type ThemePref } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { NOTE_DRAG_TYPE, trashNoteWithUndo } from "../features/notes/Notes";

export const THEME_NEXT: Record<ThemePref, ThemePref> = { system: "light", light: "dark", dark: "system" };
export const THEME_ICON = { system: Monitor, light: Sun, dark: Moon };
export const THEME_LABEL = { system: "跟随系统", light: "浅色", dark: "深色" };

const MODULES: { section: Section; label: string; Icon: typeof BookOpen; keys: string }[] = [
  { section: "journal", label: "日记", Icon: CalendarDays, keys: "G D" },
  { section: "notes", label: "笔记", Icon: BookOpen, keys: "G N" },
  { section: "todos", label: "待办", Icon: CircleCheck, keys: "G T" },
  { section: "ledger", label: "记账", Icon: Wallet, keys: "G L" },
];

/** The 44px strip of module icons on the far left. */
export function Rail() {
  const ui = useUI();
  const counts = useAsync(repo.counts, [], { notes: 0, todos: 0, trash: 0 });
  const [dropping, setDropping] = useState(false);
  const ThemeIcon = THEME_ICON[ui.theme];

  return (
    <nav className="rail" aria-label="模块">
      {MODULES.map(({ section, label, Icon, keys }) => (
        <button
          key={section}
          className={"rail-btn" + (ui.section === section ? " on" : "")}
          title={`${label}  ${keys}`}
          aria-label={label}
          onClick={() => (section === "notes" ? ui.showNotes({ folderId: ui.folderId, tag: ui.tag }) : ui.go(section))}
        >
          <Icon size={18} strokeWidth={1.6} />
          {section === "todos" && counts.todos > 0 && <span className="rail-badge">{counts.todos}</span>}
        </button>
      ))}
      <div className="rail-spacer" />
      <button className="rail-btn" title="搜索与命令  ⌘K" aria-label="搜索" onClick={() => ui.setSearchOpen(true)}>
        <Search size={17} strokeWidth={1.6} />
      </button>
      <button
        className={"rail-btn" + (ui.section === "trash" ? " on" : "") + (dropping ? " drop" : "")}
        title="回收站  G R（可把笔记拖到这里）"
        aria-label="回收站"
        onClick={() => ui.go("trash")}
        onDragOver={(e) => {
          if (!e.dataTransfer.types.includes(NOTE_DRAG_TYPE)) return;
          e.preventDefault();
          setDropping(true);
        }}
        onDragLeave={() => setDropping(false)}
        onDrop={(e) => {
          setDropping(false);
          const id = e.dataTransfer.getData(NOTE_DRAG_TYPE);
          if (id) void trashNoteWithUndo(id);
        }}
      >
        <Trash2 size={17} strokeWidth={1.6} />
      </button>
      <button
        className="rail-btn"
        title={`外观：${THEME_LABEL[ui.theme]}  ⌘⇧D`}
        aria-label="切换外观"
        onClick={() => ui.setTheme(THEME_NEXT[ui.theme])}
      >
        <ThemeIcon size={17} strokeWidth={1.6} />
      </button>
      <button
        className={"rail-btn" + (ui.settings ? " on" : "")}
        title="设置  ⌘,"
        aria-label="设置"
        onClick={() => ui.openSettings("general")}
      >
        <Settings size={17} strokeWidth={1.6} />
      </button>
    </nav>
  );
}

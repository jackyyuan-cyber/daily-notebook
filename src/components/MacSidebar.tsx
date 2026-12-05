import { useState } from "react";
import { CalendarDays, CircleCheck, Hash, Keyboard, PanelLeft, Search, Settings, Trash2, Wallet } from "lucide-react";
import { useUI, type Section, type ThemePref } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { NOTE_DRAG_TYPE, trashNoteWithUndo } from "../features/notes/Notes";
import { FolderNav } from "./FolderNav";
import { SyncStatus, UpdateBadge } from "./StatusBar";
import { THEME_ICON, THEME_LABEL, THEME_NEXT } from "./Rail";
import { envLabel, useEnv } from "../lib/env";

/** The modules but notes, whose entry is the folder list's 全部笔记. */
const MODULES: { section: Section; label: string; Icon: typeof CalendarDays; keys: string }[] = [
  { section: "journal", label: "日记", Icon: CalendarDays, keys: "G D" },
  { section: "todos", label: "待办", Icon: CircleCheck, keys: "G T" },
  { section: "ledger", label: "记账", Icon: Wallet, keys: "G L" },
];

/**
 * The macOS layout's source list, under the traffic lights and over the
 * window's sidebar material: what the console splits between its rail, its
 * title bar, the notes panel's folders and the status bar.
 */
export function MacSidebar() {
  const ui = useUI();
  const counts = useAsync(repo.counts, [], { notes: 0, todos: 0, trash: 0 });
  const tags = useAsync(repo.listTags, [], []);
  const [dropping, setDropping] = useState(false);
  const env = useEnv((s) => s.env);
  const label = envLabel(env);
  const ThemeIcon = THEME_ICON[ui.theme as ThemePref];

  return (
    <aside className="mac-side" aria-label="边栏">
      <div className="mac-side-top">
        <div className="spacer" />
        <button className="icon-btn sm" title="隐藏边栏和列表  ⌘\" onClick={ui.togglePanel}>
          <PanelLeft size={15} />
        </button>
      </div>
      <button className="mac-search" onClick={() => ui.setSearchOpen(true)} title="搜索或输入 > 执行命令">
        <Search size={14} />
        <span>搜索</span>
        <kbd>⌘K</kbd>
      </button>
      <div className="mac-side-scroll">
        <nav aria-label="模块">
          {MODULES.map(({ section, label, Icon, keys }) => (
            <button
              key={section}
              className={"nav-item" + (ui.section === section ? " active" : "")}
              title={`${label}  ${keys}`}
              onClick={() => ui.go(section)}
            >
              <Icon size={16} />
              <span className="nav-label">{label}</span>
              {section === "todos" && counts.todos > 0 && <span className="count">{counts.todos}</span>}
            </button>
          ))}
        </nav>
        {/* Notes: 全部笔记 (G N) and the folders; their tags come last, as rows. */}
        <FolderNav tags={false} />
        <button
          className={"nav-item mac-trash" + (ui.section === "trash" ? " active" : "") + (dropping ? " drop" : "")}
          title="回收站  G R（可把笔记拖到这里）"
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
          <Trash2 size={16} />
          <span className="nav-label">回收站</span>
          <span className="count">{counts.trash || ""}</span>
        </button>
        {tags.length > 0 && (
          <div className="mac-tags">
            <div className="nav-group-header">标签</div>
            {tags.map((t) => (
              <button
                key={t.tag}
                className={"nav-item" + (ui.section === "notes" && ui.tag === t.tag ? " active" : "")}
                title={`#${t.tag}`}
                onClick={() => ui.showNotes(ui.tag === t.tag ? {} : { tag: t.tag })}
              >
                <Hash size={16} />
                <span className="nav-label">{t.tag}</span>
              </button>
            ))}
          </div>
        )}
      </div>
      <div className="mac-side-foot">
        <div className="mac-side-status">
          {label && (
            <span className={"env-chip " + env!.kind} title={`数据目录：${env!.dataDir}`}>
              {label}
            </span>
          )}
          <UpdateBadge />
        </div>
        <div className="mac-side-tools">
          <SyncStatus />
          <div className="spacer" />
          <button
            className="icon-btn sm"
            title={`外观：${THEME_LABEL[ui.theme]}  ⌘⇧D`}
            aria-label="切换外观"
            onClick={() => ui.setTheme(THEME_NEXT[ui.theme])}
          >
            <ThemeIcon size={15} />
          </button>
          <button className="icon-btn sm" title="快捷键" aria-label="快捷键" onClick={() => ui.openSettings("shortcuts")}>
            <Keyboard size={15} />
          </button>
          <button
            className={"icon-btn sm" + (ui.settings ? " on" : "")}
            title="设置  ⌘,"
            aria-label="设置"
            onClick={() => ui.openSettings("general")}
          >
            <Settings size={15} />
          </button>
        </div>
      </div>
    </aside>
  );
}

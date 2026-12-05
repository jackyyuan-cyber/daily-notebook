import { Columns2, Folder, Maximize2, PanelLeft, Search } from "lucide-react";
import { useUI, type Tab } from "../store/ui";
import { useAsync } from "../lib/useAsync";
import * as repo from "../db/repo";
import { EMPTY_TREE, pathLabel } from "../lib/folderTree";
import { longDate } from "../lib/date";
import { useCrumbs } from "./TitleBar";

/** The document's word count and save state, as the status bar has them. */
export function DocState() {
  const doc = useUI((s) => s.doc);
  if (!doc) return null;
  return (
    <span className="doc-state">
      {doc.words} 字 · {doc.saving ? "保存中…" : "已保存"}
    </span>
  );
}

/** Split and focus, the console title bar's buttons for documents. */
export function DocViewButtons() {
  const { split, openSplit, setSearchOpen, setFocus } = useUI();
  return (
    <>
      <button
        className={"icon-btn sm" + (split ? " on" : "")}
        title="分屏  ⌥⌘\（列表里 ⌥ 点击在右侧打开）"
        onClick={() => (split ? openSplit(null) : setSearchOpen(true, "", "split"))}
      >
        <Columns2 size={15} />
      </button>
      <button className="icon-btn sm" title="专注模式  ⌘." onClick={() => setFocus(true)}>
        <Maximize2 size={14} />
      </button>
    </>
  );
}

/** The search field the 邮件 and 液态玻璃 toolbars keep in view. */
export function SearchField({ label = "搜索" }: { label?: string }) {
  const setSearchOpen = useUI((s) => s.setSearchOpen);
  return (
    <button className="search-field" onClick={() => setSearchOpen(true)} title="搜索或输入 > 执行命令">
      <Search size={14} />
      <span>{label}</span>
      <kbd>⌘K</kbd>
    </button>
  );
}

/**
 * The 邮件 layout's toolbar, across everything right of the sidebar: the
 * list's own header over the list (moved here through `slot`), then the
 * page's view buttons and search.
 */
export function MailToolbar({ slot }: { slot: (el: HTMLDivElement | null) => void }) {
  const { section, panelCollapsed, togglePanel } = useUI();
  const docs = section === "notes" || section === "journal";
  return (
    <header className="mail-bar">
      {panelCollapsed && (
        <button className="icon-btn sm mail-reveal" title="显示边栏和列表  ⌘\" onClick={togglePanel}>
          <PanelLeft size={15} />
        </button>
      )}
      <div className="mail-bar-list" ref={slot} />
      <div className="mail-bar-main">
        {panelCollapsed && <MailCrumbs />}
        <div className="spacer" />
        {docs && <DocViewButtons />}
        <SearchField label="搜索全部内容" />
      </div>
    </header>
  );
}

/** With the list hidden, the toolbar still says where you are. */
function MailCrumbs() {
  const crumbs = useCrumbs();
  return (
    <div className="crumbs">
      {crumbs.map((c, i) => (
        <span key={i} className={i === crumbs.length - 1 ? "last" : ""}>
          {c}
        </span>
      ))}
    </div>
  );
}

/** The 邮件 layout's path bar under the page: where the document lives, its words, its state. */
export function MailPathBar({ shown }: { shown: Tab | undefined }) {
  const folders = useAsync(repo.listFolders, [], EMPTY_TREE);
  const noteId = shown?.kind === "note" ? shown.id : null;
  const note = useAsync(async () => (noteId ? await repo.getNote(noteId) : undefined), [noteId], undefined);
  let place = "";
  if (shown?.kind === "journal") place = `日记 / ${longDate(shown.date)}`;
  if (shown?.kind === "note" && note?.id === noteId) {
    const f = note.folder_id ? folders.byId.get(note.folder_id) : undefined;
    place = f ? `笔记 / ${pathLabel(f)}` : "笔记 / 未归档";
  }
  return (
    <footer className="mail-path">
      {place && (
        <span className="mail-path-place">
          <Folder size={12} />
          <span className="mail-path-text">{place}</span>
        </span>
      )}
      <div className="spacer" />
      <DocState />
    </footer>
  );
}

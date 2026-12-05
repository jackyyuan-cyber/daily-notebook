import { useEffect, useState, type ReactNode } from "react";
import { isMyGo } from "mygo-runtime";
import { events } from "./mygo";
import { isMacLayout, useUI } from "./store/ui";
import { runCommand } from "./commands";
import { Rail } from "./components/Rail";
import { MacSidebar } from "./components/MacSidebar";
import { MailToolbar } from "./components/MacBars";
import { HeaderSlot } from "./components/common";
import { PanelLeft } from "lucide-react";
import { TitleBar } from "./components/TitleBar";
import { StatusBar } from "./components/StatusBar";
import { SearchPalette } from "./components/SearchPalette";
import { NoteList } from "./features/notes/Notes";
import { TrashDetail, TrashList } from "./features/notes/Trash";
import { JournalList } from "./features/journal/Journal";
import { DocArea } from "./features/DocArea";
import { TodoDetail, TodoFilters, TodoTable } from "./features/todos/Todos";
import { LedgerDetail, LedgerList } from "./features/ledger/Ledger";
import { QuickTx } from "./features/ledger/QuickTx";
import { Settings } from "./components/Settings";
import { loadQuickShortcut } from "./lib/quickShortcut";
import { Toaster } from "./components/Toast";
import { MarkdownChoice } from "./components/editor/mdChoice";
import { isTyping } from "./components/common";
import { startSync } from "./sync/service";
import { startShareSync } from "./share/service";
import { startUpdates } from "./lib/updates";
import { loadEnv } from "./lib/env";
import { captureToJournal } from "./features/journal/quick";
import { Resizer } from "./components/Resizer";

// Shortcuts for the browser preview; inside the app the native menu owns them.
// The browser keeps some ⌘ keys for itself: ⌃ works for all of these too.
const KEYS: Record<string, string> = {
  n: "new-note",
  j: "today",
  k: "search",
  p: "commands",
  w: "close-tab",
  ".": "focus",
  "\\": "toggle-sidebar",
  "alt+\\": "split",
  "alt+s": "sync",
  ",": "settings",
  "shift+t": "new-todo",
  "shift+l": "new-transaction",
  "shift+d": "toggle-theme",
  ...Object.fromEntries(Array.from({ length: 9 }, (_, i) => [String(i + 1), `tab-${i + 1}`])),
};

/** "G" then a letter jumps between modules (listed in the rail's tooltips and the palette). */
const GO: Record<string, string> = { d: "go-journal", n: "go-notes", t: "go-todos", l: "go-ledger", r: "go-trash" };

export function App() {
  const section = useUI((s) => s.section);
  const searchOpen = useUI((s) => s.searchOpen);
  const quickTxOpen = useUI((s) => s.quickTxOpen);
  const focus = useUI((s) => s.focus);
  const panelCollapsed = useUI((s) => s.panelCollapsed);
  const theme = useUI((s) => s.theme);
  const settingsOpen = useUI((s) => s.settings !== null);
  const layout = useUI((s) => s.layout);
  const mac = isMacLayout(layout);
  const [slot, setSlot] = useState<HTMLDivElement | null>(null);

  useEffect(() => {
    void startSync();
    void startShareSync();
    void loadQuickShortcut();
    void startUpdates();
    void loadEnv();
  }, []);

  useEffect(() => {
    useUI.getState().setTheme(theme);
    useUI.getState().setLayout(layout);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const off = isMyGo() ? events.command.on(runCommand) : undefined;
    const offQuick = isMyGo() ? events.quickNote.on((text) => void captureToJournal(text)) : undefined;
    let gAt = 0;
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      // Esc leaves focus mode when nothing else wants it.
      if (e.key === "Escape" && useUI.getState().focus && !document.querySelector(".overlay, .menu")) {
        useUI.getState().setFocus(false);
        return;
      }
      if (!e.metaKey && !e.ctrlKey && !e.altKey && !isTyping(e.target) && !document.querySelector(".overlay")) {
        const k = e.key.toLowerCase();
        if (k === "g" && !e.shiftKey) {
          gAt = Date.now();
          return;
        }
        if (Date.now() - gAt < 1000 && GO[k]) {
          gAt = 0;
          // Captured first, so the todo table's own D / N / T never see it.
          e.preventDefault();
          e.stopImmediatePropagation();
          return runCommand(GO[k]);
        }
      }
      if (isMyGo() || (!e.metaKey && !e.ctrlKey)) return;
      const k = (e.altKey ? "alt+" : "") + (e.shiftKey ? "shift+" : "") + (e.code === "Backslash" ? "\\" : e.key.toLowerCase());
      const cmd = KEYS[k];
      if (cmd) {
        e.preventDefault();
        runCommand(cmd);
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => {
      off?.();
      offQuick?.();
      window.removeEventListener("keydown", onKey, true);
    };
  }, []);

  const docs = section === "notes" || section === "journal";

  const list: ReactNode = (
    <>
      {section === "journal" && <JournalList />}
      {section === "notes" && <NoteList />}
      {section === "todos" && <TodoFilters />}
      {section === "ledger" && <LedgerList />}
      {section === "trash" && <TrashList />}
    </>
  );
  const pages: ReactNode = (
    <>
      {docs && <DocArea />}
      {section === "todos" && (
        <>
          <TodoTable />
          <TodoDetail />
        </>
      )}
      {section === "ledger" && <LedgerDetail />}
      {section === "trash" && <TrashDetail />}
    </>
  );

  // Every layout's list keeps one width, dragged at its right edge.
  const listResizer = (
    <Resizer
      axis="x"
      className="list-resizer"
      cssVar="--list-w"
      storageKey="dn-list-w"
      scope={(h) => h.closest(".app")}
      min={200}
      max={() => Math.max(200, Math.min(560, window.innerWidth * 0.45))}
    />
  );

  return (
    <div
      className={
        "app" +
        (mac ? " mac" : "") +
        (layout === "mail" || layout === "glass" ? " " + layout : "") +
        (focus ? " focus" : "") +
        (panelCollapsed ? " panel-off" : "")
      }
    >
      {!mac && <TitleBar />}
      <div className="workspace">
        {!mac ? (
          <Rail />
        ) : layout === "glass" ? (
          <div className="glass-dock">
            <MacSidebar />
          </div>
        ) : (
          <MacSidebar />
        )}
        {mac && (
          <Resizer
            axis="x"
            className="side-resizer"
            cssVar="--mac-side-w"
            storageKey="dn-side-w"
            scope={(h) => h.closest(".app")}
            min={180}
            max={() => 360}
          />
        )}
        {mac && layout !== "mail" && panelCollapsed && !focus && (
          <button className="icon-btn sm mac-reveal" title="显示边栏和列表  ⌘\" onClick={() => useUI.getState().togglePanel()}>
            <PanelLeft size={15} />
          </button>
        )}
        {layout === "mail" ? (
          // 邮件: one toolbar over the list and the page; the list's header moves into it.
          <div className="mail-frame">
            <MailToolbar slot={setSlot} />
            <div className="mail-cols">
              <HeaderSlot.Provider value={slot}>{list}</HeaderSlot.Provider>
              {listResizer}
              {pages}
            </div>
          </div>
        ) : (
          <>
            {list}
            {listResizer}
            {pages}
          </>
        )}
      </div>
      {!mac && <StatusBar />}
      {focus && (
        // Edges that bring the chrome back while the pointer rests on them.
        <>
          <div className="peek peek-left" />
          <div className="peek peek-top" />
          <div className="peek peek-bottom" />
          <button className="focus-exit" onClick={() => useUI.getState().setFocus(false)}>
            退出专注 <kbd>esc</kbd>
          </button>
        </>
      )}
      {searchOpen && <SearchPalette />}
      {quickTxOpen && <QuickTx />}
      {settingsOpen && <Settings />}
      <Toaster />
      <MarkdownChoice />
    </div>
  );
}

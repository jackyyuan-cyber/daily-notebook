import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Shell } from "../mygo";
import type { TodoFilter, TxScope } from "../db/repo";
import { monthOf, today } from "../lib/date";
import { ACCENT_KEY, applyAccent, savedAccent, type Accent } from "../lib/accent";
import { flushSaves } from "../lib/saves";

export type Section = "journal" | "notes" | "todos" | "ledger" | "trash";
export type ThemePref = "system" | "light" | "dark";
/**
 * The window's composition: the 工作台 console, or one of three macOS styles
 * around the same source list: 备忘录 (mac), 邮件 (mail) and 液态玻璃 (glass).
 */
export type LayoutPref = "console" | "mac" | "mail" | "glass";
export const LAYOUTS: LayoutPref[] = ["console", "mac", "mail", "glass"];

/** Every layout but the console puts the source list under the traffic lights. */
export const isMacLayout = (l: LayoutPref) => l !== "console";
export type SettingsPage = "general" | "sync" | "ai" | "share" | "update" | "shortcuts";

/**
 * What the ledger's page shows for the selected trip: its overview (null),
 * its settings, a plan line, or a bill (planId prefills one from the plan).
 */
export type LedgerView = "month" | "trips" | "subs";

export type TripItem =
  | { kind: "edit" }
  | { kind: "plan"; id?: string }
  | { kind: "expense"; id?: string; planId?: string };

/** A document open in the editor area: a note, or one day's journal. */
export type Tab = { kind: "note"; id: string } | { kind: "journal"; date: string };

export const tabKey = (t: Tab) => (t.kind === "note" ? `n:${t.id}` : `j:${t.date}`);
const sameTab = (a: Tab, b: Tab) => tabKey(a) === tabKey(b);

/** Opening a document: in place of the current tab (the default), or in a new one. */
export interface OpenOpts {
  newTab?: boolean;
}

interface UIState {
  section: Section;
  /** Notes filter: a folder id, a tag, or neither for all notes. */
  folderId: string | null;
  tag: string | null;
  /** The note in the active tab, mirrored here for the list's highlight. */
  noteId: string | null;
  /** The day in the journal's active tab. */
  journalDate: string;
  /** Open documents, shared by notes and journal; `tab` indexes the active one. */
  tabs: Tab[];
  tab: number;
  /** A second document shown to the right of the active one. */
  split: Tab | null;
  /** Notes picked with ⌘/⇧-click for a batch action; empty when not batching. */
  selected: string[];
  trashId: string | null;
  todoFilter: TodoFilter | "notes";
  todoId: string | null;
  ledgerMonth: string;
  /** A transaction id, "new" for the add form, or null for the stats view. */
  txId: string | null;
  /** Expense category the ledger's list is narrowed to, from the stats table. */
  ledgerCat: string | null;
  /** Records the monthly ledger counts: all, everyday only, or one trip's. */
  ledgerScope: TxScope;
  /** The ledger by month, trips and other budgeted occasions, or subscriptions. */
  ledgerView: LedgerView;
  /** The trip in view; "new" while creating one. */
  tripId: string | null;
  tripItem: TripItem | null;
  /** The subscription in view (null: the overview; "new" while adding one), and whether it is being edited. */
  subId: string | null;
  subEditing: boolean;
  panelCollapsed: boolean;
  /** The note's heading outline, to the right of the text. */
  outline: boolean;
  /** Note text runs wide instead of the narrow reading column. */
  wideDoc: boolean;
  focus: boolean;
  searchOpen: boolean;
  /** What the palette opens with: "" to search, ">" for commands. */
  searchSeed: string;
  /** Where a picked document opens: the active tab, or the split pane. */
  searchTarget: "main" | "split";
  /** One-line ledger entry (⌘⇧L). */
  quickTxOpen: boolean;
  /** The settings dialog (⌘,) and the page it shows; null when closed. */
  settings: SettingsPage | null;
  theme: ThemePref;
  accent: Accent;
  layout: LayoutPref;
  /** Word count and save state of the active document, for the status bar. */
  doc: { words: number; saving: boolean } | null;
  /** Bumped after every write so lists re-query. */
  rev: number;

  go(section: Section): void;
  showNotes(filter: { folderId?: string | null; tag?: string | null }): void;
  openNote(id: string | null, opts?: OpenOpts): void;
  openJournal(date: string, opts?: OpenOpts): void;
  activateTab(i: number): void;
  closeTab(i?: number): void;
  closeTabsFor(pred: (t: Tab) => boolean): void;
  moveTab(from: number, to: number): void;
  openSplit(t: Tab | null): void;
  setSelected(ids: string[]): void;
  openTrashItem(id: string | null): void;
  setTodoFilter(f: TodoFilter | "notes"): void;
  openTodo(id: string | null): void;
  setLedgerMonth(m: string): void;
  openTx(id: string | null): void;
  setLedgerCat(cat: string | null): void;
  setLedgerScope(scope: TxScope): void;
  setLedgerView(view: LedgerView): void;
  openSub(id: string | null, editing?: boolean): void;
  openTrip(id: string | null, item?: TripItem | null): void;
  openTripItem(item: TripItem | null): void;
  togglePanel(): void;
  toggleOutline(): void;
  toggleWideDoc(): void;
  setFocus(on: boolean): void;
  setSearchOpen(open: boolean, seed?: string, target?: "main" | "split"): void;
  setQuickTxOpen(open: boolean): void;
  openSettings(page?: SettingsPage | null): void;
  setTheme(t: ThemePref): void;
  setAccent(a: Accent): void;
  setLayout(l: LayoutPref): void;
  setDoc(doc: UIState["doc"]): void;
  bump(): void;
}

const savedTheme = (localStorage.getItem("dn-theme") as ThemePref | null) ?? "system";
const LAYOUT_KEY = "dn-layout";
const savedLayout: LayoutPref = LAYOUTS.find((l) => l === localStorage.getItem(LAYOUT_KEY)) ?? "console";
const TABS_KEY = "dn-tabs";
/** Where the window was, for the one made again by a layout change (setLayout). */
const REOPEN_KEY = "dn-reopen";
type Place = Pick<UIState, "section" | "folderId" | "tag" | "todoFilter" | "panelCollapsed">;
const reopened: Partial<Place> = (() => {
  const raw = localStorage.getItem(REOPEN_KEY);
  localStorage.removeItem(REOPEN_KEY);
  try {
    return raw ? (JSON.parse(raw) as Partial<Place>) : {};
  } catch {
    return {};
  }
})();
const OUTLINE_KEY = "dn-outline";
const WIDE_KEY = "dn-wide-doc";
const LEDGER_VIEW_KEY = "dn-ledger-view";
const TRIP_KEY = "dn-trip";

function loadTabs(): { tabs: Tab[]; tab: number } {
  try {
    const v = JSON.parse(localStorage.getItem(TABS_KEY) ?? "null") as { tabs: Tab[]; tab: number } | null;
    if (v && Array.isArray(v.tabs)) return { tabs: v.tabs, tab: Math.min(Math.max(v.tab, 0), v.tabs.length - 1) };
  } catch {
    /* fall through */
  }
  // First run: today's journal.
  return { tabs: [{ kind: "journal", date: today() }], tab: 0 };
}

const initial = loadTabs();
const initialTab = initial.tabs[initial.tab];

/** The state that shows tab `i`, switching sections when its kind differs. */
function show(tabs: Tab[], i: number, section: Section): Partial<UIState> {
  const t = tabs[i];
  if (!t) return { tabs, tab: -1, noteId: null };
  const docSection = section === "notes" || section === "journal";
  return t.kind === "note"
    ? { tabs, tab: i, noteId: t.id, ...(docSection ? { section: "notes" as const } : {}) }
    : { tabs, tab: i, journalDate: t.date, ...(docSection ? { section: "journal" as const } : {}) };
}

/**
 * Puts `t` in the tab strip: an existing tab is reused; otherwise it replaces
 * the active tab when that one is of the same kind (browsing the list doesn't
 * pile up tabs), or goes right after it.
 */
function place(tabs: Tab[], active: number, t: Tab, newTab: boolean): { tabs: Tab[]; i: number } {
  const found = tabs.findIndex((x) => sameTab(x, t));
  if (found >= 0) return { tabs, i: found };
  const cur = tabs[active];
  if (!newTab && cur && cur.kind === t.kind) {
    const next = tabs.slice();
    next[active] = t;
    return { tabs: next, i: active };
  }
  const at = Math.min(active + 1, tabs.length);
  return { tabs: [...tabs.slice(0, at), t, ...tabs.slice(at)], i: at };
}

export const useUI = create<UIState>((set, get) => ({
  section: initialTab?.kind === "note" ? "notes" : "journal",
  folderId: null,
  tag: null,
  noteId: initialTab?.kind === "note" ? initialTab.id : null,
  journalDate: initialTab?.kind === "journal" ? initialTab.date : today(),
  tabs: initial.tabs,
  tab: initial.tab,
  split: null,
  selected: [],
  trashId: null,
  todoFilter: "today",
  todoId: null,
  ledgerMonth: monthOf(today()),
  txId: null,
  ledgerCat: null,
  ledgerScope: "all",
  ledgerView: (["trips", "subs"] as const).find((v) => v === localStorage.getItem(LEDGER_VIEW_KEY)) ?? "month",
  tripId: localStorage.getItem(TRIP_KEY),
  tripItem: null,
  subId: null,
  subEditing: false,
  panelCollapsed: false,
  outline: localStorage.getItem(OUTLINE_KEY) === "1",
  wideDoc: localStorage.getItem(WIDE_KEY) === "1",
  focus: false,
  searchOpen: false,
  searchSeed: "",
  searchTarget: "main",
  quickTxOpen: false,
  settings: null,
  theme: savedTheme,
  accent: savedAccent(),
  layout: savedLayout,
  doc: null,
  rev: 0,

  go: (section) => {
    const s = get();
    const patch: Partial<UIState> = { section, selected: [] };
    if (section !== "notes" && section !== "journal") Object.assign(patch, { focus: false, split: null });
    // Coming back to a document section brings its last tab forward.
    const want = section === "notes" ? "note" : section === "journal" ? "journal" : null;
    const cur = s.tabs[s.tab];
    if (want && cur?.kind !== want) {
      let i = -1;
      for (let k = s.tabs.length - 1; k >= 0; k--) if (s.tabs[k]!.kind === want) i = k;
      if (i >= 0) Object.assign(patch, show(s.tabs, i, section));
      else if (want === "journal") {
        const p = place(s.tabs, s.tab, { kind: "journal", date: today() }, true);
        Object.assign(patch, show(p.tabs, p.i, section));
      } else patch.noteId = null;
    }
    set(patch);
  },
  showNotes: ({ folderId = null, tag = null }) => {
    get().go("notes");
    set({ folderId, tag, selected: [] });
  },
  openNote: (id, opts = {}) => {
    const s = get();
    if (!id) {
      // The note went away: close its tab.
      const i = s.tabs.findIndex((t) => t.kind === "note" && t.id === s.noteId);
      if (i >= 0) return get().closeTab(i);
      return set({ noteId: null });
    }
    if (s.split && sameTab(s.split, { kind: "note", id })) set({ split: null });
    const p = place(s.tabs, s.tab, { kind: "note", id }, !!opts.newTab);
    set({ ...show(p.tabs, p.i, "notes"), section: "notes" });
  },
  openJournal: (date, opts = {}) => {
    const s = get();
    if (s.split && sameTab(s.split, { kind: "journal", date })) set({ split: null });
    const p = place(s.tabs, s.tab, { kind: "journal", date }, !!opts.newTab);
    set({ ...show(p.tabs, p.i, "journal"), section: "journal" });
  },
  activateTab: (i) => {
    const s = get();
    if (s.tabs[i]) set(show(s.tabs, i, s.section === "notes" || s.section === "journal" ? s.section : "notes"));
  },
  closeTab: (i = get().tab) => {
    const s = get();
    if (!s.tabs[i]) return;
    const tabs = s.tabs.filter((_, k) => k !== i);
    const next = i < s.tab ? s.tab - 1 : i === s.tab ? Math.min(i, tabs.length - 1) : s.tab;
    const patch = show(tabs, next, s.section);
    // With no tab left of the kind in view, its section shows an empty page.
    set(tabs.length ? patch : { tabs, tab: -1, noteId: null });
  },
  closeTabsFor: (pred) => {
    const s = get();
    const active = s.tabs[s.tab];
    const tabs = s.tabs.filter((t) => !pred(t));
    if (tabs.length === s.tabs.length) return;
    const keep = active && !pred(active) ? tabs.indexOf(active) : Math.min(s.tab, tabs.length - 1);
    set({ ...(tabs.length ? show(tabs, keep, s.section) : { tabs, tab: -1, noteId: null }) });
    if (s.split && pred(s.split)) set({ split: null });
  },
  moveTab: (from, to) => {
    const s = get();
    if (from === to || !s.tabs[from]) return;
    const tabs = s.tabs.slice();
    const [t] = tabs.splice(from, 1);
    tabs.splice(to, 0, t!);
    set({ tabs, tab: tabs.indexOf(s.tabs[s.tab]!) });
  },
  openSplit: (split) => {
    const s = get();
    if (split && s.tabs[s.tab] && sameTab(s.tabs[s.tab]!, split)) return;
    set({ split, focus: false });
  },
  setSelected: (selected) => set({ selected }),
  openTrashItem: (trashId) => set({ trashId }),
  setTodoFilter: (todoFilter) => set({ todoFilter, todoId: null }),
  openTodo: (todoId) => set({ todoId }),
  setLedgerMonth: (ledgerMonth) => set({ ledgerMonth, txId: null }),
  openTx: (txId) => set({ txId }),
  setLedgerCat: (ledgerCat) => set({ ledgerCat }),
  setLedgerScope: (ledgerScope) => set({ ledgerScope }),
  setLedgerView: (ledgerView) => {
    localStorage.setItem(LEDGER_VIEW_KEY, ledgerView);
    set({ ledgerView, tripItem: null });
  },
  openTrip: (tripId, tripItem = null) => {
    if (tripId && tripId !== "new") localStorage.setItem(TRIP_KEY, tripId);
    set({ tripId, tripItem });
  },
  openTripItem: (tripItem) => set({ tripItem }),
  openSub: (subId, subEditing = false) => set({ subId, subEditing }),
  togglePanel: () => set({ panelCollapsed: !get().panelCollapsed }),
  toggleOutline: () => {
    const outline = !get().outline;
    localStorage.setItem(OUTLINE_KEY, outline ? "1" : "0");
    set({ outline });
  },
  toggleWideDoc: () => {
    const wideDoc = !get().wideDoc;
    localStorage.setItem(WIDE_KEY, wideDoc ? "1" : "0");
    set({ wideDoc });
  },
  setFocus: (focus) => {
    const s = get();
    if (focus && s.section !== "notes" && s.section !== "journal") get().go("journal");
    set({ focus, split: focus ? null : get().split });
  },
  setSearchOpen: (searchOpen, searchSeed = "", searchTarget = "main") => set({ searchOpen, searchSeed, searchTarget }),
  setQuickTxOpen: (quickTxOpen) => set({ quickTxOpen }),
  openSettings: (page = "general") => set({ settings: page }),
  setTheme: (theme) => {
    localStorage.setItem("dn-theme", theme);
    set({ theme });
    applyTheme(theme);
  },
  setAccent: (accent) => {
    localStorage.setItem(ACCENT_KEY, accent);
    set({ accent });
    applyAccent(accent);
  },
  setLayout: (layout) => {
    const s = get();
    localStorage.setItem(LAYOUT_KEY, layout);
    // Into or out of 液态玻璃 the traffic lights move, and only a new window
    // takes them elsewhere: save the text and the place, then let it come.
    if (isMyGo() && (layout === "glass") !== (s.layout === "glass")) {
      const place: Place = {
        section: s.section,
        folderId: s.folderId,
        tag: s.tag,
        todoFilter: s.todoFilter,
        panelCollapsed: s.panelCollapsed,
      };
      localStorage.setItem(REOPEN_KEY, JSON.stringify(place));
      void flushSaves().then(() => Shell.setLayout(layout).catch(() => {}));
      return;
    }
    set({ layout });
    applyLayout(layout);
  },
  setDoc: (doc) => set({ doc }),
  bump: () => set({ rev: get().rev + 1 }),
}));

// A window made again for a new layout opens where the last one was.
if (reopened.section) {
  const { section, ...rest } = reopened;
  useUI.getState().go(section);
  useUI.setState(rest);
}

// Open tabs survive a restart; a deleted note's tab closes when it fails to load.
useUI.subscribe((s, prev) => {
  if (s.tabs !== prev.tabs || s.tab !== prev.tab) {
    localStorage.setItem(TABS_KEY, JSON.stringify({ tabs: s.tabs, tab: s.tab }));
  }
});

const media = matchMedia("(prefers-color-scheme: dark)");

export function resolvedTheme(pref: ThemePref): "light" | "dark" {
  return pref === "system" ? (media.matches ? "dark" : "light") : pref;
}

export function applyTheme(pref: ThemePref) {
  document.documentElement.dataset.theme = resolvedTheme(pref);
  // Keep the native window (background, scrollbars, traffic lights) in step.
  if (isMyGo()) void Shell.setTheme(pref).catch(() => {});
}

export function applyLayout(layout: LayoutPref) {
  document.documentElement.dataset.layout = layout;
  // The macOS layouts' sidebar lets the window's material through.
  if (isMyGo()) {
    document.documentElement.toggleAttribute("data-vibrancy", isMacLayout(layout));
    void Shell.setLayout(layout).catch(() => {});
  }
}

media.addEventListener("change", () => {
  const pref = useUI.getState().theme;
  if (pref === "system") document.documentElement.dataset.theme = resolvedTheme(pref);
});

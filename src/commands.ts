// Every action the app can take by name: the native menu, shortcuts and the
// command palette (⌘K, then ">") all run these.
import {
  AppWindowMac,
  GalleryVerticalEnd,
  Mail,
  PanelsTopLeft,
  BookOpen,
  CalendarDays,
  ArrowUpCircle,
  CircleCheck,
  Cloud,
  Columns2,
  Maximize2,
  Monitor,
  PanelLeft,
  Plane,
  Repeat,
  RefreshCw,
  Settings,
  SquarePen,
  SunMoon,
  TableOfContents,
  Trash2,
  UnfoldHorizontal,
  Wallet,
  X,
  Zap,
  type LucideIcon,
} from "lucide-react";
import { isMyGo } from "mygo-runtime";
import { useUI, resolvedTheme } from "./store/ui";
import { Quick } from "./mygo";
import { quickKeysLabel } from "./lib/quickShortcut";
import { today } from "./lib/date";
import { newNote } from "./features/notes/Notes";
import { FOCUS_QUICK_ADD } from "./features/todos/Todos";
import { syncNow, useSync } from "./sync/service";
import { checkForUpdates } from "./lib/updates";

export interface Command {
  id: string;
  label: string;
  /** Shortcut as shown, e.g. "⌘⇧L" or "G D". */
  keys?: string;
  /** Extra words to match: pinyin initials and English. */
  kw: string;
  icon: LucideIcon;
  run(): void;
  /** Hidden from the palette when this says no. */
  when?(): boolean;
}

const ui = () => useUI.getState();
const docSection = () => ["notes", "journal"].includes(ui().section);

export const COMMANDS: Command[] = [
  { id: "new-note", label: "新建笔记", keys: "⌘N", kw: "xjbj new note", icon: SquarePen, run: () => void newNote() },
  {
    id: "today",
    label: "打开今天的日记",
    keys: "⌘J",
    kw: "jtdrj today journal",
    icon: CalendarDays,
    run: () => ui().openJournal(today()),
  },
  {
    id: "quick-capture",
    label: "速记到今天的日记",
    // Set in the settings, so read when shown.
    get keys() {
      return quickKeysLabel();
    },
    kw: "sj kj quick capture journal",
    icon: Zap,
    run: () => void Quick.show(),
    // The panel is a window of the desktop app; the browser preview has none.
    when: () => isMyGo(),
  },
  {
    id: "new-todo",
    label: "新建待办",
    keys: "⌘⇧T",
    kw: "xjdb new todo",
    icon: CircleCheck,
    run: () => {
      ui().go("todos");
      if (ui().todoFilter === "done" || ui().todoFilter === "notes") ui().setTodoFilter("today");
      setTimeout(() => window.dispatchEvent(new Event(FOCUS_QUICK_ADD)), 0);
    },
  },
  {
    id: "new-transaction",
    label: "记一笔",
    keys: "⌘⇧L",
    kw: "jyb jz ledger expense",
    icon: Wallet,
    run: () => ui().setQuickTxOpen(true),
  },
  {
    id: "go-journal",
    label: "转到日记",
    keys: "G D",
    kw: "zd rj journal",
    icon: CalendarDays,
    run: () => ui().go("journal"),
  },
  {
    id: "go-notes",
    label: "转到笔记",
    keys: "G N",
    kw: "zd bj notes",
    icon: BookOpen,
    run: () => ui().showNotes({ folderId: ui().folderId, tag: ui().tag }),
  },
  { id: "go-todos", label: "转到待办", keys: "G T", kw: "zd db todos", icon: CircleCheck, run: () => ui().go("todos") },
  { id: "go-ledger", label: "转到记账", keys: "G L", kw: "zd jz ledger", icon: Wallet, run: () => ui().go("ledger") },
  {
    id: "go-trips",
    label: "转到事项预算",
    kw: "zd sxys ys lx trip budget travel 旅行 预算",
    icon: Plane,
    run: () => {
      ui().go("ledger");
      ui().setLedgerView("trips");
    },
  },
  {
    id: "new-trip",
    label: "新建事项预算",
    kw: "xj sx ys lx trip budget travel 旅行 预算",
    icon: Plane,
    run: () => {
      ui().go("ledger");
      ui().setLedgerView("trips");
      ui().openTrip("new", { kind: "edit" });
    },
  },
  {
    id: "go-subs",
    label: "转到订阅",
    kw: "zd dy hy subscription 订阅 会员 续费",
    icon: Repeat,
    run: () => {
      ui().go("ledger");
      ui().setLedgerView("subs");
    },
  },
  {
    id: "new-sub",
    label: "新建订阅",
    kw: "xj dy hy subscription 订阅 会员 续费",
    icon: Repeat,
    run: () => {
      ui().go("ledger");
      ui().setLedgerView("subs");
      ui().openSub("new");
    },
  },
  { id: "go-trash", label: "转到回收站", keys: "G R", kw: "zd hsz trash", icon: Trash2, run: () => ui().go("trash") },
  {
    id: "focus",
    label: "专注模式",
    keys: "⌘.",
    kw: "zzms zz focus zen",
    icon: Maximize2,
    run: () => ui().setFocus(!ui().focus),
  },
  {
    id: "split",
    label: "在右侧打开…",
    keys: "⌥⌘\\",
    kw: "fp zcdk split",
    icon: Columns2,
    run: () => (ui().split ? ui().openSplit(null) : ui().setSearchOpen(true, "", "split")),
    when: () => !ui().split,
  },
  {
    id: "close-split",
    label: "关闭分屏",
    keys: "⌥⌘\\",
    kw: "gbfp split close",
    icon: X,
    run: () => ui().openSplit(null),
    when: () => !!ui().split,
  },
  {
    id: "toggle-outline",
    label: "显示/隐藏目录",
    kw: "xsyc ml dg outline toc",
    icon: TableOfContents,
    run: () => ui().toggleOutline(),
    when: () => ui().section === "notes",
  },
  {
    id: "toggle-wide",
    label: "切换宽版/窄版",
    kw: "qhkb kb zb kd wide narrow width",
    icon: UnfoldHorizontal,
    run: () => ui().toggleWideDoc(),
    when: () => ui().section === "notes",
  },
  {
    id: "toggle-sidebar",
    label: "显示/隐藏列表",
    keys: "⌘\\",
    kw: "lb mb panel",
    icon: PanelLeft,
    run: () => ui().togglePanel(),
  },
  {
    id: "close-tab",
    label: "关闭标签页",
    keys: "⌘W",
    kw: "gbbqy close tab",
    icon: X,
    run: () => {
      if (docSection()) ui().closeTab();
    },
    when: () => docSection() && ui().tab >= 0,
  },
  {
    id: "toggle-theme",
    label: "切换浅色/深色",
    keys: "⌘⇧D",
    kw: "qhzt zt theme dark light ss qs",
    icon: SunMoon,
    run: () => ui().setTheme(resolvedTheme(ui().theme) === "dark" ? "light" : "dark"),
  },
  {
    id: "theme-system",
    label: "外观跟随系统",
    kw: "gsxt theme system",
    icon: Monitor,
    run: () => ui().setTheme("system"),
    when: () => ui().theme !== "system",
  },
  ...(
    [
      ["console", "工作台", "gzt console", PanelsTopLeft],
      ["mac", "备忘录", "bwl notes mac macos", AppWindowMac],
      ["mail", "邮件", "yj mail macos", Mail],
      ["glass", "液态玻璃", "ytbl glass liquid macos", GalleryVerticalEnd],
    ] as const
  ).map(([layout, name, kw, icon]) => ({
    id: `layout-${layout}`,
    label: `切换到「${name}」布局`,
    kw: `qhbj bj layout ${kw}`,
    icon,
    run: () => ui().setLayout(layout),
    when: () => ui().layout !== layout,
  })),
  { id: "sync", label: "立即同步", keys: "⌥⌘S", kw: "ljtb sync", icon: RefreshCw, run: () => void syncNow() },
  {
    id: "settings",
    label: "设置",
    keys: "⌘,",
    kw: "sz settings preferences",
    icon: Settings,
    run: () => ui().openSettings("general"),
  },
  {
    id: "sync-settings",
    label: "同步设置",
    kw: "tbsz sync settings cos",
    icon: Cloud,
    run: () => ui().openSettings("sync"),
  },
  {
    id: "check-updates",
    label: "检查更新",
    kw: "jcgx bbgx check updates version",
    icon: ArrowUpCircle,
    run: () => {
      ui().openSettings("update");
      void checkForUpdates();
    },
    when: () => isMyGo(),
  },
];

const BY_ID = new Map(COMMANDS.map((c) => [c.id, c]));
const RECENT_KEY = "dn-recent-commands";

export function recentCommands(): string[] {
  try {
    return JSON.parse(localStorage.getItem(RECENT_KEY) ?? "[]") as string[];
  } catch {
    return [];
  }
}

/** Runs a command by id; the palette's ordering remembers what was used. */
export function runCommand(id: string) {
  // ⌘1–⌘9 from the menu.
  const tab = /^tab-(\d)$/.exec(id);
  if (tab) {
    const n = Number(tab[1]);
    const s = ui();
    if (!docSection()) return;
    return s.activateTab(n === 9 ? s.tabs.length - 1 : n - 1);
  }
  if (id === "next-tab" || id === "prev-tab") {
    const s = ui();
    if (!docSection() || !s.tabs.length) return;
    const step = id === "next-tab" ? 1 : -1;
    return s.activateTab((s.tab + step + s.tabs.length) % s.tabs.length);
  }
  if (id === "search") return ui().setSearchOpen(!ui().searchOpen);
  if (id === "commands") return ui().setSearchOpen(true, ">");
  const c = BY_ID.get(id);
  if (!c) return;
  c.run();
  localStorage.setItem(RECENT_KEY, JSON.stringify([id, ...recentCommands().filter((x) => x !== id)].slice(0, 6)));
}

/** Matches a command against what was typed: label, keywords, or initials. */
export function matchCommand(c: Command, q: string): boolean {
  const s = q.trim().toLowerCase();
  if (!s) return true;
  return c.label.toLowerCase().includes(s) || c.kw.split(" ").some((w) => w.startsWith(s));
}

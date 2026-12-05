// The settings dialog (⌘,): general preferences, sync, and the shortcuts.
import { useEffect, useState, type CSSProperties } from "react";
import { AlertTriangle, ArrowUpCircle, Bot, Check, Cloud, Globe, Keyboard, SlidersHorizontal, X, type LucideIcon } from "lucide-react";
import { isMyGo } from "mygo-runtime";
import { useUI, type LayoutPref, type SettingsPage, type ThemePref } from "../store/ui";
import { COMMANDS } from "../commands";
import { Quick } from "../mygo";
import { QUICK_PRESETS, keysLabel, loadQuickShortcut, setQuickShortcut, useQuickShortcut } from "../lib/quickShortcut";
import { SyncPane } from "./SyncSettings";
import { UpdatePane } from "./UpdatePane";
import { McpPane } from "./McpPane";
import { SharePane } from "./SharePane";
import { useAutoLocalize } from "./editor/autoLocalize";
import { SettingRow as Row, Switch } from "./common";
import { useUpdates } from "../lib/updates";
import { ACCENTS, accentShades } from "../lib/accent";

const PAGES: { id: SettingsPage; label: string; Icon: LucideIcon }[] = [
  { id: "general", label: "通用", Icon: SlidersHorizontal },
  { id: "sync", label: "同步", Icon: Cloud },
  { id: "ai", label: "AI 接入", Icon: Bot },
  { id: "share", label: "分享", Icon: Globe },
  { id: "update", label: "版本与更新", Icon: ArrowUpCircle },
  { id: "shortcuts", label: "快捷键", Icon: Keyboard },
];

export function Settings() {
  const page = useUI((s) => s.settings) ?? "general";
  const open = useUI((s) => s.openSettings);
  const close = () => open(null);
  const update = useUpdates((s) => s.state?.status);
  const hasUpdate = update === "available" || update === "ready";

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && useUI.getState().openSettings(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const current = PAGES.find((p) => p.id === page)!;
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div className="modal settings" role="dialog" aria-label="设置">
        <nav className="settings-nav">
          <div className="settings-nav-title">设置</div>
          {PAGES.map(({ id, label, Icon }) => (
            <button key={id} className={"settings-nav-item" + (id === page ? " on" : "")} onClick={() => open(id)}>
              <Icon size={15} />
              {label}
              {id === "update" && hasUpdate && <span className="nav-dot" aria-label="有新版本" />}
            </button>
          ))}
        </nav>
        <div className="settings-main">
          <div className="modal-head">
            <h2>{current.label}</h2>
            <button className="icon-btn" onClick={close} title="关闭  esc">
              <X size={16} />
            </button>
          </div>
          <div className="settings-scroll">
            {page === "general" && <GeneralPane />}
            {/* Keyed so leaving and coming back starts it from its status. */}
            {page === "sync" && <SyncPane key="sync" />}
            {page === "ai" && <McpPane />}
            {page === "share" && <SharePane />}
            {page === "update" && <UpdatePane />}
            {page === "shortcuts" && <ShortcutsPane />}
          </div>
        </div>
      </div>
    </div>
  );
}

const THEMES: [ThemePref, string][] = [
  ["system", "跟随系统"],
  ["light", "浅色"],
  ["dark", "深色"],
];

// The third field is the button's tooltip.
const LAYOUT_OPTIONS: [LayoutPref, string, string][] = [
  ["console", "工作台", "图标栏、命令条、标签页和状态栏，键盘优先"],
  ["mac", "备忘录", "半透明边栏，每一栏顶部有自己的工具栏"],
  ["mail", "邮件", "一条工具栏横跨列表和正文，正文下面是路径栏"],
  ["glass", "液态玻璃", "边栏浮在窗口里，正文的按钮收进胶囊"],
];

function GeneralPane() {
  const theme = useUI((s) => s.theme);
  const setTheme = useUI((s) => s.setTheme);
  const layout = useUI((s) => s.layout);
  const setLayout = useUI((s) => s.setLayout);
  return (
    <div className="modal-body">
      <div className="settings-group">外观</div>
      <Row label="主题">
        <div className="seg" role="radiogroup" aria-label="主题" title="⌘⇧D 在浅色和深色之间切换">
          {THEMES.map(([v, l]) => (
            <button key={v} role="radio" aria-checked={theme === v} className={theme === v ? "on" : ""} onClick={() => setTheme(v)}>
              {l}
            </button>
          ))}
        </div>
      </Row>
      <AccentRow />
      <Row label="布局">
        <div className="seg" role="radiogroup" aria-label="布局">
          {LAYOUT_OPTIONS.map(([v, l, tip]) => (
            <button
              key={v}
              role="radio"
              aria-checked={layout === v}
              title={tip}
              className={layout === v ? "on" : ""}
              onClick={() => setLayout(v)}
            >
              {l}
            </button>
          ))}
        </div>
      </Row>
      <div className="settings-group">速记</div>
      <QuickShortcutRow />
      <div className="settings-group">笔记</div>
      <AutoLocalizeRow />
    </div>
  );
}

function AutoLocalizeRow() {
  const on = useAutoLocalize((s) => s.on);
  return (
    <Row label="粘贴时下载外链资源" hint={isMyGo() ? "网络图片和视频存进笔记，随同步上传" : "仅桌面应用可用"}>
      <Switch
        label="粘贴时下载外链资源"
        checked={on}
        disabled={!isMyGo()}
        onChange={(v) => useAutoLocalize.getState().set(v)}
      />
    </Row>
  );
}

function AccentRow() {
  const accent = useUI((s) => s.accent);
  const setAccent = useUI((s) => s.setAccent);
  const custom = accent.startsWith("#");
  return (
    <Row label="主题色">
      <div className="swatches" role="radiogroup" aria-label="主题色">
        {ACCENTS.map((a) => (
          <button
            key={a.id}
            role="radio"
            aria-checked={accent === a.id}
            aria-label={a.label}
            title={a.label}
            className={"swatch" + (accent === a.id ? " on" : "")}
            style={{ "--sw-l": a.light, "--sw-d": a.dark } as CSSProperties}
            onClick={() => setAccent(a.id)}
          >
            {accent === a.id && <Check size={11} strokeWidth={3} />}
          </button>
        ))}
        <label
          className={"swatch custom" + (custom ? " on" : "")}
          title={custom ? `自定义 ${accent}，深色下自动调亮` : "自定义颜色"}
          style={custom ? ({ "--sw-l": accent, "--sw-d": accentShades(accent).dark } as CSSProperties) : undefined}
        >
          {custom && <Check size={11} strokeWidth={3} />}
          <input
            type="color"
            aria-label="自定义颜色"
            value={custom ? accent : accentShades(accent).light}
            onChange={(e) => setAccent(e.target.value as `#${string}`)}
          />
        </label>
      </div>
    </Row>
  );
}

function QuickShortcutRow() {
  const state = useQuickShortcut((s) => s.state);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  useEffect(() => void loadQuickShortcut(), []);

  if (!isMyGo()) {
    return (
      <Row label="全局快捷键" hint="仅桌面应用可用">
        <select className="field" disabled>
          <option>{keysLabel("Alt+Space")}</option>
        </select>
      </Row>
    );
  }

  const keys = state?.keys ?? "";
  const options = QUICK_PRESETS.includes(keys) ? QUICK_PRESETS : [keys, ...QUICK_PRESETS];
  const hint =
    state && keys && !state.active ? (
      <span className="settings-warn">
        <AlertTriangle size={12} /> {keysLabel(keys)} 未生效，可能被其他应用占用
      </span>
    ) : keys ? (
      "在任何应用里呼出速记框，记到今天的日记"
    ) : (
      "仍可从命令面板打开速记框"
    );

  return (
    <>
      <Row label="全局快捷键" hint={hint}>
        <select
          className="field"
          value={keys}
          disabled={busy || !state}
          onChange={async (e) => {
            setBusy(true);
            setError(null);
            try {
              await setQuickShortcut(e.target.value);
            } catch (err) {
              setError(err instanceof Error ? err.message : String(err));
            } finally {
              setBusy(false);
            }
          }}
        >
          {options.map((k) => (
            <option key={k || "off"} value={k}>
              {keysLabel(k)}
            </option>
          ))}
        </select>
        <button className="btn" onClick={() => void Quick.show()}>
          试一下
        </button>
      </Row>
      {error && <div className="form-error">{error}</div>}
    </>
  );
}

function ShortcutsPane() {
  // One row per action: some commands share keys (open / close the split).
  const seen = new Set<string>();
  const rows = COMMANDS.filter((c) => {
    const keys = c.keys;
    if (!keys || seen.has(keys)) return false;
    seen.add(keys);
    return true;
  });
  return (
    <div className="modal-body">
      <div className="shortcut-list">
        {rows.map((c) => (
          <div key={c.id} className="shortcut-row">
            <c.icon size={14} />
            <span className="shortcut-label">{c.label}</span>
            <span className="shortcut-keys">
              {c.keys!.split(" ").map((k, i) => (
                <kbd key={i}>{k}</kbd>
              ))}
            </span>
          </div>
        ))}
      </div>
      <p className="hint">「G D」是先按 G 再按 D，输入文字时不生效</p>
    </div>
  );
}

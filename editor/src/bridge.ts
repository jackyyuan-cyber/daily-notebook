// The page's side of the contracts with the window (gui/editorbridge.go,
// gui/services.go): what to show, saving before a sync, documents a sync
// replaced, thoughts from quick capture, and the old UI's settings.
import { Cloud, Editor, events, type EditorDoc } from "./mygo";
import { PANE, useUI } from "./store/ui";
import { replaced, useSync } from "./sync/service";
import { flushSaves } from "./lib/saves";
import { applyAccent, type Accent } from "./lib/accent";
import { captureToJournal } from "./features/journal/quick";
import { useAutoLocalize } from "./components/editor/autoLocalize";

/** The theme last shown, for the first paint of the next load (index.html). */
const THEME_KEY = "dn-editor-theme";

function show(d: EditorDoc) {
  const root = document.documentElement;
  const theme = d.theme === "dark" ? "dark" : "light";
  root.dataset.theme = theme;
  root.dataset.layout = d.layout;
  localStorage.setItem(THEME_KEY, theme);
  applyAccent(d.accent as Accent);
  useAutoLocalize.setState({ on: d.autoLocalize });
  // What the window shows may have changed meanwhile (a folder renamed, a
  // note shared): the page's queries run again.
  useUI.setState((s) => ({ show: d, rev: s.rev + 1 }));
}

/** The React UI's localStorage keys (LegacyKeys in gui/editorbridge_legacy.go). */
const LEGACY_KEYS = [
  "dn-theme",
  "dn-accent",
  "dn-layout",
  "dn-tabs",
  "dn-list-w",
  "dn-side-w",
  "dn-split-ratio",
  "dn-outline",
  "dn-wide-doc",
  "dn-folders-collapsed",
  "dn-ledger-view",
  "dn-trip",
  "dn-recent-commands",
  "dn-quick-draft",
  "dn-auto-localize",
];
const LEGACY_SENT = "dn-legacy-sent";

/** Hands the old UI's settings to Go, once; Go takes them only on its first run. */
async function importLegacy() {
  if (PANE !== "main" || localStorage.getItem(LEGACY_SENT)) return;
  const values: Record<string, string> = {};
  for (const k of LEGACY_KEYS) {
    const v = localStorage.getItem(k);
    if (v !== null) values[k] = v;
  }
  if (!Object.keys(values).length) return;
  await Editor.importLegacy(values);
  localStorage.setItem(LEGACY_SENT, "1");
}

export async function connect() {
  events.editorShow.on(show);
  // Sync is about to read the store: what was typed is saved first.
  events.flushDocs.on(() => {
    void flushSaves().finally(() => void Editor.flushed());
  });
  events.docReplaced.on(replaced);
  events.quickNote.on((text) => void captureToJournal(text));
  // Back from the window (a dialog, the list): what the page shows may have changed.
  window.addEventListener("focus", () => useUI.getState().bump());

  void Cloud.settings()
    .then((s) => useSync.setState({ provider: !!s.provider }))
    .catch(() => {});
  void importLegacy().catch((e) => console.error(e));
  show(await Editor.doc());
}

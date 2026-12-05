// The global quick capture shortcut, as the Go side holds it (saved there and
// claimed at launch, so it works before any window has loaded).
import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Quick, type ShortcutState } from "../mygo";

export const DEFAULT_QUICK_KEYS = "Alt+Space";

/** Keys offered in the settings; "" turns the shortcut off. */
export const QUICK_PRESETS = ["Alt+Space", "Ctrl+Alt+Space", "Shift+Alt+Space", "Ctrl+Alt+Cmd+J", ""];

export const useQuickShortcut = create<{ state: ShortcutState | null }>(() => ({ state: null }));

export async function loadQuickShortcut() {
  if (!isMyGo()) return;
  useQuickShortcut.setState({ state: await Quick.shortcut() });
}

/** Switches the keys; throws, keeping the old ones, when they can't be claimed. */
export async function setQuickShortcut(keys: string) {
  try {
    await Quick.setShortcut(keys);
  } finally {
    await loadQuickShortcut();
  }
}

const MODS: [string[], string][] = [
  [["ctrl", "control"], "⌃"],
  [["alt", "option"], "⌥"],
  [["shift"], "⇧"],
  [["cmd", "command", "cmdorctrl", "commandorcontrol", "meta", "super"], "⌘"],
];

/** "Ctrl+Alt+Space" as macOS writes it: "⌃⌥Space". "" reads as off. */
export function keysLabel(keys: string): string {
  if (!keys) return "关闭";
  const parts = keys.split("+").map((p) => p.trim().toLowerCase());
  const mods = MODS.filter(([names]) => parts.some((p) => names.includes(p))).map(([, sym]) => sym);
  const key = parts.find((p) => !MODS.some(([names]) => names.includes(p))) ?? "";
  return mods.join("") + (key.length === 1 ? key.toUpperCase() : key.charAt(0).toUpperCase() + key.slice(1));
}

/** The current keys for display, the default before the Go side answered. */
export function quickKeysLabel(): string {
  const s = useQuickShortcut.getState().state;
  return keysLabel(s ? s.keys : DEFAULT_QUICK_KEYS);
}

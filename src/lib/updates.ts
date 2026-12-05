// Software updates: mirrors the Go updater's state (update.go) for the
// settings page and the status bar. Go does the checking, the download and
// the signature check; this only shows it and forwards the user's clicks.
import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Updates, events, type UpdateState } from "../mygo";
import { FLUSH_EVENT } from "../sync/service";
import { useUI } from "../store/ui";

export const useUpdates = create<{ state: UpdateState | null; error: string | null }>(() => ({
  state: null,
  error: null,
}));

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

let started = false;

/** Loads the state and follows its changes; called once at startup. */
export async function startUpdates() {
  if (!isMyGo() || started) return;
  started = true;
  events.updateState.on((state) => useUpdates.setState({ state }));
  try {
    useUpdates.setState({ state: await Updates.state() });
  } catch (e) {
    useUpdates.setState({ error: message(e) });
  }
}

export async function checkForUpdates() {
  useUpdates.setState({ error: null });
  try {
    useUpdates.setState({ state: await Updates.check() });
  } catch (e) {
    useUpdates.setState({ error: message(e) });
  }
}

export async function installUpdate() {
  useUpdates.setState({ error: null });
  try {
    await Updates.install();
  } catch (e) {
    useUpdates.setState({ error: message(e) });
  }
}

export async function setAutoCheck(on: boolean) {
  try {
    await Updates.setAutoCheck(on);
  } catch (e) {
    useUpdates.setState({ error: message(e) });
  }
}

/** Saves what is being edited, then restarts into the new version. */
export async function restartToUpdate() {
  window.dispatchEvent(new Event(FLUSH_EVENT));
  for (let i = 0; i < 40 && useUI.getState().doc?.saving; i++) {
    await new Promise((r) => setTimeout(r, 50));
  }
  await new Promise((r) => setTimeout(r, 100)); // let flushed saves land
  await Updates.restart();
}

/** "1.2 MB" */
export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

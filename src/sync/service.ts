// Wires the sync engine to the Go transport and the UI: when to run, status.
import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Cloud, type CloudSettings, type CloudSetup } from "../mygo";
import { getDriver } from "../db/driver";
import { fillMissingThumbs, gcAttachments, syncCounts } from "../db/repo";
import { gcMedia } from "../lib/media";
import { runSync, type Remote, type SyncResult } from "./engine";
import { useUI } from "../store/ui";
import { FLUSH_EVENT } from "../lib/saves";
import { toast } from "../components/Toast";

export type SyncStatus = "unavailable" | "off" | "idle" | "syncing" | "error";

interface SyncState {
  status: SyncStatus;
  settings: CloudSettings | null;
  lastSyncAt: number | null;
  lastResult: SyncResult | null;
  error: string | null;
  progress: { done: number; total: number } | null;
  /** Uploads so far in the running sync. */
  pushed: number;
  /** Bumped per note id when sync replaced it, so open editors reload. */
  versions: Record<string, number>;
}

export const useSync = create<SyncState>(() => ({
  status: isMyGo() ? "off" : "unavailable",
  settings: null,
  lastSyncAt: null,
  lastResult: null,
  error: null,
  progress: null,
  pushed: 0,
  versions: {},
}));

/** Editors listen for this and save pending text before a sync reads it. */
export { FLUSH_EVENT };

const remote: Remote = {
  list: () => Cloud.list(),
  get: (key) => Cloud.get(key),
  put: (key, body) => Cloud.put(key, body),
  del: (key) => Cloud.delete(key),
  pushFile: (file) => Cloud.pushFile(file),
  deleteFile: (file) => Cloud.deleteFile(file),
};

function remoteIdOf(s: CloudSettings): string {
  return `cos:${s.bucket}:${s.region}:${s.prefix ?? ""}`;
}

function message(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

let running: Promise<void> | null = null;
let failing = false;
let gcDone = false;
let again = false;

/** Runs a sync now; a call during a run schedules one more afterwards. */
export function syncNow(): Promise<void> {
  if (running) {
    again = true;
    return running;
  }
  running = (async () => {
    do {
      again = false;
      await syncOnce();
    } while (again);
  })().finally(() => {
    running = null;
  });
  return running;
}

async function syncOnce() {
  const { settings } = useSync.getState();
  if (!settings?.provider) return;
  useSync.setState({ status: "syncing", error: null, progress: null, pushed: 0 });
  window.dispatchEvent(new Event(FLUSH_EVENT));
  await new Promise((r) => setTimeout(r, 50)); // let flushed saves land
  try {
    const db = await getDriver();
    const result = await runSync(db, remote, {
      remoteId: remoteIdOf(settings),
      onProgress: (done, total) => useSync.setState({ progress: { done, total } }),
      onPushed: (pushed) => useSync.setState({ pushed }),
    });
    const versions = { ...useSync.getState().versions };
    for (const id of result.changed) versions[id] = (versions[id] ?? 0) + 1;
    failing = false;
    useSync.setState({ status: "idle", lastSyncAt: Date.now(), lastResult: result, versions, progress: null });
    // Only after a complete sync can "no note uses this image" be trusted.
    if (!gcDone) {
      gcDone = true;
      void gcAttachments();
      void gcMedia();
    }
    if (result.pulled) await fillMissingThumbs();
    if (result.pulled || result.deleted || result.conflicts) {
      suppress = true; // our own refresh is not a local edit to sync
      useUI.getState().bump();
      suppress = false;
    }
  } catch (e) {
    // The password was changed on another device: Go switched the settings
    // to "enter the new password" for the new location.
    const now = await Cloud.settings().catch(() => null);
    if (now?.moved) {
      if (!failing) toast(message(e), { tone: "error" });
      failing = true;
      useSync.setState({ settings: now, status: "off", error: null, progress: null });
      return;
    }
    // Say it once when sync starts failing, not on every automatic retry.
    if (!failing) toast(`同步失败：${message(e)}`, { tone: "error" });
    failing = true;
    useSync.setState({ status: "error", error: message(e), progress: null });
  }
}

let timer: number | undefined;
let debounce: number | undefined;
let lastRev = 0;
let started = false;
let suppress = false;

function schedule() {
  clearInterval(timer);
  timer = window.setInterval(() => void syncNow(), 5 * 60_000);
}

/** Loads the settings and starts automatic sync. Call once at startup. */
export async function startSync() {
  if (!isMyGo() || started) return;
  started = true;
  const db = await getDriver();
  try {
    const [row] = await db.query<{ value: string }>(`SELECT value FROM meta WHERE key = 'last_sync_at'`);
    const settings = await Cloud.settings();
    useSync.setState({
      settings,
      status: settings.provider ? "idle" : "off",
      lastSyncAt: row ? Number(row.value) : null,
    });
  } catch (e) {
    useSync.setState({ status: "error", error: message(e) });
    return;
  }

  // Sync shortly after local edits settle.
  lastRev = useUI.getState().rev;
  useUI.subscribe((s) => {
    if (s.rev === lastRev) return;
    lastRev = s.rev;
    if (suppress) return;
    if (!useSync.getState().settings?.provider || useSync.getState().status === "syncing") return;
    clearTimeout(debounce);
    debounce = window.setTimeout(() => void syncNow(), 15_000);
  });
  window.addEventListener("focus", () => {
    const { lastSyncAt, settings } = useSync.getState();
    if (settings?.provider && (!lastSyncAt || Date.now() - lastSyncAt > 60_000)) void syncNow();
  });

  if (useSync.getState().settings?.provider) {
    schedule();
    void syncNow();
  } else {
    gcDone = true;
    window.setTimeout(() => {
      void gcAttachments();
      void gcMedia();
    }, 5000);
  }
}

export async function connect(setup: CloudSetup) {
  const settings = await Cloud.connect(setup);
  useSync.setState({ settings, status: "idle", error: null });
  schedule();
  await syncNow();
}

export async function disconnect() {
  await Cloud.disconnect();
  clearInterval(timer);
  useSync.setState({ settings: null, status: "off", error: null, lastResult: null });
}

// Development builds expose the sync controls for end-to-end checks.
if (import.meta.env.DEV) {
  Object.assign(window, {
    __dnSync: { connect, disconnect, syncNow, useSync, enableEncryption, verifyEncryption, purgePlaintext },
  });
}

// ---------- Encryption migration ----------

/**
 * Moves sync to a new encrypted location and uploads everything there.
 * The old plaintext location stays until purgePlaintext.
 */
export async function enableEncryption(passphrase: string) {
  const settings = await Cloud.enableEncryption(passphrase);
  useSync.setState({ settings, error: null });
  await syncNow();
  const { status, error } = useSync.getState();
  if (status === "error") throw new Error(error ?? "同步失败");
}

export interface EncryptionCheck {
  ok: boolean;
  local: { records: number; files: number };
  remote: { records: number; files: number; sampled: number };
  problems: string[];
}

/** Compares the encrypted location with this device and samples its content. */
export async function verifyEncryption(): Promise<EncryptionCheck> {
  const [local, report] = await Promise.all([syncCounts(), Cloud.verify()]);
  const problems = [...(report.problems ?? [])];
  if (report.records < local.records) problems.push(`云端记录 ${report.records} 条，少于本机的 ${local.records} 条`);
  if (report.files < local.files) problems.push(`云端文件 ${report.files} 个，少于本机的 ${local.files} 个`);
  return {
    ok: problems.length === 0,
    local,
    remote: { records: report.records, files: report.files, sampled: report.sampled },
    problems,
  };
}

/**
 * Re-encrypts everything under a new password: moves sync to a new location
 * sealed with the new key and uploads everything there. The location sealed
 * with the old password stays until purgeOldLocation.
 */
export async function changePassphrase(oldPass: string, newPass: string) {
  const settings = await Cloud.changePassphrase(oldPass, newPass);
  useSync.setState({ settings, error: null });
  await syncNow();
  const { status, error } = useSync.getState();
  if (status === "error") throw new Error(error ?? "同步失败");
}

/** Deletes the location sealed with the old password; returns how many objects went. */
export async function purgeOldLocation(): Promise<number> {
  const n = await Cloud.purgeOldLocation();
  useSync.setState({ settings: await Cloud.settings() });
  return n;
}

/** Deletes the old plaintext location; returns how many objects went. */
export async function purgePlaintext(): Promise<number> {
  const n = await Cloud.purgePlaintext();
  useSync.setState({ settings: await Cloud.settings() });
  return n;
}

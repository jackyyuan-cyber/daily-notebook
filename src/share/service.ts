// Sharing notes as web pages on the user's own server (cmd/share-server).
//
// Public means "on the server now": making a note private deletes the page
// and its files there. A page is a snapshot of the note when it was
// published; notes set to update automatically are uploaded again shortly
// after they change. A note moved to the trash (or deleted on another
// device) is taken down by the same check.
import { create } from "zustand";
import { isMyGo } from "mygo-runtime";
import { Share, type ShareSettings } from "../mygo";
import * as repo from "../db/repo";
import { ensureFile } from "../lib/media";
import { flushSaves } from "../lib/saves";
import { useUI } from "../store/ui";
import { renderShare } from "./render";
import { toast } from "../components/Toast";

interface ShareState {
  settings: ShareSettings | null;
  /** Notes being uploaded or taken down right now. */
  busy: Record<string, boolean>;
}

export const useShare = create<ShareState>(() => ({ settings: null, busy: {} }));

export const shareAvailable = () => isMyGo();

export async function loadShareSettings(): Promise<ShareSettings | null> {
  if (!isMyGo()) return null;
  const s = await Share.settings();
  useShare.setState({ settings: s });
  return s;
}

export async function connectShare(url: string, token: string) {
  const s = await Share.connect(url, token);
  useShare.setState({ settings: s });
  startShareSync();
}

export async function disconnectShare() {
  await Share.disconnect();
  useShare.setState({ settings: { url: "", connected: false } });
}

/** 128 random bits, URL-safe: the link cannot be guessed. */
export function newSlug(): string {
  const b = crypto.getRandomValues(new Uint8Array(16));
  return btoa(String.fromCharCode(...b))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");
}

export function shareUrl(slug: string): string | null {
  const base = useShare.getState().settings?.url;
  return base ? `${base}/s/${slug}` : null;
}

function toBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

async function withBusy<T>(noteId: string, fn: () => Promise<T>): Promise<T> {
  useShare.setState((s) => ({ busy: { ...s.busy, [noteId]: true } }));
  try {
    return await fn();
  } finally {
    useShare.setState((s) => {
      const busy = { ...s.busy };
      delete busy[noteId];
      return { busy };
    });
  }
}

// One upload per note at a time; a second request waits for the first.
const queue = new Map<string, Promise<unknown>>();
function serial<T>(noteId: string, fn: () => Promise<T>): Promise<T> {
  const prev = queue.get(noteId) ?? Promise.resolve();
  const next = prev.catch(() => {}).then(() => withBusy(noteId, fn));
  queue.set(noteId, next);
  void next.finally(() => queue.get(noteId) === next && queue.delete(noteId)).catch(() => {});
  return next;
}

async function upload(noteId: string, slug: string): Promise<{ url: string; warnings: string[]; publishedAt: number }> {
  const note = await repo.getNote(noteId);
  if (!note || note.deleted_at) throw new Error("这篇笔记已删除，不能分享");
  const page = await renderShare(note, slug, { attachment: (id) => repo.getAttachment(id) });
  const lost: string[] = [];
  for (const f of page.files) {
    if (f.media && !(await ensureFile(f.media).catch(() => false))) lost.push(f.media);
  }
  if (lost.length) throw new Error(`有 ${lost.length} 个文件不在这台 Mac 上，也没能从同步下载，暂时不能分享`);
  const url = await Share.publish(
    slug,
    page.html,
    page.files.map((f) => (f.media ? { name: f.name, media: f.media } : { name: f.name, data: toBase64(f.data!) })),
  );
  return { url, warnings: page.warnings, publishedAt: note.updated_at };
}

/** Puts the note on the server (or updates it) and returns its link. */
export function publishNote(noteId: string): Promise<string> {
  return serial(noteId, async () => {
    await flushSaves();
    const old = await repo.getShare(noteId);
    const slug = old?.slug || newSlug();
    const { url, warnings, publishedAt } = await upload(noteId, slug);
    await repo.saveShare(noteId, { slug, public: 1, published_at: publishedAt });
    useUI.getState().bump();
    for (const w of warnings) toast(w, { tone: "error" });
    return url;
  });
}

/** Takes the page down: the link answers 404 from now on. */
export function unpublishNote(noteId: string): Promise<void> {
  return serial(noteId, async () => {
    const old = await repo.getShare(noteId);
    if (!old) return;
    await Share.unpublish(old.slug);
    await repo.saveShare(noteId, { public: 0 });
    useUI.getState().bump();
  });
}

/** A new link for the note; the old one stops working for good. */
export function rotateLink(noteId: string): Promise<string | null> {
  return serial(noteId, async () => {
    const old = await repo.getShare(noteId);
    if (old) await Share.unpublish(old.slug);
    const slug = newSlug();
    if (!old?.public) {
      await repo.saveShare(noteId, { slug, public: 0 });
      useUI.getState().bump();
      return null;
    }
    await flushSaves();
    const { url, publishedAt } = await upload(noteId, slug);
    await repo.saveShare(noteId, { slug, public: 1, published_at: publishedAt });
    useUI.getState().bump();
    return url;
  });
}

export async function setAutoUpdate(noteId: string, on: boolean) {
  const old = await repo.getShare(noteId);
  await repo.saveShare(noteId, { slug: old?.slug || newSlug(), auto: on ? 1 : 0 });
  useUI.getState().bump();
  if (on) scheduleCheck(2_000);
}

// ---------- Keeping the server in step ----------

let running = false;

/**
 * Takes down pages of notes in the trash or gone, and uploads auto-updating
 * notes that changed since. Runs after edits settle and every few minutes.
 */
export async function reconcileShares(): Promise<void> {
  if (running || !useShare.getState().settings?.connected) return;
  running = true;
  try {
    for (const s of await repo.listShares()) {
      if (!s.public) continue;
      try {
        if (s.note_state !== "live") {
          await unpublishNote(s.id);
        } else if (s.auto && s.note_updated_at && s.note_updated_at > (s.published_at ?? 0)) {
          await serial(s.id, async () => {
            const { publishedAt } = await upload(s.id, s.slug);
            await repo.saveShare(s.id, { public: 1, published_at: publishedAt });
          });
        }
      } catch (e) {
        console.warn("share", s.id, e);
      }
    }
  } finally {
    running = false;
  }
}

let checkTimer: number | undefined;
function scheduleCheck(ms: number) {
  clearTimeout(checkTimer);
  checkTimer = window.setTimeout(() => void reconcileShares(), ms);
}

let started = false;
/** Loads the settings and keeps shared pages in step. Call once at startup. */
export async function startShareSync() {
  if (!isMyGo()) return;
  const s = useShare.getState().settings ?? (await loadShareSettings().catch(() => null));
  if (started || !s?.connected) return;
  started = true;
  let lastRev = useUI.getState().rev;
  useUI.subscribe((st) => {
    if (st.rev === lastRev) return;
    lastRev = st.rev;
    scheduleCheck(30_000);
  });
  window.setInterval(() => void reconcileShares(), 5 * 60_000);
  scheduleCheck(10_000);
}

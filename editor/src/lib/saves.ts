// Pending saves: editors debounce their writes, and some moments (a sync
// reading the database, the window being made again) need them done first.

/** Editors listen for this and save pending text right away. */
export const FLUSH_EVENT = "dn:flush";

const inflight = new Set<Promise<unknown>>();

/** Counts a save as in flight until it settles. */
export function trackSave<T>(p: Promise<T>): Promise<T> {
  inflight.add(p);
  void p.finally(() => inflight.delete(p)).catch(() => {});
  return p;
}

/** Asks every editor to save now, and waits until those saves are written. */
export async function flushSaves(): Promise<void> {
  window.dispatchEvent(new Event(FLUSH_EVENT));
  await Promise.allSettled([...inflight]);
}

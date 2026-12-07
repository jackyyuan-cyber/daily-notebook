// Sync runs in Go; the page only hears what it replaced (events.docReplaced)
// and whether it is set up, for the messages that mention it.
import { create } from "zustand";

interface SyncState {
  /** Bumped per id (note, attachment) sync replaced, so open documents reload. */
  versions: Record<string, number>;
  /** Bumped after every sync that replaced anything: missing images try again. */
  epoch: number;
  /** Whether sync is set up (Cloud.settings().provider). */
  provider: boolean;
}

export const useSync = create<SyncState>(() => ({ versions: {}, epoch: 0, provider: false }));

/** Sync replaced these ids: documents and pictures showing them load again. */
export function replaced(ids: string[]) {
  const versions = { ...useSync.getState().versions };
  for (const id of ids) versions[id] = (versions[id] ?? 0) + 1;
  useSync.setState((s) => ({ versions, epoch: s.epoch + 1 }));
}

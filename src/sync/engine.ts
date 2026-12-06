// The sync algorithm, independent of where the data goes.
//
// Remote layout: one object per row, "<table>/<id>.json", holding the row as
// JSON (encrypted by the transport when enabled). There is no shared index
// file, so two devices syncing at once cannot overwrite each other's list.
// Video files are separate binary objects, moved with pushFile.
//
// One run:
//   1. list remote objects; those whose ETag differs from what we last saw
//      are downloaded and merged row by row;
//   2. local rows changed since their last sync (updated_at > base) upload;
//   3. rows purged locally have their objects deleted, and objects that
//      vanished remotely (purged on another device) are deleted here.
// A row changed on both sides keeps the newer version; for notes the older
// one is kept as a "conflict copy" so no writing is ever lost.
//
// Two things keep devices that disagree from losing edits (migration 11):
// a local edit always moves updated_at past what the row held (a trigger),
// so one made after pulling a row stamped by a clock that runs ahead still
// counts as unsynced; and fields a newer version wrote that this one does not
// know are kept in sync_extra and sent back with the row.
import type { Driver, Param, Row } from "../db/driver";
import { newId } from "../lib/id";

export interface RemoteObject {
  key: string;
  etag: string;
}

export interface RemoteListing {
  /** Changes when the remote is wiped and re-created. */
  id: string;
  objects: RemoteObject[];
}

export interface Remote {
  list(): Promise<RemoteListing>;
  get(key: string): Promise<string>;
  put(key: string, body: string): Promise<string>;
  del(key: string): Promise<void>;
  /** Uploads a media file (by its name in the media folder). */
  pushFile?(file: string): Promise<void>;
  /** Removes a media file remotely; a missing one is fine. */
  deleteFile?(file: string): Promise<void>;
}

/** The synced tables and their columns. Remote fields not listed are carried along unread (sync_extra). */
export const TABLES = {
  // Images first: a note never arrives on another device before its images.
  attachments: ["id", "mime", "data", "width", "height", "size", "created_at", "updated_at", "deleted_at"],
  // Video rows; their files move with pushFile, before the row.
  media: ["id", "name", "mime", "file", "size", "width", "height", "created_at", "updated_at", "deleted_at"],
  folders: ["id", "name", "parent_id", "sort", "created_at", "updated_at", "deleted_at"],
  notes: [
    "id",
    "kind",
    "title",
    "content",
    "plain",
    "tags",
    "open_tasks",
    "folder_id",
    "journal_date",
    "pinned",
    "thumb",
    "image_count",
    "created_at",
    "updated_at",
    "deleted_at",
  ],
  todos: [
    "id",
    "title",
    "note",
    "done",
    "due_date",
    "priority",
    "completed_at",
    "sort",
    "created_at",
    "updated_at",
    "deleted_at",
  ],
  trips: [
    "id",
    "name",
    "start_date",
    "end_date",
    "budget",
    "cur",
    "rate",
    "members",
    "note",
    "archived",
    "created_at",
    "updated_at",
    "deleted_at",
  ],
  trip_plans: ["id", "trip_id", "title", "category", "cur", "amount", "sort", "created_at", "updated_at", "deleted_at"],
  trip_settlements: ["id", "trip_id", "from_id", "to_id", "amount", "date", "created_at", "updated_at", "deleted_at"],
  transactions: [
    "id",
    "type",
    "amount",
    "category",
    "note",
    "date",
    "trip_id",
    "plan_id",
    "cur",
    "orig_amount",
    "payer",
    "split",
    "sub_id",
    "created_at",
    "updated_at",
    "deleted_at",
  ],
  subscriptions: [
    "id",
    "name",
    "amount",
    "category",
    "unit",
    "every",
    "start_date",
    "track_from",
    "end_date",
    "note",
    "cur",
    "rate",
    "created_at",
    "updated_at",
    "deleted_at",
  ],
  shares: ["id", "slug", "public", "auto", "published_at", "created_at", "updated_at", "deleted_at"],
} as const;

export type Table = keyof typeof TABLES;
const TABLE_NAMES = Object.keys(TABLES) as Table[];
const KEY_RE = /^(attachments|media|folders|notes|todos|trips|trip_plans|trip_settlements|transactions|subscriptions|shares)\/([A-Za-z0-9_-]+)\.json$/;

export interface SyncResult {
  pulled: number;
  pushed: number;
  deleted: number;
  conflicts: number;
  /** Ids of rows changed by this run, so open editors can reload them. */
  changed: string[];
}

interface State {
  etag: string;
  base: number;
}

const keyOf = (tbl: Table, id: string) => `${tbl}/${id}.json`;

async function pool<T>(items: T[], size: number, fn: (item: T) => Promise<void>) {
  let i = 0;
  const workers = Array.from({ length: Math.min(size, items.length) }, async () => {
    while (i < items.length) await fn(items[i++]!);
  });
  await Promise.all(workers);
}

function pick(tbl: Table, row: Row): Row {
  const out: Row = {};
  for (const c of TABLES[tbl]) out[c] = row[c] ?? null;
  return out;
}

// BLOB columns travel as base64 inside the JSON object.
function toBase64(bytes: Uint8Array): string {
  let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

const fromBase64 = (s: string) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));

/** A row as stored remotely: picked columns, bytes as base64. */
function toWire(tbl: Table, row: Row): Row {
  const r = pick(tbl, row);
  if (r.data instanceof Uint8Array) r.data = toBase64(r.data);
  return r;
}

/** A remote row as stored locally. */
function fromWire(tbl: Table, row: Row): Row {
  const r = pick(tbl, row);
  if (tbl === "attachments" && typeof r.data === "string") r.data = fromBase64(r.data);
  return r;
}

const same = (tbl: Table, a: Row, b: Row) => JSON.stringify(toWire(tbl, a)) === JSON.stringify(toWire(tbl, b));

async function upsert(db: Driver, tbl: Table, row: Row) {
  const cols = TABLES[tbl];
  const r = fromWire(tbl, row);
  await db.execute(
    `INSERT OR REPLACE INTO ${tbl}(${cols.join(", ")}) VALUES (${cols.map(() => "?").join(", ")})`,
    cols.map((c) => r[c] as Param),
  );
}

/** The fields of a remote row that this version does not know. */
function extraOf(tbl: Table, row: Row): Row {
  const known = new Set<string>(TABLES[tbl]);
  const out: Row = {};
  for (const k of Object.keys(row).sort()) if (!known.has(k)) out[k] = row[k];
  return out;
}

/**
 * Keeps the unknown fields of the remote row, the newest ones whichever side
 * won: they cannot have been edited here.
 */
async function setExtra(db: Driver, tbl: Table, id: string, extra: Row) {
  if (Object.keys(extra).length === 0) {
    await db.execute(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, [tbl, id]);
  } else {
    await db.execute(
      `INSERT INTO sync_extra(tbl, id, fields) VALUES (?, ?, ?)
       ON CONFLICT(tbl, id) DO UPDATE SET fields = excluded.fields`,
      [tbl, id, JSON.stringify(extra)],
    );
  }
}

/**
 * Fields kept unread by an older version that this one knows: they go into
 * their columns, so the row does not upload without them. Writing them is not
 * an edit (updated_at stays).
 */
async function adoptKnownExtras(db: Driver) {
  const kept = await db.query<{ tbl: string; id: string; fields: string }>(`SELECT tbl, id, fields FROM sync_extra`);
  for (const r of kept) {
    if (!(r.tbl in TABLES)) continue;
    const tbl = r.tbl as Table;
    const extra = JSON.parse(r.fields) as Row;
    const known = TABLES[tbl].filter((c) => c in extra);
    if (known.length === 0) continue;
    const values = fromWire(tbl, extra);
    await db.execute(`UPDATE ${tbl} SET ${known.map((c) => `${c} = ?`).join(", ")} WHERE id = ?`, [
      ...known.map((c) => values[c] as Param),
      r.id,
    ]);
    await setExtra(db, tbl, r.id, extraOf(tbl, extra));
  }
}

async function setState(db: Driver, tbl: Table, id: string, s: State) {
  await db.execute(
    `INSERT INTO sync_state(tbl, id, etag, base) VALUES (?, ?, ?, ?)
     ON CONFLICT(tbl, id) DO UPDATE SET etag = excluded.etag, base = excluded.base`,
    [tbl, id, s.etag, s.base],
  );
}

/** Saves the losing side of a note conflict as a new, ordinary note. */
async function conflictCopy(db: Driver, note: Row) {
  const t = Date.now();
  const label =
    (note.title as string) || (note.kind === "journal" ? `${note.journal_date as string} 的日记` : "无标题");
  await upsert(db, "notes", {
    ...note,
    id: newId(),
    kind: "note",
    journal_date: null,
    title: `${label}（冲突副本）`,
    pinned: 0,
    created_at: t,
    updated_at: t,
    deleted_at: null,
  });
}

export interface SyncOptions {
  /**
   * Identifies the configured remote (bucket, region, prefix). Together with the
   * listing's id it scopes the per-row sync state: when either changes the
   * state resets and everything re-uploads; nothing local is deleted.
   */
  remoteId: string;
  concurrency?: number;
  onProgress?: (done: number, total: number) => void;
  /** Called after each upload with the count so far. */
  onPushed?: (pushed: number) => void;
}

export async function runSync(db: Driver, remote: Remote, opts: SyncOptions): Promise<SyncResult> {
  const result: SyncResult = { pulled: 0, pushed: 0, deleted: 0, conflicts: 0, changed: [] };
  const conc = opts.concurrency ?? 6;

  const listing = await remote.list();
  const remoteId = `${opts.remoteId}#${listing.id}`;

  // A different remote means the stored ETags and bases mean nothing.
  const [meta] = await db.query<{ value: string }>(`SELECT value FROM meta WHERE key = 'sync_remote'`);
  if (meta?.value !== remoteId) {
    await db.execute(`DELETE FROM sync_state`);
    await db.execute(
      `INSERT INTO meta(key, value) VALUES ('sync_remote', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
      [remoteId],
    );
  }

  const listed = listing.objects
    .map((o) => ({ ...o, m: KEY_RE.exec(o.key) }))
    .filter((o) => o.m)
    .map((o) => ({ tbl: o.m![1] as Table, id: o.m![2]!, etag: o.etag }));

  const stateRows = await db.query<{ tbl: Table; id: string; etag: string; base: number }>(`SELECT * FROM sync_state`);
  const state = new Map(stateRows.map((s) => [`${s.tbl}/${s.id}`, { etag: s.etag, base: s.base }]));

  const purgedRows = await db.query<{ tbl: Table; id: string }>(`SELECT tbl, id FROM sync_purged`);
  const purgedSet = new Set(purgedRows.map((p) => `${p.tbl}/${p.id}`));
  await adoptKnownExtras(db);

  // 1. Pull.
  const toPull = listed.filter((o) => state.get(`${o.tbl}/${o.id}`)?.etag !== o.etag);
  let done = 0;
  const total = toPull.length;
  await pool(toPull, conc, async (o) => {
    const remoteRow = JSON.parse(await remote.get(keyOf(o.tbl, o.id))) as Row;
    const [local] = await db.query(`SELECT * FROM ${o.tbl} WHERE id = ?`, [o.id]);
    const base = state.get(`${o.tbl}/${o.id}`)?.base;
    const rUpdated = Number(remoteRow.updated_at);

    if (!local) {
      // Edited elsewhere after we purged it: the edit wins, cancel the purge.
      if (purgedSet.delete(`${o.tbl}/${o.id}`)) {
        await db.execute(`DELETE FROM sync_purged WHERE tbl = ? AND id = ?`, [o.tbl, o.id]);
      }
      await upsert(db, o.tbl, remoteRow);
      result.pulled++;
      result.changed.push(o.id);
    } else if (same(o.tbl, local, remoteRow)) {
      // Nothing to do; just remember the ETag.
    } else {
      const lUpdated = Number(local.updated_at);
      const localDirty = base === undefined || lUpdated > base;
      if (!localDirty) {
        await upsert(db, o.tbl, remoteRow);
        result.pulled++;
        result.changed.push(o.id);
      } else {
        result.conflicts++;
        if (rUpdated >= lUpdated) {
          if (o.tbl === "notes" && !local.deleted_at && local.plain) await conflictCopy(db, local);
          await upsert(db, o.tbl, remoteRow);
          result.pulled++;
          result.changed.push(o.id);
        } else if (o.tbl === "notes" && !remoteRow.deleted_at && remoteRow.plain) {
          // Local wins and uploads below; keep the remote text as a copy.
          await conflictCopy(db, remoteRow);
        }
      }
    }
    await setExtra(db, o.tbl, o.id, extraOf(o.tbl, remoteRow));
    // Base is what the remote holds now: a newer local row still uploads.
    await setState(db, o.tbl, o.id, { etag: o.etag, base: rUpdated });
    state.set(`${o.tbl}/${o.id}`, { etag: o.etag, base: rUpdated });
    opts.onProgress?.(++done, total);
  });

  // 3a. Objects gone remotely were purged on another device.
  const present = new Set(listed.map((o) => `${o.tbl}/${o.id}`));
  for (const [k] of state) {
    if (present.has(k)) continue;
    const [tbl, id] = k.split("/") as [Table, string];
    await db.execute(`DELETE FROM ${tbl} WHERE id = ?`, [id]);
    await db.execute(`DELETE FROM sync_state WHERE tbl = ? AND id = ?`, [tbl, id]);
    await db.execute(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, [tbl, id]);
    result.deleted++;
    result.changed.push(id);
  }

  // 2. Push.
  for (const tbl of TABLE_NAMES) {
    const dirty = await db.query<Row & { synced: number | null }>(
      `SELECT t.*, s.id IS NOT NULL AS synced FROM ${tbl} t LEFT JOIN sync_state s ON s.tbl = ? AND s.id = t.id
       WHERE s.id IS NULL OR t.updated_at > s.base`,
      [tbl],
    );
    await pool(dirty, tbl === "media" ? 2 : conc, async (row) => {
      const id = row.id as string;
      if (tbl === "media") {
        const file = row.file as string;
        // The file goes up before the row that points at it, and away with
        // the row's tombstone.
        if (row.deleted_at) await remote.deleteFile?.(file);
        else if (!row.synced) await remote.pushFile?.(file);
      }
      const [kept] = await db.query<{ fields: string }>(`SELECT fields FROM sync_extra WHERE tbl = ? AND id = ?`, [tbl, id]);
      const extra = kept ? (JSON.parse(kept.fields) as Row) : {};
      const etag = await remote.put(keyOf(tbl, id), JSON.stringify({ ...toWire(tbl, row), ...extraOf(tbl, extra) }));
      await setState(db, tbl, id, { etag, base: Number(row.updated_at) });
      result.pushed++;
      opts.onPushed?.(result.pushed);
    });
  }

  // 3b. Purged locally: delete their objects.
  const purged = await db.query<{ tbl: Table; id: string }>(`SELECT tbl, id FROM sync_purged`);
  await pool(purged, conc, async (p) => {
    await remote.del(keyOf(p.tbl, p.id));
    await db.execute(`DELETE FROM sync_purged WHERE tbl = ? AND id = ?`, [p.tbl, p.id]);
    await db.execute(`DELETE FROM sync_state WHERE tbl = ? AND id = ?`, [p.tbl, p.id]);
    await db.execute(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, [p.tbl, p.id]);
    result.deleted++;
  });

  await db.execute(
    `INSERT INTO meta(key, value) VALUES ('last_sync_at', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
    [String(Date.now())],
  );
  return result;
}

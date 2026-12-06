// Every syncable table shares the same bookkeeping columns:
//   id          a random string id, stable across devices
//   created_at  / updated_at  epoch milliseconds
//   deleted_at  a tombstone instead of a hard delete, so deletions sync too
// The future sync engine pushes rows whose updated_at is newer than the last
// sync and resolves conflicts per row (newest wins, the loser kept as a copy).
import type { Driver, Stmt } from "./driver";

const MIGRATIONS: string[][] = [
  [
    `CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`,
    `CREATE TABLE IF NOT EXISTS folders (
      id TEXT PRIMARY KEY,
      name TEXT NOT NULL,
      sort REAL NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `CREATE TABLE IF NOT EXISTS notes (
      id TEXT PRIMARY KEY,
      kind TEXT NOT NULL DEFAULT 'note',
      title TEXT NOT NULL DEFAULT '',
      content TEXT NOT NULL DEFAULT '',
      plain TEXT NOT NULL DEFAULT '',
      tags TEXT NOT NULL DEFAULT '',
      open_tasks TEXT NOT NULL DEFAULT '[]',
      folder_id TEXT,
      journal_date TEXT,
      pinned INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `CREATE INDEX IF NOT EXISTS notes_kind_updated ON notes(kind, updated_at DESC)`,
    `CREATE INDEX IF NOT EXISTS notes_journal_date ON notes(journal_date)`,
    `CREATE TABLE IF NOT EXISTS todos (
      id TEXT PRIMARY KEY,
      title TEXT NOT NULL DEFAULT '',
      note TEXT NOT NULL DEFAULT '',
      done INTEGER NOT NULL DEFAULT 0,
      due_date TEXT,
      priority INTEGER NOT NULL DEFAULT 0,
      completed_at INTEGER,
      sort REAL NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `CREATE INDEX IF NOT EXISTS todos_done_due ON todos(done, due_date)`,
    `CREATE TABLE IF NOT EXISTS transactions (
      id TEXT PRIMARY KEY,
      type TEXT NOT NULL,
      amount INTEGER NOT NULL,
      category TEXT NOT NULL,
      note TEXT NOT NULL DEFAULT '',
      date TEXT NOT NULL,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `CREATE INDEX IF NOT EXISTS transactions_date ON transactions(date)`,
  ],
  [
    // What each row looked like at its last sync: the remote ETag we saw and
    // the updated_at we agreed on. A row is dirty when updated_at > base.
    `CREATE TABLE IF NOT EXISTS sync_state (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      etag TEXT NOT NULL,
      base INTEGER NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
    // Rows deleted for good locally, whose remote objects must go too.
    `CREATE TABLE IF NOT EXISTS sync_purged (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
  ],
  [
    // Images pasted or dropped into notes. Notes refer to them by id; the
    // bytes live here so they sync (and encrypt) like everything else.
    `CREATE TABLE IF NOT EXISTS attachments (
      id TEXT PRIMARY KEY,
      mime TEXT NOT NULL,
      data BLOB NOT NULL,
      width INTEGER NOT NULL DEFAULT 0,
      height INTEGER NOT NULL DEFAULT 0,
      size INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
  ],
  [
    // The first image and the image count, kept in step with content on
    // save, so lists can show thumbnails without reading whole documents.
    `ALTER TABLE notes ADD COLUMN thumb TEXT`,
    `ALTER TABLE notes ADD COLUMN image_count INTEGER DEFAULT 0`,
  ],
  [
    // Videos: the bytes are a file in PathUserData/media (too large for a
    // row); this row names it and syncs like any other.
    `CREATE TABLE IF NOT EXISTS media (
      id TEXT PRIMARY KEY,
      name TEXT NOT NULL DEFAULT '',
      mime TEXT NOT NULL DEFAULT '',
      file TEXT NOT NULL,
      size INTEGER NOT NULL DEFAULT 0,
      width INTEGER NOT NULL DEFAULT 0,
      height INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
  ],
  [
    // Nested folders: null for a top-level folder. A parent that is missing,
    // deleted or part of a cycle (possible after a sync merge) is treated as
    // top level when the tree is built; see lib/folderTree.
    `ALTER TABLE folders ADD COLUMN parent_id TEXT`,
  ],
  [
    // Trips and other occasions with a budget. members is a JSON array of
    // {id, name}, not counting me ("me"); cur is a foreign currency code, ""
    // for none, and rate how many CNY one unit of it costs.
    `CREATE TABLE IF NOT EXISTS trips (
      id TEXT PRIMARY KEY,
      name TEXT NOT NULL DEFAULT '',
      start_date TEXT,
      end_date TEXT,
      budget INTEGER NOT NULL DEFAULT 0,
      cur TEXT NOT NULL DEFAULT '',
      rate REAL NOT NULL DEFAULT 1,
      members TEXT NOT NULL DEFAULT '[]',
      note TEXT NOT NULL DEFAULT '',
      archived INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    // Planned spending: one line of the budget, in CNY or the trip currency.
    `CREATE TABLE IF NOT EXISTS trip_plans (
      id TEXT PRIMARY KEY,
      trip_id TEXT NOT NULL,
      title TEXT NOT NULL DEFAULT '',
      category TEXT NOT NULL DEFAULT 'other',
      cur TEXT NOT NULL DEFAULT '',
      amount INTEGER NOT NULL DEFAULT 0,
      sort REAL NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `CREATE INDEX IF NOT EXISTS trip_plans_trip ON trip_plans(trip_id)`,
    // Money handed between members to even up (CNY cents); not spending.
    `CREATE TABLE IF NOT EXISTS trip_settlements (
      id TEXT PRIMARY KEY,
      trip_id TEXT NOT NULL,
      from_id TEXT NOT NULL,
      to_id TEXT NOT NULL,
      amount INTEGER NOT NULL DEFAULT 0,
      date TEXT NOT NULL,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    // A trip's actual spending is an ordinary transaction whose amount is my
    // share in CNY, so monthly stats count it as they are. The whole bill is
    // orig_amount in cur ("" for CNY), paid by payer, split per split (JSON).
    `ALTER TABLE transactions ADD COLUMN trip_id TEXT`,
    `ALTER TABLE transactions ADD COLUMN plan_id TEXT`,
    `ALTER TABLE transactions ADD COLUMN cur TEXT`,
    `ALTER TABLE transactions ADD COLUMN orig_amount INTEGER`,
    `ALTER TABLE transactions ADD COLUMN payer TEXT`,
    `ALTER TABLE transactions ADD COLUMN split TEXT`,
    `CREATE INDEX IF NOT EXISTS transactions_trip ON transactions(trip_id)`,
  ],
  [
    // Notes shared as web pages on the user's share server, one row per note
    // (id is the note's id). slug is the random part of the link; public is
    // whether it is on the server now; published_at is the note's updated_at
    // when it was last uploaded; auto re-uploads it after edits.
    `CREATE TABLE IF NOT EXISTS shares (
      id TEXT PRIMARY KEY,
      slug TEXT NOT NULL,
      public INTEGER NOT NULL DEFAULT 0,
      auto INTEGER NOT NULL DEFAULT 0,
      published_at INTEGER,
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
  ],
  [
    // Subscriptions: amount (cents; see the next migration for other
    // currencies) charged every `every` `unit`s
    // (week / month / year) from start_date. Each charge is recorded as a
    // transaction with sub_id, once on or after track_from and before
    // end_date (the day it was stopped); see lib/subscription.
    `CREATE TABLE IF NOT EXISTS subscriptions (
      id TEXT PRIMARY KEY,
      name TEXT NOT NULL DEFAULT '',
      amount INTEGER NOT NULL DEFAULT 0,
      category TEXT NOT NULL DEFAULT 'software',
      unit TEXT NOT NULL DEFAULT 'month',
      every INTEGER NOT NULL DEFAULT 1,
      start_date TEXT NOT NULL,
      track_from TEXT NOT NULL,
      end_date TEXT,
      note TEXT NOT NULL DEFAULT '',
      created_at INTEGER NOT NULL,
      updated_at INTEGER NOT NULL,
      deleted_at INTEGER
    )`,
    `ALTER TABLE transactions ADD COLUMN sub_id TEXT`,
    `CREATE INDEX IF NOT EXISTS transactions_sub ON transactions(sub_id)`,
  ],
  [
    // A subscription charged in a foreign currency: amount is in hundredths
    // of cur ("" for CNY) and rate how many CNY one unit costs. Its charges
    // are recorded in CNY, with the original in transactions.cur/orig_amount.
    `ALTER TABLE subscriptions ADD COLUMN cur TEXT NOT NULL DEFAULT ''`,
    `ALTER TABLE subscriptions ADD COLUMN rate REAL NOT NULL DEFAULT 1`,
  ],
  [
    // A local edit always moves updated_at forward, past what the row held,
    // even when this device's clock is behind the one that wrote it last;
    // sync counts a row as edited by updated_at > the synced one. Rows the
    // sync writes are replaced whole, which fires no UPDATE trigger.
    // sync_extra holds the fields of synced rows that a newer version wrote
    // and this one does not know, to send them back (sync/engine).
    `CREATE TABLE IF NOT EXISTS sync_extra (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      fields TEXT NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
    ...[
      "attachments",
      "media",
      "folders",
      "notes",
      "todos",
      "trips",
      "trip_plans",
      "trip_settlements",
      "transactions",
      "subscriptions",
      "shares",
    ].map(
      (t) =>
        `CREATE TRIGGER IF NOT EXISTS ${t}_clock AFTER UPDATE OF updated_at ON ${t} WHEN NEW.updated_at <= OLD.updated_at BEGIN UPDATE ${t} SET updated_at = OLD.updated_at + 1 WHERE id = NEW.id; END`,
    ),
  ],
  [
    // Lists, counts, folders and tags of live notes from indexes alone:
    // deleted_at comes after the long text columns, so without these every
    // such query reads each note's whole text.
    `CREATE INDEX IF NOT EXISTS notes_live ON notes(kind, pinned DESC, updated_at DESC) WHERE deleted_at IS NULL`,
    `CREATE INDEX IF NOT EXISTS notes_live_folder ON notes(kind, folder_id) WHERE deleted_at IS NULL AND folder_id IS NOT NULL`,
    `CREATE INDEX IF NOT EXISTS notes_live_tags ON notes(kind, tags) WHERE deleted_at IS NULL AND tags <> ''`,
  ],
];

export async function migrate(db: Driver): Promise<void> {
  await db.execute(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`);
  const rows = await db.query<{ value: string }>(`SELECT value FROM meta WHERE key = 'schema_version'`);
  let version = rows[0] ? Number(rows[0].value) : 0;
  while (version < MIGRATIONS.length) {
    const stmts: Stmt[] = MIGRATIONS[version]!.map((sql) => ({ sql }));
    version++;
    stmts.push({
      sql: `INSERT INTO meta(key, value) VALUES ('schema_version', ?)
            ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
      params: [String(version)],
    });
    await db.transaction(stmts);
  }
}

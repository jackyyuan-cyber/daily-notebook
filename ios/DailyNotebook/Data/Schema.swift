// The same tables and migrations as the Mac app (src/db/schema.ts), statement
// for statement, so both read each other's records once sync is in place.
// Every syncable table has id, created_at / updated_at (epoch ms) and
// deleted_at (a tombstone, so deletions sync too). Add new migrations at the
// end, in step with the Mac app; never edit one that has shipped.
import Foundation

enum Schema {
    static let migrations: [[String]] = [
        [
            "CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)",
            "CREATE TABLE IF NOT EXISTS folders ( id TEXT PRIMARY KEY, name TEXT NOT NULL, sort REAL NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE TABLE IF NOT EXISTS notes ( id TEXT PRIMARY KEY, kind TEXT NOT NULL DEFAULT 'note', title TEXT NOT NULL DEFAULT '', content TEXT NOT NULL DEFAULT '', plain TEXT NOT NULL DEFAULT '', tags TEXT NOT NULL DEFAULT '', open_tasks TEXT NOT NULL DEFAULT '[]', folder_id TEXT, journal_date TEXT, pinned INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE INDEX IF NOT EXISTS notes_kind_updated ON notes(kind, updated_at DESC)",
            "CREATE INDEX IF NOT EXISTS notes_journal_date ON notes(journal_date)",
            "CREATE TABLE IF NOT EXISTS todos ( id TEXT PRIMARY KEY, title TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '', done INTEGER NOT NULL DEFAULT 0, due_date TEXT, priority INTEGER NOT NULL DEFAULT 0, completed_at INTEGER, sort REAL NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE INDEX IF NOT EXISTS todos_done_due ON todos(done, due_date)",
            "CREATE TABLE IF NOT EXISTS transactions ( id TEXT PRIMARY KEY, type TEXT NOT NULL, amount INTEGER NOT NULL, category TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', date TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE INDEX IF NOT EXISTS transactions_date ON transactions(date)",
        ],
        [
            "CREATE TABLE IF NOT EXISTS sync_state ( tbl TEXT NOT NULL, id TEXT NOT NULL, etag TEXT NOT NULL, base INTEGER NOT NULL, PRIMARY KEY (tbl, id) )",
            "CREATE TABLE IF NOT EXISTS sync_purged ( tbl TEXT NOT NULL, id TEXT NOT NULL, PRIMARY KEY (tbl, id) )",
        ],
        [
            "CREATE TABLE IF NOT EXISTS attachments ( id TEXT PRIMARY KEY, mime TEXT NOT NULL, data BLOB NOT NULL, width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0, size INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
        ],
        [
            "ALTER TABLE notes ADD COLUMN thumb TEXT",
            "ALTER TABLE notes ADD COLUMN image_count INTEGER DEFAULT 0",
        ],
        [
            "CREATE TABLE IF NOT EXISTS media ( id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', mime TEXT NOT NULL DEFAULT '', file TEXT NOT NULL, size INTEGER NOT NULL DEFAULT 0, width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
        ],
        [
            "ALTER TABLE folders ADD COLUMN parent_id TEXT",
        ],
        [
            "CREATE TABLE IF NOT EXISTS trips ( id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', start_date TEXT, end_date TEXT, budget INTEGER NOT NULL DEFAULT 0, cur TEXT NOT NULL DEFAULT '', rate REAL NOT NULL DEFAULT 1, members TEXT NOT NULL DEFAULT '[]', note TEXT NOT NULL DEFAULT '', archived INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE TABLE IF NOT EXISTS trip_plans ( id TEXT PRIMARY KEY, trip_id TEXT NOT NULL, title TEXT NOT NULL DEFAULT '', category TEXT NOT NULL DEFAULT 'other', cur TEXT NOT NULL DEFAULT '', amount INTEGER NOT NULL DEFAULT 0, sort REAL NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "CREATE INDEX IF NOT EXISTS trip_plans_trip ON trip_plans(trip_id)",
            "CREATE TABLE IF NOT EXISTS trip_settlements ( id TEXT PRIMARY KEY, trip_id TEXT NOT NULL, from_id TEXT NOT NULL, to_id TEXT NOT NULL, amount INTEGER NOT NULL DEFAULT 0, date TEXT NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "ALTER TABLE transactions ADD COLUMN trip_id TEXT",
            "ALTER TABLE transactions ADD COLUMN plan_id TEXT",
            "ALTER TABLE transactions ADD COLUMN cur TEXT",
            "ALTER TABLE transactions ADD COLUMN orig_amount INTEGER",
            "ALTER TABLE transactions ADD COLUMN payer TEXT",
            "ALTER TABLE transactions ADD COLUMN split TEXT",
            "CREATE INDEX IF NOT EXISTS transactions_trip ON transactions(trip_id)",
        ],
        [
            "CREATE TABLE IF NOT EXISTS shares ( id TEXT PRIMARY KEY, slug TEXT NOT NULL, public INTEGER NOT NULL DEFAULT 0, auto INTEGER NOT NULL DEFAULT 0, published_at INTEGER, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
        ],
        [
            "CREATE TABLE IF NOT EXISTS subscriptions ( id TEXT PRIMARY KEY, name TEXT NOT NULL DEFAULT '', amount INTEGER NOT NULL DEFAULT 0, category TEXT NOT NULL DEFAULT 'software', unit TEXT NOT NULL DEFAULT 'month', every INTEGER NOT NULL DEFAULT 1, start_date TEXT NOT NULL, track_from TEXT NOT NULL, end_date TEXT, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, deleted_at INTEGER )",
            "ALTER TABLE transactions ADD COLUMN sub_id TEXT",
            "CREATE INDEX IF NOT EXISTS transactions_sub ON transactions(sub_id)",
        ],
        [
            "ALTER TABLE subscriptions ADD COLUMN cur TEXT NOT NULL DEFAULT ''",
            "ALTER TABLE subscriptions ADD COLUMN rate REAL NOT NULL DEFAULT 1",
        ],
        // A local edit always moves updated_at forward, past what the row
        // held, even when this device's clock is behind the one that wrote it
        // last; sync counts a row as edited by updated_at > the synced one.
        // Rows the sync writes are replaced whole, which fires no UPDATE
        // trigger. sync_extra holds the fields of synced rows that a newer
        // version wrote and this one does not know, to send them back.
        [
            "CREATE TABLE IF NOT EXISTS sync_extra ( tbl TEXT NOT NULL, id TEXT NOT NULL, fields TEXT NOT NULL, PRIMARY KEY (tbl, id) )",
        ]
            + [
                "attachments", "media", "folders", "notes", "todos", "trips", "trip_plans", "trip_settlements", "transactions",
                "subscriptions", "shares",
            ].map {
                "CREATE TRIGGER IF NOT EXISTS \($0)_clock AFTER UPDATE OF updated_at ON \($0) WHEN NEW.updated_at <= OLD.updated_at BEGIN UPDATE \($0) SET updated_at = OLD.updated_at + 1 WHERE id = NEW.id; END"
            },
        // Lists, counts, folders and tags of live notes from indexes alone:
        // deleted_at comes after the long text columns, so without these
        // every such query reads each note's whole text.
        [
            "CREATE INDEX IF NOT EXISTS notes_live ON notes(kind, pinned DESC, updated_at DESC) WHERE deleted_at IS NULL",
            "CREATE INDEX IF NOT EXISTS notes_live_folder ON notes(kind, folder_id) WHERE deleted_at IS NULL AND folder_id IS NOT NULL",
            "CREATE INDEX IF NOT EXISTS notes_live_tags ON notes(kind, tags) WHERE deleted_at IS NULL AND tags <> ''",
        ],
    ]

    static func migrate(_ db: Database) throws {
        try db.execute("CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)")
        var version = try db.query("SELECT value FROM meta WHERE key = 'schema_version'").first.flatMap { Int($0.string("value")) } ?? 0
        while version < migrations.count {
            let statements = migrations[version]
            version += 1
            try db.transaction {
                for sql in statements { try db.execute(sql) }
                try db.execute(
                    "INSERT INTO meta(key, value) VALUES ('schema_version', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                    [.text(String(version))])
            }
        }
    }
}

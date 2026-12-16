package store

import (
	"fmt"
	"strconv"

	"github.com/egoist/mygo/plugins/sqlite"
)

// migrations is schema.ts's MIGRATIONS, statement for statement: migration i
// (0-based) brings a database from schema_version i to i+1. Never edit one
// that shipped; append a new one (and to the TypeScript, while it lives).
var migrations = [][]string{
	{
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
	},
	{
		`CREATE TABLE IF NOT EXISTS sync_state (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      etag TEXT NOT NULL,
      base INTEGER NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
		`CREATE TABLE IF NOT EXISTS sync_purged (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
	},
	{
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
	},
	{
		`ALTER TABLE notes ADD COLUMN thumb TEXT`,
		`ALTER TABLE notes ADD COLUMN image_count INTEGER DEFAULT 0`,
	},
	{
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
	},
	{
		`ALTER TABLE folders ADD COLUMN parent_id TEXT`,
	},
	{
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
		`ALTER TABLE transactions ADD COLUMN trip_id TEXT`,
		`ALTER TABLE transactions ADD COLUMN plan_id TEXT`,
		`ALTER TABLE transactions ADD COLUMN cur TEXT`,
		`ALTER TABLE transactions ADD COLUMN orig_amount INTEGER`,
		`ALTER TABLE transactions ADD COLUMN payer TEXT`,
		`ALTER TABLE transactions ADD COLUMN split TEXT`,
		`CREATE INDEX IF NOT EXISTS transactions_trip ON transactions(trip_id)`,
	},
	{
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
	},
	{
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
	},
	{
		`ALTER TABLE subscriptions ADD COLUMN cur TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE subscriptions ADD COLUMN rate REAL NOT NULL DEFAULT 1`,
	},
	{
		`CREATE TABLE IF NOT EXISTS sync_extra (
      tbl TEXT NOT NULL,
      id TEXT NOT NULL,
      fields TEXT NOT NULL,
      PRIMARY KEY (tbl, id)
    )`,
		// One clock trigger per synced table, in this order.
	},
	{
		`CREATE INDEX IF NOT EXISTS notes_live ON notes(kind, pinned DESC, updated_at DESC) WHERE deleted_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS notes_live_folder ON notes(kind, folder_id) WHERE deleted_at IS NULL AND folder_id IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS notes_live_tags ON notes(kind, tags) WHERE deleted_at IS NULL AND tags <> ''`,
	},
	{
		// The remote versions a synced row was made from (a JSON list of
		// ETags, newest first); NULL when that is not known.
		`ALTER TABLE sync_state ADD COLUMN trail TEXT`,
	},
	{
		// Mail (mail.go): the Gmail accounts connected on this Mac and what
		// the daily sort made of their messages. Neither is in SyncTables:
		// the mail itself stays at Gmail, and each Mac connects on its own.
		`CREATE TABLE IF NOT EXISTS mail_accounts (
      id TEXT PRIMARY KEY,
      email TEXT NOT NULL UNIQUE,
      added_at INTEGER NOT NULL,
      synced_at INTEGER,
      last_error TEXT NOT NULL DEFAULT '',
      cursor INTEGER NOT NULL DEFAULT 0
    )`,
		`CREATE TABLE IF NOT EXISTS mail_messages (
      id TEXT PRIMARY KEY,
      account_id TEXT NOT NULL,
      gmail_id TEXT NOT NULL,
      thread_id TEXT NOT NULL DEFAULT '',
      sender TEXT NOT NULL DEFAULT '',
      sender_addr TEXT NOT NULL DEFAULT '',
      subject TEXT NOT NULL DEFAULT '',
      snippet TEXT NOT NULL DEFAULT '',
      hints TEXT NOT NULL DEFAULT '',
      received_at INTEGER NOT NULL,
      category TEXT NOT NULL DEFAULT '',
      summary TEXT NOT NULL DEFAULT '',
      bill_payee TEXT NOT NULL DEFAULT '',
      bill_amount TEXT NOT NULL DEFAULT '',
      bill_due TEXT,
      bill_checked INTEGER NOT NULL DEFAULT 0,
      todo_id TEXT,
      created_at INTEGER NOT NULL
    )`,
		`CREATE INDEX IF NOT EXISTS mail_by_time ON mail_messages(received_at DESC)`,
		`CREATE INDEX IF NOT EXISTS mail_by_account ON mail_messages(account_id, received_at DESC)`,
	},
	{
		// Whether a sorted message was on screen in 邮件, for the sidebar's
		// count of new mail. What was sorted before this counts as seen.
		`ALTER TABLE mail_messages ADD COLUMN seen INTEGER NOT NULL DEFAULT 0`,
		`UPDATE mail_messages SET seen = 1 WHERE category <> ''`,
	},
}

// clockTables are the tables migration 11 gives an updated_at clock trigger.
var clockTables = []string{"attachments", "media", "folders", "notes", "todos", "trips", "trip_plans", "trip_settlements", "transactions", "subscriptions", "shares"}

func init() {
	// A local edit always moves updated_at forward, past what the row held,
	// even when this device's clock is behind the one that wrote it last.
	for _, t := range clockTables {
		migrations[10] = append(migrations[10], fmt.Sprintf(`CREATE TRIGGER IF NOT EXISTS %[1]s_clock AFTER UPDATE OF updated_at ON %[1]s WHEN NEW.updated_at <= OLD.updated_at BEGIN UPDATE %[1]s SET updated_at = OLD.updated_at + 1 WHERE id = NEW.id; END`, t))
	}
}

// SchemaVersion is the version a migrated database records.
func SchemaVersion() int { return len(migrations) }

// migrate brings the database to the current schema the way schema.ts's
// migrate does: meta's 'schema_version' (a decimal string) names how many
// migrations ran; each runs in one transaction with the new version.
func migrate(s *Store) error { return migrateTo(s, len(migrations)) }

// migrateTo runs migrations up to version target (tests use it to make an
// older database).
func migrateTo(s *Store, target int) error {
	if _, err := s.exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err != nil {
		return err
	}
	version, err := s.schemaVersion()
	if err != nil {
		return err
	}
	for version < target {
		stmts := make([]sqlite.Statement, 0, len(migrations[version])+1)
		for _, sql := range migrations[version] {
			stmts = append(stmts, stmt(sql))
		}
		version++
		stmts = append(stmts, stmt(`INSERT INTO meta(key, value) VALUES ('schema_version', ?)
            ON CONFLICT(key) DO UPDATE SET value = excluded.value`, strconv.Itoa(version)))
		if err := s.tx(stmts); err != nil {
			return fmt.Errorf("store: migration %d: %w", version, err)
		}
	}
	return nil
}

// schemaVersion reads the recorded version, 0 for a new database. A value
// that is not a number is an error (the TypeScript got NaN and skipped
// migrating).
func (s *Store) schemaVersion() (int, error) {
	r, err := s.query(`SELECT value FROM meta WHERE key = 'schema_version'`)
	if err != nil || len(r.Values) == 0 {
		return 0, err
	}
	rows, err := scanAll[struct {
		Value string `json:"value"`
	}](r)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(rows[0].Value)
	if err != nil {
		return 0, fmt.Errorf("store: schema_version %q: %w", rows[0].Value, err)
	}
	return n, nil
}

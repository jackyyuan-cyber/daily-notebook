// Package store is Daily Notebook's data layer: the SQLite database every
// module reads and writes, ported from the TypeScript src/db (schema.ts,
// repo.ts) with the same SQL, so a database written by either is the
// other's. Components never write SQL themselves.
//
// Every syncable table shares the same bookkeeping columns: id (a random
// string, stable across devices), created_at / updated_at (epoch ms) and
// deleted_at (a tombstone instead of a hard delete, so deletions sync too).
package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sqlite"
)

// DBFileName is the database's file name in the app's user-data folder,
// the name the web UI opened with the SQLite plugin's open("notebook.db").
const DBFileName = "notebook.db"

// ChangeSource says who wrote a change.
type ChangeSource string

const (
	// ChangeLocal is an edit made on this device: it needs uploading.
	ChangeLocal ChangeSource = "local"
	// ChangeSync is a row the sync engine wrote: views refresh, but it is
	// not a local edit to sync again.
	ChangeSync ChangeSource = "sync"
	// ChangeSystem is housekeeping that leaves updated_at alone (thumbnail
	// backfill): views may refresh, nothing needs uploading.
	ChangeSystem ChangeSource = "system"
)

// Change describes a committed write, for views to refresh and the sync
// engine to schedule an upload.
type Change struct {
	// Tables written, such as "notes" or "transactions".
	Tables []string `json:"tables"`
	// IDs of the rows written when known; empty when many or unknown.
	IDs    []string     `json:"ids,omitempty"`
	Source ChangeSource `json:"source"`
}

// Store is the open database. It is safe for concurrent use: SQLite calls
// serialize on the connection, and writes made of several steps (read, then
// write) run one at a time.
type Store struct {
	db *sqlite.DB

	// wmu serializes writes, so a read-then-write (moving a folder,
	// recording due subscription charges) never interleaves with another.
	wmu sync.Mutex

	lmu       sync.Mutex
	listeners map[int]func(Change)
	nextID    int

	// clock is the current time; tests replace it.
	clock func() time.Time
}

// OpenDefault opens notebook.db in the app's user-data folder,
// mygo.App.Path(mygo.PathUserData), exactly where the web UI's SQLite plugin
// kept it (~/Library/Application Support/Daily Notebook/notebook.db for the
// release app). Call it after the app's name is set (setupEnvironment in
// env.go), since the name decides the folder; or use OpenIn with
// currentEnv.DataDir.
func OpenDefault() (*Store, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return nil, err
	}
	return OpenIn(dir)
}

// OpenIn opens notebook.db in dir, creating the folder (0700) like the
// SQLite plugin did, and refusing a database file that is a symbolic link
// as it did.
func OpenIn(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, DBFileName)
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("store: database file may not be a symbolic link")
	}
	return Open(path)
}

// Open opens the database at path (its folder must exist), switches it to
// WAL like the web UI's driver did, migrates it to the current schema and
// fills thumbnails missing from older notes.
func Open(path string) (*Store, error) {
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, listeners: map[int]func(Change){}, clock: time.Now}
	if _, err := db.Execute(context.Background(), "PRAGMA journal_mode = WAL"); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(s); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := s.backfillThumbs(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database. Calling it again is harmless.
func (s *Store) Close() error { return s.db.Close() }

// OnChange calls fn after every committed write, on the writing goroutine,
// after the store's locks are released (fn may call the store). Keep it
// quick; hand off to the UI thread or a timer for real work. The returned
// function unsubscribes.
func (s *Store) OnChange(fn func(Change)) (unsubscribe func()) {
	s.lmu.Lock()
	id := s.nextID
	s.nextID++
	s.listeners[id] = fn
	s.lmu.Unlock()
	return func() {
		s.lmu.Lock()
		delete(s.listeners, id)
		s.lmu.Unlock()
	}
}

func (s *Store) emit(c Change) {
	if len(c.Tables) == 0 {
		return
	}
	if c.Source == "" {
		c.Source = ChangeLocal
	}
	s.lmu.Lock()
	keys := make([]int, 0, len(s.listeners))
	for k := range s.listeners {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	fns := make([]func(Change), 0, len(keys))
	for _, k := range keys {
		fns = append(fns, s.listeners[k])
	}
	s.lmu.Unlock()
	for _, fn := range fns {
		fn(c)
	}
}

// write runs fn alone among writes, then announces the change fn filled
// in, if it succeeded.
func (s *Store) write(fn func(c *Change) error) error {
	var c Change
	s.wmu.Lock()
	err := fn(&c)
	s.wmu.Unlock()
	if err == nil {
		s.emit(c)
	}
	return err
}

// add records tables and ids written into a change.
func (c *Change) add(table string, ids ...string) {
	if !slices.Contains(c.Tables, table) {
		c.Tables = append(c.Tables, table)
	}
	for _, id := range ids {
		if id != "" && !slices.Contains(c.IDs, id) {
			c.IDs = append(c.IDs, id)
		}
	}
}

func (s *Store) nowMs() int64  { return s.clock().UnixMilli() }
func (s *Store) today() string { return ToISODate(s.clock()) }

var bg = context.Background()

func (s *Store) exec(sql string, args ...any) (sqlite.Result, error) {
	return s.db.Execute(bg, sql, bindArgs(args)...)
}

func (s *Store) query(sql string, args ...any) (sqlite.Rows, error) {
	return s.db.Query(bg, sql, bindArgs(args)...)
}

// stmt is one statement of a transaction.
func stmt(sql string, args ...any) sqlite.Statement {
	return sqlite.Statement{SQL: sql, Args: bindArgs(args)}
}

// tx runs statements in one transaction (BEGIN IMMEDIATE), as the web UI's
// driver.transaction did.
func (s *Store) tx(stmts []sqlite.Statement) error {
	_, err := s.db.Transaction(bg, stmts)
	return err
}

// txResults is tx returning each statement's result.
func (s *Store) txResults(stmts []sqlite.Statement) ([]sqlite.Result, error) {
	return s.db.Transaction(bg, stmts)
}

func queryAll[T any](s *Store, sql string, args ...any) ([]T, error) {
	r, err := s.query(sql, args...)
	if err != nil {
		return nil, err
	}
	return scanAll[T](r)
}

// queryOne returns the first row, or nil when there is none.
func queryOne[T any](s *Store, sql string, args ...any) (*T, error) {
	rows, err := queryAll[T](s, sql, args...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

// marks returns n comma-separated placeholders.
func marks(n int) string {
	if n == 0 {
		return ""
	}
	b := make([]byte, 0, 2*n)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}

func strArgs(ids []string) []any {
	out := make([]any, len(ids))
	for i, id := range ids {
		out[i] = id
	}
	return out
}

const (
	live = "deleted_at IS NULL"
	// plainSQL is plain without surrounding blank lines (older rows kept them).
	plainSQL = "trim(plain, ' ' || char(10) || char(9))"
	day      = 24 * 3600_000
)

type sqliteStatement = sqlite.Statement

// sortStable sorts a slice stably by cmp, as Array.prototype.sort does.
func sortStable[T any](xs []T, cmp func(a, b T) int) { slices.SortStableFunc(xs, cmp) }

package store

import (
	"context"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

// testClock is a store clock that moves 1 ms on every reading, so rows
// written one after another have distinct times.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Millisecond)
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func (c *testClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// openTest opens a fresh store at 2026-12-06 10:00 local time.
func openTest(t *testing.T) (*Store, *testClock) {
	t.Helper()
	s, err := OpenIn(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	clk := &testClock{t: time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)}
	s.clock = clk.now
	return s, clk
}

func must[T any](t *testing.T) func(v T, err error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *Store, sql string, args ...any) int64 {
	t.Helper()
	r := must[*struct {
		N int64 `json:"n"`
	}](t)(queryOne[struct {
		N int64 `json:"n"`
	}](s, sql, args...))
	return r.N
}

func TestMigrationsFreshAndIdempotent(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenIn(dir)
	ok(t, err)
	eq(t, must[int](t)(s.schemaVersion()), 14)
	eq(t, SchemaVersion(), 14)
	eq(t, count(t, s, `SELECT COUNT(*) AS n FROM sqlite_master WHERE type = 'trigger' AND name LIKE '%_clock'`), int64(11))
	eq(t, must[string](t)(func() (string, error) { v, _, err := s.GetMeta("schema_version"); return v, err }()), "14")
	jm := must[sqlite.Rows](t)(s.query(`PRAGMA journal_mode`))
	eq(t, jm.Values[0][0], any("wal"))
	ok(t, s.Close())
	// Reopening changes nothing.
	s, err = OpenIn(dir)
	ok(t, err)
	defer s.Close()
	eq(t, must[int](t)(s.schemaVersion()), 14)
}

func TestMigrationUpgradeFromOlderVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	ok(t, err)
	old := &Store{db: db, clock: time.Now, listeners: map[int]func(Change){}}
	ok(t, migrateTo(old, 4)) // notes have thumb; no media, parent_id, trips…
	_, err = old.exec(`INSERT INTO notes(id, title, content, created_at, updated_at) VALUES ('n1', 'old', ?, 1, 1)`,
		`{"type":"doc","content":[{"type":"image","attrs":{"attachment":"a1"}}]}`)
	ok(t, err)
	_, err = old.exec(`INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'F', 1, 1)`)
	ok(t, err)
	_, err = old.exec(`INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at) VALUES ('t1', 'expense', 100, 'food', '2026-12-01', 1, 1)`)
	ok(t, err)
	eq(t, must[int](t)(old.schemaVersion()), 4)
	ok(t, db.Close())

	s, err := Open(path)
	ok(t, err)
	defer s.Close()
	eq(t, must[int](t)(s.schemaVersion()), 14)
	n := must[*Note](t)(s.GetNote("n1"))
	eq(t, *n.Thumb, "att:a1") // backfilled on open
	eq(t, n.ImageCount, int64(1))
	eq(t, n.UpdatedAt, int64(1)) // not an edit
	tree := must[*FolderTree](t)(s.ListFolders())
	eq(t, ids(tree.Roots), []string{"f1"})
	tx := must[*TransactionRow](t)(s.GetTransaction("t1"))
	if tx.TripID != nil || tx.SubID != nil {
		t.Fatal("new columns should be null")
	}
	// The clock trigger works on upgraded tables.
	_, err = s.exec(`UPDATE transactions SET updated_at = 0 WHERE id = 't1'`)
	ok(t, err)
	eq(t, must[*TransactionRow](t)(s.GetTransaction("t1")).UpdatedAt, int64(2))
}

func TestDatabaseMigratedByTypeScriptIsUpToDate(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	ok(t, err)
	_, err = db.Execute(context.Background(), `CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`)
	ok(t, err)
	_, err = db.Execute(context.Background(), `INSERT INTO meta VALUES ('schema_version', '14')`)
	ok(t, err)
	_, err = db.Execute(context.Background(), `CREATE TABLE notes (id TEXT PRIMARY KEY, thumb TEXT, content TEXT)`)
	ok(t, err)
	ok(t, db.Close())
	s, err := Open(path)
	ok(t, err)
	defer s.Close()
	// Nothing ran: no other tables were created.
	eq(t, count(t, s, `SELECT COUNT(*) AS n FROM sqlite_master WHERE name = 'shares'`), int64(0))
}

func TestClockTrigger(t *testing.T) {
	s, _ := openTest(t)
	id := must[string](t)(s.CreateTodo("x", nil))
	before := must[*Todo](t)(s.GetTodo(id)).UpdatedAt
	_, err := s.exec(`UPDATE todos SET title = 'y', updated_at = ? WHERE id = ?`, before-1000, id)
	ok(t, err)
	eq(t, must[*Todo](t)(s.GetTodo(id)).UpdatedAt, before+1)
}

func TestOnChange(t *testing.T) {
	s, _ := openTest(t)
	var mu sync.Mutex
	var got []Change
	stop := s.OnChange(func(c Change) {
		mu.Lock()
		got = append(got, c)
		mu.Unlock()
		// Listeners may call the store.
		_, _ = s.Counts()
	})
	id := must[string](t)(s.CreateNote(NewNote{}))
	ok(t, s.SetNoteTitle(id, "t"))
	_ = must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeAll)) // nothing due: no change
	ok(t, s.UpsertRow("todos", Row{"id": "r1", "title": "remote", "created_at": 1.0, "updated_at": 2.0, "done": 0.0, "priority": 0.0, "sort": 0.5, "note": ""}))
	stop()
	ok(t, s.SetNoteTitle(id, "u"))
	mu.Lock()
	defer mu.Unlock()
	eq(t, got, []Change{
		{Tables: []string{"notes"}, IDs: []string{id}, Source: ChangeLocal},
		{Tables: []string{"notes"}, IDs: []string{id}, Source: ChangeLocal},
		{Tables: []string{"todos"}, IDs: []string{"r1"}, Source: ChangeSync},
	})
}

func TestConcurrentUse(t *testing.T) {
	s, _ := openTest(t)
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				id, err := s.CreateNote(NewNote{Title: "n"})
				if err != nil {
					errs <- err
					return
				}
				if err := s.SaveNoteContent(id, NoteContentPatch{Content: "{}", Plain: "x", Tags: []string{"t"}}); err != nil {
					errs <- err
					return
				}
				if _, err := s.ListNotes(NoteFilter{}); err != nil {
					errs <- err
					return
				}
				if _, err := s.ListTransactions("2026-12", ScopeAll); err != nil {
					errs <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	eq(t, must[Counts](t)(s.Counts()).Notes, int64(80))
	eq(t, must[[]TagCount](t)(s.ListTags()), []TagCount{{"t", 80}})
}

func TestOpenInRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(t.TempDir(), "x.db")
	s, err := Open(other)
	ok(t, err)
	s.Close()
	ok(t, symlink(other, filepath.Join(dir, DBFileName)))
	if _, err := OpenIn(dir); err == nil {
		t.Fatal("symlink should be refused")
	}
}

func sorted(xs []string) []string {
	xs = slices.Clone(xs)
	slices.Sort(xs)
	return xs
}

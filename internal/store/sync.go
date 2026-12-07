package store

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Generic row access for the sync engine (src/sync/engine.ts), which moves
// rows by table without knowing their types.

// SyncTable is a synced table and the columns that travel.
type SyncTable struct {
	Name    string
	Columns []string
}

// SyncTables are the synced tables in push order (engine.ts TABLES):
// images first, so a note never arrives on another device before its
// images; video rows before notes too. Remote fields not listed are
// carried along unread (sync_extra).
var SyncTables = []SyncTable{
	{"attachments", []string{"id", "mime", "data", "width", "height", "size", "created_at", "updated_at", "deleted_at"}},
	{"media", []string{"id", "name", "mime", "file", "size", "width", "height", "created_at", "updated_at", "deleted_at"}},
	{"folders", []string{"id", "name", "parent_id", "sort", "created_at", "updated_at", "deleted_at"}},
	{"notes", []string{"id", "kind", "title", "content", "plain", "tags", "open_tasks", "folder_id", "journal_date", "pinned",
		"thumb", "image_count", "created_at", "updated_at", "deleted_at"}},
	{"todos", []string{"id", "title", "note", "done", "due_date", "priority", "completed_at", "sort", "created_at", "updated_at", "deleted_at"}},
	{"trips", []string{"id", "name", "start_date", "end_date", "budget", "cur", "rate", "members", "note", "archived",
		"created_at", "updated_at", "deleted_at"}},
	{"trip_plans", []string{"id", "trip_id", "title", "category", "cur", "amount", "sort", "created_at", "updated_at", "deleted_at"}},
	{"trip_settlements", []string{"id", "trip_id", "from_id", "to_id", "amount", "date", "created_at", "updated_at", "deleted_at"}},
	{"transactions", []string{"id", "type", "amount", "category", "note", "date", "trip_id", "plan_id", "cur", "orig_amount",
		"payer", "split", "sub_id", "created_at", "updated_at", "deleted_at"}},
	{"subscriptions", []string{"id", "name", "amount", "category", "unit", "every", "start_date", "track_from", "end_date",
		"note", "cur", "rate", "created_at", "updated_at", "deleted_at"}},
	{"shares", []string{"id", "slug", "public", "auto", "published_at", "created_at", "updated_at", "deleted_at"}},
}

// SyncColumns is a synced table's columns; nil for a table that does not sync.
func SyncColumns(table string) []string {
	for _, t := range SyncTables {
		if t.Name == table {
			return t.Columns
		}
	}
	return nil
}

func syncColumns(table string) ([]string, error) {
	cols := SyncColumns(table)
	if cols == nil {
		return nil, fmt.Errorf("store: %q is not a synced table", table)
	}
	return cols, nil
}

// GetRow is a row of a synced table with every column, nil when there is
// none.
func (s *Store) GetRow(table, id string) (Row, error) {
	if _, err := syncColumns(table); err != nil {
		return nil, err
	}
	r, err := s.query(`SELECT * FROM `+table+` WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	rows := rowsToMaps(r)
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

// PickRow is a row reduced to the table's synced columns, a missing one
// nil (engine.ts pick).
func PickRow(table string, row Row) Row {
	out := Row{}
	for _, c := range SyncColumns(table) {
		out[c] = row[c]
	}
	return out
}

// UpsertRow writes a whole row as the sync engine received it (INSERT OR
// REPLACE of the synced columns; missing ones NULL). Values must already be
// local: attachments' data as []byte, not base64. JSON numbers (float64 or
// json.Number) bind as numbers. Replacing a row fires no UPDATE trigger,
// so updated_at is taken as given. It announces a ChangeSync change.
func (s *Store) UpsertRow(table string, row Row) error {
	cols, err := syncColumns(table)
	if err != nil {
		return err
	}
	args := make([]any, len(cols))
	for i, c := range cols {
		args[i] = wireArg(row[c])
	}
	id, _ := row["id"].(string)
	return s.write(func(ch *Change) error {
		_, err := s.exec(`INSERT OR REPLACE INTO `+table+`(`+strings.Join(cols, ", ")+`) VALUES (`+marks(len(cols))+`)`, args...)
		ch.add(table, id)
		ch.Source = ChangeSync
		return err
	})
}

// wireArg binds a value decoded from JSON: whole float64s bind as integers
// (as JavaScript numbers did), bools as 0/1.
func wireArg(v any) any {
	switch x := v.(type) {
	case float64:
		if x == float64(int64(x)) {
			return int64(x)
		}
		return x
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	}
	return v
}

// UpdateRowColumns sets some columns of a row without touching updated_at,
// so it is not an edit (engine.ts adoptKnownExtras). Columns must be synced
// columns of the table. It announces a ChangeSync change.
func (s *Store) UpdateRowColumns(table, id string, values Row) error {
	cols, err := syncColumns(table)
	if err != nil {
		return err
	}
	var sets []string
	var args []any
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !slices.Contains(cols, k) {
			return fmt.Errorf("store: %s has no synced column %q", table, k)
		}
		sets = append(sets, k+" = ?")
		args = append(args, wireArg(values[k]))
	}
	if len(sets) == 0 {
		return nil
	}
	return s.write(func(ch *Change) error {
		_, err := s.exec(`UPDATE `+table+` SET `+strings.Join(sets, ", ")+` WHERE id = ?`, append(args, id)...)
		ch.add(table, id)
		ch.Source = ChangeSync
		return err
	})
}

// DeleteRow hard-deletes a row (purged on another device), with its
// sync_state and sync_extra, in one transaction. It announces a ChangeSync
// change.
func (s *Store) DeleteRow(table, id string) error {
	if _, err := syncColumns(table); err != nil {
		return err
	}
	return s.write(func(ch *Change) error {
		ch.add(table, id)
		ch.Source = ChangeSync
		return s.tx([]sqliteStatement{
			stmt(`DELETE FROM `+table+` WHERE id = ?`, id),
			stmt(`DELETE FROM sync_state WHERE tbl = ? AND id = ?`, table, id),
			stmt(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, table, id),
		})
	})
}

// DirtyRows is a table's rows changed since their last sync: never synced,
// or updated_at > sync_state.base. Each row holds every column plus
// "synced" (int64 1 when it was synced before, else 0).
func (s *Store) DirtyRows(table string) ([]Row, error) {
	if _, err := syncColumns(table); err != nil {
		return nil, err
	}
	r, err := s.query(`SELECT t.*, s.id IS NOT NULL AS synced FROM `+table+` t LEFT JOIN sync_state s ON s.tbl = ? AND s.id = t.id
       WHERE s.id IS NULL OR t.updated_at > s.base`, table)
	if err != nil {
		return nil, err
	}
	return rowsToMaps(r), nil
}

// RowsChangedSince is a table's rows (tombstones included) with updated_at
// > since, oldest change first.
func (s *Store) RowsChangedSince(table string, since int64) ([]Row, error) {
	if _, err := syncColumns(table); err != nil {
		return nil, err
	}
	r, err := s.query(`SELECT * FROM `+table+` WHERE updated_at > ? ORDER BY updated_at`, since)
	if err != nil {
		return nil, err
	}
	return rowsToMaps(r), nil
}

// SyncState is what a row looked like at its last sync: the remote ETag
// seen and the updated_at agreed on. A row is dirty when updated_at > Base.
// Trail is the remote versions that one was made from, as the sync engine
// wrote it (a JSON list of ETags); "" when that is not known.
type SyncState struct {
	Tbl   string `json:"tbl"`
	ID    string `json:"id"`
	Etag  string `json:"etag"`
	Base  int64  `json:"base"`
	Trail string `json:"trail"`
}

// SyncStates is every row's sync state.
func (s *Store) SyncStates() ([]SyncState, error) {
	return queryAll[SyncState](s, `SELECT tbl, id, etag, base, COALESCE(trail, '') AS trail FROM sync_state`)
}

// SetSyncState records a row's sync state.
func (s *Store) SetSyncState(st SyncState) error {
	var trail any
	if st.Trail != "" {
		trail = st.Trail
	}
	_, err := s.lockedExec(`INSERT INTO sync_state(tbl, id, etag, base, trail) VALUES (?, ?, ?, ?, ?)
       ON CONFLICT(tbl, id) DO UPDATE SET etag = excluded.etag, base = excluded.base, trail = excluded.trail`, st.Tbl, st.ID, st.Etag, st.Base, trail)
	return err
}

// DeleteSyncState forgets a row's sync state.
func (s *Store) DeleteSyncState(table, id string) error {
	_, err := s.lockedExec(`DELETE FROM sync_state WHERE tbl = ? AND id = ?`, table, id)
	return err
}

// ClearSyncState forgets every row's sync state (another remote).
func (s *Store) ClearSyncState() error {
	_, err := s.lockedExec(`DELETE FROM sync_state`)
	return err
}

// TableID names a row.
type TableID struct {
	Tbl string `json:"tbl"`
	ID  string `json:"id"`
}

// PurgedRows are rows deleted for good locally, whose remote objects must go too.
func (s *Store) PurgedRows() ([]TableID, error) {
	return queryAll[TableID](s, `SELECT tbl, id FROM sync_purged`)
}

// DeletePurged forgets a purged row (its remote object is gone, or it was
// edited elsewhere and came back).
func (s *Store) DeletePurged(table, id string) error {
	_, err := s.lockedExec(`DELETE FROM sync_purged WHERE tbl = ? AND id = ?`, table, id)
	return err
}

// ForgetPurged forgets a purged row with its sync_state and sync_extra, in
// one transaction (after its remote object was deleted).
func (s *Store) ForgetPurged(table, id string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.tx([]sqliteStatement{
		stmt(`DELETE FROM sync_purged WHERE tbl = ? AND id = ?`, table, id),
		stmt(`DELETE FROM sync_state WHERE tbl = ? AND id = ?`, table, id),
		stmt(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, table, id),
	})
}

// SyncExtra is the fields of a synced row that a newer version wrote and
// this one does not know, kept to send them back. Fields is a JSON object
// with sorted keys.
type SyncExtra struct {
	Tbl    string `json:"tbl"`
	ID     string `json:"id"`
	Fields string `json:"fields"`
}

// SyncExtras is every kept set of unknown fields.
func (s *Store) SyncExtras() ([]SyncExtra, error) {
	return queryAll[SyncExtra](s, `SELECT tbl, id, fields FROM sync_extra`)
}

// GetSyncExtra is a row's kept fields as JSON; "" when there are none.
func (s *Store) GetSyncExtra(table, id string) (string, error) {
	r, err := queryOne[SyncExtra](s, `SELECT tbl, id, fields FROM sync_extra WHERE tbl = ? AND id = ?`, table, id)
	if err != nil || r == nil {
		return "", err
	}
	return r.Fields, nil
}

// SetSyncExtra keeps a row's unknown fields (engine.ts setExtra): none
// deletes the entry; otherwise they are stored as a JSON object with sorted
// keys.
func (s *Store) SetSyncExtra(table, id string, fields Row) error {
	if len(fields) == 0 {
		_, err := s.lockedExec(`DELETE FROM sync_extra WHERE tbl = ? AND id = ?`, table, id)
		return err
	}
	_, err := s.lockedExec(`INSERT INTO sync_extra(tbl, id, fields) VALUES (?, ?, ?)
       ON CONFLICT(tbl, id) DO UPDATE SET fields = excluded.fields`, table, id, jsonString(map[string]any(fields)))
	return err
}

// lockedExec runs one statement among writes, announcing nothing: sync
// bookkeeping is not data views show.
func (s *Store) lockedExec(sql string, args ...any) (int64, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	r, err := s.exec(sql, args...)
	return r.Changes, err
}

// GetMeta is a meta value ("sync_remote", "last_sync_at", …); ok is false
// when it is not set.
func (s *Store) GetMeta(key string) (value string, ok bool, err error) {
	r, err := queryOne[struct {
		Value string `json:"value"`
	}](s, `SELECT value FROM meta WHERE key = ?`, key)
	if err != nil || r == nil {
		return "", false, err
	}
	return r.Value, true, nil
}

// SetMeta sets a meta value.
func (s *Store) SetMeta(key, value string) error {
	_, err := s.lockedExec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// SyncCounts is what a full upload holds.
type SyncCounts struct {
	// Records counts every row (tombstones included) of the main tables.
	Records int64 `json:"records"`
	// Files counts live videos.
	Files int64 `json:"files"`
}

// SyncCounts counts what a full upload holds: synced rows and media files.
// (Like the TypeScript it counts attachments, media, folders, notes, todos
// and transactions, not trips, plans, settlements, subscriptions or shares.)
func (s *Store) SyncCounts() (SyncCounts, error) {
	row, err := queryOne[SyncCounts](s, `SELECT
       (SELECT COUNT(*) FROM attachments) + (SELECT COUNT(*) FROM media) + (SELECT COUNT(*) FROM folders) +
       (SELECT COUNT(*) FROM notes) + (SELECT COUNT(*) FROM todos) + (SELECT COUNT(*) FROM transactions) AS records,
       (SELECT COUNT(*) FROM media WHERE deleted_at IS NULL) AS files`)
	if err != nil || row == nil {
		return SyncCounts{}, err
	}
	return *row, nil
}

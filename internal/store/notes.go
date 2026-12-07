package store

import (
	"encoding/json"
	"fmt"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// NoteKind is note or journal.
type NoteKind string

const (
	KindNote    NoteKind = "note"
	KindJournal NoteKind = "journal"
)

// NoteSummary is a note as lists show it.
type NoteSummary struct {
	ID          string   `json:"id"`
	Kind        NoteKind `json:"kind"`
	Title       string   `json:"title"`
	Snippet     string   `json:"snippet"`
	FolderID    *string  `json:"folder_id"`
	JournalDate *string  `json:"journal_date"`
	Pinned      int64    `json:"pinned"`
	Tags        string   `json:"tags"`
	// Thumb is "att:<id>" or an image URL: the note's first image.
	Thumb      *string `json:"thumb"`
	ImageCount int64   `json:"image_count"`
	// Chars is the length of the plain text in characters, a cheap
	// stand-in for a word count in lists.
	Chars     int64 `json:"chars"`
	UpdatedAt int64 `json:"updated_at"`
	CreatedAt int64 `json:"created_at"`
}

// Note is a whole note: every column of its row.
type Note struct {
	NoteSummary
	Content string `json:"content"`
	Plain   string `json:"plain"`
	// OpenTasks is the JSON array of unchecked task texts.
	OpenTasks string `json:"open_tasks"`
	DeletedAt *int64 `json:"deleted_at"`
}

// OpenTask is an unchecked task inside a note.
type OpenTask struct {
	NoteID      string  `json:"noteId"`
	NoteTitle   string  `json:"noteTitle"`
	JournalDate *string `json:"journalDate"`
	Text        string  `json:"text"`
}

const summaryCols = `id, kind, title, substr(` + plainSQL + `, 1, 160) AS snippet, folder_id, journal_date, pinned, tags,
  thumb, COALESCE(image_count, 0) AS image_count, length(` + plainSQL + `) AS chars, updated_at, created_at`

// NoteFilter picks notes for ListNotes. Empty strings mean no filter.
type NoteFilter struct {
	FolderID string `json:"folderId,omitempty"`
	Tag      string `json:"tag,omitempty"`
	// Trash lists the trash (notes and journal entries) instead.
	Trash bool `json:"trash,omitempty"`
}

// ListNotes lists live notes (pinned first, then newest), optionally of a
// folder or with a tag; or, with Trash, the trash, newest deleted first.
func (s *Store) ListNotes(f NoteFilter) ([]NoteSummary, error) {
	var where []string
	var args []any
	if f.Trash {
		where = append(where, "deleted_at IS NOT NULL")
	} else {
		where = append(where, live, "kind = 'note'")
		if f.FolderID != "" {
			where = append(where, "folder_id = ?")
			args = append(args, f.FolderID)
		}
		if f.Tag != "" {
			where = append(where, "(' ' || tags || ' ') LIKE ?")
			args = append(args, "% "+f.Tag+" %")
		}
	}
	order := "pinned DESC, updated_at DESC"
	if f.Trash {
		order = "deleted_at DESC"
	}
	return queryAll[NoteSummary](s,
		`SELECT `+summaryCols+` FROM notes WHERE `+strings.Join(where, " AND ")+` ORDER BY `+order, args...)
}

// GetNote is a note by id, trashed or not; nil when there is none.
func (s *Store) GetNote(id string) (*Note, error) {
	return queryOne[Note](s, `SELECT *, substr(`+plainSQL+`, 1, 160) AS snippet, length(`+plainSQL+`) AS chars FROM notes WHERE id = ?`, id)
}

// NoteTitle is a note's title for a tab.
type NoteTitle struct {
	Title   string `json:"title"`
	Deleted bool   `json:"deleted"`
}

// NoteTitles are titles for open tabs, keyed by id; a missing id was
// deleted for good.
func (s *Store) NoteTitles(ids []string) (map[string]NoteTitle, error) {
	out := map[string]NoteTitle{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := queryAll[struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		DeletedAt *int64 `json:"deleted_at"`
	}](s, `SELECT id, title, deleted_at FROM notes WHERE id IN (`+marks(len(ids))+`)`, strArgs(ids)...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[r.ID] = NoteTitle{Title: r.Title, Deleted: r.DeletedAt != nil}
	}
	return out, nil
}

// NewNote is what CreateNote starts a note with.
type NewNote struct {
	FolderID *string `json:"folderId,omitempty"`
	Title    string  `json:"title,omitempty"`
}

// CreateNote adds an empty note and returns its id.
func (s *Store) CreateNote(opts NewNote) (string, error) {
	id := NewID()
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO notes(id, kind, title, folder_id, created_at, updated_at) VALUES (?, 'note', ?, ?, ?, ?)`,
			id, opts.Title, opts.FolderID, t, t)
		c.add("notes", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// NoteContentPatch is what the editor saves.
type NoteContentPatch struct {
	// Title, when set, is saved too.
	Title     *string  `json:"title,omitempty"`
	Content   string   `json:"content"`
	Plain     string   `json:"plain"`
	Tags      []string `json:"tags"`
	OpenTasks []string `json:"openTasks"`
}

// SaveNoteContent saves a note's document with what derives from it: plain
// text, tags, open tasks and its thumbnail.
func (s *Store) SaveNoteContent(id string, p NoteContentPatch) error {
	thumb, count := ImagesOf(p.Content)
	tasks := p.OpenTasks
	if tasks == nil {
		tasks = []string{}
	}
	sets := []string{"content = ?", "plain = ?", "tags = ?", "open_tasks = ?", "thumb = ?", "image_count = ?", "updated_at = ?"}
	return s.write(func(c *Change) error {
		args := []any{p.Content, p.Plain, strings.Join(p.Tags, " "), jsonString(tasks), thumb, count, s.nowMs()}
		sets := sets
		if p.Title != nil {
			sets = append([]string{"title = ?"}, sets...)
			args = append([]any{*p.Title}, args...)
		}
		args = append(args, id)
		_, err := s.exec(`UPDATE notes SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...)
		c.add("notes", id)
		return err
	})
}

func (s *Store) updateNote(id, sql string, args ...any) error {
	return s.write(func(c *Change) error {
		_, err := s.exec(sql, args...)
		c.add("notes", id)
		return err
	})
}

// SetNoteTitle renames a note.
func (s *Store) SetNoteTitle(id, title string) error {
	return s.updateNote(id, `UPDATE notes SET title = ?, updated_at = ? WHERE id = ?`, title, s.nowMs(), id)
}

// SetNotePinned pins or unpins a note.
func (s *Store) SetNotePinned(id string, pinned bool) error {
	return s.updateNote(id, `UPDATE notes SET pinned = ?, updated_at = ? WHERE id = ?`, pinned, s.nowMs(), id)
}

// MoveNote puts a note in a folder (nil for none).
func (s *Store) MoveNote(id string, folderID *string) error {
	return s.updateNote(id, `UPDATE notes SET folder_id = ?, updated_at = ? WHERE id = ?`, folderID, s.nowMs(), id)
}

// TrashNote moves a note (or journal entry) to the trash.
func (s *Store) TrashNote(id string) error {
	t := s.nowMs()
	return s.updateNote(id, `UPDATE notes SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, id)
}

// RestoreNote brings a note back from the trash. A note whose folder was
// deleted meanwhile comes back with no folder.
func (s *Store) RestoreNote(id string) error {
	return s.updateNote(id, `UPDATE notes SET deleted_at = NULL, updated_at = ?,
       folder_id = CASE WHEN folder_id IN (SELECT id FROM folders WHERE `+live+`) THEN folder_id END
     WHERE id = ?`, s.nowMs(), id)
}

// PurgeNote permanently removes a trashed note (and its remote copy on the
// next sync).
func (s *Store) PurgeNote(id string) error {
	return s.write(func(c *Change) error {
		err := s.tx([]sqliteStatement{
			stmt(`INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT 'notes', id FROM notes WHERE id = ? AND deleted_at IS NOT NULL`, id),
			stmt(`DELETE FROM notes WHERE id = ? AND deleted_at IS NOT NULL`, id),
		})
		c.add("notes", id)
		return err
	})
}

// EmptyTrash permanently removes every trashed note.
func (s *Store) EmptyTrash() error {
	return s.write(func(c *Change) error {
		err := s.tx([]sqliteStatement{
			stmt(`INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT 'notes', id FROM notes WHERE deleted_at IS NOT NULL`),
			stmt(`DELETE FROM notes WHERE deleted_at IS NOT NULL`),
		})
		c.add("notes")
		return err
	})
}

// TagCount is a tag and how many live notes carry it.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// ListTags is every tag of live notes and journal entries, most used first,
// then by name (Chinese collation, like localeCompare in a zh webview).
func (s *Store) ListTags() ([]TagCount, error) {
	rows, err := queryAll[struct {
		Tags string `json:"tags"`
	}](s, `SELECT tags FROM notes WHERE `+live+` AND tags <> ''`)
	if err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	var order []string
	for _, r := range rows {
		for _, t := range strings.Split(r.Tags, " ") {
			if t == "" {
				continue
			}
			if _, ok := counts[t]; !ok {
				order = append(order, t)
			}
			counts[t]++
		}
	}
	out := make([]TagCount, len(order))
	for i, t := range order {
		out[i] = TagCount{Tag: t, Count: counts[t]}
	}
	col := collate.New(language.Chinese)
	sortStable(out, func(a, b TagCount) int {
		if a.Count != b.Count {
			if b.Count > a.Count {
				return 1
			}
			return -1
		}
		return col.CompareString(a.Tag, b.Tag)
	})
	return out, nil
}

// ListOpenTasks is every unchecked task of live notes, most recently edited
// note first.
func (s *Store) ListOpenTasks() ([]OpenTask, error) {
	rows, err := queryAll[struct {
		ID          string  `json:"id"`
		Title       string  `json:"title"`
		JournalDate *string `json:"journal_date"`
		OpenTasks   string  `json:"open_tasks"`
	}](s, `SELECT id, title, journal_date, open_tasks FROM notes WHERE `+live+` AND open_tasks <> '[]' ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	out := []OpenTask{}
	for _, r := range rows {
		var tasks []string
		if err := json.Unmarshal([]byte(r.OpenTasks), &tasks); err != nil {
			return nil, fmt.Errorf("store: open_tasks of note %s: %w", r.ID, err)
		}
		for _, text := range tasks {
			out = append(out, OpenTask{NoteID: r.ID, NoteTitle: r.Title, JournalDate: r.JournalDate, Text: text})
		}
	}
	return out, nil
}

// Counts are the sidebar's counts.
type Counts struct {
	Notes int64 `json:"notes"`
	Todos int64 `json:"todos"`
	Trash int64 `json:"trash"`
}

// Counts counts live notes, open todos and the trash.
func (s *Store) Counts() (Counts, error) {
	row, err := queryOne[Counts](s, `SELECT
       (SELECT COUNT(*) FROM notes WHERE `+live+` AND kind = 'note') AS notes,
       (SELECT COUNT(*) FROM todos WHERE `+live+` AND done = 0) AS todos,
       (SELECT COUNT(*) FROM notes WHERE deleted_at IS NOT NULL) AS trash`)
	if err != nil || row == nil {
		return Counts{}, err
	}
	return *row, nil
}

// DiscardIfEmpty removes a note left completely empty (no title, no text,
// no embedded image, video, sheet, PDF, file or HTML block), as when ⌘N is
// pressed and the note abandoned. A synced one is purged remotely as well.
func (s *Store) DiscardIfEmpty(id string) (bool, error) {
	discarded := false
	err := s.write(func(c *Change) error {
		row, err := queryOne[struct {
			N int64 `json:"n"`
		}](s, `SELECT COUNT(*) AS n FROM notes WHERE id = ? AND kind = 'note' AND title = '' AND `+plainSQL+` = ''
       AND content NOT LIKE '%"type":"image"%' AND content NOT LIKE '%"type":"video"%'
       AND content NOT LIKE '%"type":"htmlBlock"%' AND content NOT LIKE '%"type":"sheet"%'
       AND content NOT LIKE '%"type":"pdf"%' AND content NOT LIKE '%"type":"attachment"%'
       AND deleted_at IS NULL`, id)
		if err != nil || row == nil || row.N == 0 {
			return err
		}
		err = s.tx([]sqliteStatement{
			stmt(`INSERT OR IGNORE INTO sync_purged(tbl, id) SELECT tbl, id FROM sync_state WHERE tbl = 'notes' AND id = ?`, id),
			stmt(`DELETE FROM notes WHERE id = ?`, id),
		})
		if err == nil {
			discarded = true
			c.add("notes", id)
		}
		return err
	})
	return discarded, err
}

// backfillThumbs fills thumb / image_count for notes that have images but
// no thumbnail yet: written before those columns existed, or synced from an
// older version. Not a user edit: updated_at stays, so this never syncs as
// a change.
func (s *Store) backfillThumbs() (int, error) {
	rows, err := queryAll[struct {
		ID      string `json:"id"`
		Content string `json:"content"`
	}](s, `SELECT id, content FROM notes WHERE thumb IS NULL AND content LIKE '%"type":"image"%'`)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	stmts := make([]sqliteStatement, len(rows))
	for i, r := range rows {
		thumb, count := ImagesOf(r.Content)
		stmts[i] = stmt(`UPDATE notes SET thumb = ?, image_count = ? WHERE id = ?`, thumb, count, r.ID)
	}
	return len(rows), s.tx(stmts)
}

// FillMissingThumbs fills thumbnails missing from notes (after a sync pulled
// notes from an older version) and returns how many it filled.
func (s *Store) FillMissingThumbs() (int, error) {
	var n int
	err := s.write(func(c *Change) error {
		var err error
		n, err = s.backfillThumbs()
		if n > 0 {
			c.add("notes")
			c.Source = ChangeSystem
		}
		return err
	})
	return n, err
}

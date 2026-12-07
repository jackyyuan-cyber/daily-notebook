package store

import "errors"

// Share is a note shared as a web page on the user's share server, one
// row per note (ID is the note's id).
type Share struct {
	ID string `json:"id"`
	// Slug is the random part of the link.
	Slug string `json:"slug"`
	// Public is whether it is on the server now.
	Public int64 `json:"public"`
	// Auto re-uploads it after edits.
	Auto int64 `json:"auto"`
	// PublishedAt is the note's updated_at when it was last uploaded.
	PublishedAt *int64 `json:"published_at"`
	UpdatedAt   int64  `json:"updated_at"`
}

// NoteState is whether a shared note is live, in the trash (deleted) or
// gone for good (missing).
type NoteState string

const (
	NoteLive    NoteState = "live"
	NoteDeleted NoteState = "deleted"
	NoteMissing NoteState = "missing"
)

// ShareListItem is a share with its note, for the settings list.
type ShareListItem struct {
	Share
	Title         string    `json:"title"`
	Kind          NoteKind  `json:"kind"`
	JournalDate   *string   `json:"journal_date"`
	NoteUpdatedAt *int64    `json:"note_updated_at"`
	NoteState     NoteState `json:"note_state"`
}

// GetShare is a note's live share; nil when it has none.
func (s *Store) GetShare(noteID string) (*Share, error) {
	return queryOne[Share](s, `SELECT id, slug, public, auto, published_at, updated_at FROM shares WHERE id = ? AND `+live, noteID)
}

// SharePatch is the fields of a share to change; nil / unset ones keep
// their value (or the default for a new share: no slug, not public, not
// auto, never published).
type SharePatch struct {
	Slug        *string    `json:"slug,omitempty"`
	Public      *int64     `json:"public,omitempty"`
	Auto        *int64     `json:"auto,omitempty"`
	PublishedAt Opt[int64] `json:"published_at,omitzero"`
}

// ErrNoSlug is SaveShare's error for a share that would have no slug.
var ErrNoSlug = errors.New("share without a slug")

// SaveShare creates or updates a note's share (bringing back a deleted one).
func (s *Store) SaveShare(noteID string, p SharePatch) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		old, err := s.GetShare(noteID)
		if err != nil {
			return err
		}
		var slug string
		var public, auto int64
		var published *int64
		if old != nil {
			slug, public, auto, published = old.Slug, old.Public, old.Auto, old.PublishedAt
		}
		if p.Slug != nil {
			slug = *p.Slug
		}
		if p.Public != nil {
			public = *p.Public
		}
		if p.Auto != nil {
			auto = *p.Auto
		}
		if p.PublishedAt.Set {
			published = p.PublishedAt.Value
		}
		if slug == "" {
			return ErrNoSlug
		}
		_, err = s.exec(`INSERT INTO shares(id, slug, public, auto, published_at, created_at, updated_at, deleted_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, NULL)
     ON CONFLICT(id) DO UPDATE SET slug = excluded.slug, public = excluded.public, auto = excluded.auto,
       published_at = excluded.published_at, updated_at = excluded.updated_at, deleted_at = NULL`,
			noteID, slug, public, auto, published, t, t)
		c.add("shares", noteID)
		return err
	})
}

// ListShares is every live share with its note: public first, then most
// recently changed.
func (s *Store) ListShares() ([]ShareListItem, error) {
	return queryAll[ShareListItem](s, `SELECT s.id, s.slug, s.public, s.auto, s.published_at, s.updated_at,
            COALESCE(n.title, '') AS title, COALESCE(n.kind, 'note') AS kind, n.journal_date,
            n.updated_at AS note_updated_at,
            CASE WHEN n.id IS NULL THEN 'missing' WHEN n.deleted_at IS NOT NULL THEN 'deleted' ELSE 'live' END AS note_state
     FROM shares s LEFT JOIN notes n ON n.id = s.id
     WHERE s.`+live+`
     ORDER BY s.public DESC, s.updated_at DESC`)
}

// Package sharer shares notes as web pages on the user's own server
// (cmd/share-server): the Go port of src/share/service.ts. Rendering is
// internal/sharerender; the network is the Server (Share in package main).
//
// Public means "on the server now": making a note private deletes the page
// and its files there. A page is a snapshot of the note when it was
// published; notes set to update automatically are uploaded again shortly
// after they change. A note moved to the trash (or deleted on another
// device) is taken down by the same check.
//
// Mermaid diagrams are drawn when the page is made (Config.Chart), which
// takes the editor page. When that is not there, a page the user publishes
// shows them as code, with a warning; the automatic upload waits for a
// later check instead, so a page that has its diagrams keeps them.
package sharer

import (
	"errors"
	"log"
	"sync"
	"time"

	"daily-notebook/internal/sharerender"
	"daily-notebook/internal/store"
)

// Settings is the share server this Mac publishes to.
type Settings struct {
	// URL is the server's address, such as https://share.example.com.
	URL string
	// Connected is true when a token for it is saved.
	Connected bool
}

// Server is the share server (Share in share.go).
type Server interface {
	Settings() Settings
	Connect(url, token string) (Settings, error)
	Disconnect() error
	// Publish uploads a page and the files it uses (only those the server
	// lacks) and returns its address.
	Publish(slug, html string, files []sharerender.WireFile) (string, error)
	// Unpublish deletes a page and its files.
	Unpublish(slug string) error
}

// ShareService is what the share dialog and the share settings call.
type ShareService interface {
	Settings() Settings
	// Connect checks the token against the server, saves both and starts
	// keeping shared pages in step.
	Connect(url, token string) (Settings, error)
	// Disconnect forgets the server; published pages stay up.
	Disconnect() error
	// Publish puts the note on the server (or updates it) and returns its
	// link, with things that could not be included to tell the user.
	Publish(noteID string) (url string, warnings []string, err error)
	// Unpublish takes the page down: the link answers 404 from now on.
	Unpublish(noteID string) error
	// Rotate gives the note a new link; the old one stops working for good.
	// It returns the new link, "" when the note is not public.
	Rotate(noteID string) (string, error)
	// SetAutoUpdate turns re-uploading after edits on or off.
	SetAutoUpdate(noteID string, on bool) error
	// URL is the link of a slug on the connected server ("" when none).
	URL(slug string) string
	// Busy reports whether the note is being uploaded or taken down now.
	Busy(noteID string) bool
}

// Config is what the service works with. Store and Server are required.
type Config struct {
	Store  *store.Store
	Server Server
	// Ensure makes sure a media file is on this Mac, downloading it from
	// sync when another device added it, and reports whether it is
	// (Media.Ensure).
	Ensure func(file string) bool
	// Flush asks open editors to save pending text, and returns when they did.
	Flush func()
	// Changed is called when Busy changed, from any goroutine.
	Changed func()
	// Location is the time zone of the page's "updated at" (nil: local).
	Location *time.Location
	// Chart draws a Mermaid diagram for the light or the dark look
	// (sharerender.Options.Chart); nil shows diagrams as their code.
	Chart func(code string, dark bool) (*sharerender.Chart, error)

	// Timing; zero values take service.ts's.
	StartDelay time.Duration // first check after Start: 10 s
	Settle     time.Duration // after edits settle: 30 s
	Interval   time.Duration // periodic: 5 min
	AutoDelay  time.Duration // after turning auto-update on: 2 s
}

// Service publishes notes and keeps their pages in step.
type Service struct {
	cfg Config

	mu      sync.Mutex
	queues  map[string]*noteQueue
	busy    map[string]int
	started bool
	stopped bool
	timer   *time.Timer
	ticker  *time.Ticker
	stop    chan struct{}
	unsub   func()

	checking sync.Mutex // one reconcile pass at a time
}

// noteQueue runs one upload per note at a time; a second request waits for
// the first.
type noteQueue struct {
	mu    sync.Mutex
	users int
}

var _ ShareService = (*Service)(nil)

// New makes a service; Start starts the background check.
func New(cfg Config) *Service {
	if cfg.StartDelay == 0 {
		cfg.StartDelay = 10 * time.Second
	}
	if cfg.Settle == 0 {
		cfg.Settle = 30 * time.Second
	}
	if cfg.Interval == 0 {
		cfg.Interval = 5 * time.Minute
	}
	if cfg.AutoDelay == 0 {
		cfg.AutoDelay = 2 * time.Second
	}
	return &Service{cfg: cfg, queues: map[string]*noteQueue{}, busy: map[string]int{}}
}

func (s *Service) changed() {
	if s.cfg.Changed != nil {
		s.cfg.Changed()
	}
}

// serial runs fn for a note after any earlier one for it, marking it busy.
func (s *Service) serial(noteID string, fn func() error) error {
	s.mu.Lock()
	q := s.queues[noteID]
	if q == nil {
		q = &noteQueue{}
		s.queues[noteID] = q
	}
	q.users++
	s.mu.Unlock()

	q.mu.Lock()
	s.mu.Lock()
	s.busy[noteID]++
	s.mu.Unlock()
	s.changed()
	defer func() {
		s.mu.Lock()
		if s.busy[noteID]--; s.busy[noteID] <= 0 {
			delete(s.busy, noteID)
		}
		if q.users--; q.users == 0 {
			delete(s.queues, noteID)
		}
		s.mu.Unlock()
		q.mu.Unlock()
		s.changed()
	}()
	return fn()
}

// Busy reports whether the note is being uploaded or taken down now.
func (s *Service) Busy(noteID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.busy[noteID] > 0
}

// Settings is the share server.
func (s *Service) Settings() Settings { return s.cfg.Server.Settings() }

// URL is the link of a slug on the connected server.
func (s *Service) URL(slug string) string {
	return sharerender.PageURL(s.cfg.Server.Settings().URL, slug)
}

// Connect connects the server and starts keeping pages in step.
func (s *Service) Connect(url, token string) (Settings, error) {
	set, err := s.cfg.Server.Connect(url, token)
	if err != nil {
		return set, err
	}
	s.Start()
	return set, nil
}

// Disconnect forgets the server; published pages stay up.
func (s *Service) Disconnect() error { return s.cfg.Server.Disconnect() }

func (s *Service) flush() {
	if s.cfg.Flush != nil {
		s.cfg.Flush()
	}
}

// errChartsLater is the automatic upload of a note whose diagrams cannot be
// drawn now.
var errChartsLater = errors.New("图表暂时画不出来，稍后再更新")

// upload renders the note and puts it on the server under slug. It returns
// the page's address, the render's warnings and the note's updated_at. One
// in the background uploads nothing when a diagram could not be drawn.
func (s *Service) upload(noteID, slug string, background bool) (string, []string, int64, error) {
	n, err := s.cfg.Store.GetNote(noteID)
	if err != nil {
		return "", nil, 0, err
	}
	if n == nil || n.DeletedAt != nil {
		return "", nil, 0, sharerender.ErrNoteDeleted
	}
	note := sharerender.Note{Title: n.Title, Kind: string(n.Kind), Content: n.Content, UpdatedAt: n.UpdatedAt}
	if n.JournalDate != nil {
		note.JournalDate = *n.JournalDate
	}
	page, err := sharerender.Render(note, slug, sharerender.Options{
		Attachment: func(id string) (*sharerender.Attachment, error) {
			a, err := s.cfg.Store.GetAttachment(id)
			if err != nil || a == nil {
				return nil, err
			}
			return &sharerender.Attachment{Mime: a.Mime, Data: a.Data}, nil
		},
		Location: s.cfg.Location,
		Chart:    s.cfg.Chart,
	})
	if err != nil {
		return "", nil, 0, err
	}
	if background && page.Undrawn {
		return "", nil, 0, errChartsLater
	}
	ensure := s.cfg.Ensure
	if ensure == nil {
		ensure = func(string) bool { return false }
	}
	if err := sharerender.CheckMedia(page.Files, ensure); err != nil {
		return "", nil, 0, err
	}
	url, err := s.cfg.Server.Publish(slug, page.HTML, sharerender.WireFiles(page.Files))
	if err != nil {
		return "", nil, 0, err
	}
	return url, page.Warnings, n.UpdatedAt, nil
}

func ptr[T any](v T) *T { return &v }

// Publish puts the note on the server (or updates it) and returns its link
// and the warnings to show.
func (s *Service) Publish(noteID string) (url string, warnings []string, err error) {
	err = s.serial(noteID, func() error {
		s.flush()
		old, err := s.cfg.Store.GetShare(noteID)
		if err != nil {
			return err
		}
		slug := ""
		if old != nil {
			slug = old.Slug
		}
		if slug == "" {
			slug = sharerender.NewSlug()
		}
		u, w, published, err := s.upload(noteID, slug, false)
		if err != nil {
			return err
		}
		url, warnings = u, w
		return s.cfg.Store.SaveShare(noteID, store.SharePatch{Slug: &slug, Public: ptr[int64](1), PublishedAt: store.Some(published)})
	})
	return url, warnings, err
}

// Unpublish takes the page down: the link answers 404 from now on.
func (s *Service) Unpublish(noteID string) error {
	return s.serial(noteID, func() error { return s.unpublish(noteID) })
}

func (s *Service) unpublish(noteID string) error {
	old, err := s.cfg.Store.GetShare(noteID)
	if err != nil || old == nil {
		return err
	}
	if err := s.cfg.Server.Unpublish(old.Slug); err != nil {
		return err
	}
	return s.cfg.Store.SaveShare(noteID, store.SharePatch{Public: ptr[int64](0)})
}

// Rotate gives the note a new link; the old one stops working for good. It
// returns the new link, "" when the note is not public (the new slug is
// kept for when it is published).
func (s *Service) Rotate(noteID string) (string, error) {
	var url string
	err := s.serial(noteID, func() error {
		old, err := s.cfg.Store.GetShare(noteID)
		if err != nil {
			return err
		}
		if old != nil {
			if err := s.cfg.Server.Unpublish(old.Slug); err != nil {
				return err
			}
		}
		slug := sharerender.NewSlug()
		if old == nil || old.Public == 0 {
			return s.cfg.Store.SaveShare(noteID, store.SharePatch{Slug: &slug, Public: ptr[int64](0)})
		}
		s.flush()
		u, _, published, err := s.upload(noteID, slug, false)
		if err != nil {
			return err
		}
		url = u
		return s.cfg.Store.SaveShare(noteID, store.SharePatch{Slug: &slug, Public: ptr[int64](1), PublishedAt: store.Some(published)})
	})
	return url, err
}

// SetAutoUpdate turns re-uploading after edits on or off.
func (s *Service) SetAutoUpdate(noteID string, on bool) error {
	old, err := s.cfg.Store.GetShare(noteID)
	if err != nil {
		return err
	}
	slug := ""
	if old != nil {
		slug = old.Slug
	}
	if slug == "" {
		slug = sharerender.NewSlug()
	}
	auto := int64(0)
	if on {
		auto = 1
	}
	if err := s.cfg.Store.SaveShare(noteID, store.SharePatch{Slug: &slug, Auto: &auto}); err != nil {
		return err
	}
	if on {
		s.scheduleCheck(s.cfg.AutoDelay)
	}
	return nil
}

// ---------- Keeping the server in step ----------

// Reconcile takes down pages of notes in the trash or gone, and uploads
// auto-updating notes that changed since. One pass runs at a time (a call
// during one returns at once); a share that fails is logged and skipped.
func (s *Service) Reconcile() {
	if !s.checking.TryLock() {
		return
	}
	defer s.checking.Unlock()
	if !s.cfg.Server.Settings().Connected {
		return
	}
	shares, err := s.cfg.Store.ListShares()
	if err != nil {
		log.Printf("share: %v", err)
		return
	}
	for _, sh := range shares {
		row := sharerender.ShareRow{
			Public:    sh.Public != 0,
			Auto:      sh.Auto != 0,
			NoteState: string(sh.NoteState),
		}
		if sh.NoteUpdatedAt != nil {
			row.NoteUpdatedAt = *sh.NoteUpdatedAt
		}
		if sh.PublishedAt != nil {
			row.PublishedAt = *sh.PublishedAt
		}
		var err error
		switch sharerender.Reconcile(row) {
		case sharerender.Unpublish:
			err = s.Unpublish(sh.ID)
		case sharerender.Republish:
			id, slug := sh.ID, sh.Slug
			err = s.serial(id, func() error {
				_, _, published, err := s.upload(id, slug, true)
				if err != nil {
					return err
				}
				return s.cfg.Store.SaveShare(id, store.SharePatch{Public: ptr[int64](1), PublishedAt: store.Some(published)})
			})
		}
		if err != nil {
			log.Printf("share %s: %v", sh.ID, err)
		}
	}
}

func (s *Service) scheduleCheck(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(d, s.Reconcile)
}

// Start keeps shared pages in step while a server is connected: a check
// 10 s after starting, 30 s after edits settle, and every 5 minutes. It
// does nothing until connected (Connect starts it then); calling it again
// is harmless.
func (s *Service) Start() {
	if !s.cfg.Server.Settings().Connected {
		return
	}
	s.mu.Lock()
	if s.started || s.stopped {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.ticker = time.NewTicker(s.cfg.Interval)
	s.stop = make(chan struct{})
	ticker, stop := s.ticker, s.stop
	s.mu.Unlock()

	unsub := s.cfg.Store.OnChange(func(c store.Change) {
		// Our own bookkeeping (the share rows) is not an edit to check.
		if len(c.Tables) == 1 && c.Tables[0] == "shares" && c.Source == store.ChangeLocal {
			return
		}
		s.scheduleCheck(s.cfg.Settle)
	})
	s.mu.Lock()
	s.unsub = unsub
	s.mu.Unlock()
	go func() {
		for {
			select {
			case <-ticker.C:
				s.Reconcile()
			case <-stop:
				return
			}
		}
	}()
	s.scheduleCheck(s.cfg.StartDelay)
}

// Stop stops the background check.
func (s *Service) Stop() {
	s.mu.Lock()
	s.stopped = true
	if s.timer != nil {
		s.timer.Stop()
	}
	if s.ticker != nil {
		s.ticker.Stop()
		close(s.stop)
		s.ticker = nil
	}
	unsub := s.unsub
	s.unsub = nil
	s.mu.Unlock()
	if unsub != nil {
		unsub()
	}
}

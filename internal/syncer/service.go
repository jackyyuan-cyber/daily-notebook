package syncer

// The service: when sync runs, and its status for the window (the Go port
// of src/sync/service.ts).

import (
	"context"
	"log"
	"strconv"
	"sync"
	"time"

	"daily-notebook/internal/store"
)

// Status is what the service is doing.
type Status string

const (
	StatusOff     Status = "off" // not connected
	StatusIdle    Status = "idle"
	StatusSyncing Status = "syncing"
	StatusError   Status = "error"
)

// State is the service's status for the window (useSync in service.ts).
type State struct {
	Status     Status
	LastSyncAt int64 // epoch ms, 0 before the first sync
	// Last is the result of the last successful run.
	Last  *Result
	Error string
	// Done and Total count the running sync's downloads; Total is 0 otherwise.
	Done, Total int
	// Pushed counts the uploads so far in the running sync.
	Pushed int
}

// Settings is what the service needs of the cloud settings.
type Settings struct {
	// Connected is true when a remote is configured (a provider is set).
	Connected bool
	// RemoteID identifies the remote: "cos:<bucket>:<region>:<prefix>".
	RemoteID string
	// Moved marks settings whose location moved after the password was
	// changed on another device (the remote asks for the new password).
	Moved bool
}

// Config is what the service works with. Store, Remote and Settings are
// required; the rest may be nil.
type Config struct {
	Store  *store.Store
	Remote Remote
	// Settings reads the current cloud settings.
	Settings func() (Settings, error)
	// Flush asks open editors to save pending text, and returns when they
	// did (App.FlushEditors).
	Flush func()
	// DocsReplaced tells open editors which notes sync replaced.
	DocsReplaced func(ids []string)
	// DeleteMediaFile removes a retired video's file from this device; a
	// missing one is fine.
	DeleteMediaFile func(file string) error
	// Toast tells the user something (a failing sync, once).
	Toast func(msg string)
	// Changed is called after the state changed, from any goroutine.
	Changed func()

	// Timing; zero values take service.ts's.
	Debounce time.Duration // after local edits settle: 15 s
	Interval time.Duration // periodic: 5 min
	GCDelay  time.Duration // housekeeping without sync: 5 s
	Settle   time.Duration // after flushing editors: 50 ms
	// FocusAfter: a focused window syncs when the last sync is older: 1 min.
	FocusAfter time.Duration
	// Now is the clock in epoch ms (default time.Now).
	Now func() int64
}

// Service runs sync in the background. Its methods are safe from any
// goroutine.
type Service struct {
	cfg Config

	mu       sync.Mutex
	state    State
	started  bool
	running  bool
	again    bool
	idle     chan struct{} // closed when the running loop ends
	failing  bool
	gcDone   bool
	ticker   *time.Ticker
	tickStop chan struct{}
	debounce *time.Timer
	unsub    func()
	stopped  bool
	gcTimer  *time.Timer
	bg       sync.WaitGroup // housekeeping in flight
}

// New makes a service; Start starts it.
func New(cfg Config) *Service {
	if cfg.Debounce == 0 {
		cfg.Debounce = 15 * time.Second
	}
	if cfg.Interval == 0 {
		cfg.Interval = 5 * time.Minute
	}
	if cfg.GCDelay == 0 {
		cfg.GCDelay = 5 * time.Second
	}
	if cfg.Settle == 0 {
		cfg.Settle = 50 * time.Millisecond
	}
	if cfg.FocusAfter == 0 {
		cfg.FocusAfter = time.Minute
	}
	if cfg.Now == nil {
		cfg.Now = func() int64 { return time.Now().UnixMilli() }
	}
	return &Service{cfg: cfg, state: State{Status: StatusOff}}
}

// State is the current status.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	if st.Last != nil {
		last := *st.Last
		st.Last = &last
	}
	return st
}

func (s *Service) update(fn func(*State)) {
	s.mu.Lock()
	fn(&s.state)
	s.mu.Unlock()
	if s.cfg.Changed != nil {
		s.cfg.Changed()
	}
}

func (s *Service) toast(msg string) {
	if s.cfg.Toast != nil {
		s.cfg.Toast(msg)
	}
}

// Start loads the settings and starts automatic sync: now and every few
// minutes when connected, and shortly after local edits settle. Without a
// remote it only tidies unused images and videos. Call it once.
func (s *Service) Start() {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.mu.Unlock()

	var last int64
	if v, ok, err := s.cfg.Store.GetMeta("last_sync_at"); err == nil && ok {
		last, _ = strconv.ParseInt(v, 10, 64)
	}
	set, err := s.cfg.Settings()
	if err != nil {
		s.update(func(st *State) { st.Status, st.Error = StatusError, err.Error() })
		return
	}
	s.update(func(st *State) {
		st.LastSyncAt = last
		st.Status = StatusOff
		if set.Connected {
			st.Status = StatusIdle
		}
	})

	// Sync shortly after local edits settle; rows sync itself wrote and
	// housekeeping are not edits.
	unsub := s.cfg.Store.OnChange(func(c store.Change) {
		if c.Source == store.ChangeLocal {
			s.localChange()
		}
	})
	s.mu.Lock()
	s.unsub = unsub
	s.mu.Unlock()

	if set.Connected {
		s.schedule()
		s.SyncNow()
	} else {
		s.mu.Lock()
		s.gcDone = true
		s.bg.Add(1)
		s.gcTimer = time.AfterFunc(s.cfg.GCDelay, func() { defer s.bg.Done(); s.gc() })
		s.mu.Unlock()
	}
}

func (s *Service) localChange() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.state.Status == StatusSyncing || s.state.Status == StatusOff || s.state.Status == "" {
		return
	}
	if s.debounce != nil {
		s.debounce.Stop()
	}
	s.debounce = time.AfterFunc(s.cfg.Debounce, s.SyncNow)
}

// schedule (re)starts the periodic sync.
func (s *Service) schedule() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.unscheduleLocked()
	if s.stopped {
		return
	}
	t := time.NewTicker(s.cfg.Interval)
	stop := make(chan struct{})
	s.ticker, s.tickStop = t, stop
	go func() {
		for {
			select {
			case <-t.C:
				s.SyncNow()
			case <-stop:
				return
			}
		}
	}()
}

func (s *Service) unscheduleLocked() {
	if s.ticker != nil {
		s.ticker.Stop()
		close(s.tickStop)
		s.ticker, s.tickStop = nil, nil
	}
	if s.debounce != nil {
		s.debounce.Stop()
		s.debounce = nil
	}
}

// Focused is for the window gaining focus: it syncs when the last sync is
// more than a minute old.
func (s *Service) Focused() {
	set, err := s.cfg.Settings()
	if err != nil || !set.Connected {
		return
	}
	last := s.State().LastSyncAt
	if last == 0 || s.cfg.Now()-last > s.cfg.FocusAfter.Milliseconds() {
		s.SyncNow()
	}
}

// Restart applies changed cloud settings (connect, disconnect, a new
// passphrase): connected, it syncs now and every few minutes; otherwise it
// stops.
func (s *Service) Restart() {
	set, err := s.cfg.Settings()
	if err != nil {
		s.update(func(st *State) { st.Status, st.Error = StatusError, err.Error() })
		return
	}
	if !set.Connected {
		s.mu.Lock()
		s.unscheduleLocked()
		s.mu.Unlock()
		s.update(func(st *State) {
			if st.Status != StatusSyncing {
				st.Status = StatusOff
			}
			st.Error, st.Last = "", nil
		})
		return
	}
	s.mu.Lock()
	s.failing = false
	s.mu.Unlock()
	s.update(func(st *State) {
		if st.Status != StatusSyncing {
			st.Status = StatusIdle
		}
		st.Error = ""
	})
	s.schedule()
	s.SyncNow()
}

// SyncNow starts a sync in the background; called during one, it runs one
// more afterwards.
func (s *Service) SyncNow() { s.start() }

// Sync runs a sync (or joins the running one) and waits for it.
func (s *Service) Sync(ctx context.Context) error {
	idle := s.start()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Service) start() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		s.again = true
		return s.idle
	}
	if s.stopped {
		c := make(chan struct{})
		close(c)
		return c
	}
	s.running = true
	s.idle = make(chan struct{})
	idle := s.idle
	go func() {
		for {
			s.mu.Lock()
			s.again = false
			s.mu.Unlock()
			s.syncOnce()
			s.mu.Lock()
			if !s.again || s.stopped {
				s.running = false
				close(idle)
				s.mu.Unlock()
				return
			}
			s.mu.Unlock()
		}
	}()
	return idle
}

func (s *Service) syncOnce() {
	set, err := s.cfg.Settings()
	if err != nil || !set.Connected {
		return
	}
	s.update(func(st *State) {
		st.Status, st.Error, st.Done, st.Total, st.Pushed = StatusSyncing, "", 0, 0, 0
	})
	if s.cfg.Flush != nil {
		s.cfg.Flush()
	}
	time.Sleep(s.cfg.Settle) // let flushed saves land

	res, err := Run(context.Background(), s.cfg.Store, s.cfg.Remote, Options{
		RemoteID: set.RemoteID,
		OnProgress: func(done, total int) {
			s.update(func(st *State) { st.Done, st.Total = done, total })
		},
		OnPushed: func(n int) { s.update(func(st *State) { st.Pushed = n }) },
		Now:      s.cfg.Now,
	})
	if err != nil {
		s.failed(err)
		return
	}
	s.mu.Lock()
	s.failing = false
	firstGC := !s.gcDone && !s.stopped
	s.gcDone = true
	if firstGC {
		s.bg.Add(1)
	}
	s.mu.Unlock()
	s.update(func(st *State) {
		r := res
		st.Status, st.LastSyncAt, st.Last, st.Done, st.Total = StatusIdle, s.cfg.Now(), &r, 0, 0
	})
	if s.cfg.DocsReplaced != nil && len(res.ChangedNotes) > 0 {
		s.cfg.DocsReplaced(res.ChangedNotes)
	}
	// Only after a complete sync can "no note uses this image" be trusted.
	if firstGC {
		go func() { defer s.bg.Done(); s.gc() }()
	}
	if res.Pulled > 0 {
		if _, err := s.cfg.Store.FillMissingThumbs(); err != nil {
			log.Printf("sync: thumbnails: %v", err)
		}
	}
}

func (s *Service) failed(err error) {
	msg := err.Error()
	// The password was changed on another device: the settings switched to
	// "enter the new password" for the new location.
	if now, e := s.cfg.Settings(); e == nil && now.Moved {
		s.mu.Lock()
		say := !s.failing
		s.failing = true
		s.unscheduleLocked()
		s.mu.Unlock()
		if say {
			s.toast(msg)
		}
		s.update(func(st *State) { st.Status, st.Error, st.Done, st.Total = StatusOff, "", 0, 0 })
		return
	}
	// Say it once when sync starts failing, not on every automatic retry.
	s.mu.Lock()
	say := !s.failing
	s.failing = true
	s.mu.Unlock()
	if say {
		s.toast("同步失败：" + msg)
	}
	s.update(func(st *State) { st.Status, st.Error, st.Done, st.Total = StatusError, msg, 0, 0 })
}

// gc retires images and videos no note uses, and deletes retired videos'
// files from this device.
func (s *Service) gc() {
	if _, err := s.cfg.Store.GCAttachments(); err != nil {
		log.Printf("sync: images: %v", err)
	}
	files, err := s.cfg.Store.RetireUnusedMedia()
	if err != nil {
		log.Printf("sync: videos: %v", err)
		return
	}
	if s.cfg.DeleteMediaFile == nil {
		return
	}
	for _, f := range files {
		if err := s.cfg.DeleteMediaFile(f); err != nil {
			log.Printf("sync: delete %s: %v", f, err)
		}
	}
}

// Stop stops automatic sync, and waits for a running sync and
// housekeeping to finish.
func (s *Service) Stop() {
	s.mu.Lock()
	s.stopped = true
	s.unscheduleLocked()
	if s.gcTimer != nil && s.gcTimer.Stop() {
		s.bg.Done() // it will not run
	}
	s.gcTimer = nil
	unsub := s.unsub
	s.unsub = nil
	idle := s.idle
	running := s.running
	s.mu.Unlock()
	if unsub != nil {
		unsub()
	}
	if running {
		<-idle
	}
	s.bg.Wait()
}

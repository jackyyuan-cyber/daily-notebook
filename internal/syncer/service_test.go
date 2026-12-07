package syncer

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"
)

type failingRemote struct {
	*memRemote
	mu  sync.Mutex
	err error
}

func (f *failingRemote) List(ctx context.Context) (Listing, error) {
	f.mu.Lock()
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return Listing{}, err
	}
	return f.memRemote.List(ctx)
}

type svcHarness struct {
	mu       sync.Mutex
	settings Settings
	toasts   []string
	replaced []string
	deleted  []string
	flushes  int
}

func (h *svcHarness) config(d *device, r Remote) Config {
	return Config{
		Store:  d.st,
		Remote: r,
		Settings: func() (Settings, error) {
			h.mu.Lock()
			defer h.mu.Unlock()
			return h.settings, nil
		},
		Flush: func() { h.mu.Lock(); h.flushes++; h.mu.Unlock() },
		DocsReplaced: func(ids []string) {
			h.mu.Lock()
			h.replaced = append(h.replaced, ids...)
			h.mu.Unlock()
		},
		DeleteMediaFile: func(f string) error {
			h.mu.Lock()
			h.deleted = append(h.deleted, f)
			h.mu.Unlock()
			return nil
		},
		Toast:    func(m string) { h.mu.Lock(); h.toasts = append(h.toasts, m); h.mu.Unlock() },
		Debounce: 30 * time.Millisecond,
		Settle:   time.Millisecond,
		GCDelay:  10 * time.Millisecond,
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestServiceSyncsOnStartAndAfterLocalEdits(t *testing.T) {
	a, b := newDevice(t), newDevice(t)
	remote := newMemRemote()
	h := &svcHarness{settings: Settings{Connected: true, RemoteID: "cos:b:r:"}}
	addNote(a, "n1", "Hello", "v1", 1000, "", nil)
	s := New(h.config(a, remote))
	s.Start()
	defer s.Stop()
	waitFor(t, "first sync", func() bool { return s.State().LastSyncAt != 0 && s.State().Status == StatusIdle })
	if _, ok := remote.objects["notes/n1.json"]; !ok {
		t.Fatal("not uploaded")
	}
	if st := s.State(); st.Last == nil || st.Last.Pushed != 1 {
		t.Fatalf("%+v", st)
	}
	if h.flushes == 0 {
		t.Fatal("editors were not flushed")
	}

	// A local edit syncs once it settles.
	id, err := a.st.CreateTodo("Buy milk", nil)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "edit uploaded", func() bool {
		remote.mu.Lock()
		defer remote.mu.Unlock()
		_, ok := remote.objects["todos/"+id+".json"]
		return ok
	})

	// The other device pulls, and tells the editors which notes changed.
	hb := &svcHarness{settings: h.settings}
	sb := New(hb.config(b, remote))
	defer sb.Stop()
	if err := sb.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := sb.State(); st.Status != StatusIdle || st.Last.Pulled != 2 {
		t.Fatalf("%+v", st)
	}
	if !slices.Equal(hb.replaced, []string{"n1"}) {
		t.Fatalf("replaced %v", hb.replaced)
	}
}

func TestServiceRetiresUnusedMediaAfterTheFirstSync(t *testing.T) {
	a := newDevice(t)
	// A video no note uses, two days old.
	old := time.Now().Add(-48 * time.Hour).UnixMilli()
	a.exec(`INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1, ?, ?)`, old, old)
	h := &svcHarness{settings: Settings{Connected: true, RemoteID: "r"}}
	s := New(h.config(a, newMemRemote()))
	s.Start()
	defer s.Stop()
	waitFor(t, "media deleted", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return slices.Equal(h.deleted, []string{"v1.mp4"})
	})
}

func TestServiceWithoutRemoteOnlyTidies(t *testing.T) {
	a := newDevice(t)
	old := time.Now().Add(-48 * time.Hour).UnixMilli()
	a.exec(`INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1, ?, ?)`, old, old)
	h := &svcHarness{}
	s := New(h.config(a, newMemRemote()))
	s.Start()
	defer s.Stop()
	if s.State().Status != StatusOff {
		t.Fatal(s.State())
	}
	waitFor(t, "media deleted", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return len(h.deleted) == 1
	})
	s.SyncNow() // nothing to do without a remote
	if err := s.Sync(context.Background()); err != nil || s.State().Status != StatusOff {
		t.Fatal(err, s.State())
	}
}

func TestServiceReportsAFailureOnce(t *testing.T) {
	a := newDevice(t)
	r := &failingRemote{memRemote: newMemRemote(), err: errors.New("offline")}
	h := &svcHarness{settings: Settings{Connected: true, RemoteID: "r"}}
	s := New(h.config(a, r))
	t.Cleanup(s.Stop)
	for i := 0; i < 3; i++ {
		if err := s.Sync(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if st := s.State(); st.Status != StatusError || st.Error != "offline" {
		t.Fatalf("%+v", st)
	}
	if !slices.Equal(h.toasts, []string{"同步失败：offline"}) {
		t.Fatal(h.toasts)
	}
	// Recovering clears the error; the next failure is told again.
	r.mu.Lock()
	r.err = nil
	r.mu.Unlock()
	s.Sync(context.Background())
	if st := s.State(); st.Status != StatusIdle || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	r.mu.Lock()
	r.err = errors.New("offline")
	r.mu.Unlock()
	s.Sync(context.Background())
	if len(h.toasts) != 2 {
		t.Fatal(h.toasts)
	}
}

func TestServiceStopsWhenTheLocationMoved(t *testing.T) {
	a := newDevice(t)
	r := &failingRemote{memRemote: newMemRemote(), err: errors.New("密码已在另一台设备上更改")}
	h := &svcHarness{settings: Settings{Connected: true, RemoteID: "r"}}
	cfg := h.config(a, r)
	// Listing the old location switches the settings, as Cloud.checkMoved does.
	inner := cfg.Settings
	calls := 0
	cfg.Settings = func() (Settings, error) {
		calls++
		if calls > 1 {
			return Settings{Moved: true}, nil
		}
		return inner()
	}
	s := New(cfg)
	t.Cleanup(s.Stop)
	s.Sync(context.Background())
	if st := s.State(); st.Status != StatusOff || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	if !slices.Equal(h.toasts, []string{"密码已在另一台设备上更改"}) {
		t.Fatal(h.toasts)
	}
}

func TestServiceRestart(t *testing.T) {
	a := newDevice(t)
	remote := newMemRemote()
	addNote(a, "n1", "Hello", "v1", 1000, "", nil)
	h := &svcHarness{}
	s := New(h.config(a, remote))
	s.Start()
	defer s.Stop()
	if s.State().Status != StatusOff {
		t.Fatal(s.State())
	}
	// Connect.
	h.mu.Lock()
	h.settings = Settings{Connected: true, RemoteID: "r"}
	h.mu.Unlock()
	s.Restart()
	waitFor(t, "sync after connect", func() bool { return s.State().Last != nil })
	if _, ok := remote.objects["notes/n1.json"]; !ok {
		t.Fatal("not uploaded")
	}
	// Disconnect.
	h.mu.Lock()
	h.settings = Settings{}
	h.mu.Unlock()
	s.Restart()
	waitFor(t, "off", func() bool { return s.State().Status == StatusOff })
	if s.State().Last != nil {
		t.Fatal(s.State())
	}
}

func TestServiceSyncNowDuringASyncRunsOnceMore(t *testing.T) {
	a := newDevice(t)
	gate := make(chan struct{})
	r := &slowRemote{memRemote: newMemRemote(), gate: gate}
	h := &svcHarness{settings: Settings{Connected: true, RemoteID: "r"}}
	s := New(h.config(a, r))
	t.Cleanup(s.Stop)
	s.SyncNow()
	waitFor(t, "syncing", func() bool { return s.State().Status == StatusSyncing })
	s.SyncNow()
	s.SyncNow()
	close(gate)
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "idle", func() bool { return s.State().Status == StatusIdle })
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lists < 2 || r.lists > 3 {
		t.Fatalf("%d runs", r.lists)
	}
}

type slowRemote struct {
	*memRemote
	gate  chan struct{}
	lists int
}

func (r *slowRemote) List(ctx context.Context) (Listing, error) {
	<-r.gate
	r.mu.Lock()
	r.lists++
	r.mu.Unlock()
	return r.memRemote.List(ctx)
}

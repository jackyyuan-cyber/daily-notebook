package main

// Wires the sync engine (internal/syncer) to the Cloud transport and the
// window: gui.SyncService for the views, the status refreshed by
// invalidating the window.

import (
	"context"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/store"
	"daily-notebook/internal/syncer"
)

// cloudRemote is the Cloud as the engine's Remote.
type cloudRemote struct{ c *Cloud }

func (r cloudRemote) List(ctx context.Context) (syncer.Listing, error) {
	l, err := r.c.List(ctx)
	if err != nil {
		return syncer.Listing{}, err
	}
	out := syncer.Listing{ID: l.ID, Objects: make([]syncer.Object, len(l.Objects))}
	for i, o := range l.Objects {
		out.Objects[i] = syncer.Object{Key: o.Key, ETag: o.ETag}
	}
	return out, nil
}

func (r cloudRemote) Get(ctx context.Context, key string) (string, string, error) {
	o, err := r.c.Get(ctx, key)
	return o.Body, o.ETag, err
}
func (r cloudRemote) Put(ctx context.Context, key, body string) (string, error) {
	return r.c.Put(ctx, key, body)
}
func (r cloudRemote) Delete(ctx context.Context, key string) error { return r.c.Delete(ctx, key) }
func (r cloudRemote) PushFile(ctx context.Context, file string) error {
	return r.c.PushFile(ctx, file)
}
func (r cloudRemote) DeleteFile(ctx context.Context, file string) error {
	return r.c.DeleteFile(ctx, file)
}

// syncSettingsOf is what the engine needs of the cloud settings. The remote
// id is the one src/sync/service.ts stored (meta 'sync_remote'), so taking
// over the web app's database does not upload everything again.
func syncSettingsOf(s CloudSettings) syncer.Settings {
	return syncer.Settings{
		Connected: s.Provider != ProviderNone,
		RemoteID:  "cos:" + s.Bucket + ":" + s.Region + ":" + s.Prefix,
		Moved:     s.Moved,
	}
}

// syncService is the engine as the window sees it (gui.SyncService).
type syncService struct{ svc *syncer.Service }

var _ gui.SyncService = (*syncService)(nil)

// startSync makes the sync service, starts it (syncing now when connected)
// and hands it to the window. Call it once the window is open.
func startSync(app *gui.App, st *store.Store, cloud *Cloud) *syncService {
	media := &Media{cloud: cloud}
	s := &syncService{svc: syncer.New(syncer.Config{
		Store:  st,
		Remote: cloudRemote{cloud},
		Settings: func() (syncer.Settings, error) {
			cs, err := cloud.Settings()
			return syncSettingsOf(cs), err
		},
		Flush: func() { app.FlushEditors(3 * time.Second) },
		DocsReplaced: func(ids []string) {
			app.Update(func() { app.DocsReplaced(ids) })
		},
		DeleteMediaFile: media.Delete,
		Toast:           app.Toast,
		Changed:         app.Invalidate,
	})}
	app.Sync = s
	app.Svc.SyncNow = s.SyncNow
	s.svc.Start()
	return s
}

// State is the sync status for the views.
func (s *syncService) State() gui.SyncState {
	st := s.svc.State()
	out := gui.SyncState{
		Status:     string(st.Status),
		LastSyncAt: st.LastSyncAt,
		Error:      st.Error,
		Done:       st.Done,
		Total:      st.Total,
		Pushed:     st.Pushed,
	}
	if st.Last != nil {
		out.Last = &gui.SyncResult{Pulled: st.Last.Pulled, Pushed: st.Last.Pushed, Deleted: st.Last.Deleted, Conflicts: st.Last.Conflicts}
	}
	return out
}

// SyncNow syncs in the background (once more when one is running).
func (s *syncService) SyncNow() { s.svc.SyncNow() }

// Restart applies changed cloud settings: connect, disconnect, a new
// passphrase, encryption turned on.
func (s *syncService) Restart() { s.svc.Restart() }

// Focused syncs when the window gains focus and the last sync is over a
// minute old.
func (s *syncService) Focused() { s.svc.Focused() }

// Sync syncs and waits (the settings run it after turning on encryption,
// to report the outcome); the error is the run's.
func (s *syncService) Sync(ctx context.Context) error {
	if err := s.svc.Sync(ctx); err != nil {
		return err
	}
	if st := s.svc.State(); st.Status == syncer.StatusError {
		return syncError(st.Error)
	}
	return nil
}

type syncError string

func (e syncError) Error() string { return string(e) }

// Stop stops automatic sync.
func (s *syncService) Stop() { s.svc.Stop() }

// syncFocused is the main window's focus handler (w.OnFocus(syncFocused)).
func syncFocused() {
	if s, ok := app.Sync.(*syncService); ok {
		go s.Focused()
	}
}

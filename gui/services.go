package gui

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// Contracts between the window and the services outside package gui, so
// that each side can be built on its own.

// SyncState is what the sync service reports (useSync in src/sync/service.ts).
type SyncState struct {
	// Status is "unavailable", "off", "idle", "syncing" or "error".
	Status     string
	LastSyncAt int64 // epoch ms, 0 before the first sync
	// Last is the result of the last run, when there was one.
	Last  *SyncResult
	Error string
	// Done and Total count the running sync's steps; Total is 0 otherwise.
	Done, Total int
	// Pushed counts the uploads so far in the running sync.
	Pushed int
}

// SyncResult sums up one sync run.
type SyncResult struct {
	Pulled, Pushed, Deleted, Conflicts int
}

// SyncService is the sync engine as the window sees it; package main sets
// App.Sync. Views show State and call SyncNow; the settings call Restart
// after the cloud settings changed (connect, disconnect, a new passphrase).
type SyncService interface {
	State() SyncState
	SyncNow()
	Restart()
}

// QuickNote carries a thought from the quick capture panel to an editor page
// showing today's journal, which appends it, so that the page's next save
// cannot overwrite it. With no such page open, the app writes it to the store.
var QuickNote = mygo.NewEvent[string]("quickNote")

// DocReplaced tells the editor pages which notes sync replaced, so a page
// showing one reloads it.
var DocReplaced = mygo.NewEvent[[]string]("docReplaced")

// FlushDocs asks the editor pages to save pending text now; each answers
// with Editor.Flushed.
var FlushDocs = mygo.NewEvent[int]("flushDocs")

var flushWait struct {
	mu   sync.Mutex
	n    int
	done chan struct{}
}

// DocsReplaced tells the editor pages that sync replaced these notes.
func (a *App) DocsReplaced(ids []string) {
	if len(ids) > 0 && a.Win != nil {
		_ = DocReplaced.Emit(a.Win, ids)
	}
}

// FlushEditors asks the editor pages to save what they hold and waits until
// they did, or for timeout: sync calls it before reading the store.
func (a *App) FlushEditors(timeout time.Duration) {
	if NativeEditor && a.Win != nil {
		// The native editor's documents save on the window's thread.
		done := make(chan struct{})
		a.Update(func() { a.flushNative(time.Now(), true); close(done) })
		select {
		case <-done:
		case <-time.After(timeout):
		}
	}
	if a.Win == nil || a.editors == nil {
		return
	}
	pages := 0
	for _, wv := range []*mygo.WebView{a.editors.main, a.editors.split} {
		if wv != nil {
			pages++
		}
	}
	flushWait.mu.Lock()
	flushWait.n = pages
	flushWait.done = make(chan struct{})
	done := flushWait.done
	flushWait.mu.Unlock()
	if pages == 0 || FlushDocs.Emit(a.Win, 1) != nil {
		return
	}
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// Flushed is a page's answer to FlushDocs.
func (e *Editor) Flushed() {
	flushWait.mu.Lock()
	defer flushWait.mu.Unlock()
	if flushWait.n > 0 {
		flushWait.n--
		if flushWait.n == 0 && flushWait.done != nil {
			close(flushWait.done)
		}
	}
}

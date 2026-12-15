// Package gui is Daily Notebook's interface in MyGo's native UI, drawn on the
// GPU: the four layouts (工作台, 备忘录, 邮件, 液态玻璃), the lists and pages of
// every module, the dialogs and the palette. Documents are the exception:
// each editor pane is a web view showing the Tiptap editor page (editor/),
// which reads and writes through the Store bound for it.
//
// Modules plug in without touching this file: a section registers its views
// with registerSection, an overlay (dialog, palette) with registerOverlay,
// and actions with registerCommand, each from an init function in its own file.
package gui

import (
	"log"
	"reflect"
	"sort"
	"sync"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// SectionView is what a module shows: its list column (a header, which the
// 邮件 layout moves into its toolbar, and the rows) and its page.
type SectionView interface {
	// ListTitle names the list column; ListActions builds the buttons to its right.
	ListTitle() string
	ListActions(c *ui.Context)
	// List builds the column's body, under the header.
	List(c *ui.Context)
	// Page builds the main column.
	Page(c *ui.Context)
}

var (
	sectionMakers = map[Section]func(*App) SectionView{}
	overlays      []overlay
	commands      []*Command
)

type overlay struct {
	order int
	build func(a *App, c *ui.Context)
}

// registerSection installs a module's views; call it from init.
func registerSection(id Section, make func(*App) SectionView) { sectionMakers[id] = make }

var ledgerViewMakers = map[LedgerView]func(*App) SectionView{}

// registerLedgerView installs one of the ledger's views (by month, trips,
// subscriptions), which the ledger section shows; call it from init.
func registerLedgerView(v LedgerView, make func(*App) SectionView) { ledgerViewMakers[v] = make }

// registerOverlay adds what shows over the window (a dialog, the palette),
// built after the layout in order of `order`; call it from init.
func registerOverlay(order int, build func(a *App, c *ui.Context)) {
	overlays = append(overlays, overlay{order, build})
	sort.SliceStable(overlays, func(i, j int) bool { return overlays[i].order < overlays[j].order })
}

// Services are the parts of the app outside the window that views call:
// sync, updates, MCP, sharing, security and the quick panel. The app's main
// package fills them in; nil ones hide their views' controls.
type Services struct {
	DataDir string
	// Platform calls, set by package main.
	SetTheme        func(mode string)
	ShowQuickPanel  func()
	SyncNow         func()
	CheckForUpdates func()
	// Confirm asks with the system's alert before what cannot be undone:
	// ok names the button that goes ahead, and yes runs on the window's
	// thread when it is pressed. nil where there is no system alert, and
	// nothing that asks first goes ahead.
	Confirm func(question, detail, ok string, yes func())
	// Bind returns the Go value for a name the views need from package main
	// (the Cloud, Media, Share and other services), so this package needs no
	// import of main. Views type-assert it to the interface they use.
	Get func(name string) any
}

// App is the window's state: the data, the navigation and the settings.
type App struct {
	Store *store.Store
	Win   *mygo.Window
	Svc   Services
	// Sync is the sync engine, nil until package main starts it.
	Sync SyncService
	UIState

	Prefs     Prefs
	prefsFile *prefsFile
	saved     Prefs

	pal         *Palette
	sections    map[Section]SectionView
	ledgerViews map[LedgerView]SectionView
	editors     *editorPanes
	cache       map[string]cached
	mu          sync.Mutex
	toasts      []string
	// turns is the main thread of an App with no window. turns.go
	turns turns
	// local holds state a module keeps across frames, by the module's key.
	local map[string]any
}

type cached struct {
	rev int
	val any
}

// New makes the app's state for the window; Attach gives it the window.
func New(st *store.Store, svc Services) *App {
	pf, p := loadPrefs(svc.DataDir)
	a := &App{Store: st, Svc: svc, Prefs: p, prefsFile: pf, saved: p, cache: map[string]cached{}, local: map[string]any{}}
	a.UIState = newUIState(&a.Prefs)
	a.sections = map[Section]SectionView{}
	for id, mk := range sectionMakers {
		a.sections[id] = mk(a)
	}
	a.ledgerViews = map[LedgerView]SectionView{}
	for v, mk := range ledgerViewMakers {
		a.ledgerViews[v] = mk(a)
	}
	if st != nil {
		st.OnChange(func(store.Change) { a.Update(func() { a.Rev++ }) })
	}
	return a
}

// Attach gives the app its window, once made, and makes the editor panes.
func (a *App) Attach(w *mygo.Window) {
	a.Win = w
	a.editors = newEditorPanes(a)
	w.Invalidate()
}

// View is the window's content.
func (a *App) View(c *ui.Context) {
	if a.Win == nil {
		a.turns.begin()
		defer func() {
			// What waited for the frame shows in the next.
			if a.turns.end() {
				c.Invalidate()
			}
		}()
	}
	dark := c.Theme().Dark
	switch a.Prefs.Theme {
	case "light":
		dark = false
	case "dark":
		dark = true
	}
	a.pal = NewPalette(dark, a.Prefs.Accent)
	c.SetTheme(a.pal.Theme(c.Theme()))
	for _, msg := range a.takeToasts() {
		c.Toast(msg)
	}
	a.shortcuts(c)
	a.frame(c)
	a.nativeLeave() // nativeeditor.go
	for _, o := range overlays {
		o.build(a, c)
	}
	a.persist()
}

// P is the palette of the frame being built.
func (a *App) P() *Palette {
	if a.pal == nil {
		a.pal = NewPalette(false, a.Prefs.Accent)
	}
	return a.pal
}

// SectionView returns a module's views.
func (a *App) SectionView(id Section) SectionView { return a.sections[id] }

// LedgerViewOf returns one of the ledger's views.
func (a *App) LedgerViewOf(v LedgerView) SectionView { return a.ledgerViews[v] }

// Update runs fn on the main thread and draws a new frame; it is how
// goroutines (the store's writes, sync, network calls) change the state.
// With no window, in a test, it runs here, between the frames.
func (a *App) Update(fn func()) {
	if a.Win == nil {
		a.turns.update(fn)
		return
	}
	a.Win.Update(fn)
}

// Invalidate draws a new frame.
func (a *App) Invalidate() {
	if a.Win != nil {
		a.Win.Invalidate()
	}
}

// Changed bumps the revision, so every Load queries again; for writes that
// do not go through the store.
func (a *App) Changed() { a.Rev++ }

// Toast shows a short message near the bottom of the window, from any goroutine.
func (a *App) Toast(msg string) {
	a.mu.Lock()
	a.toasts = append(a.toasts, msg)
	a.mu.Unlock()
	a.Invalidate()
}

func (a *App) takeToasts() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	t := a.toasts
	a.toasts = nil
	return t
}

// Load returns what fetch returns, queried again only after a write (Rev)
// or for another key: views call it every frame for the data they show.
// Errors are logged and give the zero value.
func Load[T any](a *App, key string, fetch func() (T, error)) T {
	if e, ok := a.cache[key]; ok && e.rev == a.Rev {
		return e.val.(T)
	}
	v, err := fetch()
	if err != nil {
		log.Printf("gui: %s: %v", key, err)
	}
	a.cache[key] = cached{a.Rev, v}
	return v
}

// Local returns a module's own state, made by mk the first time.
func Local[T any](a *App, key string, mk func() *T) *T {
	if v, ok := a.local[key]; ok {
		return v.(*T)
	}
	v := mk()
	a.local[key] = v
	return v
}

// SetPrefs changes the settings with fn and applies them.
func (a *App) SetPrefs(fn func(p *Prefs)) {
	old := a.Prefs
	fn(&a.Prefs)
	a.Prefs.normalize()
	if old.Theme != a.Prefs.Theme && a.Svc.SetTheme != nil {
		a.Svc.SetTheme(a.Prefs.Theme)
	}
}

// persist saves the settings and the state the window reopens with, when
// they changed.
func (a *App) persist() {
	p := a.Prefs
	p.Tabs, p.TabAt = append([]Tab(nil), a.Tabs...), a.Tab
	p.Reopen = string(a.Section)
	p.PanelCollapsed = a.PanelCollapsed
	p.Outline, p.WideDoc = a.Outline, a.WideDoc
	p.LedgerView = string(a.LedgerView)
	if a.TripID != "" && a.TripID != "new" {
		p.Trip = a.TripID
	}
	a.Prefs = p
	if !reflect.DeepEqual(p, a.saved) {
		a.saved = p
		a.prefsFile.save(p)
	}
}

// Close saves what is pending, as the window closes.
func (a *App) Close() {
	a.persist()
	a.prefsFile.flush(a.Prefs)
}

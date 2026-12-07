package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// macApp is the 备忘录 layout with something in every module: notes in a
// nested folder with tags, journal days, todos, a month of spending, a
// trip, subscriptions and a trashed note.
func macApp(t *testing.T, theme string) *App {
	t.Helper()
	a := newTestApp(t, LayoutMac, theme)
	ids, folder := seedNotes(t, a)
	if _, err := a.Store.CreateFolder("项目", &folder); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.CreateFolder("生活", nil); err != nil {
		t.Fatal(err)
	}
	seedJournal(t, a)
	seedTodos(t, a)
	seedLedger(t, a)
	seedSubs(t, a.Store)
	seedTrash(t, a)
	a.ShowNotes("", "")
	a.OpenNote(ids[0], false)
	a.OpenNote(ids[1], true)
	return a
}

// TestMacTour draws every section of 备忘录 in both color modes, the
// panels hidden, a narrow window, settings and the palette:
// DN_SNAPSHOTS=/tmp/mac-snap go test ./gui -run TestMacTour
func TestMacTour(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a := macApp(t, theme)
		tt := newTester(a)
		frames := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
		shot := func(name string) { frames(); snapshot(t, tt, "mac-"+theme+"-"+name) }

		a.ShowNotes("", "")
		shot("notes")
		a.Go(SecJournal)
		shot("journal")
		a.Go(SecTodos)
		shot("todos")
		a.Go(SecLedger)
		a.LedgerView = LedgerMonth
		shot("ledger-month")
		a.LedgerView = LedgerTrips
		shot("ledger-trips")
		a.LedgerView = LedgerSubs
		shot("ledger-subs")
		a.LedgerView = LedgerMonth
		a.Go(SecTrash)
		shot("trash")

		a.ShowNotes("", "")
		a.PanelCollapsed = true
		shot("collapsed")
		a.PanelCollapsed = false

		a.Settings = "general"
		shot("settings")
		a.Settings = ""

		a.SetSearchOpen(true, "", "")
		shot("palette")
		a.SetSearchOpen(false, "", "")
		frames()
	}
	// The smallest window.
	a := macApp(t, "light")
	tt := ui.NewTesterWith(a.View, 900, 560, ui.TesterOptions{})
	for _, s := range []Section{SecNotes, SecTodos, SecLedger} {
		a.Go(s)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		snapshot(t, tt, "mac-narrow-"+string(s))
	}
}

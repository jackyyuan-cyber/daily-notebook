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

// TestMacMotion checks the panels slide rather than jump: half way through
// ⌘\ the source list is part way out, and once settled it is gone and the
// reveal button shows.
func TestMacMotion(t *testing.T) {
	a := macApp(t, "light")
	tt := newTester(a)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	x0, ok := tt.Find("回收站")
	if !ok {
		t.Fatal("no source list")
	}
	a.PanelCollapsed = true
	tt.Frame()
	tt.Advance(90 * time.Millisecond)
	tt.Frame()
	snapshot(t, tt, "mac-motion-mid")
	mid, ok := tt.Find("回收站")
	if !ok || mid.X >= x0.X || mid.W <= 0 {
		t.Errorf("mid-slide the source list is at %v (was %v)", mid, x0)
	}
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("回收站") {
		t.Error("the source list stays after sliding out")
	}
	if !tt.HasText("显示边栏和列表  ⌘\\") {
		t.Error("no reveal button")
	}
	snapshot(t, tt, "mac-motion-end")
}

// TestDialogEnter: in every layout a dialog comes in from a little higher
// and settles in its place.
func TestDialogEnter(t *testing.T) {
	for _, l := range Layouts {
		a := newTestApp(t, l, "light")
		_, folder := seedNotes(t, a)
		a.ShowNotes("", "")
		tt := newTester(a)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		Local(a, "folder-nav", func() *folderNav { return &folderNav{} }).deleting = a.folderTree().ByID[folder]
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		snapshot(t, tt, "enter-mid-"+string(l))
		mid, ok := tt.Find("取消")
		if !ok {
			t.Fatalf("%s: no dialog", l)
		}
		tt.Advance(time.Second)
		tt.Frame()
		snapshot(t, tt, "enter-end-"+string(l))
		end, _ := tt.Find("取消")
		if !(mid.Y < end.Y) {
			t.Errorf("%s: the dialog did not come down into place (%v, then %v)", l, mid.Y, end.Y)
		}
	}
}

// TestDialogExit: in every layout a dialog closing fades out rather than
// vanishing: a frame after it closed, the window is still dimmed.
func TestDialogExit(t *testing.T) {
	lum := func(tt *ui.Tester, x, y int) int {
		r, g, b, _ := tt.Image().At(x, y).RGBA()
		return int(r>>8+g>>8+b>>8) / 3
	}
	for _, l := range Layouts {
		a := newTestApp(t, l, "light")
		_, folder := seedNotes(t, a)
		a.ShowNotes("", "")
		tt := newTester(a)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		open := lum(tt, 1100, 700)
		nav := Local(a, "folder-nav", func() *folderNav { return &folderNav{} })
		nav.deleting = a.folderTree().ByID[folder]
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		dim := lum(tt, 1100, 700)
		if err := tt.Click("取消"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		tt.Frame()
		snapshot(t, tt, "exit-mid-"+string(l))
		mid := lum(tt, 1100, 700)
		tt.Advance(time.Second)
		tt.Frame()
		end := lum(tt, 1100, 700)
		if !(dim < mid && mid < end && end == open) {
			t.Errorf("%s: brightness open %d, dimmed %d, closing %d, closed %d", l, open, dim, mid, end)
		}
	}
}

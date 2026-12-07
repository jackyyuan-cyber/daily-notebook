package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// consoleApp is the console with something in every section: notes in a
// folder with two tabs open, journal days, todos, a month of spending,
// subscriptions, a trip and the trash.
func consoleApp(t *testing.T, theme string, w, h int) (*App, *ui.Tester) {
	t.Helper()
	a := newTestApp(t, LayoutConsole, theme)
	ids, folder := seedNotes(t, a)
	seedJournal(t, a)
	seedTodos(t, a)
	seedLedger(t, a)
	seedSubs(t, a.Store)
	seedTrip(t, a.Store)
	seedTrash(t, a)
	a.ShowNotes(folder, "")
	a.OpenNote(ids[1], false)
	a.OpenNote(ids[0], true)
	a.OpenJournal(today(), true)
	a.Go(SecNotes)
	a.Doc = &DocStats{Words: 1280}
	a.Sync = &chromeSync{st: SyncState{Status: "idle", LastSyncAt: time.Now().Add(-5 * time.Minute).UnixMilli()}}
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: theme == "dark"})
	tt.SetTitleBar(ui.TitleBar{Height: LayoutConsole.Titlebar(), Left: 76, Bottom: 22})
	tt.Frame()
	waitThumbs(tt)
	return a, tt
}

// settle lets transitions finish before a snapshot.
func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
}

// TestConsoleSnapshots draws the console in every section, both themes, the
// list collapsed, the overlays and a narrow window.
func TestConsoleSnapshots(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a, tt := consoleApp(t, theme, 1280, 820)
		shot := func(name string) {
			t.Helper()
			settle(tt)
			snapshot(t, tt, "console-"+theme+"-"+name)
		}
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

		a.Go(SecNotes)
		a.PanelCollapsed = true
		shot("collapsed")
		a.PanelCollapsed = false

		a.SetSearchOpen(true, "", "")
		tt.Frame()
		tt.Type("周")
		shot("palette")
		tt.Key(0, ui.KeyEscape)
		a.SetSearchOpen(true, ">", "")
		shot("commands")
		tt.Key(0, ui.KeyEscape)

		a.Settings = "general"
		shot("settings")
		a.Settings = ""

		a.Toast("已移到「工作」")
		shot("toast")

		a.SetFocus(true)
		shot("focus")
		a.SetFocus(false)

		a.Go(SecTrash)
		settle(tt)
		if err := tt.Click("清空"); err != nil {
			t.Fatal(err)
		}
		shot("dialog")
		tt.Key(0, ui.KeyEscape)

		na, nt := consoleApp(t, theme, 900, 560)
		settle(nt)
		snapshot(t, nt, "console-"+theme+"-narrow-notes")
		na.Go(SecLedger)
		settle(nt)
		snapshot(t, nt, "console-"+theme+"-narrow-ledger")
	}
}

// TestConsoleMotion checks that the console's changes move rather than jump:
// the list folding, the palette fading in, a tab closing; and snapshots a
// frame on the way.
func TestConsoleMotion(t *testing.T) {
	a, tt := consoleApp(t, "light", 1280, 820)
	settle(tt)
	x := func(s string) float32 {
		t.Helper()
		r, ok := tt.Find(s)
		if !ok {
			t.Fatalf("no %q in %q", s, tt.Texts())
		}
		return r.X
	}
	open := x("读书笔记")

	a.PanelCollapsed = true
	tt.Frame()
	tt.Advance(70 * time.Millisecond)
	mid := x("读书笔记")
	snapshot(t, tt, "motion-collapse-mid")
	settle(tt)
	closed := x("读书笔记")
	if !(closed < mid && mid < open) {
		t.Errorf("folding the list: tab at %v, %v on the way, %v folded", open, mid, closed)
	}
	a.PanelCollapsed = false
	settle(tt)
	if got := x("读书笔记"); got != open {
		t.Errorf("unfolded, the tab is at %v, not %v", got, open)
	}

	a.Go(SecTodos)
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	snapshot(t, tt, "motion-section-mid")
	settle(tt)
	a.Go(SecNotes)
	settle(tt)

	a.Go(SecLedger)
	settle(tt)
	tt.Click("事项预算")
	tt.Advance(80 * time.Millisecond)
	snapshot(t, tt, "motion-seg-mid")
	settle(tt)
	if a.LedgerView != LedgerTrips {
		t.Errorf("the segment did not switch the view: %v", a.LedgerView)
	}
	a.LedgerView = LedgerSubs
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	snapshot(t, tt, "motion-seg2-mid")
	settle(tt)
	a.LedgerView = LedgerMonth
	a.Go(SecNotes)
	settle(tt)

	a.SetSearchOpen(true, "", "")
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	snapshot(t, tt, "motion-palette-mid")
	settle(tt)
	tt.Key(0, ui.KeyEscape)
	settle(tt)

	a.SetFocus(true)
	tt.Frame()
	tt.Advance(70 * time.Millisecond)
	snapshot(t, tt, "motion-focus-mid")
	settle(tt)
	a.SetFocus(false)
	settle(tt)
	if got := x("读书笔记"); got != open {
		t.Errorf("out of focus mode, the tab is at %v, not %v", got, open)
	}

	split := a.Tabs[0]
	a.OpenSplit(&split)
	tt.Frame()
	tt.Advance(70 * time.Millisecond)
	snapshot(t, tt, "motion-split-mid")
	settle(tt)
	snapshot(t, tt, "motion-split-open")
	a.OpenSplit(nil)
	settle(tt)

	before := x("今天")
	a.CloseTab(0)
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	snapshot(t, tt, "motion-tab-close-mid")
	settle(tt)
	if tt.HasText("今天") && x("今天") == before {
		t.Errorf("the closed tab is still there")
	}
}

// TestConsoleReduceMotion: asking the desktop for less motion folds the list
// at once.
func TestConsoleReduceMotion(t *testing.T) {
	a, tt := consoleApp(t, "light", 1280, 820)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	settle(tt)
	r, _ := tt.Find("读书笔记")
	a.PanelCollapsed = true
	tt.Frame()
	got, _ := tt.Find("读书笔记")
	if got.X >= r.X-200 {
		t.Errorf("with less motion the list folded over time: tab at %v, then %v", r.X, got.X)
	}
}

package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// mailApp is an app in 邮件 with something in every section: notes in a
// folder (one pinned), journal days, todos, a month of the ledger with a
// trip and subscriptions, and the trash.
func mailApp(t *testing.T, theme string, w, h int) (*App, *ui.Tester, []string) {
	t.Helper()
	a := newTestApp(t, LayoutMail, theme)
	notes, _ := seedNotes(t, a)
	seedJournal(t, a)
	seedTodos(t, a)
	seedLedger(t, a)
	seedSubs(t, a.Store)
	seedTrash(t, a)
	a.Sync = &chromeSync{st: SyncState{Status: "idle", LastSyncAt: time.Now().Add(-5 * time.Minute).UnixMilli()}}
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: theme == "dark"})
	tt.SetTitleBar(ui.TitleBar{Height: LayoutMail.Titlebar(), Left: 76, Bottom: 22})
	tt.Frame()
	return a, tt, notes
}

// settle runs the frames a change animates over.
func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
}

// TestMailSnapshots draws 邮件 in every section and state, light and dark,
// and at the narrowest window, for DN_SNAPSHOTS to look at.
func TestMailSnapshots(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		for _, size := range []struct {
			name string
			w, h int
		}{{"", 1280, 820}, {"-narrow", 900, 560}} {
			a, tt, notes := mailApp(t, theme, size.w, size.h)
			name := "mail-" + theme + size.name
			shot := func(what string) {
				t.Helper()
				settle(tt)
				snapshot(t, tt, name+"-"+what)
			}
			a.Go(SecJournal)
			shot("journal")
			a.ShowNotes("", "")
			a.OpenNote(notes[1], false)
			a.OpenNote(notes[3], true)
			shot("notes")
			a.Go(SecTodos)
			shot("todos")
			a.Go(SecLedger)
			a.LedgerView = LedgerMonth
			shot("ledger")
			a.LedgerView = LedgerTrips
			shot("ledger-trips")
			a.LedgerView = LedgerSubs
			shot("ledger-subs")
			a.LedgerView = LedgerMonth
			a.Go(SecTrash)
			shot("trash")
			if size.name != "" {
				continue
			}
			a.ShowNotes("", "")
			a.PanelCollapsed = true
			shot("collapsed")
			a.PanelCollapsed = false
			a.SetSearchOpen(true, "", "")
			tt.Frame()
			tt.Type("旅行")
			shot("palette")
			tt.Key(0, ui.KeyEscape)
			a.Settings = "general"
			shot("settings")
			a.Settings = ""
			a.Toast("已移到「工作」")
			shot("toast")
		}
	}
}

// TestMailMotion catches 邮件's animations halfway, for DN_SNAPSHOTS: the
// panels sliding away, the selection gliding, a tab closing, the palette
// coming in. Each ends where the view says.
func TestMailMotion(t *testing.T) {
	a, tt, notes := mailApp(t, "light", 1280, 820)
	a.ShowNotes("", "")
	a.OpenNote(notes[1], false)
	a.OpenNote(notes[3], true)
	settle(tt)
	mid := func(name string) {
		t.Helper()
		tt.Frame()
		tt.Advance(90 * time.Millisecond)
		snapshot(t, tt, "mail-motion-"+name)
		settle(tt)
	}

	a.PanelCollapsed = true
	mid("collapse")
	if f := a.mailState().shown; f != 0 {
		t.Errorf("collapsed, the panels are %v shown", f)
	}
	a.PanelCollapsed = false
	mid("expand")
	if f := a.mailState().shown; f != 1 {
		t.Errorf("expanded, the panels are %v shown", f)
	}

	a.OpenNote(notes[0], false)
	mid("select")

	a.CloseTab(0)
	mid("tab-close")

	a.SetSearchOpen(true, "", "")
	mid("palette")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(60 * time.Millisecond)
	snapshot(t, tt, "mail-motion-palette-out")
	settle(tt)

	a.Go(SecLedger)
	settle(tt)
	a.showLedgerView(LedgerSubs)
	mid("ledger-views")
	a.Go(SecTodos)
	settle(tt)
	a.TodoFilter = "all"
	mid("todos-filter")
	a.ShowNotes("", "")
	settle(tt)

	a.SetFocus(true)
	mid("focus")
	a.SetFocus(false)
	mid("unfocus")
}

// TestMailReducedMotion: with the desktop asking for less motion the
// panels are where they go at once.
func TestMailReducedMotion(t *testing.T) {
	a := newTestApp(t, LayoutMail, "light")
	tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.Frame()
	a.PanelCollapsed = true
	tt.Frame()
	tt.Frame()
	if f := a.mailState().shown; f != 0 {
		t.Errorf("reduced motion: the panels are %v shown a frame after hiding", f)
	}
}

// TestMailSplitSlides: the split pane slides in as it opens and out as it
// closes, showing its note until it is gone; the other layouts open it at once.
func TestMailSplitSlides(t *testing.T) {
	a, tt, notes := mailApp(t, "light", 1280, 820)
	a.ShowNotes("", "")
	a.OpenNote(notes[1], false)
	settle(tt)
	ms := a.mailState()

	right := NoteTab(notes[3])
	a.OpenSplit(&right)
	tt.Frame()
	tt.Advance(90 * time.Millisecond)
	snapshot(t, tt, "mail-motion-split-open")
	if ms.splitShown <= 0 || ms.splitShown >= 1 {
		t.Errorf("opening: the split pane is %v open halfway", ms.splitShown)
	}
	settle(tt)
	if ms.splitShown != 1 {
		t.Errorf("opened: %v", ms.splitShown)
	}
	snapshot(t, tt, "mail-split")

	a.OpenSplit(nil)
	tt.Frame()
	tt.Advance(90 * time.Millisecond)
	snapshot(t, tt, "mail-motion-split-close")
	if ms.splitShown <= 0 || ms.splitShown >= 1 {
		t.Errorf("closing: the split pane is %v open halfway", ms.splitShown)
	}
	if d := a.docFor("split"); d.ID != notes[3] {
		t.Errorf("closing: the leaving pane shows %q, not its note", d.ID)
	}
	settle(tt)
	if ms.split != nil || a.docFor("split").Kind != "" {
		t.Errorf("closed: the split pane still shows %v", ms.split)
	}
}

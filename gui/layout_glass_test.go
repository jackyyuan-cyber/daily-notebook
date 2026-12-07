package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// newGlassApp is 液态玻璃 on a database with something in every section:
// folders and notes, a journal day, todos, a month of the ledger, a trip,
// subscriptions and a note in the trash.
func newGlassApp(t *testing.T, theme string) *App {
	t.Helper()
	a := newTestApp(t, LayoutGlass, theme)
	work, notes := seedGlass(t, a.Store)
	a.ShowNotes(work, "")
	a.OpenNote(notes[0], false)
	a.OpenNote(notes[1], true)
	return a
}

// seedGlass fills s and returns the 工作 folder and the notes.
func seedGlass(t *testing.T, s *store.Store) (string, []string) {
	t.Helper()
	must := func(id string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	work := must(s.CreateFolder("工作", nil))
	must(s.CreateFolder("周报", &work))
	travel := must(s.CreateFolder("旅行", nil))
	var notes []string
	for i, title := range []string{"项目计划", "京都行程", "读书笔记", "周会记录", "要丢掉的草稿"} {
		folder := []*string{&work, &travel, nil, &work, nil}[i]
		id := must(s.CreateNote(store.NewNote{FolderID: folder, Title: title}))
		tags := [][]string{{"工作"}, {"旅行", "日本"}, nil, {"工作"}, nil}[i]
		if err := s.SaveNoteContent(id, store.NoteContentPatch{Title: &title, Content: "{}", Plain: title + " 的正文，第一段写了一些要点。", Tags: tags}); err != nil {
			t.Fatal(err)
		}
		notes = append(notes, id)
		// The list sorts by the last edit, in milliseconds: one apart, the
		// notes keep the same order every run.
		time.Sleep(time.Millisecond)
	}
	if err := s.TrashNote(notes[4]); err != nil {
		t.Fatal(err)
	}
	must(s.EnsureJournal(today()))
	for _, title := range []string{"给房东打电话", "整理发票", "订周五的车票"} {
		must(s.CreateTodo(title, nil))
	}
	month := monthOf(today())
	day := func(d int) string {
		if v := fmt.Sprintf("%s-%02d", month, min(d, store.DaysInMonth(month))); v <= today() {
			return v
		}
		return today()
	}
	add := func(typ string, cents int64, cat, note string, d int) {
		must(s.SaveTransaction(store.TxInput{Type: store.TxType(typ), Amount: cents, Category: cat, Note: note, Date: day(d)}, ""))
	}
	add("expense", 380000, "rent", "", 1)
	add("income", 1850000, "salary", "", 1)
	for d, v := range []int64{4600, 6200, 3800, 8500, 16800, 3500} {
		add("expense", v, "lunch", "", d+1)
	}
	add("expense", 4200, "food", "和朋友吃火锅", 2)
	add("expense", 22050, "shopping", "", 4)
	start, end := store.AddDays(today(), -3), store.AddDays(today(), 4)
	must(s.SaveTrip(store.TripInput{Name: "东京", StartDate: &start, EndDate: &end, Budget: 1500000, Members: []store.Member{{ID: "m1", Name: "小林"}}}, ""))
	td := today()
	must(s.SaveSubscription(store.SubscriptionInput{Name: "iCloud+ 200GB", Amount: 2100, Category: "cloud", Unit: store.UnitMonth, Every: 1, StartDate: store.AddDays(td, -80)}, ""))
	must(s.SaveSubscription(store.SubscriptionInput{Name: "Netflix 高级版", Amount: 6800, Category: "vip", Unit: store.UnitMonth, Every: 1, StartDate: store.AddDays(td, -29)}, ""))
	return work, notes
}

// TestGlassSeed fills the database at DN_GLASS_SEED (a data folder of a
// DN_PROFILE, never the real one) for looking at 液态玻璃 in the built app.
func TestGlassSeed(t *testing.T) {
	dir := os.Getenv("DN_GLASS_SEED")
	if dir == "" {
		t.Skip("DN_GLASS_SEED not set")
	}
	if !strings.Contains(filepath.Base(dir), " ") {
		t.Fatal("DN_GLASS_SEED must be a profile's folder (Daily Notebook <profile>)")
	}
	_ = os.MkdirAll(dir, 0o755)
	st, err := store.Open(filepath.Join(dir, "notebook.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	seedGlass(t, st)
	_ = os.WriteFile(filepath.Join(dir, "ui-state.json"), []byte(`{"layout":"glass","theme":"system","imported":true}`), 0o644)
}

func glassTester(a *App, w, h int) *ui.Tester {
	tt := ui.NewTesterWith(a.View, w, h, ui.TesterOptions{Dark: a.Prefs.Theme == "dark"})
	tt.SetTitleBar(ui.TitleBar{Height: a.Layout().Titlebar(), Left: 76, Bottom: 22})
	tt.Frame()
	return tt
}

// TestGlassSnapshots draws 液态玻璃 in both themes: every section and
// ledger view, settings, the palette, a dialog, panels hidden, focus mode,
// a toast, and the smallest window.
func TestGlassSnapshots(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a := newGlassApp(t, theme)
		tt := glassTester(a, 1280, 820)
		shot := func(name string) {
			t.Helper()
			tt.Frame()
			tt.Advance(600 * time.Millisecond)
			snapshot(t, tt, "glass-"+theme+"-"+name)
		}
		shot("notes")
		for _, s := range []Section{SecJournal, SecTodos, SecTrash} {
			a.Go(s)
			if s == SecTodos {
				a.SetTodoFilter("all")
			}
			shot(string(s))
		}
		a.Go(SecLedger)
		for _, v := range []LedgerView{LedgerMonth, LedgerTrips, LedgerSubs} {
			a.showLedgerView(v)
			shot("ledger-" + string(v))
		}
		a.Go(SecNotes)
		a.Settings = "general"
		shot("settings")
		a.Settings = ""
		tt.Frame()

		a.SetSearchOpen(true, "", "")
		tt.Frame()
		tt.Type("京都")
		shot("palette")
		tt.Key(0, ui.KeyEscape)

		a.QuickTxOpen = true
		shot("quicktx")
		a.QuickTxOpen = false
		tt.Frame()

		a.PanelCollapsed = true
		shot("collapsed")
		a.PanelCollapsed = false

		a.SetFocus(true)
		shot("focus")
		tt.Move(4, 400)
		shot("focus-peek-left")
		tt.Move(640, 400)
		a.SetFocus(false)

		a.Toast("已移到「旅行」")
		shot("toast")

		a.OpenSplit(&a.Tabs[0])
		shot("split")
		a.OpenSplit(nil)

		narrow := glassTester(a, 900, 560)
		narrow.Frame()
		narrow.Advance(600 * time.Millisecond)
		snapshot(t, narrow, "glass-"+theme+"-narrow")
		a.Go(SecLedger)
		a.showLedgerView(LedgerMonth)
		narrow.Frame()
		narrow.Advance(600 * time.Millisecond)
		snapshot(t, narrow, "glass-"+theme+"-narrow-ledger")
		a.Go(SecTodos)
		narrow.Frame()
		narrow.Advance(600 * time.Millisecond)
		snapshot(t, narrow, "glass-"+theme+"-narrow-todos")
	}
}

// TestGlassMotion steps through 液态玻璃's motion: the panels sliding away
// and back, the selection gliding (sidebar, todo table), a tab closing and
// the palette coming in.
func TestGlassMotion(t *testing.T) {
	a := newGlassApp(t, "light")
	tt := glassTester(a, 1280, 820)
	tt.Advance(time.Second)
	full := a.Prefs.SideW + a.Prefs.ListW
	// frames writes the frame at each of ms, milliseconds after the change.
	frames := func(name string, ms ...int) {
		t.Helper()
		at := 0
		for _, m := range ms {
			tt.Advance(time.Duration(m-at) * time.Millisecond)
			at = m
			snapshot(t, tt, fmt.Sprintf("motion-%s-%03d", name, m))
		}
	}

	a.PanelCollapsed = true
	tt.Frame()
	frames("collapse", 0, 60, 120, 200, 500)
	if w := a.glassState().panelsW; w != 0 {
		t.Errorf("collapsed panels still %v wide", w)
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "显示边栏和列表  ⌘\\"); !ok {
		t.Error("no reveal button once the panels are away")
	}
	a.PanelCollapsed = false
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	if w := a.glassState().panelsW; w <= 0 || w >= full {
		t.Errorf("panels %v wide on their way back (full %v)", w, full)
	}
	frames("expand", 100, 500)

	a.Go(SecTodos)
	tt.Frame()
	tt.Advance(time.Second)
	a.Go(SecLedger)
	tt.Frame()
	frames("glide", 0, 60, 120, 400)

	a.Go(SecTodos)
	a.SetTodoFilter("all")
	todos, err := a.Store.ListTodos(store.TodosAll)
	if err != nil || len(todos) < 3 {
		t.Fatal("seeded todos:", len(todos), err)
	}
	a.TodoID = todos[0].ID
	tt.Frame()
	tt.Advance(time.Second)
	a.TodoID = todos[2].ID
	tt.Frame()
	frames("todo-glide", 0, 60, 120, 400)

	a.Go(SecNotes)
	tt.Frame()
	tt.Advance(time.Second)
	a.CloseTab(0)
	tt.Frame()
	frames("tab-close", 0, 80, 400)

	a.SetSearchOpen(true, "", "")
	tt.Frame()
	frames("palette", 0, 40, 100, 400)
}

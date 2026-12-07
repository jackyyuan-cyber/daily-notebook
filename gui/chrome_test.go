package gui

import (
	"slices"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// chromeSync is a sync engine in a fixed state, counting SyncNow.
type chromeSync struct {
	st    SyncState
	syncs int
}

func (f *chromeSync) State() SyncState { return f.st }
func (f *chromeSync) SyncNow()         { f.syncs++ }
func (f *chromeSync) Restart()         {}

// chromeFixture is an app with folders (one nested), tagged notes, two
// tabs and a document's stats.
type chromeFixture struct {
	a                 *App
	work, sub, travel string
	notes             []string
}

// docStub stands in for the notes and journal sections, so these tests see
// the chrome alone: the console's notes list starts with the folders, and
// the page is the editor area, whose bars are the chrome's.
type docStub struct {
	a   *App
	sec Section
}

func (d docStub) ListTitle() string {
	if d.sec == SecNotes {
		return "笔记列表"
	}
	return "日记列表"
}
func (d docStub) ListActions(c *ui.Context) {}
func (d docStub) List(c *ui.Context) {
	if d.sec == SecNotes && d.a.Layout() == LayoutConsole {
		d.a.FolderNav(c, true)
	}
}
func (d docStub) Page(c *ui.Context) { d.a.DocArea(c) }

func newChromeApp(t *testing.T, layout Layout, theme string) *chromeFixture {
	t.Helper()
	saved := map[Section]func(*App) SectionView{}
	for _, s := range []Section{SecNotes, SecJournal} {
		saved[s] = sectionMakers[s]
		sectionMakers[s] = func(a *App) SectionView { return docStub{a, s} }
	}
	a := newTestApp(t, layout, theme)
	for s, mk := range saved {
		if mk == nil {
			delete(sectionMakers, s)
		} else {
			sectionMakers[s] = mk
		}
	}
	f := &chromeFixture{a: a}
	s := a.Store
	must := func(id string, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	f.work = must(s.CreateFolder("工作", nil))
	f.sub = must(s.CreateFolder("周报", &f.work))
	f.travel = must(s.CreateFolder("旅行", nil))
	for i, title := range []string{"项目计划", "京都行程", "读书笔记"} {
		folder := []*string{&f.work, &f.travel, nil}[i]
		id := must(s.CreateNote(store.NewNote{FolderID: folder, Title: title}))
		tags := [][]string{{"工作"}, {"旅行", "日本"}, nil}[i]
		if err := s.SaveNoteContent(id, store.NoteContentPatch{Title: &title, Content: "{}", Plain: title + " 的正文", Tags: tags}); err != nil {
			t.Fatal(err)
		}
		f.notes = append(f.notes, id)
	}
	a.ShowNotes(f.work, "")
	a.OpenNote(f.notes[0], false)
	a.OpenJournal(today(), true)
	a.OpenNote(f.notes[1], true)
	a.Doc = &DocStats{Words: 1280}
	a.Sync = &chromeSync{st: SyncState{Status: "idle", LastSyncAt: time.Now().Add(-5 * time.Minute).UnixMilli()}}
	return f
}

func chromeTester(a *App) *ui.Tester {
	tt := newTester(a)
	// The traffic lights, as the window has them.
	tt.SetTitleBar(ui.TitleBar{Height: a.Layout().Titlebar(), Left: 76, Bottom: 22})
	tt.Frame()
	return tt
}

// TestChromeSnapshots draws the chrome in every layout and both themes:
// the notes with folders and tabs, the palette, and focus mode's edges.
func TestChromeSnapshots(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			f := newChromeApp(t, l, theme)
			a := f.a
			tt := chromeTester(a)
			name := string(l) + "-" + theme
			if !tt.HasText("工作") || !tt.HasText("京都行程") {
				t.Errorf("%s: folders or tabs missing: %q", name, tt.Texts())
			}
			snapshot(t, tt, "chrome-"+name+"-notes")

			a.Go(SecTodos)
			tt.Frame()
			snapshot(t, tt, "chrome-"+name+"-todos")
			a.Go(SecNotes)

			a.SetSearchOpen(true, "", "")
			tt.Frame()
			tt.Type("京都")
			snapshot(t, tt, "chrome-"+name+"-palette")
			tt.Key(0, ui.KeyEscape)
			if a.SearchOpen {
				t.Errorf("%s: Escape left the palette open", name)
			}

			a.SetSearchOpen(true, ">", "")
			tt.Frame()
			snapshot(t, tt, "chrome-"+name+"-commands")
			tt.Key(0, ui.KeyEscape)

			a.PanelCollapsed = true
			tt.Frame()
			snapshot(t, tt, "chrome-"+name+"-collapsed")
			a.PanelCollapsed = false

			a.SetFocus(true)
			tt.Frame()
			tt.Move(4, 400)
			snapshot(t, tt, "chrome-"+name+"-peek-left")
			if !a.Peeking("left") {
				t.Errorf("%s: the left edge did not bring the chrome back", name)
			}
			tt.Move(640, 4)
			tt.Move(640, 4)
			snapshot(t, tt, "chrome-"+name+"-peek-top")
			if !a.Peeking("top") || a.Peeking("left") {
				t.Errorf("%s: peeking left %v top %v", name, a.Peeking("left"), a.Peeking("top"))
			}
			tt.Move(640, 400)
			tt.Move(640, 400)
			if a.Peeking("top") {
				t.Errorf("%s: the top stays after the pointer left", name)
			}
			a.SetFocus(false)

			a.Toast("已移到「旅行」")
			tt.Frame()
			tt.Advance(400 * time.Millisecond)
			if !tt.HasText("已移到「旅行」") {
				t.Errorf("%s: no toast", name)
			}
			snapshot(t, tt, "chrome-"+name+"-toast")
		}
	}
}

func TestRailAndTitleBar(t *testing.T) {
	f := newChromeApp(t, LayoutConsole, "light")
	a := f.a
	tt := chromeTester(a)
	if !tt.HasText("笔记") || !tt.HasText("工作") {
		t.Fatalf("crumbs missing: %q", tt.Texts())
	}
	if err := tt.Click("待办"); err != nil {
		t.Fatal(err)
	}
	if a.Section != SecTodos || !tt.HasText("今天") {
		t.Errorf("section %s, texts %q", a.Section, tt.Texts())
	}
	if err := tt.Click("切换外观"); err != nil {
		t.Fatal(err)
	}
	if a.Prefs.Theme != "dark" {
		t.Errorf("theme %q after light", a.Prefs.Theme)
	}
	if err := tt.Click("显示/隐藏列表  ⌘\\"); err != nil {
		t.Fatal(err)
	}
	if !a.PanelCollapsed {
		t.Error("the panel stays")
	}
	if err := tt.Click("搜索或输入 > 执行命令"); err != nil {
		t.Fatal(err)
	}
	if !a.SearchOpen {
		t.Error("the command bar did not open the palette")
	}
}

func TestStatusBarSync(t *testing.T) {
	pageEditor(t) // the page reports the 1280 words
	f := newChromeApp(t, LayoutConsole, "light")
	a := f.a
	tt := chromeTester(a)
	if !tt.HasText("已同步 · 5 分钟前") || !tt.HasText("1280 字 · 已保存") {
		t.Fatalf("status bar: %q", tt.Texts())
	}
	if err := tt.Click("已同步 · 5 分钟前"); err != nil {
		t.Fatal(err)
	}
	if fs := a.Sync.(*chromeSync); fs.syncs != 1 {
		t.Errorf("synced %d times", fs.syncs)
	}
	a.Sync.(*chromeSync).st = SyncState{Status: "syncing", Done: 3, Total: 10}
	tt.Frame()
	if !tt.HasText("同步中 3/10") {
		t.Errorf("syncing: %q", tt.Texts())
	}
	a.Sync = nil
	tt.Frame()
	if err := tt.Click("未开启同步"); err != nil {
		t.Fatal(err)
	}
	if a.Settings != "sync" {
		t.Errorf("settings %q", a.Settings)
	}
}

func TestMacSidebar(t *testing.T) {
	f := newChromeApp(t, LayoutMac, "light")
	a := f.a
	tt := chromeTester(a)
	for _, s := range []string{"日记", "全部笔记", "文件夹", "工作", "周报", "旅行", "回收站", "标签", "日本", "搜索"} {
		if !tt.HasText(s) {
			t.Errorf("source list lacks %q", s)
		}
	}
	if err := tt.Click("日本"); err != nil {
		t.Fatal(err)
	}
	if a.Section != SecNotes || a.Tag != "日本" {
		t.Errorf("tag %q", a.Tag)
	}
	if err := tt.Click("日本"); err != nil {
		t.Fatal(err)
	}
	if a.Tag != "" {
		t.Errorf("tag %q after a second click", a.Tag)
	}
	if err := tt.Click("快捷键"); err != nil {
		t.Fatal(err)
	}
	if a.Settings != "shortcuts" {
		t.Errorf("settings %q", a.Settings)
	}
	a.Settings = ""
	tt.Frame()
	tt.Advance(time.Second) // let the settings dialog fade out
	if err := tt.Click("隐藏边栏和列表  ⌘\\"); err != nil {
		t.Fatal(err)
	}
	if !a.PanelCollapsed {
		t.Fatal("the panels stay")
	}
	if err := tt.Click("显示边栏和列表  ⌘\\"); err != nil {
		t.Fatal(err)
	}
	if a.PanelCollapsed {
		t.Error("the reveal button did not bring them back")
	}
}

func TestFolderNav(t *testing.T) {
	f := newChromeApp(t, LayoutMac, "light")
	a := f.a
	tt := chromeTester(a)

	// Fold 工作: 周报 goes, and the fold is remembered.
	if err := tt.Click("折叠"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(a.Prefs.FoldersCollapsed, f.work) || tt.HasText("周报") {
		t.Fatalf("folded %v, texts %q", a.Prefs.FoldersCollapsed, tt.Texts())
	}
	// Opening a folder inside a folded one unfolds the way to it.
	a.ShowNotes(f.sub, "")
	tt.Frame()
	tt.Frame()
	if slices.Contains(a.Prefs.FoldersCollapsed, f.work) || !tt.HasText("周报") {
		t.Errorf("not unfolded: %v", a.Prefs.FoldersCollapsed)
	}

	// A new folder, named and saved with Enter, is shown.
	if err := tt.Click("新建文件夹"); err != nil {
		t.Fatal(err)
	}
	tt.Type("灵感")
	tt.Key(0, ui.KeyEnter)
	tree, _ := a.Store.ListFolders()
	var added *store.FolderNode
	for _, n := range tree.Flat {
		if n.Name == "灵感" {
			added = n
		}
	}
	if added == nil || a.FolderID != added.ID {
		t.Fatalf("new folder %v, showing %q", added, a.FolderID)
	}

	// Rename through the menu; Escape gives up, Enter saves.
	if err := tt.RightClick("旅行"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("重命名"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("出行")
	tt.Key(0, ui.KeyEnter)
	if tree, _ := a.Store.ListFolders(); tree.ByID[f.travel].Name != "出行" || !tt.HasText("出行") {
		t.Errorf("renamed: %q", tt.Texts())
	}

	// A new note in a folder opens in a tab of its own.
	tabs := len(a.Tabs)
	if err := tt.RightClick("出行"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("新建笔记"); err != nil {
		t.Fatal(err)
	}
	if len(a.Tabs) != tabs+1 || a.FolderID != f.travel {
		t.Errorf("tabs %d → %d, folder %q", tabs, len(a.Tabs), a.FolderID)
	}

	// Delete asks first, then trashes what is inside.
	a.ShowNotes(f.sub, "")
	tt.Frame()
	if err := tt.RightClick("工作"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("删除文件夹"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("删除文件夹「工作」，连同其中的1 个子文件夹和1 篇笔记（移到回收站）？") {
		t.Fatalf("no question: %q", tt.Texts())
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tree, _ = a.Store.ListFolders()
	if tree.ByID[f.work] != nil || a.FolderID != "" {
		t.Errorf("work left %v, showing %q", tree.ByID[f.work] != nil, a.FolderID)
	}
}

// dragFrom presses at one point and lets go at another, moving between.
func dragFrom(tt *ui.Tester, x0, y0, x1, y1 float32) {
	tt.Press(x0, y0)
	for i := 1; i <= 6; i++ {
		k := float32(i) / 6
		tt.Move(x0+(x1-x0)*k, y0+(y1-y0)*k)
	}
	tt.Release(x1, y1)
	tt.Frame()
}

func TestDragOntoFolders(t *testing.T) {
	f := newChromeApp(t, LayoutMac, "light")
	a := f.a
	// A stand-in for the notes list's rows: a note to drag.
	note := f.notes[2]
	view := func(c *ui.Context) {
		a.View(c)
		ui.Text(c, "拖动的笔记").Absolute().Left(600).Top(400).Padding(8).Drag(NoteDrag{IDs: []string{note}})
	}
	tt := ui.NewTester(view, 1280, 820)
	tt.Frame()
	src, _ := tt.Find("拖动的笔记")
	dst, ok := tt.Find("出行")
	if !ok {
		dst, _ = tt.Find("旅行")
	}
	dragFrom(tt, src.X+src.W/2, src.Y+src.H/2, dst.X+dst.W/2, dst.Y+dst.H/2)
	n, _ := a.Store.GetNote(note)
	if n.FolderID == nil || *n.FolderID != f.travel {
		t.Fatalf("note in %v", n.FolderID)
	}

	// Onto 回收站: trashed, its tab closed.
	a.OpenNote(note, true)
	tt.Frame()
	dst, _ = tt.Find("回收站")
	dragFrom(tt, src.X+src.W/2, src.Y+src.H/2, dst.X+dst.W/2, dst.Y+dst.H/2)
	n, _ = a.Store.GetNote(note)
	if n.DeletedAt == nil || slices.ContainsFunc(a.Tabs, func(t Tab) bool { return t.ID == note }) {
		t.Errorf("not trashed: %v, tabs %v", n.DeletedAt, a.Tabs)
	}
	if !tt.HasText("已移到回收站") {
		t.Errorf("no toast: %q", tt.Texts())
	}

	// A folder onto another: 旅行 under 工作.
	src, _ = tt.Find("旅行")
	dst, _ = tt.Find("工作")
	dragFrom(tt, src.X+src.W/2, src.Y+src.H/2, dst.X+dst.W/2, dst.Y+dst.H/2)
	tree, _ := a.Store.ListFolders()
	if p := tree.ByID[f.travel].Parent; p == nil || *p != f.work {
		t.Errorf("旅行 under %v", p)
	}
}

func TestTabBar(t *testing.T) {
	f := newChromeApp(t, LayoutConsole, "light")
	a := f.a
	tt := chromeTester(a)
	// 今天 | 京都行程 | 项目计划
	if len(a.Tabs) != 3 || !tt.HasText("今天") {
		t.Fatalf("tabs %v %q", a.Tabs, tt.Texts())
	}
	if err := tt.Click("项目计划"); err != nil {
		t.Fatal(err)
	}
	if a.Tab != 2 || a.NoteID != f.notes[0] {
		t.Errorf("active %d %q", a.Tab, a.NoteID)
	}
	// Drag 项目计划 onto 今天: it goes first, and stays the active one.
	src, _ := tt.Find("项目计划")
	dst, _ := tt.Find("今天")
	dragFrom(tt, src.X+src.W/2, src.Y+src.H/2, dst.X+dst.W/2, dst.Y+dst.H/2)
	if a.Tabs[0].ID != f.notes[0] || a.Tab != 0 {
		t.Errorf("moved: %v, active %d", a.Tabs, a.Tab)
	}
	// Middle-click closes.
	r, _ := tt.Find("今天")
	tt.PressButton(2, r.X+r.W/2, r.Y+r.H/2)
	tt.ReleaseButton(2, r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if len(a.Tabs) != 2 {
		t.Errorf("tabs after a middle click: %v", a.Tabs)
	}
	// The menu opens a tab on the right.
	if err := tt.RightClick("京都行程"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("在右侧打开"); err != nil {
		t.Fatal(err)
	}
	if a.Split == nil || a.Split.ID != f.notes[1] {
		t.Errorf("split %v", a.Split)
	}
}

func TestPalette(t *testing.T) {
	f := newChromeApp(t, LayoutConsole, "light")
	a := f.a
	tt := chromeTester(a)

	// No query: the other tabs, by ⌘ number.
	a.SetSearchOpen(true, "", "")
	tt.Frame()
	if !tt.HasText("标签页") || !tt.HasText("⌘1") {
		t.Errorf("tabs group: %q", tt.Texts())
	}
	tt.Type("京都")
	if !tt.HasText("内容") || !tt.HasText("笔记") {
		t.Fatalf("hits: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if a.SearchOpen || a.NoteID != f.notes[1] || a.Section != SecNotes {
		t.Errorf("open %v note %q", a.SearchOpen, a.NoteID)
	}

	// ⌘↵ opens on the right.
	a.SetSearchOpen(true, "", "")
	tt.Frame()
	tt.Type("读书")
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.Split == nil || a.Split.ID != f.notes[2] {
		t.Errorf("split %v", a.Split)
	}
	a.OpenSplit(nil)

	// A date jumps to its journal.
	a.SetSearchOpen(true, "", "")
	tt.Frame()
	tt.Type("昨天")
	if !tt.HasText("昨天的日记") {
		t.Fatalf("no jump: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if a.Section != SecJournal || a.JournalDate != store.AddDays(today(), -1) {
		t.Errorf("journal %q", a.JournalDate)
	}

	// ">": commands; down picks the next, Enter runs it.
	a.SetSearchOpen(true, ">", "")
	tt.Frame()
	tt.Type("qhzt")
	if !tt.HasText("切换浅色/深色") {
		t.Fatalf("commands: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	if a.Prefs.Theme != "dark" || a.Prefs.RecentCommands[0] != "toggle-theme" {
		t.Errorf("theme %q recent %v", a.Prefs.Theme, a.Prefs.RecentCommands)
	}
	a.SetSearchOpen(true, ">", "")
	tt.Frame()
	// The command used last leads the list.
	if st := Local(a, "palette", func() *palette { return &palette{} }); len(st.items) == 0 || st.items[0].title != "切换浅色/深色" {
		t.Errorf("first command: %+v", st.items[:min(1, len(st.items))])
	}
	tt.Type("zzzz")
	if !tt.HasText("没有匹配的命令") {
		t.Errorf("empty: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)

	// Down then Enter: the second hit.
	a.SetSearchOpen(true, "", "")
	tt.Frame()
	tt.Type("笔记")
	tt.Key(0, ui.KeyDown)
	st := Local(a, "palette", func() *palette { return &palette{} })
	if st.index != 1 {
		t.Errorf("index %d", st.index)
	}
	tt.Key(0, ui.KeyEscape)

	// For the split pane: documents only, opened on the right.
	a.SetSearchOpen(true, "", "split")
	tt.Frame()
	if !tt.HasText("右侧") || tt.HasText("最近使用") {
		t.Errorf("split palette: %q", tt.Texts())
	}
	tt.Type("项目")
	tt.Key(0, ui.KeyEnter)
	if a.Split == nil || a.Split.ID != f.notes[0] {
		t.Errorf("split %v", a.Split)
	}
}

func TestMailBars(t *testing.T) {
	pageEditor(t) // the page reports the 1280 words
	f := newChromeApp(t, LayoutMail, "light")
	a := f.a
	tt := chromeTester(a)
	if !tt.HasText("搜索全部内容") || !tt.HasText("1280 字 · 已保存") {
		t.Errorf("mail bars: %q", tt.Texts())
	}
	a.PanelCollapsed = true
	tt.Frame()
	if !tt.HasText("全部笔记") && !tt.HasText("工作") {
		t.Errorf("crumbs: %q", tt.Texts())
	}
	if err := tt.Click("显示边栏和列表  ⌘\\"); err != nil {
		t.Fatal(err)
	}
	if a.PanelCollapsed {
		t.Error("still collapsed")
	}
}

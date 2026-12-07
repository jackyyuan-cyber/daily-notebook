package gui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// seedNotes makes a folder and a few notes, the last one pinned; it returns
// their ids, oldest first, and the folder's.
func seedNotes(t *testing.T, a *App) ([]string, string) {
	t.Helper()
	st := a.Store
	folder, err := st.CreateFolder("工作", nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range []struct {
		title, plain string
		tags         []string
		folder       bool
	}{
		{"读书笔记", "《置身事内》第三章，土地财政", []string{"读书"}, false},
		{"周会纪要", "本周进度：同步改造完成", []string{"工作", "会议"}, true},
		{"", "", nil, false},
		{"旅行清单", "护照、充电器、转换插头", nil, false},
	} {
		var f *string
		if n.folder {
			f = &folder
		}
		id, err := st.CreateNote(store.NewNote{FolderID: f, Title: n.title})
		if err != nil {
			t.Fatal(err)
		}
		if n.plain != "" {
			doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"` + n.plain + `"}]}]}`
			if err := st.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: n.plain, Tags: n.tags, OpenTasks: []string{}}); err != nil {
				t.Fatal(err)
			}
		}
		ids = append(ids, id)
	}
	if err := st.SetNotePinned(ids[3], true); err != nil {
		t.Fatal(err)
	}
	return ids, folder
}

func TestNotesListLayouts(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, l, theme)
			_, folder := seedNotes(t, a)
			long, _ := a.Store.CreateNote(store.NewNote{FolderID: &folder, Title: "一个很长很长的标题，长到一行放不下，要用省略号收尾才对"})
			_ = a.Store.SaveNoteContent(long, store.NoteContentPatch{Content: `{"type":"doc","content":[]}`, Plain: strings.Repeat("字", 23456),
				Tags: []string{"标签一", "标签二", "标签三", "标签四", "标签五"}, OpenTasks: []string{}})
			a.Go(SecNotes)
			tt := newTester(a)
			tt.Frame()
			if !tt.HasText("周会纪要") || !tt.HasText("无标题") || !tt.HasText("#工作 #会议") {
				t.Fatalf("%s/%s: rows missing: %q", l, theme, tt.Texts())
			}
			if a.NoteID == "" {
				t.Errorf("%s: the first visit opens no note", l)
			}
			want := "笔记"
			if l != LayoutConsole {
				want = "全部笔记"
			}
			if !tt.HasText(want) {
				t.Errorf("%s: title %q missing", l, want)
			}
			snapshot(t, tt, "notes-"+string(l)+"-"+theme)
		}
	}
}

func TestNotesEmpty(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	a.Go(SecNotes)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("还没有笔记") {
		t.Fatalf("no empty state: %q", tt.Texts())
	}
	if err := tt.Click("新建笔记"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.NoteID == "" {
		t.Error("新建笔记 opened no note")
	}
	snapshot(t, tt, "notes-empty")
}

func TestNotesClickKeysAndBatch(t *testing.T) {
	// The list's clicks and keys, by the texts of its rows and batch bar,
	// which the native editor's title and buttons would share; and the
	// untitled note stays, where the editor would discard it as ↓ leaves it.
	pageEditor(t)
	a := newTestApp(t, LayoutConsole, "light")
	ids, _ := seedNotes(t, a)
	a.Go(SecNotes)
	tt := newTester(a)
	tt.Frame()

	// The list's order: pinned first, then newest.
	list, _ := a.Store.ListNotes(store.NoteFilter{})
	if err := tt.Click(nlTitle(list[2].Title)); err != nil {
		t.Fatal(err)
	}
	if a.NoteID != list[2].ID {
		t.Fatalf("click opened %q, want %q", a.NoteID, list[2].ID)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.NoteID != list[1].ID {
		t.Errorf("↑ opened %q, want %q", a.NoteID, list[1].ID)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.NoteID != list[3].ID {
		t.Errorf("↓↓ opened %q, want %q", a.NoteID, list[3].ID)
	}

	// ⌘-click picks the open note and another; the batch bar shows.
	if err := tt.ClickWith(ui.Super, "周会纪要"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.Selected) != 2 || !tt.HasText("已选 2 篇") {
		t.Fatalf("selected %v, texts %q", a.Selected, tt.Texts())
	}
	snapshot(t, tt, "notes-batch")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if len(a.Selected) != 0 {
		t.Errorf("esc left %v selected", a.Selected)
	}

	// ⇧-click picks a range from the anchor.
	if err := tt.Click(nlTitle(list[0].Title)); err != nil {
		t.Fatal(err)
	}
	if err := tt.ClickWith(ui.Shift, nlTitle(list[3].Title)); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.Selected) != 4 {
		t.Fatalf("⇧-click selected %v, want all four", a.Selected)
	}
	if err := tt.Click("置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	notes, _ := a.Store.ListNotes(store.NoteFilter{})
	for _, n := range notes {
		if n.Pinned == 0 {
			t.Errorf("%q not pinned", n.Title)
		}
	}
	if len(a.Selected) != 0 {
		t.Error("the batch stays after 置顶")
	}

	// Batch delete trashes them all.
	a.Selected = []string{ids[0], ids[1]}
	tt.Frame()
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	trash, _ := a.Store.ListNotes(store.NoteFilter{Trash: true})
	if len(trash) != 2 {
		t.Errorf("trash has %d, want 2", len(trash))
	}
	if slices.ContainsFunc(a.Tabs, func(t Tab) bool { return t.IsNote() && (t.ID == ids[0] || t.ID == ids[1]) }) {
		t.Errorf("tabs of trashed notes stay: %v", a.Tabs)
	}
}

func TestNotesRowMenu(t *testing.T) {
	a := newTestApp(t, LayoutMac, "light")
	ids, folder := seedNotes(t, a)
	a.Go(SecNotes)
	tt := newTester(a)
	tt.Frame()

	if err := tt.RightClick("读书笔记"); err != nil {
		t.Fatal(err)
	}
	menu := tt.Menu()
	for _, want := range []string{"在新标签页打开", "在右侧打开", "置顶", "分享为网页…", "移到「工作」", "移到回收站"} {
		if !slices.Contains(menu, want) {
			t.Errorf("menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem("移到「工作」"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	n, _ := a.Store.GetNote(ids[0])
	if n.FolderID == nil || *n.FolderID != folder {
		t.Errorf("not moved: %v", n.FolderID)
	}

	if err := tt.RightClick("读书笔记"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("分享为网页…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.ShareNoteID != ids[0] {
		t.Errorf("share opened for %q", a.ShareNoteID)
	}
	// The share dialog opened over the list; let it close and fade out.
	a.ShareNoteID = ""
	tt.Frame()
	tt.Advance(time.Second)

	if err := tt.RightClick("周会纪要"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("在右侧打开"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Split == nil || a.Split.ID != ids[1] {
		t.Errorf("split %v", a.Split)
	}

	a.OpenNote(ids[0], false)
	tt.Frame()
	if err := tt.RightClick("读书笔记"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("移到回收站"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(ids[0]); n.DeletedAt == nil {
		t.Fatal("not trashed")
	}
	if a.NoteID == ids[0] || a.NoteID == "" {
		t.Errorf("the tab did not move on to a neighbor: %q", a.NoteID)
	}
	if !tt.HasText("已移到回收站") {
		t.Errorf("no undo toast: %q", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(ids[0]); n.DeletedAt != nil {
		t.Error("undo did not restore")
	}
}

func TestNotesFolderTitle(t *testing.T) {
	a := newTestApp(t, LayoutMail, "light")
	_, folder := seedNotes(t, a)
	a.ShowNotes(folder, "")
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("工作") || tt.HasText("读书笔记") {
		t.Errorf("folder view: %q", tt.Texts())
	}
	a.ShowNotes("", "读书")
	tt.Frame()
	if !tt.HasText("#读书") {
		t.Errorf("tag view: %q", tt.Texts())
	}
	a.ShowNotes("", "nothing")
	tt.Frame()
	if !tt.HasText("没有带这个标签的笔记") {
		t.Errorf("tag empty: %q", tt.Texts())
	}
}

func TestNlChars(t *testing.T) {
	for n, want := range map[int64]string{309: "309 字", 14000: "1.4万 字", 20000: "2万 字"} {
		if got := nlChars(n); got != want {
			t.Errorf("nlChars(%d) = %q, want %q", n, got, want)
		}
	}
}

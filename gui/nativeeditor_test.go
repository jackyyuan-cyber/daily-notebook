package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func nativeOn(t *testing.T) {
	t.Helper()
	was := NativeEditor
	NativeEditor = true
	t.Cleanup(func() { NativeEditor = was })
}

// pageEditor turns the native editor off, for a test of what the page
// reports, as its word count in the status bar.
func pageEditor(t *testing.T) {
	t.Helper()
	was := NativeEditor
	NativeEditor = false
	t.Cleanup(func() { NativeEditor = was })
}

// pause lets typing pause long enough to be saved.
func pause(tt *ui.Tester) {
	tt.Advance(nativeSaveDelay + 100*time.Millisecond)
	tt.Frame()
}

// TestNativeEditorNote: with the switch on, a note opens in the native
// editor, its title and text; typing saves the editor's JSON with its text,
// tags and open tasks; a change from elsewhere shows.
func TestNativeEditorNote(t *testing.T) {
	nativeOn(t)
	{
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, theme)
			id, _ := a.Store.CreateNote(store.NewNote{Title: "周会纪要"})
			doc := `{"type":"doc","content":[{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"本周"}]},{"type":"paragraph","content":[{"type":"text","text":"同步改造完成 #工作"}]},{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"写周报"}]}]}]}]}`
			if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "本周\n同步改造完成 #工作\n写周报", Tags: []string{"工作"}, OpenTasks: []string{"写周报"}}); err != nil {
				t.Fatal(err)
			}
			a.Go(SecNotes)
			a.OpenNote(id, false)
			tt := newTester(a)
			tt.Frame()
			tt.Frame()
			if a.nativeDocs()["note:"+id] == nil {
				t.Fatalf("%s: the note did not open in the native editor", theme)
			}
			snapshot(t, tt, "native-"+theme)
			if theme != "light" {
				continue
			}

			// Type at the end of the text.
			nd := a.nativeDocs()["note:"+id]
			clickAccess(t, tt, "正文")
			nd.rt.SetSelection(nd.rt.Text().Len(), nd.rt.Text().Len())
			tt.Type("和 #计划")
			tt.Frame()
			if !nd.dirty {
				t.Fatalf("typing left nothing to save; texts %q", tt.Texts())
			}
			pause(tt)
			tt.Frame()
			if s := nd.rt.Text().PlainText(); !strings.Contains(s, "写周报和 #计划") {
				t.Fatalf("after saving the editor shows %q", s)
			}
			got, _ := a.Store.GetNote(id)
			if !strings.Contains(got.Content, `"text":"写周报和 #计划"`) || !strings.Contains(got.Plain, "写周报和 #计划") || !strings.Contains(got.Tags, "计划") || !strings.Contains(got.OpenTasks, "写周报和 #计划") {
				t.Errorf("saved %s\nplain %q tags %q open %q", got.Content, got.Plain, got.Tags, got.OpenTasks)
			}
			if !strings.Contains(got.Content, `{"type":"heading","attrs":{"level":2}`) {
				t.Errorf("the heading changed: %s", got.Content)
			}
			if a.Doc == nil || a.Doc.Words == 0 || a.Doc.Saving {
				t.Errorf("status bar: %+v", a.Doc)
			}

			// A sync rewrites the note.
			other := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"别处改的"}]}]}`
			if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: other, Plain: "别处改的", OpenTasks: []string{}}); err != nil {
				t.Fatal(err)
			}
			a.Rev++
			tt.Frame()
			tt.Frame()
			if s := nd.rt.Text().PlainText(); s != "别处改的" {
				t.Errorf("after a change elsewhere the editor shows %q", s)
			}
		}
	}
}

// TestNativeEditorTitle: the title saves as it is typed.
func TestNativeEditorTitle(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "标题")
	tt.Type("新的标题")
	tt.Frame()
	pause(tt)
	if got, _ := a.Store.GetNote(id); got.Title != "新的标题" {
		t.Errorf("title %q", got.Title)
	}
}

// TestNativeEditorJournal: today's journal opens empty in the native
// editor; the first words written make its note.
func TestNativeEditorJournal(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "dark")
	a.Go(SecJournal)
	a.OpenJournal(today(), false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["journal:"+today()]
	if nd == nil {
		t.Fatal("today did not open in the native editor")
	}
	snapshot(t, tt, "native-journal-dark")
	clickAccess(t, tt, "正文")
	tt.Type("早上跑步")
	tt.Frame()
	pause(tt)
	j, _ := a.Store.FindJournal(today())
	if j == nil || !strings.Contains(j.Content, "早上跑步") || j.Plain != "早上跑步" {
		t.Fatalf("journal %+v", j)
	}
}

// TestNativeEditorLeavesBlocks: a note with a table of merged cells stays
// with the page.
func TestNativeEditorLeavesBlocks(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "带表格"})
	doc := `{"type":"doc","content":[{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":2,"rowspan":1,"colwidth":null,"align":null},"content":[{"type":"paragraph","content":[{"type":"text","text":"格"}]}]}]}]}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "格", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	if a.nativeDocs()["note:"+id] != nil {
		t.Error("a note with merged cells opened in the native editor")
	}
}

func TestCountWords(t *testing.T) {
	for s, want := range map[string]int{"": 0, "你好世界": 4, "hello world": 2, "写 Go 代码 3 次": 6, "it's a-b_c": 2} {
		if got := countWords(s); got != want {
			t.Errorf("countWords(%q) = %d, want %d", s, got, want)
		}
	}
}

// clickAccess clicks the middle of the element assistive technology knows
// by name: the editor's text and title have no visible label to click.
func clickAccess(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	info, ok := tt.Access(name)
	if !ok {
		t.Fatalf("nothing is named %q", name)
	}
	b := info.Bounds
	tt.ClickAt(b.X+b.W/2, b.Y+min(b.H/2, 20))
	tt.Frame()
}

// TestNativeEditorHeader: the buttons at the top right pin a note, copy it
// as Markdown, open it on the right and trash it; the line under the title
// moves it to a folder and shows its tags.
func TestNativeEditorHeader(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	folder, _ := a.Store.CreateFolder("工作", nil)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "周会"})
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"同步完成 #工作"}]}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "同步完成 #工作", Tags: []string{"工作"}, OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	for _, s := range []string{"未归档", "#工作", "6 字"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	snapshot(t, tt, "native-header")

	// The text's context menu: the editing, then the note's settings apart,
	// each checked while on.
	textMenu := func() []string {
		t.Helper()
		ed, ok := tt.Access("正文")
		if !ok {
			t.Fatal("no text")
		}
		tt.RightClickAt(ed.Bounds.X+ed.Bounds.W-20, ed.Bounds.Y+12)
		tt.Frame()
		return tt.Menu()
	}
	m := textMenu()
	if i, j := slices.Index(m, "Paste"), slices.Index(m, "宽版"); i < 0 || j < i || !slices.Contains(m, "显示目录") || !slices.Contains(m, "置顶") {
		t.Fatalf("context menu %q", m)
	}
	if err := tt.ChooseMenuItem("置顶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(id); n.Pinned == 0 {
		t.Error("置顶 left the note unpinned")
	}
	textMenu()
	if err := tt.ChooseMenuItem("宽版"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.WideDoc {
		t.Error("宽版 left the column narrow")
	}
	// Under the text, where a short note leaves the page empty, the menu
	// has them alone.
	ed, _ := tt.Access("正文")
	tt.RightClickAt(ed.Bounds.X+40, ed.Bounds.Y+ed.Bounds.H+100)
	tt.Frame()
	if m := tt.Menu(); !slices.Equal(m, []string{"宽版", "显示目录", "置顶"}) {
		t.Fatalf("the menu under the text: %q", m)
	}
	tt.CloseMenu()
	tt.Frame()
	if tt.HasText("置顶") || tt.HasText("宽版") {
		t.Errorf("the buttons are still at the top: %q", tt.Texts())
	}

	clickAccess(t, tt, "移动到文件夹")
	if m := tt.Menu(); !slices.Contains(m, "工作") || !slices.Contains(m, "不放入文件夹") {
		t.Fatalf("folder menu %q", m)
	}
	if err := tt.ChooseMenuItem("工作"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(id); n.FolderID == nil || *n.FolderID != folder {
		t.Errorf("moved to %v", n.FolderID)
	}

	clickAccess(t, tt, "更多")
	menu := tt.Menu()
	// The note's settings first, then the rest.
	if len(menu) < 3 || !slices.Equal(menu[:3], []string{"宽版", "显示目录", "置顶"}) {
		t.Errorf("more menu %q doesn't start with the note's settings", menu)
	}
	for _, want := range []string{"分享为网页…", "复制为 Markdown", "在右侧打开", "移到回收站"} {
		if !slices.Contains(menu, want) {
			t.Errorf("more menu %q lacks %q", menu, want)
		}
	}
	if err := tt.ChooseMenuItem("复制为 Markdown"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "# 周会\n\n同步完成 #工作" {
		t.Errorf("copied %q", got)
	}

	// Another note on the right has its own buttons, and one to close it.
	other, _ := a.Store.CreateNote(store.NewNote{Title: "右边"})
	right := NoteTab(other)
	a.OpenSplit(&right)
	tt.Frame()
	tt.Frame()
	if a.nativeDocs()["note:"+other] == nil {
		t.Fatal("the split did not open in the native editor")
	}
	tt.Advance(time.Second)
	tt.Frame()
	snapshot(t, tt, "native-split")
	clickAccess(t, tt, "关闭分屏  ⌥⌘\\")
	if a.Split != nil {
		t.Errorf("the split stayed open: %+v", a.Split)
	}
	tt.Frame()
	clickAccess(t, tt, "更多")
	if err := tt.ChooseMenuItem("移到回收站"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if n, _ := a.Store.GetNote(id); n == nil || n.DeletedAt == nil {
		t.Errorf("not trashed: %+v", n)
	}
}

// TestNativeEditorNewNote: a new note opens with the caret in its title;
// left empty, it is discarded and its tab closes, but not one written in.
func TestNativeEditorNewNote(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	other, _ := a.Store.CreateNote(store.NewNote{Title: "别的"})
	empty, _ := a.Store.CreateNote(store.NewNote{})
	a.Go(SecNotes)
	a.OpenNote(empty, true)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	tt.Type("新")
	tt.Frame()
	if nd := a.nativeDocs()["note:"+empty]; nd == nil || nd.title != "新" {
		t.Fatalf("typing went elsewhere: %+v", nd)
	}
	a.OpenNote(other, true)
	tt.Frame()
	if n, _ := a.Store.GetNote(empty); n == nil || n.Title != "新" {
		t.Fatalf("a note with a title was discarded: %+v", n)
	}

	fresh, _ := a.Store.CreateNote(store.NewNote{})
	a.OpenNote(fresh, true)
	tt.Frame()
	tt.Frame()
	a.OpenNote(other, false)
	tt.Frame()
	if n, _ := a.Store.GetNote(fresh); n != nil {
		t.Errorf("the empty note was kept: %+v", n)
	}
	for _, tab := range a.Tabs {
		if tab.ID == fresh {
			t.Error("the empty note's tab stayed open")
		}
	}
}

// TestNativeEditorSlash: "/" opens the menu of blocks; what follows filters
// it, Enter makes the paragraph the block, Escape closes it.
func TestNativeEditorSlash(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "dark")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "计划"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Type("/")
	tt.Frame()
	if !tt.HasText("一级标题") || !tt.HasText("代码块") {
		t.Fatalf("no menu: %q", tt.Texts())
	}
	snapshot(t, tt, "native-slash")
	tt.Type("h2")
	tt.Frame()
	if tt.HasText("一级标题") || !tt.HasText("二级标题") {
		t.Fatalf("h2 shows %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Type("目标")
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if want := `{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"目标"}]}`; !strings.Contains(n.Content, want) {
		t.Errorf("saved %s", n.Content)
	}

	// Escape closes it, and the "/" stays as typed.
	tt.Key(0, ui.KeyEnter)
	tt.Type("a/b")
	tt.Frame()
	if tt.HasText("正文") && tt.HasText("引用") {
		t.Error("a / inside a word opened the menu")
	}
	tt.Type(" /")
	tt.Frame()
	if !tt.HasText("引用") {
		t.Fatal("no menu after a space")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("引用") {
		t.Error("Escape left the menu open")
	}
	nd := a.nativeDocs()["note:"+id]
	if s := nd.rt.Text().PlainText(); !strings.HasSuffix(s, "a/b /") {
		t.Errorf("text %q", s)
	}
}

// TestNativeEditorPicture: a note with a picture opens in the native
// editor, showing it; typing around it keeps its block as it was.
func TestNativeEditorPicture(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := range 400 {
			img.Set(x, y, color.RGBA{uint8(x / 2), 120, uint8(y), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	att, err := a.Store.SaveAttachment(store.AttachmentInput{Mime: "image/png", Data: buf.Bytes(), Width: 400, Height: 200})
	if err != nil {
		t.Fatal(err)
	}
	block := `{"type":"image","attrs":{"attachment":"` + att + `","src":null,"alt":"渐变","width":400,"height":200,"widthPct":null}}`
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"上面"}]},` + block + `,{"type":"paragraph","content":[{"type":"text","text":"下面"}]}]}`
	id, _ := a.Store.CreateNote(store.NewNote{Title: "带图"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "上面\n下面", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil {
		t.Fatal("a note with a picture stayed with the page")
	}
	if len(nd.images) != 1 || nd.images[0].bmp == nil {
		t.Fatalf("the picture was not read: %+v", nd.images)
	}
	tt.Frame()
	snapshot(t, tt, "native-picture")
	clickAccess(t, tt, "正文")
	nd.rt.SetSelection(nd.rt.Text().Len(), nd.rt.Text().Len())
	tt.Type("了")
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if !strings.Contains(n.Content, block) || !strings.Contains(n.Content, `"text":"下面了"`) {
		t.Errorf("saved %s", n.Content)
	}
}

// cardBlocks are the blocks the native editor shows as cards, and a rule.
var cardBlocks = []string{
	`{"type":"video","attrs":{"media":null,"file":null,"src":null,"embed":"youtube","embedId":"abc","name":"演示","width":0,"height":0,"widthPct":null,"uploadKey":null}}`,
	`{"type":"htmlBlock","attrs":{"code":"<div class=\"x\">&amp; <b>hi</b></div>","editing":false,"collapsed":true}}`,
	`{"type":"sheet","attrs":{"media":null,"file":null,"name":"预算.xlsx","size":2048,"data":{"sheets":[{"name":"Sheet1","rows":[["a",1],["b",2]]}]},"active":0,"uploadKey":null}}`,
	`{"type":"pdf","attrs":{"media":"m-1","file":null,"name":"resume.pdf","size":204800,"mime":"application/pdf","uploadKey":null,"pages":2,"text":"简历","collapsed":false}}`,
	`{"type":"attachment","attrs":{"media":"m-2","file":null,"name":"notes.zip","size":9000,"mime":"application/zip","uploadKey":null}}`,
	`{"type":"horizontalRule"}`,
	`{"type":"linkCard","attrs":{"href":"https://example.com","view":"card","title":"Example","description":"","site":"example.com","image":"","imageAttachment":null,"icon":"","embeddable":true,"height":480}}`,
}

// TestNativeEditorCards: videos, HTML, spreadsheets, PDFs, files, link
// cards and rules show as cards in the native editor and save as they
// were; a card's menu opens its link or hands the document to the page,
// which gives it back once the pane moves on.
func TestNativeEditorCards(t *testing.T) {
	nativeOn(t)
	for _, theme := range []string{"light", "dark"} {
		a := newTestApp(t, theme)
		doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"附件"}]},` + strings.Join(cardBlocks, ",") + `]}`
		id, _ := a.Store.CreateNote(store.NewNote{Title: "卡片"})
		_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "附件", OpenTasks: []string{}})
		other, _ := a.Store.CreateNote(store.NewNote{Title: "别的"})
		a.Go(SecNotes)
		a.OpenNote(id, false)
		tt := newTester(a)
		tt.Frame()
		tt.Frame()
		nd := a.nativeDocs()["note:"+id]
		if nd == nil {
			t.Fatal("a note with cards stayed with the page")
		}
		snapshot(t, tt, "native-cards-"+theme)
		if theme == "dark" {
			continue
		}

		// Typing keeps every block as it was.
		clickAccess(t, tt, "正文")
		nd.rt.SetSelection(2, 2)
		tt.Type("们")
		tt.Frame()
		pause(tt)
		n, _ := a.Store.GetNote(id)
		for _, b := range cardBlocks {
			if !strings.Contains(n.Content, b) {
				t.Errorf("lost %s from %s", b, n.Content)
			}
		}

		// The link card's menu opens its link.
		end := nd.rt.Text().Len()
		nd.rt.SetSelection(end-1, end)
		tt.Frame()
		caret, _ := nd.rt.CaretRect()
		ed, _ := tt.Access("正文")
		tt.RightClickAt(ed.Bounds.X+caret.X-40, ed.Bounds.Y+caret.Y+caret.H/2)
		tt.Frame()
		if m := tt.Menu(); !slices.Contains(m, "打开链接") || !slices.Contains(m, "在网页编辑器中编辑") || !slices.Contains(m, "Copy") {
			t.Fatalf("card menu %q", m)
		}
		if err := tt.ChooseMenuItem("打开链接"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if u := tt.OpenedURLs(); len(u) != 1 || u[0] != "https://example.com" {
			t.Errorf("opened %q", u)
		}

		// Edit in the page, and back once the pane moves on. The page is
		// told nothing while the native editor shows the note.
		if d := a.pageDoc("main"); d.Kind != "" {
			t.Errorf("the page was told %+v", d)
		}
		clickAccess(t, tt, "更多")
		if err := tt.ChooseMenuItem("在网页编辑器中编辑"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if a.nativeDocs()["note:"+id] != nil || !a.pageDocs()["note:"+id] {
			t.Fatal("the document stayed in the native editor")
		}
		if d := a.pageDoc("main"); d.Kind != "note" || d.ID != id {
			t.Errorf("the page was told %+v", d)
		}
		a.OpenNote(other, false)
		tt.Frame()
		a.OpenNote(id, false)
		tt.Frame()
		if a.nativeDocs()["note:"+id] == nil {
			t.Error("the document did not come back to the native editor")
		}
	}
}

func TestCardOf(t *testing.T) {
	want := []card{
		{icon: "film", title: "演示", sub: "YouTube", link: "https://www.youtube.com/watch?v=abc"},
		{icon: "file-code-corner", title: "HTML", sub: "& hi"},
		{icon: "file-spreadsheet", title: "预算.xlsx", sub: "Excel · 2 KB"},
		{icon: "file-text", title: "resume.pdf", sub: "PDF · 2 页 · 200 KB"},
		{icon: "paperclip", title: "notes.zip", sub: "ZIP · 9 KB"},
	}
	for i, w := range want {
		if got := cardOf(json.RawMessage(cardBlocks[i])); got != w {
			t.Errorf("%s:\n got %+v\nwant %+v", cardBlocks[i], got, w)
		}
	}
	if got := cardOf(json.RawMessage(cardBlocks[6])); got != (card{icon: "link", title: "Example", sub: "example.com", link: "https://example.com"}) {
		t.Errorf("link card %+v", got)
	}
}

// TestNativeEditorQuickNote: a thought captured while today shows in the
// native editor keeps what was typed there, and shows.
func TestNativeEditorQuickNote(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	a.Go(SecJournal)
	a.OpenJournal(today(), false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Type("早上跑步")
	tt.Frame()
	if err := a.SubmitQuick("买牛奶"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	j, _ := a.Store.FindJournal(today())
	if j == nil || !strings.Contains(j.Plain, "早上跑步") || !strings.Contains(j.Plain, "买牛奶") {
		t.Fatalf("journal %+v", j)
	}
	nd := a.nativeDocs()["journal:"+today()]
	if s := nd.rt.Text().PlainText(); !strings.Contains(s, "早上跑步") || !strings.Contains(s, "买牛奶") {
		t.Errorf("the editor shows %q", s)
	}
}

// TestNativeEditorOutline: 显示目录 shows a note's headings to the right of
// its text, the one being read marked; a click scrolls to one. A block of
// code is colored by its language.
func TestNativeEditorOutline(t *testing.T) {
	nativeOn(t)
	{
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, theme)
			var blocks []string
			for i, h := range []string{"背景", "方案", "风险", "排期"} {
				level := 1 + i%2
				blocks = append(blocks, `{"type":"heading","attrs":{"level":`+string(rune('0'+level))+`},"content":[{"type":"text","text":"`+h+`"}]}`)
				for range 12 {
					blocks = append(blocks, `{"type":"paragraph","content":[{"type":"text","text":"这一段写`+h+`的细节，足够长，占一行。"}]}`)
				}
				if i == 0 {
					blocks = append(blocks, `{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"func main() {\n\tfmt.Println(\"你好\", 42) // 打招呼\n}"}]}`)
				}
			}
			doc := `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`
			id, _ := a.Store.CreateNote(store.NewNote{Title: "方案评审"})
			_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "x", OpenTasks: []string{}})
			a.Go(SecNotes)
			a.OpenNote(id, false)
			a.Outline = true
			tt := newTester(a)
			tt.Frame()
			tt.Frame()
			for _, s := range []string{"目录", "背景", "方案", "风险", "排期"} {
				if !tt.HasText(s) {
					t.Fatalf("%s: no %q in %q", theme, s, tt.Texts())
				}
			}
			snapshot(t, tt, "native-outline-"+theme)
			if theme != "light" {
				continue
			}
			nd := a.nativeDocs()["note:"+id]
			if cur := outlineCurrent(nd.headings, nd.rt.VisibleParagraphs(), -nd.scroll.Y); cur != 0 {
				t.Errorf("at the top the outline marks %d", cur)
			}
			// The outline's 方案, not the heading's in the text.
			info, ok := tt.AccessByRole(ui.RoleButton, "方案")
			if !ok {
				t.Fatal("no 方案 in the outline")
			}
			tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
			tt.Advance(time.Second)
			tt.Frame()
			tt.Frame()
			if cur := outlineCurrent(nd.headings, nd.rt.VisibleParagraphs(), -nd.scroll.Y); cur != 1 {
				t.Errorf("after a click on 方案 the outline marks %d", cur)
			}
			snapshot(t, tt, "native-outline-scrolled")

			// 显示目录, checked, in the text's context menu hides it.
			ed, _ := tt.Access("正文")
			tt.RightClickAt(ed.Bounds.X+40, 400) // the editor goes on below the window
			tt.Frame()
			if err := tt.ChooseMenuItem("显示目录"); err != nil {
				t.Fatalf("%v: %q", err, tt.Menu())
			}
			tt.Frame()
			if a.Outline {
				t.Error("显示目录 left the outline on")
			}
			if tt.HasText("排期") {
				t.Errorf("the outline shows: %q", tt.Texts())
			}
		}
	}
}

// TestNativeEditorPasteMarkdown: plain text that reads as Markdown pastes as
// its formatting, a picture alone on its line as the page's image block; the
// toast takes it back as the text it was. Other text, and text pasted in
// code, pastes as it is.
func TestNativeEditorPasteMarkdown(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "粘贴"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	nd := a.nativeDocs()["note:"+id]

	md := "## 清单\n- [ ] 买牛奶\n- **面包**\n\n![图](https://127.0.0.1:1/a.png)"
	tt.SetClipboard(md)
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if !tt.HasText("已按 Markdown 粘贴") {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	pause(tt)
	n, _ := a.Store.GetNote(id)
	for _, want := range []string{
		`{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"清单"}]}`,
		`{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"买牛奶"}]}]}`,
		`{"type":"text","marks":[{"type":"bold"}],"text":"面包"}`,
		`{"type":"image","attrs":{"attachment":null,"src":"https://127.0.0.1:1/a.png","alt":"图","width":0,"height":0,"widthPct":null}}`,
	} {
		if !strings.Contains(n.Content, want) {
			t.Errorf("no %s in %s", want, n.Content)
		}
	}
	snapshot(t, tt, "native-paste-markdown")

	// Back as the text it was.
	if err := tt.Click("粘贴为纯文本"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s := nd.rt.Text().PlainText(); s != md {
		t.Errorf("as plain text %q", s)
	}
	pause(tt)
	if n, _ := a.Store.GetNote(id); strings.Contains(n.Content, `"heading"`) {
		t.Errorf("saved %s", n.Content)
	}

	// Not Markdown: as it is.
	nd.rt.SetText(richtext.NewText(""))
	clickAccess(t, tt, "正文")
	tt.SetClipboard("今天 - 明天")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if s := nd.rt.Text().PlainText(); s != "今天 - 明天" || nd.pasted != nil && nd.pasted.version == nd.rt.Version() {
		t.Errorf("plain paste %q", s)
	}

	// In code: as it is.
	nd.rt.SetText(richtext.TextOf(richtext.Paragraph{Style: richtext.ParagraphStyle{CodeBlock: true}}))
	clickAccess(t, tt, "正文")
	nd.rt.SetSelection(0, 0)
	tt.SetClipboard("# 不是标题")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if s, st := nd.rt.Text().PlainText(), nd.rt.Text().ParagraphStyleAt(0); s != "# 不是标题" || !st.CodeBlock {
		t.Errorf("in code %q %+v", s, st)
	}
}

func TestLooksLikeMarkdown(t *testing.T) {
	for s, want := range map[string]bool{
		"# 标题": true, "- 一项": true, "1. 第一": true, "> 引用": true, "```go": true, "| a | b |": true,
		"一行 **粗**": false, "第一行\n有 **粗** 的": true, "第一行\n[链接](https://a.b)": true,
		"普通的一段话": false, "今天 - 明天": false, "#标签 不是标题": false,
	} {
		if got := looksLikeMarkdown(s); got != want {
			t.Errorf("looksLikeMarkdown(%q) = %v", s, got)
		}
	}
}

// tableDoc is a note's JSON of a table, 2 by 2 with a header row, and a line.
func tableDoc() string {
	cell := func(typ, text string) string {
		content := `{"type":"paragraph"}`
		if text != "" {
			content = `{"type":"paragraph","content":[{"type":"text","text":"` + text + `"}]}`
		}
		return `{"type":"` + typ + `","attrs":{"colspan":1,"rowspan":1,"colwidth":null,"align":null},"content":[` + content + `]}`
	}
	return `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"开头"}]},{"type":"table","content":[` +
		`{"type":"tableRow","content":[` + cell("tableHeader", "名称") + `,` + cell("tableHeader", "数量") + `]},` +
		`{"type":"tableRow","content":[` + cell("tableCell", "苹果") + `,` + cell("tableCell", "") + `]}]},` +
		`{"type":"paragraph","content":[{"type":"text","text":"结尾"}]}]}`
}

// TestNativeEditorTable: a table shows in the native editor; a click in a
// cell edits it in place, Tab goes on and adds a row from the last, the
// bar and the context menu add and take away rows and columns, and undo
// takes a change back; the / menu puts a table in.
func TestNativeEditorTable(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "清单"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: tableDoc(), Plain: "开头", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.tables) != 1 {
		t.Fatalf("not in the native editor: %v", nd)
	}
	tt.Image() // drawn: the tables know where they are
	var nt *nativeTable
	for _, v := range nd.tables {
		nt = v
	}
	if !nt.shown || nt.rect.W < 500 {
		t.Fatalf("table at %+v", nt.rect)
	}
	snapshot(t, tt, "native-table")
	cellAt := func(row, col int) (float32, float32) {
		r := nt.cellRect(row, col)
		return r.X + r.W/2, r.Y + r.H/2
	}
	tt.ClickAt(cellAt(1, 1))
	tt.Frame()
	if nd.cell == nil || nd.cell.row != 1 || nd.cell.col != 1 {
		t.Fatalf("no cell editing: %+v", nd.cell)
	}
	tt.Frame()
	tt.Type("3 个")
	tt.Frame()
	tt.Image()
	snapshot(t, tt, "native-table-edit")
	if !tt.HasText("+ 行") {
		t.Errorf("no bar: %q", tt.Texts())
	}
	// Tab from the last cell: a row more, its first cell.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if nd.cell == nil || nd.cell.row != 2 || nd.cell.col != 0 {
		t.Fatalf("after Tab %+v", nd.cell)
	}
	tt.Type("梨")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if nd.cell != nil {
		t.Fatal("Escape left the cell open")
	}
	pause(tt)
	n, _ := a.Store.GetNote(id)
	for _, want := range []string{`{"type":"text","text":"3 个"}`, `{"type":"text","text":"梨"}`, `"text":"结尾"`} {
		if !strings.Contains(n.Content, want) {
			t.Errorf("no %s in %s", want, n.Content)
		}
	}
	if c := strings.Count(n.Content, `"type":"tableRow"`); c != 3 {
		t.Errorf("%d rows: %s", c, n.Content)
	}
	if !strings.Contains(n.Plain, "3 个") {
		t.Errorf("plain %q", n.Plain)
	}

	// The context menu: a column to the right of the first.
	tt.Image()
	for att, v := range nd.tables {
		if attachmentAt(nd.rt.Text(), att) >= 0 {
			nt = v
		}
	}
	tt.RightClickAt(cellAt(0, 0))
	tt.Frame()
	if err := tt.ChooseMenuItem("在右侧插入列"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	pause(tt)
	n, _ = a.Store.GetNote(id)
	if c := strings.Count(n.Content, `"type":"tableHeader"`); c != 3 {
		t.Errorf("%d headers: %s", c, n.Content)
	}
	// Undo takes it back.
	clickAccess(t, tt, "正文")
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	pause(tt)
	n, _ = a.Store.GetNote(id)
	if c := strings.Count(n.Content, `"type":"tableHeader"`); c != 2 {
		t.Errorf("after undo %d headers: %s", c, n.Content)
	}

	// The / menu puts a table in, its first cell edited.
	nd.rt.SetSelection(2, 2)
	tt.Frame()
	nd.rt.Edit(func(e *richtext.Edit) { e.ReplaceString(2, 2, "\n", richtext.Attributes{}); e.Select(3, 3) })
	tt.Frame()
	tt.Type("/biaoge")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if nd.cell == nil || nd.cell.row != 0 || nd.cell.col != 0 {
		t.Fatalf("new table's cell %+v", nd.cell)
	}
	tt.Type("标题")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	pause(tt)
	n, _ = a.Store.GetNote(id)
	if c := strings.Count(n.Content, `{"type":"table"`); c != 2 || !strings.Contains(n.Content, `"text":"标题"`) {
		t.Errorf("after / %s", n.Content)
	}
}

// TestNativeEditorHTML: a click on an HTML block's card opens its code in
// a dialog; 完成 writes it back, 取消 leaves it; the card's menu opens it.
func TestNativeEditorHTML(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "网页"})
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"上面"}]},` +
		`{"type":"htmlBlock","attrs":{"code":"<b>hi</b>","editing":false,"collapsed":false}},{"type":"paragraph"}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "上面", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.spots) != 1 {
		t.Fatalf("no HTML card: %v", nd)
	}
	tt.Image()
	var spot *cardSpot
	for _, s := range nd.spots {
		spot = s
	}
	tt.ClickAt(spot.rect.X+spot.rect.W/2, spot.rect.Y+spot.rect.H/2)
	tt.Frame()
	tt.Frame()
	if nd.html == nil || !tt.HasText("完成") {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("<i>新</i>")
	tt.Frame()
	snapshot(t, tt, "native-html")
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if nd.html != nil {
		t.Fatal("the dialog stayed")
	}
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if want := `{"type":"htmlBlock","attrs":{"code":"<i>新</i>","editing":false,"collapsed":false}}`; !strings.Contains(n.Content, want) {
		t.Errorf("no %s in %s", want, n.Content)
	}

	// The menu opens it too; 取消 leaves the code.
	tt.Image()
	for _, s := range nd.spots {
		spot = s
	}
	tt.RightClickAt(spot.rect.X+spot.rect.W/2, spot.rect.Y+spot.rect.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("编辑 HTML"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if nd.html == nil {
		t.Fatal("no dialog from the menu")
	}
	tt.Type("x")
	tt.Frame()
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pause(tt)
	if n, _ := a.Store.GetNote(id); !strings.Contains(n.Content, `"code":"<i>新</i>"`) {
		t.Errorf("取消 wrote %s", n.Content)
	}
}

func TestHTMLFrame(t *testing.T) {
	f := htmlFrame(`<script>alert("&")</script>`)
	if !strings.Contains(f, `<iframe sandbox="allow-scripts" srcdoc="`) || strings.Contains(f, "allow-same-origin") ||
		!strings.Contains(f, "&lt;script&gt;alert(&#34;&amp;&#34;)") {
		t.Errorf("frame %s", f)
	}
}

// fakeFiles records what the cards' buttons ask of the stored files, and
// stands for the system's panel and the media folder for files going in.
type fakeFiles struct {
	calls []string
	pick  []string
	n     int
}

func (f *fakeFiles) Pick(context.Context) ([]string, error) { return f.pick, nil }
func (f *fakeFiles) Import(_ context.Context, path string) (StoredFile, error) {
	info, err := os.Stat(path)
	if err != nil {
		return StoredFile{}, err
	}
	f.n++
	id := "m" + strconv.Itoa(f.n)
	f.calls = append(f.calls, "import "+filepath.Base(path))
	return StoredFile{ID: id, File: id + filepath.Ext(path), Size: info.Size()}, nil
}

func (f *fakeFiles) QuickLook(_ context.Context, file, name string) error {
	f.calls = append(f.calls, "look "+file+" "+name)
	return nil
}
func (f *fakeFiles) OpenCopy(_ context.Context, file, name string) error {
	f.calls = append(f.calls, "open "+file+" "+name)
	return errors.New("文件不在这台设备上")
}
func (f *fakeFiles) SaveAs(_ context.Context, file, name string) (string, error) {
	f.calls = append(f.calls, "save "+file+" "+name)
	return "/tmp/x", nil
}

// TestNativeEditorCardButtons: a file's card has Quick Look, open and save
// as at its right, which ask the stored files and tell what went wrong; a
// file not saved yet has them off; a link card opens its link.
func TestNativeEditorCardButtons(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	files := &fakeFiles{}
	a.Svc.Get = func(name string) any {
		if name == "files" {
			return files
		}
		return nil
	}
	id, _ := a.Store.CreateNote(store.NewNote{Title: "附件"})
	doc := `{"type":"doc","content":[` +
		`{"type":"attachment","attrs":{"media":"m1","file":"m1.pdf","name":"报告.docx","size":2048,"mime":"","uploadKey":null}},` +
		`{"type":"attachment","attrs":{"media":null,"file":null,"name":"上传中.zip","size":10,"mime":"","uploadKey":"k"}},` +
		`{"type":"linkCard","attrs":{"href":"https://example.com/a","view":"card","title":"例子","description":"","site":"example.com","image":""}},` +
		`{"type":"paragraph"}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.spots) != 3 {
		t.Fatalf("cards: %v", nd)
	}
	tt.Image()
	spotOf := func(name string) *cardSpot {
		for att, s := range nd.spots {
			if att.Name == name {
				return s
			}
		}
		t.Fatalf("no card %q", name)
		return nil
	}
	click := func(s *cardSpot, i int) {
		r := s.buttonRect(i)
		tt.Move(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Frame()
	}
	file := spotOf("报告.docx")
	if len(file.buttons) != 3 || file.buttons[0].tip != "快速查看" || file.buttons[0].off {
		t.Fatalf("buttons %+v", file.buttons)
	}
	r := file.buttonRect(0)
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Image()
	snapshot(t, tt, "native-card-buttons")
	if file.hover != 0 {
		t.Errorf("hover %d", file.hover)
	}
	click(file, 0)
	click(file, 1)
	tt.Frame()
	if !tt.HasText("文件不在这台设备上") {
		t.Errorf("no toast: %q", tt.Texts())
	}
	click(file, 2)
	if got := strings.Join(files.calls, "|"); got != "look m1.pdf 报告.docx|open m1.pdf 报告.docx|save m1.pdf 报告.docx" {
		t.Errorf("calls %s", got)
	}
	pending := spotOf("上传中.zip")
	click(pending, 0)
	if !pending.buttons[0].off || len(files.calls) != 3 {
		t.Errorf("a file not saved yet: %v", files.calls)
	}
	link := spotOf("例子")
	click(link, 0)
	if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != "https://example.com/a" {
		t.Errorf("opened %q", urls)
	}
}

// TestNativeEditorScroll: the title and the text scroll as one page, in
// the pane's scroll container, which the wheel moves over the text; a
// table scrolled partly out is cut at the pane's top, not drawn over the
// tabs, and a click in it still finds its cell; typing at the bottom of
// the pane keeps the caret in view.
func TestNativeEditorScroll(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	var blocks []string
	para := func(s string) string { return `{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}` }
	for i := range 20 {
		blocks = append(blocks, para(fmt.Sprintf("第 %d 段，写一点内容。", i)))
	}
	table := strings.TrimSuffix(strings.TrimPrefix(tableDoc(), `{"type":"doc","content":[`), `]}`)
	blocks = append(blocks, table)
	for i := 20; i < 60; i++ {
		blocks = append(blocks, para(fmt.Sprintf("第 %d 段，写一点内容。", i)))
	}
	id, _ := a.Store.CreateNote(store.NewNote{Title: "长文"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`, Plain: "x", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd.scroll.MaxY < 500 {
		t.Fatalf("the page doesn't scroll: %+v", nd.scroll)
	}
	// The wheel over the text scrolls the page, title and all.
	tt.Wheel(800, 400, 0, 900)
	tt.Advance(time.Second)
	tt.Frame()
	if nd.scroll.Y < 300 {
		t.Fatalf("the wheel over the text scrolled the page to %v", nd.scroll.Y)
	}
	// The table half out at the top: nothing of it over the tabs.
	var nt *nativeTable
	for _, v := range nd.tables {
		nt = v
	}
	was := tt.Image()
	if !nt.shown {
		t.Fatal("the table isn't drawn")
	}
	nd.scroll.Y += nt.rect.Y + nt.rect.H/2 - 52 // 52: the pane's top, under the tabs
	tt.Frame()
	img := tt.Image()
	snapshot(t, tt, "native-scroll-table")
	s := float32(img.Bounds().Dx()) / 1280
	for y := float32(4); y < 50; y += 4 {
		for x := nt.rect.X; x < nt.rect.X+nt.rect.W; x += 4 {
			px, py := int(x*s), int(y*s)
			if img.RGBAAt(px, py) != was.RGBAAt(px, py) {
				t.Fatalf("the table draws over the tabs at %v,%v", x, y)
			}
		}
	}
	// A click in its second row edits that cell.
	r := nt.cellRect(1, 0)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	if nd.cell == nil || nd.cell.row != 1 || nd.cell.col != 0 {
		t.Fatalf("a click in the cell edits %+v", nd.cell)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// The caret at the end, the page at the top: typing scrolls to it.
	nd.scroll.Y = 0
	n := nd.rt.Text().Len()
	nd.rt.SetSelection(n, n)
	nd.focusText = true
	tt.Frame()
	tt.Frame()
	tt.Type("末尾")
	tt.Frame()
	tt.Frame()
	caret, ok := tt.TextCaret()
	if !ok || caret.Y < 52 || caret.Y+caret.H > 820 {
		t.Fatalf("typed at the end, the caret is at %+v (%v), the page at %v", caret, ok, nd.scroll.Y)
	}
}

// TestNativeSlashClick: an item of the / menu takes a click, in the text
// and under its last line, where the menu reaches past the editor; and the
// text goes on taking the keys.
func TestNativeSlashClick(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "菜单"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	nd := a.nativeDocs()["note:"+id]
	pick := func(what, item string, low bool) richtext.ParagraphStyle {
		t.Helper()
		tt.Type("/")
		tt.Frame()
		tt.Frame()
		row, ed := mustAccess(t, tt, item), mustAccess(t, tt, "正文")
		if under := row.Y >= ed.Y+ed.H; under != low {
			t.Fatalf("%s: %s at %+v, the text at %+v", what, item, row, ed)
		}
		tt.Image()
		snapshot(t, tt, "native-slash-"+what)
		tt.Move(row.X+row.W/2, row.Y+row.H/2)
		tt.Frame()
		tt.ClickAt(row.X+row.W/2, row.Y+row.H/2)
		tt.Frame()
		tt.Frame()
		if _, ok := tt.Access(item); ok {
			t.Fatalf("%s: the menu stays after a click on %s", what, item)
		}
		_, caret := nd.rt.Selection()
		return nd.rt.Text().ParagraphStyleAt(caret)
	}
	if st := pick("first", "一级标题", false); st.Heading != 1 {
		t.Fatalf("in the text: %+v", st)
	}
	tt.Type("第一行")
	for range 3 {
		tt.Key(0, ui.KeyEnter)
		tt.Type("行")
	}
	tt.Key(0, ui.KeyEnter)
	if st := pick("low", "引用", true); !st.Quote || st.Heading != 0 {
		t.Fatalf("under the text: %+v", st)
	}
	tt.Type("引文")
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if !strings.Contains(n.Content, `{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"第一行"}]}`) ||
		!strings.Contains(n.Content, `{"type":"blockquote","content":[{"type":"paragraph","content":[{"type":"text","text":"引文"}]}]}`) ||
		strings.Contains(n.Content, "/") {
		t.Errorf("saved %s", n.Content)
	}
}

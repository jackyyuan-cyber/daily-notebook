package gui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// TestNativeFiles: files dropped on a note, pasted or picked with the /
// menu go in at the caret. A Markdown file asks first whether to become the
// note's text or stay a file; as a file, and any other file, it is copied
// into the media folder, recorded, and shows as a card; Escape puts nothing
// in. The files the page reads into blocks of their own are left to it.
func TestNativeFiles(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	md := write("说明.md", "# 标题\n\n- 一\n- 二\n")
	docx := write("报告.docx", "word")
	sheet := write("账.xlsx", "x")
	files := &fakeFiles{pick: []string{md}}
	a.Svc.Get = func(name string) any {
		if name == "files" {
			return files
		}
		return nil
	}
	id, _ := a.Store.CreateNote(store.NewNote{Title: "放文件"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	nd := a.nativeDocs()["note:"+id]
	tt.Type("开头")
	content := func() string {
		t.Helper()
		tt.Frame()
		tt.Frame()
		pause(tt)
		n, _ := a.Store.GetNote(id)
		return n.Content
	}
	drop := func(paths ...string) {
		t.Helper()
		tt.Image()
		info, _ := tt.Access("正文")
		if !tt.DropFiles(info.Bounds.X+40, info.Bounds.Y+10, paths...) {
			t.Fatal("the page took no files")
		}
		tt.Frame()
		tt.Frame()
	}
	asked := func(want bool, what string) {
		t.Helper()
		if _, ok := tt.Access("作为附件"); ok != want || (nd.ask != nil) != want {
			t.Fatalf("%s: the question shows %v, held %v; texts %q", what, ok, nd.ask != nil, tt.Texts())
		}
	}

	// Dropped with another file: the question, and nothing in the note yet.
	drop(md, docx)
	asked(true, "a drop")
	if !tt.HasText("作为正文") || len(files.calls) != 0 {
		t.Fatalf("before an answer: texts %q, calls %q", tt.Texts(), files.calls)
	}
	tt.Image()
	snapshot(t, tt, "native-files-ask")
	// As files: both are stored and show as cards, in their order.
	clickAccess(t, tt, "作为附件")
	got := content()
	asked(false, "answered")
	first := `{"type":"attachment","attrs":{"media":"m1","file":"m1.md","name":"说明.md","size":22,"mime":"text/markdown",`
	second := `{"type":"attachment","attrs":{"media":"m2","file":"m2.docx","name":"报告.docx","size":4,`
	if i, j := strings.Index(got, first), strings.Index(got, second); i < 0 || j < i || !strings.Contains(got, `"uploadKey":null}}`) {
		t.Fatalf("as files: %s", got)
	}
	if strings.Join(files.calls, ",") != "import 说明.md,import 报告.docx" || len(nd.spots) != 2 {
		t.Errorf("calls %q, cards %d", files.calls, len(nd.spots))
	}
	if strings.Contains(got, "标题") {
		t.Errorf("the file's text went in too: %s", got)
	}
	tt.Image()
	snapshot(t, tt, "native-files-cards")

	// As text, the first answer, which Enter gives: a heading and a list.
	drop(md)
	asked(true, "a second drop")
	tt.Key(0, ui.KeyEnter)
	got = content()
	asked(false, "Enter")
	if !strings.Contains(got, `{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"标题"}]}`) ||
		!strings.Contains(got, `"bulletList"`) || strings.Count(got, `"type":"attachment"`) != 2 {
		t.Fatalf("as text: %s", got)
	}

	// Escape puts nothing in, nor does a click elsewhere.
	drop(md)
	asked(true, "a third drop")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	asked(false, "Escape")
	drop(md)
	asked(true, "a fourth drop")
	tt.ClickAt(40, 500)
	tt.Frame()
	tt.Frame()
	asked(false, "a click elsewhere")
	if after := content(); after != got || len(files.calls) != 2 {
		t.Errorf("the note changed: %s, calls %q", after, files.calls)
	}
	tt.ClickAt(900, 760) // under the text: the caret is at its end again
	tt.Frame()

	// Copied in Finder and pasted: asked too; ↓ picks 作为附件.
	u := url.URL{Scheme: "file", Path: md}
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.FileList, []byte(u.String())))))
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	asked(true, "a paste")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if got = content(); strings.Count(got, `"type":"attachment"`) != 3 {
		t.Fatalf("pasted as a file: %s", got)
	}

	// Picked with the / menu's 文件.
	tt.Type("/wenjian")
	tt.Frame()
	if !tt.HasText("文件") {
		t.Fatalf("no 文件 in the menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	asked(true, "the / menu")
	// The question reaches under the text of a short note, and is
	// answered there too.
	tt.Image()
	snapshot(t, tt, "native-files-ask-low")
	if row, ed := mustAccess(t, tt, "作为附件"), mustAccess(t, tt, "正文"); row.Y < ed.Y+ed.H {
		t.Fatalf("the question at %+v is over the text at %+v", row, ed)
	}
	clickAccess(t, tt, "作为附件")
	if got = content(); strings.Count(got, `"type":"attachment"`) != 4 || strings.Contains(got, "wenjian") {
		t.Fatalf("picked as a file: %s", got)
	}

	// A spreadsheet is the page's: a word about it, and the rest goes in.
	drop(sheet, docx)
	asked(false, "no Markdown")
	if !tt.HasText("这种文件暂时要在网页编辑器中插入") {
		t.Errorf("no word about the page's file: %q", tt.Texts())
	}
	if got = content(); strings.Count(got, `"type":"attachment"`) != 5 || strings.Contains(got, "账.xlsx") {
		t.Fatalf("a spreadsheet and a file: %s", got)
	}
}

// TestKindOfFile: how a file goes in, by its name; a large Markdown file is
// a file, and a folder is the page's.
func TestKindOfFile(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "大.md")
	if err := os.WriteFile(big, make([]byte, mdTextLimit+1), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]fileKind{
		"a.PNG": filePicture, "a.md": fileMarkdown, "a.Markdown": fileMarkdown, big: fileOther,
		"a.docx": fileOther, "a.zip": fileOther, "noext": fileOther,
		"a.mp4": filePage, "a.xlsx": filePage, "a.pdf": filePage, "a.html": filePage, "a.txt": filePage, dir: filePage,
	} {
		if got := kindOfFile(path); got != want {
			t.Errorf("%s: %d, want %d", path, got, want)
		}
	}
}

// mustAccess is the box of the element named name.
func mustAccess(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	info, ok := tt.Access(name)
	if !ok {
		t.Fatalf("nothing is named %q", name)
	}
	return info.Bounds
}

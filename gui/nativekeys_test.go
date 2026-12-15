package gui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// typeEach types s a character at a time, as a keyboard does: the Markdown
// shortcuts go by the character typed.
func typeEach(tt *ui.Tester, s string) {
	for _, r := range s {
		tt.Type(string(r))
		tt.Frame()
	}
}

// openNative opens a new note in the native editor, the caret in its text.
func openNative(t *testing.T) (*App, *ui.Tester, *nativeDoc) {
	t.Helper()
	nativeOn(t)
	a := newTestApp(t, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "输入"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Frame()
	return a, tt, a.nativeDocs()["note:"+id]
}

// TestNativeTypingStaysPlain: **bold** typed at the end of the text is bold
// and what follows it is not, in the list, the quote and the paragraph that
// "- ", "> " and leaving a list make after it.
func TestNativeTypingStaysPlain(t *testing.T) {
	_, tt, nd := openNative(t)
	typeEach(tt, "有 **粗** 和 *斜* 和 ~~删~~。")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "- 列表")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // an empty item: out of the list
	tt.Frame()
	typeEach(tt, "正文")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "> 引用")
	tt.Frame()
	for _, p := range nd.rt.Text().Paragraphs() {
		for _, r := range p.Runs {
			at := r.Attributes
			want := map[string][3]bool{"粗": {true, false, false}, "斜": {false, true, false}, "删": {false, false, true}}[r.Text]
			if got := [3]bool{at.Bold(), at.Italic, at.Strikethrough}; got != want {
				t.Errorf("%q is bold, italic, struck %v, want %v", r.Text, got, want)
			}
		}
	}
}

// plainOf is the text of the document.
func plainOf(nd *nativeDoc) string { return nd.rt.Text().PlainText() }

// TestNativeCodeKeys: a line of code keeps the indentation of the one it
// leaves, a level more after an opening bracket; Tab types a level, and
// with ⇧Tab indents the lines selected; the keyboard stays in the text.
func TestNativeCodeKeys(t *testing.T) {
	_, tt, nd := openNative(t)
	typeEach(tt, "```")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "func main() {")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "x := 1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "y := 2")
	if got, want := plainOf(nd), "func main() {\n  x := 1\n  y := 2"; got != want {
		t.Fatalf("code typed is %q, want %q", got, want)
	}
	for i, p := range nd.rt.Text().Paragraphs() {
		if !p.Style.CodeBlock {
			t.Errorf("line %d left the block", i)
		}
	}
	// ⇧Tab takes the level away, and the next key still types here.
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	typeEach(tt, "!")
	if got, want := plainOf(nd), "func main() {\n  x := 1\ny := 2!"; got != want {
		t.Fatalf("after ⇧Tab the text is %q, want %q", got, want)
	}
	// Tab at the caret types a level; with lines selected it indents them.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got, want := plainOf(nd), "func main() {\n  x := 1\ny := 2!  "; got != want {
		t.Fatalf("after Tab the text is %q, want %q", got, want)
	}
	n := nd.rt.Text().Len()
	nd.rt.SetSelection(2, n)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got, want := plainOf(nd), "  func main() {\n    x := 1\n  y := 2!  "; got != want {
		t.Fatalf("lines indented are %q, want %q", got, want)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	if got, want := plainOf(nd), "func main() {\nx := 1\ny := 2!  "; got != want {
		t.Fatalf("lines outdented are %q, want %q", got, want)
	}
	// It is saved as any typing is.
	if !nd.dirty {
		t.Error("the indentation isn't to be saved")
	}
	// ⇧Tab in a paragraph leaves the keyboard where it is, too.
	nd.rt.SetSelection(n, n)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // an empty line leaves the block
	tt.Frame()
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	typeEach(tt, "正文")
	paras := 0
	for _, p := range nd.rt.Text().Paragraphs() {
		paras++
		if paras == 4 && (p.Style.CodeBlock || len(p.Runs) != 1 || p.Runs[0].Text != "正文") {
			t.Errorf("the paragraph after the code is %+v", p)
		}
	}
	if paras != 4 {
		t.Errorf("%d paragraphs: %q", paras, plainOf(nd))
	}
}

// TestNativeTaskKey: ⌘↩ ticks the task the caret is in, and unticks it.
func TestNativeTaskKey(t *testing.T) {
	_, tt, nd := openNative(t)
	typeEach(tt, "[ ] 买牛奶")
	checked := func() bool { return nd.rt.Text().ParagraphStyleAt(0).Checked }
	if st := nd.rt.Text().ParagraphStyleAt(0); st.List != richtext.Tasks || st.Checked {
		t.Fatalf("typed a task, got %+v", st)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if !checked() {
		t.Fatal("⌘↩ didn't tick the task")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if checked() {
		t.Fatal("⌘↩ didn't untick the task")
	}
	if got := plainOf(nd); got != "买牛奶" {
		t.Errorf("the task's text is %q", got)
	}
}

// TestNativeTitleKeys: ↑ on the first line of the text and ⌫ at its start
// go to the title, ↓ in the title comes back.
func TestNativeTitleKeys(t *testing.T) {
	_, tt, nd := openNative(t)
	typeEach(tt, "第一行")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "第二行")
	tt.Key(0, ui.KeyUp) // to the first line
	tt.Frame()
	if nd.title != "输入" || !tt.Focused("正文") {
		t.Fatalf("↑ from the second line left the text: focused %v", tt.Focused("正文"))
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("标题") {
		t.Fatal("↑ on the first line didn't go to the title")
	}
	typeEach(tt, "法")
	if nd.title != "输入法" {
		t.Errorf("typed in the title: %q", nd.title)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("正文") {
		t.Fatal("↓ in the title didn't go to the text")
	}
	typeEach(tt, "在")
	if got := plainOf(nd); got != "在第一行\n第二行" {
		t.Errorf("typed after ↓: %q", got)
	}
	// ⌫ at the start: nothing to delete, the title takes the keyboard.
	nd.rt.SetSelection(0, 0)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("标题") || plainOf(nd) != "在第一行\n第二行" {
		t.Fatalf("⌫ at the start: title focused %v, text %q", tt.Focused("标题"), plainOf(nd))
	}
	// A ⌫ of a run that deleted its way to the start stays in the text: held
	// down, it would go on to delete the title.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Frame()
	nd.rt.SetSelection(1, 1)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Frame()
	if !tt.Focused("正文") || plainOf(nd) != "第一行\n第二行" || nd.title != "输入法" {
		t.Fatalf("⌫ twice: text focused %v, text %q, title %q", tt.Focused("正文"), plainOf(nd), nd.title)
	}
}

// TestNativePageKeys: Page Down and Page Up turn a screen of the page and
// leave the caret; they went to the ends of the text.
func TestNativePageKeys(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	var blocks []string
	for i := range 120 {
		blocks = append(blocks, `{"type":"paragraph","content":[{"type":"text","text":"`+fmt.Sprintf("第 %d 段，写一点内容。", i)+`"}]}`)
	}
	id, _ := a.Store.CreateNote(store.NewNote{Title: "长文"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`, Plain: "x", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	nd.rt.SetSelection(3, 3)
	nd.scroll.Y = 0
	tt.Frame()
	tt.Key(0, ui.KeyPageDown)
	tt.Frame()
	tt.Frame()
	if _, caret := nd.rt.Selection(); caret != 3 {
		t.Errorf("Page Down moved the caret to %d", caret)
	}
	if nd.scroll.Y < nd.viewH/2 || nd.scroll.Y > nd.viewH {
		t.Fatalf("Page Down scrolled to %v of a pane %v tall", nd.scroll.Y, nd.viewH)
	}
	tt.Key(0, ui.KeyPageDown)
	tt.Frame()
	tt.Frame()
	if nd.scroll.Y < nd.viewH*1.5 {
		t.Errorf("the second Page Down scrolled to %v", nd.scroll.Y)
	}
	tt.Key(0, ui.KeyPageUp)
	tt.Key(0, ui.KeyPageUp)
	tt.Frame()
	tt.Frame()
	if nd.scroll.Y != 0 {
		t.Errorf("Page Up twice left the page at %v", nd.scroll.Y)
	}
}

// TestNativeChineseMarks: the marks of blocks as a Chinese input method
// types them make the blocks, and undo brings back what was typed.
func TestNativeChineseMarks(t *testing.T) {
	_, tt, nd := openNative(t)
	style := func(i int) richtext.ParagraphStyle {
		n := 0
		for _, p := range nd.rt.Text().Paragraphs() {
			if n == i {
				return p.Style
			}
			n++
		}
		return richtext.ParagraphStyle{}
	}
	typeEach(tt, "》 引用")
	if st := style(0); !st.Quote || plainOf(nd) != "引用" {
		t.Fatalf("》 made %+v of %q", st, plainOf(nd))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter) // out of the quote
	tt.Frame()
	typeEach(tt, "1、 第一")
	if st := style(1); st.List != richtext.Numbers || st.Quote {
		t.Fatalf("1、 made %+v of %q", st, plainOf(nd))
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "【】 待办")
	if st := style(2); st.List != richtext.Tasks || plainOf(nd) != "引用\n第一\n待办" {
		t.Fatalf("【】 made %+v of %q", st, plainOf(nd))
	}
	if !nd.dirty {
		t.Error("the block isn't to be saved")
	}
	// In the middle of a line they are what they are.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "见《书》 一")
	if st := style(3); st.Quote || !strings.HasSuffix(plainOf(nd), "见《书》 一") {
		t.Fatalf("》 in a line made %+v of %q", st, plainOf(nd))
	}
	// Undo: the mark and its space are back, and stay.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "》 ")
	if st := style(4); !st.Quote {
		t.Fatalf("》 made %+v", st)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	tt.Frame()
	if st := style(4); st.Quote || !strings.HasSuffix(plainOf(nd), "\n》 ") {
		t.Fatalf("undo left %+v of %q", st, plainOf(nd))
	}
}

// TestNativeDragScroll: a selection dragged to the bottom of the pane
// scrolls the page, and a click there doesn't.
func TestNativeDragScroll(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	var blocks []string
	for i := range 120 {
		blocks = append(blocks, `{"type":"paragraph","content":[{"type":"text","text":"`+fmt.Sprintf("第 %d 段，写一点内容。", i)+`"}]}`)
	}
	id, _ := a.Store.CreateNote(store.NewNote{Title: "长文"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: `{"type":"doc","content":[` + strings.Join(blocks, ",") + `]}`, Plain: "x", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	// A click at the bottom edge: the page stays.
	tt.ClickAt(800, 812)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if nd.scroll.Y != 0 {
		t.Fatalf("a click at the bottom scrolled the page to %v", nd.scroll.Y)
	}
	// A press in the text, dragged to the bottom edge and held there.
	tt.Press(800, 400)
	tt.Frame()
	tt.Move(800, 600)
	tt.Frame()
	tt.Move(800, 815)
	tt.Frame()
	for range 20 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	if nd.scroll.Y < 100 {
		t.Fatalf("dragging at the bottom scrolled the page to %v", nd.scroll.Y)
	}
	at := nd.scroll.Y
	anchor, caret := nd.rt.Selection()
	if caret <= anchor {
		t.Errorf("the selection dragged is %d to %d", anchor, caret)
	}
	tt.Release(800, 815)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if nd.scroll.Y != at {
		t.Errorf("the page went on scrolling after the release: %v, then %v", at, nd.scroll.Y)
	}
}

// TestNativeComposing: an input method's composition, and the keys pressed
// while it composes, are its own: Enter chooses a candidate and breaks no
// line of code, ↑ picks one and goes to no title; and what it commits after
// a mark typed at the end of the text is plain.
func TestNativeComposing(t *testing.T) {
	_, tt, nd := openNative(t)
	typeEach(tt, "**粗**")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "- ")
	tt.Compose("lie", 3)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.Focused("正文") || plainOf(nd) != "粗\n" {
		t.Fatalf("keys while composing: text focused %v, text %q", tt.Focused("正文"), plainOf(nd))
	}
	tt.Type("列")
	tt.Frame()
	for _, p := range nd.rt.Text().Paragraphs() {
		for _, r := range p.Runs {
			if r.Text == "列" && (r.Attributes.Bold() || p.Style.List != richtext.Bullets) {
				t.Errorf("committed %+v in %+v", r.Attributes, p.Style)
			}
		}
	}
	if got := plainOf(nd); got != "粗\n列" {
		t.Errorf("the text is %q", got)
	}
	// In code: Enter while composing commits to the input method, and the
	// next one breaks the line with its indentation.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "```")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "  // ")
	tt.Compose("zhu", 3)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("注")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	typeEach(tt, "x")
	if got := plainOf(nd); got != "粗\n列\n  // 注\n  x" {
		t.Errorf("the code is %q", got)
	}
}

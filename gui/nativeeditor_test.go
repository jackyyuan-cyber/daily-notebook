package gui

import (
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

func nativeOn(t *testing.T) {
	t.Helper()
	was := NativeEditor
	NativeEditor = true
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
	for _, layout := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, layout, theme)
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
				t.Fatalf("%s/%s: the note did not open in the native editor", layout, theme)
			}
			snapshot(t, tt, "native-"+string(layout)+"-"+theme)
			if layout != LayoutConsole || theme != "light" {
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
	a := newTestApp(t, LayoutConsole, "light")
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
	a := newTestApp(t, LayoutConsole, "dark")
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

// TestNativeEditorLeavesBlocks: a note with a picture stays with the page.
func TestNativeEditorLeavesBlocks(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, LayoutConsole, "light")
	id, _ := a.Store.CreateNote(store.NewNote{Title: "带图"})
	doc := `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"x","src":null,"alt":"","width":10,"height":10,"widthPct":null}}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	if a.nativeDocs()["note:"+id] != nil {
		t.Error("a note with a picture opened in the native editor")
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

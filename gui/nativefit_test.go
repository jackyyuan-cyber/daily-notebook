package gui

import (
	"strings"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// narrowTester runs the app's view in a window whose text column is
// narrower than the page's 624: as with the assistant open beside the note,
// or the window made small.
func narrowTester(a *App) *ui.Tester {
	return ui.NewTesterWith(a.View, 900, 820, ui.TesterOptions{})
}

// near reports a within a point of b.
func near(a, b float32) bool { return a-b < 1 && b-a < 1 }

// TestNativeEditorCardsNarrow: in a column narrower than the page's, a card
// is as wide as the column and as tall as ever, not shrunk as a picture is.
func TestNativeEditorCardsNarrow(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"附件"}]},` + strings.Join(cardBlocks, ",") + `]}`
	id, _ := a.Store.CreateNote(store.NewNote{Title: "卡片"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "附件", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := narrowTester(a)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	tt.Image()
	snapshot(t, tt, "native-cards-narrow")
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.spots) == 0 {
		t.Fatalf("no cards: %+v", nd)
	}
	if nd.colW >= nativeTextW(false) {
		t.Fatalf("the column is not narrow: %v", nd.colW)
	}
	for _, s := range nd.spots {
		if !s.shown {
			t.Fatal("a card was not drawn")
		}
		if !near(s.rect.H, nativeCardH) || !near(s.rect.W, nd.colW) {
			t.Errorf("card at %+v in a column of %v", s.rect, nd.colW)
		}
	}

	// The window made wide again: the cards go as wide as the column.
	tt.SetSize(1280, 820)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	tt.Image()
	for _, s := range nd.spots {
		if !near(s.rect.H, nativeCardH) || !near(s.rect.W, nd.colW) {
			t.Errorf("after widening, card at %+v in a column of %v", s.rect, nd.colW)
		}
	}
}

// TestNativeEditorTableNarrow: in a narrow column a table is laid out for
// the column, as tall as its rows then are, and the / menu's new table is
// there to type in.
func TestNativeEditorTableNarrow(t *testing.T) {
	nativeOn(t)
	for _, narrow := range []bool{true, false} {
		a := newTestApp(t, "light")
		long := strings.ReplaceAll(tableDoc(), "苹果", "ALIYUN_SMS_TEMPLATE_CODE 很长的一格，窄栏里要折成好几行才放得下")
		id, _ := a.Store.CreateNote(store.NewNote{Title: "清单"})
		_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: long, Plain: "开头", OpenTasks: []string{}})
		a.Go(SecNotes)
		a.OpenNote(id, false)
		tt := newTester(a)
		if narrow {
			tt = narrowTester(a)
		}
		tt.Frame()
		tt.Frame()
		tt.Frame()
		tt.Image()
		nd := a.nativeDocs()["note:"+id]
		if nd == nil || len(nd.tables) != 1 {
			t.Fatalf("not in the native editor: %v", nd)
		}
		if narrow {
			snapshot(t, tt, "native-table-narrow")
		}
		for _, nt := range nd.tables {
			if !nt.shown || !near(nt.rect.W, nd.colW) || !near(nt.rect.H, nt.height()) || !near(nt.width, nd.colW) {
				t.Errorf("narrow %v: table at %+v, laid out %v by %v, in a column of %v", narrow, nt.rect, nt.width, nt.height(), nd.colW)
			}
		}

		// The / menu's table, on a line of its own after the first.
		clickAccess(t, tt, "正文")
		nd.rt.Edit(func(e *richtext.Edit) { e.ReplaceString(2, 2, "\n", richtext.Attributes{}); e.Select(3, 3) })
		tt.Frame()
		tt.Type("/biaoge")
		tt.Frame()
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		tt.Frame()
		tt.Frame()
		tt.Image()
		if narrow {
			snapshot(t, tt, "native-table-new-narrow")
		}
		if nd.cell == nil {
			t.Fatalf("narrow %v: no cell of the new table is edited", narrow)
		}
		nt := nd.tables[nd.cell.att]
		if nt == nil || !nt.shown || !near(nt.rect.W, nd.colW) || !near(nt.rect.H, nt.height()) || len(nt.cols) != 3 || nt.cols[0] < 48 {
			t.Fatalf("narrow %v: new table %+v", narrow, nt)
		}
		if ed, ok := tt.Access("单元格"); !ok || !near(ed.Bounds.W, nt.cols[0]-2*cellPadX) && ed.Bounds.W < 48 {
			t.Errorf("narrow %v: the cell's editor at %+v, columns %v", narrow, ed.Bounds, nt.cols)
		}
	}
}

// TestNativeEditorBlocksInQuote: a card and a table in a line with less
// room than the column, as in a quote, are sized to the line's room, as
// tall as ever, and the frames settle.
func TestNativeEditorBlocksInQuote(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	doc := strings.Replace(tableDoc(), `{"type":"paragraph","content":[{"type":"text","text":"结尾"}]}`, cardBlocks[4], 1)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "引用"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "开头", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := narrowTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.tables) != 1 || len(nd.spots) != 1 {
		t.Fatalf("not in the native editor: %+v", nd)
	}
	nd.rt.SetSelection(0, nd.rt.Text().Len())
	nd.rt.FormatParagraphs(func(p *richtext.ParagraphStyle) { p.Quote = true })
	for range 6 {
		tt.Frame()
		tt.Image()
	}
	snapshot(t, tt, "native-blocks-quote")
	for _, nt := range nd.tables {
		if !nt.shown || nt.rect.W >= nd.colW || nt.rect.W < 200 || !near(nt.rect.H, nt.height()) || !near(nt.rect.W, nt.width) {
			t.Errorf("table at %+v, laid out %v by %v, in a column of %v", nt.rect, nt.width, nt.height(), nd.colW)
		}
	}
	for _, s := range nd.spots {
		if s.rect.W >= nd.colW || s.rect.W < 200 || !near(s.rect.H, nativeCardH) {
			t.Errorf("card at %+v in a column of %v", s.rect, nd.colW)
		}
	}
	gen := nd.spansGen
	for range 3 {
		tt.Frame()
		tt.Image()
	}
	if nd.spansGen != gen {
		t.Errorf("the text is laid out again every frame: %d to %d", gen, nd.spansGen)
	}
}

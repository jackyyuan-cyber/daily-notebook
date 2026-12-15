package gui

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"daily-notebook/internal/richdoc"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// TestTableCols: columns given a width keep it, the others share the rest,
// a table of only such columns is as wide as they are, and one wider than
// the text shrinks to it; a cell's align aligns its lines.
func TestTableCols(t *testing.T) {
	cell := func(w, align string) string {
		return `{"type":"tableCell","attrs":{"colspan":1,"rowspan":1,"colwidth":` + w + `,"align":` + align + `},"content":[{"type":"paragraph"}]}`
	}
	table := func(cells ...string) *richdoc.Table {
		raw := `{"type":"table","content":[{"type":"tableRow","content":[`
		for i, c := range cells {
			if i > 0 {
				raw += ","
			}
			raw += c
		}
		tb, ok := richdoc.ParseTable(json.RawMessage(raw + `]}]}`))
		if !ok {
			t.Fatalf("not opened: %s", raw)
		}
		return tb
	}
	for _, tc := range []struct {
		tb   *richdoc.Table
		want []float32
	}{
		{table(cell("null", "null"), cell("null", "null")), []float32{300, 300}},
		{table(cell("[100]", "null"), cell("null", "null")), []float32{100, 500}},
		{table(cell("[100]", "null"), cell("[200]", "null")), []float32{100, 200}},
		{table(cell("[400]", "null"), cell("[800]", "null")), []float32{200, 400}},
	} {
		got := tableCols(tc.tb, 600)
		for i := range got {
			if d := got[i] - tc.want[i]; d > 0.01 || d < -0.01 {
				t.Errorf("%s: cols %v, want %v", tc.tb.JSON(), got, tc.want)
				break
			}
		}
	}
	tb := table(cell("null", `"center"`), cell("null", `"right"`), cell("null", "null"))
	if cellAlign(tb.Rows[0][0]) != ui.Center || cellAlign(tb.Rows[0][1]) != ui.End || cellAlign(tb.Rows[0][2]) != ui.Start {
		t.Error("align")
	}
}

// TestNativeTablePress: a press in a cell opens it then, not when the
// button is let go, with the caret where the press landed; the cell edited
// before closes in the same frame, so the bar stays and the text's editor
// never has the keyboard, its caret beside the table; and a drag from the
// press selects in the cell.
func TestNativeTablePress(t *testing.T) {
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
	table := func() *nativeTable {
		tt.Image() // drawn: the table knows where it is
		for _, v := range nd.tables {
			return v
		}
		return nil
	}
	cell := func(row, col int) ui.Rect { return table().cellRect(row, col) }
	editing := func(when string, row, col int) {
		t.Helper()
		if nd.cell == nil || nd.cell.row != row || nd.cell.col != col {
			t.Fatalf("%s: editing %+v, want the cell %d, %d", when, nd.cell, row, col)
		}
		if !tt.HasText("+ 行") {
			t.Errorf("%s: the bar is gone: %q", when, tt.Texts())
		}
		if tt.Focused("正文") {
			t.Errorf("%s: the text's editor has the keyboard", when)
		}
	}

	// The button still down: the cell is open, the caret at the text's end,
	// where the press landed.
	r := cell(1, 0) // 苹果
	tt.Press(r.X+r.W-8, r.Y+r.H/2)
	tt.Frame()
	editing("pressed", 1, 0)
	if anchor, caret := nd.cell.doc.Selection(); anchor != 2 || caret != 2 {
		t.Errorf("a press after the cell's text put the caret at %d, %d", anchor, caret)
	}
	tt.Release(r.X+r.W-8, r.Y+r.H/2)
	tt.Frame()
	editing("let go", 1, 0)

	// On to another cell: it opens with the press, the bar there throughout.
	r = cell(0, 1) // 数量
	tt.Press(r.X+cellPadX+1, r.Y+r.H/2)
	tt.Frame()
	editing("pressed in the next", 0, 1)
	if anchor, caret := nd.cell.doc.Selection(); anchor != 0 || caret != 0 {
		t.Errorf("a press at the start of the cell's text put the caret at %d, %d", anchor, caret)
	}
	// Dragged to the cell's end: its text is selected, and what is typed
	// takes its place.
	tt.Move(r.X+r.W-8, r.Y+r.H/2)
	tt.Frame()
	if anchor, caret := nd.cell.doc.Selection(); anchor != 0 || caret != 2 {
		t.Errorf("the drag selected %d to %d, want 0 to 2", anchor, caret)
	}
	tt.Release(r.X+r.W-8, r.Y+r.H/2)
	tt.Frame()
	editing("after the drag", 0, 1)
	tt.Type("个数")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if !strings.Contains(n.Content, `"text":"个数"`) || strings.Contains(n.Content, `"text":"数量"`) {
		t.Errorf("typing over the selection left %s", n.Content)
	}

	// A press in the text ends the editing.
	r = cell(1, 0)
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	editing("clicked", 1, 0)
	tt.Frame()
	above := table().rect // the line over the table
	tt.ClickAt(above.X+20, above.Y-24)
	tt.Frame()
	tt.Frame()
	if nd.cell != nil {
		t.Errorf("a click in the text left the cell %+v open", nd.cell)
	}
}

// TestNativeTableScrolledAway: a table scrolled out of the pane, which is
// not drawn there, takes no click where it was drawn last, on the text
// that came there; scrolled back, a click in it finds its cell.
func TestNativeTableScrolledAway(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	var blocks []string
	para := func(s string) string { return `{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}` }
	for i := range 6 {
		blocks = append(blocks, para(fmt.Sprintf("第 %d 段，写一点内容。", i)))
	}
	blocks = append(blocks, strings.TrimSuffix(strings.TrimPrefix(tableDoc(), `{"type":"doc","content":[`), `]}`))
	for i := 6; i < 80; i++ {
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
	tt.Image()
	var nt *nativeTable
	for _, v := range nd.tables {
		nt = v
	}
	if nt == nil || !nt.shown {
		t.Fatalf("the table isn't drawn: %+v", nt)
	}
	was := nt.rect
	if nd.scroll.MaxY < 900 {
		t.Fatalf("the page doesn't scroll far enough: %+v", nd.scroll)
	}
	nd.scroll.Y = 900
	tt.Frame()
	tt.Image()
	tt.ClickAt(was.X+was.W/4, was.Y+was.H*3/4)
	tt.Frame()
	if nd.cell != nil {
		t.Fatalf("a click on the text where the table was edits %+v", nd.cell)
	}
	nd.scroll.Y = 0
	tt.Frame()
	tt.Image()
	if d := nt.rect.Y - was.Y; d > 0.5 || d < -0.5 {
		t.Fatalf("scrolled back, the table is at %+v, was at %+v", nt.rect, was)
	}
	tt.ClickAt(was.X+was.W/4, was.Y+was.H*3/4)
	tt.Frame()
	if nd.cell == nil || nd.cell.row != 1 || nd.cell.col != 0 {
		t.Fatalf("scrolled back, a click in the cell edits %+v", nd.cell)
	}
}

package gui

import (
	"encoding/json"
	"testing"

	"daily-notebook/internal/richdoc"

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

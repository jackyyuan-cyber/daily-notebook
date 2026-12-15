package richdoc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

const cellAttrs = `"attrs":{"colspan":1,"rowspan":1,"colwidth":null,"align":null}`

func cellJSON(typ, content string) string {
	return `{"type":"` + typ + `",` + cellAttrs + `,"content":[` + content + `]}`
}

func TestTable(t *testing.T) {
	bold := `{"type":"paragraph","content":[{"type":"text","marks":[{"type":"bold"}],"text":"列"}]}`
	two := `{"type":"paragraph","content":[{"type":"text","text":"一"}]},{"type":"paragraph"}`
	raw := `{"type":"table","content":[{"type":"tableRow","content":[` + cellJSON("tableHeader", bold) + `,` + cellJSON("tableHeader", `{"type":"paragraph"}`) +
		`]},{"type":"tableRow","content":[` + cellJSON("tableCell", two) + `,` + cellJSON("tableCell", `{"type":"paragraph","content":[{"type":"text","text":"a"},{"type":"hardBreak"},{"type":"text","text":"b"}]}`) + `]}]}`
	tb, ok := ParseTable(json.RawMessage(raw))
	if !ok {
		t.Fatal("not opened")
	}
	if string(tb.JSON()) != raw {
		t.Fatalf("wrote\n%s\nnot\n%s", tb.JSON(), raw)
	}
	if len(tb.Rows) != 2 || tb.Cols() != 2 || !tb.Rows[0][0].Header || tb.Rows[1][0].Header {
		t.Fatalf("cells %+v", tb.Rows)
	}
	if s := tb.Rows[1][0].Plain(); s != "一\n" {
		t.Errorf("plain %q", s)
	}
	if !tb.Rows[0][0].Paras[0].Runs[0].Attributes.Bold() {
		t.Error("bold lost")
	}

	// Edits.
	tb.Rows[1][1].SetText(richtext.TextOf(richtext.Paragraph{Runs: []richtext.Run{{Text: "新"}}, Style: richtext.ParagraphStyle{Heading: 1}}))
	tb.InsertRow(2)
	tb.InsertCol(1)
	if tb.Cols() != 3 || len(tb.Rows) != 3 || !tb.Rows[0][1].Header || tb.Rows[1][1].Header {
		t.Fatalf("after inserts %+v", tb.Rows)
	}
	again, ok := ParseTable(tb.JSON())
	if !ok || again.Rows[1][2].Plain() != "新" {
		t.Fatalf("edited table %s", tb.JSON())
	}
	if strings.Contains(string(tb.JSON()), "heading") {
		t.Errorf("a cell's line is a paragraph: %s", tb.JSON())
	}
	tb.DeleteRow(0)
	tb.DeleteCol(0)
	if tb.Cols() != 2 || len(tb.Rows) != 2 || tb.Rows[0][1].Plain() != "新" {
		t.Fatalf("after deletes %s", tb.JSON())
	}

	// New: the page's, a header row.
	n := NewTable(3, 3)
	if _, ok := ParseTable(n.JSON()); !ok || !n.Rows[0][2].Header || n.Rows[1][0].Header {
		t.Fatalf("new %s", n.JSON())
	}
	if !strings.HasPrefix(string(n.JSON()), `{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableHeader",`+cellAttrs+`,"content":[{"type":"paragraph"}]}`) {
		t.Errorf("new %s", n.JSON())
	}

	// Stay the page's: merged cells, a list in a cell, a ragged table.
	for _, raw := range []string{
		`{"type":"table","content":[{"type":"tableRow","content":[{"type":"tableCell","attrs":{"colspan":2,"rowspan":1,"colwidth":null,"align":null},"content":[{"type":"paragraph"}]}]}]}`,
		`{"type":"table","content":[{"type":"tableRow","content":[` + cellJSON("tableCell", `{"type":"bulletList","content":[]}`) + `]}]}`,
		`{"type":"table","content":[{"type":"tableRow","content":[` + cellJSON("tableCell", `{"type":"paragraph"}`) + `]},{"type":"tableRow","content":[` + cellJSON("tableCell", `{"type":"paragraph"}`) + `,` + cellJSON("tableCell", `{"type":"paragraph"}`) + `]}]}`,
	} {
		if _, ok := ParseTable(json.RawMessage(raw)); ok {
			t.Errorf("opened %s", raw)
		}
	}
}

func TestHTMLCode(t *testing.T) {
	raw := json.RawMessage(`{"type":"htmlBlock","attrs":{"code":"<b>a</b>","editing":false,"collapsed":true}}`)
	if c := HTMLCode(raw); c != "<b>a</b>" {
		t.Errorf("code %q", c)
	}
	if got := string(WithHTMLCode(raw, "<i>b</i>\n")); got != `{"type":"htmlBlock","attrs":{"code":"<i>b</i>\n","editing":false,"collapsed":true}}` {
		t.Errorf("wrote %s", got)
	}
}

// TestMermaid: a block of Mermaid code is carried whole, and written back
// as it came; other code stays lines of text.
func TestMermaid(t *testing.T) {
	block := `{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"graph TD\n  A-->B"}]}`
	src := `{"type":"doc","content":[` + block + `,{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1"}]}]}`
	d := Parse(src)
	var kinds []string
	for _, p := range d.Text.Paragraphs() {
		raw, ok := Carried(p)
		switch code, chart := MermaidCode(raw); {
		case ok && chart:
			kinds = append(kinds, "chart:"+code)
		case p.Style.CodeBlock:
			kinds = append(kinds, "code")
		default:
			kinds = append(kinds, "?")
		}
	}
	if got := strings.Join(kinds, "|"); got != "chart:graph TD\n  A-->B|code" {
		t.Errorf("opened as %q", got)
	}
	if back, err := d.Encode(d.Text); err != nil || back != src {
		t.Errorf("wrote %s, %v", back, err)
	}

	if got := string(NewMermaid("graph TD\n  A-->B")); got != block {
		t.Errorf("new %s", got)
	}
	if got := string(NewMermaid("")); got != `{"type":"codeBlock","attrs":{"language":"mermaid"}}` {
		t.Errorf("new, empty %s", got)
	}
	changed := WithMermaidCode(json.RawMessage(`{"type":"codeBlock","attrs":{"language":"Mermaid"},"content":[{"type":"text","text":"a"}]}`), "pie")
	if got := string(changed); got != `{"type":"codeBlock","attrs":{"language":"Mermaid"},"content":[{"type":"text","text":"pie"}]}` {
		t.Errorf("changed %s", got)
	}
	if code, ok := MermaidCode(changed); !ok || code != "pie" {
		t.Errorf("code %q %v", code, ok)
	}
	for _, raw := range []string{`{"type":"codeBlock","attrs":{"language":null}}`, `{"type":"codeBlock","attrs":{"language":"go"}}`, `{"type":"paragraph"}`} {
		if _, ok := MermaidCode(json.RawMessage(raw)); ok {
			t.Errorf("%s is no diagram", raw)
		}
	}
}

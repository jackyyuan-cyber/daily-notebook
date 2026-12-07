package richdoc

import (
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui/richtext"
)

var update = flag.Bool("update", false, "rewrite testdata/edits.json from what the edits write")

// fixture is a document as the editor writes it (testdata/docs.json, made
// by scripts/gen-richdoc-fixtures.ts from docs.in.json with the editor's own
// schema), and which of its top-level blocks open as text.
type fixture struct {
	Name   string `json:"name"`
	Native []bool `json:"native"`
	Doc    string `json:"doc"`
}

func fixtures(t *testing.T) map[string]fixture {
	t.Helper()
	b, err := os.ReadFile("testdata/docs.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []fixture
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	m := map[string]fixture{}
	for _, f := range list {
		m[f.Name] = f
	}
	return m
}

// blocks says, for each top-level block d opened, whether it opened as text.
func blocks(d *Doc) []bool {
	var out []bool
	for _, p := range d.Text.Paragraphs() {
		if _, ok := Carried(p); ok {
			out = append(out, false)
		} else if _, ok := d.starts[p.Style.ID]; ok && p.Style.ID != "" {
			out = append(out, true)
		}
	}
	return out
}

// TestRoundTrip: every document opens with the blocks it should as text and
// the rest carried, and, saved without an edit, comes back byte for byte.
func TestRoundTrip(t *testing.T) {
	for name, f := range fixtures(t) {
		d := Parse(f.Doc)
		if got := blocks(d); !equalBools(got, f.Native) {
			t.Errorf("%s: blocks as text %v, want %v", name, got, f.Native)
		}
		out, err := d.Encode(d.Text)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if out != f.Doc {
			t.Errorf("%s: saved unchanged, the document changed:\n got %s\nwant %s", name, out, f.Doc)
		}
	}
}

// TestRoundTripLoose: documents stored without the attributes the editor
// fills in, or with empty arrays, open as text all the same and come back
// as the editor would write them.
func TestRoundTripLoose(t *testing.T) {
	loose := `{"type":"doc","content":[{"type":"heading","content":[{"type":"text","text":"无属性的标题"}]},{"type":"orderedList","content":[{"type":"listItem","attrs":{},"content":[{"type":"paragraph","content":[]}]}]},{"type":"taskList","content":[{"type":"taskItem","content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"link","attrs":{"href":"https://a.b"}}],"text":"x"}]}]}]},{"type":"codeBlock","content":[{"type":"text","text":"x"}]}]}`
	d := Parse(loose)
	if got := blocks(d); !equalBools(got, []bool{true, true, true, true}) {
		t.Fatalf("blocks as text %v", got)
	}
	out, _ := d.Encode(d.Text)
	if !sameJSON(json.RawMessage(out), json.RawMessage(loose)) {
		t.Errorf("came back as\n%s", out)
	}
	want := `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"无属性的标题"}]},{"type":"orderedList","attrs":{"start":1,"type":null},"content":[{"type":"listItem","content":[{"type":"paragraph"}]}]},{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","marks":[{"type":"link","attrs":{"href":"https://a.b","target":"_blank","rel":"noopener noreferrer nofollow","class":null,"title":null}}],"text":"x"}]}]}]},{"type":"codeBlock","attrs":{"language":null},"content":[{"type":"text","text":"x"}]}]}`
	if out != want {
		t.Errorf("came back as\n%s\nnot as the editor writes it:\n%s", out, want)
	}
}

// TestPlainText: a body that is not the editor's JSON opens a line a
// paragraph; an empty one as one empty paragraph.
func TestPlainText(t *testing.T) {
	d := Parse("第一行\n\n第三行")
	out, _ := d.Encode(d.Text)
	want := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"第一行"}]},{"type":"paragraph"},{"type":"paragraph","content":[{"type":"text","text":"第三行"}]}]}`
	if out != want {
		t.Errorf("got %s", out)
	}
	d = Parse("")
	if out, _ := d.Encode(d.Text); out != `{"type":"doc","content":[{"type":"paragraph"}]}` {
		t.Errorf("empty: %s", out)
	}
}

// para is where the first paragraph of x holding s starts.
func para(t *testing.T, x richtext.Text, s string) int {
	t.Helper()
	for at, p := range x.Paragraphs() {
		if strings.Contains(plain(p.Runs), s) {
			return at
		}
	}
	t.Fatalf("no paragraph holds %q", s)
	return 0
}

// insertAfter puts paragraph p after the paragraph of x holding rune at.
func insertAfter(x richtext.Text, at int, p richtext.Paragraph) richtext.Text {
	_, end := x.ParagraphRange(at)
	// A new paragraph at the end of paragraph i: the newline, then p.
	return x.Insert(end, richtext.TextOf(richtext.Paragraph{Style: x.ParagraphStyleAt(end)}, p))
}

// TestEdits makes the edits the native editor would and checks what they
// write against testdata/edits.json, which scripts/gen-richdoc-fixtures.ts
// checks against the editor's schema: each document there must be one the
// editor reads and writes back unchanged.
func TestEdits(t *testing.T) {
	fx := fixtures(t)
	edits := []struct {
		name, doc string
		edit      func(x richtext.Text) richtext.Text
	}{
		{"type into empty", "empty", func(x richtext.Text) richtext.Text {
			return x.ReplaceString(0, 0, "你好", richtext.Attributes{})
		}},
		{"bold a word", "marks", func(x richtext.Text) richtext.Text {
			s := para(t, x, "第一行")
			return x.Format(s, s+2, func(a *richtext.Attributes) { a.Weight = 700 })
		}},
		{"check a task", "lists", func(x richtext.Text) richtext.Text {
			s := para(t, x, "买牛奶")
			return x.FormatParagraphs(s, s, func(p *richtext.ParagraphStyle) { p.Checked = true })
		}},
		{"new item and a nested one", "lists", func(x richtext.Text) richtext.Text {
			x = insertAfter(x, para(t, x, "三"), richtext.Paragraph{Style: richtext.ParagraphStyle{List: richtext.Bullets}, Runs: []richtext.Run{{Text: "新的一项"}}})
			return insertAfter(x, para(t, x, "新的一项"), richtext.Paragraph{Style: richtext.ParagraphStyle{List: richtext.Tasks, Indent: 1}, Runs: []richtext.Run{{Text: "新的子任务"}}})
		}},
		{"numbered list after the one from three", "lists", func(x richtext.Text) richtext.Text {
			return insertAfter(x, para(t, x, "四"), richtext.Paragraph{Style: richtext.ParagraphStyle{List: richtext.Numbers}, Runs: []richtext.Run{{Text: "五"}}})
		}},
		{"a line of code", "code", func(x richtext.Text) richtext.Text {
			return insertAfter(x, para(t, x, "func main"), richtext.Paragraph{Style: richtext.ParagraphStyle{CodeBlock: true}, Runs: []richtext.Run{{Text: "\t// 新的一行"}}})
		}},
		{"heading 5 is 3", "headings", func(x richtext.Text) richtext.Text {
			s := para(t, x, "正文")
			return x.FormatParagraphs(s, s, func(p *richtext.ParagraphStyle) { p.Heading = 5 })
		}},
		{"between and without carried blocks", "carried", func(x richtext.Text) richtext.Text {
			x = insertAfter(x, 0, richtext.Paragraph{Runs: []richtext.Run{{Text: "图片下面的话"}, {Text: "，带链接", Attributes: richtext.Attributes{Link: "https://example.org", Background: Highlight}}}})
			for at, p := range x.Paragraphs() {
				if raw, ok := Carried(p); ok && strings.Contains(string(raw), `"pdf"`) {
					s, e := x.ParagraphRange(at)
					return x.Delete(s, e+1)
				}
			}
			t.Fatal("no pdf")
			return x
		}},
		{"a line break", "headings", func(x richtext.Text) richtext.Text {
			_, e := x.ParagraphRange(para(t, x, "正文"))
			return x.ReplaceString(e, e, lineBreak+"下一行", richtext.Attributes{})
		}},
	}
	got := map[string]string{}
	for _, e := range edits {
		d := Parse(fx[e.doc].Doc)
		out, err := d.Encode(e.edit(d.Text))
		if err != nil {
			t.Fatalf("%s: %v", e.name, err)
		}
		got[e.name] = out
		// What it wrote opens again as text and writes back the same.
		again := Parse(out)
		if back, _ := again.Encode(again.Text); back != out {
			t.Errorf("%s: written again, it changed:\n%s\n%s", e.name, out, back)
		}
	}
	if *update {
		var list []map[string]string
		for _, e := range edits {
			list = append(list, map[string]string{"name": e.name, "doc": got[e.name]})
		}
		b, _ := json.MarshalIndent(list, "", "  ")
		if err := os.WriteFile("testdata/edits.json", append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	b, err := os.ReadFile("testdata/edits.json")
	if err != nil {
		t.Fatal(err)
	}
	var want []map[string]string
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	for _, w := range want {
		if got[w["name"]] != w["doc"] {
			t.Errorf("%s:\n got %s\nwant %s", w["name"], got[w["name"]], w["doc"])
		}
	}
	if len(want) != len(edits) {
		t.Errorf("testdata/edits.json has %d edits, the test makes %d: run with -update", len(want), len(edits))
	}
}

func equalBools(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestCodeLanguages: each line of code has its block's language; a block
// typed after another, split by a paragraph, has none.
func TestCodeLanguages(t *testing.T) {
	d := Parse(`{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"a\nb"}]},{"type":"codeBlock","attrs":{"language":"python"},"content":[{"type":"text","text":"c"}]},{"type":"paragraph","content":[{"type":"text","text":"x"}]}]}`)
	x := d.Text
	x = insertAfter(x, para(t, x, "x"), richtext.Paragraph{Style: richtext.ParagraphStyle{CodeBlock: true}, Runs: []richtext.Run{{Text: "d"}}})
	got := d.CodeLanguages(x)
	want := []string{"go", "go", "python", "", ""}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("languages %q, want %q", got, want)
	}
}

package mcptools

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// testdata/markdown.json is what src/mcp/markdown.ts gives under bun
// (testdata/gen/markdown.ts).
type mdGolden struct {
	Markdown []struct {
		Input    string          `json:"input"`
		Error    string          `json:"error"`
		Blocks   json.RawMessage `json:"blocks"`
		Change   json.RawMessage `json:"change"`
		Markdown string          `json:"markdown"`
	} `json:"markdown"`
	Docs []struct {
		Doc      json.RawMessage `json:"doc"`
		Change   json.RawMessage `json:"change"`
		Markdown json.RawMessage `json:"markdown"`
	} `json:"docs"`
}

type goldenChange struct {
	Error     string   `json:"error"`
	JSON      string   `json:"json"`
	Text      string   `json:"text"`
	Prose     string   `json:"prose"`
	Tags      []string `json:"tags"`
	OpenTasks []string `json:"openTasks"`
}

func loadMDGolden(t *testing.T) mdGolden {
	t.Helper()
	b, err := os.ReadFile("testdata/markdown.json")
	if err != nil {
		t.Fatal(err)
	}
	var g mdGolden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}

func blocksJSON(blocks []*jnode) string {
	return jsonOfNodes(blocks)
}

func jsonOfNodes(nodes []*jnode) string {
	s := "["
	for i, n := range nodes {
		if i > 0 {
			s += ","
		}
		s += n.jsonString()
	}
	return s + "]"
}

func checkChange(t *testing.T, name string, want json.RawMessage, got editorChange, err error) {
	t.Helper()
	var w goldenChange
	if e := json.Unmarshal(want, &w); e != nil {
		t.Fatalf("%s: %v", name, e)
	}
	if w.Error != "" || err != nil {
		if err == nil || err.Error() != w.Error {
			t.Errorf("%s: change error = %v, want %q", name, err, w.Error)
		}
		return
	}
	if got.JSON != w.JSON {
		t.Errorf("%s: json\n got %s\nwant %s", name, got.JSON, w.JSON)
	}
	if got.Text != w.Text {
		t.Errorf("%s: text\n got %q\nwant %q", name, got.Text, w.Text)
	}
	if got.Prose != w.Prose {
		t.Errorf("%s: prose\n got %q\nwant %q", name, got.Prose, w.Prose)
	}
	if !reflect.DeepEqual(got.Tags, w.Tags) {
		t.Errorf("%s: tags %q, want %q", name, got.Tags, w.Tags)
	}
	if !reflect.DeepEqual(got.OpenTasks, w.OpenTasks) {
		t.Errorf("%s: openTasks %q, want %q", name, got.OpenTasks, w.OpenTasks)
	}
}

func TestMarkdownGolden(t *testing.T) {
	g := loadMDGolden(t)
	for _, c := range g.Markdown {
		name := c.Input
		blocks, err := markdownToBlocks(c.Input)
		if c.Error != "" {
			if err == nil || err.Error() != c.Error {
				t.Errorf("%q: error = %v, want %q", name, err, c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", name, err)
			continue
		}
		if got := blocksJSON(blocks); !sameJSON([]byte(got), c.Blocks) {
			t.Errorf("%q: blocks\n got %s\nwant %s", name, got, c.Blocks)
		}
		doc := &jnode{Type: "doc", Content: blocks}
		ch, err := changeOfDoc(doc)
		checkChange(t, name, c.Change, ch, err)
		if err == nil {
			if got := docToMarkdown(doc); got != c.Markdown {
				t.Errorf("%q: markdown\n got %q\nwant %q", name, got, c.Markdown)
			}
		}
	}
}

func TestDocsGolden(t *testing.T) {
	g := loadMDGolden(t)
	for i, c := range g.Docs {
		doc, err := decodeNode(c.Doc)
		if err != nil {
			t.Fatal(err)
		}
		ch, err := changeOfDoc(doc)
		checkChange(t, "doc "+string(rune('0'+i)), c.Change, ch, err)
		var want string
		if json.Unmarshal(c.Markdown, &want) != nil {
			t.Fatalf("doc %d: markdown golden is an error: %s", i, c.Markdown)
		}
		if got := docToMarkdown(doc); got != want {
			t.Errorf("doc %d: markdown\n got %q\nwant %q", i, got, want)
		}
	}
}

func TestParseStored(t *testing.T) {
	d := parseStored("")
	if d.jsonString() != `{"type":"doc","content":[]}` {
		t.Errorf("empty: %s", d.jsonString())
	}
	d = parseStored("a\n\nb")
	if got := d.jsonString(); got != `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a"}]},{"type":"paragraph"},{"type":"paragraph","content":[{"type":"text","text":"b"}]}]}` {
		t.Errorf("plain: %s", got)
	}
	d = parseStored(`{"type":"doc","content":[{"type":"paragraph"}]}`)
	if len(d.Content) != 1 || d.Content[0].Type != "paragraph" {
		t.Errorf("json: %s", d.jsonString())
	}
	d = parseStored(`{"type":"other"}`)
	if len(d.Content) != 1 || d.Content[0].text() != "" || d.Content[0].Content[0].text() != `{"type":"other"}` {
		t.Errorf("not a doc: %s", d.jsonString())
	}
	if got := trimTrailing([]*jnode{{Type: "heading"}, {Type: "paragraph"}, {Type: "paragraph"}}); len(got) != 1 {
		t.Errorf("trimTrailing kept %d", len(got))
	}
}

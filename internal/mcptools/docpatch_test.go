package mcptools

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// TestDocPatchKeepsDocuments: what the native editor writes
// (internal/richdoc's edits, which the editor's own schema checked) is a
// document this port of the editor's schema writes the same, and derives
// the text, tags and tasks the editor would.
func TestDocPatchKeepsDocuments(t *testing.T) {
	b, err := os.ReadFile("../richdoc/testdata/edits.json")
	if err != nil {
		t.Fatal(err)
	}
	var edits []struct{ Name, Doc string }
	if err := json.Unmarshal(b, &edits); err != nil {
		t.Fatal(err)
	}
	for _, e := range edits {
		p, err := DocPatch(e.Doc)
		if err != nil {
			t.Errorf("%s: %v", e.Name, err)
			continue
		}
		if p.Content != e.Doc {
			t.Errorf("%s: written again as\n%s\nnot\n%s", e.Name, p.Content, e.Doc)
		}
	}
	p, err := DocPatch(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"去 #北京 和 #上海 #2024"}]},{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"订票"}]}]},{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"请假"}]}]}]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.Plain != "去 #北京 和 #上海 #2024\n订票\n请假" || !slices.Equal(p.Tags, []string{"北京", "上海"}) || !slices.Equal(p.OpenTasks, []string{"订票"}) {
		t.Errorf("plain %q, tags %q, open tasks %q", p.Plain, p.Tags, p.OpenTasks)
	}
}

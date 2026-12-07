package mcptools

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"daily-notebook/internal/store"
)

// TestReadOnlyTools: the list a caller inside the app gets holds the tools
// that only read, in the order MCP clients get them, each with its schema.
func TestReadOnlyTools(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations struct{ ReadOnlyHint bool }
			}
		}
	}
	if err := json.Unmarshal(srv.HandleLine([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)), &listed); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, x := range listed.Result.Tools {
		if x.Annotations.ReadOnlyHint {
			want = append(want, x.Name)
		}
	}
	var got []string
	for _, x := range srv.ReadOnlyTools() {
		got = append(got, x.Name)
		var schema struct{ Type string }
		if err := json.Unmarshal(x.InputSchema, &schema); err != nil || schema.Type != "object" {
			t.Errorf("%s: schema %s (%v)", x.Name, x.InputSchema, err)
		}
		if x.Title == "" || x.Description == "" {
			t.Errorf("%s: no title or description", x.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("read-only tools\n got %v\nwant %v", got, want)
	}
	for _, name := range []string{"search", "get_note", "get_journal", "list_notes"} {
		if !slices.Contains(got, name) {
			t.Errorf("no %s among %v", name, got)
		}
	}
	for _, name := range got {
		for _, verb := range []string{"create", "update", "delete", "save", "write", "restore", "record"} {
			if strings.HasPrefix(name, verb+"_") {
				t.Errorf("%s is listed as read-only", name)
			}
		}
	}
}

// TestCallReadOnly: a reading tool answers what an MCP client would read;
// a writing tool is refused and changes nothing.
func TestCallReadOnly(t *testing.T) {
	srv, st := newTestServer(t, nil)
	id, err := st.CreateNote(store.NewNote{Title: "读书笔记"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"id": id})
	text, isError := srv.CallReadOnly("get_note", args)
	if isError || !strings.Contains(text, `"title": "读书笔记"`) {
		t.Errorf("get_note: %q, error %v", text, isError)
	}
	var viaMCP struct {
		Result struct {
			Content []struct{ Text string }
		}
	}
	line := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_note","arguments":` + string(args) + `}}`
	if err := json.Unmarshal(srv.HandleLine([]byte(line)), &viaMCP); err != nil {
		t.Fatal(err)
	}
	if len(viaMCP.Result.Content) != 1 || viaMCP.Result.Content[0].Text != text {
		t.Errorf("CallReadOnly and tools/call differ:\n%q\n%+v", text, viaMCP.Result.Content)
	}

	if text, isError := srv.CallReadOnly("get_note", json.RawMessage(`{"id":"nope"}`)); !isError || text == "" {
		t.Errorf("a missing note: %q, error %v", text, isError)
	}
	if text, isError := srv.CallReadOnly("get_overview", nil); isError || !strings.Contains(text, `"today"`) {
		t.Errorf("no arguments: %q, error %v", text, isError)
	}

	for _, c := range []struct{ name, args string }{
		{"delete_note", string(args)},
		{"create_note", `{"title":"偷偷写的"}`},
		{"write_journal", `{"markdown":"偷偷写的"}`},
		{"no_such_tool", `{}`},
	} {
		text, isError := srv.CallReadOnly(c.name, json.RawMessage(c.args))
		if !isError || text == "" {
			t.Errorf("%s: %q, error %v; want a refusal", c.name, text, isError)
		}
	}
	n, err := st.GetNote(id)
	if err != nil || n == nil || n.DeletedAt != nil {
		t.Errorf("the note after refused calls: %+v, %v", n, err)
	}
	if counts, _ := st.Counts(); counts.Notes != 1 {
		t.Errorf("%d notes after refused calls, want 1", counts.Notes)
	}
	if j, _ := st.FindJournal(store.Today()); j != nil {
		t.Errorf("a journal entry was written: %+v", j)
	}
}

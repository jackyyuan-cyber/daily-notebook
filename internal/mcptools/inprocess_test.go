package mcptools

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"daily-notebook/internal/store"
)

// TestTools: the list a caller inside the app gets is the one MCP clients
// get, each tool with its schema, and says which write and which remove.
func TestTools(t *testing.T) {
	srv, _ := newTestServer(t, nil)
	var listed struct {
		Result struct {
			Tools []struct {
				Name        string
				Annotations struct{ ReadOnlyHint, DestructiveHint bool }
			}
		}
	}
	if err := json.Unmarshal(srv.HandleLine([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)), &listed); err != nil {
		t.Fatal(err)
	}
	got := srv.Tools()
	if len(got) != len(listed.Result.Tools) {
		t.Fatalf("%d tools, MCP clients get %d", len(got), len(listed.Result.Tools))
	}
	for i, x := range got {
		want := listed.Result.Tools[i]
		if x.Name != want.Name || x.Writes == want.Annotations.ReadOnlyHint || x.Removes != want.Annotations.DestructiveHint {
			t.Errorf("%s: writes %v, removes %v; MCP clients get %+v", x.Name, x.Writes, x.Removes, want)
		}
		var schema struct{ Type string }
		if err := json.Unmarshal(x.InputSchema, &schema); err != nil || schema.Type != "object" {
			t.Errorf("%s: schema %s (%v)", x.Name, x.InputSchema, err)
		}
		if x.Title == "" || x.Description == "" {
			t.Errorf("%s: no title or description", x.Name)
		}
		// A name that changes something must say so: a caller asks the
		// person before those.
		for _, verb := range []string{"create", "update", "delete", "save", "write", "restore", "record"} {
			if strings.HasPrefix(x.Name, verb+"_") && !x.Writes {
				t.Errorf("%s is listed as only reading", x.Name)
			}
		}
		if strings.HasPrefix(x.Name, "delete_") && !x.Removes {
			t.Errorf("%s is not listed as removing", x.Name)
		}
	}
	reads := func(name string) bool {
		i := slices.IndexFunc(got, func(x ToolInfo) bool { return x.Name == name })
		return i >= 0 && !got[i].Writes
	}
	for _, name := range []string{"search", "get_note", "get_journal", "list_notes"} {
		if !reads(name) {
			t.Errorf("%s is missing or listed as writing", name)
		}
	}
}

// TestCall: a tool answers a caller inside the app what an MCP client
// would read, and a writing one writes.
func TestCall(t *testing.T) {
	srv, st := newTestServer(t, nil)
	id, err := st.CreateNote(store.NewNote{Title: "读书笔记"})
	if err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]string{"id": id})
	text, isError := srv.Call("get_note", args)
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
		t.Errorf("Call and tools/call differ:\n%q\n%+v", text, viaMCP.Result.Content)
	}

	if text, isError := srv.Call("get_note", json.RawMessage(`{"id":"nope"}`)); !isError || text == "" {
		t.Errorf("a missing note: %q, error %v", text, isError)
	}
	if text, isError := srv.Call("get_overview", nil); isError || !strings.Contains(text, `"today"`) {
		t.Errorf("no arguments: %q, error %v", text, isError)
	}
	if text, isError := srv.Call("no_such_tool", json.RawMessage(`{}`)); !isError || text == "" {
		t.Errorf("a tool there is none of: %q, error %v", text, isError)
	}

	if text, isError := srv.Call("create_note", json.RawMessage(`{"title":"助手写的"}`)); isError {
		t.Errorf("create_note: %q", text)
	}
	if text, isError := srv.Call("delete_note", args); isError {
		t.Errorf("delete_note: %q", text)
	}
	n, err := st.GetNote(id)
	if err != nil || n == nil || n.DeletedAt == nil {
		t.Errorf("the note after delete_note: %+v, %v; want it in the trash", n, err)
	}
	if counts, _ := st.Counts(); counts.Notes != 1 {
		t.Errorf("%d notes, want the new one alone", counts.Notes)
	}
}

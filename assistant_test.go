package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
)

// assistantEnv gives a test its own data folder and Keychain namespace
// (test items, deleted afterwards).
func assistantEnv(t *testing.T) {
	t.Helper()
	env, sec := currentEnv, secrets
	t.Cleanup(func() {
		_ = secrets.Delete(secretAssistantKey)
		currentEnv, secrets = env, sec
	})
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	currentEnv = Environment{Kind: "release", DataDir: t.TempDir()}
	secrets = mygo.Secrets.Service("app.dailynotebook.test." + hex.EncodeToString(id))
}

// ready waits for the settings to be read.
func ready(t *testing.T, s *Assistant) gui.AssistantStatus {
	t.Helper()
	for i := 0; i < 500; i++ {
		if st := s.Status(); st.Ready {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the settings were never read")
	return gui.AssistantStatus{}
}

// TestAssistantSettings: the key goes to the Keychain and the rest to the
// data folder, and the next start reads both.
func TestAssistantSettings(t *testing.T) {
	assistantEnv(t)
	s := &Assistant{}
	if st := ready(t, s); st.Configured || st.Model != assistant.DefaultModel || st.BaseURL != "" {
		t.Errorf("at first: %+v", st)
	}
	if _, err := s.Configure(gui.AssistantSetup{Model: "claude-sonnet-5-5"}); err == nil {
		t.Error("saved without a key")
	}
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-test-1", BaseURL: "http://gateway.example.com"}); err == nil {
		t.Error("took a plain http address that is not this machine")
	}
	st, err := s.Configure(gui.AssistantSetup{APIKey: " sk-test-1 ", Model: "claude-sonnet-5-5", BaseURL: "https://gateway.example.com/claude/"})
	if err != nil {
		t.Fatal(err)
	}
	want := gui.AssistantStatus{Ready: true, Configured: true, Model: "claude-sonnet-5-5", BaseURL: "https://gateway.example.com/claude"}
	if st != want {
		t.Errorf("saved %+v, want %+v", st, want)
	}
	file, err := os.ReadFile(assistantSettingsPath())
	if err != nil || strings.Contains(string(file), "sk-test-1") {
		t.Errorf("the settings file: %s (%v); the key belongs in the Keychain", file, err)
	}
	if key, _ := secrets.Get(secretAssistantKey); string(key) != "sk-test-1" {
		t.Errorf("the Keychain holds %q", key)
	}

	if st := ready(t, &Assistant{}); st != want {
		t.Errorf("after a restart %+v, want %+v", st, want)
	}

	// An empty key keeps the saved one; an empty model is the default.
	st, err = s.Configure(gui.AssistantSetup{})
	if err != nil || !st.Configured || st.Model != assistant.DefaultModel || st.BaseURL != "" {
		t.Errorf("cleared model and address: %+v, %v", st, err)
	}
	st, err = s.RemoveKey()
	if err != nil || st.Configured {
		t.Errorf("after removing the key: %+v, %v", st, err)
	}
	if st := ready(t, &Assistant{}); st.Configured {
		t.Errorf("the key came back after a restart: %+v", st)
	}
}

// TestAssistantAsk: a question carries the open note, the model's tool
// calls read the store, and nothing the model asks for can write to it.
func TestAssistantAsk(t *testing.T) {
	assistantEnv(t)
	st, err := store.OpenIn(currentEnv.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	open, _ := st.CreateNote(store.NewNote{Title: "京都行程"})
	other, _ := st.CreateNote(store.NewNote{Title: "读书笔记"})
	if err := st.SaveNoteContent(other, store.NoteContentPatch{
		Content: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"川端康成写过京都"}]}]}`,
		Plain:   "川端康成写过京都",
	}); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		n := len(bodies)
		bodies = append(bodies, string(body))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(event, data string) { fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data) }
		send("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":1,"output_tokens":1}}}`)
		stop := "end_turn"
		if n == 0 {
			stop = "tool_use"
			for i, call := range []string{
				`{"type":"tool_use","id":"toolu_1","name":"search","input":{"query":"川端康成"}}`,
				`{"type":"tool_use","id":"toolu_2","name":"delete_note","input":{"id":"` + other + `"}}`,
			} {
				send("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, i, call))
				send("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
			}
		} else {
			send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
			send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"《读书笔记》提到了京都。"}}`)
			send("content_block_stop", `{"type":"content_block_stop","index":0}`)
		}
		send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":5}}`)
		send("message_stop", `{"type":"message_stop"}`)
	}))
	defer srv.Close()

	s := &Assistant{store: func() *store.Store { return st }}
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-test", BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	var reply strings.Builder
	var tools []string
	_, outcome, err := s.Ask(context.Background(), gui.AssistantDoc{Kind: "note", ID: open}, assistant.Thread{}, "还有哪篇提到京都", func(ev assistant.Event) {
		switch ev := ev.(type) {
		case assistant.TextDelta:
			reply.WriteString(ev.Text)
		case assistant.ToolStarted:
			tools = append(tools, ev.Title)
		}
	})
	if err != nil || outcome != assistant.Finished || reply.String() != "《读书笔记》提到了京都。" {
		t.Fatalf("reply %q, outcome %v, err %v", reply.String(), outcome, err)
	}
	if len(tools) != 2 || tools[0] != "搜索" {
		t.Errorf("tool calls shown as %q", tools)
	}

	if len(bodies) != 2 {
		t.Fatalf("%d requests, want 2", len(bodies))
	}
	var first struct {
		Tools    []struct{ Name string }
		Messages []struct {
			Content []struct{ Text string }
		}
	}
	if err := json.Unmarshal([]byte(bodies[0]), &first); err != nil {
		t.Fatal(err)
	}
	if lead := first.Messages[0].Content[0].Text; !strings.Contains(lead, "京都行程") || !strings.Contains(lead, store.Today()) {
		t.Errorf("the question went without the open note or the date: %q", lead)
	}
	names := map[string]bool{}
	for _, tool := range first.Tools {
		names[tool.Name] = true
	}
	if !names["search"] || !names["get_note"] || names["delete_note"] || names["create_note"] || names["update_note"] {
		t.Errorf("the model was offered %v", names)
	}
	var second struct {
		Messages []struct {
			Content []struct {
				ToolUseID string `json:"tool_use_id"`
				IsError   bool   `json:"is_error"`
				Content   []struct{ Text string }
			}
		}
	}
	if err := json.Unmarshal([]byte(bodies[1]), &second); err != nil {
		t.Fatal(err)
	}
	results := second.Messages[2].Content
	if len(results) != 2 || results[0].IsError || !strings.Contains(results[0].Content[0].Text, "读书笔记") {
		t.Errorf("the search result: %+v", results)
	}
	if !results[1].IsError {
		t.Errorf("delete_note was not refused: %+v", results[1])
	}
	if n, err := st.GetNote(other); err != nil || n == nil || n.DeletedAt != nil {
		t.Errorf("the note the model tried to delete: %+v, %v", n, err)
	}
}

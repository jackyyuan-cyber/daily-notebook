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
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
)

// assistantEnv gives a test its own data folder and Keychain namespace
// (test items, deleted afterwards).
func assistantEnv(t *testing.T) {
	t.Helper()
	env, sec := currentEnv, secrets
	t.Cleanup(func() {
		for _, p := range assistant.Providers {
			_ = secrets.Delete(assistantKeyName(p.ID))
		}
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
	if st := ready(t, s); st.Configured || st.Provider != "anthropic" || len(st.Saved) != 0 {
		t.Errorf("at first: %+v", st)
	}
	if _, err := s.Configure(gui.AssistantSetup{Model: "claude-sonnet-5-5"}); err == nil {
		t.Error("saved Anthropic without a key")
	}
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-test-1", BaseURL: "http://gateway.example.com"}); err == nil {
		t.Error("took a plain http address that is not this machine")
	}
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-test-1", Effort: "frantic"}); err == nil {
		t.Error("took an effort there is none of")
	}
	st, err := s.Configure(gui.AssistantSetup{
		APIKey: " sk-test-1 ", Model: "claude-sonnet-5-5", BaseURL: "https://gateway.example.com/claude/",
		Effort: "high", Instructions: " 回答用列表 ",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := gui.AssistantStatus{
		Ready: true, Configured: true, Provider: "anthropic", Effort: "high", Instructions: "回答用列表",
		Saved: map[string]gui.AssistantSaved{"anthropic": {HasKey: true, Model: "claude-sonnet-5-5", BaseURL: "https://gateway.example.com/claude"}},
	}
	if !reflect.DeepEqual(st, want) {
		t.Errorf("saved %+v, want %+v", st, want)
	}
	file, err := os.ReadFile(assistantSettingsPath())
	if err != nil || strings.Contains(string(file), "sk-test-1") {
		t.Errorf("the settings file: %s (%v); the key belongs in the Keychain", file, err)
	}
	if key, _ := secrets.Get(secretAssistantKey); string(key) != "sk-test-1" {
		t.Errorf("the Keychain holds %q", key)
	}

	if st := ready(t, &Assistant{}); !reflect.DeepEqual(st, want) {
		t.Errorf("after a restart %+v, want %+v", st, want)
	}

	// An empty key keeps the saved one; an empty model and address are the
	// provider's own.
	st, err = s.Configure(gui.AssistantSetup{Model: assistant.DefaultModel})
	if err != nil || !st.Configured || st.Saved["anthropic"] != (gui.AssistantSaved{HasKey: true}) || st.Effort != "" {
		t.Errorf("cleared model and address: %+v, %v", st, err)
	}
	st, err = s.RemoveKey("anthropic")
	if err != nil || st.Configured {
		t.Errorf("after removing the key: %+v, %v", st, err)
	}
	if st := ready(t, &Assistant{}); st.Configured {
		t.Errorf("the key came back after a restart: %+v", st)
	}
}

// TestAssistantProviders: each provider keeps its own key, model and
// address, the one saved last is the one in use, and one that asks for no
// key works without.
func TestAssistantProviders(t *testing.T) {
	assistantEnv(t)
	s := &Assistant{}
	ready(t, s)
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-ant"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(gui.AssistantSetup{Provider: "deepseek", APIKey: "sk-deep"}); err == nil {
		t.Error("saved a Chat provider without a model")
	}
	if _, err := s.Configure(gui.AssistantSetup{Provider: "custom", Model: "m"}); err == nil {
		t.Error("saved the custom provider without an address")
	}
	if _, err := s.Configure(gui.AssistantSetup{Provider: "nobody", APIKey: "k", Model: "m"}); err == nil {
		t.Error("saved a provider there is none of")
	}
	st, err := s.Configure(gui.AssistantSetup{Provider: "deepseek", APIKey: "sk-deep", Model: "deepseek-chat", BaseURL: "https://api.deepseek.com/v1"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Provider != "deepseek" || !st.Configured ||
		st.Saved["deepseek"] != (gui.AssistantSaved{HasKey: true, Model: "deepseek-chat"}) || !st.Saved["anthropic"].HasKey {
		t.Errorf("after saving DeepSeek: %+v; want it in use, its own address not kept, and Anthropic's key still there", st)
	}
	if key, _ := secrets.Get(assistantKeyName("deepseek")); string(key) != "sk-deep" {
		t.Errorf("DeepSeek's key in the Keychain is %q", key)
	}
	if key, _ := secrets.Get(secretAssistantKey); string(key) != "sk-ant" {
		t.Errorf("Anthropic's key in the Keychain is %q", key)
	}
	// Ollama on this machine: no key, plain http.
	st, err = s.Configure(gui.AssistantSetup{Provider: "ollama", Model: "qwen3"})
	if err != nil || st.Provider != "ollama" || !st.Configured || st.Saved["ollama"].HasKey {
		t.Errorf("Ollama without a key: %+v, %v", st, err)
	}
	if got := ready(t, &Assistant{}); !reflect.DeepEqual(got, st) {
		t.Errorf("after a restart %+v, want %+v", got, st)
	}
	st, err = s.RemoveKey("deepseek")
	if err != nil || st.Saved["deepseek"].HasKey || !st.Saved["anthropic"].HasKey || st.Saved["deepseek"].Model != "deepseek-chat" {
		t.Errorf("after removing DeepSeek's key: %+v, %v", st, err)
	}
}

// TestAssistantCheckAndModels: the form is checked as typed, before it is
// saved, with the saved key when it gives none; nothing of it is kept.
func TestAssistantCheckAndModels(t *testing.T) {
	assistantEnv(t)
	st, err := store.OpenIn(currentEnv.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var mu sync.Mutex
	var auths []string
	var asked map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"qwen3"},{"id":"gemma"}]}`)
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			_ = json.Unmarshal(body, &asked)
			mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"model\":\"qwen3:8b\",\"choices\":[{\"delta\":{\"content\":\"OK\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s := &Assistant{store: st}
	ready(t, s)
	ctx := context.Background()
	form := gui.AssistantSetup{Provider: "custom", BaseURL: srv.URL + "/v1", Model: "qwen3", Instructions: "简短"}

	models, err := s.Models(ctx, gui.AssistantSetup{Provider: "custom", BaseURL: srv.URL + "/v1"})
	if err != nil || !reflect.DeepEqual(models, []string{"gemma", "qwen3"}) {
		t.Errorf("models %v, %v", models, err)
	}
	got, err := s.Check(ctx, form)
	if err != nil || got.Model != "qwen3:8b" {
		t.Fatalf("checked %+v, %v", got, err)
	}
	mu.Lock()
	tools, _ := asked["tools"].([]any)
	mu.Unlock()
	if len(tools) == 0 || asked["model"] != "qwen3" {
		t.Errorf("the check asked %v with %d tools, want the form's model and the notebook's tools", asked["model"], len(tools))
	}
	if now := s.Status(); now.Configured || len(now.Saved) != 0 {
		t.Errorf("a check saved something: %+v", now)
	}

	// The typed key wins; with none typed, the saved one goes.
	form.APIKey = "typed"
	if _, err := s.Check(ctx, form); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Configure(form); err != nil {
		t.Fatal(err)
	}
	form.APIKey = ""
	if _, err := s.Check(ctx, form); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"", "", "Bearer typed", "Bearer typed"}; !reflect.DeepEqual(auths, want) {
		t.Errorf("keys sent %q, want %q", auths, want)
	}
	if _, err := s.Check(ctx, gui.AssistantSetup{Provider: "deepseek", Model: "deepseek-chat"}); err == nil || !strings.Contains(err.Error(), "API 密钥") {
		t.Errorf("a check with no key for a service that asks for one: %v", err)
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
		if n%2 == 0 {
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

	s := &Assistant{store: st, Pages: func(context.Context, string) (WebPage, error) { return WebPage{}, nil }}
	if _, err := s.Configure(gui.AssistantSetup{APIKey: "sk-test", BaseURL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	var reply strings.Builder
	var tools []string
	var asked []assistant.Ask
	allow := false
	confirm := func(_ context.Context, id string, ask assistant.Ask) assistant.Answer {
		if id != "toolu_2" {
			t.Errorf("call %s asked", id)
		}
		asked = append(asked, ask)
		return assistant.Answer{Yes: allow}
	}
	_, outcome, err := s.Ask(context.Background(), gui.AssistantDoc{Kind: "note", ID: open}, assistant.Thread{}, "还有哪篇提到京都", func(ev assistant.Event) {
		switch ev := ev.(type) {
		case assistant.TextDelta:
			reply.WriteString(ev.Text)
		case assistant.ToolStarted:
			tools = append(tools, ev.Title)
		}
	}, confirm)
	if err != nil || outcome != assistant.Finished || reply.String() != "《读书笔记》提到了京都。" {
		t.Fatalf("reply %q, outcome %v, err %v", reply.String(), outcome, err)
	}
	if len(tools) != 2 || tools[0] != "搜索" {
		t.Errorf("tool calls shown as %q", tools)
	}

	if len(bodies) != 2 {
		t.Fatalf("%d requests, want 2", len(bodies))
	}
	if len(asked) != 1 || asked[0].Kind != assistant.Remove {
		t.Errorf("the removal asked %+v", asked)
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
	for _, want := range []string{"search", "get_note", "create_note", "update_note", "delete_note", pageTool} {
		if !names[want] {
			t.Errorf("the model was not offered %s: %v", want, names)
		}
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
	// A no: the call did not run, and the model is told so.
	if !results[1].IsError || !strings.Contains(results[1].Content[0].Text, "没有允许") {
		t.Errorf("delete_note after a no: %+v", results[1])
	}
	if n, err := st.GetNote(other); err != nil || n == nil || n.DeletedAt != nil {
		t.Errorf("the note the model tried to delete: %+v, %v", n, err)
	}

	// A yes: it runs.
	allow = true
	if _, outcome, err := s.Ask(context.Background(), gui.AssistantDoc{Kind: "note", ID: open}, assistant.Thread{}, "删掉那篇", func(assistant.Event) {}, confirm); err != nil || outcome != assistant.Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if n, err := st.GetNote(other); err != nil || n == nil || n.DeletedAt == nil {
		t.Errorf("the note after a yes: %+v, %v", n, err)
	}
}

// TestToolDetail: what a change would write, as lines a person reads.
func TestToolDetail(t *testing.T) {
	schema := json.RawMessage(`{"properties":{"id":{"description":"笔记 id"},"title":{"description":"标题（可选）"},"content":{"description":"正文，Markdown"},"pinned":{}}}`)
	got := toolDetail(schema, json.RawMessage(`{"id":"n1","title":"京都要点","content":"三天\n清水寺","pinned":true,"folder_id":null}`))
	if want := "标题：京都要点\n正文：三天\n清水寺\npinned：true"; got != want {
		t.Errorf("detail %q, want %q", got, want)
	}
}

// TestPageTool: an address the person gave opens; one the model made up
// asks them first, and a no does not open it. Only web addresses open, and
// a long page is cut.
func TestPageTool(t *testing.T) {
	var opened []string
	tools := assistantTools{
		given: "看下这条 https://example.com/a?x=1 讲了什么",
		pages: func(_ context.Context, address string) (WebPage, error) {
			opened = append(opened, address)
			if address == "https://example.com/long" {
				return WebPage{URL: address, Title: "长", Text: strings.Repeat("字", maxPageText+5)}, nil
			}
			if address == "https://example.com/empty" {
				return WebPage{URL: address}, nil
			}
			return WebPage{URL: address + "#end", Title: "例子", Text: " 正文 "}, nil
		},
	}
	var asked []assistant.Ask
	allow := false
	confirm := func(ask assistant.Ask) assistant.Answer {
		asked = append(asked, ask)
		return assistant.Answer{Yes: allow}
	}
	call := func(address string) (string, bool) {
		input, _ := json.Marshal(map[string]string{"url": address})
		return tools.Call(context.Background(), pageTool, input, confirm)
	}

	if text, isError := call("https://example.com/a?x=1"); isError || text != "网页：https://example.com/a?x=1#end\n标题：例子\n\n正文" || len(asked) != 0 {
		t.Errorf("the person's address: %q, error %v, asked %+v", text, isError, asked)
	}
	if text, isError := call("https://example.com/a?x=1&note=secret"); !isError || !strings.Contains(text, "没有允许") {
		t.Errorf("an address of the model's after a no: %q, error %v", text, isError)
	}
	if want := []assistant.Ask{{Kind: assistant.Open, Detail: "https://example.com/a?x=1&note=secret"}}; !reflect.DeepEqual(asked, want) {
		t.Errorf("asked %+v, want %+v", asked, want)
	}
	if len(opened) != 1 {
		t.Errorf("opened %q", opened)
	}
	// Written without the scheme, it is still theirs.
	tools.given = "example.com/b 写了什么"
	if _, isError := call("https://example.com/b/"); isError || len(asked) != 1 {
		t.Errorf("an address written bare: error %v, asked %+v", isError, asked)
	}
	allow = true
	if text, isError := call("https://example.com/long"); isError || !strings.Contains(text, "只读了前") || len([]rune(text)) > maxPageText+100 {
		t.Errorf("a long page after a yes: error %v, %d characters", isError, len([]rune(text)))
	}
	if _, isError := call("https://example.com/empty"); !isError {
		t.Error("a page without text is not an error")
	}
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "example.com", ""} {
		before := len(opened)
		if _, isError := call(bad); !isError || len(opened) != before {
			t.Errorf("%q opened", bad)
		}
	}
}

// TestNewNoteFolder: a new note asks where it goes. The person's pick is
// where it goes, over the folder the call named; a notebook without
// folders has nothing to pick.
func TestNewNoteFolder(t *testing.T) {
	assistantEnv(t)
	st, err := store.OpenIn(currentEnv.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tools := notebookTools{srv: mcptools.New(st, mcptools.Options{}), st: st}
	var asked []assistant.Ask
	pick := ""
	confirm := func(ask assistant.Ask) assistant.Answer {
		asked = append(asked, ask)
		return assistant.Answer{Yes: true, Picked: pick}
	}
	create := func(title, folder string) *store.Note {
		t.Helper()
		args := map[string]string{"title": title}
		if folder != "" {
			args["folder_id"] = folder
		}
		input, _ := json.Marshal(args)
		text, isError := tools.Call(context.Background(), "create_note", input, confirm)
		if isError {
			t.Fatalf("create_note: %s", text)
		}
		var made struct{ ID string }
		if err := json.Unmarshal([]byte(text), &made); err != nil || made.ID == "" {
			t.Fatalf("create_note answered %q", text)
		}
		n, err := st.GetNote(made.ID)
		if err != nil || n == nil {
			t.Fatalf("the new note: %v", err)
		}
		return n
	}

	if n := create("没有文件夹", ""); n.FolderID != nil || asked[0].Choice != nil {
		t.Errorf("a notebook without folders: note in %v, asked %+v", n.FolderID, asked[0].Choice)
	}

	work, _ := st.CreateFolder("工作", nil)
	plan, _ := st.CreateFolder("计划", &work)
	want := &assistant.Choice{Label: "文件夹", Options: []assistant.Option{
		{Value: "", Label: "未归档"}, {Value: work, Label: "工作"}, {Value: plan, Label: "计划", Depth: 1},
	}}
	pick = plan
	if n := create("选了文件夹", ""); n.FolderID == nil || *n.FolderID != plan {
		t.Errorf("the note went to %v, want the folder picked", n.FolderID)
	}
	if !reflect.DeepEqual(asked[1].Choice, want) {
		t.Errorf("the choice %+v, want %+v", asked[1].Choice, want)
	}

	// The call names a folder: the choice starts there, and the pick wins.
	pick = ""
	if n := create("改成不放", work); n.FolderID != nil {
		t.Errorf("the note went to %v, want no folder", *n.FolderID)
	}
	want.Picked, want.Named = work, true
	if !reflect.DeepEqual(asked[2].Choice, want) {
		t.Errorf("the choice of a call that names a folder %+v, want %+v", asked[2].Choice, want)
	}
	// A folder that is not there is no folder named.
	if n := create("乱填的文件夹", "nope"); n.FolderID != nil || asked[3].Choice.Named {
		t.Errorf("a folder that is not there: note in %v, choice %+v", n.FolderID, asked[3].Choice)
	}
}

// TestSessions: a conversation is kept as a file and read back; a save
// older than what is kept is dropped, and one that was deleted stays gone.
func TestSessions(t *testing.T) {
	assistantEnv(t)
	s := &Assistant{}
	if got, err := s.Sessions(); err != nil || len(got) != 0 {
		t.Fatalf("before any: %+v, %v", got, err)
	}
	one := gui.AssistantSession{
		ID: "20261207t080000-ab12cd", Doc: gui.AssistantDoc{Kind: "note", ID: "n1"}, Title: "京都行程", Updated: 2000,
		Turns: []gui.AssistantTurn{{Ask: "总结", State: "done", Parts: []gui.AssistantPart{
			{Tool: "search", Line: "搜索「京都」"}, {Text: "三天的行程。"},
		}}},
	}
	two := gui.AssistantSession{ID: "20261207t090000-ef34ab", Doc: gui.AssistantDoc{Kind: "journal", Date: "2026-12-07"}, Title: "12月7日", Updated: 3000}
	for _, x := range []gui.AssistantSession{one, two} {
		if err := s.SaveSession(x); err != nil {
			t.Fatal(err)
		}
	}
	older := one
	older.Updated, older.Title = 1000, "旧的"
	if err := s.SaveSession(older); err != nil {
		t.Fatal(err)
	}
	// Read by a service that starts afresh, as after a restart.
	got, err := (&Assistant{}).Sessions()
	if err != nil || len(got) != 2 {
		t.Fatalf("read back %+v, %v", got, err)
	}
	if got[0].ID != one.ID {
		got[0], got[1] = got[1], got[0]
	}
	if !reflect.DeepEqual(got, []gui.AssistantSession{one, two}) {
		t.Errorf("read back %+v", got)
	}
	if info, err := os.Stat(filepath.Join(currentEnv.DataDir, "assistant-sessions", one.ID+".json")); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file: %v, %v", info, err)
	}

	other := filepath.Join(currentEnv.DataDir, "other.json")
	if err := os.WriteFile(other, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSessions([]string{one.ID, "../other", "nope-nope"}); err != nil {
		t.Fatal(err)
	}
	// A save that was on its way does not bring it back.
	one.Updated = 5000
	if err := s.SaveSession(one); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Sessions(); len(got) != 1 || got[0].ID != two.ID {
		t.Errorf("after deleting one: %+v", got)
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("an id that is no id reached another file")
	}
	if err := s.SaveSession(gui.AssistantSession{ID: "../x"}); err == nil {
		t.Error("saved under an id that is no id")
	}
}

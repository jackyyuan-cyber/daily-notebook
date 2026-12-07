package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// These tests run the loop on the Chat protocol against a server that
// streams Chat Completions as OpenAI and its look-alikes do.

// chatSeen is a request as the service got it.
type chatSeen struct {
	path, auth string
	body       chatRequest
	raw        map[string]json.RawMessage
}

type chatService struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []chatSeen
}

func newChatService(t *testing.T, reply func(n int, w http.ResponseWriter, r *http.Request)) *chatService {
	s := &chatService{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		seen := chatSeen{path: r.URL.Path, auth: r.Header.Get("Authorization")}
		if len(data) > 0 {
			if err := json.Unmarshal(data, &seen.body); err != nil {
				t.Errorf("request body: %v", err)
			}
			_ = json.Unmarshal(data, &seen.raw)
		}
		s.mu.Lock()
		n := len(s.reqs)
		s.reqs = append(s.reqs, seen)
		s.mu.Unlock()
		reply(n, w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *chatService) requests() []chatSeen {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]chatSeen(nil), s.reqs...)
}

func (s *chatService) config() Config {
	return Config{Protocol: Chat, APIKey: "sk-chat", BaseURL: s.srv.URL + "/v1", Model: "deep-1"}
}

// chatStream writes a reply's chunks.
type chatStream struct{ w http.ResponseWriter }

func startChat(w http.ResponseWriter) chatStream {
	w.Header().Set("Content-Type", "text/event-stream")
	return chatStream{w}
}

func (s chatStream) data(payload string) {
	fmt.Fprintf(s.w, "data: %s\n\n", payload)
	s.w.(http.Flusher).Flush()
}

func (s chatStream) delta(delta string) {
	s.data(`{"model":"deep-1-0711","choices":[{"index":0,"delta":` + delta + `,"finish_reason":null}]}`)
}

func (s chatStream) text(pieces ...string) {
	for _, p := range pieces {
		s.delta(`{"content":` + quote(p) + `}`)
	}
}

func (s chatStream) finish(reason string) {
	s.data(`{"model":"deep-1-0711","choices":[{"index":0,"delta":{},"finish_reason":` + quote(reason) + `}]}`)
	s.data("[DONE]")
}

func reasonOf(t *testing.T, err error) Reason {
	t.Helper()
	var failed *Error
	if !errors.As(err, &failed) {
		t.Fatalf("error %v, want an *Error", err)
	}
	return failed.Reason
}

// TestChatReplyStreams: the reply comes piece by piece, and the request is
// what a Chat Completions service takes.
func TestChatReplyStreams(t *testing.T) {
	svc := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.delta(`{"role":"assistant","content":null}`)
		s.text("这篇笔记", "讲的是京都。")
		s.finish("stop")
	})
	cfg := svc.config()
	cfg.Instructions = "回答用列表"
	var events []Event
	_, outcome, err := New(cfg, &notebook{}).Run(context.Background(),
		Turn{Note: "# 京都行程", Today: "2026-12-07", Ask: "总结"}, collect(&events))
	if err != nil || outcome != Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if want := []Event{TextDelta{"这篇笔记"}, TextDelta{"讲的是京都。"}}; !reflect.DeepEqual(events, want) {
		t.Errorf("events %#v, want %#v", events, want)
	}
	req := svc.requests()[0]
	if req.path != "/v1/chat/completions" || req.auth != "Bearer sk-chat" {
		t.Errorf("sent to %s as %q", req.path, req.auth)
	}
	if req.body.Model != "deep-1" || !req.body.Stream {
		t.Errorf("model %q, stream %v", req.body.Model, req.body.Stream)
	}
	for _, field := range []string{"max_tokens", "max_completion_tokens", "reasoning_effort"} {
		if _, sent := req.raw[field]; sent {
			t.Errorf("the request carries %s, which not every service takes", field)
		}
	}
	msgs := req.body.Messages
	if len(msgs) != 2 || msgs[0].Role != "system" || msgs[1].Role != "user" {
		t.Fatalf("messages %+v, want the system prompt and the question", msgs)
	}
	if !strings.HasPrefix(msgs[0].Content, systemPrompt) || !strings.HasSuffix(msgs[0].Content, "回答用列表") {
		t.Errorf("system prompt %q, want the assistant's then the person's", msgs[0].Content)
	}
	if want := "今天是 2026-12-07。\n\n<open_note>\n# 京都行程\n</open_note>\n\n总结"; msgs[1].Content != want {
		t.Errorf("question %q, want %q", msgs[1].Content, want)
	}
	if len(req.body.Tools) != 2 || req.body.Tools[0].Type != "function" || req.body.Tools[0].Function.Name != "search" ||
		!strings.Contains(string(req.body.Tools[0].Function.Parameters), `"query"`) {
		t.Errorf("tools %+v, want the notebook's as functions with their schemas", req.body.Tools)
	}
}

// TestChatEffort: the effort goes only when the settings name one.
func TestChatEffort(t *testing.T) {
	svc := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("好")
		s.finish("stop")
	})
	cfg := svc.config()
	cfg.Effort = "high"
	if _, _, err := New(cfg, &notebook{}).Run(context.Background(), Turn{Ask: "问"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if got := svc.requests()[0].body.ReasoningEffort; got != "high" {
		t.Errorf("reasoning_effort %q, want high", got)
	}
}

// TestChatToolCalls: a call streamed in pieces runs with its whole input,
// and its result goes back under the call's id.
func TestChatToolCalls(t *testing.T) {
	svc := newChatService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		if n == 0 {
			s.text("我查一下。")
			s.delta(`{"tool_calls":[{"index":0,"id":"call_a","type":"function","function":{"name":"search","arguments":""}}]}`)
			s.delta(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"query\":"}}]}`)
			s.delta(`{"tool_calls":[{"index":0,"function":{"arguments":"\"京都\"}"}}]}`)
			s.delta(`{"tool_calls":[{"index":1,"id":"call_b","type":"function","function":{"name":"get_note","arguments":"{\"id\":\"n1\"}"}}]}`)
			s.finish("tool_calls")
			return
		}
		s.text("去年也去过京都。")
		s.finish("stop")
	})
	nb := &notebook{answer: func(name string, _ json.RawMessage) (string, bool) {
		if name == "get_note" {
			return "没有这篇笔记", true
		}
		return `{"results":["去年的京都"]}`, false
	}}
	var events []Event
	_, outcome, err := New(svc.config(), nb).Run(context.Background(), Turn{Ask: "以前去过吗"}, collect(&events))
	if err != nil || outcome != Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if want := []string{`search {"query":"京都"}`, `get_note {"id":"n1"}`}; !reflect.DeepEqual(nb.calls, want) {
		t.Errorf("ran %v, want %v", nb.calls, want)
	}
	want := []Event{
		TextDelta{"我查一下。"},
		ToolStarted{ID: "call_a", Name: "search", Title: "搜索", Input: json.RawMessage(`{"query":"京都"}`)},
		ToolFinished{ID: "call_a"},
		ToolStarted{ID: "call_b", Name: "get_note", Title: "读取笔记", Input: json.RawMessage(`{"id":"n1"}`)},
		ToolFinished{ID: "call_b", IsError: true},
		TextDelta{"去年也去过京都。"},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %#v, want %#v", events, want)
	}
	reqs := svc.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(reqs))
	}
	msgs := reqs[1].body.Messages
	if len(msgs) != 5 {
		t.Fatalf("second request has %d messages, want system, question, reply and two results", len(msgs))
	}
	if a := msgs[2]; a.Role != "assistant" || a.Content != "我查一下。" || len(a.ToolCalls) != 2 ||
		a.ToolCalls[0].ID != "call_a" || a.ToolCalls[0].Type != "function" || a.ToolCalls[0].Function.Arguments != `{"query":"京都"}` {
		t.Errorf("the reply went back as %+v", a)
	}
	if r := msgs[3]; r.Role != "tool" || r.ToolCallID != "call_a" || r.Content != `{"results":["去年的京都"]}` {
		t.Errorf("first result %+v", r)
	}
	if r := msgs[4]; r.Role != "tool" || r.ToolCallID != "call_b" || r.Content != "没有这篇笔记" {
		t.Errorf("second result %+v", r)
	}
	if !reflect.DeepEqual(reqs[1].body.Messages[:2], reqs[0].body.Messages) {
		t.Error("the second request does not start with the first's messages")
	}
}

// TestChatLenient: a service that numbers no call, gives none an id, ends
// the reply with "stop" and garbles an input still gets its tools run.
func TestChatLenient(t *testing.T) {
	svc := newChatService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		if n == 0 {
			s.delta(`{"tool_calls":[{"function":{"name":"search","arguments":"{\"query\":\"茶\""}}]}`)
			s.finish("stop")
			return
		}
		s.text("好")
		s.finish("stop")
	})
	nb := &notebook{}
	if _, _, err := New(svc.config(), nb).Run(context.Background(), Turn{Ask: "问"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if want := []string{`search {}`}; !reflect.DeepEqual(nb.calls, want) {
		t.Errorf("ran %v, want %v", nb.calls, want)
	}
	msgs := svc.requests()[1].body.Messages
	call, result := msgs[2].ToolCalls[0], msgs[3]
	if call.ID == "" || call.ID != result.ToolCallID || call.Function.Arguments != "{}" {
		t.Errorf("call %+v, result %+v: want one made-up id on both and an input that is JSON", call, result)
	}
}

// TestChatTurnsFollow: the second turn's request starts with the first
// turn as it was sent, and the note comes again only when it changed.
func TestChatTurnsFollow(t *testing.T) {
	svc := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("答")
		s.finish("stop")
	})
	client := New(svc.config(), &notebook{})
	ctx := context.Background()
	th, _, err := client.Run(ctx, Turn{Note: "甲", Today: "2026-12-07", Ask: "一"}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	th, _, err = client.Run(ctx, Turn{Thread: th, Note: "甲", Today: "2026-12-07", Ask: "二"}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = client.Run(ctx, Turn{Thread: th, Note: "乙", Today: "2026-12-07", Ask: "三"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	reqs := svc.requests()
	second, third := reqs[1].body.Messages, reqs[2].body.Messages
	if !reflect.DeepEqual(second[:2], reqs[0].body.Messages) || second[2].Content != "答" {
		t.Errorf("second request %+v does not start with the first turn", second)
	}
	if got := second[3].Content; got != "二" {
		t.Errorf("second question %q, want it alone: the note did not change", got)
	}
	if got := third[5].Content; !strings.Contains(got, "<open_note>\n乙\n</open_note>") || !strings.HasSuffix(got, "三") {
		t.Errorf("third question %q, want the changed note before it", got)
	}
}

// TestChatEnds: how a reply that does not finish, or a request the service
// turns down, reaches the caller.
func TestChatEnds(t *testing.T) {
	ask := func(reply func(w http.ResponseWriter)) (Thread, Outcome, error) {
		svc := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) { reply(w) })
		return New(svc.config(), &notebook{}).Run(context.Background(), Turn{Ask: "问"}, func(Event) {})
	}
	refuse := func(status int, body string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, body)
		}
	}
	for name, c := range map[string]struct {
		reply   func(http.ResponseWriter)
		outcome Outcome
		reason  Reason // when the turn fails
		fails   bool
		detail  string
	}{
		"length":         {reply: func(w http.ResponseWriter) { s := startChat(w); s.text("写到"); s.finish("length") }, outcome: Cut},
		"content filter": {reply: func(w http.ResponseWriter) { s := startChat(w); s.finish("content_filter") }, outcome: Refused},
		"closed early":   {reply: func(w http.ResponseWriter) { startChat(w).text("写到") }, fails: true, reason: Network},
		"no finish":      {reply: func(w http.ResponseWriter) { s := startChat(w); s.text("好"); s.data("[DONE]") }, outcome: Finished},
		"401":            {reply: refuse(401, `{"error":{"message":"Incorrect API key","type":"invalid_request_error","code":"invalid_api_key"}}`), fails: true, reason: KeyRejected},
		"404":            {reply: refuse(404, `{"error":{"message":"no such model"}}`), fails: true, reason: NotFound},
		"429":            {reply: refuse(429, `{"error":{"message":"slow down"}}`), fails: true, reason: RateLimited},
		"503":            {reply: refuse(503, `busy`), fails: true, reason: Overloaded},
		"400":            {reply: refuse(400, `{"error":{"message":"deep-1 does not support tools","code":400}}`), fails: true, reason: Other, detail: "deep-1 does not support tools"},
		"too long":       {reply: refuse(400, `{"error":{"message":"too many tokens","code":"context_length_exceeded"}}`), fails: true, reason: ContextFull},
		"in the stream": {reply: func(w http.ResponseWriter) {
			s := startChat(w)
			s.data(`{"error":{"message":"upstream gave up","type":"server_error"}}`)
		}, fails: true, reason: Other, detail: "upstream gave up"},
	} {
		thread, outcome, err := ask(c.reply)
		if !c.fails {
			if err != nil || outcome != c.outcome {
				t.Errorf("%s: outcome %v, err %v, want outcome %v", name, outcome, err, c.outcome)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: no error", name)
			continue
		}
		var failed *Error
		if !errors.As(err, &failed) || failed.Reason != c.reason || failed.Detail != c.detail {
			t.Errorf("%s: error %#v, want reason %v, detail %q", name, err, c.reason, c.detail)
		}
		if !reflect.DeepEqual(thread, Thread{}) {
			t.Errorf("%s: the thread kept the turn", name)
		}
	}
}

// TestChatWithoutKey: a service on this machine asks for no key.
func TestChatWithoutKey(t *testing.T) {
	svc := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("好")
		s.finish("stop")
	})
	cfg := svc.config()
	cfg.APIKey = ""
	if _, _, err := New(cfg, &notebook{}).Run(context.Background(), Turn{Ask: "问"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	if auth := svc.requests()[0].auth; auth != "" {
		t.Errorf("sent Authorization %q without a key", auth)
	}
}

// TestAnotherModelKeepsTheConversation: a thread from one service goes on
// at another as its questions and answers in plain words, with the note
// sent again, since the new model has not read it.
func TestAnotherModelKeepsTheConversation(t *testing.T) {
	claude := newService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		if n == 0 {
			s.thinking("想一想", "sig")
			s.toolUse("toolu_1", "search", `{"query":"京都"}`)
			s.stop("tool_use")
			return
		}
		s.text("去过一次。")
		s.stop("end_turn")
	})
	chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("是去年秋天。")
		s.finish("stop")
	})
	ctx := context.Background()
	th, _, err := claude.client(&notebook{}).Run(ctx, Turn{Note: "# 京都", Today: "2026-12-07", Ask: "以前去过吗"}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	th, _, err = New(chat.config(), &notebook{}).Run(ctx, Turn{Thread: th, Note: "# 京都", Today: "2026-12-07", Ask: "哪一年"}, func(Event) {})
	if err != nil {
		t.Fatal(err)
	}
	msgs := chat.requests()[0].body.Messages
	if len(msgs) != 4 {
		t.Fatalf("the other service got %d messages, want system, the first turn's two and the question", len(msgs))
	}
	if msgs[1].Role != "user" || msgs[1].Content != "以前去过吗" || msgs[2].Role != "assistant" || msgs[2].Content != "去过一次。" || len(msgs[2].ToolCalls) != 0 {
		t.Errorf("the first turn went as %+v, %+v", msgs[1], msgs[2])
	}
	if !strings.Contains(msgs[3].Content, "<open_note>\n# 京都\n</open_note>") || !strings.HasSuffix(msgs[3].Content, "哪一年") {
		t.Errorf("the question went as %q, want the note before it", msgs[3].Content)
	}

	// And back, on another Claude model: both turns in words, no tool call
	// or thinking of the first model's.
	back := New(Config{APIKey: "sk-test", BaseURL: claude.srv.URL, Model: "claude-sonnet-5-5"}, &notebook{})
	if _, _, err := back.Run(ctx, Turn{Thread: th, Note: "# 京都", Today: "2026-12-07", Ask: "还想去吗"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	reqs := claude.requests()
	last := reqs[len(reqs)-1]
	if last.Model != "claude-sonnet-5-5" || len(last.Messages) != 5 {
		t.Fatalf("model %q with %d messages, want two turns and the question", last.Model, len(last.Messages))
	}
	var words []string
	for _, m := range last.Messages[:4] {
		for _, b := range m.blocks(t) {
			if b.Type != "text" {
				t.Errorf("a %s block of another model went back", b.Type)
			}
			words = append(words, b.Text)
		}
	}
	if want := []string{"以前去过吗", "去过一次。", "哪一年", "是去年秋天。"}; !reflect.DeepEqual(words, want) {
		t.Errorf("the conversation went as %q, want %q", words, want)
	}
}

// TestCheck: a check is a turn's request asking for one word, and says
// what a turn would.
func TestCheck(t *testing.T) {
	ctx := context.Background()
	claude := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		s.text("OK")
		s.stop("end_turn")
	})
	cfg := Config{APIKey: "sk-test", BaseURL: claude.srv.URL, Effort: "low", Instructions: "简短"}
	got, err := New(cfg, &notebook{}).Check(ctx)
	if err != nil || got.Model != "claude-opus-5-5" {
		t.Fatalf("checked %+v, err %v", got, err)
	}
	req := claude.requests()[0]
	if req.MaxTokens > 64 || len(req.Tools) != 2 || req.OutputConfig.Effort != "low" || !strings.HasSuffix(req.System[0].Text, "简短") {
		t.Errorf("the check sent max_tokens %d, %d tools, effort %q: want a turn's request, short", req.MaxTokens, len(req.Tools), req.OutputConfig.Effort)
	}

	chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("OK")
		s.finish("stop")
	})
	got, err = New(chat.config(), &notebook{}).Check(ctx)
	if err != nil || got.Model != "deep-1-0711" {
		t.Errorf("checked %+v, err %v, want the model as the service names it", got, err)
	}
	if req := chat.requests()[0]; req.path != "/v1/chat/completions" || len(req.body.Tools) != 2 {
		t.Errorf("the check went to %s with %d tools", req.path, len(req.body.Tools))
	}

	rejected := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(401)
	})
	if _, err := New(rejected.config(), &notebook{}).Check(ctx); reasonOf(t, err) != KeyRejected {
		t.Errorf("a rejected key checked as %v", err)
	}
	if _, err := New(Config{}, &notebook{}).Check(ctx); reasonOf(t, err) != NoKey {
		t.Errorf("no key checked as %v", err)
	}
	down := chat.config()
	down.BaseURL = "http://127.0.0.1:1/v1"
	if _, err := New(down, &notebook{}).Check(ctx); reasonOf(t, err) != Network {
		t.Errorf("an address nobody listens at checked as %v", err)
	}
}

// TestModels: both protocols list the service's models, sorted.
func TestModels(t *testing.T) {
	ctx := context.Background()
	chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"object":"list","data":[{"id":"deep-2","object":"model"},{"id":"deep-1","object":"model"}]}`)
	})
	// The address as some paste it, with the endpoint on it.
	cfg := chat.config()
	cfg.BaseURL += "/chat/completions/"
	got, err := New(cfg, &notebook{}).Models(ctx)
	if want := []string{"deep-1", "deep-2"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("models %v, err %v, want %v", got, err, want)
	}
	if req := chat.requests()[0]; req.path != "/v1/models" || req.auth != "Bearer sk-chat" {
		t.Errorf("asked %s as %q", req.path, req.auth)
	}

	claude := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"data":[{"id":"claude-sonnet-5-5","type":"model","display_name":"Sonnet","created_at":"2026-01-01T00:00:00Z"},{"id":"claude-opus-5-5","type":"model","display_name":"Opus","created_at":"2026-01-01T00:00:00Z"}],"has_more":false,"first_id":"claude-sonnet-5-5","last_id":"claude-opus-5-5"}`)
	}))
	defer claude.Close()
	got, err = New(Config{APIKey: "sk-test", BaseURL: claude.URL}, &notebook{}).Models(ctx)
	if want := []string{"claude-opus-5-5", "claude-sonnet-5-5"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("models %v, err %v, want %v", got, err, want)
	}
}

// TestResume: a conversation read back as words goes on: the model gets
// its turns as text, and the open note with the question.
func TestResume(t *testing.T) {
	chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("是去年秋天。")
		s.finish("stop")
	})
	said := []Exchange{{"以前去过吗", "去过一次。"}, {"一个没答完的问题", ""}}
	th, outcome, err := New(chat.config(), &notebook{}).Run(context.Background(),
		Turn{Thread: Resume(said), Note: "# 京都", Today: "2026-12-07", Ask: "哪一年"}, func(Event) {})
	if err != nil || outcome != Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	msgs := chat.requests()[0].body.Messages
	if len(msgs) != 4 || msgs[1].Content != "以前去过吗" || msgs[2].Role != "assistant" || msgs[2].Content != "去过一次。" {
		t.Fatalf("the model got %+v", msgs)
	}
	if !strings.Contains(msgs[3].Content, "<open_note>\n# 京都\n</open_note>") || !strings.HasSuffix(msgs[3].Content, "哪一年") {
		t.Errorf("the question went as %q, want the note before it", msgs[3].Content)
	}
	if th.said[len(th.said)-1] != (Exchange{"哪一年", "是去年秋天。"}) {
		t.Errorf("the thread ends with %+v", th.said[len(th.said)-1])
	}
}

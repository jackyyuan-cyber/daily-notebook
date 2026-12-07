package assistant

import (
	"bytes"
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
	"time"
)

// These tests run the loop through the real SDK against a server that
// speaks the Messages API's stream of server-sent events.

// request is what the service got: the body, parsed, and the key.
type request struct {
	Model        string            `json:"model"`
	MaxTokens    int               `json:"max_tokens"`
	Stream       bool              `json:"stream"`
	System       []block           `json:"system"`
	Messages     []message         `json:"messages"`
	Tools        []json.RawMessage `json:"tools"`
	OutputConfig struct {
		Effort string `json:"effort"`
	} `json:"output_config"`
	CacheControl struct {
		Type string `json:"type"`
	} `json:"cache_control"`

	raw    map[string]json.RawMessage
	apiKey string
}

type message struct {
	Role    string            `json:"role"`
	Content []json.RawMessage `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Signature string          `json:"signature"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   []block         `json:"content"`
	IsError   bool            `json:"is_error"`
}

func (m message) blocks(t *testing.T) []block {
	t.Helper()
	out := make([]block, len(m.Content))
	for i, raw := range m.Content {
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// service is the fake Messages API: reply answers each request in turn.
type service struct {
	t   *testing.T
	srv *httptest.Server
	// reply writes the answer to the n-th request (from 0).
	reply func(n int, w http.ResponseWriter, r *http.Request)

	mu   sync.Mutex
	reqs []request
}

func newService(t *testing.T, reply func(n int, w http.ResponseWriter, r *http.Request)) *service {
	s := &service{t: t, reply: reply}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		body, _ := io.ReadAll(r.Body)
		req := request{apiKey: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Errorf("request body: %v", err)
		}
		_ = json.Unmarshal(body, &req.raw)
		s.mu.Lock()
		n := len(s.reqs)
		s.reqs = append(s.reqs, req)
		s.mu.Unlock()
		s.reply(n, w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *service) requests() []request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]request(nil), s.reqs...)
}

func (s *service) client(tools Tools) *Client {
	return New(Config{APIKey: "sk-test", BaseURL: s.srv.URL}, tools)
}

// sse writes one reply as the service streams it.
type sse struct {
	w     http.ResponseWriter
	index int
}

func startSSE(w http.ResponseWriter) *sse {
	w.Header().Set("Content-Type", "text/event-stream")
	s := &sse{w: w}
	s.send("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":10,"output_tokens":1}}}`)
	return s
}

func (s *sse) send(event, data string) {
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data)
	s.w.(http.Flusher).Flush()
}

func (s *sse) block(start string, deltas ...string) {
	s.send("content_block_start", fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":%s}`, s.index, start))
	for _, d := range deltas {
		s.send("content_block_delta", fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":%s}`, s.index, d))
	}
	s.send("content_block_stop", fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, s.index))
	s.index++
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// text streams a text block in the given pieces.
func (s *sse) text(pieces ...string) {
	deltas := make([]string, len(pieces))
	for i, p := range pieces {
		deltas[i] = `{"type":"text_delta","text":` + quote(p) + `}`
	}
	s.block(`{"type":"text","text":""}`, deltas...)
}

func (s *sse) thinking(text, signature string) {
	s.block(`{"type":"thinking","thinking":"","signature":""}`,
		`{"type":"thinking_delta","thinking":`+quote(text)+`}`,
		`{"type":"signature_delta","signature":`+quote(signature)+`}`)
}

// toolUse streams a tool call, its input in two pieces as the service
// sends it.
func (s *sse) toolUse(id, name, input string) {
	half := len(input) / 2
	s.block(`{"type":"tool_use","id":`+quote(id)+`,"name":`+quote(name)+`,"input":{}}`,
		`{"type":"input_json_delta","partial_json":`+quote(input[:half])+`}`,
		`{"type":"input_json_delta","partial_json":`+quote(input[half:])+`}`)
}

func (s *sse) stop(reason string) {
	s.send("message_delta", `{"type":"message_delta","delta":{"stop_reason":`+quote(reason)+`,"stop_sequence":null},"usage":{"output_tokens":20}}`)
	s.send("message_stop", `{"type":"message_stop"}`)
}

// notebook is the tools of a test: search and get_note, recording calls.
type notebook struct {
	mu     sync.Mutex
	calls  []string
	answer func(name string, input json.RawMessage) (string, bool)
	// asks says which calls ask the person first, and what.
	asks func(name string) (Ask, bool)
}

func (n *notebook) List() []Tool {
	return []Tool{
		{Name: "search", Title: "搜索", Description: "搜索笔记", InputSchema: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"要搜索的文字"}},"required":["query"],"additionalProperties":false}`)},
		{Name: "get_note", Title: "读取笔记", Description: "读取一篇笔记", InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"],"additionalProperties":false}`)},
	}
}

func (n *notebook) Call(_ context.Context, name string, input json.RawMessage, confirm func(Ask) Answer) (string, bool) {
	if n.asks != nil {
		if ask, asks := n.asks(name); asks && !confirm(ask).Yes {
			return "没有允许", true
		}
	}
	n.mu.Lock()
	n.calls = append(n.calls, name+" "+string(input))
	n.mu.Unlock()
	if n.answer != nil {
		return n.answer(name, input)
	}
	return `{"results":[]}`, false
}

func collect(events *[]Event) func(Event) {
	return func(ev Event) { *events = append(*events, ev) }
}

// TestReplyStreams: the reply comes as TextDelta events, piece by piece,
// and the request is the one the service expects.
func TestReplyStreams(t *testing.T) {
	svc := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		s.text("这篇笔记", "讲的是", "东京的行程。")
		s.stop("end_turn")
	})
	var events []Event
	thread, outcome, err := svc.client(&notebook{}).Run(context.Background(),
		Turn{Note: `{"title":"东京"}`, Today: "2026-12-07", Ask: "总结这篇笔记"}, collect(&events))
	if err != nil || outcome != Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	want := []Event{TextDelta{"这篇笔记"}, TextDelta{"讲的是"}, TextDelta{"东京的行程。"}}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events %#v, want %#v", events, want)
	}
	if reflect.DeepEqual(thread, Thread{}) {
		t.Error("the thread is still a new conversation after a finished turn")
	}

	reqs := svc.requests()
	if len(reqs) != 1 {
		t.Fatalf("%d requests, want 1", len(reqs))
	}
	r := reqs[0]
	if r.apiKey != "sk-test" || r.Model != DefaultModel || r.MaxTokens != 64000 || !r.Stream {
		t.Errorf("key %q, model %q, max_tokens %d, stream %v", r.apiKey, r.Model, r.MaxTokens, r.Stream)
	}
	if r.OutputConfig.Effort != "medium" || r.CacheControl.Type != "ephemeral" {
		t.Errorf("effort %q, cache_control %q", r.OutputConfig.Effort, r.CacheControl.Type)
	}
	for _, field := range []string{"thinking", "temperature", "top_p", "fallbacks"} {
		if _, ok := r.raw[field]; ok {
			t.Errorf("the request sets %s", field)
		}
	}
	// The system prompt is the same in every conversation: the date and
	// the note are in the message.
	if len(r.System) != 1 || strings.Contains(r.System[0].Text, "2026") || strings.Contains(r.System[0].Text, "东京") {
		t.Errorf("system %+v", r.System)
	}
	if len(r.Messages) != 1 || r.Messages[0].Role != "user" {
		t.Fatalf("messages %+v", r.Messages)
	}
	user := r.Messages[0].blocks(t)
	if len(user) != 2 || !strings.Contains(user[0].Text, "2026-12-07") || !strings.Contains(user[0].Text, `{"title":"东京"}`) || user[1].Text != "总结这篇笔记" {
		t.Errorf("the user message: %+v", user)
	}
	// Tools go as the registry wrote them, in its order.
	var names []string
	for i, raw := range r.Tools {
		var tool struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			InputSchema json.RawMessage `json:"input_schema"`
			Eager       *bool           `json:"eager_input_streaming"`
		}
		if err := json.Unmarshal(raw, &tool); err != nil {
			t.Fatal(err)
		}
		names = append(names, tool.Name)
		listed := (&notebook{}).List()[i]
		if !bytes.Equal(tool.InputSchema, listed.InputSchema) || tool.Description != listed.Description || tool.Eager != nil {
			t.Errorf("tool %s went as %s", tool.Name, raw)
		}
	}
	if strings.Join(names, " ") != "search get_note" {
		t.Errorf("tools %v", names)
	}
}

// TestToolCalls: a reply that calls tools runs them with their input, and
// the next request carries the whole reply (its thinking too) and every
// result in one user message; a failed tool is an error result.
func TestToolCalls(t *testing.T) {
	svc := newService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		if n == 0 {
			s.thinking("要查一下别的笔记", "sig-1")
			s.text("我查一下。")
			s.toolUse("toolu_1", "search", `{"query":"东京"}`)
			s.toolUse("toolu_2", "get_note", `{"id":"n-404"}`)
			s.stop("tool_use")
			return
		}
		s.text("找到了一篇。")
		s.stop("end_turn")
	})
	nb := &notebook{answer: func(name string, _ json.RawMessage) (string, bool) {
		if name == "get_note" {
			return "没有这篇笔记", true
		}
		return `{"results":[{"id":"n1","title":"读书笔记"}]}`, false
	}}
	var events []Event
	_, outcome, err := svc.client(nb).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "还有哪些笔记提到东京"}, collect(&events))
	if err != nil || outcome != Finished {
		t.Fatalf("outcome %v, err %v", outcome, err)
	}
	if got := strings.Join(nb.calls, "\n"); got != `search {"query":"东京"}`+"\n"+`get_note {"id":"n-404"}` {
		t.Errorf("tool calls:\n%s", got)
	}
	want := []Event{
		TextDelta{"我查一下。"},
		ToolStarted{ID: "toolu_1", Name: "search", Title: "搜索", Input: json.RawMessage(`{"query":"东京"}`)},
		ToolFinished{ID: "toolu_1"},
		ToolStarted{ID: "toolu_2", Name: "get_note", Title: "读取笔记", Input: json.RawMessage(`{"id":"n-404"}`)},
		ToolFinished{ID: "toolu_2", IsError: true},
		TextDelta{"找到了一篇。"},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events\n got %#v\nwant %#v", events, want)
	}

	reqs := svc.requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests, want 2", len(reqs))
	}
	msgs := reqs[1].Messages
	if len(msgs) != 3 || msgs[0].Role != "user" || msgs[1].Role != "assistant" || msgs[2].Role != "user" {
		t.Fatalf("the second request's messages: %+v", msgs)
	}
	reply := msgs[1].blocks(t)
	if len(reply) != 4 || reply[0].Type != "thinking" || reply[0].Thinking != "要查一下别的笔记" || reply[0].Signature != "sig-1" ||
		reply[1].Text != "我查一下。" || reply[2].Type != "tool_use" || reply[2].ID != "toolu_1" || string(reply[2].Input) != `{"query":"东京"}` ||
		reply[3].ID != "toolu_2" {
		t.Errorf("the reply sent back: %+v", reply)
	}
	results := msgs[2].blocks(t)
	if len(results) != 2 {
		t.Fatalf("results %+v, want both in one message", results)
	}
	if r := results[0]; r.Type != "tool_result" || r.ToolUseID != "toolu_1" || r.IsError || len(r.Content) != 1 || !strings.Contains(r.Content[0].Text, "读书笔记") {
		t.Errorf("the first result: %+v", r)
	}
	if r := results[1]; r.ToolUseID != "toolu_2" || !r.IsError || len(r.Content) != 1 || r.Content[0].Text != "没有这篇笔记" {
		t.Errorf("the failed tool's result: %+v", r)
	}
}

// TestHistoryIsAppendOnly: each request of a conversation starts with the
// messages of the one before, byte for byte, and the note goes again only
// after it changed.
func TestHistoryIsAppendOnly(t *testing.T) {
	svc := newService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		if n == 0 {
			s.thinking("想一想", "sig-1")
			s.toolUse("toolu_1", "search", `{"query":"京都"}`)
			s.stop("tool_use")
			return
		}
		s.text(fmt.Sprintf("回答 %d", n))
		s.stop("end_turn")
	})
	c := svc.client(&notebook{})
	ctx := context.Background()
	ask := func(th Thread, note, q string) Thread {
		t.Helper()
		next, outcome, err := c.Run(ctx, Turn{Thread: th, Note: note, Today: "2026-12-07", Ask: q}, func(Event) {})
		if err != nil || outcome != Finished {
			t.Fatalf("%s: outcome %v, err %v", q, outcome, err)
		}
		return next
	}
	const v1, v2 = `{"markdown":"第一版"}`, `{"markdown":"第二版"}`
	first := ask(Thread{}, v1, "一")
	second := ask(first, v1, "二")
	ask(second, v2, "三")

	reqs := svc.requests()
	if len(reqs) != 4 {
		t.Fatalf("%d requests, want 4", len(reqs))
	}
	for i := 1; i < len(reqs); i++ {
		before, now := reqs[i-1].Messages, reqs[i].Messages
		if len(now) <= len(before) {
			t.Fatalf("request %d has %d messages after %d", i, len(now), len(before))
		}
		for k := range before {
			if !reflect.DeepEqual(before[k], now[k]) {
				t.Errorf("request %d changed message %d:\n was %s\n now %s", i, k, before[k].Content, now[k].Content)
			}
		}
		if !reflect.DeepEqual(reqs[i].Tools, reqs[0].Tools) || !reflect.DeepEqual(reqs[i].System, reqs[0].System) {
			t.Errorf("request %d changed the tools or the system prompt", i)
		}
	}
	last := reqs[3].Messages
	// 一 (with the note), the reply, the tool result, 回答 1, 二, 回答 2, 三.
	if len(last) != 7 {
		t.Fatalf("the last request has %d messages, want 7", len(last))
	}
	if b := last[0].blocks(t); len(b) != 2 || !strings.Contains(b[0].Text, v1) || b[1].Text != "一" {
		t.Errorf("the first question: %+v", b)
	}
	if b := last[4].blocks(t); len(b) != 1 || b[0].Text != "二" {
		t.Errorf("the second question, the note unchanged: %+v", b)
	}
	if b := last[6].blocks(t); len(b) != 2 || !strings.Contains(b[0].Text, v2) || strings.Contains(b[0].Text, v1) || b[1].Text != "三" {
		t.Errorf("the third question, the note changed: %+v", b)
	}
}

// TestCancel: cancelling in the middle of a reply returns promptly with
// the context's error, and the conversation is as it was before the turn.
func TestCancel(t *testing.T) {
	svc := newService(t, func(n int, w http.ResponseWriter, r *http.Request) {
		s := startSSE(w)
		if n > 0 {
			s.text("好")
			s.stop("end_turn")
			return
		}
		s.send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		s.send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"正在写"}}`)
		<-r.Context().Done() // the reply never ends
	})
	c := svc.client(&notebook{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		thread Thread
		err    error
	}
	done := make(chan result, 1)
	var got []Event
	go func() {
		th, _, err := c.Run(ctx, Turn{Today: "2026-12-07", Ask: "写长一点"}, func(ev Event) {
			got = append(got, ev)
			cancel()
		})
		done <- result{th, err}
	}()
	var res result
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after the cancel")
	}
	if !errors.Is(res.err, context.Canceled) {
		t.Errorf("err %v, want context.Canceled", res.err)
	}
	if !reflect.DeepEqual(got, []Event{TextDelta{"正在写"}}) {
		t.Errorf("events before the cancel: %#v", got)
	}
	// The next turn starts the conversation over: the cancelled one left nothing.
	if _, _, err := c.Run(context.Background(), Turn{Thread: res.thread, Today: "2026-12-07", Ask: "再来"}, func(Event) {}); err != nil {
		t.Fatal(err)
	}
	reqs := svc.requests()
	if msgs := reqs[len(reqs)-1].Messages; len(msgs) != 1 {
		t.Errorf("the turn after a cancel sent %d messages, want 1", len(msgs))
	}
}

// TestErrors: what the service refuses comes back as the reason a person
// can act on, and the conversation is as it was.
func TestErrors(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   Reason
	}{
		{401, `{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`, KeyRejected},
		{403, `{"type":"error","error":{"type":"permission_error","message":"no access"}}`, Forbidden},
		{404, `{"type":"error","error":{"type":"not_found_error","message":"model: claude-nope"}}`, NotFound},
		{400, `{"type":"error","error":{"type":"invalid_request_error","message":"bad request"}}`, Other},
	} {
		svc := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(c.status)
			io.WriteString(w, c.body)
		})
		before := Thread{note: "之前"}
		thread, _, err := svc.client(&notebook{}).Run(context.Background(), Turn{Thread: before, Today: "2026-12-07", Ask: "在吗"}, func(Event) {})
		var e *Error
		if !errors.As(err, &e) || e.Reason != c.want {
			t.Errorf("%d: err %v, want reason %v", c.status, err, c.want)
			continue
		}
		if e.Error() == "" || strings.Contains(e.Error(), "anthropic") {
			t.Errorf("%d: message %q", c.status, e.Error())
		}
		if !reflect.DeepEqual(thread, before) {
			t.Errorf("%d: the thread changed", c.status)
		}
		// The key, the model and the address are fixed in the settings.
		if got, want := e.InSettings(), c.status != 400; got != want {
			t.Errorf("%d: InSettings %v, want %v", c.status, got, want)
		}
	}
	// A rejected key says where to fix it.
	if msg := (&Error{Reason: KeyRejected}).Error(); !strings.Contains(msg, "密钥") || !strings.Contains(msg, "设置") {
		t.Errorf("a rejected key reads %q", msg)
	}
}

// TestStreamError: an error the service sends inside a stream is told by
// its type, the status having been 200.
func TestStreamError(t *testing.T) {
	svc := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		s.send("error", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	})
	_, _, err := svc.client(&notebook{}).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "在吗"}, func(Event) {})
	var e *Error
	if !errors.As(err, &e) || e.Reason != Overloaded {
		t.Errorf("err %v, want Overloaded", err)
	}

	// A stream that closes before the reply's end, with no error, is a
	// connection lost, and the half reply is not kept.
	svc = newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		startSSE(w).text("说到一半")
	})
	thread, _, err := svc.client(&notebook{}).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "在吗"}, func(Event) {})
	if !errors.As(err, &e) || e.Reason != Network {
		t.Errorf("a stream closed early: err %v, want Network", err)
	}
	if !reflect.DeepEqual(thread, Thread{}) {
		t.Errorf("a stream closed early: the thread changed")
	}
}

// TestNoKey: without a key nothing is sent.
func TestNoKey(t *testing.T) {
	svc := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) { startSSE(w).stop("end_turn") })
	_, _, err := New(Config{BaseURL: svc.srv.URL}, &notebook{}).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "在吗"}, func(Event) {})
	var e *Error
	if !errors.As(err, &e) || e.Reason != NoKey {
		t.Errorf("err %v, want NoKey", err)
	}
	if n := len(svc.requests()); n != 0 {
		t.Errorf("%d requests without a key", n)
	}
}

// TestCutAndRefused: a reply that hit the token limit, or that the model
// declined, ends the turn with its outcome and runs none of its tools; the
// conversation is as it was.
func TestCutAndRefused(t *testing.T) {
	for reason, want := range map[string]Outcome{"max_tokens": Cut, "refusal": Refused} {
		svc := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			s := startSSE(w)
			s.text("写到一半")
			s.toolUse("toolu_1", "search", `{"query":"东`)
			s.stop(reason)
		})
		nb := &notebook{}
		var events []Event
		thread, outcome, err := svc.client(nb).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "写"}, collect(&events))
		if err != nil || outcome != want {
			t.Errorf("%s: outcome %v, err %v", reason, outcome, err)
		}
		if len(nb.calls) != 0 {
			t.Errorf("%s: ran %v", reason, nb.calls)
		}
		if !reflect.DeepEqual(events, []Event{TextDelta{"写到一半"}}) {
			t.Errorf("%s: events %#v", reason, events)
		}
		if !reflect.DeepEqual(thread, Thread{}) {
			t.Errorf("%s: the thread kept the turn", reason)
		}
	}
}

// TestRunawayStops: a model that only ever calls tools is stopped.
func TestRunawayStops(t *testing.T) {
	svc := newService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		s.toolUse(fmt.Sprintf("toolu_%d", n), "search", `{"query":"再查"}`)
		s.stop("tool_use")
	})
	nb := &notebook{}
	_, _, err := svc.client(nb).Run(context.Background(), Turn{Today: "2026-12-07", Ask: "查"}, func(Event) {})
	var e *Error
	if !errors.As(err, &e) || e.Reason != TooManySteps {
		t.Fatalf("err %v, want TooManySteps", err)
	}
	if len(nb.calls) != 20 {
		t.Errorf("%d tool rounds before stopping, want 20", len(nb.calls))
	}
}

// TestToolAsksFirst: a call that asks reaches the person through the turn's
// Confirm, under the call's id, and runs only on a yes; with nobody to ask,
// the answer is no.
func TestToolAsksFirst(t *testing.T) {
	svc := newService(t, func(n int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		if n%2 == 0 {
			s.toolUse("toolu_w", "search", `{"query":"茶"}`)
			s.stop("tool_use")
			return
		}
		s.text("好")
		s.stop("end_turn")
	})
	type asked struct {
		id  string
		ask Ask
	}
	for _, c := range []struct {
		name    string
		confirm func(*[]asked) func(context.Context, string, Ask) Answer
		runs    bool
	}{
		{"yes", func(got *[]asked) func(context.Context, string, Ask) Answer {
			return func(_ context.Context, id string, ask Ask) Answer {
				*got = append(*got, asked{id, ask})
				return Answer{Yes: true}
			}
		}, true},
		{"no", func(got *[]asked) func(context.Context, string, Ask) Answer {
			return func(_ context.Context, id string, ask Ask) Answer {
				*got = append(*got, asked{id, ask})
				return Answer{}
			}
		}, false},
		{"nobody to ask", func(*[]asked) func(context.Context, string, Ask) Answer { return nil }, false},
	} {
		nb := &notebook{asks: func(string) (Ask, bool) { return Ask{Kind: Remove, Detail: "《茶》"}, true }}
		ran := false
		nb.answer = func(string, json.RawMessage) (string, bool) { ran = true; return "删了", false }
		var got []asked
		var events []Event
		_, outcome, err := svc.client(nb).Run(context.Background(), Turn{Ask: "删掉", Confirm: c.confirm(&got)}, collect(&events))
		if err != nil || outcome != Finished {
			t.Fatalf("%s: outcome %v, err %v", c.name, outcome, err)
		}
		if ran != c.runs {
			t.Errorf("%s: the tool ran: %v", c.name, ran)
		}
		if c.name != "nobody to ask" && !reflect.DeepEqual(got, []asked{{"toolu_w", Ask{Kind: Remove, Detail: "《茶》"}}}) {
			t.Errorf("%s: asked %+v", c.name, got)
		}
		if want := (ToolFinished{ID: "toolu_w", IsError: !c.runs}); !reflect.DeepEqual(events[1], want) {
			t.Errorf("%s: the call ended as %+v, want %+v", c.name, events[1], want)
		}
	}
}

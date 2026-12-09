package assistant

import (
	"context"
	"net/http"
	"testing"
)

// TestComplete: one question outside any conversation, under the caller's
// own system prompt and with no tools, on both protocols.
func TestComplete(t *testing.T) {
	claude := newService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startSSE(w)
		s.text(`[{"i":0,`, `"c":"bill"}]`)
		s.stop("end_turn")
	})
	got, err := New(Config{APIKey: "sk-test", BaseURL: claude.srv.URL, System: "给邮件分类", Effort: "low", Instructions: "不该出现"}, NoTools{}).
		Complete(context.Background(), "0. 信用卡账单")
	if err != nil || got != `[{"i":0,"c":"bill"}]` {
		t.Fatalf("claude: %q, %v", got, err)
	}
	r := claude.requests()[0]
	if len(r.System) != 1 || r.System[0].Text != "给邮件分类" {
		t.Errorf("claude system %+v, want the caller's alone", r.System)
	}
	if _, sent := r.raw["tools"]; sent {
		t.Errorf("claude request carries tools: %s", r.raw["tools"])
	}
	if r.OutputConfig.Effort != "low" || len(r.Messages) != 1 {
		t.Errorf("claude effort %q, %d messages", r.OutputConfig.Effort, len(r.Messages))
	}

	chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
		s := startChat(w)
		s.text("[]")
		s.finish("stop")
	})
	cfg := chat.config()
	cfg.System = "给邮件分类"
	got, err = New(cfg, NoTools{}).Complete(context.Background(), "0. 信用卡账单")
	if err != nil || got != "[]" {
		t.Fatalf("chat: %q, %v", got, err)
	}
	cr := chat.requests()[0]
	if _, sent := cr.raw["tools"]; sent {
		t.Errorf("chat request carries tools: %s", cr.raw["tools"])
	}
	if msgs := cr.body.Messages; len(msgs) != 2 || msgs[0].Content != "给邮件分类" || msgs[1].Content != "0. 信用卡账单" {
		t.Errorf("chat messages %+v", msgs)
	}
}

// TestCompleteFails: a reply that is not whole is an error, never half an answer.
func TestCompleteFails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		finish string
		text   string
		want   Reason
	}{
		{"cut", "length", `[{"i":0`, Other},
		{"refused", "content_filter", "", Other},
		{"empty", "stop", "  ", Other},
	} {
		chat := newChatService(t, func(_ int, w http.ResponseWriter, _ *http.Request) {
			s := startChat(w)
			if tc.text != "" {
				s.text(tc.text)
			}
			s.finish(tc.finish)
		})
		cfg := chat.config()
		cfg.System = "x"
		got, err := New(cfg, NoTools{}).Complete(context.Background(), "q")
		if err == nil || got != "" {
			t.Errorf("%s: %q, %v", tc.name, got, err)
			continue
		}
		if r := reasonOf(t, err); r != tc.want {
			t.Errorf("%s: reason %v", tc.name, r)
		}
	}
	// No key on the Claude protocol: nothing is sent.
	if _, err := New(Config{System: "x"}, NoTools{}).Complete(context.Background(), "q"); reasonOf(t, err) != NoKey {
		t.Errorf("no key: %v", err)
	}
}

package gui

import (
	"context"
	"errors"
	"sync"
	"testing"

	"daily-notebook/internal/assistant"

	"github.com/egoist/mygo/ui"
)

// fakeAssistant is the assistant service with a model the test plays: each
// question arrives on turns, where the test streams its reply and ends it.
type fakeAssistant struct {
	mu     sync.Mutex
	st     AssistantStatus
	setups []AssistantSetup
	turns  chan *fakeTurn
}

// fakeTurn is one question the panel asked.
type fakeTurn struct {
	doc    AssistantDoc
	ask    string
	thread assistant.Thread
	ctx    context.Context
	// emit reports an event to the panel, from the test's own goroutine.
	emit func(assistant.Event)
	end  chan fakeEnd
}

type fakeEnd struct {
	outcome assistant.Outcome
	err     error
}

func newFakeAssistant(configured bool) *fakeAssistant {
	return &fakeAssistant{
		st:    AssistantStatus{Ready: true, Configured: configured, Model: assistant.DefaultModel},
		turns: make(chan *fakeTurn, 8),
	}
}

func (f *fakeAssistant) Status() AssistantStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.st
}

func (f *fakeAssistant) Configure(in AssistantSetup) (AssistantStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if in.APIKey == "bad" {
		return AssistantStatus{}, errors.New("保存密钥到钥匙串失败")
	}
	f.setups = append(f.setups, in)
	f.st.Configured = f.st.Configured || in.APIKey != ""
	f.st.Model, f.st.BaseURL = in.Model, in.BaseURL
	if in.Model == "" {
		f.st.Model = assistant.DefaultModel
	}
	return f.st, nil
}

func (f *fakeAssistant) RemoveKey() (AssistantStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.st.Configured = false
	return f.st, nil
}

func (f *fakeAssistant) Ask(ctx context.Context, doc AssistantDoc, thread assistant.Thread, ask string, emit func(assistant.Event)) (assistant.Thread, assistant.Outcome, error) {
	t := &fakeTurn{doc: doc, ask: ask, thread: thread, ctx: ctx, emit: emit, end: make(chan fakeEnd, 1)}
	f.turns <- t
	select {
	case e := <-t.end:
		return thread, e.outcome, e.err
	case <-ctx.Done():
		return thread, 0, ctx.Err()
	}
}

// newAssistantApp is a test app whose assistant service is f (nil for none).
func newAssistantApp(t *testing.T, theme string, f *fakeAssistant) *App {
	t.Helper()
	a := newTestApp(t, theme)
	a.Svc.Get = func(name string) any {
		if name == "assistant" && f != nil {
			return f
		}
		return nil
	}
	return a
}

// TestAssistantSettings: Settings → AI 助手 saves the key, the model and
// the address, says what leaves this Mac, and removes the key.
func TestAssistantSettings(t *testing.T) {
	f := newFakeAssistant(false)
	a := newAssistantApp(t, "light", f)
	tt := newTester(a)
	a.Settings = "assistant"
	tt.Frame()
	if !tt.HasText("提问时，打开的笔记和助手查阅的其他内容会发送到模型服务。密钥只存在本机钥匙串") {
		t.Errorf("no line about what is sent: %q", tt.Texts())
	}
	if tt.HasText("移除密钥") {
		t.Error("offers to remove a key there is none of")
	}
	settle(tt)
	snapshot(t, tt, "settings-assistant-light")

	typeIn(t, tt, "API 密钥", "bad")
	click(t, tt, "保存")
	waitFor(t, tt, "the error", func() bool { return tt.HasText("保存密钥到钥匙串失败") })

	clickRole(t, tt, ui.RoleTextField, "API 密钥")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("sk-ant-test")
	typeIn(t, tt, "API 地址", "https://gateway.example.com")
	click(t, tt, "保存")
	waitFor(t, tt, "saved", func() bool { return f.Status().Configured && tt.HasText("移除密钥") })
	f.mu.Lock()
	got := f.setups[len(f.setups)-1]
	f.mu.Unlock()
	if want := (AssistantSetup{APIKey: "sk-ant-test", Model: assistant.DefaultModel, BaseURL: "https://gateway.example.com"}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}
	// The key is not shown again, and is never among the texts.
	for _, text := range tt.Texts() {
		if text == "sk-ant-test" {
			t.Error("the key shows after saving")
		}
	}

	click(t, tt, "移除密钥")
	click(t, tt, "移除")
	waitFor(t, tt, "removed", func() bool { return !f.Status().Configured && tt.HasText("已移除密钥") })
	if _, ok := tt.AccessByRole(ui.RoleButton, "移除密钥"); ok {
		t.Error("still offers to remove the key")
	}
}

// TestAssistantSettingsUnavailable: without the service the page says so.
func TestAssistantSettingsUnavailable(t *testing.T) {
	a := newAssistantApp(t, "light", nil)
	tt := newTester(a)
	a.Settings = "assistant"
	tt.Frame()
	if !tt.HasText("AI 助手仅在桌面应用中可用") {
		t.Errorf("texts %q", tt.Texts())
	}
}

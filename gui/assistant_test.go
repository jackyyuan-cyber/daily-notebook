package gui

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/internal/assistant"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// fakeAssistant is the assistant service with a model the test plays: each
// question arrives on turns, where the test streams its reply and ends it.
type fakeAssistant struct {
	mu     sync.Mutex
	st     AssistantStatus
	setups []AssistantSetup
	checks []AssistantSetup
	turns  chan *fakeTurn
	// kept are the conversations kept, by id.
	kept map[string]AssistantSession
}

func (f *fakeAssistant) Sessions() ([]AssistantSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []AssistantSession
	for _, s := range f.kept {
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeAssistant) SaveSession(s AssistantSession) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.kept == nil {
		f.kept = map[string]AssistantSession{}
	}
	f.kept[s.ID] = s
	return nil
}

func (f *fakeAssistant) DeleteSessions(ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range ids {
		delete(f.kept, id)
	}
	return nil
}

// keeps is the conversations kept, once there are n of them.
func (f *fakeAssistant) keeps(t *testing.T, n int) []AssistantSession {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, _ := f.Sessions()
		if len(got) == n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d conversations kept, want %d", len(got), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// fakeTurn is one question the panel asked.
type fakeTurn struct {
	doc    AssistantDoc
	ask    string
	thread assistant.Thread
	ctx    context.Context
	// emit reports an event to the panel, from the test's own goroutine.
	emit func(assistant.Event)
	// confirm asks the person about a tool call, as the loop does, and
	// returns their answer.
	confirm func(ctx context.Context, id string, ask assistant.Ask) assistant.Answer
	end     chan fakeEnd
}

// asks starts a tool call that asks the person first; the answer comes on
// the channel.
func (t *fakeTurn) asks(id, name, title, input string, ask assistant.Ask) <-chan assistant.Answer {
	t.emit(assistant.ToolStarted{ID: id, Name: name, Title: title, Input: []byte(input)})
	answer := make(chan assistant.Answer, 1)
	go func() {
		got := t.confirm(t.ctx, id, ask)
		t.emit(assistant.ToolFinished{ID: id, IsError: !got.Yes})
		answer <- got
	}()
	return answer
}

func answered(t *testing.T, tt *ui.Tester, answer <-chan assistant.Answer) assistant.Answer {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case got := <-answer:
			tt.Frame()
			return got
		case <-deadline:
			t.Fatal("the call got no answer")
			return assistant.Answer{}
		default:
			tt.Frame()
			time.Sleep(5 * time.Millisecond)
		}
	}
}

type fakeEnd struct {
	outcome assistant.Outcome
	err     error
}

func newFakeAssistant(configured bool) *fakeAssistant {
	st := AssistantStatus{Ready: true, Configured: configured, Provider: "anthropic", Saved: map[string]AssistantSaved{}}
	if configured {
		st.Saved["anthropic"] = AssistantSaved{HasKey: true}
	}
	return &fakeAssistant{st: st, turns: make(chan *fakeTurn, 8)}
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
	saved := AssistantSaved{HasKey: f.st.Saved[in.Provider].HasKey || in.APIKey != "", Model: in.Model, BaseURL: in.BaseURL}
	f.st.Saved[in.Provider] = saved
	f.st.Provider, f.st.Effort, f.st.Instructions = in.Provider, in.Effort, in.Instructions
	f.st.Configured = saved.HasKey || in.Provider == "ollama"
	return f.st, nil
}

func (f *fakeAssistant) RemoveKey(provider string) (AssistantStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	saved := f.st.Saved[provider]
	saved.HasKey = false
	f.st.Saved[provider] = saved
	f.st.Configured = false
	return f.st, nil
}

// Check answers for any model but "gone".
func (f *fakeAssistant) Check(_ context.Context, in AssistantSetup) (assistant.Checked, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks = append(f.checks, in)
	if in.Model == "gone" {
		return assistant.Checked{}, &assistant.Error{Reason: assistant.NotFound}
	}
	return assistant.Checked{Model: in.Model + "-0711", Took: 1200 * time.Millisecond}, nil
}

func (f *fakeAssistant) Models(_ context.Context, in AssistantSetup) ([]string, error) {
	if in.Provider == "deepseek" {
		return []string{"deepseek-chat", "deepseek-reasoner"}, nil
	}
	return nil, &assistant.Error{Reason: assistant.Network}
}

func (f *fakeAssistant) Ask(ctx context.Context, doc AssistantDoc, thread assistant.Thread, ask string, emit func(assistant.Event), confirm func(context.Context, string, assistant.Ask) assistant.Answer) (assistant.Thread, assistant.Outcome, error) {
	t := &fakeTurn{doc: doc, ask: ask, thread: thread, ctx: ctx, emit: emit, confirm: confirm, end: make(chan fakeEnd, 1)}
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
	if !tt.HasText("提问时，打开的笔记和助手查阅的其他内容会发送到所选的模型服务。密钥只存在本机钥匙串") {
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
	click(t, tt, "深入")
	typeIn(t, tt, "自定义指令", "回答用列表")
	click(t, tt, "保存")
	waitFor(t, tt, "saved", func() bool { return f.Status().Configured && tt.HasText("移除密钥") })
	f.mu.Lock()
	got := f.setups[len(f.setups)-1]
	f.mu.Unlock()
	want := AssistantSetup{Provider: "anthropic", APIKey: "sk-ant-test", BaseURL: "https://gateway.example.com", Effort: "high", Instructions: "回答用列表"}
	if got != want {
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

// TestAssistantSettingsCheck: 测试连接 asks the model of the form as typed,
// before anything is saved, and says how it went; the answer goes when the
// form changes.
func TestAssistantSettingsCheck(t *testing.T) {
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	tt := newTester(a)
	a.Settings = "assistant"
	tt.Frame()
	clickRole(t, tt, ui.RoleComboBox, "模型")
	tt.Type("claude-sonnet-5-5")
	click(t, tt, "测试连接")
	waitFor(t, tt, "the answer", func() bool { return tt.HasText("连接正常 · claude-sonnet-5-5-0711 · 1.2 秒") })
	settle(tt)
	snapshot(t, tt, "settings-assistant-checked-light")
	f.mu.Lock()
	checked, saved := f.checks[0], len(f.setups)
	f.mu.Unlock()
	if checked.Provider != "anthropic" || checked.Model != "claude-sonnet-5-5" || saved != 0 {
		t.Errorf("checked %+v after %d saves, want the typed model and nothing saved", checked, saved)
	}

	clickRole(t, tt, ui.RoleComboBox, "模型")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("gone")
	tt.Frame()
	if tt.HasText("连接正常 · claude-sonnet-5-5-0711 · 1.2 秒") {
		t.Error("the answer of another model still shows")
	}
	click(t, tt, "测试连接")
	waitFor(t, tt, "the failure", func() bool {
		return tt.HasText("找不到模型或接口，请检查「设置 → AI 助手」里的模型和 API 地址")
	})
}

// TestAssistantSettingsProvider: another provider has its own fields, its
// models come from the service, and saving makes it the one in use.
func TestAssistantSettingsProvider(t *testing.T) {
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	tt := newTester(a)
	a.Settings = "assistant"
	tt.Frame()
	clickRole(t, tt, ui.RolePopUpButton, "服务商")
	tt.Frame()
	click(t, tt, "DeepSeek")
	tt.Frame()
	if tt.HasText("移除密钥") {
		t.Error("offers to remove a key DeepSeek has none of")
	}
	typeIn(t, tt, "API 密钥", "sk-deep")
	clickRole(t, tt, ui.RoleComboBox, "模型")
	waitFor(t, tt, "the service's models", func() bool { return tt.HasText("deepseek-reasoner") })
	settle(tt)
	snapshot(t, tt, "settings-assistant-provider-light")
	click(t, tt, "deepseek-reasoner")
	click(t, tt, "保存")
	waitFor(t, tt, "saved", func() bool { return f.Status().Provider == "deepseek" })
	f.mu.Lock()
	got := f.setups[len(f.setups)-1]
	f.mu.Unlock()
	if want := (AssistantSetup{Provider: "deepseek", APIKey: "sk-deep", Model: "deepseek-reasoner"}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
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

// assistantNotes makes the note the panel is asked about and one the
// assistant reads, and opens the first.
func assistantNotes(t *testing.T, a *App) (open, other string) {
	t.Helper()
	save := func(title, plain, doc string) string {
		id, err := a.Store.CreateNote(store.NewNote{Title: title})
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: plain, OpenTasks: []string{}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	para := func(s string) string {
		return `{"type":"paragraph","content":[{"type":"text","text":"` + s + `"}]}`
	}
	head := func(s string) string {
		return `{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"` + s + `"}]}`
	}
	other = save("读书笔记", "川端康成《古都》，写的是京都的四季。",
		`{"type":"doc","content":[`+para("川端康成《古都》，写的是京都的四季。")+`]}`)
	time.Sleep(2 * time.Millisecond)
	open = save("京都行程", "第一天\n清水寺、二年坂，傍晚去祇园。\n第二天\n岚山竹林，下午坐小火车。\n第三天\n伏见稻荷，晚上回大阪。",
		`{"type":"doc","content":[`+strings.Join([]string{
			head("第一天"), para("清水寺、二年坂，傍晚去祇园。"),
			head("第二天"), para("岚山竹林，下午坐小火车。"),
			head("第三天"), para("伏见稻荷，晚上回大阪。"),
		}, ",")+`]}`)
	a.ShowNotes("", "")
	a.OpenNote(open, false)
	return open, other
}

// asked waits for the question the panel sends next.
func (f *fakeAssistant) asked(t *testing.T) *fakeTurn {
	t.Helper()
	select {
	case turn := <-f.turns:
		return turn
	case <-time.After(5 * time.Second):
		t.Fatal("the panel asked nothing")
		return nil
	}
}

// idle fails when the panel sent a question.
func (f *fakeAssistant) idle(t *testing.T) {
	t.Helper()
	select {
	case turn := <-f.turns:
		t.Fatalf("the panel asked %q", turn.ask)
	case <-time.After(50 * time.Millisecond):
	}
}

func hasButton(tt *ui.Tester, name string) bool {
	_, ok := tt.AccessByRole(ui.RoleButton, name)
	return ok
}

// TestAssistantPanel: the panel opens beside the note; a tap on a prompt
// asks, the reply streams in with a line for each tool call, and stop ends
// the turn. Enter sends what was typed, a failure offers what to do next,
// and each document keeps its own conversation.
func TestAssistantPanel(t *testing.T) {
	nativeOn(t)
	for _, theme := range []string{"light", "dark"} {
		f := newFakeAssistant(true)
		a := newAssistantApp(t, theme, f)
		open, other := assistantNotes(t, a)
		tt := newTester(a)
		tt.Frame()
		if tt.HasText("问问这篇笔记") {
			t.Fatal("the panel shows before it was asked for")
		}
		clickRole(t, tt, ui.RoleButton, "AI 助手  ⌘L")
		tt.Frame()
		for _, want := range []string{"问问这篇笔记", "总结", "提炼要点", "延伸灵感", "相关笔记"} {
			if !tt.HasText(want) {
				t.Fatalf("the empty panel has no %q: %q", want, tt.Texts())
			}
		}
		if !tt.Focused("提问") {
			t.Error("opening the panel left the caret elsewhere")
		}
		settle(tt)
		snapshot(t, tt, "assistant-empty-"+theme)

		click(t, tt, "相关笔记")
		turn := f.asked(t)
		if want := (AssistantDoc{Kind: "note", ID: open}); turn.doc != want || !strings.Contains(turn.ask, "相关的笔记") {
			t.Fatalf("asked %q about %+v", turn.ask, turn.doc)
		}
		tt.Frame()
		if !tt.HasText(turn.ask) || !hasButton(tt, "停止") || hasButton(tt, "发送") {
			t.Errorf("a turn running: %q", tt.Texts())
		}
		turn.emit(assistant.ToolStarted{ID: "t1", Name: "search", Title: "搜索", Input: []byte(`{"query":"京都"}`)})
		turn.emit(assistant.ToolFinished{ID: "t1"})
		turn.emit(assistant.ToolStarted{ID: "t2", Name: "get_note", Title: "读取笔记", Input: []byte(`{"id":"` + other + `"}`)})
		turn.emit(assistant.ToolFinished{ID: "t2"})
		turn.emit(assistant.TextDelta{Text: "《读书笔记》里记了川端康成的《古都》，"})
		turn.emit(assistant.TextDelta{Text: "写的正是京都的四季。\n\n- **第一天**的清水寺和祇园都在书里出现过\n- 岚山可以对照书里写北山杉的段落"})
		settle(tt)
		for _, want := range []string{"搜索「京都」", "读取《读书笔记》", "写的正是京都的四季。"} {
			if !tt.HasText(want) {
				t.Errorf("the reply so far has no %q: %q", want, tt.Texts())
			}
		}
		snapshot(t, tt, "assistant-chat-"+theme)
		if theme != "light" {
			continue
		}

		clickRole(t, tt, ui.RoleButton, "停止")
		select {
		case <-turn.ctx.Done():
		case <-time.After(5 * time.Second):
			t.Fatal("stop left the request running")
		}
		tt.Frame()
		if !tt.HasText("已停止") || !hasButton(tt, "发送") || !tt.HasText("写的正是京都的四季。") {
			t.Errorf("after stop: %q", tt.Texts())
		}
		// What a stopped request still sends does not show.
		turn.emit(assistant.TextDelta{Text: "迟到的一句"})
		tt.Frame()
		if tt.HasText("迟到的一句") {
			t.Error("a stopped turn took more text")
		}

		click(t, tt, "重试")
		again := f.asked(t)
		if again.ask != turn.ask {
			t.Errorf("retry asked %q, want %q", again.ask, turn.ask)
		}
		again.emit(assistant.TextDelta{Text: "和《读书笔记》有关。"})
		again.end <- fakeEnd{outcome: assistant.Finished}
		waitFor(t, tt, "the reply to end", func() bool { return hasButton(tt, "复制") })
		if tt.HasText("已停止") || tt.HasText("写的正是京都的四季。") {
			t.Errorf("retry kept the stopped turn: %q", tt.Texts())
		}
		settle(tt)
		snapshot(t, tt, "assistant-done-"+theme)
		clickRole(t, tt, ui.RoleButton, "复制")
		if got := tt.Clipboard(); got != "和《读书笔记》有关。" {
			t.Errorf("copied %q", got)
		}

		// Shift+Enter breaks the line, Enter on a composition is the input
		// method's, Enter sends.
		clickRole(t, tt, ui.RoleTextField, "提问")
		tt.Type("哪天最赶")
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("怎么调")
		tt.Compose("zheng", 5)
		tt.Key(0, ui.KeyEnter)
		f.idle(t)
		tt.Type("整")
		tt.Key(0, ui.KeyEnter)
		typed := f.asked(t)
		if typed.ask != "哪天最赶\n怎么调整" {
			t.Errorf("Enter sent %q", typed.ask)
		}
		tt.Frame()
		if info, _ := tt.AccessByRole(ui.RoleTextField, "提问"); info.Value != "" {
			t.Errorf("the composer still holds %q", info.Value)
		}
		typed.end <- fakeEnd{err: &assistant.Error{Reason: assistant.KeyRejected}}
		waitFor(t, tt, "the failure", func() bool {
			return tt.HasText("模型服务拒绝了 API 密钥，请在「设置 → AI 助手」重新填写")
		})
		if !tt.HasText("重试") {
			t.Errorf("a failed turn offers no retry: %q", tt.Texts())
		}
		settle(tt)
		snapshot(t, tt, "assistant-failed-"+theme)
		click(t, tt, "打开设置")
		if a.Settings != "assistant" {
			t.Errorf("settings opened at %q", a.Settings)
		}
		a.Settings = ""
		tt.Frame()

		// The other note has its own panel, closed until it is asked for,
		// and its own conversation.
		a.OpenNote(other, true)
		tt.Frame()
		if tt.HasText("问问这篇笔记") || tt.HasText("哪天最赶") {
			t.Errorf("the panel shows beside a note it was not opened for: %q", tt.Texts())
		}
		a.RunCommand("assistant")
		tt.Frame()
		if !tt.HasText("问问这篇笔记") || tt.HasText("哪天最赶") {
			t.Errorf("the other note's panel: %q", tt.Texts())
		}
		// Closing it there leaves the first note's open, conversation and all.
		a.RunCommand("assistant")
		tt.Frame()
		if tt.HasText("问问这篇笔记") {
			t.Errorf("the other note's panel did not close: %q", tt.Texts())
		}
		a.OpenNote(open, false)
		tt.Frame()
		if !tt.HasText("和《读书笔记》有关。") {
			t.Errorf("the conversation was not kept: %q", tt.Texts())
		}
		clickRole(t, tt, ui.RoleButton, "新对话")
		tt.Frame()
		if !tt.HasText("问问这篇笔记") || tt.HasText("和《读书笔记》有关。") {
			t.Errorf("after a new conversation: %q", tt.Texts())
		}

		a.SetFocus(true)
		tt.Frame()
		if tt.HasText("问问这篇笔记") {
			t.Error("the panel shows in focus mode")
		}
	}
}

// TestAssistantAsksAboutWhatIsOpen: a question finds what was just typed
// already saved, for the model reads the note from the store; a journal
// day is asked about by its date.
func TestAssistantAsksAboutWhatIsOpen(t *testing.T) {
	nativeOn(t)
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	open, _ := assistantNotes(t, a)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+open]
	if nd == nil {
		t.Fatal("the note did not open in the native editor")
	}
	clickAccess(t, tt, "正文")
	nd.rt.SetSelection(nd.rt.Text().Len(), nd.rt.Text().Len())
	tt.Type("还想去鸭川")
	a.RunCommand("assistant")
	tt.Frame()
	click(t, tt, "总结")
	turn := f.asked(t)
	if n, err := a.Store.GetNote(open); err != nil || !strings.Contains(n.Plain, "还想去鸭川") {
		t.Errorf("asked before saving what was typed: %q, %v", n.Plain, err)
	}
	turn.end <- fakeEnd{outcome: assistant.Finished}

	if _, err := a.Store.EnsureJournal(today()); err != nil {
		t.Fatal(err)
	}
	a.OpenJournal(today(), false)
	a.RunCommand("assistant")
	tt.Frame()
	if !tt.HasText("问问这篇日记") {
		t.Fatalf("the journal's panel: %q", tt.Texts())
	}
	click(t, tt, "提炼要点")
	if turn := f.asked(t); turn.doc != (AssistantDoc{Kind: "journal", Date: today()}) || turn.ask != "提炼这篇日记的要点" {
		t.Errorf("asked %q about %+v", turn.ask, turn.doc)
	}
}

// TestAssistantFollowsTheEnd: a long reply keeps its last line in view as
// it comes, until the person scrolls up to read.
func TestAssistantFollowsTheEnd(t *testing.T) {
	nativeOn(t)
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	assistantNotes(t, a)
	tt := newTester(a)
	tt.Frame()
	a.RunCommand("assistant")
	tt.Frame()
	click(t, tt, "总结")
	turn := f.asked(t)
	// What the list clips away is found with no height.
	inView := func(s string) bool {
		r, ok := tt.Find(s)
		return ok && r.H > 0
	}
	for i := 1; i <= 60; i++ {
		turn.emit(assistant.TextDelta{Text: fmt.Sprintf("这是第 %d 段。\n\n", i)})
	}
	settle(tt)
	settle(tt)
	if !inView("这是第 60 段。") || inView("这是第 1 段。") {
		t.Fatalf("the view did not follow the reply to its end")
	}
	tt.Scroll(1280-360/2, 400, 0, -600)
	settle(tt)
	if inView("这是第 60 段。") {
		t.Fatal("scrolling did not move the conversation up")
	}
	turn.emit(assistant.TextDelta{Text: "这是最后一段。"})
	settle(tt)
	settle(tt)
	if inView("这是最后一段。") {
		t.Error("the view jumped to the end while the person read above")
	}
}

// TestAssistantNoKey: without a key the panel says so and leads to the
// settings; without the service there is no panel to open.
func TestAssistantNoKey(t *testing.T) {
	nativeOn(t)
	for _, theme := range []string{"light", "dark"} {
		f := newFakeAssistant(false)
		a := newAssistantApp(t, theme, f)
		assistantNotes(t, a)
		tt := newTester(a)
		tt.Frame()
		a.RunCommand("assistant")
		tt.Frame()
		if !tt.HasText("还没有设置模型服务") {
			t.Fatalf("texts %q", tt.Texts())
		}
		if _, ok := tt.AccessByRole(ui.RoleTextField, "提问"); ok {
			t.Error("a composer with no key to ask with")
		}
		settle(tt)
		snapshot(t, tt, "assistant-nokey-"+theme)
		click(t, tt, "打开设置")
		if a.Settings != "assistant" {
			t.Errorf("settings opened at %q", a.Settings)
		}
	}

	a := newAssistantApp(t, "light", nil)
	assistantNotes(t, a)
	tt := newTester(a)
	tt.Frame()
	a.RunCommand("assistant")
	tt.Frame()
	if hasButton(tt, "AI 助手  ⌘L") || tt.HasText("问问这篇笔记") {
		t.Errorf("a panel without the service: %q", tt.Texts())
	}
}

// TestAssistantNarrowWindow: as the window narrows the panel gives up
// width while the document keeps 360, and in the smallest window it
// floats over the document, which keeps all of its room.
func TestAssistantNarrowWindow(t *testing.T) {
	nativeOn(t)
	a := newAssistantApp(t, "light", newFakeAssistant(true))
	assistantNotes(t, a)
	tt := newTester(a)
	bounds := func(name string) ui.Rect {
		t.Helper()
		info, ok := tt.AccessByRole(ui.RoleTextField, name)
		if !ok {
			t.Fatalf("no %s; texts %q", name, tt.Texts())
		}
		return info.Bounds
	}
	settle(tt)
	a.RunCommand("assistant")
	settle(tt)
	wide := bounds("提问")

	tt.SetSize(1180, 820)
	settle(tt)
	narrower := bounds("提问")
	if narrower.W >= wide.W {
		t.Errorf("at 1180 the panel kept its width: %v, was %v", narrower.W, wide.W)
	}
	if doc := narrower.X - bounds("标题").X; doc < 300 {
		t.Errorf("at 1180 the document has %v of the room", doc)
	}

	tt.SetSize(900, 820)
	settle(tt)
	beside := bounds("标题")
	bounds("提问")
	snapshot(t, tt, "assistant-narrow-light")
	a.RunCommand("assistant")
	settle(tt)
	if alone := bounds("标题"); alone != beside {
		t.Errorf("at 900 the panel squeezed the document: %v, alone %v", beside, alone)
	}
}

// TestAssistantAsksFirst: a call that would change the notebook waits for
// the person under its line, showing what it would write. A no is a no to
// that call; a yes for the conversation covers its later changes, not a
// removal; stopping answers no.
func TestAssistantAsksFirst(t *testing.T) {
	nativeOn(t)
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	_, other := assistantNotes(t, a)
	tt := newTester(a)
	tt.Frame()
	clickRole(t, tt, ui.RoleButton, "AI 助手  ⌘L")
	tt.Frame()
	clickRole(t, tt, ui.RoleTextField, "提问")
	tt.Type("把要点记成一篇新笔记")
	tt.Key(0, ui.KeyEnter)
	turn := f.asked(t)

	change := assistant.Ask{Kind: assistant.Change, Detail: "标题：京都要点\n正文：三天，清水寺、岚山、伏见"}
	first := turn.asks("w1", "create_note", "新建笔记", `{"title":"京都要点"}`, change)
	waitFor(t, tt, "the question", func() bool { return hasButton(tt, "允许") })
	for _, want := range []string{"新建笔记《京都要点》", "正文：三天，清水寺、岚山、伏见"} {
		if !tt.HasText(want) {
			t.Errorf("the question has no %q: %q", want, tt.Texts())
		}
	}
	if !hasButton(tt, "拒绝") || !hasButton(tt, "本次对话都允许") {
		t.Errorf("the answers of a change: %q", tt.Texts())
	}
	settle(tt)
	snapshot(t, tt, "assistant-ask-light")
	clickRole(t, tt, ui.RoleButton, "拒绝")
	if answered(t, tt, first).Yes {
		t.Fatal("a no ran the call")
	}
	if !tt.HasText("新建笔记《京都要点》，未允许") || hasButton(tt, "允许") {
		t.Errorf("after a no: %q", tt.Texts())
	}

	second := turn.asks("w2", "create_note", "新建笔记", `{"title":"京都要点"}`, change)
	waitFor(t, tt, "the second question", func() bool { return hasButton(tt, "本次对话都允许") })
	clickRole(t, tt, ui.RoleButton, "本次对话都允许")
	if !answered(t, tt, second).Yes {
		t.Fatal("a yes did not run the call")
	}
	// The next change runs unasked.
	if !answered(t, tt, turn.asks("w3", "update_note", "修改笔记", `{"id":"`+other+`"}`, change)).Yes {
		t.Fatal("a change after the yes for the conversation asked again")
	}
	if hasButton(tt, "允许") || !tt.HasText("修改《读书笔记》") {
		t.Errorf("after the yes for the conversation: %q", tt.Texts())
	}

	// A new note with its folder open asks even so: where it goes is the
	// person's pick, and it comes back with the yes.
	folders := &assistant.Choice{Label: "文件夹", Options: []assistant.Option{
		{Value: "", Label: "未归档"}, {Value: "f1", Label: "旅行"}, {Value: "f2", Label: "日本", Depth: 1}, {Value: "f3", Label: "工作"},
	}}
	where := change
	where.Choice = folders
	placed := turn.asks("w6", "create_note", "新建笔记", `{"title":"京都要点"}`, where)
	waitFor(t, tt, "the folder's question", func() bool { return hasButton(tt, "允许") })
	if info, ok := tt.AccessByRole(ui.RolePopUpButton, "文件夹"); !ok || info.Value != "未归档" {
		t.Errorf("the folder offered: %+v, %v", info, ok)
	}
	// The folders open as a tree: a caret folds and unfolds, a click picks.
	clickRole(t, tt, ui.RolePopUpButton, "文件夹")
	settle(tt)
	if _, ok := tt.AccessByRole(ui.RoleTree, "文件夹"); !ok || !tt.HasText("日本") || !tt.HasText("工作") {
		t.Fatalf("the folders' tree: %q", tt.Texts())
	}
	snapshot(t, tt, "assistant-ask-folder-light")
	click(t, tt, "折叠「旅行」")
	tt.Frame()
	if tt.HasText("日本") || !tt.HasText("工作") {
		t.Errorf("after folding 旅行: %q", tt.Texts())
	}
	click(t, tt, "展开「旅行」")
	tt.Frame()
	clickRole(t, tt, ui.RoleTreeItem, "日本")
	settle(tt)
	if info, _ := tt.AccessByRole(ui.RolePopUpButton, "文件夹"); info.Value != "旅行 / 日本" {
		t.Errorf("the folder picked shows as %q", info.Value)
	}
	if _, ok := tt.AccessByRole(ui.RoleTree, "文件夹"); ok {
		t.Error("the tree stayed open after a pick")
	}
	clickRole(t, tt, ui.RoleButton, "允许")
	if got := answered(t, tt, placed); got != (assistant.Answer{Yes: true, Picked: "f2"}) {
		t.Errorf("the answer with a folder picked: %+v", got)
	}
	// The call named the folder: the yes for the conversation covers it.
	named := change
	named.Choice = &assistant.Choice{Label: "文件夹", Options: folders.Options, Picked: "f1", Named: true}
	if got := answered(t, tt, turn.asks("w7", "create_note", "新建笔记", `{"title":"东京要点","folder_id":"f1"}`, named)); got != (assistant.Answer{Yes: true, Picked: "f1"}) {
		t.Errorf("a new note in a named folder, after the yes for the conversation: %+v", got)
	}

	// A removal asks every time, with no yes for the conversation.
	remove := turn.asks("w4", "delete_note", "删除笔记", `{"id":"`+other+`"}`, assistant.Ask{Kind: assistant.Remove})
	waitFor(t, tt, "the removal's question", func() bool { return hasButton(tt, "允许删除") })
	if hasButton(tt, "本次对话都允许") {
		t.Error("a removal offers a yes for the conversation")
	}
	clickRole(t, tt, ui.RoleButton, "允许删除")
	if !answered(t, tt, remove).Yes {
		t.Fatal("a yes did not run the removal")
	}

	// Opening a page the person did not name asks; stopping answers no.
	page := turn.asks("w5", "read_webpage", "读取网页", `{"url":"https://example.com/a"}`, assistant.Ask{Kind: assistant.Open, Detail: "https://example.com/a"})
	waitFor(t, tt, "the page's question", func() bool { return hasButton(tt, "打开") })
	if !tt.HasText("读取网页 example.com/a") {
		t.Errorf("the page's line: %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleButton, "停止")
	if answered(t, tt, page).Yes {
		t.Fatal("stopping ran the call")
	}
	if hasButton(tt, "打开") || !tt.HasText("已停止") {
		t.Errorf("after stop: %q", tt.Texts())
	}
}

// TestChoicePick: the tree opens as the sidebar has the folders, and down
// to the option the call came with.
func TestChoicePick(t *testing.T) {
	c := &assistant.Choice{Picked: "c", Options: []assistant.Option{
		{Value: "", Label: "未归档"},
		{Value: "a", Label: "旅行"}, {Value: "b", Label: "日本", Depth: 1}, {Value: "c", Label: "京都", Depth: 2},
		{Value: "d", Label: "工作"}, {Value: "e", Label: "周会", Depth: 1},
		{Value: "f", Label: "读书"},
	}}
	pick := newChoicePick(c, []string{"a", "d"})
	open := map[string]bool{}
	for id, o := range pick.open {
		open[id] = *o
	}
	// 旅行 is folded in the sidebar and opens for the pick inside it; 工作
	// stays folded; 京都 and 读书 have nothing inside.
	if want := map[string]bool{"a": true, "b": true, "d": false}; !reflect.DeepEqual(open, want) || pick.value != "c" {
		t.Errorf("open %v, want %v; picked %q", open, want, pick.value)
	}
	for value, want := range map[string]string{"": "未归档", "c": "旅行 / 日本 / 京都", "e": "工作 / 周会", "f": "读书", "nope": ""} {
		if got := choicePath(c.Options, value); got != want {
			t.Errorf("the path of %q is %q, want %q", value, got, want)
		}
	}
}

// TestAssistantSessions: conversations are kept as their turns end and
// read back in a later run. The panel's heading lists them, and choosing
// one goes to its note; it goes on from the words kept. The settings list
// them all, to go to or to delete.
func TestAssistantSessions(t *testing.T) {
	nativeOn(t)
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	open, other := assistantNotes(t, a)
	old := AssistantSession{
		ID: "20261201t080000-0a0b0c0d", Doc: AssistantDoc{Kind: "note", ID: other}, Title: "读书笔记", Updated: time.Now().Add(-48 * time.Hour).UnixMilli(),
		Turns: []AssistantTurn{
			{Ask: "这本书讲了什么", State: "done", Parts: []AssistantPart{{Tool: "search", Line: "搜索「古都」"}, {Text: "讲京都的四季。"}}},
			{Ask: "没答完的", State: "stopped", Parts: []AssistantPart{{Text: "半句"}}},
		},
	}
	if err := f.SaveSession(old); err != nil {
		t.Fatal(err)
	}
	tt := newTester(a)
	tt.Frame()
	a.RunCommand("assistant")
	tt.Frame()
	// This note has had no conversation: the kept one is another note's.
	if !tt.HasText("问问这篇笔记") || tt.HasText("讲京都的四季。") {
		t.Fatalf("the panel of a note without a conversation: %q", tt.Texts())
	}
	click(t, tt, "总结")
	turn := f.asked(t)
	turn.emit(assistant.ToolStarted{ID: "t1", Name: "search", Title: "搜索", Input: []byte(`{"query":"京都"}`)})
	turn.emit(assistant.ToolFinished{ID: "t1"})
	turn.emit(assistant.TextDelta{Text: "三天的行程。"})
	turn.end <- fakeEnd{outcome: assistant.Finished}
	waitFor(t, tt, "the reply to end", func() bool { return hasButton(tt, "复制") })
	var kept AssistantSession
	for _, s := range f.keeps(t, 2) {
		if s.ID != old.ID {
			kept = s
		}
	}
	wantTurns := []AssistantTurn{{Ask: "总结这篇笔记", State: "done", Parts: []AssistantPart{{Tool: "search", Line: "搜索「京都」"}, {Text: "三天的行程。"}}}}
	if kept.Doc != (AssistantDoc{Kind: "note", ID: open}) || kept.Title != "京都行程" || kept.Updated == 0 || !reflect.DeepEqual(kept.Turns, wantTurns) {
		t.Errorf("kept %+v", kept)
	}

	// The heading lists the conversations; the other note's goes there.
	clickAccess(t, tt, "对话列表")
	tt.Frame()
	if m := tt.Menu(); len(m) < 3 || m[0] != "总结这篇笔记" || m[1] != "这本书讲了什么" {
		t.Fatalf("the conversations' menu: %q", m)
	}
	if err := tt.ChooseMenuItem("这本书讲了什么"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if d := a.docFor("main"); d.ID != other {
		t.Fatalf("choosing a conversation left the note at %+v", d)
	}
	for _, want := range []string{"搜索「古都」", "讲京都的四季。", "半句", "已停止"} {
		if !tt.HasText(want) {
			t.Errorf("the kept conversation shows no %q: %q", want, tt.Texts())
		}
	}
	// It goes on from the words kept: the turn that finished.
	clickRole(t, tt, ui.RoleTextField, "提问")
	tt.Type("作者是谁")
	tt.Key(0, ui.KeyEnter)
	next := f.asked(t)
	if want := assistant.Resume([]assistant.Exchange{{Ask: "这本书讲了什么", Reply: "讲京都的四季。"}}); !reflect.DeepEqual(next.thread, want) {
		t.Errorf("the kept conversation went on from %+v, want %+v", next.thread, want)
	}
	next.emit(assistant.TextDelta{Text: "川端康成。"})
	next.end <- fakeEnd{outcome: assistant.Finished}
	waitFor(t, tt, "the reply to end", func() bool { return tt.HasText("川端康成。") && hasButton(tt, "发送") })

	// A new conversation leaves the one before among the kept.
	clickRole(t, tt, ui.RoleButton, "新对话")
	tt.Frame()
	if !tt.HasText("问问这篇笔记") {
		t.Errorf("after a new conversation: %q", tt.Texts())
	}
	clickAccess(t, tt, "对话列表")
	tt.Frame()
	if m := tt.Menu(); len(m) < 2 || m[0] != "这本书讲了什么" || m[1] != "总结这篇笔记" {
		t.Errorf("the menu after talking in the older one: %q", m)
	}
	if err := tt.ChooseMenuItem("全部对话…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.Settings != "history" {
		t.Fatalf("settings opened at %q", a.Settings)
	}

	// The settings list them, and delete one, then all.
	settle(tt)
	for _, want := range []string{"2 段对话，只保存在这台 Mac 上，不同步", "这本书讲了什么", "读书笔记 · 3 轮 · 刚刚", "总结这篇笔记", "京都行程 · 1 轮 · 刚刚"} {
		if !tt.HasText(want) {
			t.Errorf("the history has no %q: %q", want, tt.Texts())
		}
	}
	snapshot(t, tt, "settings-history-light")
	info, ok := tt.AccessByRole(ui.RoleButton, "删除这段对话")
	if !ok {
		t.Fatalf("no button to delete a conversation: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	tt.Frame()
	click(t, tt, "删除")
	tt.Frame()
	if left := f.keeps(t, 1); left[0].ID != kept.ID || tt.HasText("这本书讲了什么") {
		t.Errorf("after deleting the first: kept %+v, %q", left, tt.Texts())
	}
	// A row goes to its conversation, beside its note.
	clickRole(t, tt, ui.RoleButton, "总结这篇笔记")
	tt.Frame()
	if d := a.docFor("main"); a.Settings != "" || d.ID != open || !tt.HasText("三天的行程。") {
		t.Errorf("a row of the history: settings %q, note %+v, %q", a.Settings, d, tt.Texts())
	}
	a.Settings = "history"
	tt.Frame()
	click(t, tt, "全部删除")
	tt.Frame()
	click(t, tt, "全部删除")
	tt.Frame()
	f.keeps(t, 0)
	if !tt.HasText("还没有对话。在笔记或日记里按 ⌘L 打开助手，问过的对话会留在这里") {
		t.Errorf("the history after deleting all: %q", tt.Texts())
	}

	// A later run reads what is kept: the note's latest conversation shows.
	if err := f.SaveSession(old); err != nil {
		t.Fatal(err)
	}
	b := newAssistantApp(t, "light", f)
	b.OpenNote(other, false)
	tb := newTester(b)
	tb.Frame()
	b.RunCommand("assistant")
	tb.Frame()
	if !tb.HasText("讲京都的四季。") || !tb.HasText("这本书讲了什么") {
		t.Errorf("a later run shows %q", tb.Texts())
	}
}

// TestHistoryAsksTheSystem: where the app has the system's alert, deleting
// a conversation asks with it, and deletes on a yes only.
func TestHistoryAsksTheSystem(t *testing.T) {
	nativeOn(t)
	f := newFakeAssistant(true)
	a := newAssistantApp(t, "light", f)
	_, other := assistantNotes(t, a)
	kept := AssistantSession{ID: "20261201t080000-0a0b0c0d", Doc: AssistantDoc{Kind: "note", ID: other}, Title: "读书笔记", Updated: 1000,
		Turns: []AssistantTurn{{Ask: "这本书讲了什么", State: "done"}}}
	if err := f.SaveSession(kept); err != nil {
		t.Fatal(err)
	}
	type asked struct{ question, detail, ok string }
	questions := make(chan asked, 2)
	yes := false
	a.Svc.Confirm = func(question, detail, ok string) bool {
		questions <- asked{question, detail, ok}
		return yes
	}
	tt := newTester(a)
	a.Settings = "history"
	tt.Frame()
	del := func() asked {
		t.Helper()
		clickRole(t, tt, ui.RoleButton, "删除这段对话")
		select {
		case q := <-questions:
			tt.Frame()
			return q
		case <-time.After(5 * time.Second):
			t.Fatal("the system was not asked")
			return asked{}
		}
	}
	if q := del(); q != (asked{"删除对话「这本书讲了什么」？", "删除后不能恢复。", "删除"}) {
		t.Errorf("asked %+v", q)
	}
	// The window draws no question of its own, and a no deletes nothing.
	if hasButton(tt, "取消") || !tt.HasText("这本书讲了什么") || len(f.keeps(t, 1)) != 1 {
		t.Errorf("after a no: %q", tt.Texts())
	}
	yes = true
	del()
	f.keeps(t, 0)
	waitFor(t, tt, "the row to go", func() bool { return !tt.HasText("这本书讲了什么") })
}

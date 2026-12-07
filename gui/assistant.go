package gui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"daily-notebook/internal/assistant"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// The assistant's panel at the right of the open document, opened and
// closed for each document on its own, showing a conversation about that
// document (assistant_sessions.go keeps them). A question goes to AssistantAPI.Ask on a goroutine of its own, which owns
// nothing the views read: each event and the result come back through
// App.Update, where the turn's reducer takes them.

// assistantFit is how the panel fits in the documents' room: beside the
// document at up to 360 wide while that leaves the document 360, else
// floating over it, so that a narrow window never squeezes the text.
func (a *App) assistantFit(c *ui.Context) (w float32, over bool) {
	win, _ := c.Size()
	room := win - a.glassState().panelsW
	if room < 360+280 {
		return max(240, min(360, room-2*GlassGap)), true
	}
	return min(360, room-360), false
}

type assistantUI struct {
	// open says beside which documents the panel shows, by docKey.
	open map[string]bool
	// chats are the conversations: the ones kept on this Mac, once loaded,
	// and the ones had since.
	chats  []*chat
	loaded bool
	// current is the conversation showing beside a document, by docKey.
	current map[string]*chat
	turns   int // the last turn's id
	// focus puts the caret in the composer in the next frame.
	focus bool

	mdKey string
	md    markdown.Options
}

// chat is a conversation about a document.
type chat struct {
	// id names it where it is kept; "" until its first question.
	id  string
	doc AssistantDoc
	// title is the document's, as last seen.
	title string
	// updated is when its last turn ended, in milliseconds.
	updated int64
	// deleted: the person removed it; a turn still ending does not keep it.
	deleted bool

	turns []*chatTurn
	// thread is what the model has been told so far: the finished turns.
	thread assistant.Thread
	draft  string
	list   ui.ListState
	// allowChanges: the person said yes to every change of this
	// conversation. Removing and opening pages still ask each time.
	allowChanges bool
}

type turnState int

const (
	turnRunning turnState = iota
	turnDone
	turnStopped
	turnFailed
)

// chatTurn is a question and the reply to it.
type chatTurn struct {
	id    int
	ask   string
	parts []chatPart
	state turnState
	// note says why a failed turn failed; inSettings offers the settings.
	note       string
	inSettings bool
	// cancel stops the turn while it runs.
	cancel context.CancelFunc
	copied time.Time
}

// chatPart is a stretch of the reply's text, or a tool call between two.
type chatPart struct {
	text string
	tool *toolCall
}

type toolCall struct {
	id, name, title string
	input           json.RawMessage
	done, failed    bool
	// asking is the question the call waits on, nil when it waits on none.
	asking *toolAsk
	// declined: the person said no to it.
	declined bool
}

// toolAsk is a call's question to the person; answer takes theirs.
type toolAsk struct {
	ask    assistant.Ask
	answer chan<- assistant.Answer
	// pick is the pick of the question's choice, nil when it has none.
	pick *choicePick
}

// tool is the call of an id, nil for none.
func (t *chatTurn) tool(id string) *toolCall {
	for _, part := range t.parts {
		if part.tool != nil && part.tool.id == id {
			return part.tool
		}
	}
	return nil
}

// answer gives a waiting call the person's answer.
func (tc *toolCall) answer(yes bool) {
	if tc.asking == nil {
		return
	}
	got := assistant.Answer{Yes: yes}
	if tc.asking.pick != nil {
		got.Picked = tc.asking.pick.value
	}
	tc.asking.answer <- got
	tc.asking, tc.declined = nil, !yes
}

// confirm puts a call's question in the conversation and waits for the
// person's answer; a turn that ended answers no. A yes for the conversation
// covers a change, but not one that leaves a pick open: where a new note
// goes is the person's to say each time.
func (a *App) confirm(ch *chat, t *chatTurn) func(context.Context, string, assistant.Ask) assistant.Answer {
	return func(ctx context.Context, id string, ask assistant.Ask) assistant.Answer {
		answer := make(chan assistant.Answer, 1)
		a.Update(func() {
			tc := t.tool(id)
			open := ask.Choice != nil && !ask.Choice.Named
			switch {
			case tc == nil || t.state != turnRunning:
				answer <- assistant.Answer{}
			case ask.Kind == assistant.Change && ch.allowChanges && !open:
				got := assistant.Answer{Yes: true}
				if ask.Choice != nil {
					got.Picked = ask.Choice.Picked
				}
				answer <- got
			default:
				tc.asking = &toolAsk{ask: ask, answer: answer}
				if ask.Choice != nil {
					tc.asking.pick = newChoicePick(ask.Choice, a.Prefs.FoldersCollapsed)
				}
				ch.list.ScrollToEnd()
			}
		})
		select {
		case got := <-answer:
			return got
		case <-ctx.Done():
			return assistant.Answer{}
		}
	}
}

// apply takes one event of the turn's reply. A turn that ended takes none:
// what a stopped request still sends is dropped.
func (t *chatTurn) apply(ev assistant.Event) {
	if t.state != turnRunning {
		return
	}
	switch ev := ev.(type) {
	case assistant.TextDelta:
		if n := len(t.parts); n > 0 && t.parts[n-1].tool == nil {
			t.parts[n-1].text += ev.Text
		} else {
			t.parts = append(t.parts, chatPart{text: ev.Text})
		}
	case assistant.ToolStarted:
		t.parts = append(t.parts, chatPart{tool: &toolCall{id: ev.ID, name: ev.Name, title: ev.Title, input: ev.Input}})
	case assistant.ToolFinished:
		for _, part := range t.parts {
			if part.tool != nil && part.tool.id == ev.ID {
				part.tool.done, part.tool.failed = true, ev.IsError
			}
		}
	}
}

// finish ends a running turn with what Ask returned.
func (t *chatTurn) finish(outcome assistant.Outcome, err error) {
	if t.state != turnRunning {
		return
	}
	t.state = turnFailed
	var fail *assistant.Error
	switch {
	case errors.As(err, &fail):
		t.note = fail.Error()
		t.inSettings = fail.InSettings()
	case err != nil:
		t.note = err.Error()
	case outcome == assistant.Cut:
		t.note = "回复太长，被截断了"
	case outcome == assistant.Refused:
		t.note = "模型拒绝了这个请求"
	default:
		t.state = turnDone
	}
}

// reply is the turn's text, as copied.
func (t *chatTurn) reply() string {
	var texts []string
	for _, part := range t.parts {
		if part.tool == nil {
			texts = append(texts, strings.TrimSpace(part.text))
		}
	}
	return strings.Join(texts, "\n\n")
}

func (ch *chat) running() bool {
	return len(ch.turns) > 0 && ch.turns[len(ch.turns)-1].state == turnRunning
}

func assistantOf(a *App) *assistantUI {
	return Local(a, "assistant", func() *assistantUI {
		return &assistantUI{open: map[string]bool{}, current: map[string]*chat{}}
	})
}

// assistantFor reports whether the panel can show beside d: there is the
// service, a document to ask about, and focus mode is off.
func (a *App) assistantFor(d EditorDoc) bool {
	return a.assistantAPI() != nil && d.Kind != "" && !a.Focus
}

// ToggleAssistant opens the panel beside the open document, or closes it.
// Each document has its own: closing it here leaves it beside the others.
func (a *App) ToggleAssistant() {
	d := a.docFor("main")
	if !isDocSection(a.Section) || !a.assistantFor(d) {
		return
	}
	st := assistantOf(a)
	key := docKey(d)
	st.open[key] = !st.open[key]
	st.focus = st.open[key]
}

func init() {
	registerCommand(&Command{ID: "assistant", Label: "AI 助手", Keys: "⌘L", Kw: "ai zs aizs assistant chat claude", Icon: "sparkles",
		Run:  func(a *App) { a.ToggleAssistant() },
		When: func(a *App) bool { return isDocSection(a.Section) && a.assistantFor(a.docFor("main")) }})
}

// assistantBtn is the panel's button in the document bar.
func (a *App) assistantBtn(c *ui.Context) {
	d := a.docFor("main")
	if !a.assistantFor(d) {
		return
	}
	if a.toolBtn(c, "sparkles", "AI 助手  ⌘L", shapeCapsule, assistantOf(a).open[docKey(d)]).Clicked() {
		a.ToggleAssistant()
	}
}

// ask starts a turn of ch about d.
func (a *App) ask(ch *chat, d EditorDoc, text string) {
	text = strings.TrimSpace(text)
	api := a.assistantAPI()
	if text == "" || api == nil || ch.running() {
		return
	}
	st := assistantOf(a)
	st.turns++
	ctx, cancel := context.WithCancel(context.Background())
	t := &chatTurn{id: st.turns, ask: text, cancel: cancel}
	if ch.id == "" {
		ch.id, ch.doc = newChatID(), AssistantDoc{Kind: d.Kind, ID: d.ID, Date: d.Date}
		st.chats = append(st.chats, ch)
	}
	ch.turns = append(ch.turns, t)
	ch.list.ScrollToEnd()

	// The model reads the document from the store: save what was just typed.
	a.flushNative(time.Now(), true)
	doc, thread := AssistantDoc{Kind: d.Kind, ID: d.ID, Date: d.Date}, ch.thread
	go func() {
		a.FlushEditors(time.Second)
		next, outcome, err := api.Ask(ctx, doc, thread, text, func(ev assistant.Event) {
			a.Update(func() { t.apply(ev) })
		}, a.confirm(ch, t))
		a.Update(func() {
			cancel()
			t.finish(outcome, err)
			if t.state == turnDone {
				ch.thread = next
			}
			a.keepChat(ch)
		})
	}()
}

// stop ends the running turn where it is; what came so far stays.
func (ch *chat) stop() {
	if !ch.running() {
		return
	}
	t := ch.turns[len(ch.turns)-1]
	t.state = turnStopped
	for _, part := range t.parts {
		if part.tool != nil {
			part.tool.asking = nil
		}
	}
	t.cancel()
}

// retry asks the last question again, in place of the turn that did not
// finish.
func (a *App) retry(ch *chat, d EditorDoc) {
	if len(ch.turns) == 0 || ch.running() {
		return
	}
	last := ch.turns[len(ch.turns)-1]
	ch.turns = ch.turns[:len(ch.turns)-1]
	a.ask(ch, d, last.ask)
}

// assistantPanel is the panel beside the document d.
func (a *App) assistantPanel(c *ui.Context, d EditorDoc) {
	st := assistantOf(a)
	api := a.assistantAPI()
	key := docKey(d)
	if !st.open[key] || !a.assistantFor(d) {
		return
	}
	p := a.P()
	about := AssistantDoc{Kind: d.Kind, ID: d.ID, Date: d.Date}
	ch := a.chatFor(st, key, about)
	status := api.Status()
	w, over := a.assistantFit(c)
	panel := ui.Column(c.Key("assistant")).Width(w).Shrink(0).
		Radius(GlassRadius).Background(p.BgList).AlignItems(ui.Stretch).Clip().
		Transition(ui.ElementTransition{Animation: &animPop, Colors: true, Enter: &ui.Motion{}})
	if over {
		panel.Absolute().Top(0).Right(GlassGap).Bottom(GlassGap).ZIndex(5).
			Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.08)).Shadow(0, 8, 28, 0, ui.RGBA(0, 0, 0, 0.18))
	} else {
		panel.Margin(0, GlassGap, GlassGap, 0)
	}
	panel.Children(func() {
		ui.Row(c).Height(40).Shrink(0).Padding(0, 8, 0, 14).AlignItems(ui.Center).Children(func() {
			a.chatSwitch(c, st, ch)
			ui.Spacer(c)
			// The one before stays among the conversations.
			if len(ch.turns) > 0 && a.IconBtn(c, "square-pen", "新对话", CtlSm).Clicked() {
				ch.stop()
				ch = &chat{doc: about}
				st.current[key] = ch
				st.focus = true
			}
		})
		switch {
		case !status.Ready:
			ui.Spacer(c)
		case !status.Configured:
			// No composer to take the caret: it is not owed to a later frame.
			st.focus = false
			a.Empty(c, "还没有设置模型服务", func() {
				if a.PrimaryBtn(c, "打开设置", "").Clicked() {
					a.Settings = "assistant"
				}
			})
		default:
			if len(ch.turns) == 0 {
				a.assistantStart(c, ch, d)
			} else {
				a.conversation(c, st, ch, d)
			}
			a.composer(c.Key("composer:"+key), st, ch, d)
		}
	})
}

// assistantStart is the panel before the first question: what to tap to
// ask the usual things.
func (a *App) assistantStart(c *ui.Context, ch *chat, d EditorDoc) {
	p := a.P()
	noun := "笔记"
	if d.Kind == "journal" {
		noun = "日记"
	}
	prompts := []struct{ label, ask string }{
		{"总结", "总结这篇" + noun},
		{"提炼要点", "提炼这篇" + noun + "的要点"},
		{"延伸灵感", "从这篇" + noun + "出发，给我一些可以继续想、继续写的方向"},
		{"相关笔记", "在我的笔记本里找出和这篇" + noun + "相关的笔记，说说它们之间的联系"},
	}
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(14).Padding(24, 20).Children(func() {
		Txt(c, "问问这篇"+noun, Fs, p.Text3)
		ui.Row(c).Wrap().Gap(6).Justify(ui.Center).Children(func() {
			for _, pr := range prompts {
				b := ui.ButtonBase(c.Key(pr.label)).Height(Ctl).Padding(0, 12).Radius(Ctl / 2).Background(a.macTone().Field)
				if b.Hovered() || b.Pressed() {
					b.Background(a.macTone().Sel)
				}
				a.glassButton(b, false)
				b.Children(func() { Txt(c, pr.label, FsSm, p.Text2).NoWrap() })
				if b.Clicked() {
					a.ask(ch, d, pr.ask)
				}
			}
		})
	})
}

// conversation lists the turns; it follows the end as a reply comes,
// until the person scrolls away from it.
func (a *App) conversation(c *ui.Context, st *assistantUI, ch *chat, d EditorDoc) {
	ch.list.Key = func(i int) any { return ch.turns[i].id }
	ch.list.FollowEnd = true
	ch.list.FollowAnimation = &ui.Smooth
	md := a.chatMarkdown(c, st)
	ui.List(c, &ch.list, len(ch.turns), func(i int) {
		a.turn(c, md, ch, d, ch.turns[i], i == len(ch.turns)-1)
	}).Grow(1).MinHeight(0).Padding(4, 0, 12, 0).Gap(18)
}

// turn is a question in its bubble and, under it, the reply as it reads:
// its text, a line for each tool call, and how it ended.
func (a *App) turn(c *ui.Context, md *markdown.Options, ch *chat, d EditorDoc, t *chatTurn, last bool) {
	p := a.P()
	running := t.state == turnRunning
	w, _ := a.assistantFit(c)
	ui.Column(c).Gap(10).Padding(0, 14).AlignItems(ui.Stretch).Children(func() {
		ui.Row(c).Justify(ui.End).Children(func() {
			Txt(c, t.ask, Fs, p.Text).LineHeight(1.5).Selectable().Padding(7, 12).Radius(14).
				Background(a.macTone().Field).MaxWidth(w - 80)
		})
		for i, part := range t.parts {
			switch {
			case part.tool != nil:
				a.toolLine(c.Key(i), part.tool)
				if part.tool.asking != nil {
					a.toolAsk(c.Key(fmt.Sprint("ask", i)), ch, part.tool, w)
				}
			case running && i == len(t.parts)-1:
				markdown.Stream(c.Key(i), part.text, md)
			default:
				markdown.View(c.Key(i), part.text, md)
			}
		}
		// Waiting for the model: before its first word, and after a tool answered.
		// A call waiting for the person's yes is not the model's wait.
		if n := len(t.parts); running && (n == 0 || (t.parts[n-1].tool != nil && t.parts[n-1].tool.done)) {
			ui.Spinner(c).Size(12, 12).TextColor(p.Text3).Label("正在回答").AlignSelf(ui.Start).Margin(2, 0)
		}
		switch t.state {
		case turnDone:
			a.copyReply(c, t)
		case turnStopped, turnFailed:
			note, color := t.note, p.Text2
			if t.state == turnStopped {
				note, color = "已停止", p.Text3
			}
			ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
				Txt(c, note, FsSm, color).LineHeight(1.5).Selectable()
				ui.Row(c).Gap(2).Margin(0, 0, 0, -8).Children(func() {
					if t.inSettings && a.quietBtn(c, "打开设置").Clicked() {
						a.Settings = "assistant"
					}
					if last && a.quietBtn(c, "重试").Clicked() {
						a.retry(ch, d)
					}
				})
			})
		}
	})
}

// quietBtn is a button of text alone, for what follows a line in the
// conversation.
func (a *App) quietBtn(c *ui.Context, label string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c.Key(label)).Height(CtlSm).Padding(0, 8).Radius(Radius)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Hover)
	}
	a.glassButton(b, false)
	return b.Children(func() { Txt(c, label, FsSm, p.Text2).FontWeight(500).NoWrap() })
}

// copyReply copies a finished reply, showing for a moment that it did.
func (a *App) copyReply(c *ui.Context, t *chatTurn) {
	icon, tip := "copy", "复制"
	if at := t.copied; !at.IsZero() {
		if left := 1500*time.Millisecond - c.Now().Sub(at); left > 0 {
			icon, tip = "check", "已复制"
			c.After(left)
		}
	}
	if a.IconBtn(c, icon, tip, CtlSm).AlignSelf(ui.Start).Margin(-4, 0, 0, -5).Clicked() {
		c.WriteClipboard(t.reply())
		t.copied = c.Now()
	}
}

// toolLine is one tool call: what the assistant looked up, and no more.
func (a *App) toolLine(c *ui.Context, t *toolCall) {
	p := a.P()
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		if t.done || t.asking != nil {
			ui.Icon(c, Icon(toolIcon(t.name))).Size(13, 13).TextColor(p.Text3)
		} else {
			ui.Spinner(c).Size(12, 12).TextColor(p.Text3)
		}
		label := a.toolLabel(t)
		switch {
		case t.declined:
			label += "，未允许"
		case t.failed:
			label += "，没有结果"
		}
		Txt(c, label, FsSm, p.Text3).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
	})
}

// toolAsk is a call's question under its line: what it would write or
// open, and the person's answer.
func (a *App) toolAsk(c *ui.Context, ch *chat, t *toolCall, w float32) {
	p := a.P()
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Padding(10, 12).Radius(12).Background(a.macTone().Field).Children(func() {
		if d := t.asking.ask.Detail; d != "" {
			Txt(c, d, FsSm, p.Text2).LineHeight(1.5).MaxLines(8).Ellipsis("…").Selectable()
		}
		if pick := t.asking.ask.Choice; pick != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				Txt(c, pick.Label, FsSm, p.Text2).Shrink(0)
				a.choicePicker(c, pick, t.asking.pick)
			})
		}
		ui.Row(c).Gap(2).AlignItems(ui.Center).Margin(0, 0, 0, -8).Children(func() {
			yes := "允许"
			switch t.asking.ask.Kind {
			case assistant.Remove:
				yes = "允许删除"
			case assistant.Open:
				yes = "打开"
			}
			if a.quietBtn(c, "拒绝").Clicked() {
				t.answer(false)
				return
			}
			if t.asking.ask.Kind == assistant.Change && a.quietBtn(c, "本次对话都允许").Clicked() {
				ch.allowChanges = true
				t.answer(true)
				return
			}
			ui.Spacer(c)
			if a.PrimaryBtn(c, yes, "").Clicked() {
				t.answer(true)
			}
		})
	})
}

func toolIcon(name string) string {
	switch {
	case name == "search":
		return "search"
	case name == "read_webpage":
		return "globe"
	case strings.Contains(name, "journal"):
		return "calendar-days"
	case strings.Contains(name, "note"):
		return "file-text"
	case strings.Contains(name, "todo"):
		return "circle-check"
	case strings.Contains(name, "folder"):
		return "folder"
	case strings.Contains(name, "tag"):
		return "tag"
	case name == "get_overview":
		return "book-open"
	}
	return "wallet"
}

// toolLabel is a tool call in the person's words: the tool's own title
// and what it was asked for, as 搜索「东京」 or 读取《读书笔记》.
func (a *App) toolLabel(t *toolCall) string {
	var in struct{ Query, ID, Date, Tag, Title, Name, URL string }
	_ = json.Unmarshal(t.input, &in)
	switch {
	case in.Query != "":
		return t.title + "「" + in.Query + "」"
	case in.URL != "":
		return t.title + " " + strings.TrimPrefix(strings.TrimPrefix(in.URL, "https://"), "http://")
	case strings.HasSuffix(t.name, "_note") && in.ID != "" && a.Store != nil:
		name := Load(a, "assistant-note:"+in.ID, func() (string, error) {
			n, err := a.Store.GetNote(in.ID)
			switch {
			case err != nil || n == nil:
				return "", err
			case n.JournalDate != nil:
				return *n.JournalDate, nil
			case n.Title == "":
				return "无标题", nil
			}
			return n.Title, nil
		})
		if name != "" {
			// 《》 already says a note: 读取笔记 reads 读取《…》.
			return strings.TrimSuffix(t.title, "笔记") + "《" + name + "》"
		}
	case in.Date != "":
		return t.title + " " + in.Date
	case in.Tag != "":
		return t.title + " #" + strings.TrimPrefix(in.Tag, "#")
	case t.name == "create_note" && in.Title != "":
		return t.title + "《" + in.Title + "》"
	case in.Title != "":
		return t.title + "「" + in.Title + "」"
	case in.Name != "":
		return t.title + "「" + in.Name + "」"
	}
	return t.title
}

// composer is where a question is written: ↵ sends, ⇧↵ breaks the line,
// and while a reply comes the send button stops it.
func (a *App) composer(c *ui.Context, st *assistantUI, ch *chat, d EditorDoc) {
	p := a.P()
	running := ch.running()
	box := ui.Row(c).Shrink(0).Margin(0, 10, 10, 10).Padding(6, 6, 6, 12).Gap(6).Radius(16).AlignItems(ui.End)
	if p.Dark {
		box.Background(a.macTone().Field)
	} else {
		a.raised(box)
	}
	box.Children(func() {
		in := ui.TextAreaBase(c.Key("draft"), &ch.draft).Grow(1).MinWidth(0).Lines(1, 6).Margin(4, 0).
			FontSize(Fs).LineHeight(1.5).TextColor(p.Text).CaretColor(p.Accent).
			Placeholder("问点什么").PlaceholderColor(p.Text4).Label("提问")
		in.OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEnter && k.Mods == 0:
				if text := k.Text(); !ch.running() && strings.TrimSpace(text) != "" {
					k.SetText("")
					a.ask(ch, d, text)
				}
				return true
			case k.Key == ui.KeyEscape && ch.running():
				ch.stop()
				return true
			}
			return false
		})
		if st.focus {
			in.Focus()
			st.focus = false
		}
		icon, tip := "arrow-up", "发送"
		if running {
			icon, tip = "square", "停止"
		}
		idle := !running && strings.TrimSpace(ch.draft) == ""
		send := ui.ButtonBase(c.Key("send")).Size(Ctl, Ctl).Shrink(0).Radius(Ctl / 2).Label(tip).Tooltip(tip).Disabled(idle)
		fill, glyph := p.Accent, p.AccentText
		switch {
		case idle:
			fill, glyph = a.macTone().Field, p.Text4
		case send.Hovered() || send.Pressed():
			fill = p.AccentHover
		}
		send.Background(fill)
		a.glassButton(send, true)
		send.Children(func() {
			size := float32(15)
			if running {
				size = 11
			}
			ui.Icon(c, Icon(icon)).Size(size, size).TextColor(glyph)
		})
		if send.Clicked() {
			if running {
				ch.stop()
			} else {
				text := ch.draft
				ch.draft = ""
				a.ask(ch, d, text)
			}
		}
	})
}

// chatMarkdown are the reply's Markdown options at the panel's size, made
// again when the palette changes.
func (a *App) chatMarkdown(c *ui.Context, st *assistantUI) *markdown.Options {
	p := a.P()
	key := fmt.Sprint(p.Dark, p.Accent)
	if st.mdKey != key {
		st.mdKey = key
		th := markdown.DefaultTheme(c.Theme())
		th.FontSize = Fs
		th.LineHeight = 1.6
		th.Text, th.Muted, th.Strong = p.Text, p.Text3, p.Text
		th.Link = p.Accent
		th.CodeBackground = a.macTone().Field
		th.CodeBlockBackground, th.CodeBlockBorder = a.macTone().Field, ui.Transparent
		th.QuoteBar, th.QuoteText = a.macTone().Sep, p.Text2
		th.Rule = a.macTone().Sep
		th.Headings[0] = markdown.HeadingStyle{Size: 1.2308, Weight: 600, Top: 1.1, Bottom: 0.3}
		th.Headings[1] = markdown.HeadingStyle{Size: 1.1538, Weight: 600, Top: 1.1, Bottom: 0.25}
		th.Headings[2] = markdown.HeadingStyle{Size: 1.0769, Weight: 600, Top: 1, Bottom: 0.2}
		st.md = markdown.Options{Theme: th, WrapCode: true}
	}
	return &st.md
}

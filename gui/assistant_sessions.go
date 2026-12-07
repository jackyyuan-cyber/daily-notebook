package gui

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"daily-notebook/internal/assistant"

	"github.com/egoist/mygo/ui"
)

// The assistant's conversations, each about one document. They are kept on
// this Mac (AssistantAPI.Sessions) and read when the panel or the settings
// first need them; one is saved each time a turn of it ends. A document may
// have had several: the panel shows the one chosen for it, else its latest.

// loadChats reads the conversations kept on this Mac, once.
func (a *App) loadChats(st *assistantUI) {
	api := a.assistantAPI()
	if st.loaded || api == nil {
		return
	}
	st.loaded = true
	kept, err := api.Sessions()
	if err != nil {
		log.Printf("gui: the assistant's conversations: %v", err)
		return
	}
	for _, s := range kept {
		st.chats = append(st.chats, st.chatOf(s))
	}
}

// chatOf is a kept conversation as the panel holds it. The model is told
// of it what was kept: the finished turns, as words.
func (st *assistantUI) chatOf(s AssistantSession) *chat {
	ch := &chat{id: s.ID, doc: s.Doc, title: s.Title, updated: s.Updated}
	var said []assistant.Exchange
	for _, kept := range s.Turns {
		st.turns++
		t := &chatTurn{id: st.turns, ask: kept.Ask, note: kept.Note, state: turnDone}
		switch kept.State {
		case "stopped":
			t.state = turnStopped
		case "failed":
			t.state = turnFailed
		}
		for _, part := range kept.Parts {
			if part.Tool == "" {
				t.parts = append(t.parts, chatPart{text: part.Text})
				continue
			}
			t.parts = append(t.parts, chatPart{tool: &toolCall{
				name: part.Tool, title: part.Line, done: true, failed: part.Failed, declined: part.Declined,
			}})
		}
		if t.state == turnDone {
			said = append(said, assistant.Exchange{Ask: t.ask, Reply: t.reply()})
		}
		ch.turns = append(ch.turns, t)
	}
	ch.thread = assistant.Resume(said)
	return ch
}

// sessionOf is ch as it is kept: its turns that have ended.
func (a *App) sessionOf(ch *chat) AssistantSession {
	s := AssistantSession{ID: ch.id, Doc: ch.doc, Title: ch.title, Updated: ch.updated}
	for _, t := range ch.turns {
		kept := AssistantTurn{Ask: t.ask, Note: t.note, State: "done"}
		switch t.state {
		case turnRunning:
			continue
		case turnStopped:
			kept.State = "stopped"
		case turnFailed:
			kept.State = "failed"
		}
		for _, part := range t.parts {
			if part.tool == nil {
				kept.Parts = append(kept.Parts, AssistantPart{Text: part.text})
				continue
			}
			kept.Parts = append(kept.Parts, AssistantPart{
				Tool: part.tool.name, Line: a.toolLabel(part.tool), Failed: part.tool.failed, Declined: part.tool.declined,
			})
		}
		s.Turns = append(s.Turns, kept)
	}
	return s
}

// keepChat saves ch as it stands, off the window's thread.
func (a *App) keepChat(ch *chat) {
	api := a.assistantAPI()
	if api == nil || ch.id == "" || ch.deleted {
		return
	}
	ch.updated = time.Now().UnixMilli()
	if title := a.docTitle(ch.doc); title != "" {
		ch.title = title
	}
	s := a.sessionOf(ch)
	go func() {
		if err := api.SaveSession(s); err != nil {
			log.Printf("gui: keeping a conversation: %v", err)
		}
	}()
}

// docTitle names a document: a note's title, a journal's day; "" for one
// that is gone.
func (a *App) docTitle(d AssistantDoc) string {
	if d.Kind == "journal" {
		if day, err := time.Parse("2006-01-02", d.Date); err == nil {
			return day.Format("1月2日") + "的日记"
		}
		return d.Date
	}
	if a.Store == nil {
		return ""
	}
	n, err := a.Store.GetNote(d.ID)
	switch {
	case err != nil || n == nil:
		return ""
	case n.Title == "":
		return "无标题"
	}
	return n.Title
}

func newChatID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102t150405") + "-" + hex.EncodeToString(b)
}

// name is what a conversation goes by: its first question.
func (ch *chat) name() string {
	if len(ch.turns) == 0 {
		return "新对话"
	}
	return strings.Join(strings.Fields(ch.turns[0].ask), " ")
}

// recent are the conversations, the one last talked in first.
func (st *assistantUI) recent() []*chat {
	out := slices.Clone(st.chats)
	slices.SortStableFunc(out, func(x, y *chat) int { return cmp.Compare(y.updated, x.updated) })
	return out
}

// chatFor is the conversation showing beside the document of key: the one
// chosen for it, else the latest it had, else a new one, which joins the
// others at its first question.
func (a *App) chatFor(st *assistantUI, key string, d AssistantDoc) *chat {
	if ch := st.current[key]; ch != nil {
		return ch
	}
	a.loadChats(st)
	ch := &chat{doc: d}
	for _, x := range st.recent() {
		if x.doc == d {
			ch = x
			break
		}
	}
	st.current[key] = ch
	return ch
}

// showChat goes to a conversation: it opens its document, with the panel
// beside it showing the conversation.
func (a *App) showChat(ch *chat) {
	st := assistantOf(a)
	key := docKey(EditorDoc{Kind: ch.doc.Kind, ID: ch.doc.ID, Date: ch.doc.Date})
	if ch.doc.Kind == "journal" {
		a.OpenJournal(ch.doc.Date, false)
	} else {
		if a.Store == nil {
			return
		}
		if n, err := a.Store.GetNote(ch.doc.ID); err != nil || n == nil || n.DeletedAt != nil {
			a.Toast("这段对话的笔记已经不在了")
			return
		}
		a.OpenNote(ch.doc.ID, false)
	}
	st.current[key], st.open[key], st.focus = ch, true, true
	a.Settings = ""
}

// deleteChats removes conversations, here and where they are kept.
func (a *App) deleteChats(chats []*chat) {
	st := assistantOf(a)
	var ids []string
	for _, ch := range chats {
		ch.stop()
		ch.deleted = true
		ids = append(ids, ch.id)
		for key, cur := range st.current {
			if cur == ch {
				delete(st.current, key)
			}
		}
	}
	st.chats = slices.DeleteFunc(st.chats, func(ch *chat) bool { return ch.deleted })
	if api := a.assistantAPI(); api != nil && len(ids) > 0 {
		go func() {
			if err := api.DeleteSessions(ids); err != nil {
				log.Printf("gui: deleting conversations: %v", err)
			}
		}()
	}
}

// cutRunes is s within n characters, with … for what was cut.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// chatSwitch is the panel's heading: the conversation showing, and under
// it the recent ones to go to, each with its document.
func (a *App) chatSwitch(c *ui.Context, st *assistantUI, ch *chat) {
	p := a.P()
	if len(st.chats) == 0 {
		Txt(c, "助手", FsSm, p.Text2).FontWeight(600)
		return
	}
	b := ui.ButtonBase(c.Key("chats")).Height(CtlSm).Padding(0, 6).Margin(0, 0, 0, -6).Gap(4).Radius(RadiusSm).
		AlignItems(ui.Center).Shrink(1).MinWidth(0).Label("对话列表").Tooltip("切换对话")
	a.fadeHover(b)
	if b.Hovered() {
		b.Background(p.Hover)
	}
	b.Children(func() {
		Txt(c, ch.name(), FsSm, p.Text2).FontWeight(600).MaxLines(1).Ellipsis("…").Shrink(1).MinWidth(0)
		ui.Icon(c, Icon("chevron-down")).Size(11, 11).TextColor(p.Text3).Shrink(0)
	})
	// Drawn in the window, as the ledger's switcher of trips is: the
	// document's name trails each conversation.
	b.PopoverMenuButton(func(m *ui.Menu) {
		const most = 12
		recent := st.recent()
		for i, x := range recent {
			if i == most {
				break
			}
			if m.Item(cutRunes(x.name(), 22)).ID("s:" + x.id).Trailing(cutRunes(x.title, 10)).Checked(x == ch).Chosen() {
				a.showChat(x)
			}
		}
		m.Separator()
		label := "全部对话…"
		if len(recent) > most {
			label = "全部 " + strconv.Itoa(len(recent)) + " 段对话…"
		}
		if m.Item(label).ID("all").Chosen() {
			a.Settings = "history"
		}
	}, ui.PopoverMenuButtonOptions{Panel: popIn})
}

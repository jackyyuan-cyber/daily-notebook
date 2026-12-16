package gui

import (
	"fmt"
	"log"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The mail module: what the daily sort made of the Gmail inboxes connected
// in Settings → 邮件. The list column has the categories and, with more
// than one account, the accounts; the page lists a category's messages by
// day, a line each saying what the message is; the selected one opens in a
// drawer with what a bill asks for and a way to Gmail, where the mail is
// read and answered. Nothing here changes the mail itself.

type mailCat struct {
	Key, Label, Icon string
}

// mailCats are the views, the sort's categories and then all of them.
var mailCats = []mailCat{
	{store.MailImportant, "值得看", "star"},
	{store.MailBill, "账单", "receipt"},
	{store.MailNotice, "通知", "bell"},
	{store.MailNews, "资讯", "newspaper"},
	{store.MailPromo, "推销", "megaphone"},
	{mailAll, "全部", "inbox"},
}

// mailAll is the view of every sorted message.
const mailAll = "all"

// mailShown bounds the rows a page builds.
const mailShown = 300

// mailSoonDays: a bill due this soon shows its day in the accent.
const mailSoonDays = 3

func mailCatLabel(key string) string {
	for _, m := range mailCats {
		if m.Key == key {
			return m.Label
		}
	}
	return ""
}

type mailView struct {
	a *App
	// cat is the view shown, account the account ("" for all of them).
	cat, account string
	// sel is the message in the drawer.
	sel string
	// reveal scrolls the selected row into view in the next build.
	reveal bool
}

func init() {
	registerSection(SecMail, func(a *App) SectionView { return &mailView{a: a, cat: store.MailImportant} })
}

func (s *mailView) ListTitle() string { return "邮件" }

func (s *mailView) status() MailStatus {
	if api := s.a.mailAPI(); api != nil {
		return api.Status()
	}
	return MailStatus{}
}

// ListActions is 立即整理, a spinner while a sort runs.
func (s *mailView) ListActions(c *ui.Context) {
	a := s.a
	api := a.mailAPI()
	if api == nil || len(a.mailAccounts()) == 0 {
		return
	}
	if s.status().Running {
		ui.Row(c).Size(CtlSm, CtlSm).Center().Children(func() {
			ui.Spinner(c).Size(14, 14).TextColor(a.P().Text3).Label("正在整理")
		})
		return
	}
	if a.IconBtn(c, "refresh-cw", "立即整理", CtlSm).Clicked() {
		api.Run()
	}
}

func (s *mailView) counts() map[string]int64 {
	a := s.a
	if a.Store == nil {
		return nil
	}
	return Load(a, "mail-counts:"+s.account, func() (map[string]int64, error) { return a.Store.MailCounts(s.account) })
}

// List is the views with their counts and, with several, the accounts.
func (s *mailView) List(c *ui.Context) {
	a := s.a
	counts := s.counts()
	accts := a.mailAccounts()
	// An account removed while it was the one shown gives way to all.
	if s.account != "" {
		found := false
		for _, acct := range accts {
			found = found || acct.ID == s.account
		}
		if !found {
			s.account = ""
		}
	}
	ui.Scroll(c.Key("mail-nav")).Grow(1).Children(func() {
		ui.Column(c).Padding(4, 4, 16, 4).Gap(1).AlignItems(ui.Stretch).Children(func() {
			for _, m := range mailCats {
				var n int64
				if m.Key == mailAll {
					for _, k := range store.MailCategories {
						n += counts[k]
					}
				} else {
					n = counts[m.Key]
				}
				count := ""
				if n > 0 {
					count = fmt.Sprint(n)
				}
				if a.NavItem(c.Key("cat:"+m.Key), m.Icon, m.Label, count, s.cat == m.Key).Clicked() && s.cat != m.Key {
					s.cat, s.sel = m.Key, ""
				}
			}
			if len(accts) > 1 {
				a.GroupLabel(c, "邮箱").Margin(12, 0, 0, 0)
				pick := func(id, label string) {
					r := ui.ButtonBase(c.Key("acct:"+id)).FillWidth().Height(RowH).Padding(0, 8).Gap(8).Radius(RadiusLg).Justify(ui.Start).Label(label)
					on := s.account == id
					p := a.P()
					color := p.Text2
					switch {
					case on:
						r.Background(p.Active)
						color = p.Text
					case r.Hovered():
						r.Background(p.Hover)
						color = p.Text
					}
					a.fadeHover(r)
					r.Children(func() {
						Txt(c, label, Fs, color).SingleLine().Grow(1).MinWidth(0)
						if on {
							ui.Icon(c, Icon("check")).Size(13, 13).TextColor(p.Text3)
						}
					})
					if r.Clicked() && !on {
						s.account, s.sel = id, ""
					}
				}
				pick("", "全部邮箱")
				for _, acct := range accts {
					pick(acct.ID, acct.Email)
				}
			}
		})
	})
}

func (s *mailView) messages() []store.MailMessage {
	a := s.a
	if a.Store == nil {
		return nil
	}
	cat := s.cat
	if cat == mailAll {
		cat = ""
	}
	return Load(a, "mail:"+s.cat+":"+s.account, func() ([]store.MailMessage, error) {
		return a.Store.ListMail(store.MailFilter{Category: cat, AccountID: s.account})
	})
}

// Page is the view's messages and, beside them, the drawer of the selected one.
func (s *mailView) Page(c *ui.Context) {
	a := s.a
	msgs := s.messages()
	if len(msgs) > mailShown {
		msgs = msgs[:mailShown]
	}
	status := s.status()
	accts := a.mailAccounts()
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("mail-main")).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			s.header(c, status, len(msgs))
			if status.Error != "" && !status.Running {
				s.problem(c, status.Error)
			}
			switch {
			case len(accts) == 0:
				a.Empty(c, "还没有连接邮箱", func() {
					if a.mailAPI() != nil && a.Btn(c, "连接 Gmail", "mail").Clicked() {
						a.Settings = "mail"
					}
				})
			case len(msgs) == 0 && status.Running:
				a.Empty(c, "正在整理", nil)
			case len(msgs) == 0:
				a.Empty(c, "没有邮件", nil)
			default:
				s.list(c, msgs, len(accts) > 1 && s.account == "")
			}
		})
		s.drawer(c, msgs, accts)
	})
	s.keys(c, msgs)
}

// header is the page's bar: the view's name and, to the right, what the
// sort is doing or when it last ran.
func (s *mailView) header(c *ui.Context, status MailStatus, n int) {
	a, p := s.a, s.a.P()
	a.PageHeader(c, func() {
		a.PageTitle(c, mailCatLabel(s.cat))
		ui.Spacer(c)
		note := ""
		switch {
		case status.Running:
			note = status.Step
		case s.counts()[""] > 0:
			note = fmt.Sprintf("%d 封待整理", s.counts()[""])
		case status.LastRunAt > 0:
			note = "整理于 " + relTime(status.LastRunAt)
		}
		if note != "" {
			Txt(c, note, FsSm, p.Text3).FontFeatures("tnum").NoWrap().Margin(0, 8, 0, 0)
		}
	})
}

// problem says why the last sort was not whole, with the way to the settings.
func (s *mailView) problem(c *ui.Context, text string) {
	a, p := s.a, s.a.P()
	ui.Row(c).Shrink(0).Margin(0, 20, 8, 20).Padding(8, 12).Gap(8).Radius(RadiusLg).Background(p.Red.Alpha(0.08)).AlignItems(ui.Start).Children(func() {
		Txt(c, text, FsSm, p.Text).LineHeight(1.5).Grow(1).MinWidth(0).Selectable()
		b := ui.ButtonBase(c).Radius(RadiusSm).Label("邮件设置")
		b.Children(func() {
			l := Txt(c, "邮件设置", FsSm, p.Accent).FontWeight(500).NoWrap().LineHeight(1.5)
			if b.Hovered() {
				l.Underline()
			}
		})
		if b.Clicked() {
			a.Settings = "mail"
		}
	})
}

// mailDay is the local day a message arrived on.
func mailDay(m store.MailMessage) string {
	return time.UnixMilli(m.ReceivedAt).Format("2006-01-02")
}

// list is the messages by day, each day's in a soft card.
func (s *mailView) list(c *ui.Context, msgs []store.MailMessage, showAccount bool) {
	a, p := s.a, s.a.P()
	emails := map[string]string{}
	if showAccount {
		for _, acct := range a.mailAccounts() {
			emails[acct.ID] = acct.Email
		}
	}
	sc := ui.Scroll(c.Key("mail-list:" + s.cat + ":" + s.account)).Grow(1)
	fresh := s.see(c, sc, msgs)
	sc.Children(func() {
		ui.Column(c).Padding(0, 20, 24, 20).AlignItems(ui.Stretch).Children(func() {
			for at := 0; at < len(msgs); {
				day := mailDay(msgs[at])
				end := at
				for end < len(msgs) && mailDay(msgs[end]) == day {
					end++
				}
				top := float32(16)
				if at == 0 {
					top = 4
				}
				Txt(c, friendlyDay(day), FsSm, p.Text3).FontWeight(500).Padding(top, 8, 6, 8)
				ui.Column(c.Key("day:" + day)).Padding(4).Gap(1).Radius(RadiusLg).Background(p.Surface2).AlignItems(ui.Stretch).Children(func() {
					for _, m := range msgs[at:end] {
						s.row(c, m, emails[m.AccountID], len(fresh) > 0, fresh[m.ID])
					}
				})
				at = end
			}
		})
	})
	s.reveal = false
}

// see records the listed messages as seen once the window has focus, so
// the sidebar's count of new mail drops, and returns the ones that were new
// on this visit to the list: they keep a dot until the list is left (the
// list's element holds them, and a frame that does not build it drops them).
func (s *mailView) see(c *ui.Context, list ui.Element, msgs []store.MailMessage) map[string]bool {
	a := s.a
	fresh := ui.Local(list, "fresh", func() map[string]bool { return map[string]bool{} })
	if fresh == nil {
		return nil
	}
	if !c.WindowActive() || a.Store == nil {
		return *fresh
	}
	var ids []string
	for _, m := range msgs {
		if m.Seen == 0 && !(*fresh)[m.ID] {
			(*fresh)[m.ID] = true
			ids = append(ids, m.ID)
		}
	}
	if err := a.Store.SeeMail(ids); err != nil {
		log.Printf("gui: mail seen: %v", err)
	}
	return *fresh
}

// mailLine is what a row says of a message: the sort's line, else its subject.
func mailLine(m store.MailMessage) string {
	switch {
	case m.Summary != "":
		return m.Summary
	case m.Subject != "":
		return m.Subject
	}
	return "无标题"
}

// row is a message: who wrote and what it is; a bill shows what is owed
// and by when in place of the time. A message new on this visit has a dot
// at the right end; in a list with one, every row keeps its place (slot),
// so the times stay in line.
func (s *mailView) row(c *ui.Context, m store.MailMessage, account string, slot, fresh bool) {
	a, p := s.a, s.a.P()
	active := m.ID == s.sel
	r := ui.ButtonBase(c.Key(m.ID)).FillWidth().MinHeight(48).Padding(6, 12).Gap(12).Radius(Radius).
		AlignItems(ui.Center).Justify(ui.Start).Label(m.Sender + "：" + mailLine(m))
	a.glassRowStates(r, active)
	if r.Clicked() {
		if active {
			s.sel = ""
		} else {
			s.sel = m.ID
		}
	}
	if active && s.reveal {
		r.ScrollIntoView()
	}
	r.Children(func() {
		if active {
			a.glassSelection(c, "mail:"+s.cat, Radius)
		}
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				Txt(c, m.Sender, Fs, p.Text).FontWeight(500).SingleLine().MinWidth(0).Shrink(1)
				tag := ""
				if s.cat == mailAll {
					tag = mailCatLabel(m.Category)
				}
				if account != "" {
					tag = strings.TrimPrefix(tag+" · "+account, " · ")
				}
				if tag != "" {
					Txt(c, tag, FsXs, p.Text3).SingleLine().MinWidth(0).Shrink(2)
				}
			})
			Txt(c, mailLine(m), FsSm, p.Text2).SingleLine().MinWidth(0)
		})
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			s.rowEnd(c, m)
			switch {
			case fresh:
				ui.Box(c).Size(6, 6).Shrink(0).Radius(3).Background(p.Accent).Role(ui.RoleImage).Label("新邮件")
			case slot:
				ui.Box(c).Size(6, 6).Shrink(0)
			}
		})
	})
}

// rowEnd is the right of a row: the time, or what a bill owes and by when.
func (s *mailView) rowEnd(c *ui.Context, m store.MailMessage) {
	p := s.a.P()
	if m.Category == store.MailBill && (m.BillAmount != "" || m.BillDue != nil) {
		ui.Column(c).Gap(2).AlignItems(ui.End).Children(func() {
			if m.BillAmount != "" {
				Money(Txt(c, m.BillAmount, Fs, p.Text)).FontWeight(500).NoWrap()
			}
			if m.BillDue != nil {
				text, color := s.dueLabel(m)
				Txt(c, text, FsSm, color).FontFeatures("tnum").NoWrap()
			}
		})
		return
	}
	Txt(c, time.UnixMilli(m.ReceivedAt).Format("15:04"), FsSm, p.Text3).FontFeatures("tnum").NoWrap()
}

// todoOf is the live todo made of a bill, nil when there is none.
func (s *mailView) todoOf(m store.MailMessage) *store.Todo {
	a := s.a
	if m.TodoID == nil || a.Store == nil {
		return nil
	}
	t := Load(a, "mail-todo:"+*m.TodoID, func() (*store.Todo, error) { return a.Store.GetTodo(*m.TodoID) })
	if t == nil || t.DeletedAt != nil {
		return nil
	}
	return t
}

// dueLabel is when a bill is due and how pressing that is: red once the
// day has passed, the accent when it is days away, quiet when it is paid.
func (s *mailView) dueLabel(m store.MailMessage) (string, ui.Color) {
	p := s.a.P()
	due := *m.BillDue
	if t := s.todoOf(m); t != nil && t.Done != 0 {
		return "已付", p.Text3
	}
	switch {
	case due < today():
		return todoFriendlyDate(due) + " 已到期", p.Red
	case due <= todoAddDays(today(), mailSoonDays):
		return todoFriendlyDate(due) + " 到期", p.Accent
	}
	return todoFriendlyDate(due) + " 到期", p.Text3
}

func (s *mailView) selected(msgs []store.MailMessage) *store.MailMessage {
	for i := range msgs {
		if msgs[i].ID == s.sel {
			return &msgs[i]
		}
	}
	return nil
}

// open shows a message in Gmail.
func (s *mailView) open(m store.MailMessage) {
	a := s.a
	api := a.mailAPI()
	if api == nil {
		return
	}
	id := m.ID
	go func() {
		if err := api.Open(id); err != nil {
			a.Toast(err.Error())
		}
	}()
}

// billTodo makes a todo of a bill, due on the bill's day.
func (s *mailView) billTodo(c *ui.Context, m store.MailMessage) {
	a := s.a
	if a.Store == nil || s.todoOf(m) != nil {
		return
	}
	who := m.BillPayee
	if who == "" {
		who = m.Sender
	}
	title := strings.TrimSpace("付 " + who + " " + m.BillAmount)
	id, err := a.Store.CreateTodo(title, m.BillDue)
	if err != nil {
		a.Toast("新建待办失败")
		return
	}
	note := "来自邮件：" + m.Subject
	_ = a.Store.UpdateTodo(id, store.TodoPatch{Note: &note})
	_ = a.Store.SetMailTodo(m.ID, id)
	a.Changed()
	c.ToastAction("已记到待办", "查看", func() { s.showTodo(id) })
}

func (s *mailView) showTodo(id string) {
	a := s.a
	a.Go(SecTodos)
	a.SetTodoFilter("all")
	a.TodoID = id
}

// move puts a message the sort misplaced in another category.
func (s *mailView) move(m store.MailMessage, cat string) {
	a := s.a
	if a.Store == nil || m.Category == cat {
		return
	}
	if err := a.Store.SortMail([]store.MailVerdict{{ID: m.ID, Category: cat, Summary: m.Summary}}); err != nil {
		a.Toast("没有移动")
		return
	}
	a.Changed()
}

// drawer is the selected message: its subject and sender, the sort's line,
// what a bill asks for, Gmail's first words of it, and its category.
func (s *mailView) drawer(c *ui.Context, msgs []store.MailMessage, accts []store.MailAccount) {
	a, p := s.a, s.a.P()
	m := s.selected(msgs)
	if m == nil {
		s.sel = ""
		return
	}
	ui.Column(c.Key("mail-drawer")).Width(360).Shrink(0).Background(p.BgList).AlignItems(ui.Stretch).
		Transition(ui.ElementTransition{Enter: &ui.Motion{X: 4}}).Children(func() {
		ui.Row(c).Height(TitlebarH).Shrink(0).Gap(6).Padding(0, 8, 0, 16).AlignItems(ui.Center).DragWindow().Children(func() {
			at := time.UnixMilli(m.ReceivedAt)
			Txt(c, friendlyDay(at.Format("2006-01-02"))+" "+at.Format("15:04"), FsSm, p.Text3).FontFeatures("tnum").NoWrap()
			ui.Spacer(c)
			if a.mailAPI() != nil && a.IconBtn(c, "external-link", "在 Gmail 中打开  ↵", CtlSm).Clicked() {
				s.open(*m)
			}
			if a.IconBtn(c, "x", "关闭  esc", CtlSm).Clicked() {
				s.sel = ""
			}
		})
		ui.Scroll(c.Key("mail-detail-" + m.ID)).Grow(1).Children(func() {
			ui.Column(c).Padding(4, 16, 24, 16).Gap(20).AlignItems(ui.Stretch).Children(func() {
				ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
					subject := m.Subject
					if subject == "" {
						subject = "无标题"
					}
					Txt(c, subject, FsH3, p.Text).FontWeight(600).LineHeight(1.3).Wrap().Selectable()
					ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
						Txt(c, m.Sender, Fs, p.Text2).SingleLine().Selectable()
						if m.SenderAddr != "" && m.SenderAddr != m.Sender {
							Txt(c, m.SenderAddr, FsSm, p.Text3).SingleLine().Selectable()
						}
						if len(accts) > 1 {
							for _, acct := range accts {
								if acct.ID == m.AccountID {
									Txt(c, "收件 "+acct.Email, FsSm, p.Text3).SingleLine()
								}
							}
						}
					})
				})
				if m.Category == store.MailBill {
					s.bill(c, *m)
				}
				section := func(label, text string) {
					if text == "" {
						return
					}
					ui.Column(c).Gap(4).AlignItems(ui.Stretch).Children(func() {
						Txt(c, label, FsSm, p.Text3).FontWeight(500)
						Txt(c, text, Fs, p.Text).LineHeight(1.6).Wrap().Selectable()
					})
				}
				section("摘要", m.Summary)
				section("开头", m.Snippet)
				ui.Column(c).Gap(6).AlignItems(ui.Stretch).Children(func() {
					Txt(c, "分类", FsSm, p.Text3).FontWeight(500)
					ui.Row(c).Gap(4).Wrap().AlignItems(ui.Center).Children(func() {
						for _, mc := range mailCats {
							if mc.Key == mailAll {
								continue
							}
							if s.catChip(c, mc.Label, m.Category == mc.Key).Clicked() {
								s.move(*m, mc.Key)
							}
						}
					})
				})
			})
		})
	})
}

// catChip is a category to move the message to: filled when it is the
// message's own.
func (s *mailView) catChip(c *ui.Context, label string, on bool) ui.Element {
	a, p := s.a, s.a.P()
	b := ui.ButtonBase(c.Key("chip:"+label)).Height(CtlSm).Padding(0, 10).Radius(CtlSm / 2).Background(a.macTone().Field).Label("归为" + label)
	color := p.Text2
	switch {
	case on:
		b.Background(p.AccentSoft)
		color = p.Accent
	case b.Hovered():
		b.Background(p.Active)
		color = p.Text
	}
	a.fadeHover(b)
	b.Children(func() {
		t := Txt(c, label, FsSm, color).NoWrap()
		if on {
			t.FontWeight(500)
		}
	})
	return b
}

// bill is what a bill asks for, the amount large, and the todo to make of it.
func (s *mailView) bill(c *ui.Context, m store.MailMessage) {
	a, p := s.a, s.a.P()
	ui.Column(c).Padding(16).Gap(12).Radius(RadiusLg).Background(p.BgMain).AlignItems(ui.Stretch).Children(func() {
		if m.BillChecked == 0 {
			Txt(c, "金额和到期日在下次整理时读取", FsSm, p.Text3)
		}
		if m.BillAmount != "" || m.BillPayee != "" {
			ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
				if m.BillPayee != "" {
					Txt(c, m.BillPayee, FsSm, p.Text3).SingleLine()
				}
				if m.BillAmount != "" {
					Money(Txt(c, m.BillAmount, FsH2, p.Text)).FontWeight(600).SingleLine().Selectable()
				}
			})
		}
		if m.BillDue != nil {
			text, color := s.dueLabel(m)
			Txt(c, text, Fs, color).FontFeatures("tnum")
		}
		if t := s.todoOf(m); t != nil {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("check")).Size(14, 14).TextColor(p.Green).Shrink(0)
				label := "已记到待办"
				if t.Done != 0 {
					label = "待办已完成"
				}
				Txt(c, label, FsSm, p.Text2).Grow(1)
				b := ui.ButtonBase(c).Radius(RadiusSm).Label("查看待办")
				b.Children(func() {
					l := Txt(c, "查看", FsSm, p.Accent).FontWeight(500).NoWrap()
					if b.Hovered() {
						l.Underline()
					}
				})
				if b.Clicked() {
					s.showTodo(t.ID)
				}
			})
			return
		}
		ui.Row(c).Children(func() {
			if a.PrimaryBtn(c, "记到待办", "circle-check").Tooltip("记到待办  T").Clicked() {
				s.billTodo(c, m)
			}
		})
	})
}

// keys are the list's keys, when nothing takes text and nothing is over
// the window: J / K / ↓ / ↑ move, ↵ or O opens the message in Gmail, T
// makes a bill a todo, and Escape closes the drawer.
func (s *mailView) keys(c *ui.Context, msgs []store.MailMessage) {
	a := s.a
	if a.SearchOpen || a.Settings != "" || a.QuickTxOpen || a.ShareNoteID != "" || c.FocusTakesText() || len(msgs) == 0 {
		return
	}
	i := -1
	for k, m := range msgs {
		if m.ID == s.sel {
			i = k
		}
	}
	move := func(k int) {
		if k >= 0 && k < len(msgs) && msgs[k].ID != s.sel {
			s.sel, s.reveal = msgs[k].ID, true
		}
	}
	if c.Shortcut(0, ui.KeyJ) || c.Shortcut(0, ui.KeyDown) {
		move(min(i+1, len(msgs)-1))
	}
	if c.Shortcut(0, ui.KeyK) || c.Shortcut(0, ui.KeyUp) {
		move(max(i-1, 0))
	}
	if i < 0 {
		return
	}
	cur := msgs[i]
	switch {
	case c.Shortcut(0, ui.KeyEnter) || c.Shortcut(0, ui.KeyO):
		s.open(cur)
	case c.Shortcut(0, ui.KeyT):
		if cur.Category == store.MailBill {
			s.billTodo(c, cur)
		}
	case c.Shortcut(0, ui.KeyEscape):
		s.sel = ""
	}
}

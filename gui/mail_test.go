package gui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// fakeMailSvc is the mail service: it keeps what the window asked of it.
type fakeMailSvc struct {
	st *store.Store

	mu       sync.Mutex
	status   MailStatus
	setups   []MailSetup
	runs     int
	opened   []string
	removed  []string
	connect  func(ctx context.Context) (string, error)
	saveFail error
}

func (f *fakeMailSvc) Status() MailStatus { f.mu.Lock(); defer f.mu.Unlock(); return f.status }
func (f *fakeMailSvc) Configure(in MailSetup) (MailStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveFail != nil {
		return MailStatus{}, f.saveFail
	}
	f.setups = append(f.setups, in)
	f.status.ClientID, f.status.Daily, f.status.At, f.status.Model = in.ClientID, in.Daily, in.At, in.Model
	f.status.HasSecret = f.status.HasSecret || in.ClientSecret != ""
	return f.status, nil
}
func (f *fakeMailSvc) Connect(ctx context.Context) (string, error) { return f.connect(ctx) }
func (f *fakeMailSvc) Remove(id string) error {
	f.mu.Lock()
	f.removed = append(f.removed, id)
	f.mu.Unlock()
	return f.st.RemoveMailAccount(id)
}
func (f *fakeMailSvc) Run() { f.mu.Lock(); f.runs++; f.mu.Unlock() }
func (f *fakeMailSvc) Open(id string) error {
	f.mu.Lock()
	f.opened = append(f.opened, id)
	f.mu.Unlock()
	return nil
}

func (f *fakeMailSvc) seen() (runs int, opened []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs, append([]string(nil), f.opened...)
}

// mailApp is an app with the mail service and, when seeded, two accounts
// whose mail of the last days has been sorted.
func mailApp(t *testing.T, theme string, seeded bool) (*App, *fakeMailSvc, map[string]string) {
	t.Helper()
	a := newTestApp(t, theme)
	f := &fakeMailSvc{st: a.Store, status: MailStatus{Ready: true, Daily: true, At: "08:00", ModelReady: true}}
	a.Svc.Get = func(name string) any {
		if name == "mail" {
			return f
		}
		return nil
	}
	answers(a).yes = true
	ids := map[string]string{}
	if !seeded {
		return a, f, ids
	}
	f.status.ClientID, f.status.HasSecret = "1-a.apps.googleusercontent.com", true
	f.status.LastRunAt = time.Now().Add(-40 * time.Minute).UnixMilli()
	me, err := a.Store.AddMailAccount("me@gmail.com")
	if err != nil {
		t.Fatal(err)
	}
	work, _ := a.Store.AddMailAccount("work@gmail.com")
	_ = a.Store.SetMailAccountRead(me.ID, 1, "")
	now := time.Now()
	at := func(daysAgo, hour int) int64 {
		d := now.AddDate(0, 0, -daysAgo)
		return time.Date(d.Year(), d.Month(), d.Day(), hour, 12, 0, 0, time.Local).UnixMilli()
	}
	type seed struct {
		acct, id, sender, addr, subject, snippet, cat, line string
		at                                                  int64
	}
	seeds := []seed{
		{me.ID, "cmb", "招商银行信用卡", "ccsvc@message.cmbchina.com", "招商银行信用卡电子账单", "尊敬的客户：您 12 月的信用卡账单已出，本期应还金额", store.MailBill, "12 月信用卡账单已出，需要还款", at(0, 7)},
		{me.ID, "zs", "张三", "zhangsan@example.com", "周五的评审会", "周五的评审会能不能改到下午三点？上午我有个冲突", store.MailImportant, "问周五评审会能否改到下午三点，需要回复", at(0, 9)},
		{work.ID, "hr", "人事部", "hr@example.com", "年度体检预约", "请在本周五前登录系统选择体检时间", store.MailImportant, "本周五前要预约年度体检", at(0, 8)},
		{me.ID, "sf", "顺丰速运", "no-reply@sf-express.com", "您的快件已签收", "您的快件已由本人签收", store.MailNotice, "快件已签收", at(0, 6)},
		{me.ID, "icloud", "Apple", "no_reply@email.apple.com", "你的 iCloud+ 订阅即将续期", "你的 iCloud+ 200GB 将于 12 月 15 日续期", store.MailBill, "iCloud+ 将在 12 月 15 日续费", at(1, 10)},
		{me.ID, "gh", "GitHub", "noreply@github.com", "[egoist/mygo] Release v0.10.1", "A new release is available", store.MailNews, "mygo 发布了 v0.10.1", at(1, 3)},
		{me.ID, "ls", "李四", "lisi@example.com", "合同修改稿", "附件是修改后的合同，请看第三条", store.MailImportant, "发来合同修改稿，请看第三条", at(1, 15)},
		{me.ID, "shop", "某某商城", "promo@shop.example.com", "年终大促 全场五折", "限时三天，错过再等一年", store.MailPromo, "年终促销广告", at(2, 11)},
		{me.ID, "power", "国家电网", "95598@sgcc.com.cn", "电费账单", "您 11 月的电费账单", store.MailBill, "11 月电费账单", at(2, 9)},
	}
	msgs := make([]store.MailMessage, len(seeds))
	vs := make([]store.MailVerdict, len(seeds))
	for i, s := range seeds {
		msgs[i] = store.MailMessage{AccountID: s.acct, GmailID: s.id, ThreadID: "t-" + s.id, Sender: s.sender, SenderAddr: s.addr, Subject: s.subject, Snippet: s.snippet, ReceivedAt: s.at}
		ids[s.id] = store.MailID(s.acct, s.id)
		vs[i] = store.MailVerdict{ID: ids[s.id], Category: s.cat, Summary: s.line}
	}
	if err := a.Store.AddMail(msgs); err != nil {
		t.Fatal(err)
	}
	if err := a.Store.SortMail(vs); err != nil {
		t.Fatal(err)
	}
	soon := todoAddDays(today(), 2)
	_ = a.Store.SetMailBill(ids["cmb"], store.MailBillInfo{Bill: true, Payee: "招商银行信用卡", Amount: "¥1,234.56", Due: todoAddDays(today(), 12)})
	_ = a.Store.SetMailBill(ids["icloud"], store.MailBillInfo{Bill: true, Payee: "iCloud+", Amount: "¥21.00", Due: soon})
	_ = a.Store.SetMailBill(ids["power"], store.MailBillInfo{Bill: true, Payee: "国家电网", Amount: "¥88.20", Due: todoAddDays(today(), -1)})
	a.Go(SecMail)
	return a, f, ids
}

// TestMailLists: the views list their messages by day, and the accounts
// narrow them.
func TestMailLists(t *testing.T) {
	a, f, _ := mailApp(t, "light", true)
	tt := newTester(a)
	settle(tt)
	// 值得看 first: who wrote and what it is, not the subject.
	for _, want := range []string{"张三", "问周五评审会能否改到下午三点，需要回复", "人事部", "李四", "今天", "昨天"} {
		if !tt.HasText(want) {
			t.Errorf("值得看 lacks %q; texts %q", want, tt.Texts())
		}
	}
	if tt.HasText("顺丰速运") || tt.HasText("周五的评审会") {
		t.Errorf("值得看 shows another category's mail or a subject: %q", tt.Texts())
	}
	snapshot(t, tt, "mail-light-important")

	// One account only.
	if err := tt.Click("work@gmail.com"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("人事部") || tt.HasText("张三") {
		t.Errorf("work's mail: %q", tt.Texts())
	}
	if err := tt.Click("全部邮箱"); err != nil {
		t.Fatal(err)
	}

	// Bills show what is owed and by when; the one past its day says so.
	if err := tt.Click("账单"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{"¥1,234.56", "¥21.00", todoFriendlyDate(todoAddDays(today(), 2)) + " 到期", "昨天 已到期"} {
		if !tt.HasText(want) {
			t.Errorf("账单 lacks %q; texts %q", want, tt.Texts())
		}
	}
	snapshot(t, tt, "mail-light-bills")

	// 立即整理 asks the service.
	if err := tt.Click("立即整理"); err != nil {
		t.Fatal(err)
	}
	if runs, _ := f.seen(); runs != 1 {
		t.Errorf("%d runs", runs)
	}
	f.mu.Lock()
	f.status.Running, f.status.Step = true, "正在分类 20 / 45"
	f.mu.Unlock()
	tt.Frame()
	if !tt.HasText("正在分类 20 / 45") {
		t.Errorf("no step shown: %q", tt.Texts())
	}
	if _, ok := tt.Find("立即整理"); ok {
		t.Error("立即整理 offered while a sort runs")
	}
}

// TestMailNewBadge: the sidebar's 邮件 counts what was sorted into 值得看
// and 账单 and not yet on screen; a list on screen in the focused window
// counts as seen, its new rows keeping a dot until the list is left.
func TestMailNewBadge(t *testing.T) {
	a, _, _ := mailApp(t, "light", true)
	a.Go(SecTodos)
	tt := newTester(a)
	settle(tt)
	// Three in 值得看, three bills; the notice, news and promo are not counted.
	if _, ok := tt.Find("6 封新邮件"); !ok {
		t.Fatalf("no badge of 6; texts %q", tt.Texts())
	}

	// Looked at while another window has the focus, the mail stays new.
	tt.SetWindowActive(false)
	a.Go(SecMail)
	settle(tt)
	if _, ok := tt.Find("6 封新邮件"); !ok {
		t.Errorf("an unfocused window saw the mail")
	}
	tt.SetWindowActive(true)
	waitFor(t, tt, "值得看 to be seen", func() bool { _, ok := tt.Find("3 封新邮件"); return ok })
	if _, ok := tt.Find("新邮件"); !ok {
		t.Error("the new rows have no dot")
	}
	snapshot(t, tt, "mail-light-new")

	// The bills too: the badge goes.
	if err := tt.Click("账单"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the badge to go", func() bool { return a.mailUnseen() == 0 })
	settle(tt)
	if _, ok := tt.Find("3 封新邮件"); ok {
		t.Error("the badge stayed")
	}
	if _, ok := tt.Find("新邮件"); !ok {
		t.Error("the bills just seen have no dot")
	}

	// Back later, nothing is new.
	a.Go(SecTodos)
	settle(tt)
	a.Go(SecMail)
	settle(tt)
	if _, ok := tt.Find("新邮件"); ok {
		t.Error("a dot outlived the visit")
	}
}

// TestMailBillBecomesTodo: a bill's drawer makes a todo due on its day,
// once.
func TestMailBillBecomesTodo(t *testing.T) {
	a, f, ids := mailApp(t, "light", true)
	tt := newTester(a)
	settle(tt)
	if err := tt.Click("账单"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("12 月信用卡账单已出，需要还款"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	for _, want := range []string{"招商银行信用卡电子账单", "ccsvc@message.cmbchina.com", "收件 me@gmail.com", "记到待办", "摘要", "开头"} {
		if !tt.HasText(want) {
			t.Errorf("the drawer lacks %q; texts %q", want, tt.Texts())
		}
	}
	snapshot(t, tt, "mail-light-bill-drawer")
	if err := tt.Click("记到待办"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	todos, err := a.Store.ListTodos(store.TodosAll)
	if err != nil || len(todos) != 1 {
		t.Fatalf("todos %+v, %v", todos, err)
	}
	td := todos[0]
	if td.Title != "付 招商银行信用卡 ¥1,234.56" || td.DueDate == nil || *td.DueDate != todoAddDays(today(), 12) || td.Note != "来自邮件：招商银行信用卡电子账单" {
		t.Errorf("todo %+v", td)
	}
	if m, _ := a.Store.GetMail(ids["cmb"]); m.TodoID == nil || *m.TodoID != td.ID {
		t.Errorf("the bill is not tied to its todo: %+v", m)
	}
	if !tt.HasText("已记到待办") || tt.HasText("记到待办") && !tt.HasText("已记到待办") {
		t.Errorf("after: %q", tt.Texts())
	}
	if _, ok := tt.Find("记到待办"); ok {
		t.Error("记到待办 offered twice")
	}
	// Paid: the row says so in place of its day.
	_ = a.Store.SetTodoDone(td.ID, true)
	a.Changed()
	settle(tt)
	if !tt.HasText("已付") || !tt.HasText("待办已完成") {
		t.Errorf("a paid bill: %q", tt.Texts())
	}

	// ↵ opens the message in Gmail; J moves on.
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyJ)
	settle(tt)
	waitFor(t, tt, "the message to open", func() bool { _, opened := f.seen(); return len(opened) == 1 })
	if _, opened := f.seen(); opened[0] != ids["cmb"] {
		t.Errorf("opened %v", opened)
	}
	if !tt.HasText("你的 iCloud+ 订阅即将续期") {
		t.Errorf("J did not move to the next bill: %q", tt.Texts())
	}

	// The sort was wrong: the chip moves the message, out of this view.
	clickRole(t, tt, ui.RoleButton, "归为通知")
	settle(tt)
	if m, _ := a.Store.GetMail(ids["icloud"]); m.Category != store.MailNotice {
		t.Errorf("moved to %q", m.Category)
	}
}

// TestMailEmpty: with no account the page says so and leads to the settings.
func TestMailEmpty(t *testing.T) {
	a, _, _ := mailApp(t, "light", false)
	a.Go(SecMail)
	tt := newTester(a)
	settle(tt)
	if !tt.HasText("还没有连接邮箱") {
		t.Fatalf("texts %q", tt.Texts())
	}
	snapshot(t, tt, "mail-light-empty")
	if err := tt.Click("连接 Gmail"); err != nil {
		t.Fatal(err)
	}
	if a.Settings != "mail" {
		t.Errorf("settings page %q", a.Settings)
	}
}

// TestMailSettings: the client is saved, an account connected in the
// browser and removed again.
func TestMailSettings(t *testing.T) {
	a, f, _ := mailApp(t, "light", false)
	a.Settings = "mail"
	tt := newTester(a)
	settle(tt)
	snapshot(t, tt, "mail-settings-light-new")
	// No client yet: nothing to connect with.
	if tt.Click("连接 Gmail 账号") == nil {
		tt.Frame()
	}
	if !tt.HasText("先保存 Google 客户端") {
		t.Errorf("texts %q", tt.Texts())
	}
	clickRole(t, tt, ui.RoleTextField, "客户端 ID")
	tt.Type("1-a.apps.googleusercontent.com")
	clickRole(t, tt, ui.RoleTextField, "客户端密钥")
	tt.Type("GOCSPX-x")
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the client to be saved", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.setups) == 1 })
	if got := f.setups[0]; got != (MailSetup{ClientID: "1-a.apps.googleusercontent.com", ClientSecret: "GOCSPX-x", Daily: true, At: "08:00"}) {
		t.Errorf("saved %+v", got)
	}

	// The sign-in waits in the browser, and can be given up.
	f.connect = func(ctx context.Context) (string, error) { <-ctx.Done(); return "", ctx.Err() }
	if err := tt.Click("连接 Gmail 账号"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("在浏览器里完成登录") {
		t.Fatalf("texts %q", tt.Texts())
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the sign-in to end", func() bool { return !tt.HasText("在浏览器里完成登录") })

	// Google said no.
	f.connect = func(context.Context) (string, error) { return "", errors.New("已取消登录") }
	_ = tt.Click("连接 Gmail 账号")
	waitFor(t, tt, "the refusal to show", func() bool { return tt.HasText("已取消登录") })

	// Signed in.
	f.connect = func(context.Context) (string, error) {
		acct, err := a.Store.AddMailAccount("me@gmail.com")
		return acct.Email, err
	}
	_ = tt.Click("连接 Gmail 账号")
	waitFor(t, tt, "the account to show", func() bool { return tt.HasText("me@gmail.com") })
	settle(tt)
	snapshot(t, tt, "mail-settings-light-connected")

	if err := tt.Click("移除"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, "the account to go", func() bool {
		return !tt.HasText("me@gmail.com") || strings.Contains(strings.Join(tt.Texts(), " "), "已移除")
	})
	if accts, _ := a.Store.ListMailAccounts(); len(accts) != 0 || len(f.removed) != 1 {
		t.Errorf("accounts %+v, removed %v", accts, f.removed)
	}
}

// TestMailDark draws the module in the dark, for the eye.
func TestMailDark(t *testing.T) {
	a, f, _ := mailApp(t, "dark", true)
	f.status.Error = "work@gmail.com：授权已失效，请重新连接这个邮箱"
	tt := newTester(a)
	settle(tt)
	if err := tt.Click("全部"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if err := tt.Click("iCloud+ 将在 12 月 15 日续费"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("授权已失效，请重新连接这个邮箱") && !tt.HasText("work@gmail.com：授权已失效，请重新连接这个邮箱") {
		t.Errorf("the failure does not show: %q", tt.Texts())
	}
	snapshot(t, tt, "mail-dark-all-drawer")
}

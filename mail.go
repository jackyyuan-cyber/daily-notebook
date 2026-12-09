package main

// Mail is the mail module's service: it connects Gmail accounts (the
// person signs in with Google in their browser), and once a day reads what
// is new in each inbox and has the assistant's model sort it
// (internal/mailsort): a category and a line for every message, and for a
// bill who is owed, how much and by when.
//
// What is kept where:
//   - mail.json in the data folder: the OAuth client's id, the schedule,
//     the model and when the last sort ran;
//   - the Keychain: the OAuth client's secret and one refresh token an
//     account;
//   - the store (mail_accounts, mail_messages): the accounts and what the
//     lists show of each message. Not synced.
//
// The mail itself stays at Gmail, which this app can only read
// (gmail.Scope). What a sort sends to the model service set in Settings →
// AI 助手: every new message's sender, subject and Gmail's first words of
// it, and the text of the ones sorted as bills.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/gmail"
	"daily-notebook/internal/mailsort"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
)

const (
	secretMailClient = "mail-client-secret"
	// secretMailToken is an account's refresh token: this, a dot and its id.
	secretMailToken = "mail-token"

	defaultMailAt = "08:00"
	// mailKeepDays is how much of an inbox the lists hold: every read
	// lists the messages of that many days, so an account connected today
	// shows its last month, and whatever an earlier read missed comes in
	// with the next.
	mailKeepDays = 30
	// mailMaxNew bounds the messages of one account, the newest first.
	mailMaxNew = 500
	// mailBillText is how much of a bill's text the model reads.
	mailBillText   = 6000
	mailMaxBills   = 40
	mailMaxSort    = 600
	mailFetchers   = 4
	mailSignInWait = 5 * time.Minute
	mailRunTimeout = 20 * time.Minute
	mailAskTimeout = 3 * time.Minute
)

func mailTokenName(accountID string) string { return secretMailToken + "." + accountID }

// mailSettings is mail.json.
type mailSettings struct {
	ClientID string `json:"clientId,omitempty"`
	// DailyOff turns the daily sort off: it is on until turned off.
	DailyOff bool   `json:"dailyOff,omitempty"`
	At       string `json:"at,omitempty"`
	Model    string `json:"model,omitempty"`
	// LastDay is the day (YYYY-MM-DD) the daily sort last started on.
	LastDay   string `json:"lastDay,omitempty"`
	LastRunAt int64  `json:"lastRunAt,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

func (s mailSettings) at() string {
	if s.At == "" {
		return defaultMailAt
	}
	return s.At
}

// Mail is the service behind gui.MailAPI.
type Mail struct {
	store *store.Store
	// asker gives the model to sort with (Assistant.asker), which may wait
	// for the Keychain; modelReady says, without waiting, that there is one.
	asker      func(model string) (mailsort.Asker, error)
	modelReady func() bool

	// What tests replace: Google's addresses, the browser and the clock.
	endpoints gmail.Endpoints
	open      func(url string) error
	now       func() time.Time

	load    sync.Once
	mu      sync.Mutex
	started bool
	loaded  bool
	set     mailSettings
	secret  string

	connecting bool
	running    bool
	step       string
	stop       chan struct{}
}

var _ gui.MailAPI = (*Mail)(nil)

func newMail(st *store.Store, a *Assistant) *Mail {
	return &Mail{
		store: st, asker: a.asker, modelReady: func() bool { return a.Status().Configured },
		open: mygo.Shell.OpenExternal, now: time.Now,
	}
}

func mailSettingsPath() string { return filepath.Join(currentEnv.DataDir, "mail.json") }

func (m *Mail) read() {
	var set mailSettings
	if data, err := os.ReadFile(mailSettingsPath()); err == nil {
		_ = json.Unmarshal(data, &set)
	}
	secret := ""
	if set.ClientID != "" {
		if b, err := secrets.Get(secretMailClient); err == nil {
			secret = string(b)
		}
	}
	m.mu.Lock()
	m.set, m.secret, m.loaded = set, secret, true
	m.mu.Unlock()
	m.changed()
}

// changed draws the window again: the status is read every frame.
func (m *Mail) changed() {
	if app != nil {
		app.Invalidate()
	}
}

// save writes the settings. The caller holds mu.
func (m *Mail) save() error {
	data, _ := json.Marshal(m.set)
	return os.WriteFile(mailSettingsPath(), data, 0o600)
}

func (m *Mail) status() gui.MailStatus {
	return gui.MailStatus{
		Ready: m.loaded, ClientID: m.set.ClientID, HasSecret: m.secret != "",
		Daily: !m.set.DailyOff, At: m.set.at(), Model: m.set.Model,
		Connecting: m.connecting, Running: m.running, Step: m.step,
		Error: m.set.LastError, LastRunAt: m.set.LastRunAt,
	}
}

// Status returns the settings as read so far; the first call starts
// reading them.
func (m *Mail) Status() gui.MailStatus {
	m.mu.Lock()
	if !m.loaded && !m.started {
		m.started = true
		go m.load.Do(m.read)
	}
	st := m.status()
	m.mu.Unlock()
	if m.modelReady != nil {
		st.ModelReady = m.modelReady()
	}
	return st
}

var (
	mailClientID = regexp.MustCompile(`^[0-9A-Za-z_-]+\.apps\.googleusercontent\.com$`)
	mailClock    = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
)

// Configure saves the form: the client's secret, when one is given, in the
// Keychain, the rest in the data folder.
func (m *Mail) Configure(in gui.MailSetup) (gui.MailStatus, error) {
	m.load.Do(m.read)
	id, secret := strings.TrimSpace(in.ClientID), strings.TrimSpace(in.ClientSecret)
	at := strings.TrimSpace(in.At)
	if at == "" {
		at = defaultMailAt
	}
	switch {
	case id != "" && !mailClientID.MatchString(id):
		return gui.MailStatus{}, errors.New("客户端 ID 应以 .apps.googleusercontent.com 结尾")
	case !mailClock.MatchString(at):
		return gui.MailStatus{}, errors.New("时间写成 08:00 这样")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id == "" && secret != "" {
		return gui.MailStatus{}, errors.New("请填写客户端 ID")
	}
	if secret != "" {
		if err := secrets.Set(secretMailClient, []byte(secret)); err != nil {
			return gui.MailStatus{}, fmt.Errorf("保存密钥到钥匙串失败：%w", err)
		}
		m.secret = secret
	}
	set := m.set
	set.ClientID, set.DailyOff, set.Model = id, !in.Daily, strings.TrimSpace(in.Model)
	set.At = at
	if at == defaultMailAt {
		set.At = ""
	}
	was := m.set
	m.set = set
	if err := m.save(); err != nil {
		m.set = was
		return gui.MailStatus{}, err
	}
	return m.status(), nil
}

// oauth is the person's OAuth client, an error until both its halves are saved.
func (m *Mail) oauth() (*gmail.App, error) {
	m.load.Do(m.read)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set.ClientID == "" || m.secret == "" {
		return nil, errors.New("请先在「设置 → 邮件」填写 Google 的客户端 ID 和密钥")
	}
	return &gmail.App{ClientID: m.set.ClientID, ClientSecret: m.secret, Endpoints: m.endpoints}, nil
}

// Connect signs an account in and keeps its refresh token; then it sorts.
func (m *Mail) Connect(ctx context.Context) (string, error) {
	g, err := m.oauth()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	if m.connecting {
		m.mu.Unlock()
		return "", errors.New("浏览器里已经有一个登录在等待")
	}
	m.connecting = true
	m.mu.Unlock()
	m.changed()
	defer func() {
		m.mu.Lock()
		m.connecting = false
		m.mu.Unlock()
		m.changed()
	}()

	ctx, cancel := context.WithTimeout(ctx, mailSignInWait)
	defer cancel()
	tok, err := g.Authorize(ctx, m.open)
	if err != nil {
		return "", mailError(err)
	}
	email, err := g.ClientFor(tok).Email(ctx)
	if err != nil {
		return "", mailError(err)
	}
	before, _ := m.store.ListMailAccounts()
	acct, err := m.store.AddMailAccount(email)
	if err != nil {
		return "", err
	}
	if err := secrets.Set(mailTokenName(acct.ID), []byte(tok.Refresh)); err != nil {
		// An account without its token could never be read: take back the
		// one just added, leave one that was there.
		fresh := true
		for _, b := range before {
			fresh = fresh && b.ID != acct.ID
		}
		if fresh {
			_ = m.store.RemoveMailAccount(acct.ID)
		}
		return "", fmt.Errorf("保存令牌到钥匙串失败：%w", err)
	}
	// Signed in again, the account's last failure is over.
	_ = m.store.SetMailAccountRead(acct.ID, 0, "")
	m.Run()
	return acct.Email, nil
}

// Remove forgets an account: its token and its messages here. The grant
// itself stays at Google until the person removes it there.
func (m *Mail) Remove(accountID string) error {
	if err := secrets.Delete(mailTokenName(accountID)); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
		return fmt.Errorf("从钥匙串删除令牌失败：%w", err)
	}
	return m.store.RemoveMailAccount(accountID)
}

// Open shows a message's conversation in Gmail, in the account it is in.
func (m *Mail) Open(messageID string) error {
	msg, err := m.store.GetMail(messageID)
	if err != nil || msg == nil {
		return errors.New("这封邮件已不在列表里")
	}
	acct, err := m.store.GetMailAccount(msg.AccountID)
	if err != nil || acct == nil {
		return errors.New("这个邮箱已移除")
	}
	thread := msg.ThreadID
	if thread == "" {
		thread = msg.GmailID
	}
	return m.open("https://mail.google.com/mail/?authuser=" + url.QueryEscape(acct.Email) + "#all/" + url.PathEscape(thread))
}

// Run sorts now, in the background.
func (m *Mail) Run() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running, m.step = true, "准备中"
	m.mu.Unlock()
	m.changed()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), mailRunTimeout)
		defer cancel()
		err := m.run(ctx)
		m.mu.Lock()
		m.running, m.step = false, ""
		m.set.LastRunAt, m.set.LastError = m.now().UnixMilli(), ""
		if err != nil {
			m.set.LastError = mailError(err).Error()
			log.Printf("mail: %v", err)
		}
		_ = m.save()
		m.mu.Unlock()
		m.changed()
	}()
}

func (m *Mail) setStep(format string, args ...any) {
	m.mu.Lock()
	m.step = fmt.Sprintf(format, args...)
	m.mu.Unlock()
	m.changed()
}

// run is one sort: read what is new in every account, sort what is not
// sorted yet, read the bills, forget old mail. An account or a bill that
// fails does not stop the others; the first failure is what it returns.
func (m *Mail) run(ctx context.Context) error {
	m.load.Do(m.read)
	accts, err := m.store.ListMailAccounts()
	if err != nil {
		return err
	}
	if len(accts) == 0 {
		return nil
	}
	var first error
	keep := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	g, err := m.oauth()
	if err != nil {
		return err
	}
	since := m.now().AddDate(0, 0, -mailKeepDays)
	clients := map[string]*gmail.Client{}
	for _, a := range accts {
		m.setStep("正在读取 %s", a.Email)
		tok, err := secrets.Get(mailTokenName(a.ID))
		if err != nil || len(tok) == 0 {
			err = gmail.ErrRevoked
			_ = m.store.SetMailAccountRead(a.ID, 0, mailError(err).Error())
			keep(fmt.Errorf("%s：%w", a.Email, err))
			continue
		}
		c := g.Client(string(tok))
		clients[a.ID] = c
		cursor, err := m.fetch(ctx, c, a, since)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_ = m.store.SetMailAccountRead(a.ID, 0, mailError(err).Error())
			keep(fmt.Errorf("%s：%w", a.Email, err))
			continue
		}
		_ = m.store.SetMailAccountRead(a.ID, cursor, "")
	}

	keep(m.sort(ctx, clients))
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, err := m.store.PruneMail(since.UnixMilli()); err != nil {
		keep(err)
	}
	return first
}

// fetch keeps the messages of an account's inbox that arrived since a time
// and are not kept yet, unsorted, and returns when the newest read so far
// arrived. Listing is cheap (ids, a hundred a request), so it lists the
// whole stretch each time and reads only what is new.
func (m *Mail) fetch(ctx context.Context, c *gmail.Client, a store.MailAccount, since time.Time) (int64, error) {
	ids, err := c.Inbox(ctx, since, mailMaxNew)
	if err != nil {
		return 0, err
	}
	known, err := m.store.KnownMail(a.ID, ids)
	if err != nil {
		return 0, err
	}
	var todo []string
	for _, id := range ids {
		if !known[id] {
			todo = append(todo, id)
		}
	}
	msgs := make([]store.MailMessage, len(todo))
	errs := make([]error, len(todo))
	var wg sync.WaitGroup
	next := make(chan int)
	for w := 0; w < min(mailFetchers, len(todo)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				g, err := c.Meta(ctx, todo[i])
				if err != nil {
					errs[i] = err
					continue
				}
				hints := g.Category
				if g.List {
					hints = strings.TrimSpace(hints + " list")
				}
				msgs[i] = store.MailMessage{
					AccountID: a.ID, GmailID: g.ID, ThreadID: g.ThreadID,
					Sender: g.From, SenderAddr: g.FromAddr, Subject: g.Subject, Snippet: g.Snippet,
					Hints: hints, ReceivedAt: g.Received.UnixMilli(),
				}
			}
		}()
	}
	for i := range todo {
		next <- i
	}
	close(next)
	wg.Wait()
	cursor := a.Cursor
	var got []store.MailMessage
	for i, msg := range msgs {
		if errs[i] != nil {
			// What was read is kept, and the next read comes back for
			// the rest.
			if err := m.store.AddMail(got); err != nil {
				return 0, err
			}
			return 0, errs[i]
		}
		got = append(got, msg)
		cursor = max(cursor, msg.ReceivedAt)
	}
	return cursor, m.store.AddMail(got)
}

func mailItem(msg store.MailMessage) mailsort.Item {
	it := mailsort.Item{
		From: msg.Sender, Addr: msg.SenderAddr, Subject: msg.Subject, Snippet: msg.Snippet,
		Received: time.UnixMilli(msg.ReceivedAt),
	}
	for _, h := range strings.Fields(msg.Hints) {
		if h == "list" {
			it.List = true
		} else {
			it.GmailCategory = h
		}
	}
	return it
}

// sort has the model place the unsorted messages, then read the bills.
func (m *Mail) sort(ctx context.Context, clients map[string]*gmail.Client) error {
	unsorted, err := m.store.UnsortedMail(mailMaxSort)
	if err != nil {
		return err
	}
	bills, err := m.store.UncheckedBills(mailMaxBills)
	if err != nil {
		return err
	}
	if len(unsorted) == 0 && len(bills) == 0 {
		return nil
	}
	m.mu.Lock()
	model := m.set.Model
	m.mu.Unlock()
	asker, err := m.asker(model)
	if err != nil {
		return err
	}
	// A request the service never answers does not hold the whole sort.
	ask := func(ctx context.Context, system, q string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, mailAskTimeout)
		defer cancel()
		return asker(ctx, system, q)
	}
	today := store.ToISODate(m.now())
	for at := 0; at < len(unsorted); at += mailsort.BatchSize {
		m.setStep("正在分类 %d / %d", at, len(unsorted))
		batch := unsorted[at:min(at+mailsort.BatchSize, len(unsorted))]
		items := make([]mailsort.Item, len(batch))
		for i, msg := range batch {
			items[i] = mailItem(msg)
		}
		vs, err := mailsort.Sort(ctx, ask, today, items, nil)
		if err != nil {
			return err
		}
		out := make([]store.MailVerdict, len(batch))
		for i, v := range vs {
			// A message the model passed over is shown rather than hidden.
			if v.Category == "" {
				v.Category = store.MailImportant
			}
			out[i] = store.MailVerdict{ID: batch[i].ID, Category: v.Category, Summary: v.Summary}
		}
		if err := m.store.SortMail(out); err != nil {
			return err
		}
	}

	if bills, err = m.store.UncheckedBills(mailMaxBills); err != nil {
		return err
	}
	var first error
	for i, msg := range bills {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		m.setStep("正在读账单 %d / %d", i+1, len(bills))
		c := clients[msg.AccountID]
		if c == nil {
			continue
		}
		text, err := c.Text(ctx, msg.GmailID, mailBillText)
		if err == nil {
			var info store.MailBillInfo
			if info, err = mailsort.ReadBill(ctx, ask, mailItem(msg), text); err == nil {
				err = m.store.SetMailBill(msg.ID, info)
			}
		}
		if err != nil && first == nil {
			first = err
		}
	}
	return first
}

// start runs the daily sort: at the hour set, or as soon after it as the
// app runs. It checks once a minute, which a Mac asleep at the hour wakes to.
func (m *Mail) start() {
	m.mu.Lock()
	if m.stop != nil {
		m.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	m.stop = stop
	m.mu.Unlock()
	go func() {
		// Not in the app's first moments: the Keychain may ask the person.
		select {
		case <-stop:
			return
		case <-time.After(20 * time.Second):
		}
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			if m.due() {
				m.Run()
			}
			select {
			case <-stop:
				return
			case <-t.C:
			}
		}
	}()
}

// Stop ends the schedule.
func (m *Mail) Stop() {
	m.mu.Lock()
	if m.stop != nil {
		close(m.stop)
		m.stop = nil
	}
	m.mu.Unlock()
}

// due says today's sort has not started and its hour has come, and marks
// it started.
func (m *Mail) due() bool {
	m.load.Do(m.read)
	now := m.now()
	today := store.ToISODate(now)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.set.DailyOff || m.running || m.set.LastDay == today || now.Format("15:04") < m.set.at() {
		return false
	}
	if m.set.ClientID == "" || m.secret == "" {
		return false
	}
	if accts, err := m.store.ListMailAccounts(); err != nil || len(accts) == 0 {
		return false
	}
	m.set.LastDay = today
	_ = m.save()
	return true
}

// mailFailure is an error said so that a person can act on it; the error
// it came from stays underneath.
type mailFailure struct {
	text string
	err  error
}

func (e *mailFailure) Error() string { return e.text }
func (e *mailFailure) Unwrap() error { return e.err }

// mailError says err in the person's words where it is one of the mail's own.
func mailError(err error) error {
	var (
		said  *mailFailure
		api   *gmail.APIError
		oauth *gmail.OAuthError
		netE  net.Error
		model *assistant.Error
	)
	text := ""
	switch {
	case err == nil:
		return nil
	case errors.As(err, &said), errors.As(err, &model):
		return err
	case errors.Is(err, gmail.ErrRevoked):
		text = "授权已失效，请重新连接这个邮箱"
	case errors.Is(err, gmail.ErrNoMailScope):
		text = "登录时没有勾选「查看邮件」的权限，请重新连接并勾选"
	case errors.Is(err, gmail.ErrDenied):
		text = "已取消登录"
	case errors.Is(err, context.DeadlineExceeded):
		text = "等了太久没有完成"
	case errors.Is(err, context.Canceled):
		text = "已取消"
	case errors.As(err, &api) && api.NotEnabled():
		text = "这个 Google Cloud 项目还没有启用 Gmail API"
	case errors.As(err, &api) && api.Status == 429:
		text = "Gmail 请求太频繁，稍后再试"
	case errors.As(err, &api):
		text = "Gmail 拒绝了请求：" + api.Message
	case errors.As(err, &oauth) && (oauth.Code == "invalid_client" || oauth.Code == "unauthorized_client"):
		text = "Google 不认这个客户端 ID 或密钥，请检查「设置 → 邮件」"
	case errors.As(err, &oauth):
		text = "Google 登录失败：" + oauth.Code
	case errors.As(err, &netE):
		text = "连不上 Google，请检查网络"
	default:
		return err
	}
	// The account an error names stays in front of what went wrong.
	if at, _, ok := strings.Cut(err.Error(), "："); ok && strings.Contains(at, "@") {
		text = at + "：" + text
	}
	return &mailFailure{text: text, err: err}
}

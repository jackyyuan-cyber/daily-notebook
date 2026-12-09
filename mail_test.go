package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/gmail"
	"daily-notebook/internal/mailsort"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
)

// fakeMail is one message of the fake Gmail's inbox.
type fakeMail struct {
	id, from, subject, snippet, body string
	labels                           []string
	at                               time.Time
}

// fakeGmail stands in for Google: sign-in, tokens and one account's inbox.
type fakeGmail struct {
	srv *httptest.Server

	mu      sync.Mutex
	email   string
	inbox   []fakeMail
	revoked bool
	// gets counts the messages read, by format.
	gets map[string]int
	// after are the times the inbox was listed from, in seconds.
	after []string
}

func newFakeGmail(t *testing.T) *fakeGmail {
	g := &fakeGmail{email: "Me@gmail.com", gets: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.revoked && r.Form.Get("grant_type") == "refresh_token" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "expires_in": 3600, "refresh_token": "refresh-" + g.email, "scope": gmail.Scope})
	})
	mux.HandleFunc("/api/users/me/", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		path, q := strings.TrimPrefix(r.URL.Path, "/api/users/me/"), r.URL.Query()
		switch {
		case path == "profile":
			_ = json.NewEncoder(w).Encode(map[string]string{"emailAddress": g.email})
		case path == "messages":
			g.after = append(g.after, strings.TrimPrefix(q.Get("q"), "after:"))
			var ids []map[string]string
			for _, m := range g.inbox {
				if fmt.Sprint(m.at.Unix()) > strings.TrimPrefix(q.Get("q"), "after:") {
					ids = append(ids, map[string]string{"id": m.id})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"messages": ids})
		default:
			id := strings.TrimPrefix(path, "messages/")
			for _, m := range g.inbox {
				if m.id != id {
					continue
				}
				g.gets[q.Get("format")]++
				out := map[string]any{"id": m.id, "threadId": "t-" + m.id, "labelIds": m.labels, "snippet": m.snippet,
					"internalDate": fmt.Sprint(m.at.UnixMilli())}
				payload := map[string]any{"headers": []map[string]string{{"name": "From", "value": m.from}, {"name": "Subject", "value": m.subject}}}
				if q.Get("format") == "full" {
					payload["mimeType"] = "text/plain"
					payload["body"] = map[string]string{"data": base64.URLEncoding.EncodeToString([]byte(m.body))}
				}
				out["payload"] = payload
				_ = json.NewEncoder(w).Encode(out)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"message": "Not Found"}})
		}
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

// agree is the person's browser agreeing on Google's page.
func (g *fakeGmail) agree(page string) error {
	u, err := url.Parse(page)
	if err != nil {
		return err
	}
	q := u.Query()
	go func() {
		if res, err := http.Get(q.Get("redirect_uri") + "/?" + url.Values{"code": {"c"}, "state": {q.Get("state")}}.Encode()); err == nil {
			res.Body.Close()
		}
	}()
	return nil
}

// sorter is the model: it sorts by words in the subject and reads a bill's
// text for a line "应还 <amount> <day>".
type sorter struct {
	mu    sync.Mutex
	asked []string
	fail  error
}

func (s *sorter) ask(_ context.Context, system, q string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, q)
	if s.fail != nil {
		return "", s.fail
	}
	if strings.Contains(system, `"bill": true`) {
		if _, rest, ok := strings.Cut(q, "应还 "); ok {
			f := strings.Fields(rest)
			return fmt.Sprintf(`{"bill":true,"category":"bill","payee":"招商银行信用卡","amount":%q,"due":%q}`, f[0], f[1]), nil
		}
		return `{"bill":false,"category":"notice"}`, nil
	}
	var rows []string
	for i, part := range strings.Split(q, "<mail i=")[1:] {
		cat := "important"
		switch {
		case strings.Contains(part, "账单"), strings.Contains(part, "扣款成功"):
			cat = "bill"
		case strings.Contains(part, "折扣"):
			cat = "promo"
		case strings.Contains(part, "没有结论"):
			continue
		}
		rows = append(rows, fmt.Sprintf(`{"i":%d,"c":%q,"s":"摘要 %d"}`, i, cat, i))
	}
	return "[" + strings.Join(rows, ",") + "]", nil
}

// mailEnv is a Mail on its own data folder, Keychain namespace and store,
// reading the fake Gmail at the given time.
func mailEnv(t *testing.T, g *fakeGmail, model *sorter, now *time.Time) (*Mail, *store.Store) {
	t.Helper()
	env, sec := currentEnv, secrets
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	currentEnv = Environment{Kind: "release", DataDir: t.TempDir()}
	secrets = mygo.Secrets.Service("app.dailynotebook.test." + hex.EncodeToString(id))
	st, err := store.OpenIn(currentEnv.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		accts, _ := st.ListMailAccounts()
		for _, a := range accts {
			_ = secrets.Delete(mailTokenName(a.ID))
		}
		_ = secrets.Delete(secretMailClient)
		st.Close()
		currentEnv, secrets = env, sec
	})
	m := &Mail{
		store:      st,
		asker:      func(string) (mailsort.Asker, error) { return model.ask, nil },
		modelReady: func() bool { return true },
		endpoints:  gmail.Endpoints{Auth: g.srv.URL + "/auth", Token: g.srv.URL + "/token", API: g.srv.URL + "/api"},
		open:       g.agree,
		now:        func() time.Time { return *now },
	}
	return m, st
}

// idle waits for the sort that is running to end.
func idle(t *testing.T, m *Mail) gui.MailStatus {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if st := m.Status(); st.Ready && !st.Running {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the sort never ended")
	return gui.MailStatus{}
}

func TestMailSettings(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 0, 0, 0, time.Local)
	m, _ := mailEnv(t, newFakeGmail(t), &sorter{}, &now)
	st := idle(t, m)
	if st.ClientID != "" || st.HasSecret || !st.Daily || st.At != "08:00" || !st.ModelReady {
		t.Fatalf("at first: %+v", st)
	}
	if _, err := m.Connect(context.Background()); err == nil {
		t.Error("connected with no OAuth client")
	}
	for name, in := range map[string]gui.MailSetup{
		"an id that is none":     {ClientID: "my-client", ClientSecret: "s", Daily: true},
		"a secret without an id": {ClientSecret: "s", Daily: true},
		"a time that is none":    {ClientID: "1-a.apps.googleusercontent.com", At: "8 点", Daily: true},
	} {
		if _, err := m.Configure(in); err == nil {
			t.Errorf("saved %s", name)
		}
	}
	st, err := m.Configure(gui.MailSetup{ClientID: " 1-a.apps.googleusercontent.com ", ClientSecret: " GOCSPX-x ", Daily: false, At: "21:30", Model: " small-1 "})
	if err != nil {
		t.Fatal(err)
	}
	if st.ClientID != "1-a.apps.googleusercontent.com" || !st.HasSecret || st.Daily || st.At != "21:30" || st.Model != "small-1" {
		t.Fatalf("saved: %+v", st)
	}
	// The secret is in the Keychain and not in the file; an empty one keeps it.
	if b, _ := secrets.Get(secretMailClient); string(b) != "GOCSPX-x" {
		t.Errorf("secret in the Keychain: %q", b)
	}
	if _, err := m.Configure(gui.MailSetup{ClientID: "1-a.apps.googleusercontent.com", Daily: true, At: "21:30"}); err != nil {
		t.Fatal(err)
	}
	// Another start reads both.
	again := &Mail{store: m.store, now: m.now}
	st = idle(t, again)
	if !st.HasSecret || !st.Daily || st.At != "21:30" || st.Model != "" {
		t.Fatalf("read again: %+v", st)
	}
}

func TestMailSorts(t *testing.T) {
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.Local)
	g := newFakeGmail(t)
	model := &sorter{}
	m, st := mailEnv(t, g, model, &now)
	g.inbox = []fakeMail{
		{id: "m1", from: "招商银行 <ccsvc@cmb.com>", subject: "信用卡电子账单", snippet: "您 12 月的账单已出", body: "尊敬的客户\n本期应还 ¥1,234.56 2026-12-20", labels: []string{"INBOX", "CATEGORY_UPDATES"}, at: now.Add(-2 * time.Hour)},
		{id: "m2", from: "Zhang San <zs@example.com>", subject: "周五的会", snippet: "改到下午三点可以吗", at: now.Add(-3 * time.Hour)},
		{id: "m3", from: "Shop <ad@shop.com>", subject: "限时折扣", labels: []string{"CATEGORY_PROMOTIONS"}, at: now.Add(-26 * time.Hour)},
		{id: "m4", from: "Pay <pay@example.com>", subject: "扣款成功", body: "已为您扣款 ¥20", at: now.Add(-27 * time.Hour)},
		{id: "m5", from: "Nobody <n@example.com>", subject: "没有结论", at: now.Add(-28 * time.Hour)},
		{id: "old", from: "Old <o@example.com>", subject: "两个月前的信", at: now.AddDate(0, 0, -60)},
	}
	if _, err := m.Configure(gui.MailSetup{ClientID: "1-a.apps.googleusercontent.com", ClientSecret: "s", Daily: true}); err != nil {
		t.Fatal(err)
	}
	email, err := m.Connect(context.Background())
	if err != nil || email != "me@gmail.com" {
		t.Fatalf("connect: %q, %v", email, err)
	}
	// Connecting sorts at once.
	if s := idle(t, m); s.Error != "" || s.LastRunAt != now.UnixMilli() {
		t.Fatalf("after the first sort: %+v", s)
	}
	accts, _ := st.ListMailAccounts()
	if len(accts) != 1 || accts[0].LastError != "" || accts[0].Cursor != now.Add(-2*time.Hour).UnixMilli() {
		t.Fatalf("accounts %+v", accts)
	}
	if tok, _ := secrets.Get(mailTokenName(accts[0].ID)); string(tok) != "refresh-Me@gmail.com" {
		t.Errorf("token in the Keychain: %q", tok)
	}
	// A read goes a month back: the message of two months ago is not read.
	byCat := map[string][]string{}
	all, _ := st.ListMail(store.MailFilter{})
	for _, x := range all {
		byCat[x.Category] = append(byCat[x.Category], x.GmailID)
	}
	want := map[string][]string{
		store.MailBill:      {"m1"},
		store.MailImportant: {"m2", "m5"}, // m5: what the model passed over is shown
		store.MailPromo:     {"m3"},
		store.MailNotice:    {"m4"}, // sorted as a bill, read as a receipt
	}
	if fmt.Sprint(byCat) != fmt.Sprint(want) {
		t.Fatalf("sorted %v, want %v", byCat, want)
	}
	bill, _ := st.GetMail(store.MailID(accts[0].ID, "m1"))
	if bill.BillPayee != "招商银行信用卡" || bill.BillAmount != "¥1,234.56" || bill.BillDue == nil || *bill.BillDue != "2026-12-20" ||
		bill.Sender != "招商银行" || bill.SenderAddr != "ccsvc@cmb.com" || bill.Hints != "updates" || bill.Summary != "摘要 0" {
		t.Fatalf("bill %+v", bill)
	}
	// Only the two sorted as bills were read in full.
	if g.gets["full"] != 2 || g.gets["metadata"] != 5 {
		t.Errorf("read %v", g.gets)
	}
	if n := len(model.asked); n != 3 {
		t.Errorf("%d questions, want one sort and two bills", n)
	}

	// The next day: the month is listed again, and only what came since is
	// read and sorted.
	now = now.Add(24 * time.Hour)
	g.mu.Lock()
	g.inbox = append(g.inbox, fakeMail{id: "m6", from: "Li Si <ls@example.com>", subject: "合同", at: now.Add(-time.Hour)})
	g.mu.Unlock()
	m.Run()
	if s := idle(t, m); s.Error != "" {
		t.Fatalf("second sort: %+v", s)
	}
	if g.gets["metadata"] != 6 || g.gets["full"] != 2 || len(model.asked) != 4 {
		t.Errorf("second sort read %v and asked %d", g.gets, len(model.asked))
	}
	if got := g.after[len(g.after)-1]; got != fmt.Sprint(now.AddDate(0, 0, -mailKeepDays).Unix()) {
		t.Errorf("listed from %s", got)
	}

	// Open goes to the conversation in that account.
	var opened string
	m.open = func(u string) error { opened = u; return nil }
	if err := m.Open(bill.ID); err != nil || opened != "https://mail.google.com/mail/?authuser=me%40gmail.com#all/t-m1" {
		t.Errorf("opened %q, %v", opened, err)
	}

	// The model is down: what was read waits, unsorted, and the next sort takes it.
	now = now.Add(24 * time.Hour)
	g.mu.Lock()
	g.inbox = append(g.inbox, fakeMail{id: "m7", from: "Wang <w@example.com>", subject: "报销", at: now.Add(-time.Hour)})
	g.mu.Unlock()
	model.fail = &assistant.Error{Reason: assistant.RateLimited}
	m.Run()
	if s := idle(t, m); !strings.Contains(s.Error, "额度") {
		t.Fatalf("with the model down: %+v", s)
	}
	if un, _ := st.UnsortedMail(10); len(un) != 1 || un[0].GmailID != "m7" {
		t.Fatalf("unsorted %+v", un)
	}
	model.fail = nil
	m.Run()
	if s := idle(t, m); s.Error != "" {
		t.Fatalf("once the model is back: %+v", s)
	}
	if un, _ := st.UnsortedMail(10); len(un) != 0 {
		t.Fatalf("still unsorted %+v", un)
	}

	// Access taken away at Google: the account says so, and so does the sort.
	g.mu.Lock()
	g.revoked = true
	g.mu.Unlock()
	m.Run()
	if s := idle(t, m); s.Error != "me@gmail.com：授权已失效，请重新连接这个邮箱" {
		t.Fatalf("revoked: %q", s.Error)
	}
	if accts, _ = st.ListMailAccounts(); accts[0].LastError != "授权已失效，请重新连接这个邮箱" {
		t.Errorf("account error %q", accts[0].LastError)
	}

	// Removing the account takes its token and its messages.
	if err := m.Remove(accts[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := secrets.Get(mailTokenName(accts[0].ID)); !errors.Is(err, mygo.ErrSecretNotFound) {
		t.Errorf("token after removing: %v", err)
	}
	if all, _ = st.ListMail(store.MailFilter{}); len(all) != 0 {
		t.Errorf("%d messages after removing", len(all))
	}
}

func TestMailDue(t *testing.T) {
	now := time.Date(2026, 12, 8, 7, 59, 0, 0, time.Local)
	g := newFakeGmail(t)
	m, st := mailEnv(t, g, &sorter{}, &now)
	idle(t, m)
	if m.due() {
		t.Error("due with nothing set up")
	}
	if _, err := m.Configure(gui.MailSetup{ClientID: "1-a.apps.googleusercontent.com", ClientSecret: "s", Daily: true}); err != nil {
		t.Fatal(err)
	}
	if m.due() {
		t.Error("due with no account")
	}
	if _, err := st.AddMailAccount("me@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if m.due() {
		t.Error("due before its hour")
	}
	now = now.Add(time.Minute)
	if !m.due() {
		t.Error("not due at its hour")
	}
	if m.due() {
		t.Error("due twice a day")
	}
	// The app was closed at the hour: the next day's sort runs when it opens.
	now = time.Date(2026, 12, 9, 13, 0, 0, 0, time.Local)
	if !m.due() {
		t.Error("not due the next afternoon")
	}
	now = time.Date(2026, 12, 10, 13, 0, 0, 0, time.Local)
	if _, err := m.Configure(gui.MailSetup{ClientID: "1-a.apps.googleusercontent.com", Daily: false}); err != nil {
		t.Fatal(err)
	}
	if m.due() {
		t.Error("due with the daily sort off")
	}
}

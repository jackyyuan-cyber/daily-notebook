package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
)

func TestMailAccountsAndMessages(t *testing.T) {
	s, _ := openTest(t)
	var changes []Change
	s.OnChange(func(c Change) { changes = append(changes, c) })

	a := must[MailAccount](t)(s.AddMailAccount(" Me@Gmail.com "))
	eq(t, a.Email, "me@gmail.com")
	// Connecting the same address again is the same account.
	again := must[MailAccount](t)(s.AddMailAccount("me@gmail.com"))
	eq(t, again.ID, a.ID)
	b := must[MailAccount](t)(s.AddMailAccount("work@gmail.com"))
	eq(t, len(must[[]MailAccount](t)(s.ListMailAccounts())), 2)

	ok(t, s.AddMail([]MailMessage{
		{AccountID: a.ID, GmailID: "m1", ThreadID: "t1", Sender: "招商银行", SenderAddr: "ccsvc@message.cmbchina.com", Subject: "信用卡电子账单", ReceivedAt: 3000},
		{AccountID: a.ID, GmailID: "m2", Sender: "Zhang San", Subject: "周五的会", ReceivedAt: 2000},
		{AccountID: b.ID, GmailID: "m1", Sender: "Shop", Subject: "限时折扣", ReceivedAt: 1000},
	}))
	// Reading a message again leaves what the sort made of it.
	m1 := MailID(a.ID, "m1")
	ok(t, s.SortMail([]MailVerdict{{ID: m1, Category: MailBill, Summary: "12 月账单"}}))
	ok(t, s.AddMail([]MailMessage{{AccountID: a.ID, GmailID: "m1", Subject: "别的", ReceivedAt: 9}}))
	got := must[*MailMessage](t)(s.GetMail(m1))
	eq(t, got.Subject, "信用卡电子账单")
	eq(t, got.Category, MailBill)

	known := must[map[string]bool](t)(s.KnownMail(a.ID, []string{"m1", "m2", "m3"}))
	eq(t, known, map[string]bool{"m1": true, "m2": true})

	// Unsorted: the two no verdict was written for, newest first.
	un := must[[]MailMessage](t)(s.UnsortedMail(10))
	eq(t, len(un), 2)
	eq(t, un[0].Subject, "周五的会")
	// A category the app does not have leaves the message unsorted.
	ok(t, s.SortMail([]MailVerdict{
		{ID: un[0].ID, Category: MailImportant, Summary: "约周五开会"},
		{ID: un[1].ID, Category: "spam"},
	}))
	eq(t, len(must[[]MailMessage](t)(s.UnsortedMail(10))), 1)

	eq(t, must[map[string]int64](t)(s.MailCounts("")), map[string]int64{MailBill: 1, MailImportant: 1, "": 1})
	eq(t, must[map[string]int64](t)(s.MailCounts(b.ID)), map[string]int64{"": 1})
	all := must[[]MailMessage](t)(s.ListMail(MailFilter{}))
	eq(t, len(all), 2)
	eq(t, all[0].ID, m1)
	eq(t, len(must[[]MailMessage](t)(s.ListMail(MailFilter{Category: MailImportant, AccountID: a.ID}))), 1)
	eq(t, len(must[[]MailMessage](t)(s.ListMail(MailFilter{Category: MailImportant, AccountID: b.ID}))), 0)

	// The bill's details, then the todo made of it.
	eq(t, len(must[[]MailMessage](t)(s.UncheckedBills(10))), 1)
	ok(t, s.SetMailBill(m1, MailBillInfo{Bill: true, Payee: "招商银行信用卡", Amount: "¥1,234.56", Due: "2026-12-20"}))
	eq(t, len(must[[]MailMessage](t)(s.UncheckedBills(10))), 0)
	got = must[*MailMessage](t)(s.GetMail(m1))
	eq(t, got.BillPayee, "招商银行信用卡")
	eq(t, *got.BillDue, "2026-12-20")
	ok(t, s.SetMailTodo(m1, "todo1"))
	eq(t, *must[*MailMessage](t)(s.GetMail(m1)).TodoID, "todo1")

	// Read in full, a message may be no bill after all.
	ok(t, s.SortMail([]MailVerdict{{ID: un[1].ID, Category: MailBill}}))
	ok(t, s.SetMailBill(un[1].ID, MailBillInfo{Bill: false, Category: MailPromo}))
	eq(t, must[*MailMessage](t)(s.GetMail(un[1].ID)).Category, MailPromo)

	// A read moves the cursor forward only, and a failure keeps it.
	ok(t, s.SetMailAccountRead(a.ID, 3000, ""))
	ok(t, s.SetMailAccountRead(a.ID, 2000, ""))
	ok(t, s.SetMailAccountRead(a.ID, 0, "令牌已失效"))
	acct := must[*MailAccount](t)(s.GetMailAccount(a.ID))
	eq(t, acct.Cursor, int64(3000))
	eq(t, acct.LastError, "令牌已失效")
	if acct.SyncedAt == nil {
		t.Fatal("no synced_at after a read")
	}

	// Old mail goes, but for a bill with a todo.
	eq(t, must[int64](t)(s.PruneMail(5000)), int64(2))
	eq(t, len(must[[]MailMessage](t)(s.ListMail(MailFilter{}))), 1)

	ok(t, s.RemoveMailAccount(a.ID))
	eq(t, len(must[[]MailAccount](t)(s.ListMailAccounts())), 1)
	eq(t, len(must[[]MailMessage](t)(s.ListMail(MailFilter{}))), 0)

	// Nothing here is an edit to upload.
	for _, c := range changes {
		if c.Source != ChangeSystem {
			t.Fatalf("change %+v is not ChangeSystem", c)
		}
	}
}

// TestMailSeen: the sidebar counts what was sorted into 值得看 or 账单 and
// not yet on screen; a message waiting for a sort, or of another category,
// is not counted.
func TestMailSeen(t *testing.T) {
	s, _ := openTest(t)
	a := must[MailAccount](t)(s.AddMailAccount("me@gmail.com"))
	ok(t, s.AddMail([]MailMessage{
		{AccountID: a.ID, GmailID: "p", Sender: "某人", ReceivedAt: 1},
		{AccountID: a.ID, GmailID: "b", Sender: "银行", ReceivedAt: 2},
		{AccountID: a.ID, GmailID: "ad", Sender: "商城", ReceivedAt: 3},
		{AccountID: a.ID, GmailID: "wait", Sender: "还没整理", ReceivedAt: 4},
	}))
	eq(t, must[int64](t)(s.UnseenMail()), int64(0))
	p, b, ad := MailID(a.ID, "p"), MailID(a.ID, "b"), MailID(a.ID, "ad")
	ok(t, s.SortMail([]MailVerdict{{ID: p, Category: MailImportant}, {ID: b, Category: MailBill}, {ID: ad, Category: MailPromo}}))
	eq(t, must[int64](t)(s.UnseenMail()), int64(2))

	var changes []Change
	s.OnChange(func(c Change) { changes = append(changes, c) })
	ok(t, s.SeeMail([]string{p, ad}))
	eq(t, must[int64](t)(s.UnseenMail()), int64(1))
	eq(t, must[*MailMessage](t)(s.GetMail(p)).Seen, int64(1))
	eq(t, must[*MailMessage](t)(s.GetMail(b)).Seen, int64(0))
	ok(t, s.SeeMail(nil))
	ok(t, s.SeeMail([]string{b}))
	eq(t, must[int64](t)(s.UnseenMail()), int64(0))
	if len(changes) != 2 || changes[0].Source != ChangeSystem {
		t.Fatalf("changes %+v", changes)
	}
}

// TestMailSeenUpgrade: mail sorted before the count existed is not new.
func TestMailSeenUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), DBFileName)
	db, err := sqlite.Open(context.Background(), path, sqlite.OpenOptions{})
	ok(t, err)
	old := &Store{db: db, clock: time.Now, listeners: map[int]func(Change){}}
	ok(t, migrateTo(old, 14))
	_, err = old.exec(`INSERT INTO mail_messages(id, account_id, gmail_id, received_at, category, created_at) VALUES
      ('a:1', 'a', '1', 1, 'important', 1), ('a:2', 'a', '2', 2, '', 1)`)
	ok(t, err)
	ok(t, db.Close())

	s, err := Open(path)
	ok(t, err)
	defer s.Close()
	eq(t, must[int64](t)(s.UnseenMail()), int64(0))
	eq(t, must[*MailMessage](t)(s.GetMail("a:1")).Seen, int64(1))
	// The one still waiting counts once it is sorted.
	ok(t, s.SortMail([]MailVerdict{{ID: "a:2", Category: MailBill}}))
	eq(t, must[int64](t)(s.UnseenMail()), int64(1))
}

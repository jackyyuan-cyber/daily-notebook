package store

import (
	"strings"
)

// Mail: the Gmail accounts connected on this Mac and their messages as the
// daily sort left them (a category, a line saying what the message is, and
// for a bill who is owed, how much and by when). The messages themselves
// stay at Gmail; a row holds what the lists show.
//
// These tables are not synced: every write here is ChangeSystem, so views
// refresh and nothing is uploaded.

// Mail categories, in the order the lists show them.
const (
	MailImportant = "important" // 值得看: a person wrote, or something needs doing
	MailBill      = "bill"      // 账单: money owed by a date
	MailNotice    = "notice"    // 通知: receipts, shipping, codes, security alerts
	MailNews      = "news"      // 资讯: newsletters and digests the person subscribed to
	MailPromo     = "promo"     // 推销: marketing
)

// MailCategories are every category a sorted message has.
var MailCategories = []string{MailImportant, MailBill, MailNotice, MailNews, MailPromo}

// MailAccount is a mail_accounts row.
type MailAccount struct {
	ID      string `json:"id"`
	Email   string `json:"email"`
	AddedAt int64  `json:"added_at"`
	// SyncedAt is when its mail was last read without an error.
	SyncedAt *int64 `json:"synced_at"`
	// LastError is why the last read failed, "" when it did not.
	LastError string `json:"last_error"`
	// Cursor is when the newest message read so far arrived, in ms.
	Cursor int64 `json:"cursor"`
}

// MailMessage is a mail_messages row.
type MailMessage struct {
	// ID is the account's id, a colon and Gmail's id of the message.
	ID         string `json:"id"`
	AccountID  string `json:"account_id"`
	GmailID    string `json:"gmail_id"`
	ThreadID   string `json:"thread_id"`
	Sender     string `json:"sender"`
	SenderAddr string `json:"sender_addr"`
	Subject    string `json:"subject"`
	Snippet    string `json:"snippet"`
	// Hints are what Gmail said of the message, for the sort: its own
	// category and whether it came from a mailing list.
	Hints      string `json:"hints"`
	ReceivedAt int64  `json:"received_at"`
	// Category is "" until the message was sorted.
	Category string `json:"category"`
	Summary  string `json:"summary"`
	// A bill's payee, its amount as the message writes it, and the day it
	// is due; BillChecked says the message was read for them.
	BillPayee   string  `json:"bill_payee"`
	BillAmount  string  `json:"bill_amount"`
	BillDue     *string `json:"bill_due"`
	BillChecked int64   `json:"bill_checked"`
	// TodoID is the todo made of the bill.
	TodoID    *string `json:"todo_id"`
	CreatedAt int64   `json:"created_at"`
	// Seen is 1 once the message, sorted, was on screen in 邮件.
	Seen int64 `json:"seen"`
}

// MailID is a message's id here.
func MailID(accountID, gmailID string) string { return accountID + ":" + gmailID }

// mailWrite is write for the mail tables, which are not synced.
func (s *Store) mailWrite(table string, fn func() error) error {
	return s.write(func(c *Change) error {
		c.Source = ChangeSystem
		c.add(table)
		return fn()
	})
}

// ListMailAccounts lists the connected accounts, oldest first.
func (s *Store) ListMailAccounts() ([]MailAccount, error) {
	return queryAll[MailAccount](s, `SELECT * FROM mail_accounts ORDER BY added_at, id`)
}

// GetMailAccount is an account by id, nil when there is none.
func (s *Store) GetMailAccount(id string) (*MailAccount, error) {
	return queryOne[MailAccount](s, `SELECT * FROM mail_accounts WHERE id = ?`, id)
}

// AddMailAccount connects an address and returns its account, the one it
// already has when it was connected before.
func (s *Store) AddMailAccount(email string) (MailAccount, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	var acct MailAccount
	err := s.mailWrite("mail_accounts", func() error {
		if _, err := s.exec(`INSERT INTO mail_accounts(id, email, added_at) VALUES (?, ?, ?) ON CONFLICT(email) DO NOTHING`,
			NewID(), email, s.nowMs()); err != nil {
			return err
		}
		row, err := queryOne[MailAccount](s, `SELECT * FROM mail_accounts WHERE email = ?`, email)
		if err == nil && row != nil {
			acct = *row
		}
		return err
	})
	return acct, err
}

// RemoveMailAccount forgets an account and its messages.
func (s *Store) RemoveMailAccount(id string) error {
	return s.mailWrite("mail_accounts", func() error {
		return s.tx([]sqliteStatement{
			stmt(`DELETE FROM mail_messages WHERE account_id = ?`, id),
			stmt(`DELETE FROM mail_accounts WHERE id = ?`, id),
		})
	})
}

// SetMailAccountRead records a read of an account's mail: with no error,
// when it was and the cursor to read on from; else why it failed.
func (s *Store) SetMailAccountRead(id string, cursor int64, failed string) error {
	return s.mailWrite("mail_accounts", func() error {
		if failed != "" {
			_, err := s.exec(`UPDATE mail_accounts SET last_error = ? WHERE id = ?`, failed, id)
			return err
		}
		_, err := s.exec(`UPDATE mail_accounts SET last_error = '', synced_at = ?, cursor = MAX(cursor, ?) WHERE id = ?`,
			s.nowMs(), cursor, id)
		return err
	})
}

// KnownMail returns which of an account's Gmail ids are already here.
func (s *Store) KnownMail(accountID string, gmailIDs []string) (map[string]bool, error) {
	known := map[string]bool{}
	// SQLite takes 999 parameters a statement at the least.
	for len(gmailIDs) > 0 {
		n := min(len(gmailIDs), 500)
		rows, err := queryAll[struct {
			GmailID string `json:"gmail_id"`
		}](s, `SELECT gmail_id FROM mail_messages WHERE account_id = ? AND gmail_id IN (`+marks(n)+`)`,
			append([]any{accountID}, strArgs(gmailIDs[:n])...)...)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			known[r.GmailID] = true
		}
		gmailIDs = gmailIDs[n:]
	}
	return known, nil
}

// AddMail keeps messages just read, unsorted; one already here stays as it is.
func (s *Store) AddMail(msgs []MailMessage) error {
	if len(msgs) == 0 {
		return nil
	}
	return s.mailWrite("mail_messages", func() error {
		t := s.nowMs()
		stmts := make([]sqliteStatement, len(msgs))
		for i, m := range msgs {
			stmts[i] = stmt(`INSERT INTO mail_messages(id, account_id, gmail_id, thread_id, sender, sender_addr, subject, snippet, hints, received_at, created_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(id) DO NOTHING`,
				MailID(m.AccountID, m.GmailID), m.AccountID, m.GmailID, m.ThreadID, m.Sender, m.SenderAddr, m.Subject, m.Snippet, m.Hints, m.ReceivedAt, t)
		}
		return s.tx(stmts)
	})
}

// UnsortedMail lists the messages no sort has placed yet, newest first.
func (s *Store) UnsortedMail(limit int) ([]MailMessage, error) {
	return queryAll[MailMessage](s, `SELECT * FROM mail_messages WHERE category = '' ORDER BY received_at DESC LIMIT ?`, limit)
}

// MailVerdict is what the sort made of a message.
type MailVerdict struct {
	ID, Category, Summary string
}

// SortMail writes verdicts. A category that is none of MailCategories is
// not written, so the message stays unsorted.
func (s *Store) SortMail(vs []MailVerdict) error {
	var stmts []sqliteStatement
	for _, v := range vs {
		ok := false
		for _, c := range MailCategories {
			ok = ok || c == v.Category
		}
		if ok {
			stmts = append(stmts, stmt(`UPDATE mail_messages SET category = ?, summary = ? WHERE id = ?`, v.Category, v.Summary, v.ID))
		}
	}
	if len(stmts) == 0 {
		return nil
	}
	return s.mailWrite("mail_messages", func() error { return s.tx(stmts) })
}

// UncheckedBills lists the bills not yet read for their payee, amount and day.
func (s *Store) UncheckedBills(limit int) ([]MailMessage, error) {
	return queryAll[MailMessage](s, `SELECT * FROM mail_messages WHERE category = ? AND bill_checked = 0 ORDER BY received_at DESC LIMIT ?`, MailBill, limit)
}

// MailBillInfo is what a bill's message says is owed. Bill false says the
// message, read in full, is no bill after all, and Category is where it goes.
type MailBillInfo struct {
	Bill     bool
	Category string
	Payee    string
	Amount   string
	// Due is the day it is due as YYYY-MM-DD, "" when the message names none.
	Due string
}

// SetMailBill records a bill's details, or moves a message that is no bill
// to info.Category.
func (s *Store) SetMailBill(id string, info MailBillInfo) error {
	return s.mailWrite("mail_messages", func() error {
		if !info.Bill {
			cat := info.Category
			if cat == "" || cat == MailBill {
				cat = MailNotice
			}
			_, err := s.exec(`UPDATE mail_messages SET category = ?, bill_checked = 1 WHERE id = ?`, cat, id)
			return err
		}
		var due *string
		if info.Due != "" {
			due = &info.Due
		}
		_, err := s.exec(`UPDATE mail_messages SET bill_payee = ?, bill_amount = ?, bill_due = ?, bill_checked = 1 WHERE id = ?`,
			info.Payee, info.Amount, due, id)
		return err
	})
}

// SetMailTodo ties a bill to the todo made of it (todoID "" unties it).
func (s *Store) SetMailTodo(id, todoID string) error {
	return s.mailWrite("mail_messages", func() error {
		var t *string
		if todoID != "" {
			t = &todoID
		}
		_, err := s.exec(`UPDATE mail_messages SET todo_id = ? WHERE id = ?`, t, id)
		return err
	})
}

// GetMail is a message by id, nil when there is none.
func (s *Store) GetMail(id string) (*MailMessage, error) {
	return queryOne[MailMessage](s, `SELECT * FROM mail_messages WHERE id = ?`, id)
}

// MailFilter picks the messages a list shows: a category ("" for every
// sorted message) of an account ("" for all).
type MailFilter struct {
	Category  string
	AccountID string
}

// mailListLimit bounds a list: the sort keeps a month of mail.
const mailListLimit = 1000

// ListMail lists sorted messages, newest first.
func (s *Store) ListMail(f MailFilter) ([]MailMessage, error) {
	where, args := []string{`category <> ''`}, []any{}
	if f.Category != "" {
		where, args = append(where, `category = ?`), append(args, f.Category)
	}
	if f.AccountID != "" {
		where, args = append(where, `account_id = ?`), append(args, f.AccountID)
	}
	return queryAll[MailMessage](s, `SELECT * FROM mail_messages WHERE `+strings.Join(where, " AND ")+
		` ORDER BY received_at DESC, id LIMIT ?`, append(args, mailListLimit)...)
}

// MailCounts counts an account's sorted messages ("" for all accounts) by
// category, and those waiting for a sort under "".
func (s *Store) MailCounts(accountID string) (map[string]int64, error) {
	sql, args := `SELECT category, COUNT(*) AS n FROM mail_messages`, []any{}
	if accountID != "" {
		sql, args = sql+` WHERE account_id = ?`, append(args, accountID)
	}
	rows, err := queryAll[struct {
		Category string `json:"category"`
		N        int64  `json:"n"`
	}](s, sql+` GROUP BY category`, args...)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, r := range rows {
		out[r.Category] = r.N
	}
	return out, nil
}

// MailNew are the categories whose unseen messages the sidebar counts: what
// a person wrote or a bill, not the receipts, newsletters and marketing.
var MailNew = []string{MailImportant, MailBill}

// UnseenMail counts the sorted messages in MailNew not yet on screen.
func (s *Store) UnseenMail() (int64, error) {
	row, err := queryOne[struct {
		N int64 `json:"n"`
	}](s, `SELECT COUNT(*) AS n FROM mail_messages WHERE seen = 0 AND category IN (`+marks(len(MailNew))+`)`, strArgs(MailNew)...)
	if err != nil || row == nil {
		return 0, err
	}
	return row.N, nil
}

// SeeMail records that messages were on screen.
func (s *Store) SeeMail(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.mailWrite("mail_messages", func() error {
		var stmts []sqliteStatement
		for len(ids) > 0 {
			n := min(len(ids), 500)
			stmts = append(stmts, stmt(`UPDATE mail_messages SET seen = 1 WHERE seen = 0 AND id IN (`+marks(n)+`)`, strArgs(ids[:n])...))
			ids = ids[n:]
		}
		return s.tx(stmts)
	})
}

// PruneMail forgets messages that arrived before the given time (ms) and
// have no todo made of them; it returns how many.
func (s *Store) PruneMail(before int64) (int64, error) {
	var n int64
	err := s.mailWrite("mail_messages", func() error {
		r, err := s.exec(`DELETE FROM mail_messages WHERE received_at < ? AND todo_id IS NULL`, before)
		n = r.Changes
		return err
	})
	return n, err
}

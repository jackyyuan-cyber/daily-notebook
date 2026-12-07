package store

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

// TxType is expense or income.
type TxType string

const (
	Expense TxType = "expense"
	Income  TxType = "income"
)

// Transaction is a ledger record as the ledger lists it.
type Transaction struct {
	ID   string `json:"id"`
	Type TxType `json:"type"`
	// Amount is CNY cents; for trip spending, my share of it.
	Amount    int64   `json:"amount"`
	Category  string  `json:"category"`
	Note      string  `json:"note"`
	Date      string  `json:"date"`
	CreatedAt int64   `json:"created_at"`
	TripID    *string `json:"trip_id"`
	// TripName is the name of the trip it belongs to, for the list's tag.
	TripName *string `json:"trip_name"`
	// SubID is the subscription it is a charge of, SubName its name.
	SubID   *string `json:"sub_id"`
	SubName *string `json:"sub_name"`
}

// TransactionRow is every column of a transactions row (GetTransaction).
type TransactionRow struct {
	ID        string  `json:"id"`
	Type      TxType  `json:"type"`
	Amount    int64   `json:"amount"`
	Category  string  `json:"category"`
	Note      string  `json:"note"`
	Date      string  `json:"date"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	DeletedAt *int64  `json:"deleted_at"`
	TripID    *string `json:"trip_id"`
	PlanID    *string `json:"plan_id"`
	// Cur is the bill's currency, nil or "" for CNY.
	Cur *string `json:"cur"`
	// OrigAmount is the whole bill in Cur (trip spending, foreign charges).
	OrigAmount *int64  `json:"orig_amount"`
	Payer      *string `json:"payer"`
	// Split is the JSON Split of trip spending.
	Split *string `json:"split"`
	SubID *string `json:"sub_id"`
}

// TxScope is which records the ledger counts: everything (the zero value),
// only everyday ones (no trip), or one trip's. Its JSON is the
// TypeScript's: "all", "daily" or {"trip": id}.
type TxScope struct {
	Daily bool
	Trip  string
}

var (
	ScopeAll   = TxScope{}
	ScopeDaily = TxScope{Daily: true}
)

// ScopeTrip is one trip's records.
func ScopeTrip(id string) TxScope { return TxScope{Trip: id} }

func (sc TxScope) MarshalJSON() ([]byte, error) {
	switch {
	case sc.Trip != "":
		return json.Marshal(map[string]string{"trip": sc.Trip})
	case sc.Daily:
		return []byte(`"daily"`), nil
	}
	return []byte(`"all"`), nil
}

func (sc *TxScope) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		switch s {
		case "all", "":
			*sc = ScopeAll
		case "daily":
			*sc = ScopeDaily
		default:
			return errors.New("store: scope must be all, daily or {trip}")
		}
		return nil
	}
	var o struct {
		Trip string `json:"trip"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	*sc = ScopeTrip(o.Trip)
	return nil
}

func (sc TxScope) sql() (string, []any) {
	if sc.Trip != "" {
		return " AND t.trip_id = ?", []any{sc.Trip}
	}
	if sc.Daily {
		return " AND t.trip_id IS NULL", nil
	}
	return "", nil
}

// counted is what the ledger counts: spending of a trip I had no share in
// (amount 0) is the trip's business, not my ledger's.
const counted = "(t.trip_id IS NULL OR t.amount > 0)"

// ListTransactions is a YYYY-MM month's records in a scope, newest first.
// Due subscription charges are recorded first.
func (s *Store) ListTransactions(month string, scope TxScope) ([]Transaction, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	sc, args := scope.sql()
	return queryAll[Transaction](s, `SELECT t.id, t.type, t.amount, t.category, t.note, t.date, t.created_at, t.trip_id, tr.name AS trip_name,
       t.sub_id, su.name AS sub_name
     FROM transactions t LEFT JOIN trips tr ON tr.id = t.trip_id AND tr.deleted_at IS NULL
       LEFT JOIN subscriptions su ON su.id = t.sub_id AND su.deleted_at IS NULL
     WHERE t.`+live+` AND `+counted+` AND t.date LIKE ?`+sc+` ORDER BY t.date DESC, t.created_at DESC`,
		append([]any{month + "-%"}, args...)...)
}

// GetTransaction is a record by id with every column, deleted or not; nil
// when there is none.
func (s *Store) GetTransaction(id string) (*TransactionRow, error) {
	return queryOne[TransactionRow](s, `SELECT * FROM transactions WHERE id = ?`, id)
}

// TxInput is an everyday record as the ledger form saves it.
type TxInput struct {
	Type     TxType `json:"type"`
	Amount   int64  `json:"amount"`
	Category string `json:"category"`
	Note     string `json:"note"`
	Date     string `json:"date"`
}

// SaveTransaction updates record id, or adds one when id is "", and returns
// its id.
func (s *Store) SaveTransaction(in TxInput, id string) (string, error) {
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		if id != "" {
			_, err := s.exec(`UPDATE transactions SET type = ?, amount = ?, category = ?, note = ?, date = ?, updated_at = ? WHERE id = ?`,
				string(in.Type), in.Amount, in.Category, in.Note, in.Date, t, id)
			c.add("transactions", id)
			return err
		}
		id = NewID()
		_, err := s.exec(`INSERT INTO transactions(id, type, amount, category, note, date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, string(in.Type), in.Amount, in.Category, in.Note, in.Date, t, t)
		c.add("transactions", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// DeleteTransaction moves a record to the tombstones.
func (s *Store) DeleteTransaction(id string) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, id)
		c.add("transactions", id)
		return err
	})
}

// RestoreTransaction undoes DeleteTransaction.
func (s *Store) RestoreTransaction(id string) error {
	return s.write(func(c *Change) error {
		_, err := s.exec(`UPDATE transactions SET deleted_at = NULL, updated_at = ? WHERE id = ?`, s.nowMs(), id)
		c.add("transactions", id)
		return err
	})
}

// TxQuery filters QueryTransactions; zero fields don't filter.
type TxQuery struct {
	// From and To are the first and last day, YYYY-MM-DD, both included.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Type TxType `json:"type,omitempty"`
	// Categories are category keys, any of which matches.
	Categories []string `json:"categories,omitempty"`
	Scope      TxScope  `json:"scope,omitzero"`
	// Text is matched against the note.
	Text string `json:"text,omitempty"`
	// Limit is at most how many, 200 when 0.
	Limit int `json:"limit,omitempty"`
}

// TxQueryRow is a QueryTransactions result: the list's fields plus the
// trip bill's.
type TxQueryRow struct {
	Transaction
	PlanID     *string `json:"plan_id"`
	Cur        *string `json:"cur"`
	OrigAmount *int64  `json:"orig_amount"`
	Payer      *string `json:"payer"`
	Split      *string `json:"split"`
}

var likeEscapeAll = regexp.MustCompile(`[%_\\]`)

// QueryTransactions is ledger records by any mix of filters, newest first
// (what the ledger counts).
func (s *Store) QueryTransactions(q TxQuery) ([]TxQueryRow, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	where := []string{"t." + live, counted}
	var args []any
	if q.From != "" {
		where, args = append(where, "t.date >= ?"), append(args, q.From)
	}
	if q.To != "" {
		where, args = append(where, "t.date <= ?"), append(args, q.To)
	}
	if q.Type != "" {
		where, args = append(where, "t.type = ?"), append(args, string(q.Type))
	}
	if len(q.Categories) > 0 {
		where = append(where, "t.category IN ("+strings.Repeat("?, ", len(q.Categories)-1)+"?)")
		args = append(args, strArgs(q.Categories)...)
	}
	if q.Text != "" {
		where = append(where, `t.note LIKE ? ESCAPE '\'`)
		args = append(args, "%"+likeEscapeAll.ReplaceAllString(q.Text, `\$0`)+"%")
	}
	sc, scArgs := q.Scope.sql()
	limit := q.Limit
	if limit == 0 {
		limit = 200
	}
	args = append(append(args, scArgs...), limit)
	return queryAll[TxQueryRow](s, `SELECT t.id, t.type, t.amount, t.category, t.note, t.date, t.created_at, t.trip_id, tr.name AS trip_name,
       t.sub_id, su.name AS sub_name,
       t.plan_id, t.cur, t.orig_amount, t.payer, t.split
     FROM transactions t LEFT JOIN trips tr ON tr.id = t.trip_id AND tr.deleted_at IS NULL
       LEFT JOIN subscriptions su ON su.id = t.sub_id AND su.deleted_at IS NULL
     WHERE `+strings.Join(where, " AND ")+sc+` ORDER BY t.date DESC, t.created_at DESC LIMIT ?`, args...)
}

// CategoryMonth is a category's spending in a month.
type CategoryMonth struct {
	Month    string `json:"month"`
	Category string `json:"category"`
	Total    int64  `json:"total"`
	Count    int64  `json:"count"`
}

// CategoryMonthly is expense per category per month (YYYY-MM, both
// included), with how many records, for the stats table.
func (s *Store) CategoryMonthly(fromMonth, toMonth string, scope TxScope) ([]CategoryMonth, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	sc, args := scope.sql()
	return queryAll[CategoryMonth](s, `SELECT substr(t.date, 1, 7) AS month, t.category, SUM(t.amount) AS total, COUNT(*) AS count
     FROM transactions t WHERE t.`+live+` AND `+counted+` AND t.type = 'expense'
       AND substr(t.date, 1, 7) BETWEEN ? AND ?`+sc+`
     GROUP BY month, t.category`, append([]any{fromMonth, toMonth}, args...)...)
}

// MonthTotal is a month's income and expense.
type MonthTotal struct {
	Month   string `json:"month"`
	Income  int64  `json:"income"`
	Expense int64  `json:"expense"`
}

// MonthlyTotals is totals per month for the trend chart, oldest first
// (months without records are absent).
func (s *Store) MonthlyTotals(fromMonth, toMonth string, scope TxScope) ([]MonthTotal, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	sc, args := scope.sql()
	return queryAll[MonthTotal](s, `SELECT substr(t.date, 1, 7) AS month,
       SUM(CASE WHEN t.type = 'income' THEN t.amount ELSE 0 END) AS income,
       SUM(CASE WHEN t.type = 'expense' THEN t.amount ELSE 0 END) AS expense
     FROM transactions t WHERE t.`+live+` AND `+counted+` AND substr(t.date, 1, 7) BETWEEN ? AND ?`+sc+`
     GROUP BY month ORDER BY month`, append([]any{fromMonth, toMonth}, args...)...)
}

// TripTotal is a trip's spending (my share) in a month.
type TripTotal struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Total int64  `json:"total"`
}

// TripsInMonth is the trips with spending of mine in a month, most first,
// for the ledger's filter menu.
func (s *Store) TripsInMonth(month string) ([]TripTotal, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	return queryAll[TripTotal](s, `SELECT tr.id, tr.name, SUM(t.amount) AS total FROM transactions t JOIN trips tr ON tr.id = t.trip_id
     WHERE t.`+live+` AND tr.`+live+` AND t.amount > 0 AND t.date LIKE ?
     GROUP BY tr.id ORDER BY total DESC`, month+"-%")
}

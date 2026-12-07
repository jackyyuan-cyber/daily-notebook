package store

import "fmt"

// Trip is a trips row: a trip or other occasion with a budget.
type Trip struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	StartDate *string `json:"start_date"`
	EndDate   *string `json:"end_date"`
	// Budget is the whole group's budget, CNY cents; 0 for none.
	Budget int64 `json:"budget"`
	// Cur is the foreign currency code, "" for none.
	Cur string `json:"cur"`
	// Rate is CNY per unit of Cur.
	Rate float64 `json:"rate"`
	// Members is the JSON []Member (me not included); see ParseMembers.
	Members   string `json:"members"`
	Note      string `json:"note"`
	Archived  int64  `json:"archived"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
	DeletedAt *int64 `json:"deleted_at"`
}

// TripSummary is a trip with its totals, for the trip list.
type TripSummary struct {
	Trip
	// Spent is the whole group's spending so far, CNY cents.
	Spent int64 `json:"spent"`
	// Mine is my share of it.
	Mine int64 `json:"mine"`
	// Planned is the sum of the plan, CNY cents.
	Planned int64 `json:"planned"`
	Count   int64 `json:"count"`
}

// TripExpense is a trip's spending row: a transaction with the whole bill
// and its split.
type TripExpense struct {
	ID     string  `json:"id"`
	TripID string  `json:"trip_id"`
	PlanID *string `json:"plan_id"`
	// Amount is my share, CNY cents.
	Amount   int64   `json:"amount"`
	Category string  `json:"category"`
	Note     string  `json:"note"`
	Date     string  `json:"date"`
	Cur      *string `json:"cur"`
	// OrigAmount is the whole bill in Cur.
	OrigAmount int64  `json:"orig_amount"`
	Payer      string `json:"payer"`
	// Split is the JSON Split; see ParseSplit.
	Split     string `json:"split"`
	CreatedAt int64  `json:"created_at"`
}

// TripPlan is planned spending: one line of the budget, in CNY or the
// trip currency.
type TripPlan struct {
	ID       string  `json:"id"`
	TripID   string  `json:"trip_id"`
	Title    string  `json:"title"`
	Category string  `json:"category"`
	Cur      string  `json:"cur"`
	Amount   int64   `json:"amount"`
	Sort     float64 `json:"sort"`
}

// TripSettlement is money handed between members to even up (CNY cents);
// not spending.
type TripSettlement struct {
	ID        string `json:"id"`
	TripID    string `json:"trip_id"`
	FromID    string `json:"from_id"`
	ToID      string `json:"to_id"`
	Amount    int64  `json:"amount"`
	Date      string `json:"date"`
	CreatedAt int64  `json:"created_at"`
}

// cnyTotal is a bill's CNY total in SQL: orig_amount converted at the
// trip's rate.
const cnyTotal = `CASE WHEN COALESCE(t.cur, '') = '' THEN t.orig_amount ELSE ROUND(t.orig_amount * tr.rate) END`
const planCny = `CASE WHEN p.cur = '' THEN p.amount ELSE ROUND(p.amount * tr.rate) END`

// ListTrips is every live trip with its totals: running ones first, then
// by start date (undated first), newest first.
func (s *Store) ListTrips() ([]TripSummary, error) {
	return queryAll[TripSummary](s, `SELECT tr.*,
       COALESCE((SELECT SUM(`+cnyTotal+`) FROM transactions t WHERE t.trip_id = tr.id AND t.`+live+`), 0) AS spent,
       COALESCE((SELECT SUM(t.amount) FROM transactions t WHERE t.trip_id = tr.id AND t.`+live+`), 0) AS mine,
       COALESCE((SELECT COUNT(*) FROM transactions t WHERE t.trip_id = tr.id AND t.`+live+`), 0) AS count,
       COALESCE((SELECT SUM(`+planCny+`) FROM trip_plans p WHERE p.trip_id = tr.id AND p.`+live+`), 0) AS planned
     FROM trips tr WHERE tr.`+live+`
     ORDER BY tr.archived, COALESCE(tr.start_date, '9999') DESC, tr.created_at DESC`)
}

// GetTrip is a live trip by id; nil when there is none.
func (s *Store) GetTrip(id string) (*Trip, error) {
	return queryOne[Trip](s, `SELECT * FROM trips WHERE id = ? AND `+live, id)
}

// TripInput is a trip as the trip form saves it.
type TripInput struct {
	Name      string   `json:"name"`
	StartDate *string  `json:"start_date"`
	EndDate   *string  `json:"end_date"`
	Budget    int64    `json:"budget"`
	Cur       string   `json:"cur"`
	Rate      float64  `json:"rate"`
	Members   []Member `json:"members"`
	Note      string   `json:"note"`
	Archived  bool     `json:"archived"`
}

// SaveTrip updates trip id, or adds one when id is "", and returns its id.
// An update rewrites my share of every bill whose CNY value the new rate
// changed.
func (s *Store) SaveTrip(in TripInput, id string) (string, error) {
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		rate := 1.0
		if in.Cur != "" {
			rate = in.Rate
		}
		members := in.Members
		if members == nil {
			members = []Member{}
		}
		vals := []any{in.Name, in.StartDate, in.EndDate, in.Budget, in.Cur, rate, jsonString(members), in.Note, in.Archived}
		if id == "" {
			id = NewID()
			_, err := s.exec(`INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(append([]any{id}, vals...), t, t)...)
			c.add("trips", id)
			return err
		}
		if _, err := s.exec(`UPDATE trips SET name = ?, start_date = ?, end_date = ?, budget = ?, cur = ?, rate = ?, members = ?, note = ?,
       archived = ?, updated_at = ? WHERE id = ?`, append(vals, t, id)...); err != nil {
			return err
		}
		c.add("trips", id)
		// A new rate (or currency) changes what my share is worth in CNY.
		changed, err := s.recomputeShares(id)
		if len(changed) > 0 {
			c.add("transactions", changed...)
		}
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// recomputeShares rewrites my share of every bill of a trip where it no
// longer matches, as after a new rate, and returns the records changed.
// (The trip page doesn't let the currency itself change once records use it.)
func (s *Store) recomputeShares(tripID string) ([]string, error) {
	trip, err := queryOne[Trip](s, `SELECT * FROM trips WHERE id = ?`, tripID)
	if err != nil || trip == nil {
		return nil, err
	}
	rows, err := queryAll[TripExpense](s, `SELECT * FROM transactions WHERE trip_id = ? AND `+live, tripID)
	if err != nil {
		return nil, err
	}
	t := s.nowMs()
	var stmts []sqliteStatement
	var ids []string
	for _, r := range rows {
		cur := ""
		if r.Cur != nil {
			cur = *r.Cur
		}
		raw := r.Split
		mine := ShareOf(CnySharesOf(r.OrigAmount, cur, trip.Rate, ParseSplit(&raw, nil)), Me)
		if mine != r.Amount {
			stmts = append(stmts, stmt(`UPDATE transactions SET amount = ?, updated_at = ? WHERE id = ?`, mine, t, r.ID))
			ids = append(ids, r.ID)
		}
	}
	if len(stmts) == 0 {
		return nil, nil
	}
	return ids, s.tx(stmts)
}

// tripRows are a trip's rows in each table, by the column that names the trip.
var tripRows = [][2]string{
	{"trips", "id"},
	{"trip_plans", "trip_id"},
	{"trip_settlements", "trip_id"},
	{"transactions", "trip_id"},
}

// DeleteTrip moves a trip with its plan, settlements and spending to the
// tombstones, and returns the stamp for RestoreTrip.
func (s *Store) DeleteTrip(id string) (int64, error) {
	var t int64
	err := s.write(func(c *Change) error {
		t = s.nowMs()
		var stmts []sqliteStatement
		for _, tc := range tripRows {
			stmts = append(stmts, stmt(fmt.Sprintf(`UPDATE %s SET deleted_at = ?, updated_at = ? WHERE %s = ? AND %s`, tc[0], tc[1], live), t, t, id))
			c.add(tc[0])
		}
		c.add("trips", id)
		return s.tx(stmts)
	})
	return t, err
}

// RestoreTrip brings back what DeleteTrip removed (and nothing deleted
// earlier).
func (s *Store) RestoreTrip(id string, stamp int64) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		var stmts []sqliteStatement
		for _, tc := range tripRows {
			stmts = append(stmts, stmt(fmt.Sprintf(`UPDATE %s SET deleted_at = NULL, updated_at = ? WHERE %s = ? AND deleted_at = ?`, tc[0], tc[1]), t, id, stamp))
			c.add(tc[0])
		}
		c.add("trips", id)
		return s.tx(stmts)
	})
}

// ListTripExpenses is a trip's live spending, newest first.
func (s *Store) ListTripExpenses(tripID string) ([]TripExpense, error) {
	return queryAll[TripExpense](s, `SELECT id, trip_id, plan_id, amount, category, note, date, cur, orig_amount, payer, split, created_at
     FROM transactions WHERE trip_id = ? AND `+live+` ORDER BY date DESC, created_at DESC`, tripID)
}

// TripExpenseInput is a trip bill as the trip page saves it.
type TripExpenseInput struct {
	TripID   string  `json:"trip_id"`
	PlanID   *string `json:"plan_id"`
	Category string  `json:"category"`
	Note     string  `json:"note"`
	Date     string  `json:"date"`
	// Cur is "" for CNY, else the trip's currency.
	Cur        string `json:"cur"`
	OrigAmount int64  `json:"orig_amount"`
	Payer      string `json:"payer"`
	Split      Split  `json:"split"`
}

// SaveTripExpense updates bill id, or adds one when id is "", recording my
// share in CNY as its amount, and returns its id.
func (s *Store) SaveTripExpense(in TripExpenseInput, id string) (string, error) {
	err := s.write(func(c *Change) error {
		trip, err := queryOne[Trip](s, `SELECT * FROM trips WHERE id = ?`, in.TripID)
		if err != nil {
			return err
		}
		rate := 1.0
		if trip != nil {
			rate = trip.Rate
		}
		mine := ShareOf(CnySharesOf(in.OrigAmount, in.Cur, rate, in.Split), Me)
		t := s.nowMs()
		vals := []any{mine, in.Category, in.Note, in.Date, in.TripID, in.PlanID, in.Cur, in.OrigAmount, in.Payer, jsonString(in.Split)}
		if id != "" {
			_, err := s.exec(`UPDATE transactions SET type = 'expense', amount = ?, category = ?, note = ?, date = ?, trip_id = ?, plan_id = ?,
         cur = ?, orig_amount = ?, payer = ?, split = ?, updated_at = ? WHERE id = ?`, append(vals, t, id)...)
			c.add("transactions", id)
			return err
		}
		id = NewID()
		_, err = s.exec(`INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split,
       created_at, updated_at) VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, append(append([]any{id}, vals...), t, t)...)
		c.add("transactions", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// ListPlans is a trip's live plan lines in order.
func (s *Store) ListPlans(tripID string) ([]TripPlan, error) {
	return queryAll[TripPlan](s, `SELECT id, trip_id, title, category, cur, amount, sort FROM trip_plans
     WHERE trip_id = ? AND `+live+` ORDER BY sort, created_at`, tripID)
}

// PlanInput is a plan line as the trip page saves it.
type PlanInput struct {
	TripID   string `json:"trip_id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	Cur      string `json:"cur"`
	Amount   int64  `json:"amount"`
}

// SavePlan updates plan line id, or adds one (last) when id is "", and
// returns its id.
func (s *Store) SavePlan(in PlanInput, id string) (string, error) {
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		if id != "" {
			_, err := s.exec(`UPDATE trip_plans SET title = ?, category = ?, cur = ?, amount = ?, updated_at = ? WHERE id = ?`,
				in.Title, in.Category, in.Cur, in.Amount, t, id)
			c.add("trip_plans", id)
			return err
		}
		id = NewID()
		_, err := s.exec(`INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, in.TripID, in.Title, in.Category, in.Cur, in.Amount, t, t, t)
		c.add("trip_plans", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) setDeleted(table, id string, deleted bool) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		var err error
		if deleted {
			_, err = s.exec(`UPDATE `+table+` SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, id)
		} else {
			_, err = s.exec(`UPDATE `+table+` SET deleted_at = NULL, updated_at = ? WHERE id = ?`, t, id)
		}
		c.add(table, id)
		return err
	})
}

// DeletePlan removes a plan line; spending recorded against it counts as
// unplanned.
func (s *Store) DeletePlan(id string) error { return s.setDeleted("trip_plans", id, true) }

// RestorePlan undoes DeletePlan.
func (s *Store) RestorePlan(id string) error { return s.setDeleted("trip_plans", id, false) }

// ListSettlements is a trip's live settlements, newest first.
func (s *Store) ListSettlements(tripID string) ([]TripSettlement, error) {
	return queryAll[TripSettlement](s, `SELECT id, trip_id, from_id, to_id, amount, date, created_at FROM trip_settlements
     WHERE trip_id = ? AND `+live+` ORDER BY date DESC, created_at DESC`, tripID)
}

// SettlementInput is a settlement to record.
type SettlementInput struct {
	TripID string `json:"trip_id"`
	FromID string `json:"from_id"`
	ToID   string `json:"to_id"`
	Amount int64  `json:"amount"`
	Date   string `json:"date"`
}

// AddSettlement records a settlement and returns its id.
func (s *Store) AddSettlement(in SettlementInput) (string, error) {
	id := NewID()
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, id, in.TripID, in.FromID, in.ToID, in.Amount, in.Date, t, t)
		c.add("trip_settlements", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// DeleteSettlement removes a settlement.
func (s *Store) DeleteSettlement(id string) error { return s.setDeleted("trip_settlements", id, true) }

// RestoreSettlement undoes DeleteSettlement.
func (s *Store) RestoreSettlement(id string) error {
	return s.setDeleted("trip_settlements", id, false)
}

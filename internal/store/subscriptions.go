package store

// Subscription is a subscriptions row: an amount charged every Every Units
// from StartDate.
type Subscription struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Amount is per charge, in hundredths of Cur.
	Amount int64 `json:"amount"`
	// Cur is "" for CNY, else a currency code; Rate is CNY per unit of it.
	Cur      string    `json:"cur"`
	Rate     float64   `json:"rate"`
	Category string    `json:"category"`
	Unit     CycleUnit `json:"unit"`
	Every    int64     `json:"every"`
	// StartDate is the first charge; later ones follow from it.
	StartDate string `json:"start_date"`
	// TrackFrom: charges before this day are not recorded automatically.
	TrackFrom string `json:"track_from"`
	// EndDate: stopped on this day; nil while running.
	EndDate   *string `json:"end_date"`
	Note      string  `json:"note"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	DeletedAt *int64  `json:"deleted_at"`
}

// Cycle is the subscription's cycle.
func (s Subscription) Cycle() Cycle { return Cycle{Unit: s.Unit, Every: s.Every} }

// Schedule is the subscription's schedule.
func (s Subscription) Schedule() Schedule {
	return Schedule{Cycle: s.Cycle(), StartDate: s.StartDate, TrackFrom: s.TrackFrom, EndDate: s.EndDate}
}

// SubscriptionSummary is a subscription with its recorded charges' totals.
type SubscriptionSummary struct {
	Subscription
	// Paid is what its recorded charges add up to (CNY cents), Count how many.
	Paid     int64   `json:"paid"`
	Count    int64   `json:"count"`
	LastDate *string `json:"last_date"`
}

// SubscriptionCharge is a recorded charge.
type SubscriptionCharge struct {
	ID         string  `json:"id"`
	Amount     int64   `json:"amount"`
	Date       string  `json:"date"`
	Note       string  `json:"note"`
	Category   string  `json:"category"`
	Cur        *string `json:"cur"`
	OrigAmount *int64  `json:"orig_amount"`
}

// chargeDue records every charge that is due and not recorded yet. It runs
// before the ledger is read, so a charge shows up on its day without anyone
// entering it. Ids derive from the charge (ChargeID): running it twice, or
// on two devices, writes each charge once.
func (s *Store) chargeDue() error {
	return s.write(func(c *Change) error {
		ids, err := s.chargeDueLocked()
		if len(ids) > 0 {
			c.add("transactions", ids...)
		}
		return err
	})
}

// chargeDueLocked is chargeDue inside a write; it returns the ids written.
func (s *Store) chargeDueLocked() ([]string, error) {
	subs, err := queryAll[Subscription](s, `SELECT * FROM subscriptions WHERE `+live)
	if err != nil || len(subs) == 0 {
		return nil, err
	}
	lastRows, err := queryAll[struct {
		SubID string `json:"sub_id"`
		Last  string `json:"last"`
	}](s, `SELECT sub_id, MAX(date) AS last FROM transactions WHERE sub_id IS NOT NULL GROUP BY sub_id`)
	if err != nil {
		return nil, err
	}
	last := map[string]string{}
	for _, r := range lastRows {
		last[r.SubID] = r.Last
	}
	t := s.nowMs()
	today := s.today()
	var stmts []sqliteStatement
	var ids []string
	for _, sub := range subs {
		for _, date := range DueCharges(sub.Schedule(), last[sub.ID], today) {
			var cur, orig any
			if sub.Cur != "" {
				cur, orig = sub.Cur, sub.Amount
			}
			id := ChargeID(sub.ID, date)
			stmts = append(stmts, stmt(`INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, cur, orig_amount, created_at, updated_at)
              VALUES (?, 'expense', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				id, ToCny(sub.Amount, sub.Cur, sub.Rate), sub.Category, sub.Name, date, sub.ID, cur, orig, t, t))
			ids = append(ids, id)
		}
	}
	if len(stmts) == 0 {
		return nil, nil
	}
	res, err := s.txResults(stmts)
	if err != nil {
		return nil, err
	}
	var written []string
	for i, r := range res {
		if r.Changes > 0 {
			written = append(written, ids[i])
		}
	}
	return written, nil
}

// ChargeDue records due subscription charges now (the ledger reads do it
// themselves).
func (s *Store) ChargeDue() error { return s.chargeDue() }

// ListSubscriptions is every live subscription with its charges' totals,
// oldest first. Due charges are recorded first.
func (s *Store) ListSubscriptions() ([]SubscriptionSummary, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	return queryAll[SubscriptionSummary](s, `SELECT s.*, COALESCE(SUM(t.amount), 0) AS paid, COUNT(t.id) AS count, MAX(t.date) AS last_date
     FROM subscriptions s LEFT JOIN transactions t ON t.sub_id = s.id AND t.`+live+`
     WHERE s.`+live+` GROUP BY s.id ORDER BY s.created_at`)
}

// GetSubscription is a live subscription by id; nil when there is none.
func (s *Store) GetSubscription(id string) (*Subscription, error) {
	return queryOne[Subscription](s, `SELECT * FROM subscriptions WHERE id = ? AND `+live, id)
}

// SubscriptionCharges is a subscription's live recorded charges, newest
// first. Due charges are recorded first.
func (s *Store) SubscriptionCharges(id string) ([]SubscriptionCharge, error) {
	if err := s.chargeDue(); err != nil {
		return nil, err
	}
	return queryAll[SubscriptionCharge](s, `SELECT id, amount, date, note, category, cur, orig_amount FROM transactions WHERE sub_id = ? AND `+live+` ORDER BY date DESC`, id)
}

// SubscriptionInput is a subscription as the form saves it.
type SubscriptionInput struct {
	Name string `json:"name"`
	// Amount is in hundredths of Cur.
	Amount    int64     `json:"amount"`
	Cur       string    `json:"cur"`
	Rate      float64   `json:"rate"`
	Category  string    `json:"category"`
	Unit      CycleUnit `json:"unit"`
	Every     int64     `json:"every"`
	StartDate string    `json:"start_date"`
	// TrackFrom, for a new one: the first day whose charge is recorded
	// (backfill or not); "" for today. Ignored by updates.
	TrackFrom string  `json:"track_from,omitempty"`
	EndDate   *string `json:"end_date"`
	Note      string  `json:"note"`
}

// SaveSubscription updates subscription id, or adds one when id is "", then
// records due charges, and returns its id. A new schedule, or a restart,
// records from today on; stopping it earlier than before deletes the
// charges recorded on or after the new stop day.
func (s *Store) SaveSubscription(in SubscriptionInput, id string) (string, error) {
	err := s.write(func(c *Change) error {
		var err error
		id, err = s.saveSubscriptionLocked(in, id, c)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) saveSubscriptionLocked(in SubscriptionInput, id string, c *Change) (string, error) {
	t := s.nowMs()
	day := s.today()
	if id != "" {
		old, err := queryOne[Subscription](s, `SELECT * FROM subscriptions WHERE id = ?`, id)
		if err != nil {
			return "", err
		}
		trackFrom := day
		if old != nil {
			trackFrom = old.TrackFrom
		}
		// A new schedule, or a restart, records from today on: the charges
		// already recorded stand, and the gap is not filled in.
		rescheduled := old != nil && (old.Unit != in.Unit || old.Every != in.Every || old.StartDate != in.StartDate)
		restarted := old != nil && old.EndDate != nil && *old.EndDate != "" && (in.EndDate == nil || *in.EndDate == "")
		if (rescheduled || restarted) && trackFrom < day {
			trackFrom = day
		}
		stmts := []sqliteStatement{stmt(`UPDATE subscriptions SET name = ?, amount = ?, cur = ?, rate = ?, category = ?, unit = ?, every = ?, start_date = ?,
                track_from = ?, end_date = ?, note = ?, updated_at = ? WHERE id = ?`,
			in.Name, in.Amount, in.Cur, in.Rate, in.Category, string(in.Unit), in.Every, in.StartDate, trackFrom, in.EndDate, in.Note, t, id)}
		c.add("subscriptions", id)
		// Stopped earlier than before (say, "I cancelled it last month"): the
		// charges recorded since then never happened.
		if in.EndDate != nil && *in.EndDate != "" && (old == nil || old.EndDate == nil || *old.EndDate == "" || *in.EndDate < *old.EndDate) {
			stmts = append(stmts, stmt(`UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND `+live+` AND date >= ?`,
				t, t, id, *in.EndDate))
			c.add("transactions")
		}
		if err := s.tx(stmts); err != nil {
			return "", err
		}
	} else {
		id = NewID()
		trackFrom := in.TrackFrom
		if trackFrom == "" {
			trackFrom = day
		}
		if _, err := s.exec(`INSERT INTO subscriptions(id, name, amount, cur, rate, category, unit, every, start_date, track_from, end_date, note,
         created_at, updated_at)
       VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			id, in.Name, in.Amount, in.Cur, in.Rate, in.Category, string(in.Unit), in.Every, in.StartDate, trackFrom, in.EndDate, in.Note, t, t); err != nil {
			return "", err
		}
		c.add("subscriptions", id)
	}
	charged, err := s.chargeDueLocked()
	if len(charged) > 0 {
		c.add("transactions", charged...)
	}
	return id, err
}

// SetSubscriptionStopped stops a subscription today, or starts it again
// (recording from today on). An unknown id does nothing.
func (s *Store) SetSubscriptionStopped(id string, stopped bool) error {
	return s.write(func(c *Change) error {
		sub, err := s.GetSubscription(id)
		if err != nil || sub == nil {
			return err
		}
		var end *string
		if stopped {
			d := s.today()
			end = &d
		}
		_, err = s.saveSubscriptionLocked(SubscriptionInput{
			Name: sub.Name, Amount: sub.Amount, Cur: sub.Cur, Rate: sub.Rate, Category: sub.Category,
			Unit: sub.Unit, Every: sub.Every, StartDate: sub.StartDate, TrackFrom: sub.TrackFrom,
			EndDate: end, Note: sub.Note,
		}, id, c)
		return err
	})
}

// DeleteSubscription moves a subscription and its charges to the
// tombstones, and returns the stamp for RestoreSubscription.
func (s *Store) DeleteSubscription(id string) (int64, error) {
	var t int64
	err := s.write(func(c *Change) error {
		t = s.nowMs()
		c.add("subscriptions", id)
		c.add("transactions")
		return s.tx([]sqliteStatement{
			stmt(`UPDATE subscriptions SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, id),
			stmt(`UPDATE transactions SET deleted_at = ?, updated_at = ? WHERE sub_id = ? AND `+live, t, t, id),
		})
	})
	return t, err
}

// RestoreSubscription undoes DeleteSubscription.
func (s *Store) RestoreSubscription(id string, stamp int64) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		c.add("subscriptions", id)
		c.add("transactions")
		return s.tx([]sqliteStatement{
			stmt(`UPDATE subscriptions SET deleted_at = NULL, updated_at = ? WHERE id = ?`, t, id),
			stmt(`UPDATE transactions SET deleted_at = NULL, updated_at = ? WHERE sub_id = ? AND deleted_at = ?`, t, id, stamp),
		})
	})
}

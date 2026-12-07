package store

import (
	"testing"
	"time"
)

func txIDs[T interface{ txID() string }](xs []T) []string {
	out := []string{}
	for _, x := range xs {
		out = append(out, x.txID())
	}
	return out
}

func (t Transaction) txID() string { return t.ID }
func (t TxQueryRow) txID() string  { return t.ID }
func (t TripExpense) txID() string { return t.ID }

func TestLedger(t *testing.T) {
	s, _ := openTest(t)
	lunch := must[string](t)(s.SaveTransaction(TxInput{Expense, 3500, "food", "lunch 50%_off", "2026-12-03"}, ""))
	salary := must[string](t)(s.SaveTransaction(TxInput{Income, 1000000, "salary", "", "2026-12-01"}, ""))
	taxi := must[string](t)(s.SaveTransaction(TxInput{Expense, 2000, "transport", "taxi", "2026-12-03"}, ""))
	nov := must[string](t)(s.SaveTransaction(TxInput{Expense, 1500, "food", "coffee", "2026-11-20"}, ""))

	// Newest date first, then newest created.
	eq(t, txIDs(must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeAll))), []string{taxi, lunch, salary})
	eq(t, txIDs(must[[]Transaction](t)(s.ListTransactions("2026-11", ScopeDaily))), []string{nov})

	ok(t, s.DeleteTransaction(taxi))
	eq(t, txIDs(must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeAll))), []string{lunch, salary})
	if must[*TransactionRow](t)(s.GetTransaction(taxi)).DeletedAt == nil {
		t.Fatal("deleted record has no tombstone")
	}
	ok(t, s.RestoreTransaction(taxi))

	// Updating keeps the id.
	eq(t, must[string](t)(s.SaveTransaction(TxInput{Expense, 2200, "transport", "taxi", "2026-12-03"}, taxi)), taxi)
	eq(t, must[*TransactionRow](t)(s.GetTransaction(taxi)).Amount, int64(2200))

	// Queries: text with LIKE characters is literal, categories any-of.
	eq(t, txIDs(must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Text: "50%_"}))), []string{lunch})
	eq(t, txIDs(must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Text: "5%off"}))), []string{})
	eq(t, txIDs(must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Categories: []string{"food", "salary"}, From: "2026-12-01"}))), []string{lunch, salary})
	eq(t, txIDs(must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Type: Expense, To: "2026-12-02"}))), []string{nov})
	eq(t, txIDs(must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Limit: 1}))), []string{taxi})

	eq(t, must[[]CategoryMonth](t)(s.CategoryMonthly("2026-11", "2026-12", ScopeAll)), []CategoryMonth{
		{"2026-11", "food", 1500, 1}, {"2026-12", "food", 3500, 1}, {"2026-12", "transport", 2200, 1},
	})
	eq(t, must[[]MonthTotal](t)(s.MonthlyTotals("2026-01", "2026-12", ScopeAll)), []MonthTotal{
		{"2026-11", 0, 1500}, {"2026-12", 1000000, 5700},
	})
}

func TestTrips(t *testing.T) {
	s, clk := openTest(t)
	trip := must[string](t)(s.SaveTrip(TripInput{
		Name: "Tokyo", StartDate: sp("2026-12-01"), EndDate: sp("2026-12-08"), Budget: 1000000,
		Cur: "JPY", Rate: 0.0479, Members: []Member{{"a", "Ann"}, {"b", "Bo"}}, Note: "",
	}, ""))
	plain := must[string](t)(s.SaveTrip(TripInput{Name: "Local", Cur: "", Rate: 7}, ""))
	tr := must[*Trip](t)(s.GetTrip(trip))
	eq(t, tr.Members, `[{"id":"a","name":"Ann"},{"id":"b","name":"Bo"}]`)
	eq(t, ParseMembers(&tr.Members), []Member{{"a", "Ann"}, {"b", "Bo"}})
	eq(t, must[*Trip](t)(s.GetTrip(plain)).Rate, 1.0) // no currency: rate 1

	// 10,000 円 hotel paid by a, three ways: my share is ¥159.67.
	hotel := must[string](t)(s.SaveTripExpense(TripExpenseInput{
		TripID: trip, Category: "hotel", Note: "hotel", Date: "2026-12-02", Cur: "JPY",
		OrigAmount: 1000000, Payer: "a", Split: EqualSplit(Me, "a", "b"),
	}, ""))
	// ¥300 dinner I paid, custom split, none of it mine.
	plan := must[string](t)(s.SavePlan(PlanInput{TripID: trip, Title: "Food", Category: "food", Cur: "JPY", Amount: 2000000}, ""))
	dinner := must[string](t)(s.SaveTripExpense(TripExpenseInput{
		TripID: trip, PlanID: &plan, Category: "food", Note: "dinner", Date: "2026-12-03", Cur: "",
		OrigAmount: 30000, Payer: Me, Split: Split{Mode: SplitAmount, Amounts: []MemberAmount{{"a", 10000}, {"b", 20000}}},
	}, ""))
	eq(t, must[*TransactionRow](t)(s.GetTransaction(hotel)).Amount, int64(15967))
	eq(t, *must[*TransactionRow](t)(s.GetTransaction(dinner)).Split, `{"mode":"amount","amounts":{"a":10000,"b":20000}}`)

	exps := must[[]TripExpense](t)(s.ListTripExpenses(trip))
	eq(t, txIDs(exps), []string{dinner, hotel})
	eq(t, exps[1].OrigAmount, int64(1000000))
	eq(t, *exps[1].Cur, "JPY")

	_ = must[string](t)(s.SavePlan(PlanInput{TripID: trip, Title: "Rail", Category: "transport", Cur: "", Amount: 50000}, ""))
	trips := must[[]TripSummary](t)(s.ListTrips())
	eq(t, len(trips), 2)
	var tokyo TripSummary
	for _, x := range trips {
		if x.ID == trip {
			tokyo = x
		}
	}
	eq(t, tokyo.Spent, int64(47900+30000))
	eq(t, tokyo.Mine, int64(15967))
	eq(t, tokyo.Count, int64(2))
	eq(t, tokyo.Planned, int64(95800+50000))

	// The ledger counts my share only; a bill with no share of mine is not mine.
	month := must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeAll))
	eq(t, txIDs(month), []string{hotel})
	eq(t, *month[0].TripName, "Tokyo")
	eq(t, len(must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeDaily))), 0)
	eq(t, txIDs(must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeTrip(trip)))), []string{hotel})
	eq(t, must[[]TripTotal](t)(s.TripsInMonth("2026-12")), []TripTotal{{trip, "Tokyo", 15967}})

	// Settlements and balances.
	set := must[string](t)(s.AddSettlement(SettlementInput{TripID: trip, FromID: Me, ToID: "a", Amount: 5000, Date: "2026-12-04"}))
	eq(t, must[[]TripSettlement](t)(s.ListSettlements(trip))[0].ID, set)
	var se []SplitExpense
	for _, e := range exps {
		se = append(se, SplitExpense{Amount: e.OrigAmount, Cur: e.Cur, Payer: e.Payer, Split: ParseSplit(&e.Split, nil)})
	}
	bal := Balances([]string{Me, "a", "b"}, se, []Settlement{{Me, "a", 5000}}, tr.Rate)
	var total int64
	for _, b := range bal {
		total += b.Net
	}
	eq(t, total, int64(0))
	ok(t, s.DeleteSettlement(set))
	eq(t, len(must[[]TripSettlement](t)(s.ListSettlements(trip))), 0)
	ok(t, s.RestoreSettlement(set))
	eq(t, len(must[[]TripSettlement](t)(s.ListSettlements(trip))), 1)

	// A new rate rewrites my share.
	clk.add(time.Second)
	_ = must[string](t)(s.SaveTrip(TripInput{Name: "Tokyo", Cur: "JPY", Rate: 0.05, Members: []Member{{"a", "Ann"}, {"b", "Bo"}}}, trip))
	eq(t, must[*TransactionRow](t)(s.GetTransaction(hotel)).Amount, int64(16667))
	eq(t, must[*TransactionRow](t)(s.GetTransaction(dinner)).Amount, int64(0))

	// Plans.
	ok(t, s.DeletePlan(plan))
	eq(t, len(must[[]TripPlan](t)(s.ListPlans(trip))), 1)
	ok(t, s.RestorePlan(plan))
	eq(t, must[[]TripPlan](t)(s.ListPlans(trip))[0].ID, plan)
	eq(t, must[string](t)(s.SavePlan(PlanInput{Title: "Meals", Category: "food", Cur: "JPY", Amount: 1}, plan)), plan)
	eq(t, must[[]TripPlan](t)(s.ListPlans(trip))[0].Title, "Meals")

	// Deleting a trip takes its rows; restoring brings back only those.
	ok(t, s.DeleteSettlement(set))
	clk.add(time.Second)
	stamp := must[int64](t)(s.DeleteTrip(trip))
	if must[*Trip](t)(s.GetTrip(trip)) != nil {
		t.Fatal("deleted trip still live")
	}
	eq(t, len(must[[]TripExpense](t)(s.ListTripExpenses(trip))), 0)
	ok(t, s.RestoreTrip(trip, stamp))
	eq(t, len(must[[]TripExpense](t)(s.ListTripExpenses(trip))), 2)
	eq(t, len(must[[]TripPlan](t)(s.ListPlans(trip))), 2)
	eq(t, len(must[[]TripSettlement](t)(s.ListSettlements(trip))), 0) // deleted earlier
}

func TestSubscriptions(t *testing.T) {
	s, clk := openTest(t) // today is 2026-12-06
	sub := must[string](t)(s.SaveSubscription(SubscriptionInput{
		Name: "Music", Amount: 1500, Category: "software", Unit: UnitMonth, Every: 1,
		StartDate: "2026-09-10", TrackFrom: "2026-09-01", Rate: 1,
	}, ""))
	charges := must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub))
	var dates []string
	for _, c := range charges {
		dates = append(dates, c.Date)
	}
	eq(t, dates, []string{"2026-11-10", "2026-10-10", "2026-09-10"})
	eq(t, charges[0].ID, sub+"-20261110")
	eq(t, charges[0].Note, "Music")
	if charges[0].Cur != nil || charges[0].OrigAmount != nil {
		t.Fatal("CNY charge has no original")
	}
	nov := must[[]Transaction](t)(s.ListTransactions("2026-11", ScopeAll))
	eq(t, *nov[0].SubName, "Music")
	eq(t, *nov[0].SubID, sub)

	// Foreign currency, backfill from today only.
	usd := must[string](t)(s.SaveSubscription(SubscriptionInput{
		Name: "Cloud", Amount: 999, Cur: "USD", Rate: 7.2, Category: "software", Unit: UnitMonth, Every: 1,
		StartDate: "2026-11-06",
	}, ""))
	uc := must[[]SubscriptionCharge](t)(s.SubscriptionCharges(usd))
	eq(t, len(uc), 1)
	eq(t, uc[0].Date, "2026-12-06")
	eq(t, uc[0].Amount, int64(7193))
	eq(t, *uc[0].Cur, "USD")
	eq(t, *uc[0].OrigAmount, int64(999))

	subs := must[[]SubscriptionSummary](t)(s.ListSubscriptions())
	eq(t, len(subs), 2)
	eq(t, subs[0].ID, sub)
	eq(t, subs[0].Paid, int64(4500))
	eq(t, subs[0].Count, int64(3))
	eq(t, *subs[0].LastDate, "2026-11-10")

	// Charging is idempotent.
	ok(t, s.ChargeDue())
	eq(t, count(t, s, `SELECT COUNT(*) AS n FROM transactions WHERE sub_id IS NOT NULL`), int64(4))

	// Time passes: the next charge appears on its day.
	clk.set(time.Date(2026, 12, 10, 9, 0, 0, 0, time.Local))
	eq(t, len(must[[]Transaction](t)(s.ListTransactions("2026-12", ScopeAll))), 2)

	// Stopped "last month": charges on or after the stop day go.
	in := SubscriptionInput{Name: "Music", Amount: 1500, Category: "software", Unit: UnitMonth, Every: 1,
		StartDate: "2026-09-10", EndDate: sp("2026-11-01"), Rate: 1}
	_ = must[string](t)(s.SaveSubscription(in, sub))
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub))), 2)

	// Restarting records from today on; the gap is not filled.
	clk.set(time.Date(2027, 1, 15, 9, 0, 0, 0, time.Local))
	ok(t, s.SetSubscriptionStopped(sub, false))
	got := must[*Subscription](t)(s.GetSubscription(sub))
	if got.EndDate != nil || got.TrackFrom != "2027-01-15" {
		t.Fatalf("restarted %+v", got)
	}
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub))), 2) // Jan 10 is before tracking
	clk.set(time.Date(2027, 2, 10, 9, 0, 0, 0, time.Local))
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub))), 3)

	ok(t, s.SetSubscriptionStopped(sub, true))
	eq(t, *must[*Subscription](t)(s.GetSubscription(sub)).EndDate, "2027-02-10")
	// The stop day's own charge goes too.
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub))), 2)

	// Delete and undo.
	clk.add(time.Second)
	stamp := must[int64](t)(s.DeleteSubscription(usd))
	if must[*Subscription](t)(s.GetSubscription(usd)) != nil {
		t.Fatal("deleted subscription still live")
	}
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(usd))), 0)
	ok(t, s.RestoreSubscription(usd, stamp))
	// Restored with its charges (Dec 6, Jan 6, Feb 6).
	eq(t, len(must[[]SubscriptionCharge](t)(s.SubscriptionCharges(usd))), 3)
}

package gui

import (
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// ledgerStandIn shows the ledger's trips and subscriptions views when the
// ledger section itself is not in this build (it is another module's).
type ledgerStandIn struct{ a *App }

func (l ledgerStandIn) view() SectionView { return l.a.LedgerViewOf(l.a.LedgerView) }
func (l ledgerStandIn) ListTitle() string { return l.view().ListTitle() }
func (l ledgerStandIn) ListActions(c *ui.Context) {
	l.view().ListActions(c)
}
func (l ledgerStandIn) List(c *ui.Context) {
	ui.Row(c).Padding(8, 8, 0, 8).Children(func() {
		Seg(l.a, c, &l.a.LedgerView, []SegOption[LedgerView]{{Value: LedgerMonth, Label: "月度"}, {Value: LedgerTrips, Label: "事项预算"}, {Value: LedgerSubs, Label: "订阅"}})
	})
	l.view().List(c)
}
func (l ledgerStandIn) Page(c *ui.Context) { l.view().Page(c) }

// ledgerApp is a test app showing the ledger in one of the views.
func ledgerApp(t *testing.T, layout Layout, theme string, view LedgerView) *App {
	t.Helper()
	a := newTestApp(t, layout, theme)
	if a.sections[SecLedger] == nil {
		a.sections[SecLedger] = ledgerStandIn{a}
	}
	a.Go(SecLedger)
	a.LedgerView = view
	return a
}

// seedTrip adds a trip of three to Tokyo in yen, with a plan, bills and a
// settlement, and returns its id.
func seedTrip(t *testing.T, st *store.Store) string {
	t.Helper()
	start, end := store.AddDays(store.Today(), -3), store.AddDays(store.Today(), 4)
	id, err := st.SaveTrip(store.TripInput{Name: "东京 · 12 月", StartDate: &start, EndDate: &end, Budget: 1500000, Cur: "JPY", Rate: 0.048,
		Members: []store.Member{{ID: "m1", Name: "小林"}, {ID: "m2", Name: "阿杰"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	flight, err := st.SavePlan(store.PlanInput{TripID: id, Title: "往返机票", Category: "transport", Amount: 600000}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePlan(store.PlanInput{TripID: id, Title: "酒店", Category: "housing", Cur: "JPY", Amount: 12000000}, ""); err != nil {
		t.Fatal(err)
	}
	all := store.EqualSplit(store.Me, "m1", "m2")
	for _, e := range []store.TripExpenseInput{
		{TripID: id, PlanID: &flight, Category: "transport", Note: "机票", Date: start, OrigAmount: 620000, Payer: store.Me, Split: all},
		{TripID: id, Category: "food", Note: "一兰拉面", Date: store.Today(), Cur: "JPY", OrigAmount: 450000, Payer: "m1", Split: all},
		{TripID: id, Category: "food", Note: "便利店", Date: store.Today(), Cur: "JPY", OrigAmount: 120000, Payer: "m2", Split: store.EqualSplit("m2")},
	} {
		if _, err := st.SaveTripExpense(e, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.AddSettlement(store.SettlementInput{TripID: id, FromID: "m2", ToID: store.Me, Amount: 10000, Date: store.Today()}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestTripsSnapshots(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := ledgerApp(t, l, theme, LedgerTrips)
			id := seedTrip(t, a.Store)
			solo, _ := a.Store.SaveTrip(store.TripInput{Name: "周末露营", Budget: 80000, Archived: true}, "")
			_ = solo
			tt := newTester(a)
			tt.Frame()
			if a.TripID != id {
				t.Fatalf("the first trip opens: %q, want %q", a.TripID, id)
			}
			name := string(l) + "-" + theme + "-trips"
			snapshot(t, tt, name)
			for _, it := range []*TripItem{{Kind: "edit"}, {Kind: "plan"}, {Kind: "expense"}} {
				a.TripItem = it
				tt.Frame()
				snapshot(t, tt, name+"-"+it.Kind)
			}
			a.TripItem = nil
		}
	}
}

func TestTripsEmpty(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("没有事项") {
		t.Errorf("empty list: %q", tt.Texts())
	}
}

func TestTripCreateAndDelete(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("新事项"); err != nil {
		t.Fatal(err)
	}
	if a.TripID != "new" || !tt.HasText("新事项") {
		t.Fatalf("new trip form: %q %q", a.TripID, tt.Texts())
	}
	tt.Type("京都")
	if err := tt.Click("添加成员"); err != nil {
		t.Fatal(err)
	}
	tt.Type("小林")
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("创建"); err != nil {
		t.Fatal(err)
	}
	trips, _ := a.Store.ListTrips()
	if len(trips) != 1 || trips[0].Name != "京都" || a.TripID != trips[0].ID {
		t.Fatalf("created: %+v, open %q", trips, a.TripID)
	}
	if ms := store.ParseMembers(&trips[0].Members); len(ms) != 1 || ms[0].Name != "小林" {
		t.Errorf("members: %+v", ms)
	}
	tt.Frame()
	if !tt.HasText("2 人") {
		t.Errorf("overview count: %q", tt.Texts())
	}
	// Delete from the edit form, then undo.
	if err := tt.Click("编辑事项"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	if trips, _ := a.Store.ListTrips(); len(trips) != 0 {
		t.Fatalf("not deleted: %+v", trips)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if trips, _ := a.Store.ListTrips(); len(trips) != 1 || a.TripID != trips[0].ID {
		t.Fatalf("not restored: %+v %q", trips, a.TripID)
	}
}

func TestTripPlanAndExpense(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	id := seedTrip(t, a.Store)
	tt := newTester(a)
	tt.Frame()
	// 添加计划, saved and continued with Enter.
	if err := tt.Click("计划"); err != nil {
		t.Fatal(err)
	}
	if a.TripItem == nil || a.TripItem.Kind != "plan" {
		t.Fatalf("计划 opens the plan form: %+v", a.TripItem)
	}
	if !tt.Focused("项目") {
		t.Logf("focus is not in 项目")
	}
	tt.Type("门票")
	if err := tt.Click("金额"); err != nil {
		t.Fatal(err)
	}
	r, _ := tt.Find("金额")
	t.Logf("金额 at %+v, focused %v %v", r, tt.Focused("金额"), tt.Focused("项目"))
	tt.Type("300")
	if f := a.LedgerViewOf(LedgerTrips).(*trView).plan; f.amount != "300" || f.title != "门票" {
		t.Fatalf("typed: %q %q, focus in 金额 %v", f.title, f.amount, tt.Focused("金额"))
	}
	tt.Key(0, ui.KeyEnter)
	plans, _ := a.Store.ListPlans(id)
	if len(plans) != 3 || plans[2].Title != "门票" || plans[2].Amount != 30000 {
		t.Fatalf("plans: %+v", plans)
	}
	if a.TripItem == nil || a.TripItem.Kind != "plan" {
		t.Errorf("保存并继续 keeps the form: %+v", a.TripItem)
	}
	tt.Key(0, ui.KeyEscape)
	if a.TripItem != nil {
		t.Fatalf("escape closes: %+v", a.TripItem)
	}
	// 记实际 from the plan row prefills the bill.
	tt.Frame()
	if err := tt.Click("记实际"); err != nil {
		t.Fatal(err)
	}
	if a.TripItem == nil || a.TripItem.Kind != "expense" || a.TripItem.PlanID == "" {
		t.Fatalf("记实际: %+v", a.TripItem)
	}
	if !tt.HasText("记实际 · 往返机票") {
		t.Errorf("title: %q", tt.Texts())
	}
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	exps, _ := a.Store.ListTripExpenses(id)
	if len(exps) != 4 {
		t.Fatalf("expenses: %d", len(exps))
	}
	found := false
	for _, e := range exps {
		if trDeref(e.PlanID) != "" && e.Note == "往返机票" && e.OrigAmount == 600000 && e.Amount == 200000 {
			found = true
		}
	}
	if !found {
		t.Errorf("the plan's bill, split three ways: %+v", exps)
	}
}

func TestTripSettleUp(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	id := seedTrip(t, a.Store)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("AA 结算") || !tt.HasText("结清记录") {
		t.Fatalf("group sections: %q", tt.Texts())
	}
	before, _ := a.Store.ListSettlements(id)
	if err := tt.Click("已结清"); err != nil {
		t.Fatal(err)
	}
	after, _ := a.Store.ListSettlements(id)
	if len(after) != len(before)+1 {
		t.Fatalf("settled: %d → %d", len(before), len(after))
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if s, _ := a.Store.ListSettlements(id); len(s) != len(before) {
		t.Errorf("undo: %d", len(s))
	}
}

func TestTripListKeys(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	first := seedTrip(t, a.Store)
	second, _ := a.Store.SaveTrip(store.TripInput{Name: "另一个"}, "")
	tt := newTester(a)
	tt.Frame()
	trips, _ := a.Store.ListTrips()
	if a.TripID != trips[0].ID {
		t.Fatalf("first: %q", a.TripID)
	}
	tt.Key(0, ui.KeyDown)
	if a.TripID != trips[1].ID {
		t.Errorf("down: %q, want %q", a.TripID, trips[1].ID)
	}
	tt.Key(0, ui.KeyUp)
	if a.TripID != trips[0].ID {
		t.Errorf("up: %q", a.TripID)
	}
	_, _ = first, second
}

func TestTripRange(t *testing.T) {
	s, e := "2026-12-20", "2026-12-27"
	if got := trRange(&s, &e); got != "12/20 – 12/27 · 8 天" {
		t.Errorf("range %q", got)
	}
	if got := trRange(&s, nil); got != "12/20" {
		t.Errorf("start only %q", got)
	}
	if got := trAmountText(1250); got != "12.5" {
		t.Errorf("amount %q", got)
	}
	if trAmountText(100) != "1" || trAmountText(1205) != "12.05" {
		t.Errorf("amount text %q", trAmountText(100))
	}
}

func TestTripExpenseSplitByAmount(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "light", LedgerTrips)
	id := seedTrip(t, a.Store)
	tt := newTester(a)
	tt.Frame()
	if err := tt.Click("记一笔"); err != nil {
		t.Fatal(err)
	}
	tt.Type("3000") // in yen, the trip's currency
	if err := tt.Click("按金额"); err != nil {
		t.Fatal(err)
	}
	f := a.LedgerViewOf(LedgerTrips).(*trView).expense
	if f.mode != store.SplitAmount || f.custom[store.Me] != "1000" || f.custom["m1"] != "1000" {
		t.Fatalf("starts from the even split: %+v", f.custom)
	}
	f.custom["m2"] = "500"
	tt.Frame()
	if !tt.HasText("已分 2,500 円 / 3,000 円，还差 500 円") {
		t.Errorf("hint: %q", tt.Texts())
	}
	f.custom["m2"] = "1000"
	f.payer = "m1"
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	exps, _ := a.Store.ListTripExpenses(id)
	e := exps[0]
	if e.OrigAmount != 300000 || trDeref(e.Cur) != "JPY" || e.Payer != "m1" || e.Amount != 4800 {
		t.Errorf("saved: %+v", e)
	}
	if sp := store.ParseSplit(&e.Split, nil); sp.Mode != store.SplitAmount || len(sp.Amounts) != 3 {
		t.Errorf("split: %+v", sp)
	}
}

func TestTripExpenseEditor(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	id := seedTrip(t, a.Store)
	exps, _ := a.Store.ListTripExpenses(id)
	a.TxID = exps[0].ID
	view := func(c *ui.Context) {
		a.pal = NewPalette(false, a.Prefs.Accent, a.Prefs.Layout)
		ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() {
			if a.TxID != "" {
				a.TripExpenseEditor(c, a.TxID, id)
			}
		})
	}
	tt := ui.NewTester(view, 900, 700)
	tt.Frame()
	if !tt.HasText("编辑支出") || !tt.HasText("东京 · 12 月") {
		t.Fatalf("editor: %q", tt.Texts())
	}
	if err := tt.Click("东京 · 12 月"); err != nil {
		t.Fatal(err)
	}
	if a.LedgerView != LedgerTrips || a.TripID != id || a.TxID != "" {
		t.Errorf("to the trip: %q %q %q", a.LedgerView, a.TripID, a.TxID)
	}
}

func TestTripNarrowAndPlanSnapshots(t *testing.T) {
	a := ledgerApp(t, LayoutConsole, "dark", LedgerTrips)
	id := seedTrip(t, a.Store)
	plans, _ := a.Store.ListPlans(id)
	tt := newTester(a)
	tt.SetSize(900, 820)
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "trips-narrow")
	a.TripItem = &TripItem{Kind: "plan", ID: plans[0].ID}
	tt.Frame()
	if !tt.HasText("已记的实际支出") || !tt.HasText("记实际") {
		t.Errorf("plan with bills: %q", tt.Texts())
	}
	snapshot(t, tt, "trips-plan-linked")
}

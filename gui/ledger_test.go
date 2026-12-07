package gui

import (
	"fmt"
	"reflect"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// mention.test.ts

func TestMentionIn(t *testing.T) {
	cases := []struct {
		note string
		want *txMention
	}{
		{"拉面 @东京", &txMention{Query: "东京", Rest: "拉面"}},
		{"@", &txMention{Query: "", Rest: ""}},
		{"@Tokyo", &txMention{Query: "tokyo", Rest: ""}},
		// Not a mention: mid-word, or already followed by more text.
		{"a@b.com", nil},
		{"@东京 拉面", nil},
	}
	for _, tc := range cases {
		if got := mentionIn(tc.note); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("mentionIn(%q) = %+v, want %+v", tc.note, got, tc.want)
		}
	}
}

func TestMatchTrips(t *testing.T) {
	trips := []string{"去东京", "东京 · 12 月", "装修"}
	name := func(s string) string { return s }
	if got := matchTrips(trips, name, "东京"); !reflect.DeepEqual(got, []string{"东京 · 12 月", "去东京"}) {
		t.Errorf("prefix first: %v", got)
	}
	if got := matchTrips(trips, name, ""); len(got) != 3 {
		t.Errorf("empty query: %v", got)
	}
	if got := matchTrips(trips, name, "大阪"); len(got) != 0 {
		t.Errorf("no match: %v", got)
	}
}

// The amount field keeps at most two decimals as you type (QuickTx.tsx).
func TestQuickAmount(t *testing.T) {
	cases := []struct{ prev, typed, want string }{
		{"", "12", "12"},
		{"12", "12.", "12."},
		{"12.5", "12.50", "12.50"},
		{"12.50", "12.501", "12.50"},
		{"", "+100", "+100"},
		{"", "-3", "-3"},
		{"", "¥12", "12"},
		{"", "12元", "12"},
		{"1", "1+", "1"},
		{"", "1.2.3", ""},
		{"", ".5", ".5"},
	}
	for _, tc := range cases {
		if got := quickAmount(tc.prev, tc.typed); got != tc.want {
			t.Errorf("quickAmount(%q, %q) = %q, want %q", tc.prev, tc.typed, got, tc.want)
		}
	}
	for _, tc := range []struct {
		in         string
		cents      int64
		income, ok bool
	}{
		{"12.5", 1250, false, true},
		{"+100", 10000, true, true},
		{" -3 ", 300, false, true},
		{"+", 0, true, false},
		{"", 0, false, false},
		{".5", 0, false, false},
	} {
		cents, income, ok := quickCents(tc.in)
		if ok != tc.ok || ok && cents != tc.cents || income != tc.income {
			t.Errorf("quickCents(%q) = %d %v %v", tc.in, cents, income, ok)
		}
	}
}

func TestLedgerHelpers(t *testing.T) {
	for cents, want := range map[int64]string{0: "¥0", 149: "¥1", 150: "¥2", 123456789: "¥1,234,568", -250: "-¥3"} {
		if got := ledgerYuan0(cents); got != want {
			t.Errorf("ledgerYuan0(%d) = %q, want %q", cents, got, want)
		}
	}
	if got := barScale([]int64{0, 100, 120, 90, 110, 380000}); got != 120*3/2 {
		t.Errorf("barScale with a peak = %d", got)
	}
	if got := barScale([]int64{100, 300}); got != 300 {
		t.Errorf("barScale = %d", got)
	}
	eased := calm([]int64{0, 400, 0})
	var sum float64
	for _, v := range eased {
		sum += v
	}
	if sum < 399.99 || sum > 400.01 || eased[0] <= 0 {
		t.Errorf("calm keeps the total and spreads a day: %v", eased)
	}
}

func TestLedgerStrata(t *testing.T) {
	day := func(d int) string { return fmt.Sprintf("2026-11-%02d", d) }
	txs := []store.Transaction{
		{Type: "expense", Amount: 380000, Category: "rent", Date: day(1)},
		{Type: "expense", Amount: 5000, Category: "lunch", Date: day(2)},
		{Type: "expense", Amount: 4000, Category: "food", Date: day(3)},
		{Type: "expense", Amount: 100, Category: "taxi", Date: day(3)},
		{Type: "income", Amount: 900000, Category: "salary", Date: day(5)},
		{Type: "expense", Amount: 999, Category: "food", Date: day(20)}, // past day n
	}
	bands := ledgerStrata(txs, 10, 0.05)
	if len(bands) != 2 {
		t.Fatalf("bands: %+v", bands)
	}
	if bands[0].sum != 380000 {
		t.Errorf("the largest at the bottom: %+v", bands[0])
	}
	// 餐饮 (9000) and 交通 (100) are thin beside rent: together as 其他.
	if bands[1].label != "其他" || bands[1].sum != 9100 || bands[1].days[2] != 4100 {
		t.Errorf("rest: %+v", bands[1])
	}
	if ledgerStrata(nil, 10, 0.05) != nil {
		t.Error("no spending, no layers")
	}
}

// seedLedger records a month of spending, an income, a trip's bill and a
// note, in the current month.
func seedLedger(t *testing.T, a *App) {
	t.Helper()
	month := monthOf(today())
	day := func(d int) string {
		if d > store.DaysInMonth(month) {
			d = store.DaysInMonth(month)
		}
		if s := fmt.Sprintf("%s-%02d", month, d); s <= today() {
			return s
		}
		return today()
	}
	add := func(typ string, cents int64, cat, note string, d int) {
		if _, err := a.Store.SaveTransaction(store.TxInput{Type: store.TxType(typ), Amount: cents, Category: cat, Note: note, Date: day(d)}, ""); err != nil {
			t.Fatal(err)
		}
	}
	add("expense", 380000, "rent", "", 1)
	add("income", 1850000, "salary", "", 1)
	for d, v := range map[int]int64{1: 4600, 2: 6200, 3: 3800, 4: 8500, 5: 16800, 6: 3500} {
		add("expense", v, "lunch", "", d)
	}
	add("expense", 4200, "food", "和朋友吃火锅", 2)
	add("expense", 800, "metro", "", 3)
	add("expense", 22050, "shopping", "", 4)
	add("expense", 6800, "movie", "电影", 5)
	trip, err := a.Store.SaveTrip(store.TripInput{Name: "东京", Members: []store.Member{{ID: "m1", Name: "小林"}}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Store.SaveTripExpense(store.TripExpenseInput{TripID: trip, Category: "food", Note: "拉面", Date: day(3), OrigAmount: 12000,
		Payer: store.Me, Split: store.EqualSplit(store.Me, "m1")}, ""); err != nil {
		t.Fatal(err)
	}
	// Last month, for the trend.
	if _, err := a.Store.SaveTransaction(store.TxInput{Type: "expense", Amount: 420000, Category: "rent", Date: store.AddMonths(month, -1) + "-01"}, ""); err != nil {
		t.Fatal(err)
	}
}

func ledgerApp(t *testing.T, l Layout, theme string) (*App, *ui.Tester) {
	a := newTestApp(t, l, theme)
	seedLedger(t, a)
	a.Go(SecLedger)
	a.LedgerView = LedgerMonth
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	return a, tt
}

func TestLedgerMonthViews(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a, tt := ledgerApp(t, l, theme)
			name := string(l) + "-" + theme
			for _, s := range []string{"概览", "月度", "事项预算", "订阅", "收入", "累计支出", "支出分类", "近 6 个月", "和朋友吃火锅", "东京"} {
				if !tt.HasText(s) {
					t.Errorf("%s: no %q", name, s)
				}
			}
			snapshot(t, tt, "ledger-"+name+"-stats")
			a.TxID = "new"
			tt.Frame()
			tt.Frame()
			snapshot(t, tt, "ledger-"+name+"-new")
			a.TxID = ""
			a.QuickTxOpen = true
			tt.Frame()
			tt.Type("+12.5")
			tt.Key(0, ui.KeyTab)
			tt.Type("gz")
			tt.Frame()
			snapshot(t, tt, "ledger-"+name+"-quicktx")
			a.QuickTxOpen = false
			tt.Frame()
		}
	}
}

func TestLedgerNarrowAndEmpty(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	a.Go(SecLedger)
	tt := newTester(a)
	tt.Frame()
	if !tt.HasText("没有记录") {
		t.Error("empty month says so")
	}
	snapshot(t, tt, "ledger-empty")
	seedLedger(t, a)
	a.Prefs.ListW = 230
	a.LedgerMonth = store.AddMonths(a.LedgerMonth, -1)
	tt.SetSize(900, 760)
	tt.Frame()
	tt.Frame()
	snapshot(t, tt, "ledger-narrow")
	if tt.HasText("本月") {
		t.Error("a narrow list drops 本月")
	}
}

func TestLedgerFilterAndForm(t *testing.T) {
	a, tt := ledgerApp(t, LayoutConsole, "light")
	// A category row narrows the list.
	if err := tt.Click("交通"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.LedgerCat != "transport" {
		t.Fatalf("LedgerCat = %q", a.LedgerCat)
	}
	if tt.HasText("和朋友吃火锅") {
		t.Error("the filter hides other records")
	}
	if err := tt.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.LedgerCat != "" {
		t.Error("cleared")
	}

	// A record opens in the form; deleting it offers undo.
	if err := tt.Click("和朋友吃火锅"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("编辑记录") {
		t.Fatal("no form")
	}
	snapshot(t, tt, "ledger-edit")
	id := a.TxID
	if err := tt.Click("删除"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.TxID != "" {
		t.Error("deleting closes the form")
	}
	if tx, _ := a.Store.GetTransaction(id); tx == nil || tx.DeletedAt == nil {
		t.Fatal("not deleted")
	}
	if !tt.HasText("已删除记录") {
		t.Error("no undo toast")
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tx, _ := a.Store.GetTransaction(id); tx == nil || tx.DeletedAt != nil {
		t.Fatal("not restored")
	}

	// A new record: type an amount, pick a group, save.
	a.TxID = "new"
	tt.Frame()
	tt.Frame()
	tt.Type("33.5")
	tt.Frame()
	if err := tt.Click("交通"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("保存"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.TxID != "" {
		t.Error("saving closes the form")
	}
	found := false
	txs, _ := a.Store.ListTransactions(a.LedgerMonth, store.ScopeAll)
	for _, x := range txs {
		found = found || x.Amount == 3350 && x.Category == "transport"
	}
	if !found {
		t.Error("the new record wasn't saved")
	}

	// ↓ moves through the records.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.TxID == "" || a.TxID == "new" {
		t.Errorf("↓ selects the first record, got %q", a.TxID)
	}
}

func TestQuickTx(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	trip, _ := a.Store.SaveTrip(store.TripInput{Name: "东京 · 12 月", Members: []store.Member{{ID: "m1", Name: "小林"}}}, "")
	tt := newTester(a)
	tt.Frame()
	a.RunCommand("new-transaction")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("再记一笔") {
		t.Fatal("QuickTx didn't open")
	}
	// Nothing typed: the amount is wrong.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("金额要大于 0，最多两位小数") {
		t.Error("no amount error")
	}
	tt.Type("12.56")
	tt.Type("7") // a third decimal doesn't take
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Type("wc")
	tt.Frame()
	if !tt.HasText("午餐") {
		t.Error("typing wc lists 午餐")
	}
	tt.Key(0, ui.KeyTab) // picks the first match, on to the date
	tt.Frame()
	tt.Type("昨天")
	tt.Frame()
	if !tt.HasText("-¥12.56 · 餐饮 · 午餐 · 昨天") {
		t.Errorf("preview: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	tt.Type("面 @东京")
	tt.Frame()
	if !tt.HasText("东京 · 12 月") {
		t.Error("@ lists the trips")
	}
	tt.Key(0, ui.KeyEnter) // picks the trip
	tt.Frame()
	if !tt.HasText("2 人均分，我的份额 ¥6.28") {
		t.Errorf("trip preview: %v", tt.Texts())
	}
	snapshot(t, tt, "quicktx-trip")
	tt.Key(ui.Shift, ui.KeyEnter) // save and record another
	tt.Frame()
	if !a.QuickTxOpen {
		t.Fatal("⇧↵ keeps it open")
	}
	exp, _ := a.Store.ListTripExpenses(trip)
	if len(exp) != 1 || exp[0].Note != "面" {
		t.Fatalf("trip bill: %+v", exp)
	}
	if !tt.HasText("已记 东京 · 12 月 · 餐饮 · 午餐 -¥12.56 · 昨天") {
		t.Errorf("toast: %v", tt.Texts())
	}
	// Income needs no trip: drop it with ⌫ in the empty note.
	tt.Type("+800")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("事项只记支出，去掉开头的 +") {
		t.Errorf("income on a trip: %v", tt.Texts())
	}
	for range 3 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.QuickTxOpen {
		t.Fatal("↵ saves and closes")
	}
	txs, _ := a.Store.ListTransactions(monthOf(today()), store.ScopeDaily)
	ok := false
	for _, x := range txs {
		ok = ok || x.Type == "income" && x.Amount == 80000 && x.Category == "work" && x.Date == store.AddDays(today(), -1)
	}
	if !ok {
		t.Errorf("income: %+v", txs)
	}
}

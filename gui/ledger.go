package gui

import (
	"math"
	"strconv"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The ledger section (Ledger.tsx LedgerList / LedgerDetail): its list and
// page are those of the view chosen above the list, by month (ledger_month.go),
// trips or subscriptions, each registered with registerLedgerView.

func init() {
	registerSection(SecLedger, func(a *App) SectionView { return &ledgerSection{a: a} })
}

type ledgerSection struct{ a *App }

func (s *ledgerSection) view() SectionView { return s.a.LedgerViewOf(s.a.LedgerView) }

func (s *ledgerSection) ListTitle() string {
	if v := s.view(); v != nil {
		return v.ListTitle()
	}
	return "记账"
}

func (s *ledgerSection) ListActions(c *ui.Context) {
	if v := s.view(); v != nil {
		v.ListActions(c)
	}
}

func (s *ledgerSection) List(c *ui.Context) {
	a := s.a
	a.ledgerViewSwitch(c)
	ui.Column(c.Key("ledger-" + string(a.LedgerView))).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		if v := s.view(); v != nil {
			v.List(c)
		}
	})
}

func (s *ledgerSection) Page(c *ui.Context) {
	if v := s.view(); v != nil {
		v.Page(c)
		return
	}
	s.a.Empty(c, "无", nil)
}

// showLedgerView shows the ledger by month, its trips or its subscriptions.
func (a *App) showLedgerView(v LedgerView) { a.LedgerView, a.TripItem = v, nil }

// ledgerViewSwitch is the switch between 月度 / 事项预算 / 订阅 under the list's
// header (.lg-views): a segmented control in equal thirds.
func (a *App) ledgerViewSwitch(c *ui.Context) {
	opts := []SegOption[LedgerView]{{Value: LedgerMonth, Label: "月度"}, {Value: LedgerTrips, Label: "事项预算"}, {Value: LedgerSubs, Label: "订阅"}}
	row := ui.Row(c).Padding(8, 8, 0, 8).Shrink(0).AlignItems(ui.Stretch)
	if a.Layout() == LayoutGlass {
		row.Padding(4, 8, 4, 8)
	}
	row.Children(func() {
		if v, ok := segControl(a, c, "ledger-views", a.LedgerView, opts, true, nil); ok {
			a.showLedgerView(v)
		}
	})
}

// ledgerTxScope is UIState.LedgerScope as the store takes it.
func (a *App) ledgerTxScope() store.TxScope {
	switch a.LedgerScope {
	case "", "all":
		return store.ScopeAll
	case "daily":
		return store.ScopeDaily
	}
	return store.ScopeTrip(a.LedgerScope)
}

func (a *App) ledgerPageHeader(c *ui.Context, children func()) ui.Element {
	return a.PageHeader(c, children)
}

func (a *App) ledgerPageTitle(c *ui.Context, s string) ui.Element { return a.PageTitle(c, s) }

// ledgerYuan0 is a whole-yuan amount, "¥1,235" (the 6-month table, capped bars).
func ledgerYuan0(cents int64) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return sign + "¥" + ledgerGroup3(int64(math.Floor(float64(cents)/100+0.5)))
}

// ledgerGroup3 writes n with commas between groups of three digits.
func ledgerGroup3(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

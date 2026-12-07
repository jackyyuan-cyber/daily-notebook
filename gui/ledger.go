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
	if a.Layout() == LayoutGlass {
		a.glassLedgerViewSwitch(c)
		return
	}
	p := a.P()
	opts := []struct {
		v     LedgerView
		label string
	}{{LedgerMonth, "月度"}, {LedgerTrips, "事项预算"}, {LedgerSubs, "订阅"}}
	ui.Row(c).Padding(8, 8, 0, 8).Shrink(0).Children(func() {
		if a.Layout() == LayoutMac {
			items := make([]macSegItem, len(opts))
			for i, o := range opts {
				items[i] = macSegItem{label: o.label, key: o.v, on: a.LedgerView == o.v}
			}
			if i := a.macSegs(c, items, true); i >= 0 {
				a.showLedgerView(opts[i].v)
			}
			return // layout_mac.go
		}
		ui.Row(c).Grow(1).Padding(1).Gap(2).Radius(Radius).Background(p.Surface2).Border(1, p.Border).FocusGroup(ui.Horizontal).Children(func() {
			for _, o := range opts {
				on := a.LedgerView == o.v
				b := ui.ButtonBase(c.Key(o.v)).Height(CtlSm).Grow(1).Basis(0).MinWidth(0).Padding(0, 4).Radius(RadiusSm)
				color := p.Text2
				glide := on && (a.consoleMotion() || a.Layout() == LayoutMail) // the thumb slides (segThumb)
				switch {
				case glide:
					color = p.Text
				case on:
					b.Background(p.BgMain).Shadow(0, 0, 0, 1, p.Border).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06))
					color = p.Text
				case b.Hovered():
					color = p.Text
				}
				color = a.fadeColor(b, "fg", color)
				b.Children(func() {
					if glide {
						segThumb(a, c, b, &a.LedgerView, p.Border)
					}
					t := Txt(c, o.label, FsSm, color).NoWrap()
					if on {
						t.FontWeight(500)
					}
				})
				if b.Clicked() && !on {
					a.showLedgerView(o.v)
				}
			}
		})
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

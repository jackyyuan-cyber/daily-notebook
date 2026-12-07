package gui

import (
	"fmt"
	"strconv"
	"strings"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// Trips and other budgeted occasions (事项预算, src/features/ledger/Trips.tsx):
// a plan, the bills as they come (split AA when travelling with others), and
// who owes whom at the end. My share of each bill is an ordinary ledger
// record, so the monthly view counts it. The ledger section shows these views
// when a.LedgerView is LedgerTrips; it draws the 月度 / 事项预算 / 订阅 switch.

func init() {
	registerLedgerView(LedgerTrips, func(a *App) SectionView { return &trView{a: a} })
	// A trip's bill opened from the month list edits in place there.
	LedgerTripExpensePage = func(a *App, c *ui.Context, txID, tripID string) { a.TripExpenseEditor(c, txID, tripID) }
}

type trView struct {
	a *App
	// scrollTo is the row the arrow keys just chose, to bring into view.
	scrollTo string
	// The form open in the page, made again when what it edits changes.
	formKey string
	trip    *trTripForm
	plan    *trPlanForm
	expense *trExpenseForm
}

// openTrip shows a trip ("new" for the form making one, "" for none) and
// one of its items (nil for its overview).
func (a *App) trOpen(id string, item *TripItem) { a.TripID, a.TripItem = id, item }

// openTripItem shows one of the open trip's items, nil for its overview.
func (a *App) trOpenItem(item *TripItem) { a.TripItem = item }

// trData is what a trip's page shows.
type trData struct {
	Trip        *store.Trip
	Plans       []store.TripPlan
	Expenses    []store.TripExpense
	Settlements []store.TripSettlement
}

func (a *App) trData(id string) *trData {
	if id == "" || id == "new" {
		return nil
	}
	return Load(a, "trips/data:"+id, func() (*trData, error) {
		t, err := a.Store.GetTrip(id)
		if err != nil || t == nil {
			return nil, err
		}
		d := &trData{Trip: t}
		if d.Plans, err = a.Store.ListPlans(id); err != nil {
			return nil, err
		}
		if d.Expenses, err = a.Store.ListTripExpenses(id); err != nil {
			return nil, err
		}
		if d.Settlements, err = a.Store.ListSettlements(id); err != nil {
			return nil, err
		}
		return d, nil
	})
}

// tripMembers is everyone on a trip, me first.
func trMembers(t *store.Trip) []store.Member {
	ms := store.ParseMembers(&t.Members)
	return append([]store.Member{{ID: store.Me, Name: "我"}}, ms...)
}

func trMemberName(ms []store.Member, id string) string {
	for _, m := range ms {
		if m.ID == id {
			return m.Name
		}
	}
	return "已移除的成员"
}

func trTripName(t *store.Trip) string {
	if t.Name == "" {
		return "未命名事项"
	}
	return t.Name
}

// tripRange is "12/20 – 12/27 · 8 天", or what there is of it.
func trRange(start, end *string) string {
	if start == nil || *start == "" {
		return ""
	}
	s := *start
	mdl := func(d string) string { return fmt.Sprintf("%d/%d", trAtoi(d[5:7]), trAtoi(d[8:10])) }
	if end == nil || *end == "" || *end == s {
		return mdl(s)
	}
	days := int(store.ParseISODate(*end).Sub(store.ParseISODate(s)).Hours()/24+0.5) + 1
	return fmt.Sprintf("%s – %s · %d 天", mdl(s), mdl(*end), days)
}

// curAmount is an amount in its own currency, "" for CNY.
func trCurAmount(amount int64, cur string) string {
	if cur == "" {
		return store.Yuan(amount)
	}
	return store.FormatCur(amount, cur)
}

func trRateText(r float64) string { return strconv.FormatFloat(r, 'f', -1, 64) }

func trStrp(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func trDeref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ---------- List ----------

func (v *trView) ListTitle() string { return "事项预算" }

func (v *trView) ListActions(c *ui.Context) {
	if v.a.trBtn(c, "新事项", "plus", true).Tooltip("新事项").Clicked() {
		v.a.trOpen("new", &TripItem{Kind: "edit"})
	}
}

func (v *trView) List(c *ui.Context) {
	a, p := v.a, v.a.P()
	trips := Load(a, "trips/list", a.Store.ListTrips)
	// A trip deleted (here or by sync) gives way to the first one left.
	if a.TripID != "new" && !trHasTrip(trips, a.TripID) {
		first := ""
		if len(trips) > 0 {
			first = trips[0].ID
		}
		a.trOpen(first, nil)
	}
	var live, done []store.TripSummary
	for _, t := range trips {
		if t.Archived != 0 {
			done = append(done, t)
		} else {
			live = append(live, t)
		}
	}
	ids := make([]string, 0, len(trips))
	for _, t := range append(append([]store.TripSummary(nil), live...), done...) {
		ids = append(ids, t.ID)
	}
	if id, ok := trListKeys(a, c, ids, a.TripID); ok {
		a.trOpen(id, nil)
		v.scrollTo = id
	}
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, 4, 16, 4).Gap(1).AlignItems(ui.Stretch).Children(func() {
			for _, t := range live {
				v.row(c, t)
			}
			if len(done) > 0 {
				Txt(c, "已结束", FsSm, p.Text3).FontWeight(500).Padding(16, 8, 4, 8)
			}
			for _, t := range done {
				v.row(c, t)
			}
			if len(trips) == 0 {
				a.Empty(c, "没有事项", nil)
			}
		})
	})
	v.scrollTo = ""
}

func trHasTrip(ts []store.TripSummary, id string) bool {
	for _, t := range ts {
		if t.ID == id {
			return true
		}
	}
	return false
}

// listKeys is useListKeys: ↑ / ↓ move the selection through a list when
// nothing is being typed in and nothing is over the layout.
func trListKeys(a *App, c *ui.Context, ids []string, cur string) (string, bool) {
	if len(ids) == 0 || c.FocusTakesText() || !a.trNoOverlay() {
		return "", false
	}
	step := a.listStep(c)
	down, up := step > 0, step < 0
	if !down && !up {
		return "", false
	}
	i := -1
	for k, id := range ids {
		if id == cur {
			i = k
		}
	}
	if down {
		i = min(i+1, len(ids)-1)
	} else {
		i = max(i-1, 0)
	}
	return ids[i], true
}

func (v *trView) row(c *ui.Context, t store.TripSummary) {
	a, p := v.a, v.a.P()
	r := a.ListRow(c.Key(t.ID), t.ID == a.TripID, func() {
		ui.Column(c).FillWidth().AlignItems(ui.Stretch).Children(func() {
			title := t.Name
			if title == "" {
				title = "未命名事项"
			}
			Txt(c, title, Fs, p.Text).FontWeight(500).FixedLineHeight(18).SingleLine()
			ui.Row(c).Margin(2, 0, 0, 0).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if rg := trRange(t.StartDate, t.EndDate); rg != "" {
					Money(Txt(c, rg, FsSm, p.Text3)).FixedLineHeight(16).SingleLine().MinWidth(0).Shrink(1)
				}
				ui.Spacer(c)
				ui.Row(c).Shrink(0).Children(func() {
					spent := p.Text2
					if t.Budget > 0 && t.Spent > t.Budget {
						spent = p.Red
					}
					Money(Txt(c, store.Yuan(t.Spent), FsSm, spent)).FontWeight(500).FixedLineHeight(16).NoWrap()
					if t.Budget > 0 {
						Money(Txt(c, " / "+store.Yuan(t.Budget), FsSm, p.Text3)).FixedLineHeight(16).NoWrap()
					}
				})
			})
			if t.Budget > 0 {
				ui.Column(c).Margin(8, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
					a.trMeter(c, t.Spent, t.Planned, t.Budget, true)
				})
			}
		})
	})
	if v.scrollTo == t.ID {
		r.ScrollIntoView()
	}
	if r.Clicked() {
		a.trOpen(t.ID, nil)
	}
}

// ---------- Page ----------

func (v *trView) Page(c *ui.Context) {
	a := v.a
	if a.TripID == "new" {
		v.trTripForm(c, nil)
		return
	}
	d := a.trData(a.TripID)
	// With no trip open (only when there are none) the list already says so.
	if d == nil {
		return
	}
	switch it := a.TripItem; {
	case it != nil && it.Kind == "edit":
		v.trTripForm(c, d)
	case it != nil && it.Kind == "plan":
		v.trPlanForm(c, d, it.ID)
	case it != nil && it.Kind == "expense":
		v.trExpenseForm(c, d, it.ID, it.PlanID)
	default:
		v.overview(c, d)
	}
}

// TripExpenseEditor edits a trip bill opened from the monthly ledger, in
// place there (TxID a trip's record): closing goes back to the month.
func (a *App) TripExpenseEditor(c *ui.Context, txID, tripID string) {
	d := a.trData(tripID)
	if d == nil {
		return
	}
	st := Local(a, "trips/tx-editor", func() *trView { return &trView{a: a} })
	st.trExpenseFormWith(c, d, txID, "", func() { a.TxID = "" }, nil, func() {
		a.LedgerView, a.TxID = LedgerTrips, ""
		a.trOpen(tripID, nil)
	})
}

func (v *trView) overview(c *ui.Context, d *trData) {
	a, p := v.a, v.a.P()
	t := d.Trip
	members := trMembers(t)
	group := len(members) > 1
	rate := t.Rate
	billCny := func(e store.TripExpense) int64 { return store.ToCny(e.OrigAmount, trDeref(e.Cur), rate) }
	planCny := func(pl store.TripPlan) int64 { return store.ToCny(pl.Amount, pl.Cur, rate) }

	var spent, mine, planned int64
	for _, e := range d.Expenses {
		spent += billCny(e)
		mine += e.Amount
	}
	for _, pl := range d.Plans {
		planned += planCny(pl)
	}
	left := t.Budget - spent
	byPlan := map[string]int64{}
	for _, e := range d.Expenses {
		k := ""
		if e.PlanID != nil && trPlanOf(d.Plans, *e.PlanID) != nil {
			k = *e.PlanID
		}
		byPlan[k] += billCny(e)
	}
	unplanned := byPlan[""]

	ids := make([]string, len(members))
	for i, m := range members {
		ids[i] = m.ID
	}
	exps := make([]store.SplitExpense, len(d.Expenses))
	for i, e := range d.Expenses {
		payer := e.Payer
		if payer == "" {
			payer = store.Me
		}
		sp := e.Split
		exps[i] = store.SplitExpense{Amount: e.OrigAmount, Cur: e.Cur, Payer: payer, Split: store.ParseSplit(&sp, nil)}
	}
	sets := make([]store.Settlement, len(d.Settlements))
	for i, s := range d.Settlements {
		sets[i] = store.Settlement{FromID: s.FromID, ToID: s.ToID, Amount: s.Amount}
	}
	bal := store.Balances(ids, exps, sets, rate)
	transfers := store.SettleUp(bal)

	settle := func(c *ui.Context, s store.Settlement) {
		id, err := a.Store.AddSettlement(store.SettlementInput{TripID: t.ID, FromID: s.FromID, ToID: s.ToID, Amount: s.Amount, Date: today()})
		if err != nil {
			a.Toast("没能记下结清")
			return
		}
		c.ToastAction(fmt.Sprintf("已结清：%s → %s %s", trMemberName(members, s.FromID), trMemberName(members, s.ToID), store.Yuan(s.Amount)), "撤销", func() {
			_ = a.Store.DeleteSettlement(id)
		})
	}

	var count []string
	if rg := trRange(t.StartDate, t.EndDate); rg != "" {
		count = append(count, rg)
	}
	if t.Cur != "" {
		count = append(count, fmt.Sprintf("1 %s = ¥%s", store.CurrencyOf(t.Cur).Label, trRateText(rate)))
	}
	if group {
		count = append(count, fmt.Sprintf("%d 人", len(members)))
	}
	a.trHead(c, nil, trTripName(t), strings.Join(count, " · "), func() {
		if a.IconBtn(c, "pencil", "编辑事项", CtlSm).Clicked() {
			a.trOpenItem(&TripItem{Kind: "edit"})
		}
		if a.trBtn(c, "计划", "plus", false).Clicked() {
			a.trOpenItem(&TripItem{Kind: "plan"})
		}
		if a.trBtn(c, "记一笔", "plus", true).Clicked() {
			a.trOpenItem(&TripItem{Kind: "expense"})
		}
	})

	sc := ui.Scroll(c.Key("trip-" + t.ID)).Grow(1).MinHeight(0)
	width := sc.Bounds().W
	narrow := width > 0 && width < 560
	sc.Children(func() {
		a.trPage(c, width, func() {
			spentK := "已花"
			if group {
				spentK = "全组已花"
			}
			// 已花 large; the budget, what is left of it, the plans and my
			// share beside it, each only when there is one.
			note := fmt.Sprintf("%d 笔", len(d.Expenses))
			pct := func(v int64) int64 { return int64(float64(v)/float64(t.Budget)*100 + 0.5) }
			if t.Budget > 0 {
				note += fmt.Sprintf(" · 用了预算 %d%%", pct(spent))
			}
			cells := []trSumCell{{K: spentK, V: store.Yuan(spent), Small: note, Neg: t.Budget > 0 && spent > t.Budget}}
			if t.Budget != 0 {
				cells = append(cells, trSumCell{K: "预算", V: store.Yuan(t.Budget)}, trSumCell{K: "剩余", V: store.Yuan(left), Neg: left < 0})
			}
			if len(d.Plans) > 0 {
				pc := trSumCell{K: "计划", V: store.Yuan(planned), Neg: t.Budget != 0 && planned > t.Budget}
				if t.Budget > 0 {
					pc.Small = fmt.Sprintf("%d%%", pct(planned))
				}
				cells = append(cells, pc)
			}
			if group {
				cells = append(cells, trSumCell{K: "我的份额", V: store.Yuan(mine)})
			}
			a.trSum(c, width, cells)
			var byGroup []trGroupSum
			for _, e := range d.Expenses {
				byGroup = trAddGroup(byGroup, categories.GroupOf(e.Category).Key, billCny(e))
			}
			a.trSpendBar(c, byGroup, spent, planned, t.Budget)

			// 计划: with none, the header's button is the way to add one.
			planCols := []trCol{{Title: "项目"}, {Title: "计划", W: 150, Right: true}, {Title: "实际", W: 84, Right: true}, {Title: "差额", W: 84, Right: true}, {W: 52, Right: true}}
			if len(d.Plans) > 0 {
				a.trSec(c, "计划", fmt.Sprintf("%d 项", len(d.Plans)))
			}
			if len(d.Plans) > 0 {
				a.trCard(c, func() {
					a.trTabHead(c, planCols, narrow)
					for _, pl := range d.Plans {
						pl := pl
						pc := planCny(pl)
						act := byPlan[pl.ID]
						var logAct bool
						r := a.trTabRow(c.Key("plan-"+pl.ID), planCols, narrow, true,
							func() { a.trCatLine(c, pl.Category, trPlanTitle(pl)) },
							func() {
								orig := ""
								if pl.Cur != "" {
									orig = store.FormatCur(pl.Amount, pl.Cur)
								}
								a.trCellAmount(c, orig, store.Yuan(pc), p.Text)
							},
							func() {
								if act != 0 {
									a.trCellNum(c, store.Yuan(act), p.Text)
								} else {
									a.trCellNum(c, "–", p.Text3)
								}
							},
							func() {
								if act != 0 {
									col := p.Text3
									if act > pc {
										col = p.Red
									}
									a.trCellNum(c, store.Yuan(pc-act), col)
								}
							},
							func() {
								if a.trTinyBtn(c, "记实际").Clicked() {
									logAct = true
								}
							},
						)
						if logAct {
							a.trOpenItem(&TripItem{Kind: "expense", PlanID: pl.ID})
						} else if r.Clicked() {
							a.trOpenItem(&TripItem{Kind: "plan", ID: pl.ID})
						}
					}
					if unplanned > 0 {
						a.trTabRow(c.Key("unplanned"), planCols, narrow, false,
							func() {
								ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
									ui.Box(c).Size(24, 24).Shrink(0)
									a.trCellText(c, "计划外", true)
								})
							},
							func() { a.trCellNum(c, "–", p.Text3) },
							func() { a.trCellNum(c, store.Yuan(unplanned), p.Text) },
						)
					}
					if a.trAddRow(c, "添加计划", narrow).Clicked() {
						a.trOpenItem(&TripItem{Kind: "plan"})
					}
				})
			}

			// 支出
			a.trSec(c, "支出", "")
			expCols := []trCol{{Title: "日期", W: 44}, {Title: "内容"}, {Title: "金额", W: 150, Right: true}}
			if group {
				expCols = append(expCols, trCol{Title: "付款", W: 64}, trCol{Title: "我的份额", W: 84, Right: true})
			}
			a.trCard(c, func() {
				if len(d.Expenses) == 0 {
					a.trTabRow(c.Key("no-exp"), []trCol{{}}, narrow, false, func() { a.trCellText(c, "没有支出", true) })
					return
				}
				a.trTabHead(c, expCols, narrow)
				for _, e := range d.Expenses {
					e := e
					label := e.Note
					if label == "" {
						if pl := trPlanOf(d.Plans, trDeref(e.PlanID)); pl != nil {
							label = pl.Title
						}
					}
					if label == "" {
						label = trCatLabel(e.Category)
					}
					cells := []func(){
						func() { a.trCellNum(c, e.Date[5:], p.Text3) },
						func() { a.trCatLine(c, e.Category, label) },
						func() {
							orig := ""
							if trDeref(e.Cur) != "" {
								orig = store.FormatCur(e.OrigAmount, *e.Cur)
							}
							a.trCellAmount(c, orig, store.Yuan(billCny(e)), p.Text)
						},
					}
					if group {
						payer := e.Payer
						if payer == "" {
							payer = store.Me
						}
						cells = append(cells,
							func() { a.trCellText(c, trMemberName(members, payer), true) },
							func() {
								if e.Amount != 0 {
									a.trCellNum(c, store.Yuan(e.Amount), p.Text)
								} else {
									a.trCellNum(c, "不参与", p.Text3)
								}
							})
					}
					if a.trTabRow(c.Key("exp-"+e.ID), expCols, narrow, true, cells...).Clicked() {
						a.trOpenItem(&TripItem{Kind: "expense", ID: e.ID})
					}
				}
			})

			if !group {
				return
			}
			// AA 结算
			note = ""
			if len(transfers) == 0 && len(d.Expenses) > 0 {
				note = "已两清"
			}
			a.trSec(c, "AA 结算", note)
			balCols := []trCol{{Title: "成员"}, {Title: "已付", W: 96, Right: true}, {Title: "应摊", W: 96, Right: true}, {Title: "待收 / 待付", W: 110, Right: true}}
			a.trCard(c, func() {
				a.trTabHead(c, balCols, narrow)
				for _, b := range bal {
					b := b
					a.trTabRow(c.Key("bal-"+b.ID), balCols, narrow, false,
						func() { a.trCellText(c, trMemberName(members, b.ID), false) },
						func() { a.trCellNum(c, store.Yuan(b.Paid), p.Text) },
						func() { a.trCellNum(c, store.Yuan(b.Owed), p.Text) },
						func() {
							switch {
							case b.Net > 0:
								a.trCellNum(c, "收 "+store.Yuan(b.Net), p.Green)
							case b.Net < 0:
								a.trCellNum(c, "付 "+store.Yuan(-b.Net), p.Red)
							default:
								a.trCellNum(c, "两清", p.Text3)
							}
						})
				}
			})
			// Who pays whom, each a row to mark done.
			if len(transfers) > 0 {
				ui.Column(c).Margin(8, 0, 0, 0).Gap(8).AlignItems(ui.Stretch).Children(func() {
					for _, s := range transfers {
						s := s
						ui.Row(c.Key(s.FromID+">"+s.ToID)).Height(48).Padding(0, 8, 0, 16).Gap(8).AlignItems(ui.Center).
							Radius(RadiusLg).Background(p.Surface2).Children(func() {
							Txt(c, trMemberName(members, s.FromID), Fs, p.Text).NoWrap()
							ui.Icon(c, Icon("arrow-right")).Size(13, 13).TextColor(p.Text3)
							Txt(c, trMemberName(members, s.ToID), Fs, p.Text).NoWrap()
							Money(Txt(c, store.Yuan(s.Amount), FsMd, p.Text)).FontWeight(600).Margin(0, 0, 0, 8).NoWrap()
							ui.Spacer(c)
							if a.trBtn(c, "已结清", "check", false).Clicked() {
								settle(c, s)
							}
						})
					}
				})
			}
			if len(d.Settlements) > 0 {
				a.trSec(c, "结清记录", "不计入支出")
				setCols := []trCol{{W: 44}, {}, {W: 96, Right: true}, {W: 24, Right: true}}
				a.trCard(c, func() {
					for _, s := range d.Settlements {
						s := s
						a.trTabRow(c.Key("set-"+s.ID), setCols, narrow, false,
							func() { a.trCellNum(c, s.Date[5:], p.Text3) },
							func() {
								a.trCellText(c, trMemberName(members, s.FromID)+" → "+trMemberName(members, s.ToID), false)
							},
							func() { a.trCellNum(c, store.Yuan(s.Amount), p.Text) },
							func() {
								if a.IconBtn(c, "x", "删除这条结清", CtlSm).Clicked() {
									if a.Store.DeleteSettlement(s.ID) == nil {
										c.ToastAction("已删除结清记录", "撤销", func() { _ = a.Store.RestoreSettlement(s.ID) })
									}
								}
							})
					}
				})
			}
		})
	})
}

// trGroupSum is what a trip spent in one category group.
type trGroupSum struct {
	key string
	sum int64
}

// trAddGroup adds v to key's sum, keeping the largest first.
func trAddGroup(gs []trGroupSum, key string, v int64) []trGroupSum {
	i := 0
	for i < len(gs) && gs[i].key != key {
		i++
	}
	if i == len(gs) {
		gs = append(gs, trGroupSum{key: key})
	}
	gs[i].sum += v
	for ; i > 0 && gs[i].sum > gs[i-1].sum; i-- {
		gs[i], gs[i-1] = gs[i-1], gs[i]
	}
	return gs
}

// trSpendBar is where the money went, in one bar: a stretch in each
// group's color, against the budget when there is one (ticks where the
// plans end and, once spent past it, where the budget does), with the
// groups named under it.
func (a *App) trSpendBar(c *ui.Context, groups []trGroupSum, spent, planned, budget int64) {
	p := a.P()
	if spent <= 0 && budget <= 0 {
		return
	}
	scale := max(spent, budget, 1)
	colorOf := func(key string) ui.Color {
		if cat := categories.Get(key); isHex(cat.Color) {
			return ui.Hex(cat.Color)
		}
		return p.Text3
	}
	pct := func(v int64) float32 { return float32(min(100, float64(v)/float64(scale)*100)) }
	ui.Column(c).Margin(24, 0, 0, 0).Gap(12).AlignItems(ui.Stretch).Children(func() {
		ui.Box(c).FillWidth().Height(10).Children(func() {
			ui.Row(c).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(5).Clip().Gap(2).Background(p.Text.Alpha(0.07)).Children(func() {
				for _, g := range groups {
					if g.sum > 0 {
						ui.Box(c.Key(g.key)).Height(10).Grow(float32(g.sum)).Basis(0).MinWidth(2).Background(colorOf(g.key)).
							Tooltip(categories.Get(g.key).Label + " " + store.Yuan(g.sum))
					}
				}
				if rest := scale - spent; rest > 0 {
					ui.Box(c.Key("rest")).Height(10).Grow(float32(rest)).Basis(0)
				}
			})
			tick := func(v int64, tip string) {
				ui.Box(c.Key(tip)).Absolute().Top(-3).Bottom(-3).LeftPercent(pct(v)).Width(1.5).Margin(0, 0, 0, -1).
					Background(p.Text2).Tooltip(tip + " " + store.Yuan(v))
			}
			if budget > 0 && planned > 0 {
				tick(planned, "计划")
			}
			if budget > 0 && spent > budget {
				tick(budget, "预算")
			}
		})
		ui.Row(c).Wrap().Gap(16).Children(func() {
			for _, g := range groups {
				ui.Row(c.Key(g.key)).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(colorOf(g.key))
					Txt(c, categories.Get(g.key).Label, FsSm, p.Text2).NoWrap()
					Money(Txt(c, store.Yuan(g.sum), FsSm, p.Text3)).NoWrap()
				})
			}
		})
	})
}

func trPlanOf(plans []store.TripPlan, id string) *store.TripPlan {
	for i := range plans {
		if plans[i].ID == id {
			return &plans[i]
		}
	}
	return nil
}

func trPlanTitle(pl store.TripPlan) string {
	if pl.Title != "" {
		return pl.Title
	}
	return trCatLabel(pl.Category)
}

// trCatLine is a category's tile and a text, in a table's row.
func (a *App) trCatLine(c *ui.Context, cat, text string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		a.CatIcon(c, cat, "md", false)
		a.trCellText(c, text, false)
	})
}

// trTinyBtn is .btn.ghost.tiny-btn: 24pt, accent text, no border.
func (a *App) trTinyBtn(c *ui.Context, label string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Radius(Radius).Shrink(0)
	if b.Hovered() {
		b.Background(p.Hover)
	}
	b.Children(func() { Txt(c, label, FsSm, p.Accent).FontWeight(500).NoWrap() })
	return b
}

// trAddRow is the table's last row, "+ 添加…", accent under the pointer.
func (a *App) trAddRow(c *ui.Context, label string, narrow bool) ui.Element {
	p := a.P()
	var r ui.Element
	r = a.trTabRow(c.Key("add-row"), []trCol{{}}, narrow, true, func() {
		color := p.Text3
		if r.Hovered() {
			color = p.Accent
		}
		ui.Icon(c, Icon("plus")).Size(12, 12).TextColor(color)
		Txt(c, label, FsSm, color).Margin(0, 0, 0, -4)
	})
	r.Background(ui.Transparent)
	return r
}

// ---------- Forms ----------

// trCurSwitch is 日元 | 人民币, when the trip has a foreign currency.
func (a *App) trCurSwitch(c *ui.Context, t *store.Trip, value *string) {
	if t.Cur == "" {
		return
	}
	Seg(a, c, value, []SegOption[string]{
		{Value: t.Cur, Label: store.CurrencyOf(t.Cur).Label},
		{Value: "", Label: store.CurrencyOf("").Label},
	})
}

// curOptions are the currency menu's labels: none first, then each by
// "日元 JPY"; codes maps a label back.
func trCurOptions(none string) (labels []string, codes map[string]string) {
	labels = []string{none}
	codes = map[string]string{none: ""}
	for _, cu := range store.Currencies {
		l := cu.Label + " " + cu.Code
		labels = append(labels, l)
		codes[l] = cu.Code
	}
	return labels, codes
}

func trCurLabel(none, code string) string {
	if code == "" {
		return none
	}
	cu := store.CurrencyOf(code)
	return cu.Label + " " + cu.Code
}

type trTripForm struct {
	name, start, end, budget, cur, rate, newMember string
	members                                        []store.Member
	archived                                       bool
	curSel                                         string
}

func (v *trView) trTripForm(c *ui.Context, d *trData) {
	a, p := v.a, v.a.P()
	var trip *store.Trip
	key := "trip:new"
	if d != nil {
		trip = d.Trip
		key = "trip:" + trip.ID
	}
	f := v.trip
	if v.formKey != key || f == nil {
		f = &trTripForm{}
		if trip != nil {
			f.name, f.start, f.end, f.cur = trip.Name, trDeref(trip.StartDate), trDeref(trip.EndDate), trip.Cur
			if trip.Budget != 0 {
				f.budget = trAmountText(trip.Budget)
			}
			if trip.Cur != "" {
				f.rate = trRateText(trip.Rate)
			}
			f.members = store.ParseMembers(&trip.Members)
			f.archived = trip.Archived != 0
		}
		f.curSel = trCurLabel("不用外币", f.cur)
		v.formKey, v.trip = key, f
	}

	// Records in the trip currency would change meaning with another one.
	curLocked := false
	if d != nil {
		for _, e := range d.Expenses {
			curLocked = curLocked || trDeref(e.Cur) != ""
		}
		for _, pl := range d.Plans {
			curLocked = curLocked || pl.Cur != ""
		}
	}
	budgetCents, budgetOK := int64(0), true
	if strings.TrimSpace(f.budget) != "" {
		budgetCents, budgetOK = store.ParseMoney(f.budget)
	}
	rateNum, rerr := strconv.ParseFloat(strings.TrimSpace(f.rate), 64)
	rateOK := f.cur == "" || (strings.TrimSpace(f.rate) != "" && rerr == nil && rateNum > 0)
	valid := strings.TrimSpace(f.name) != "" && budgetOK && rateOK && (f.start == "" || f.end == "" || f.end >= f.start)

	used := func(id string) bool {
		if d == nil {
			return false
		}
		for _, e := range d.Expenses {
			sp := e.Split
			if e.Payer == id || trSplitHas(store.ParseSplit(&sp, nil), id) {
				return true
			}
		}
		for _, s := range d.Settlements {
			if s.FromID == id || s.ToID == id {
				return true
			}
		}
		return false
	}
	addMember := func(c *ui.Context) {
		n := strings.TrimSpace(f.newMember)
		if n == "" {
			return
		}
		for _, m := range f.members {
			if m.Name == n {
				c.Toast("已经有「" + n + "」了")
				return
			}
		}
		if n == "我" {
			c.Toast("已经有「" + n + "」了")
			return
		}
		f.members = append(f.members, store.Member{ID: store.NewID(), Name: n})
		f.newMember = ""
	}
	closeForm := func(id string) {
		if trip != nil {
			a.trOpenItem(nil)
		} else {
			a.trOpen(id, nil)
		}
	}
	save := func() {
		if !valid {
			return
		}
		rate := 1.0
		if f.cur != "" {
			rate = rateNum
		}
		in := store.TripInput{Name: strings.TrimSpace(f.name), StartDate: trStrp(f.start), EndDate: trStrp(f.end), Budget: budgetCents,
			Cur: f.cur, Rate: rate, Members: f.members, Archived: f.archived}
		if in.Members == nil {
			in.Members = []store.Member{}
		}
		id := ""
		if trip != nil {
			in.Note, id = trip.Note, trip.ID
		}
		nid, err := a.Store.SaveTrip(in, id)
		if err != nil {
			a.Toast("没能保存")
			return
		}
		closeForm(nid)
	}
	var onDelete func()
	if trip != nil {
		onDelete = func() {
			stamp, err := a.Store.DeleteTrip(trip.ID)
			if err != nil {
				return
			}
			id, name := trip.ID, trip.Name
			a.trOpen("", nil)
			c.ToastAction(fmt.Sprintf("已删除「%s」及其 %d 笔支出", name, len(d.Expenses)), "撤销", func() {
				if a.Store.RestoreTrip(id, stamp) == nil {
					a.trOpen(id, nil)
				}
			})
		}
	}
	title := "新事项"
	if trip != nil {
		title = "编辑事项"
	}
	a.trFormPage(c, title, 560, func() { closeForm(trDeref(trTripIDOf(trip))) }, onDelete, func() {
		ui.Column(c.Key(key)).AlignItems(ui.Stretch).Children(func() {
			a.trLabel(c, "名称", true)
			if a.trField(c, &f.name, "名称", "比如：东京 · 12 月").AutoFocus().Submitted() {
				save()
			}
			a.trForm2(c, func() {
				a.trLabel(c, "开始", false)
				a.trDate(c, &f.start, true, "未定")
			}, func() {
				a.trLabel(c, "结束", false)
				if a.trDate(c, &f.end, true, "未定") && f.start != "" && f.end != "" && f.end < f.start {
					f.end = f.start
				}
			})
			a.trLabel(c, "总预算（全组，人民币）", false)
			if Money(a.trField(c, &f.budget, "总预算", "可留空")).Submitted() {
				save()
			}
			a.trForm2(c, func() {
				a.trLabel(c, "外币", false)
				labels, codes := trCurOptions("不用外币")
				if ui.Select(c, &f.curSel, labels).Height(CtlLg).FillWidth().Disabled(curLocked).Label("外币").Changed() {
					f.cur = codes[f.curSel]
				}
				if curLocked {
					a.trHint(c, "已有"+store.CurrencyOf(f.cur).Label+"记录，不能更换币种", false)
				}
			}, func() {
				if f.cur == "" {
					return
				}
				cu := store.CurrencyOf(f.cur)
				a.trLabel(c, "汇率：1 "+cu.Label+" = ? 元", false)
				if Money(a.trField(c, &f.rate, "汇率", "0.048")).Submitted() {
					save()
				}
				if rateOK {
					hint := fmt.Sprintf("100 %s ≈ %s", cu.Label, store.Yuan(int64(10000*rateNum+0.5)))
					if cu.Whole {
						hint = fmt.Sprintf("10,000 %s ≈ %s", cu.Label, store.Yuan(int64(1000000*rateNum+0.5)))
					}
					if trip != nil {
						hint += "，改了会重算所有外币账目"
					}
					a.trHint(c, hint, false)
				}
			})
			a.trLabel(c, "同行的人（AA 用，可不填）", false)
			ui.Row(c).Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
				a.trChip(c.Key("me"), true, Ctl, func() { a.trChipText(c, "我", true, Fs) })
				for _, m := range f.members {
					m := m
					ui.Row(c.Key(m.ID)).Height(Ctl).Padding(0, 6, 0, 12).Gap(4).AlignItems(ui.Center).Radius(Radius).
						Border(1, p.BorderStrong).Background(p.BgMain).Children(func() {
						Txt(c, m.Name, Fs, p.Text2).NoWrap()
						x := ui.ButtonBase(c).Size(16, 16).Radius(RadiusSm).Label("移除").Tooltip("移除")
						xc := p.Text3
						if x.Hovered() {
							x.Background(p.Hover)
							xc = p.Red
						}
						x.Children(func() { ui.Icon(c, Icon("x")).Size(11, 11).TextColor(xc) })
						if x.Clicked() {
							if used(m.ID) {
								c.Toast(m.Name + "还有账目，不能移除")
							} else {
								f.members = trRemoveMember(f.members, m.ID)
							}
						}
					})
				}
				in := ui.TextInput(c, &f.newMember).Placeholder("添加成员 ↵").Width(120).Height(Ctl).Label("添加成员")
				if in.Submitted() || in.FocusLeft() {
					addMember(c)
				}
			})
			if trip != nil {
				ui.Row(c).Margin(16, 0, 0, 0).Children(func() {
					ui.Checkbox(c, &f.archived, "已结束")
				})
			}
			ui.Row(c).Margin(24, 0, 0, 0).Gap(8).Children(func() {
				label := "创建"
				if trip != nil {
					label = "保存"
				}
				b := a.PrimaryBtn(c, label, "").Disabled(!valid)
				if !valid {
					b.Opacity(0.5)
				}
				if b.Clicked() {
					save()
				}
			})
		})
	})
}

func trTripIDOf(t *store.Trip) *string {
	if t == nil {
		return nil
	}
	return &t.ID
}

func trRemoveMember(ms []store.Member, id string) []store.Member {
	var out []store.Member
	for _, m := range ms {
		if m.ID != id {
			out = append(out, m)
		}
	}
	return out
}

func trSplitHas(s store.Split, id string) bool {
	if s.Mode == store.SplitEqual {
		for _, x := range s.IDs {
			if x == id {
				return true
			}
		}
		return false
	}
	return store.ShareOf(s.Amounts, id) > 0
}

type trPlanForm struct {
	title, cur, amount, cat string
	refocus                 bool
}

func (v *trView) trPlanForm(c *ui.Context, d *trData, id string) {
	a := v.a
	t := d.Trip
	initial := trPlanOf(d.Plans, id)
	key := "plan:" + t.ID + ":" + id
	f := v.plan
	if v.formKey != key || f == nil {
		f = &trPlanForm{cat: "transport"}
		if initial != nil {
			f.title, f.cur, f.amount, f.cat = initial.Title, initial.Cur, trAmountText(initial.Amount), initial.Category
		}
		v.formKey, v.plan = key, f
	}
	cents, ok := trCents(f.amount)
	valid := ok && cents > 0
	var linked []store.TripExpense
	if initial != nil {
		for _, e := range d.Expenses {
			if trDeref(e.PlanID) == initial.ID {
				linked = append(linked, e)
			}
		}
	}
	closeForm := func() { a.trOpenItem(nil) }
	save := func(c *ui.Context, again bool) {
		if !valid {
			return
		}
		pid := ""
		if initial != nil {
			pid = initial.ID
		}
		if _, err := a.Store.SavePlan(store.PlanInput{TripID: t.ID, Title: strings.TrimSpace(f.title), Category: f.cat, Cur: f.cur, Amount: cents}, pid); err != nil {
			a.Toast("没能保存")
			return
		}
		if !again {
			closeForm()
			return
		}
		name := strings.TrimSpace(f.title)
		if name == "" {
			name = trCatLabel(f.cat)
		}
		c.Toast("已添加计划 " + name)
		f.title, f.amount, f.refocus = "", "", true
	}
	var onDelete func()
	if initial != nil {
		pl := *initial
		onDelete = func() {
			if a.Store.DeletePlan(pl.ID) != nil {
				return
			}
			closeForm()
			c.ToastAction("已删除计划「"+trPlanTitle(pl)+"」", "撤销", func() { _ = a.Store.RestorePlan(pl.ID) })
		}
	}
	title := "添加计划"
	if initial != nil {
		title = "编辑计划"
	}
	a.trFormPage(c, title, 560, closeForm, onDelete, func() {
		p := a.P()
		ui.Column(c.Key(key)).AlignItems(ui.Stretch).Children(func() {
			a.trLabel(c, "项目", true)
			in := a.trField(c, &f.title, "项目", "比如：往返机票").AutoFocus()
			if f.refocus {
				in.Focus()
				f.refocus = false
			}
			if in.Submitted() {
				save(c, initial == nil)
			}
			ui.Row(c).Margin(16, 0, 0, 0).AlignItems(ui.End).Justify(ui.SpaceBetween).Children(func() {
				Txt(c, "预计金额（全组）", FsSm, p.Text2).FontWeight(500)
				a.trCurSwitch(c, t, &f.cur)
			})
			if a.trAmountInput(c, f.cur, &f.amount, t.Rate, [2]float32{12, 8}).Submitted() {
				save(c, initial == nil)
			}
			a.trLabel(c, "分类", true)
			a.CatPicker(c, "expense", &f.cat)
			if len(linked) > 0 {
				a.trLabel(c, "已记的实际支出", false)
				ui.Column(c).Radius(Radius).Border(1, p.Border).AlignItems(ui.Stretch).Children(func() {
					for i, e := range linked {
						e := e
						b := ui.ButtonBase(c.Key(e.ID)).Height(32).Padding(0, 12).Gap(8).Justify(ui.Start)
						if i > 0 {
							b.BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
						}
						if b.Hovered() {
							b.Background(p.Hover)
						}
						b.Children(func() {
							Money(Txt(c, e.Date[5:], Fs, p.Text3))
							label := e.Note
							if label == "" {
								label = trCatLabel(e.Category)
							}
							Txt(c, label, Fs, p.Text).SingleLine().MinWidth(0)
							ui.Spacer(c)
							amt := store.Yuan(e.OrigAmount)
							if trDeref(e.Cur) != "" {
								amt = store.FormatCur(e.OrigAmount, *e.Cur)
							}
							Money(Txt(c, amt, Fs, p.Text)).NoWrap()
						})
						if b.Clicked() {
							a.trOpenItem(&TripItem{Kind: "expense", ID: e.ID})
						}
					}
				})
			}
			ui.Row(c).Margin(24, 0, 0, 0).Gap(8).Children(func() {
				b := a.PrimaryBtn(c, "保存", "").Disabled(!valid)
				if !valid {
					b.Opacity(0.5)
				}
				if b.Clicked() {
					save(c, false)
				}
				if initial == nil {
					b2 := a.Btn(c, "保存并继续", "").Disabled(!valid).Tooltip("↵")
					if !valid {
						b2.Opacity(0.5)
					}
					if b2.Clicked() {
						save(c, true)
					}
				} else if a.Btn(c, "记实际", "").Clicked() {
					a.trOpenItem(&TripItem{Kind: "expense", PlanID: initial.ID})
				}
			})
		})
	})
}

type trExpenseForm struct {
	cur, amount, note, cat, pid, date, payer string
	mode                                     store.SplitMode
	ids                                      []string
	custom                                   map[string]string
	planSel                                  string
	refocus                                  bool
}

func (v *trView) trExpenseForm(c *ui.Context, d *trData, id, planID string) {
	a := v.a
	v.trExpenseFormWith(c, d, id, planID, func() { a.trOpenItem(nil) },
		func(pid string) { a.trOpenItem(&TripItem{Kind: "plan", ID: pid}) }, nil)
}

func (v *trView) trExpenseFormWith(c *ui.Context, d *trData, id, planID string, onClose func(), onOpenPlan func(string), onOpenTrip func()) {
	a := v.a
	t := d.Trip
	var initial *store.TripExpense
	for i := range d.Expenses {
		if d.Expenses[i].ID == id && id != "" {
			initial = &d.Expenses[i]
		}
	}
	planKey := planID
	if initial != nil {
		planKey = trDeref(initial.PlanID)
	}
	plan := trPlanOf(d.Plans, planKey)
	members := trMembers(t)
	group := len(members) > 1

	key := "expense:" + t.ID + ":" + id + ":" + planID
	f := v.expense
	if v.formKey != key || f == nil {
		f = &trExpenseForm{cur: t.Cur, cat: "food", date: today(), payer: store.Me, mode: store.SplitEqual, custom: map[string]string{}}
		switch {
		case initial != nil:
			f.cur, f.amount, f.note, f.cat = trDeref(initial.Cur), trAmountText(initial.OrigAmount), initial.Note, initial.Category
			f.pid, f.date = trDeref(initial.PlanID), initial.Date
			if initial.Payer != "" {
				f.payer = initial.Payer
			}
		case plan != nil:
			f.cur, f.amount, f.note, f.cat = plan.Cur, trAmountText(plan.Amount), plan.Title, plan.Category
			f.pid = planID
		}
		if f.pid == "" {
			f.pid = planID
		}
		for _, m := range members {
			f.ids = append(f.ids, m.ID)
		}
		if initial != nil {
			sp := store.ParseSplit(&initial.Split, nil)
			f.mode = sp.Mode
			if sp.Mode == store.SplitEqual {
				f.ids = append([]string(nil), sp.IDs...)
			} else {
				for _, x := range sp.Amounts {
					f.custom[x.ID] = trAmountText(x.Amount)
				}
			}
		}
		v.formKey, v.expense = key, f
	}

	total, totalOK := trCents(f.amount)
	var split store.Split
	switch {
	case !group:
		split = store.EqualSplit(store.Me)
	case f.mode == store.SplitEqual:
		var ids []string
		for _, m := range members {
			if trHas(f.ids, m.ID) {
				ids = append(ids, m.ID)
			}
		}
		split = store.EqualSplit(ids...)
	default:
		split = store.Split{Mode: store.SplitAmount}
		for _, m := range members {
			if v, ok := trCents(f.custom[m.ID]); ok && v > 0 {
				split.Amounts = append(split.Amounts, store.MemberAmount{ID: m.ID, Amount: v})
			}
		}
	}
	badCustom := false
	var customSum int64
	if f.mode == store.SplitAmount {
		for _, m := range members {
			s := f.custom[m.ID]
			v, ok := trCents(s)
			if strings.TrimSpace(s) != "" && !ok {
				badCustom = true
			}
			customSum += v
		}
	}
	errMsg := ""
	switch {
	case !totalOK || total <= 0:
		errMsg = "金额要大于 0，最多两位小数"
	case badCustom:
		errMsg = "分摊金额格式不对"
	default:
		errMsg = store.SplitError(total, split)
	}
	var shares []store.MemberAmount
	if totalOK && total > 0 && errMsg == "" {
		shares = store.CnySharesOf(total, f.cur, t.Rate, split)
	}
	mine := store.ShareOf(shares, store.Me)
	cur := func(v int64) string { return trCurAmount(v, f.cur) }

	pickPlan := func(pid string) {
		f.pid = pid
		if pl := trPlanOf(d.Plans, pid); pl != nil && id == "" {
			f.cat = pl.Category
			if strings.TrimSpace(f.note) == "" {
				f.note = pl.Title
			}
		}
	}
	save := func(c *ui.Context, again bool) {
		if errMsg != "" {
			f.refocus = true
			return
		}
		_, err := a.Store.SaveTripExpense(store.TripExpenseInput{TripID: t.ID, PlanID: trStrp(f.pid), Category: f.cat, Note: strings.TrimSpace(f.note),
			Date: f.date, Cur: f.cur, OrigAmount: total, Payer: f.payer, Split: split}, id)
		if err != nil {
			a.Toast("没能保存")
			return
		}
		if a.LedgerView == LedgerMonth && monthOf(f.date) != a.LedgerMonth {
			a.SetLedgerMonth(monthOf(f.date))
		}
		if !again {
			onClose()
			return
		}
		name := strings.TrimSpace(f.note)
		if name == "" {
			name = trCatLabel(f.cat)
		}
		c.Toast("已记 " + name + " " + cur(total))
		f.amount, f.note, f.pid, f.planSel, f.refocus = "", "", "", "", true
	}
	var onDelete func()
	if id != "" {
		onDelete = func() {
			if a.Store.DeleteTransaction(id) != nil {
				return
			}
			onClose()
			c.ToastAction("已删除支出", "撤销", func() { _ = a.Store.RestoreTransaction(id) })
		}
	}
	title := "记一笔"
	switch {
	case id != "":
		title = "编辑支出"
	case plan != nil:
		title = "记实际 · " + trPlanTitle(*plan)
	}
	a.trFormPage(c, title, 600, onClose, onDelete, func() {
		p := a.P()
		ui.Column(c.Key(key)).AlignItems(ui.Stretch).Children(func() {
			// The trip, the plan, the currency.
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, Icon("plane")).Size(13, 13).TextColor(p.Text3)
				if onOpenTrip != nil {
					if a.trLink(c, t.Name, Fs).Clicked() {
						onOpenTrip()
					}
				} else {
					Txt(c, t.Name, Fs, p.Text3).NoWrap()
				}
				if plan != nil && onOpenPlan != nil {
					Txt(c, "·", Fs, p.Text3)
					if a.trLink(c, "计划 "+trCurAmount(plan.Amount, plan.Cur), Fs).Clicked() {
						onOpenPlan(plan.ID)
					}
				}
				ui.Spacer(c)
				a.trCurSwitch(c, t, &f.cur)
			})
			in := a.trAmountInput(c, f.cur, &f.amount, t.Rate, [2]float32{12, 8}).AutoFocus()
			if f.refocus {
				in.Focus()
				f.refocus = false
			}
			if in.Submitted() {
				save(c, false)
			}
			a.trForm2(c, func() {
				a.trLabel(c, "内容", false)
				if a.trField(c, &f.note, "内容", "比如：一兰拉面").Submitted() {
					save(c, false)
				}
			}, func() {
				a.trLabel(c, "日期", false)
				a.trDate(c, &f.date, false, "")
			})
			a.trLabel(c, "分类", false)
			a.CatPicker(c, "expense", &f.cat)
			if len(d.Plans) > 0 {
				a.trLabel(c, "对应计划", false)
				labels := []string{"计划外"}
				byLabel := map[string]string{"计划外": ""}
				sel := "计划外"
				for _, pl := range d.Plans {
					l := trPlanTitle(pl) + " · " + trCurAmount(pl.Amount, pl.Cur)
					for byLabel[l] != "" {
						l += " "
					}
					labels = append(labels, l)
					byLabel[l] = pl.ID
					if pl.ID == f.pid {
						sel = l
					}
				}
				f.planSel = sel
				if ui.Select(c, &f.planSel, labels).Height(CtlLg).FillWidth().Label("对应计划").Changed() {
					pickPlan(byLabel[f.planSel])
				}
			}
			if group {
				a.trAABox(c, f, members, total, totalOK, split, shares, customSum, cur)
			}
			// The buttons, and after them what it comes to.
			ui.Row(c).Margin(24, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
				b := a.PrimaryBtn(c, "保存", "").Disabled(errMsg != "")
				if errMsg != "" {
					b.Opacity(0.5)
				}
				if b.Clicked() {
					save(c, false)
				}
				if id == "" {
					b2 := a.Btn(c, "保存并继续", "").Disabled(errMsg != "")
					if errMsg != "" {
						b2.Opacity(0.5)
					}
					if b2.Clicked() {
						save(c, true)
					}
				}
				if !totalOK || total <= 0 {
					return
				}
				ui.Spacer(c)
				if errMsg != "" {
					Txt(c, errMsg, FsSm, p.Red).SingleLine().MinWidth(0)
					return
				}
				var s string
				switch {
				case !group:
					s = store.Yuan(mine)
				case mine != 0:
					s = "我的份额 " + store.Yuan(mine)
				default:
					s = "我不参与这笔"
				}
				if mine != 0 {
					s += fmt.Sprintf("，计入 %d 月支出", trAtoi(f.date[5:7]))
				} else {
					s += "，不计入我的月度支出"
				}
				if f.date != today() {
					s += " · " + store.FriendlyDate(f.date)
				}
				Money(Txt(c, s, FsSm, p.Text3)).SingleLine().MinWidth(0)
			})
		})
	})
}

func trHas(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// trAABox is .aa-box: who paid, how it splits, and among whom.
func (a *App) trAABox(c *ui.Context, f *trExpenseForm, members []store.Member, total int64, totalOK bool, split store.Split,
	shares []store.MemberAmount, customSum int64, cur func(int64) string) {
	p := a.P()
	line := func(label string, body func()) {
		ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
			Txt(c, label, FsSm, p.Text3).Width(56).Shrink(0)
			ui.Row(c).Grow(1).MinWidth(0).Wrap().Gap(6).AlignItems(ui.Center).Children(body)
		})
	}
	ui.Column(c).Margin(24, 0, 0, 0).Padding(16).Gap(12).Radius(RadiusLg).Background(p.Surface2).
		AlignItems(ui.Stretch).Children(func() {
		line("谁付的", func() {
			for _, m := range members {
				on := f.payer == m.ID
				if a.trChip(c.Key("payer-"+m.ID), on, Ctl, func() { a.trChipText(c, m.Name, on, Fs) }).Clicked() {
					f.payer = m.ID
				}
			}
		})
		line("怎么分", func() {
			mode := f.mode
			if Seg(a, c, &mode, []SegOption[store.SplitMode]{{Value: store.SplitEqual, Label: "均分"}, {Value: store.SplitAmount, Label: "按金额"}}) {
				// Start from the even split, so only the odd one out needs typing.
				if mode == store.SplitAmount && f.mode == store.SplitEqual && totalOK && total > 0 && len(f.custom) == 0 {
					ids := split.IDs
					for _, s := range store.CnySharesOf(total, "", 1, store.EqualSplit(ids...)) {
						f.custom[s.ID] = trAmountText(s.Amount)
					}
				}
				f.mode = mode
			}
		})
		if f.mode == store.SplitEqual {
			line("谁参与", func() {
				for _, m := range members {
					on := trHas(f.ids, m.ID)
					b := a.trChip(c.Key("in-"+m.ID), on, Ctl, func() {
						if on {
							ui.Icon(c, Icon("check")).Size(12, 12).TextColor(p.Accent)
						}
						a.trChipText(c, m.Name, on, Fs)
						if on {
							for _, s := range shares {
								if s.ID == m.ID {
									Money(Txt(c, store.FormatMoney(s.Amount, false), FsXs, p.Text3)).Margin(0, 0, 0, 4)
								}
							}
						}
					})
					if b.Clicked() {
						if on {
							var ids []string
							for _, x := range f.ids {
								if x != m.ID {
									ids = append(ids, x)
								}
							}
							f.ids = ids
						} else {
							f.ids = append(f.ids, m.ID)
						}
					}
				}
			})
			return
		}
		// 按金额: a field for each, under the line's controls (56 + 12).
		ui.Column(c).Padding(0, 0, 0, 68).Gap(8).AlignItems(ui.Stretch).Children(func() {
			ui.Row(c).Wrap().Gap(8).Children(func() {
				for _, m := range members {
					m := m
					ui.Column(c.Key("amt-" + m.ID)).Width(120).Gap(4).AlignItems(ui.Stretch).Children(func() {
						Txt(c, m.Name, FsSm, p.Text2).NoWrap()
						val := f.custom[m.ID]
						if ui.TextInput(c, &val).Placeholder("0").Height(Ctl).FontFeatures("tnum").Keyboard(ui.KeyboardDecimal).Label(m.Name).Changed() {
							f.custom[m.ID] = val
						}
					})
				}
			})
			if totalOK && total > 0 {
				s := fmt.Sprintf("已分 %s / %s", cur(customSum), cur(total))
				if customSum != total {
					word := "多了"
					if customSum < total {
						word = "还差"
					}
					diff := total - customSum
					if diff < 0 {
						diff = -diff
					}
					s += fmt.Sprintf("，%s %s", word, cur(diff))
				}
				Money(Txt(c, s, FsSm, map[bool]ui.Color{true: p.Text3, false: p.Red}[customSum == total]))
			}
		})
	})
}

// catLabel is a category's name.
func trCatLabel(key string) string { return categories.Get(key).Label }

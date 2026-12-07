package gui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// Subscriptions (订阅, src/features/ledger/Subscriptions.tsx): memberships,
// software and cloud plans charged on a schedule. Each charge is recorded on
// its day as an ordinary expense (the store's ChargeDue), so the monthly view
// counts it without anyone entering it.

func init() {
	registerLedgerView(LedgerSubs, func(a *App) SectionView { return &subsView{a: a, seen: map[string]bool{}} })
}

type subsView struct {
	a *App
	// seen are the ids the list showed last, so one deleted (here or by
	// sync) gives way to the overview, but one just added does not.
	seen     map[string]bool
	scrollTo string
	formKey  string
	form     *subForm
}

// subSoonDays: charges coming up this soon get the accent color.
const subSoonDays = 3

// subCny is one charge in CNY cents.
func subCny(s store.Subscription) int64 { return store.ToCny(s.Amount, s.Cur, s.Rate) }

// subPerCycle is "¥25/月", or "$20/月" in its own currency.
func subPerCycle(s store.Subscription) string {
	return trCurAmount(s.Amount, s.Cur) + "/" + store.CycleShort(s.Cycle())
}

func subName(s store.Subscription) string {
	if s.Name == "" {
		return "未命名订阅"
	}
	return s.Name
}

type subLive struct {
	store.SubscriptionSummary
	Next string
}

// subArrange is running ones by next charge, then stopped ones by when
// they stopped.
func subArrange(subs []store.SubscriptionSummary, t string) (live []subLive, stopped []store.SubscriptionSummary) {
	for _, s := range subs {
		if s.EndDate != nil {
			stopped = append(stopped, s)
			continue
		}
		live = append(live, subLive{s, store.UpcomingCharge(s.StartDate, s.Cycle(), t, trDeref(s.LastDate))})
	}
	sort.SliceStable(live, func(i, j int) bool {
		if live[i].Next != live[j].Next {
			return live[i].Next < live[j].Next
		}
		return live[i].Name < live[j].Name
	})
	sort.SliceStable(stopped, func(i, j int) bool { return *stopped[i].EndDate > *stopped[j].EndDate })
	return live, stopped
}

func (a *App) subList() []store.SubscriptionSummary {
	return Load(a, "subs/list", a.Store.ListSubscriptions)
}

// ---------- List ----------

func (v *subsView) ListTitle() string { return "订阅" }

func (v *subsView) ListActions(c *ui.Context) {
	if v.a.trBtn(c, "新订阅", "plus", true).Tooltip("新订阅").Clicked() {
		v.a.OpenSub("new", false)
	}
}

func (v *subsView) List(c *ui.Context) {
	a, p := v.a, v.a.P()
	subs := a.subList()
	t := today()
	live, stopped := subArrange(subs, t)

	ids := map[string]bool{}
	for _, s := range subs {
		ids[s.ID] = true
	}
	if a.SubID != "" && v.seen[a.SubID] && !ids[a.SubID] {
		a.OpenSub("", false)
	}
	v.seen = ids

	order := make([]string, 0, len(subs))
	for _, s := range live {
		order = append(order, s.ID)
	}
	for _, s := range stopped {
		order = append(order, s.ID)
	}
	if id, ok := trListKeys(a, c, order, a.SubID); ok {
		a.OpenSub(id, false)
		v.scrollTo = id
	}

	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).Padding(4, 4, 16, 4).Gap(1).AlignItems(ui.Stretch).Children(func() {
			// The totals live in the overview; this row brings it back.
			if len(subs) > 0 {
				r := a.ListRow(c.Key("overview"), a.SubID == "", func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Size(24, 24).Shrink(0).Center().Radius(6).Background(p.Surface2).Children(func() {
							ui.Icon(c, Icon("chart-column")).Size(14, 14).TextColor(p.Text2)
						})
						Txt(c, "概览", Fs, p.Text).FixedLineHeight(18).Grow(1)
					})
				})
				// .lg-overview sits 4pt in on each side, with 4pt inside.
				r.Margin(0, 0, 8, 0).Padding(8, 4)
				if r.Clicked() {
					a.OpenSub("", false)
				}
			}
			for _, s := range live {
				v.row(c, s.SubscriptionSummary, s.Next, t)
			}
			if len(stopped) > 0 {
				Txt(c, "已停用", FsSm, p.Text3).FontWeight(500).Padding(16, 8, 4, 8)
			}
			for _, s := range stopped {
				v.row(c, s, "", t)
			}
			if len(subs) == 0 {
				a.Empty(c, "没有订阅", nil)
			}
		})
	})
	v.scrollTo = ""
}

func (v *subsView) row(c *ui.Context, s store.SubscriptionSummary, next, t string) {
	a, p := v.a, v.a.P()
	r := a.ListRow(c.Key(s.ID), s.ID == a.SubID, func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			icon := a.SubIcon(c, s.Name, s.Category, "md")
			if next == "" {
				icon.Opacity(0.5)
			}
			ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
				title := p.Text
				if next == "" {
					title = p.Text3
				}
				Txt(c, subName(s.Subscription), Fs, title).FontWeight(500).FixedLineHeight(18).SingleLine()
				Money(Txt(c, subPerCycle(s.Subscription), FsSm, p.Text3)).FixedLineHeight(16).Margin(2, 0, 0, 0).SingleLine()
			})
			ui.Column(c).Shrink(0).Gap(2).AlignItems(ui.End).Children(func() {
				if next != "" {
					col := p.Text2
					if next <= store.AddDays(t, subSoonDays) {
						col = p.Accent
					}
					Money(Txt(c, store.DaysFrom(t, next), FsSm, col)).FixedLineHeight(18).NoWrap()
					Money(Txt(c, trMD(next), FsXs, p.Text3)).FixedLineHeight(16).NoWrap()
				} else {
					Txt(c, "已停用", FsSm, p.Text3).FixedLineHeight(18).NoWrap()
					Money(Txt(c, trMD(*s.EndDate), FsXs, p.Text3)).FixedLineHeight(16).NoWrap()
				}
			})
		})
	})
	if v.scrollTo == s.ID {
		r.ScrollIntoView()
	}
	if r.Clicked() {
		a.OpenSub(s.ID, false)
	}
}

// ---------- Page ----------

func (v *subsView) Page(c *ui.Context) {
	a := v.a
	switch {
	case a.SubID == "new":
		v.subForm(c, nil, 0)
	case a.SubID == "":
		v.overview(c)
	default:
		v.page(c, a.SubID)
	}
}

// overview is every subscription at once: what they cost, and what is
// coming up.
func (v *subsView) overview(c *ui.Context) {
	a, p := v.a, v.a.P()
	subs := a.subList()
	// With none at all, the list already says so.
	if len(subs) == 0 {
		return
	}
	t := today()
	month := monthOf(t)
	monthTx := Load(a, "subs/month:"+month, func() ([]store.Transaction, error) { return a.Store.ListTransactions(month, store.ScopeAll) })
	live, _ := subArrange(subs, t)

	var monthly, yearly int64
	for _, s := range live {
		monthly += store.MonthlyCost(subCny(s.Subscription), s.Cycle())
		yearly += store.YearlyCost(subCny(s.Subscription), s.Cycle())
	}
	var charged int
	var chargedSum int64
	for _, x := range monthTx {
		if x.SubID != nil && *x.SubID != "" {
			charged++
			chargedSum += x.Amount
		}
	}
	type due struct {
		s    subLive
		date string
	}
	horizon := store.AddDays(t, 60)
	var upcoming []due
	for _, s := range live {
		first := store.UpcomingCharge(s.StartDate, s.Cycle(), t, trDeref(s.LastDate))
		for _, d := range store.ChargesBetween(s.StartDate, s.Cycle(), first, horizon) {
			upcoming = append(upcoming, due{s, d})
		}
	}
	sort.SliceStable(upcoming, func(i, j int) bool {
		if upcoming[i].date != upcoming[j].date {
			return upcoming[i].date < upcoming[j].date
		}
		return subCny(upcoming[i].s.Subscription) > subCny(upcoming[j].s.Subscription)
	})
	var in30 int64
	for _, u := range upcoming {
		if u.date <= store.AddDays(t, 30) {
			in30 += subCny(u.s.Subscription)
		}
	}
	byCost := append([]subLive(nil), live...)
	mc := func(s subLive) int64 { return store.MonthlyCost(subCny(s.Subscription), s.Cycle()) }
	sort.SliceStable(byCost, func(i, j int) bool { return mc(byCost[i]) > mc(byCost[j]) })
	maxCost := int64(1)
	if len(byCost) > 0 {
		maxCost = mc(byCost[0])
	}

	count := fmt.Sprintf("%d 个在用", len(live))
	if len(subs) > len(live) {
		count += fmt.Sprintf(" · %d 个已停用", len(subs)-len(live))
	}
	a.trHead(c, nil, "订阅", count, nil)
	sc := ui.Scroll(c.Key("subs-overview")).Grow(1).MinHeight(0)
	width := sc.Bounds().W
	narrow := width > 0 && width < 560
	sc.Children(func() {
		a.trPage(c, width, func() {
			a.trSum(c, width, []trSumCell{
				{K: "折合每月", V: store.Yuan(monthly)},
				{K: "折合每年", V: store.Yuan(yearly)},
				{K: "本月已扣", V: store.Yuan(chargedSum), Small: fmt.Sprintf("%d 笔", charged)},
				{K: "未来 30 天", V: store.Yuan(in30)},
			})

			a.trSec(c, "即将扣款", "未来 60 天")
			upCols := []trCol{{Title: "日期", W: 76}, {Title: "订阅"}, {Title: "金额", W: 150, Right: true}, {Title: "距今", W: 64, Right: true}}
			a.trCard(c, func() {
				if len(upcoming) > 0 {
					a.trTabHead(c, upCols, narrow)
				}
				for _, u := range upcoming {
					u := u
					r := a.trTabRow(c.Key("up-"+u.s.ID+u.date), upCols, narrow, true,
						func() { a.trCellNum(c, u.date[5:]+" "+store.Weekday(u.date), p.Text3) },
						func() { a.subLine(c, u.s.Name, u.s.Category, u.s.Name) },
						func() {
							orig := ""
							if u.s.Cur != "" {
								orig = store.FormatCur(u.s.Amount, u.s.Cur)
							}
							a.trCellAmount(c, orig, store.Yuan(subCny(u.s.Subscription)), p.Text)
						},
						func() {
							col := p.Text3
							if u.date <= store.AddDays(t, subSoonDays) {
								col = p.Accent
							}
							a.trCellNum(c, store.DaysFrom(t, u.date), col)
						})
					if r.Clicked() {
						a.OpenSub(u.s.ID, false)
					}
				}
				if len(upcoming) == 0 {
					a.trTabRow(c.Key("no-up"), []trCol{{}}, narrow, false, func() { a.trCellText(c, "60 天内没有扣款", true) })
				}
			})

			a.trSec(c, "每月成本", "")
			shareW := float32(64)
			if narrow {
				shareW = 32
			}
			costCols := []trCol{{Title: "订阅"}, {Title: "周期金额", W: 100, Right: true}, {Title: "折合每月", W: 84, Right: true},
				{Title: "占比", W: shareW + 50}, {Title: "累计已付", W: 90, Right: true}}
			var paid int64
			a.trCard(c, func() {
				a.trTabHead(c, costCols, narrow)
				for _, s := range byCost {
					s := s
					m := mc(s)
					paid += s.Paid
					r := a.trTabRow(c.Key("cost-"+s.ID), costCols, narrow, true,
						func() { a.subLine(c, s.Name, s.Category, s.Name) },
						func() { a.trCellNum(c, subPerCycle(s.Subscription), p.Text3) },
						func() { a.trCellNum(c, store.Yuan(m), p.Text) },
						func() {
							ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
								w := max(2, float32(m)/float32(maxCost)*shareW)
								ui.Box(c).Size(w, 6).Radius(1).Background(p.Accent).Opacity(0.8)
								pct := float64(m) / float64(trMax(monthly, 1)) * 100
								Money(Txt(c, strconv.FormatFloat(pct, 'f', 1, 64)+"%", FsSm, p.Text3)).NoWrap()
							})
						},
						func() { a.trCellNum(c, store.Yuan(s.Paid), p.Text3) })
					if r.Clicked() {
						a.OpenSub(s.ID, false)
					}
				}
				if len(byCost) > 0 {
					// The total, set apart by its weight.
					a.trTabRow(c.Key("cost-total"), costCols, narrow, false,
						func() { Txt(c, "合计", Fs, p.Text).FontWeight(500) },
						nil, nil, nil,
						func() { Money(Txt(c, store.Yuan(paid), Fs, p.Text)).FontWeight(500) })
				}
			})
		})
	})
}

// subLine is a subscription's tile and a text, in a table's row.
func (a *App) subLine(c *ui.Context, name, category, text string) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		a.SubIcon(c, name, category, "md")
		a.trCellText(c, text, false)
	})
}

type subData struct {
	Sub     *store.Subscription
	Charges []store.SubscriptionCharge
}

func (v *subsView) page(c *ui.Context, id string) {
	a, p := v.a, v.a.P()
	d := Load(a, "subs/data:"+id, func() (*subData, error) {
		s, err := a.Store.GetSubscription(id)
		if err != nil || s == nil {
			return nil, err
		}
		ch, err := a.Store.SubscriptionCharges(id)
		return &subData{s, ch}, err
	})
	if d == nil {
		a.Empty(c, "这个订阅已删除", nil)
		return
	}
	sub, charges := d.Sub, d.Charges
	if a.SubEditing {
		v.subForm(c, sub, len(charges))
		return
	}
	t := today()
	next := ""
	if sub.EndDate == nil {
		last := ""
		if len(charges) > 0 {
			last = charges[0].Date
		}
		next = store.UpcomingCharge(sub.StartDate, sub.Cycle(), t, last)
	}
	var paid int64
	for _, ch := range charges {
		paid += ch.Amount
	}
	firstRecorded := ""
	if len(charges) > 0 {
		firstRecorded = charges[len(charges)-1].Date
	}
	toggle := func(c *ui.Context) {
		stop := sub.EndDate == nil
		if a.Store.SetSubscriptionStopped(id, stop) != nil {
			return
		}
		if stop {
			c.Toast("已停用「" + sub.Name + "」，之后不再自动记账")
		} else {
			c.Toast("已恢复「" + sub.Name + "」，从下次扣款开始记账")
		}
	}
	openCharge := func(ch store.SubscriptionCharge) {
		a.LedgerView, a.TripItem = LedgerMonth, nil
		a.SetLedgerMonth(monthOf(ch.Date))
		a.TxID = ch.ID
	}

	count := store.CycleLabel(sub.Cycle()) + " · " + categories.FullLabel(sub.Category)
	if sub.Cur != "" {
		count += fmt.Sprintf(" · 1 %s = ¥%s", store.CurrencyOf(sub.Cur).Label, trRateText(sub.Rate))
	}
	if sub.EndDate != nil {
		count += " · 已停用"
	}
	a.trHead(c, func() { a.SubIcon(c, sub.Name, sub.Category, "sm") }, subName(*sub), count, func() {
		if a.IconBtn(c, "pencil", "编辑订阅", CtlSm).Clicked() {
			a.OpenSub(id, true)
		}
		label, icon := "停用", "pause"
		if sub.EndDate != nil {
			label, icon = "恢复", "play"
		}
		if a.trBtn(c, label, icon, false).Clicked() {
			toggle(c)
		}
	})
	sc := ui.Scroll(c.Key("sub-" + id)).Grow(1).MinHeight(0)
	width := sc.Bounds().W
	narrow := width > 0 && width < 560
	sc.Children(func() {
		a.trPage(c, width, func() {
			each := trSumCell{K: "每次扣款", V: subPerCycle(*sub)}
			if sub.Cur != "" {
				each.Small = "≈ " + store.Yuan(subCny(*sub))
			}
			nextCell := trSumCell{K: "下次扣款"}
			if next != "" {
				nextCell.V, nextCell.Small = trMD(next), store.DaysFrom(t, next)
			} else {
				nextCell.K, nextCell.V, nextCell.Small = "停用于", trMD(*sub.EndDate), store.FriendlyDate(*sub.EndDate)
			}
			since := ""
			switch {
			case sub.StartDate > t:
				since = "未开始"
			case sub.StartDate == t:
				since = "今天开始"
			default:
				end := t
				if sub.EndDate != nil {
					end = *sub.EndDate
				}
				since = store.Since(sub.StartDate, end)
			}
			a.trSum(c, width, []trSumCell{
				each,
				{K: "折合每月", V: store.Yuan(store.MonthlyCost(subCny(*sub), sub.Cycle()))},
				nextCell,
				{K: "已订阅", V: since, Small: "自 " + sub.StartDate},
				{K: "累计已付", V: store.Yuan(paid), Small: fmt.Sprintf("%d 笔", len(charges))},
			})
			if sub.Note != "" {
				Txt(c, sub.Note, Fs, p.Text2).LineHeight(1.6).Padding(16, 4, 0, 4)
			}

			note := ""
			if sub.TrackFrom > sub.StartDate && (firstRecorded == "" || firstRecorded >= sub.TrackFrom) {
				note = trMD(sub.TrackFrom) + "之前未记录"
			}
			a.trSec(c, "扣款记录", note)
			cols := []trCol{{Title: "日期", W: 116}, {Title: "备注"}, {Title: "金额", W: 150, Right: true}}
			a.trCard(c, func() {
				if len(charges) > 0 {
					a.trTabHead(c, cols, narrow)
				}
				for _, ch := range charges {
					ch := ch
					r := a.trTabRow(c.Key("ch-"+ch.ID), cols, narrow, true,
						func() { a.trCellNum(c, ch.Date+" "+store.Weekday(ch.Date), p.Text3) },
						func() {
							text := ch.Note
							if text == "" {
								text = sub.Name
							}
							a.subLine(c, sub.Name, ch.Category, text)
						},
						func() {
							orig := ""
							if trDeref(ch.Cur) != "" && ch.OrigAmount != nil {
								orig = store.FormatCur(*ch.OrigAmount, *ch.Cur)
							}
							a.trCellAmount(c, orig, store.Yuan(ch.Amount), p.Text)
						})
					r.Tooltip("在月度中编辑")
					if r.Clicked() {
						openCharge(ch)
					}
				}
				if len(charges) == 0 {
					a.trTabRow(c.Key("no-ch"), []trCol{{}}, narrow, false, func() { a.trCellText(c, "没有扣款", true) })
				}
			})
		})
	})
}

// ---------- Form ----------

type subForm struct {
	name, amount, cur, rate, cat, start, end, note string
	cycle                                          store.Cycle
	backfill, allBrands                            bool
	curSel                                         string
}

func (v *subsView) subForm(c *ui.Context, sub *store.Subscription, charges int) {
	a, p := v.a, v.a.P()
	t := today()
	key := "sub:new"
	if sub != nil {
		key = "sub:" + sub.ID
	}
	f := v.form
	if v.formKey != key || f == nil {
		f = &subForm{cat: "software", start: t, cycle: store.Cycle{Unit: store.UnitMonth, Every: 1}}
		if sub != nil {
			f.name, f.amount, f.cur, f.cat, f.start, f.end, f.note = sub.Name, trAmountText(sub.Amount), sub.Cur, sub.Category, sub.StartDate, trDeref(sub.EndDate), sub.Note
			if sub.Cur != "" {
				f.rate = trRateText(sub.Rate)
			}
			f.cycle = sub.Cycle()
		}
		f.curSel = trCurLabel("人民币 CNY", f.cur)
		v.formKey, v.form = key, f
	}

	// The rate last used for each currency by another subscription, to start from.
	others := a.subList()
	pickCur := func(code string) {
		if code != "" && code != f.cur {
			f.rate = ""
			for _, x := range others {
				if x.Cur == code && (sub == nil || x.ID != sub.ID) {
					f.rate = trRateText(x.Rate)
					break
				}
			}
		}
		f.cur = code
		f.curSel = trCurLabel("人民币 CNY", code)
	}

	cents, centsOK := trCents(f.amount)
	rateNum, rerr := strconv.ParseFloat(strings.TrimSpace(f.rate), 64)
	rateOK := f.cur == "" || (strings.TrimSpace(f.rate) != "" && rerr == nil && rateNum > 0)
	charge, chargeOK := int64(0), false
	if centsOK && cents > 0 && rateOK {
		r := 1.0
		if f.cur != "" {
			r = rateNum
		}
		charge, chargeOK = store.ToCny(cents, f.cur, r), true
	}
	valid := strings.TrimSpace(f.name) != "" && chargeOK && f.start != "" && (sub == nil || sub.EndDate == nil || f.end != "")
	// Charges before today that a new one could record right away.
	var past []string
	if sub == nil && f.start != "" && f.start < t {
		past = store.ChargesBetween(f.start, f.cycle, f.start, store.AddDays(t, -1))
	}
	next := ""
	if f.start != "" {
		next = store.NextCharge(f.start, f.cycle, t)
	}
	rescheduled := sub != nil && (sub.Unit != f.cycle.Unit || sub.Every != f.cycle.Every || sub.StartDate != f.start)

	closeForm := func(id string) { a.OpenSub(id, false) }
	save := func(c *ui.Context) {
		if !valid {
			return
		}
		r := 1.0
		if f.cur != "" {
			r = rateNum
		}
		in := store.SubscriptionInput{Name: strings.TrimSpace(f.name), Amount: cents, Cur: f.cur, Rate: r, Category: f.cat,
			Unit: f.cycle.Unit, Every: f.cycle.Every, StartDate: f.start, Note: strings.TrimSpace(f.note)}
		id := ""
		if sub != nil {
			id = sub.ID
			if sub.EndDate != nil {
				end := f.end
				in.EndDate = &end
			}
		} else if f.backfill {
			in.TrackFrom = f.start
		} else {
			in.TrackFrom = t
		}
		nid, err := a.Store.SaveSubscription(in, id)
		if err != nil {
			a.Toast("没能保存")
			return
		}
		if sub == nil && f.backfill && len(past) > 0 {
			c.Toast(fmt.Sprintf("已补记 %d 笔扣款，共 %s", len(past), store.Yuan(int64(len(past))*charge)))
		}
		closeForm(nid)
	}
	var onDelete func()
	if sub != nil {
		onDelete = func() {
			stamp, err := a.Store.DeleteSubscription(sub.ID)
			if err != nil {
				return
			}
			id, name := sub.ID, sub.Name
			a.OpenSub("", false)
			msg := "已删除「" + name + "」"
			if charges > 0 {
				msg += fmt.Sprintf("及其 %d 笔扣款", charges)
			}
			c.ToastAction(msg, "撤销", func() {
				if a.Store.RestoreSubscription(id, stamp) == nil {
					a.OpenSub(id, false)
				}
			})
		}
	}
	title := "新订阅"
	if sub != nil {
		title = "编辑订阅"
	}
	a.trFormPage(c, title, 560, func() {
		if sub != nil {
			closeForm(sub.ID)
		} else {
			closeForm("")
		}
	}, onDelete, func() {
		ui.Column(c.Key(key)).AlignItems(ui.Stretch).Children(func() {
			a.trLabel(c, "名称", true)
			if a.trField(c, &f.name, "名称", "比如：iCloud+ 200GB").AutoFocus().Submitted() {
				save(c)
			}
			if sub == nil {
				a.subBrandPicks(c, f, func(b Brand) {
					f.name, f.cat = b.Name, b.Category
					pickCur(b.Cur)
				})
			}

			a.trLabel(c, "每次扣款", false)
			rate := 1.0
			if f.cur != "" && rateOK {
				rate = rateNum
			}
			if a.trAmountInput(c, f.cur, &f.amount, rate, [2]float32{14, 24}).Submitted() {
				save(c)
			}

			a.trForm2(c, func() {
				a.trLabel(c, "币种", false)
				labels, codes := trCurOptions("人民币 CNY")
				if ui.Select(c, &f.curSel, labels).Height(CtlLg).FillWidth().Label("币种").Changed() {
					pickCur(codes[f.curSel])
				}
			}, func() {
				if f.cur == "" {
					return
				}
				a.trLabel(c, "汇率：1 "+store.CurrencyOf(f.cur).Label+" = ? 元", false)
				ph := ""
				if f.cur == "USD" {
					ph = "7.2"
				}
				if Money(a.trField(c, &f.rate, "汇率", ph)).Submitted() {
					save(c)
				}
				if sub != nil {
					a.trHint(c, "改了只影响以后的扣款", false)
				}
			})

			a.trLabel(c, "周期", false)
			opts := make([]SegOption[store.Cycle], 0, len(store.Cycles)+1)
			known := false
			for _, cy := range store.Cycles {
				cyc := store.Cycle{Unit: cy.Unit, Every: cy.Every}
				known = known || cyc == f.cycle
				opts = append(opts, SegOption[store.Cycle]{Value: cyc, Label: cy.Label})
			}
			if !known {
				opts = append(opts, SegOption[store.Cycle]{Value: f.cycle, Label: store.CycleLabel(f.cycle)})
			}
			ui.Row(c).Children(func() { Seg(a, c, &f.cycle, opts) })
			if chargeOK {
				a.trHint(c, fmt.Sprintf("折合每月 %s · 每年 %s", store.Yuan(store.MonthlyCost(charge, f.cycle)), store.Yuan(store.YearlyCost(charge, f.cycle))), false)
			}

			a.trForm2(c, func() {
				a.trLabel(c, "首次扣款日", false)
				if f.start == "" {
					f.start = t
				}
				a.trDate(c, &f.start, false, "")
				if next != "" && (sub == nil || sub.EndDate == nil) {
					a.trHint(c, fmt.Sprintf("下次扣款 %s（%s）", trMD(next), store.DaysFrom(t, next)), false)
				}
			}, func() {
				if sub != nil && sub.EndDate != nil {
					a.trLabel(c, "停用于", false)
					if a.trDate(c, &f.end, true, "选择日期") && f.end != "" && f.end < f.start {
						f.end = f.start
					}
					a.trHint(c, "这天及之后不再记账", false)
					return
				}
				a.trLabel(c, "备注", false)
				a.trField(c, &f.note, "备注", "比如：家庭共享")
			})
			if sub != nil && sub.EndDate != nil {
				a.trLabel(c, "备注", false)
				a.trField(c, &f.note, "备注", "")
			}

			a.trLabel(c, "分类", false)
			a.CatPicker(c, "expense", &f.cat)

			if len(past) > 0 && chargeOK {
				when := trMD(past[0])
				if len(past) > 1 {
					when += " 起"
				}
				ui.Row(c).Margin(16, 0, 0, 0).Children(func() {
					ui.Checkbox(c, &f.backfill, fmt.Sprintf("补记之前的 %d 笔扣款（共 %s，%s）", len(past), store.Yuan(int64(len(past))*charge), when))
				})
			}
			if len(past) > 0 && !f.backfill && next != "" {
				a.trHint(c, "不补记的话，从"+trMD(next)+"那次开始记", false)
			}
			if rescheduled && charges > 0 {
				a.trHint(c, fmt.Sprintf("已记的 %d 笔不变，从今天起按新日程记账", charges), false)
			}

			ui.Row(c).Margin(24, 0, 0, 0).Gap(8).Children(func() {
				label := "添加"
				if sub != nil {
					label = "保存"
				}
				b := a.PrimaryBtn(c, label, "").Disabled(!valid)
				if !valid {
					b.Opacity(0.5)
				}
				if b.Clicked() {
					save(c)
				}
			})
			_ = p
		})
	})
}

// subBrandPicks are the quick picks under the name field: the common apps,
// and 更多 for all of them by 国内 / 国外; once something is typed, the apps
// it could be.
func (a *App) subBrandPicks(c *ui.Context, f *subForm, pick func(Brand)) {
	p := a.P()
	chip := func(b Brand) {
		bb := b
		btn := a.trChip(c.Key("brand-"+b.Name), false, Ctl, func() {
			a.BrandTile(c, &bb, "xs")
			Txt(c, b.Name, FsSm, p.Text2).NoWrap().Margin(0, 0, 0, 2)
		}).Padding(0, 12, 0, 4).Gap(6)
		if btn.Clicked() {
			pick(bb)
		}
	}
	chips := func(bs []Brand, more func()) {
		ui.Row(c).Wrap().Gap(6).Margin(8, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			for _, b := range bs {
				chip(b)
			}
			if more != nil {
				more()
			}
		})
	}
	if strings.TrimSpace(f.name) != "" {
		if hits := SuggestBrands(f.name, 8); len(hits) > 0 {
			chips(hits, nil)
		}
		return
	}
	if !f.allBrands {
		chips(BrandPicks, func() {
			b := a.trChip(c.Key("more"), false, Ctl, func() {
				Txt(c, fmt.Sprintf("更多 %d 个…", len(Brands)-len(BrandPicks)), FsSm, p.Text3).NoWrap()
			}).Padding(0, 12, 0, 8)
			if b.Clicked() {
				f.allBrands = true
			}
		})
		return
	}
	ui.Column(c).Margin(8, 0, 0, 0).Padding(8).Radius(Radius).Background(p.Hover).AlignItems(ui.Stretch).Children(func() {
		for i, r := range []struct{ key, label string }{{"cn", "国内"}, {"intl", "国外"}} {
			ui.Column(c.Key(r.key)).Margin(float32(i*12), 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
				Txt(c, r.label, FsSm, p.Text3).FontWeight(500)
				var bs []Brand
				for _, b := range Brands {
					if b.Region == r.key {
						bs = append(bs, b)
					}
				}
				ui.Row(c).Wrap().Gap(6).Margin(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					for _, b := range bs {
						chip(b)
					}
				})
			})
		}
		ui.Row(c).Margin(8, 0, 0, 0).Children(func() {
			if a.trLink(c, "收起", FsSm).Clicked() {
				f.allBrands = false
			}
		})
	})
}

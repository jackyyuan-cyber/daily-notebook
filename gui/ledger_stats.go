package gui

import (
	"fmt"
	"math"
	"sort"
	"strconv"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/chart"
)

// The month's stats (Ledger.tsx LedgerStats, ledger-stats.css): the summary
// strip, one chart of the month's spending, the categories table that
// narrows the list, and the last six months.
//
// The chart lays everything over one picture (design/j-ios-ledger-hero.html,
// "K2"): the running total from 0 at the start of the month, split by fine
// lines into what it went to, each layer named inside itself and fading from
// its line down to the floor, with a short bar a day along the floor.

type ledgerStats struct {
	page ui.Handle
	// day is the day under the pointer (0-based), -1 for none.
	day int
}

// statsCatRow is a category's spending: in the month, and in each of the six.
type statsCatRow struct {
	key   string
	total int64
	count int64
	hist  [6]int64
}

func (m *monthView) statsPage(c *ui.Context) {
	a := m.a
	p := a.P()
	st := &m.stats
	month := a.LedgerMonth
	from := store.AddMonths(month, -5)
	scope := a.ledgerTxScope()
	sk := fmt.Sprintf("%s:%v:%s", month, scope.Daily, scope.Trip)
	txs := m.transactions()
	trend := Load(a, "ledger-trend:"+sk, func() ([]store.MonthTotal, error) { return a.Store.MonthlyTotals(from, month, scope) })
	catHist := Load(a, "ledger-cats:"+sk, func() ([]store.CategoryMonth, error) { return a.Store.CategoryMonthly(from, month, scope) })
	income, expense := dayTotals(txs)
	t := today()
	cur := isCurrentMonth(month)

	any := len(txs) > 0
	for _, r := range trend {
		any = any || r.Income != 0 || r.Expense != 0
	}
	if !any {
		// The list says there is nothing; here, only the way to add something.
		a.ledgerPageHeader(c, func() { a.ledgerPageTitle(c, "概览") })
		a.Empty(c, "", func() {
			if a.PrimaryBtn(c, "记一笔", "plus").Tooltip("⌘⇧L").Clicked() {
				a.QuickTxOpen = true
			}
		})
		return
	}

	a.ledgerPageHeader(c, func() {
		a.ledgerPageTitle(c, "概览")
		switch {
		case scope.Daily:
			Txt(c, "· 不含事项", Fs, p.Text3).NoWrap()
		case scope.Trip != "":
			Txt(c, "· 仅事项", Fs, p.Text3).NoWrap()
		}
	})

	days := store.DaysInMonth(month)
	daily := make([]int64, days)
	for _, x := range txs {
		if x.Type == "expense" {
			if d, err := strconv.Atoi(x.Date[8:]); err == nil && d >= 1 && d <= days {
				daily[d-1] += x.Amount
			}
		}
	}
	elapsed := days
	if cur {
		elapsed, _ = strconv.Atoi(t[8:])
	}
	monthKeys := make([]string, 6)
	months := make([]store.MonthTotal, 6)
	for i := range monthKeys {
		monthKeys[i] = store.AddMonths(month, i-5)
		months[i] = store.MonthTotal{Month: monthKeys[i]}
		for _, r := range trend {
			if r.Month == monthKeys[i] {
				months[i] = r
			}
		}
	}

	// The page folds by its own width, not the window's.
	w := st.page.Bounds(c).W
	if w <= 0 {
		w = 900
	}
	pad := float32(40)
	if w < 720 {
		pad = 24
	}
	ui.Scroll(c.Key("ledger-stats")).Grow(1).Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Padding(24, pad, 32, pad).Bind(&st.page).Children(func() {
			m.hero(c, w, income, expense, elapsed, months[4])
			m.spendChart(c, txs, daily, elapsed, w-2*pad)
			cats, subsOf := statsCategories(catHist, monthKeys, month)
			side := w >= 700
			var cols ui.Element
			if side {
				cols = ui.Row(c.Key("cols-side")).Gap(48)
			} else {
				cols = ui.Column(c.Key("cols-stacked")).Gap(32)
			}
			cols.Margin(32, 0, 0, 0).AlignItems(ui.Start).Children(func() {
				left := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch)
				right := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch)
				if side {
					left.Grow(1).Basis(0)
					right.Width(240).Shrink(0)
				} else {
					left.FillWidth()
					right.FillWidth()
				}
				left.Children(func() { m.catList(c, cats, subsOf, expense) })
				right.Children(func() { m.monthBars(c, months) })
			})
		})
	})
}

// hero is the month's spending in large figures, how it compares with the
// month before at the same point, and income, what is left and the daily
// average to the right.
func (m *monthView) hero(c *ui.Context, w float32, income, expense int64, elapsed int, prev store.MonthTotal) {
	a := m.a
	p := a.P()
	month := a.LedgerMonth
	mo, _ := strconv.Atoi(month[5:])
	pmo, _ := strconv.Atoi(prev.Month[5:])
	// The month before, through the same day when this one is still going.
	before := prev.Expense
	if isCurrentMonth(month) {
		pk := fmt.Sprintf("ledger-txs:%s:%v:%s", prev.Month, a.ledgerTxScope().Daily, a.ledgerTxScope().Trip)
		ptx := Load(a, pk, func() ([]store.Transaction, error) { return a.Store.ListTransactions(prev.Month, a.ledgerTxScope()) })
		before = 0
		for _, x := range ptx {
			if d, err := strconv.Atoi(x.Date[8:]); err == nil && x.Type == "expense" && d <= elapsed {
				before += x.Amount
			}
		}
	}
	cmp := ""
	if before > 0 || expense > 0 {
		span := strconv.Itoa(pmo) + " 月"
		if isCurrentMonth(month) {
			span += "同期"
		}
		switch d := expense - before; {
		case d < 0:
			cmp = "比 " + span + "少 " + ledgerYuan0(-d)
		case d > 0:
			cmp = "比 " + span + "多 " + ledgerYuan0(d)
		default:
			cmp = "和 " + span + "一样"
		}
	}
	balance := income - expense
	balColor := p.Text
	if balance < 0 {
		balColor = p.Red
	}
	figs := []statFig{
		{"收入", store.Yuan(income)[len("¥"):], p.Text},
		{"结余", store.Yuan(balance)[len("¥"):], balColor},
		{"日均", store.Yuan(int64(math.Floor(float64(expense)/float64(max(elapsed, 1)) + 0.5)))[len("¥"):], p.Text},
	}
	if balance < 0 {
		figs[1].v = "-" + store.Yuan(-balance)[len("¥"):]
	}
	var row ui.Element
	if w >= 640 {
		row = ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.End).Gap(24)
	} else {
		row = ui.Column(c).AlignItems(ui.Start).Gap(16)
	}
	row.Children(func() {
		ui.Column(c).MinWidth(0).AlignItems(ui.Start).Children(func() {
			Txt(c, strconv.Itoa(mo)+" 月支出", Fs, p.Text2).NoWrap()
			bigMoney(c, expense, p.Text).Margin(2, 0, 0, 0)
			if cmp != "" {
				ui.Row(c).Gap(4).Margin(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					icon := "arrow-down"
					if expense > before {
						icon = "arrow-up"
					}
					ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(p.Text3)
					Money(Txt(c, cmp, Fs, p.Text2).NoWrap())
				})
			}
		})
		ui.Row(c).Gap(32).Padding(0, 0, 6, 0).Children(func() {
			for _, f := range figs {
				ui.Column(c.Key(f.k)).Gap(2).Children(func() {
					Txt(c, f.k, FsSm, p.Text3).NoWrap()
					Money(Txt(c, f.v, FsLg, f.color).FontWeight(500).NoWrap())
				})
			}
		})
	})
}

// bigMoney is an amount in large figures, the ¥ and the fen smaller.
func bigMoney(c *ui.Context, cents int64, color ui.Color) ui.Element {
	s := store.Yuan(cents)[len("¥"):]
	whole, frac := s, ""
	if i := len(s) - 3; i > 0 && s[i] == '.' {
		whole, frac = s[:i], s[i:]
	}
	return ui.Row(c).AlignItems(ui.Baseline).Children(func() {
		Txt(c, "¥", FsH2, color).FontWeight(500).Margin(0, 2, 0, 0)
		Money(Txt(c, whole, 40, color).FontWeight(600).FixedLineHeight(48).LetterSpacing(-0.6).NoWrap())
		Money(Txt(c, frac, FsH2, color).FontWeight(500).NoWrap())
	})
}

// statFig is a figure beside the month's spending.
type statFig struct {
	k, v  string
	color ui.Color
}

// secHead is a section's title, and a note at its right.
func (m *monthView) secHead(c *ui.Context, title, note string) {
	p := m.a.P()
	ui.Row(c).Padding(0, 0, 8, 0).Gap(8).AlignItems(ui.Baseline).Children(func() {
		Txt(c, title, FsLg, p.Text).FontWeight(600).NoWrap().Shrink(0).Grow(1)
		if note != "" {
			Money(Txt(c, note, FsSm, p.Text3).SingleLine().MinWidth(0))
		}
	})
}

// strataBand is a layer of the chart: a group's spending a day, or the
// groups too thin to hold their names, together.
type strataBand struct {
	key   string // the group, "" for the rest together
	label string
	days  []int64
	sum   int64
}

// ledgerStrata splits a month's spending (through day n) into the chart's
// layers, the largest at the bottom: a group too thin to hold its name
// (minFrac of the total) joins the last layer, as do all past the fifth.
func ledgerStrata(txs []store.Transaction, n int, minFrac float64) []strataBand {
	by := map[string]*strataBand{}
	var total int64
	for _, x := range txs {
		if x.Type != "expense" || len(x.Date) < 10 {
			continue
		}
		d, err := strconv.Atoi(x.Date[8:])
		if err != nil || d < 1 || d > n {
			continue
		}
		g := categories.GroupOf(x.Category)
		b := by[g.Key]
		if b == nil {
			b = &strataBand{key: g.Key, label: g.Label, days: make([]int64, n)}
			by[g.Key] = b
		}
		b.days[d-1] += x.Amount
		b.sum += x.Amount
		total += x.Amount
	}
	if total == 0 {
		return nil
	}
	bands := make([]strataBand, 0, len(by))
	for _, b := range by {
		bands = append(bands, *b)
	}
	sort.Slice(bands, func(i, j int) bool {
		if bands[i].sum != bands[j].sum {
			return bands[i].sum > bands[j].sum
		}
		return bands[i].key < bands[j].key
	})
	rest := bands[len(bands)-1]
	bands = bands[:len(bands)-1]
	merged := false
	thin := int64(minFrac * float64(total))
	for len(bands) > 1 && (len(bands) >= 5 || min(rest.sum, bands[len(bands)-1].sum) < thin) {
		b := bands[len(bands)-1]
		bands = bands[:len(bands)-1]
		days := make([]int64, n)
		for i := range days {
			days[i] = rest.days[i] + b.days[i]
		}
		rest = strataBand{days: days, sum: rest.sum + b.sum}
		merged = true
	}
	if merged {
		rest.key, rest.label = "", "其他"
	}
	return append(bands, rest)
}

// calm leans each day on its neighbours, keeping the total, so that the
// running total flows rather than steps.
func calm(d []int64) []float64 {
	out := make([]float64, len(d))
	var sum, eased float64
	for i := range d {
		prev, next := d[i], d[i]
		if i > 0 {
			prev = d[i-1]
		}
		if i < len(d)-1 {
			next = d[i+1]
		}
		out[i] = float64(prev+2*d[i]+next) / 4
		sum += float64(d[i])
		eased += out[i]
	}
	if eased > 0 {
		for i := range out {
			out[i] *= sum / eased
		}
	}
	return out
}

// barHeight is a day's bar along the floor, by area: 2 to 22 DIPs, a day far
// above the rest no taller than the scale.
func barHeight(v, scale int64) float32 {
	if v <= 0 {
		return 0
	}
	f := math.Sqrt(float64(min(v, scale)) / float64(max(scale, 1)))
	return float32(2 + 20*f)
}

// barScale is where the bars stop growing: the largest day, unless one or
// two big days (rent, a trip) would flatten the rest; then a typical high
// day.
func barScale(daily []int64) int64 {
	var spent []int64
	for _, v := range daily {
		if v > 0 {
			spent = append(spent, v)
		}
	}
	if len(spent) == 0 {
		return 1
	}
	sort.Slice(spent, func(i, j int) bool { return spent[i] < spent[j] })
	top := spent[len(spent)-1]
	p80 := spent[(len(spent)-1)*8/10]
	if len(spent) >= 4 && top > p80*3 {
		return p80 * 3 / 2
	}
	return top
}

const chartH = 216 // the plot's height, DIPs

// spendChart is the month's spending in one chart, across plotW: the days
// gone by span the width but for the room the layers' names take at the
// right, so the curve fills the page from the first day of the month.
func (m *monthView) spendChart(c *ui.Context, txs []store.Transaction, daily []int64, elapsed int, plotW float32) {
	a := m.a
	p := a.P()
	st := &m.stats
	days := len(daily)
	n := max(1, min(elapsed, days))
	month := a.LedgerMonth
	// Fractions up the plot: the total stops below the top for its dot.
	const top = 0.92
	const labelsW = 112
	right := float32(1)
	if plotW > 3*labelsW {
		right = 1 - labelsW/plotW
	}
	bands := ledgerStrata(txs, n, 15.0/(chartH*top))
	var total int64
	for _, b := range bands {
		total += b.sum
	}
	xs := make([]float32, n+1) // day 0 is the month's start, at the left
	for i := range xs {
		xs[i] = float32(i) / float32(n) * right
	}
	type layer struct {
		band   strataBand
		lo, hi []float32
	}
	layers := make([]layer, len(bands))
	under := make([]float64, n+1)
	for k, b := range bands {
		lo := make([]float32, n+1)
		hi := make([]float32, n+1)
		run := 0.0
		eased := calm(b.days)
		for i := 0; i <= n; i++ {
			lo[i] = float32(under[i] / float64(total) * top)
			if i > 0 {
				run += eased[i-1]
			}
			under[i] += run
			hi[i] = float32(under[i] / float64(total) * top)
		}
		layers[k] = layer{b, lo, hi}
	}

	hover := st.day
	if hover >= n {
		hover = -1
	}
	// A label under each day while they fit, else a few.
	ticks := []chart.Tick{}
	step := 1
	for n/step > 8 {
		step++
	}
	for d := 1; d <= n; d += step {
		label := strconv.Itoa(d) + "日"
		if d == n && isCurrentMonth(month) {
			label = "今天"
		}
		ticks = append(ticks, chart.Tick{At: (xs[d-1] + xs[d]) / 2, Value: float64(d), Label: label})
	}
	if last := ticks[len(ticks)-1]; int(last.Value) != n && n > 1 {
		label := strconv.Itoa(n) + "日"
		if isCurrentMonth(month) {
			label = "今天"
		}
		ticks = append(ticks, chart.Tick{At: (xs[n-1] + xs[n]) / 2, Value: float64(n), Label: label})
	}
	scale := barScale(daily)
	accent := p.Accent
	chart.Plot(c, chart.Axes{Bottom: ticks, Label: func(_ chart.Side, tk chart.Tick) {
		Money(Txt(c, tk.Label, FsXs, p.Text3).NoWrap())
	}}, func(area ui.Element) {
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			if total == 0 {
				return
			}
			veil := ui.LinearGradient{Angle: 180, From: accent.Alpha(0.26), To: accent.Alpha(0.02)}
			if p.Dark {
				veil.From = accent.Alpha(0.3)
			}
			for k, l := range layers {
				pt.FillPathGradient(chart.Area(r, xs, nil, l.hi, chart.CurveMonotone), veil)
				if k < len(layers)-1 {
					pt.StrokePath(chart.Line(r, xs, l.hi, chart.CurveMonotone), 1, accent.Alpha(0.35))
				}
			}
			// A short bar a day along the floor, in the middle of its day.
			for i := 0; i < n; i++ {
				v := daily[i]
				if v <= 0 {
					continue
				}
				h := barHeight(v, scale)
				x := chart.X(r, (xs[i]+xs[i+1])/2)
				color := accent.Alpha(0.55)
				switch {
				case hover >= 0 && hover == i:
					color = accent
				case hover >= 0:
					color = accent.Alpha(0.25)
				}
				pt.Fill(ui.Rect{X: x - 2.5, Y: r.Y + r.H - h, W: 5, H: h}, color, 2)
			}
			last := layers[len(layers)-1].hi
			pt.StrokePath(chart.Line(r, xs, last, chart.CurveMonotone).Cap(ui.RoundCap), 2, accent)
			at := n
			if hover >= 0 {
				at = hover + 1
				x := chart.X(r, xs[at])
				pt.Line(x, r.Y+4, x, r.Y+r.H, 1, p.Text3.Alpha(0.5))
			}
			cx, cy := chart.X(r, xs[at]), chart.Y(r, last[at])
			pt.FillPath(new(ui.Path).Circle(cx, cy, 5), accent)
			pt.FillPath(new(ui.Path).Circle(cx, cy, 3), p.BgMain)
		})
		if total == 0 {
			return
		}
		sel := make([]float32, n)
		for i := range sel {
			sel[i] = (xs[i] + xs[i+1]) / 2
		}
		chart.Select(c, area, &st.day, sel, func(i int) string {
			date := fmt.Sprintf("%s-%02d", month, i+1)
			return store.FriendlyDate(date) + " " + store.Weekday(date) + "  " + store.Yuan(daily[i])
		})
		// Each layer's name at the end of the line, inside its height.
		end := xs[n]
		for _, l := range layers {
			lo, hi := l.lo[n], l.hi[n]
			if (hi-lo)*chartH < 14 {
				continue
			}
			v := l.band.sum
			if hover >= 0 {
				v = l.band.days[hover]
			}
			chart.Anchor(c, end, (lo+hi)/2, ui.Start, ui.Center, func() {
				r := ui.Row(c).Gap(6).AlignItems(ui.Baseline).Margin(0, 0, 0, 12).PassThrough()
				if v == 0 {
					r.Opacity(0.4)
				}
				r.Children(func() {
					Txt(c, l.band.label, FsSm, p.Text2).NoWrap()
					amt := "–"
					if v != 0 {
						amt = ledgerYuan0(v)[len("¥"):]
					}
					Money(Txt(c, amt, FsSm, p.Text).FontWeight(500).NoWrap())
				})
			})
		}
	}).Height(chartH+24).GapY(8).Margin(24, 0, 0, 0).Label("每日支出").Description("本月累计支出，按分类分层，底边每天一根柱")
}

// statsCategories totals the expense per group and, inside each, per key (a
// group's own key is its 未细分 part), ranked; subsOf is a group's breakdown,
// empty when nothing in it was narrowed down.
func statsCategories(rows []store.CategoryMonth, monthKeys []string, month string) ([]statsCatRow, func(g string) []statsCatRow) {
	type table map[string]*statsCatRow
	add := func(t table, key string, r store.CategoryMonth) {
		row := t[key]
		if row == nil {
			row = &statsCatRow{key: key}
			t[key] = row
		}
		for i, m := range monthKeys {
			if m == r.Month {
				row.hist[i] += r.Total
			}
		}
		if r.Month == month {
			row.total += r.Total
			row.count += r.Count
		}
	}
	groups := table{}
	subs := map[string]table{}
	for _, r := range rows {
		g := categories.GroupOf(r.Category).Key
		add(groups, g, r)
		if subs[g] == nil {
			subs[g] = table{}
		}
		add(subs[g], r.Category, r)
	}
	ranked := func(t table) []statsCatRow {
		var out []statsCatRow
		for _, r := range t {
			if r.total > 0 {
				out = append(out, *r)
			}
		}
		sort.SliceStable(out, func(i, j int) bool {
			if out[i].total != out[j].total {
				return out[i].total > out[j].total
			}
			return out[i].key < out[j].key
		})
		return out
	}
	return ranked(groups), func(g string) []statsCatRow {
		out := ranked(subs[g])
		if len(out) == 1 && out[0].key == g {
			return nil
		}
		return out
	}
}

// catList is 花在哪儿: a row a group, with its share as a short bar, its
// subs under the one filtered; clicking a row narrows the list to it.
func (m *monthView) catList(c *ui.Context, cats []statsCatRow, subsOf func(string) []statsCatRow, expense int64) {
	a := m.a
	p := a.P()
	var count int64
	for _, g := range cats {
		count += g.count
	}
	m.secHead(c, "花在哪儿", strconv.FormatInt(count, 10)+" 笔")
	maxCat := int64(1)
	if len(cats) > 0 {
		maxCat = cats[0].total
	}
	open := ""
	if a.LedgerCat != "" {
		open = categories.GroupOf(a.LedgerCat).Key
	}
	row := func(group string, x statsCatRow, sub bool) {
		k := x.key
		if sub && k == group {
			k = categories.Unsorted(group)
		}
		on := a.LedgerCat == k
		tip := "筛选流水"
		if on {
			tip = "取消筛选"
		}
		icon, label := k, categories.Get(k).Label
		if sub && k[0] == '=' {
			icon, label = group, "未细分"
		}
		color := p.Accent
		if cat := categories.Get(icon); isHex(cat.Color) {
			color = ui.Hex(cat.Color)
		}
		r := ui.ButtonBase(c.Key(k)).FillWidth().Height(40).Padding(0, 8, 0, map[bool]float32{true: 40, false: 8}[sub]).Gap(12).
			Radius(RadiusLg).AlignItems(ui.Center).Justify(ui.Start).Tooltip(tip).Label(label)
		a.glassRowStates(r, on)
		r.Children(func() {
			if on {
				a.glassSelection(c, "ledger:cats", RadiusLg)
			}
			size := "lg"
			if sub {
				size = "sm"
			}
			a.CatIcon(c, icon, size, false)
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Baseline).Children(func() {
				Txt(c, label, FsMd, p.Text).SingleLine().MinWidth(0)
				Money(Txt(c, strconv.FormatInt(x.count, 10)+" 笔", FsSm, p.Text3).NoWrap())
			})
			share := float32(x.total) / float32(maxCat)
			ui.Box(c).Width(96).Height(4).Shrink(0).Radius(2).Background(p.Text.Alpha(0.06)).Children(func() {
				ui.Box(c).Width(max(2, 96*share)).Height(4).Radius(2).Background(color)
			}).Tooltip(strconv.FormatFloat(float64(x.total)/float64(max(expense, 1))*100, 'f', 1, 64) + "%")
			Money(Txt(c, store.Yuan(x.total)[len("¥"):], FsMd, p.Text).NoWrap()).MinWidth(88).TextAlign(ui.End)
		})
		if r.Clicked() {
			switch {
			case !on:
				a.LedgerCat = k
			case sub:
				a.LedgerCat = group
			default:
				a.LedgerCat = ""
			}
		}
	}
	for _, g := range cats {
		row(g.key, g, false)
		if open == g.key {
			for _, s := range subsOf(g.key) {
				row(g.key, s, true)
			}
		}
	}
	if len(cats) == 0 {
		Txt(c, "没有支出", Fs, p.Text3).Padding(8)
	}
}

// monthBars is 近 6 个月: the spending of each as a bar, the month in view
// in the accent; clicking a month shows it.
func (m *monthView) monthBars(c *ui.Context, months []store.MonthTotal) {
	a := m.a
	p := a.P()
	var sum, hi int64
	n := 0
	for _, mt := range months {
		hi = max(hi, mt.Expense)
		if mt.Expense > 0 {
			sum += mt.Expense
			n++
		}
	}
	note := ""
	if n > 0 {
		note = "月均 " + ledgerYuan0(sum / int64(n))[len("¥"):]
	}
	m.secHead(c, "近 6 个月", note)
	ui.Row(c).Height(176).Padding(8, 0, 0, 0).AlignItems(ui.Stretch).Children(func() {
		for _, mt := range months {
			on := mt.Month == a.LedgerMonth
			mo, _ := strconv.Atoi(mt.Month[5:])
			b := ui.ButtonBase(c.Key(mt.Month)).Grow(1).Basis(0).Column().Gap(6).Radius(RadiusLg).AlignItems(ui.Center).Justify(ui.End).
				Padding(0, 0, 4, 0).Label(strconv.Itoa(mo) + "月").Tooltip(store.MonthLabel(mt.Month) + "  " + store.Yuan(mt.Expense))
			a.glassRowStates(b, false)
			b.Children(func() {
				vc, bc, lc, lw := p.Text3, p.Text.Alpha(0.08), p.Text3, 400
				if on {
					vc, bc, lc, lw = p.Text, p.Accent, p.Text, 500
				}
				v := "–"
				switch {
				case mt.Expense >= 100000:
					v = strconv.FormatFloat(float64(mt.Expense)/100000, 'f', 1, 64) + "k"
				case mt.Expense > 0:
					v = ledgerYuan0(mt.Expense)[len("¥"):]
				}
				Money(Txt(c, v, FsXs, vc).FontWeight(lw).NoWrap())
				h := float32(3)
				if hi > 0 {
					h = max(3, float32(mt.Expense)/float32(hi)*112)
				}
				ui.Box(c).Width(16).Height(h).Radius(RadiusSm).Background(bc)
				Txt(c, strconv.Itoa(mo)+"月", FsXs, lc).FontWeight(lw).NoWrap()
			})
			if b.Clicked() && !on {
				a.SetLedgerMonth(mt.Month)
			}
		}
	})
}

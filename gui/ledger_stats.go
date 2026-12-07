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
	balance := income - expense
	t := today()
	cur := isCurrentMonth(month)

	any := len(txs) > 0
	for _, r := range trend {
		any = any || r.Income != 0 || r.Expense != 0
	}
	if !any {
		// The list says there is nothing; here, only the way to add something.
		a.ledgerPageHeader(c, func() { a.ledgerPageTitle(c, store.MonthLabel(month)) })
		a.Empty(c, "", func() {
			if a.PrimaryBtn(c, "记一笔", "plus").Tooltip("⌘⇧L").Clicked() {
				a.QuickTxOpen = true
			}
		})
		return
	}

	a.ledgerPageHeader(c, func() {
		a.ledgerPageTitle(c, store.MonthLabel(month))
		count := ""
		if cur {
			count = "截至 " + t[5:] + " · "
		}
		count += strconv.Itoa(len(txs)) + " 笔"
		switch {
		case scope.Daily:
			count += " · 不含事项"
		case scope.Trip != "":
			count += " · 仅事项"
		}
		Money(Txt(c, count, FsSm, p.Text3).SingleLine().MinWidth(0).Shrink(100))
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
	prev := months[4]

	// The page folds by its own width, not the window's.
	w := st.page.Bounds(c).W
	if w <= 0 {
		w = 900
	}
	ui.Scroll(c.Key("ledger-stats")).Grow(1).Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Padding(0, 0, 24, 0).Bind(&st.page).Children(func() {
			change := "–"
			if prev.Expense != 0 {
				pct := float64(expense-prev.Expense) / float64(prev.Expense) * 100
				change = strconv.FormatFloat(pct, 'f', 1, 64) + "%"
				if pct > 0 {
					change = "+" + change
				}
			}
			balColor := p.Text
			if balance < 0 {
				balColor = p.Red
			}
			m.summary(c, w, []statFig{
				{"收入", store.Yuan(income), p.Green},
				{"支出", store.Yuan(expense), p.Text},
				{"结余", store.Yuan(balance), balColor},
				{"日均支出", store.Yuan(int64(math.Floor(float64(expense)/float64(max(elapsed, 1)) + 0.5))), p.Text},
				{"支出比上月", change, p.Text},
			})
			m.spendChart(c, txs, daily, elapsed)
			cats, subsOf := statsCategories(catHist, monthKeys, month)
			side := w >= 900 // 760 in the CSS, where the tables could overflow their columns
			var cols ui.Element
			if side {
				cols = ui.Row(c.Key("cols-side"))
			} else {
				cols = ui.Column(c.Key("cols-stacked"))
			}
			cols.Margin(20, 0, 0, 0).AlignItems(ui.Stretch).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
				left := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch)
				right := ui.Column(c).MinWidth(0).AlignItems(ui.Stretch)
				if side {
					left.Grow(1.3).Basis(0)
					right.Grow(1).Basis(0).BorderWidth(0, 0, 0, 1).BorderColor(p.Border)
				} else {
					right.Margin(8, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(p.Border)
				}
				m.a.glassFlat(cols, left, right)
				left.Children(func() { m.catTable(c, w, cats, subsOf, expense) })
				right.Children(func() { m.monthsTable(c, w, months) })
			})
		})
	})
}

// statFig is a figure of the summary strip.
type statFig struct {
	k, v  string
	color ui.Color
}

// summary is .lg-sum: quiet figures in a row of five, or three and two
// below 640.
func (m *monthView) summary(c *ui.Context, w float32, figs []statFig) {
	p := m.a.P()
	cols := len(figs)
	if w < 640 {
		cols = 3
	}
	grid := ui.Grid(c).Columns(cols).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	m.a.glassFlat(grid)
	grid.Children(func() {
		for i, f := range figs {
			cell := ui.Column(c.Key(f.k)).Padding(12, 16).Gap(4).MinWidth(0)
			top, left := float32(0), float32(1)
			if i%cols == 0 {
				left = 0
			}
			if i >= cols {
				top = 1
			}
			cell.BorderWidth(top, 0, 0, left).BorderColor(p.Border)
			m.a.glassFlat(cell)
			cell.Children(func() {
				Txt(c, f.k, FsSm, p.Text3).NoWrap()
				Money(Txt(c, f.v, FsH3, f.color).FontWeight(500).FixedLineHeight(24).SingleLine())
			})
		}
	})
}

// secHead is .lg-sec: a section's title and a note beside it.
func (m *monthView) secHead(c *ui.Context, title, note string) {
	p := m.a.P()
	ui.Row(c).Padding(16, 16, 8, 16).Gap(8).AlignItems(ui.Baseline).Children(func() {
		Txt(c, title, Fs, p.Text).FontWeight(600).NoWrap().Shrink(0)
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

const chartH = 168 // the plot's height, DIPs

// spendChart is the month's spending in one chart.
func (m *monthView) spendChart(c *ui.Context, txs []store.Transaction, daily []int64, elapsed int) {
	a := m.a
	p := a.P()
	st := &m.stats
	days := len(daily)
	n := min(elapsed, days)
	month := a.LedgerMonth
	t := today()
	// Fractions up the plot: the total stops below the top for its dot.
	const top = 0.86
	bands := ledgerStrata(txs, n, 15.0/(chartH*top))
	var total int64
	for _, b := range bands {
		total += b.sum
	}
	xs := make([]float32, n+1) // day 0 is the month's start, at the left
	for i := range xs {
		xs[i] = float32(i) / float32(days)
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
	note := ""
	if hover >= 0 {
		date := fmt.Sprintf("%s-%02d", month, hover+1)
		note = store.FriendlyDate(date) + " " + store.Weekday(date) + " · " + store.Yuan(daily[hover])
	} else if total > 0 {
		var hi int64
		for _, v := range daily {
			hi = max(hi, v)
		}
		note = "最高 " + store.Yuan(hi)
	}
	m.secHead(c, "累计支出", note)

	ticks := []chart.Tick{}
	for _, d := range []int{1, 10, 20, days} {
		label := strconv.Itoa(d)
		if d == 1 {
			label = "1日"
		}
		ticks = append(ticks, chart.Tick{At: float32(d) / float32(days), Value: float64(d), Label: label})
	}
	scale := barScale(daily)
	accent := p.Accent
	chart.Plot(c, chart.Axes{Bottom: ticks, Label: func(_ chart.Side, tk chart.Tick) {
		Money(Txt(c, tk.Label, FsXs, p.Text3).NoWrap())
	}}, func(area ui.Element) {
		area.BorderWidth(0, 0, 1, 0).BorderColor(p.BorderStrong)
		area.Draw(func(pt *ui.Painter, r ui.Rect) {
			if total == 0 {
				return
			}
			veil := ui.LinearGradient{Angle: 180, From: accent.Alpha(0.2), To: accent.Alpha(0)}
			if p.Dark {
				veil.From = accent.Alpha(0.24)
			}
			for k, l := range layers {
				pt.FillPathGradient(chart.Area(r, xs, nil, l.hi, chart.CurveMonotone), veil)
				if k < len(layers)-1 {
					pt.StrokePath(chart.Line(r, xs, l.hi, chart.CurveMonotone), 1, accent.Alpha(0.5))
				}
			}
			// A short bar a day along the floor.
			for i := 0; i < n; i++ {
				v := daily[i]
				if v <= 0 {
					continue
				}
				h := barHeight(v, scale)
				x := chart.X(r, xs[i+1])
				color := p.Text3.Alpha(0.55)
				date := fmt.Sprintf("%s-%02d", month, i+1)
				switch {
				case hover >= 0 && hover == i:
					color = p.Text
				case hover >= 0:
					color = p.Text3.Alpha(0.3)
				case date == t:
					color = accent
				}
				pt.Fill(ui.Rect{X: x - 2, Y: r.Y + r.H - h, W: 4, H: h}, color, 2)
			}
			last := layers[len(layers)-1].hi
			pt.StrokePath(chart.Line(r, xs, last, chart.CurveMonotone).Cap(ui.RoundCap), 2.5, accent)
			at := n
			if hover >= 0 {
				at = hover + 1
				x := chart.X(r, xs[at])
				pt.Line(x, r.Y+4, x, r.Y+r.H, 1, p.Text3.Alpha(0.6))
			}
			cx, cy := chart.X(r, xs[at]), chart.Y(r, last[at])
			pt.FillPath(new(ui.Path).Circle(cx, cy, 9), accent.Alpha(0.22))
			pt.FillPath(new(ui.Path).Circle(cx, cy, 4.5), accent)
		})
		if total == 0 {
			return
		}
		sel := make([]float32, n)
		copy(sel, xs[1:])
		chart.Select(c, area, &st.day, sel, func(i int) string {
			return fmt.Sprintf("%d日 %s", i+1, store.Yuan(daily[i]))
		})
		// Each layer's name inside it, at the end of the line.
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
			h, margin := ui.End, [4]float32{0, 12, 0, 0}
			if end < 0.35 {
				h, margin = ui.Start, [4]float32{0, 0, 0, 12}
			}
			chart.Anchor(c, end, (lo+hi)/2, h, ui.Center, func() {
				r := ui.Row(c).Gap(6).AlignItems(ui.Baseline).Margin(margin[0], margin[1], margin[2], margin[3]).PassThrough()
				if v == 0 {
					r.Opacity(0.4)
				}
				r.Children(func() {
					Txt(c, l.band.label, FsXs, p.Text2).FontWeight(500).NoWrap()
					amt := "–"
					if v != 0 {
						amt = ledgerYuan0(v)[len("¥"):]
					}
					Money(Txt(c, amt, FsXs, p.Text3).NoWrap())
				})
			})
		}
	}).Height(chartH+20).GapY(4).Margin(8, 16, 0, 16).Label("每日支出").Description("本月累计支出，按分类分层，底边每天一根柱")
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

// tableCell is a cell of .dtab: padding 12 (8 when narrow), 16 at the ends.
type tableCol struct {
	head  string
	width float32 // 0 grows
	right bool
}

func (m *monthView) tableRow(c *ui.Context, narrow bool, cols []tableCol, cell func(i int)) ui.Element {
	pad, end := float32(12), float32(16)
	if narrow {
		pad, end = 8, 12
	}
	return ui.Row(c).AlignItems(ui.Center).Children(func() {
		for i, col := range cols {
			l, r := pad, pad
			if i == 0 {
				l = end
			}
			if i == len(cols)-1 {
				r = end
			}
			x := ui.Row(c.Key(i)).Padding(0, r, 0, l).AlignItems(ui.Center).MinWidth(0)
			if col.width > 0 {
				x.Width(col.width + l + r).Shrink(0)
			} else {
				x.Grow(1).Basis(0)
			}
			if col.right {
				x.Justify(ui.End)
			}
			x.Children(func() { cell(i) })
		}
	})
}

func (m *monthView) tableHead(c *ui.Context, narrow bool, cols []tableCol) {
	p := m.a.P()
	h := m.tableRow(c, narrow, cols, func(i int) {
		Txt(c, cols[i].head, FsSm, p.Text3).NoWrap()
	}).Height(28).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	m.a.glassInset(h)
}

// dataRow is a row of .dtab: hovered and selected in the palette's colors,
// the selected one marked with the accent at its start.
func (m *monthView) dataRow(c *ui.Context, narrow, on bool, tip string, cols []tableCol, cell func(i int)) ui.Element {
	p := m.a.P()
	b := ui.ButtonBase(c).Justify(ui.Start).AlignItems(ui.Stretch).Tooltip(tip)
	b.BorderWidth(0, 0, 1, 0).BorderColor(p.Border.Alpha(0.6))
	if m.a.Layout() != LayoutGlass {
		b.FillWidth() // inset in 液态玻璃, its parent stretching it
	}
	switch {
	case on:
		b.Background(p.Selected)
	case b.Hovered():
		b.Background(p.Hover)
	}
	glass := m.a.glassInset(b)
	b.Children(func() {
		m.tableRow(c, narrow, cols, cell).Height(RowH).Grow(1)
		if on && !glass {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(2).Background(p.Accent)
		}
	})
	return b
}

// catTable is 支出分类: a row a group, its subs under the one filtered;
// clicking a row narrows the list to it.
func (m *monthView) catTable(c *ui.Context, w float32, cats []statsCatRow, subsOf func(string) []statsCatRow, expense int64) {
	a := m.a
	p := a.P()
	m.secHead(c, "支出分类", "")
	narrow := w < 560
	shareW := float32(64)
	if narrow {
		shareW = 32
	}
	cols := []tableCol{{"分类", 0, false}, {"金额", 88, true}, {"占比", shareW + 52, false}, {"笔数", 32, true}, {"6 个月", 72, true}}
	m.tableHead(c, narrow, cols)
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
		size, color := float32(Fs), p.Text
		if sub {
			size, color = FsSm, p.Text2
		}
		r := m.dataRow(c.Key(k), narrow, on, tip, cols, func(i int) {
			switch i {
			case 0:
				ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Margin(0, 0, 0, map[bool]float32{true: 24, false: 0}[sub]).Children(func() {
					icon, label := k, categories.Get(k).Label
					if sub && k[0] == '=' {
						icon, label = group, "未细分"
					}
					a.CatIcon(c, icon, "xs", false)
					Txt(c, label, size, color).SingleLine().MinWidth(0)
				})
			case 1:
				Money(Txt(c, store.Yuan(x.total), size, p.Text).NoWrap())
			case 2:
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					bw := max(2, float32(x.total)/float32(maxCat)*shareW)
					ui.Box(c).Width(bw).Height(6).Radius(1).Background(p.Accent).Opacity(0.8)
					share := float64(x.total) / float64(max(expense, 1)) * 100
					Money(Txt(c, strconv.FormatFloat(share, 'f', 1, 64)+"%", FsSm, p.Text3).NoWrap())
				})
			case 3:
				Money(Txt(c, strconv.FormatInt(x.count, 10), size, p.Text3).NoWrap())
			case 4:
				m.spark(c, x.hist[:])
			}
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
		ui.Row(c).Height(RowH).Padding(0, 16).AlignItems(ui.Center).Children(func() {
			Txt(c, "没有支出", Fs, p.Text3)
		})
	}
}

// spark is a small trend line; the last point (the month in view) gets a dot.
func (m *monthView) spark(c *ui.Context, values []int64) {
	p := m.a.P()
	ui.Box(c).Size(72, 18).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		if len(values) < 2 {
			return
		}
		hi, lo := int64(1), values[0]
		for _, v := range values {
			hi, lo = max(hi, v), min(lo, v)
		}
		span := float32(hi - lo)
		if span == 0 {
			span = 1
		}
		path := new(ui.Path)
		var x, y float32
		for i, v := range values {
			x = r.X + float32(i)*(r.W-4)/float32(len(values)-1) + 2
			y = r.Y + r.H - 3 - float32(v-lo)/span*(r.H-6)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				path.LineTo(x, y)
			}
		}
		pt.StrokePath(path.Join(ui.RoundJoin), 1.25, p.Text3)
		pt.FillPath(new(ui.Path).Circle(x, y, 2), p.Accent)
	})
}

// monthsTable is 近 6 个月, newest first; a row shows its month.
func (m *monthView) monthsTable(c *ui.Context, w float32, months []store.MonthTotal) {
	a := m.a
	p := a.P()
	m.secHead(c, "近 6 个月", "")
	narrow := w < 560
	cols := []tableCol{{"月份", 0, false}, {"收入", 72, true}, {"支出", 72, true}, {"结余", 72, true}}
	m.tableHead(c, narrow, cols)
	for i := len(months) - 1; i >= 0; i-- {
		mt := months[i]
		r := m.dataRow(c.Key(mt.Month), narrow, mt.Month == a.LedgerMonth, "", cols, func(i int) {
			switch i {
			case 0:
				Money(Txt(c, mt.Month, Fs, p.Text).NoWrap())
			case 1:
				Money(Txt(c, ledgerYuan0(mt.Income), Fs, p.Green).NoWrap())
			case 2:
				Money(Txt(c, ledgerYuan0(mt.Expense), Fs, p.Text).NoWrap())
			case 3:
				color := p.Text
				if mt.Income-mt.Expense < 0 {
					color = p.Red
				}
				Money(Txt(c, ledgerYuan0(mt.Income-mt.Expense), Fs, color).NoWrap())
			}
		})
		if r.Clicked() {
			a.SetLedgerMonth(mt.Month)
		}
	}
}

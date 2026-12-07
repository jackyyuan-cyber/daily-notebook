package gui

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// QuickTx (QuickTx.tsx, quicktx.css) is the one-line ledger entry, ⌘⇧L:
// Tab through 金额 → 分类 → 日期 → 备注, ↵ to save, ⇧↵ to save and record
// another. A leading "+" makes it income; "@东京" in the note files it under
// a trip (paid by me, split evenly among its members).

func init() {
	registerOverlay(40, func(a *App, c *ui.Context) { a.quickTx(c) })
}

// ---------- The parsing of the line ----------

var (
	amountChars = regexp.MustCompile(`[^\d.+-]`)
	amountShape = regexp.MustCompile(`^[+-]?\d*(\.\d{0,2})?$`)
	mentionRe   = regexp.MustCompile(`(^|[\s\p{Zs}])@([^\s\p{Zs}@]*)$`)
)

// quickAmount is what the amount field keeps of what was typed: only digits,
// a point and a sign, with at most two decimals; anything else leaves the
// field as it was (prev).
func quickAmount(prev, typed string) string {
	v := amountChars.ReplaceAllString(typed, "")
	if amountShape.MatchString(v) {
		return v
	}
	return prev
}

// quickCents reads the amount field: income when it starts with "+", and
// the amount in cents, false when it is no amount.
func quickCents(amount string) (cents int64, income, ok bool) {
	s := strings.TrimSpace(amount)
	income = strings.HasPrefix(s, "+")
	if s != "" && (s[0] == '+' || s[0] == '-') {
		s = s[1:]
	}
	cents, ok = store.ParseMoney(s)
	return
}

// txMention is the @token being typed at the end of the note: which trip
// the record goes to.
type txMention struct {
	// Query is what follows the @, lowercased for matching.
	Query string
	// Rest is the note with the @token taken out.
	Rest string
}

// mentionIn finds the @token at the end of the note, nil when there is none.
func mentionIn(note string) *txMention {
	m := mentionRe.FindStringSubmatchIndex(note)
	if m == nil {
		return nil
	}
	return &txMention{
		Query: strings.ToLower(note[m[4]:m[5]]),
		Rest:  strings.TrimRightFunc(note[:m[3]], isSpace),
	}
}

func isSpace(r rune) bool { return strings.TrimSpace(string(r)) == "" }

// matchTrips are the trips whose name contains the query, names starting
// with it first.
func matchTrips[T any](trips []T, name func(T) string, query string) []T {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return trips
	}
	var hits []T
	for _, t := range trips {
		if strings.Contains(strings.ToLower(name(t)), q) {
			hits = append(hits, t)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		return strings.HasPrefix(strings.ToLower(name(hits[i])), q) && !strings.HasPrefix(strings.ToLower(name(hits[j])), q)
	})
	return hits
}

// ---------- The overlay ----------

// quickTxState is the line being typed.
type quickTxState struct {
	shown bool

	tripID string
	// inCny: typed in CNY rather than the trip's currency.
	inCny bool

	amount, amountOK   string
	catQuery, catKey   string
	catIndex           int
	catOpen            bool
	catFocused         bool
	dateText           string
	note               string
	noteFocus          bool
	tripIndex          int
	err                string
	amountH, catH      ui.Handle
	dateH, noteH       ui.Handle
	submit             int // 1 save, 2 save and record another, from a key
	pickCat            *categories.Category
	pickTrip           *store.TripSummary
	noteTo             *string // the note to set, from a key
	scrollCat, scrollT bool
}

func (a *App) newQuickTx() quickTxState {
	q := quickTxState{shown: true, dateText: "今天"}
	// On a trip's page, a new record most likely belongs to that trip.
	if a.Section == SecLedger && a.LedgerView == LedgerTrips && a.TripID != "new" {
		q.tripID = a.TripID
	}
	return q
}

// quickTxView is what one frame of the overlay derives from the line.
type quickTxView struct {
	trips       []store.TripSummary
	trip        *store.TripSummary
	cur         string
	cents       int64
	centsOK     bool
	income      bool
	typ         string
	options     []categories.Category
	picked      *categories.Category
	date        string
	dateOK      bool
	mention     *txMention
	tripOptions []store.TripSummary
	tripOpen    bool
	members     []string
}

func (a *App) quickTxDerive(q *quickTxState) quickTxView {
	var v quickTxView
	v.trips = Load(a, "quicktx-trips", a.Store.ListTrips)
	for i := range v.trips {
		if v.trips[i].ID == q.tripID {
			v.trip = &v.trips[i]
		}
	}
	if v.trip != nil && v.trip.Cur != "" && !q.inCny {
		v.cur = v.trip.Cur
	}
	v.cents, v.income, v.centsOK = quickCents(q.amount)
	v.typ = "expense"
	if v.income {
		v.typ = "income"
	}
	// Typing "cy" lists 餐饮 and its subs; "wc" goes straight to 午餐/晚餐.
	v.options = categories.Search(v.typ, q.catQuery)
	if q.catKey != "" && categories.OfType(q.catKey, v.typ) {
		c := categories.Get(q.catKey)
		v.picked = &c
	}
	v.date, v.dateOK = store.ParseDay(q.dateText)
	v.mention = mentionIn(q.note)
	if v.mention != nil {
		var live []store.TripSummary
		for _, t := range v.trips {
			if t.Archived == 0 {
				live = append(live, t)
			}
		}
		v.tripOptions = matchTrips(live, func(t store.TripSummary) string { return t.Name }, v.mention.Query)
	}
	v.tripOpen = q.noteFocus && v.mention != nil
	v.members = []string{store.Me}
	if v.trip != nil {
		for _, m := range store.ParseMembers(&v.trip.Members) {
			v.members = append(v.members, m.ID)
		}
	}
	return v
}

// category is the one the record gets: the one picked, the filter's first
// match, or the type's last group (其他).
func (v quickTxView) category() categories.Category {
	if v.picked != nil {
		return *v.picked
	}
	if len(v.options) > 0 {
		return v.options[0]
	}
	gs := categories.Of(v.typ)
	return gs[len(gs)-1].Category
}

func (a *App) quickTx(c *ui.Context) {
	q := Local(a, "quicktx", func() *quickTxState { return &quickTxState{} })
	if !a.QuickTxOpen {
		q.shown = false
		return
	}
	if !q.shown {
		*q = a.newQuickTx()
	}
	if a.Store == nil {
		return
	}
	// What the keys asked for between frames.
	if q.pickCat != nil {
		q.catKey, q.catQuery, q.catOpen = q.pickCat.Key, q.pickCat.Label, false
		q.pickCat = nil
	}
	if q.noteTo != nil {
		q.note = *q.noteTo
		q.noteTo = nil
	}
	if q.pickTrip != nil {
		q.tripID, q.inCny, q.tripIndex, q.err = q.pickTrip.ID, false, 0, ""
		if m := mentionIn(q.note); m != nil {
			q.note = m.Rest
		}
		q.pickTrip = nil
	}
	v := a.quickTxDerive(q)
	if q.submit != 0 {
		again := q.submit == 2
		q.submit = 0
		a.quickTxSave(c, q, v, again)
		if !a.QuickTxOpen {
			return
		}
		v = a.quickTxDerive(q)
	}

	p := a.P()
	_, winH := c.Size()
	winW, _ := c.Size()
	ui.DialogBase(c.Key("quicktx"), &a.QuickTxOpen, func(backdrop, panel ui.Element) {
		scrim := p.Text.Alpha(0.2)
		if p.Dark {
			scrim = p.BgRail.Alpha(0.6)
		}
		backdrop.Background(scrim).Justify(ui.Start).AlignItems(ui.Center).Padding(winH*0.12, 0, 0, 0)
		panel.Width(min(720, winW-48)).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).AlignItems(ui.Stretch).Label("记一笔")
		p.ShadowLg.Apply(panel)
		a.glassAppear(c, backdrop, false)
		a.glassAppear(c, panel, true)
		panel.Children(func() {
			ui.Grid(c).ColumnTracks(ui.Fr(1.1), ui.Fr(1), ui.Fr(0.9), ui.Fr(1.6)).Children(func() {
				a.qtAmountField(c, q, v)
				a.qtCatField(c, q, v)
				a.qtDateField(c, q, v)
				a.qtNoteField(c, q, v)
			})
			a.qtFoot(c, q, v)
		})
	})
	if !a.QuickTxOpen {
		q.shown = false
	}
}

// qtField is .qt-field: a cell of the line, its label over its input,
// tinted while it has the focus.
func (a *App) qtField(c *ui.Context, last bool, input *ui.Handle, label func(), body func()) ui.Element {
	p := a.P()
	f := ui.Column(c).Gap(2).Padding(12, 16).MinWidth(0).AlignItems(ui.Stretch)
	if !last {
		f.BorderWidth(0, 1, 0, 0).BorderColor(p.Border)
	}
	if input.FocusWithin(c) {
		f.Background(p.AccentSoft).InsetShadow(0, -2, 0, 0, p.Accent)
	}
	f.Children(func() {
		ui.Row(c).Height(16).AlignItems(ui.Center).Gap(4).Children(label)
		body()
	})
	if f.Clicked() {
		input.Focus()
	}
	return f
}

func (a *App) qtLabel(c *ui.Context, s string) ui.Element {
	return Txt(c, s, FsXs, a.P().Text3).FontWeight(500).FixedLineHeight(16).NoWrap()
}

// qtInput is a field's input: no look of its own, one height across the line.
func (a *App) qtInput(c *ui.Context, value *string, h *ui.Handle, keys func(k ui.TextKey) bool) ui.Element {
	return ui.TextInputBase(c, value).Height(24).FillWidth().MinWidth(0).FontSize(FsLg).TextColor(a.P().Text).
		PlaceholderColor(a.P().Text4).Bind(h).OnTextKey(keys)
}

// qtKeys are the keys every field shares: ↵ saves, ⇧↵ saves and starts
// another.
func qtKeys(q *quickTxState, k ui.TextKey) bool {
	if k.Key == ui.KeyEnter && (k.Mods == 0 || k.Mods == ui.Shift) {
		q.submit = 1
		if k.Mods == ui.Shift {
			q.submit = 2
		}
		return true
	}
	return false
}

func (a *App) qtAmountField(c *ui.Context, q *quickTxState, v quickTxView) {
	p := a.P()
	a.qtField(c, false, &q.amountH, func() {
		label := "支出"
		if v.income {
			label = "收入"
		}
		a.qtLabel(c, label)
		if v.trip != nil && v.trip.Cur != "" {
			ui.Spacer(c)
			b := ui.ButtonBase(c).Padding(0, 4).Radius(RadiusSm).TabStop(false).Tooltip("切换币种")
			if b.Hovered() {
				b.Background(p.AccentSoft)
			}
			b.Children(func() { Txt(c, store.CurrencyOf(v.cur).Label+" ⇄", FsXs, p.Accent).NoWrap() })
			if b.Clicked() {
				q.inCny = !q.inCny
				q.amountH.Focus()
			}
		}
	}, func() {
		ph := "0.00"
		if v.cur != "" && store.CurrencyOf(v.cur).Whole {
			ph = "0"
		}
		in := a.qtInput(c.Key("qt-amount"), &q.amount, &q.amountH, func(k ui.TextKey) bool { return qtKeys(q, k) }).
			Placeholder(ph).Tooltip("+ 开头记为收入").Label("金额").AutoFocus().FontSize(FsH3).FontWeight(600)
		Money(in)
		if in.Changed() {
			q.err = ""
			// Keep at most two decimals as you type.
			q.amount = quickAmount(q.amountOK, q.amount)
			q.amountOK = q.amount
		}
	})
}

func (a *App) qtCatField(c *ui.Context, q *quickTxState, v quickTxView) {
	p := a.P()
	var input ui.Element
	field := a.qtField(c, false, &q.catH, func() { a.qtLabel(c, "分类") }, func() {
		ph := "分类"
		if len(v.options) > 0 {
			ph = v.options[0].Label
		}
		typ := v.typ
		input = a.qtInput(c.Key("qt-cat"), &q.catQuery, &q.catH, func(k ui.TextKey) bool {
			options := categories.Search(typ, k.Text())
			switch {
			case k.Key == ui.KeyEscape && k.Mods == 0 && q.catOpen:
				q.catOpen = false
				return true
			case k.Key == ui.KeyDown && k.Mods == 0:
				q.catIndex = min(q.catIndex+1, len(options)-1)
				q.scrollCat = true
				return true
			case k.Key == ui.KeyUp && k.Mods == 0:
				q.catIndex = max(q.catIndex-1, 0)
				q.scrollCat = true
				return true
			case (k.Key == ui.KeyEnter && k.Mods == 0 || k.Key == ui.KeyTab && k.Mods == 0) && q.catOpen && q.catIndex >= 0 && q.catIndex < len(options):
				o := options[q.catIndex]
				q.pickCat = &o
				q.catKey = o.Key // the pick holds even if the focus leaves first
				return k.Key == ui.KeyEnter
			}
			return qtKeys(q, k)
		}).Placeholder(ph).Label("分类")
		if input.Changed() {
			q.catKey, q.catIndex, q.catOpen = "", 0, true
		}
	})
	focused := input.Focused()
	if focused && !q.catFocused {
		q.catOpen = true
	}
	q.catFocused = focused
	if field.FocusLeft() {
		q.catOpen = false
		// Leaving with a filter picks its first match.
		if v.picked == nil && q.catKey == "" && len(v.options) > 0 && q.catQuery != "" {
			o := v.options[0]
			if q.catIndex >= 0 && q.catIndex < len(v.options) {
				o = v.options[q.catIndex]
			}
			q.catKey, q.catQuery = o.Key, o.Label
		}
	}
	if !q.catOpen || !focused {
		return
	}
	w := max(field.Bounds().W-12, 220)
	ui.Overlay(c, func() {
		list := ui.Scroll(c.Key("qt-cats")).AttachTo(field, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(4, 0, 0, 6).
			MinWidth(w).MaxHeight(260).Padding(4).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong)
		p.Shadow.Apply(list).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for i, o := range v.options {
					sub := !categories.IsGroup(o.Key)
					under := false
					for _, x := range v.options {
						under = under || sub && x.Key == o.Group
					}
					active := i == q.catIndex
					row := a.qtOption(c.Key(o.Key), active, under, func() {
						a.CatIcon(c, o.Key, "xs", false)
						Txt(c, o.Label, Fs, p.Text).NoWrap()
						if sub && !under {
							Txt(c, categories.GroupOf(o.Key).Label, FsXs, p.Text3).NoWrap()
						}
						ui.Spacer(c)
						Txt(c, strings.SplitN(o.Py, " ", 2)[0], FsXs, p.Text3).NoWrap()
					})
					if active && q.scrollCat {
						row.ScrollIntoView()
						q.scrollCat = false
					}
					if row.Clicked() {
						q.catKey, q.catQuery, q.catOpen = o.Key, o.Label, false
						q.catH.Focus()
					}
				}
				if len(v.options) == 0 {
					Txt(c, "没有这个分类", FsSm, p.Text3).Padding(8)
				}
			})
		})
	})
}

// qtOption is .qt-cat-opt: a row of a field's list, which takes no focus.
func (a *App) qtOption(c *ui.Context, active, sub bool, children func()) ui.Element {
	p := a.P()
	r := ui.Row(c).Height(Ctl).Padding(0, 8).Gap(8).Radius(RadiusSm).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	if sub {
		r.Padding(0, 8, 0, 24)
	}
	if active || r.Hovered() {
		r.Background(p.Active)
	}
	return r.Children(children)
}

func (a *App) qtDateField(c *ui.Context, q *quickTxState, v quickTxView) {
	a.qtField(c, false, &q.dateH, func() { a.qtLabel(c, "日期") }, func() {
		in := a.qtInput(c.Key("qt-date"), &q.dateText, &q.dateH, func(k ui.TextKey) bool { return qtKeys(q, k) }).Label("日期")
		if in.Changed() {
			q.err = ""
		}
	})
}

func (a *App) qtNoteField(c *ui.Context, q *quickTxState, v quickTxView) {
	p := a.P()
	var input ui.Element
	field := a.qtField(c, true, &q.noteH, func() { a.qtLabel(c, "备注") }, func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			if v.trip != nil {
				ui.Row(c).Shrink(0).MaxWidthPercent(60).Height(20).Gap(4).Padding(0, 2, 0, 6).Radius(RadiusSm).
					Border(1, p.AccentLine).Background(p.AccentSoft).AlignItems(ui.Center).
					Tooltip("记到这个事项（我付，所有成员均分）").Children(func() {
					ui.Icon(c, Icon("plane")).Size(12, 12).TextColor(p.Accent).Shrink(0)
					Txt(c, v.trip.Name, FsSm, p.Accent).SingleLine().MinWidth(0)
					x := ui.ButtonBase(c).Size(14, 14).Radius(2).TabStop(false).Tooltip("不记到事项（备注为空时按 ⌫）").Label("不记到事项")
					if x.Hovered() {
						x.Background(p.AccentLine)
					}
					x.Children(func() { ui.Icon(c, Icon("x")).Size(10, 10).TextColor(p.Accent) })
					if x.Clicked() {
						q.tripID = ""
						q.noteH.Focus()
					}
				})
			}
			ph := "可不填，@ 记到事项"
			if v.trip != nil {
				ph = "可不填"
			}
			hasTrip := v.trip != nil
			input = a.qtInput(c.Key("qt-note"), &q.note, &q.noteH, func(k ui.TextKey) bool {
				if k.Key == ui.KeyBackspace && hasTrip && k.Text() == "" {
					q.tripID = ""
				}
				m := mentionIn(k.Text())
				var opts []store.TripSummary
				if m != nil {
					opts = matchTrips(liveTrips(v.trips), func(t store.TripSummary) string { return t.Name }, m.Query)
				}
				if k.Key == ui.KeyEscape && k.Mods == 0 && m != nil {
					rest := m.Rest
					q.noteTo = &rest
					return true
				}
				if m != nil && len(opts) > 0 && k.Mods == 0 {
					switch k.Key {
					case ui.KeyDown:
						q.tripIndex = min(q.tripIndex+1, len(opts)-1)
						return true
					case ui.KeyUp:
						q.tripIndex = max(q.tripIndex-1, 0)
						return true
					case ui.KeyEnter, ui.KeyTab:
						t := opts[0]
						if q.tripIndex >= 0 && q.tripIndex < len(opts) {
							t = opts[q.tripIndex]
						}
						q.pickTrip = &t
						return true
					}
				}
				return qtKeys(q, k)
			}).Placeholder(ph).Label("备注").Grow(1)
			if input.Changed() {
				q.tripIndex = 0
			}
		})
	})
	q.noteFocus = input.Focused()
	if !v.tripOpen || !q.noteFocus {
		return
	}
	w := max(field.Bounds().W-12, 220)
	ui.Overlay(c, func() {
		list := ui.Scroll(c.Key("qt-trips")).AttachTo(field, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(4, 0, 0, 6).
			MinWidth(w).MaxHeight(260).Padding(4).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong)
		p.Shadow.Apply(list).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for i, t := range v.tripOptions {
					row := a.qtOption(c.Key(t.ID), i == q.tripIndex, false, func() {
						ui.Icon(c, Icon("plane")).Size(12, 12).TextColor(p.Text2)
						Txt(c, t.Name, Fs, p.Text).NoWrap()
						ui.Spacer(c)
						if t.Cur != "" {
							Txt(c, store.CurrencyOf(t.Cur).Label, FsXs, p.Text3).NoWrap()
						}
					})
					if row.Clicked() {
						tt := t
						q.pickTrip = &tt
						q.noteH.Focus()
						a.Invalidate()
					}
				}
				if len(v.tripOptions) == 0 {
					Txt(c, "没有这个事项，会当作普通备注", FsSm, p.Text3).Padding(8)
				}
			})
		})
	})
}

func liveTrips(trips []store.TripSummary) []store.TripSummary {
	var out []store.TripSummary
	for _, t := range trips {
		if t.Archived == 0 {
			out = append(out, t)
		}
	}
	return out
}

// qtPreview is the line as it will be saved: amount, category, day, and a
// trip's share.
func qtPreview(v quickTxView) string {
	var parts []string
	sign := "-"
	if v.income {
		sign = "+"
	}
	switch {
	case v.centsOK && v.cents != 0:
		s := sign
		if v.cur != "" {
			s += store.FormatCur(v.cents, v.cur) + " ≈ " + store.Yuan(store.ToCny(v.cents, v.cur, v.trip.Rate))
		} else {
			s += store.Yuan(v.cents)
		}
		parts = append(parts, s)
	case v.trip != nil:
		parts = append(parts, "记到 "+v.trip.Name)
	}
	key := "other"
	if v.picked != nil {
		key = v.picked.Key
	} else if len(v.options) > 0 {
		key = v.options[0].Key
	}
	parts = append(parts, categories.FullLabel(key))
	if v.dateOK {
		parts = append(parts, store.FriendlyDate(v.date))
	} else {
		parts = append(parts, "日期无效")
	}
	if v.trip != nil && v.centsOK && v.cents != 0 && !v.income && len(v.members) > 1 {
		mine := store.ShareOf(store.CnySharesOf(v.cents, v.cur, v.trip.Rate, store.EqualSplit(v.members...)), store.Me)
		parts = append(parts, strconv.Itoa(len(v.members))+" 人均分，我的份额 "+store.Yuan(mine))
	}
	return strings.Join(parts, " · ")
}

func (a *App) qtFoot(c *ui.Context, q *quickTxState, v quickTxView) {
	p := a.P()
	ui.Row(c).MinHeight(32).Padding(0, 16).Gap(12).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		if q.err != "" {
			Txt(c, q.err, FsSm, p.Red).SingleLine().MinWidth(0)
		} else {
			Money(Txt(c, qtPreview(v), FsSm, p.Text3).SingleLine().MinWidth(0).Shrink(1))
		}
		ui.Spacer(c)
		ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			a.Kbd(c, "↵")
			Txt(c, "保存", FsSm, p.Text3).NoWrap()
		})
		ui.Row(c).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
			a.Kbd(c, "⇧↵")
			Txt(c, "再记一笔", FsSm, p.Text3).NoWrap()
		})
	})
}

// quickTxSave saves the line: a record, or my share of a trip's bill.
func (a *App) quickTxSave(c *ui.Context, q *quickTxState, v quickTxView, again bool) {
	fail := func(msg string, focus *ui.Handle) {
		q.err = msg
		if focus != nil {
			focus.Focus()
		}
	}
	if !v.centsOK || v.cents <= 0 {
		fail("金额要大于 0，最多两位小数", &q.amountH)
		return
	}
	cat := v.category()
	if !v.dateOK {
		fail("日期认不出来，试试 今天、昨天、11-28", nil)
		return
	}
	// An @token left unpicked goes to its first match, like the category filter.
	toTrip := v.trip
	if toTrip == nil && v.mention != nil && v.mention.Query != "" && len(v.tripOptions) > 0 {
		toTrip = &v.tripOptions[0]
	}
	text := q.note
	if toTrip != nil && v.trip == nil {
		text = v.mention.Rest
	}
	text = strings.TrimSpace(text)
	if toTrip != nil && v.income {
		fail("事项只记支出，去掉开头的 +", &q.amountH)
		return
	}
	tripCur := ""
	if toTrip != nil && toTrip.Cur != "" && !(v.trip != nil && q.inCny) {
		tripCur = toTrip.Cur
	}
	var id string
	var err error
	if toTrip != nil {
		ids := []string{store.Me}
		for _, m := range store.ParseMembers(&toTrip.Members) {
			ids = append(ids, m.ID)
		}
		id, err = a.Store.SaveTripExpense(store.TripExpenseInput{
			TripID: toTrip.ID, Category: cat.Key, Note: text, Date: v.date, Cur: tripCur,
			OrigAmount: v.cents, Payer: store.Me, Split: store.EqualSplit(ids...),
		}, "")
	} else {
		id, err = a.Store.SaveTransaction(store.TxInput{Type: store.TxType(v.typ), Amount: v.cents, Category: cat.Key, Note: text, Date: v.date}, "")
	}
	if err != nil {
		fail("保存失败", nil)
		return
	}
	if a.Section == SecLedger && monthOf(v.date) != a.LedgerMonth {
		a.SetLedgerMonth(monthOf(v.date))
	}
	a.Changed()
	amountLabel := "-"
	switch {
	case toTrip != nil && tripCur != "":
		amountLabel += store.FormatCur(v.cents, tripCur)
	case toTrip != nil:
		amountLabel += store.Yuan(v.cents)
	default:
		if v.income {
			amountLabel = "+"
		}
		amountLabel += store.Yuan(v.cents)
	}
	msg := "已记 "
	if toTrip != nil {
		msg += toTrip.Name + " · "
	}
	msg += categories.FullLabel(cat.Key) + " " + amountLabel
	if v.date != today() {
		msg += " · " + store.FriendlyDate(v.date)
	}
	c.ToastAction(msg, "撤销", func() {
		if a.Store.DeleteTransaction(id) == nil {
			a.Update(func() { a.Changed() })
		}
	})
	if !again {
		a.QuickTxOpen = false
		return
	}
	// Another record for the same trip is the likely next one.
	if toTrip != nil && v.trip == nil {
		q.tripID = toTrip.ID
	}
	q.amount, q.amountOK, q.note, q.catKey, q.catQuery, q.err = "", "", "", "", "", ""
	q.amountH.Focus()
}

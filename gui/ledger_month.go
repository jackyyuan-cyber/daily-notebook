package gui

import (
	"fmt"
	"strings"
	"time"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The ledger by month (Ledger.tsx MonthList / MonthDetail / TxForm): the
// month's records grouped by day, narrowed by scope and category, and a page
// showing the month's stats (ledger_stats.go), a record's form, or a new one.

func init() {
	registerLedgerView(LedgerMonth, func(a *App) SectionView { return &monthView{a: a, stats: ledgerStats{day: -1}} })
}

// LedgerTripExpensePage, when the trips view sets it, shows a trip's bill in
// the month view's page (Trips.tsx TripExpenseEditor), as the month list
// opens one of its rows. Without it, the bill opens in the trips view.
var LedgerTripExpensePage func(a *App, c *ui.Context, txID, tripID string)

type monthView struct {
	a *App
	// form is the record being edited or added, for the TxID it was made for.
	form *txForm
	// scrollTo is the row the arrow keys moved to, to bring into view.
	scrollTo string
	stats    ledgerStats
}

// ListTitle is empty: the month switcher is the header (ListActions).
func (m *monthView) ListTitle() string { return "" }

func isCurrentMonth(month string) bool { return month == monthOf(today()) }

func (m *monthView) monthTrips() []store.TripTotal {
	a := m.a
	return Load(a, "ledger-month-trips:"+a.LedgerMonth, func() ([]store.TripTotal, error) {
		return a.Store.TripsInMonth(a.LedgerMonth)
	})
}

// scopeLabel names the scope when it is narrowed: 不含事项, or the trip's name.
func (m *monthView) scopeLabel() string {
	a := m.a
	switch a.LedgerScope {
	case "", "all":
		return ""
	case "daily":
		return "不含事项"
	}
	for _, t := range m.monthTrips() {
		if t.ID == a.LedgerScope {
			return t.Name
		}
	}
	return "事项"
}

var planeMenuIcon *mygo.MenuIcon

// ListActions is the header: ‹ month ›, 本月, the scope filter and 记一笔.
// The header folds as the list narrows: first 本月 goes (the month label
// still returns to this month), then the add button keeps only its +.
func (m *monthView) ListActions(c *ui.Context) {
	a := m.a
	p := a.P()
	cur := isCurrentMonth(a.LedgerMonth)
	glass := a.Layout() == LayoutGlass
	w := a.Prefs.ListW
	showNow := !cur && (w >= 290 && !glass || w >= 320)
	addLabel := w >= 244 && !(glass && w < 320) // the 18px month label needs the room
	tight := w < 244
	// ColHeader puts a spacer before the actions; this row takes the room.
	ui.Row(c).Grow(10000).MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
		nav := ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center)
		if tight {
			nav.Gap(0).Margin(0, 0, 0, -4)
		}
		nav.Children(func() {
			if a.IconBtn(c, "chevron-left", "上个月", CtlSm).Clicked() {
				a.SetLedgerMonth(store.AddMonths(a.LedgerMonth, -1))
			}
			size := float32(Fs)
			if glass && !tight {
				size = FsH3
			}
			b := ui.ButtonBase(c).Height(CtlSm).MinWidth(76).Padding(0, 4).Radius(RadiusSm).Label(store.MonthLabel(a.LedgerMonth))
			if !cur {
				b.Tooltip("回到本月")
				if b.Hovered() {
					b.Background(p.Hover)
				}
			}
			b.Children(func() {
				Money(Txt(c, store.MonthLabel(a.LedgerMonth), size, p.Text).FontWeight(600).NoWrap())
			})
			if b.Clicked() && !cur {
				a.SetLedgerMonth(monthOf(today()))
			}
			if a.IconBtn(c, "chevron-right", "下个月", CtlSm).Clicked() {
				a.SetLedgerMonth(store.AddMonths(a.LedgerMonth, 1))
			}
		})
		if showNow {
			b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Radius(Radius).Shrink(0)
			color := p.Text2
			if b.Hovered() {
				b.Background(p.Hover)
				color = p.Text
			}
			if b.Pressed() {
				b.Background(p.Active)
			}
			b.Children(func() { Txt(c, "本月", FsSm, color).FontWeight(500).NoWrap() })
			if b.Clicked() {
				a.SetLedgerMonth(monthOf(today()))
			}
		}
		ui.Spacer(c)
		m.scopeFilter(c)
		add := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Gap(4).Radius(Radius).Background(p.Accent).Shrink(0).
			Tooltip("记一笔  ⌘⇧L").Label("记一笔")
		if !addLabel {
			add.Width(CtlSm).Padding(0)
		}
		if add.Hovered() || add.Pressed() {
			add.Background(p.AccentHover)
		}
		add.Children(func() {
			ui.Icon(c, Icon("plus")).Size(14, 14).TextColor(p.AccentText)
			if addLabel {
				Txt(c, "记一笔", FsSm, p.AccentText).FontWeight(500).NoWrap()
			}
		})
		if add.Clicked() {
			a.QuickTxOpen = true
		}
	})
}

// scopeFilter is the filter button: 全部 / 不含事项 / one of the month's trips.
func (m *monthView) scopeFilter(c *ui.Context) {
	a := m.a
	on := m.scopeLabel() != ""
	b := a.IconBtnOn(c, "list-filter", "筛选：全部 / 不含事项 / 某个事项", CtlSm, on).Shrink(0)
	b.PopoverMenuButton(func(menu *ui.Menu) {
		if menu.Item("全部记录").Checked(a.LedgerScope == "all" || a.LedgerScope == "").Chosen() {
			a.LedgerScope = "all"
		}
		if menu.Item("不含事项").Checked(a.LedgerScope == "daily").Chosen() {
			a.LedgerScope = "daily"
		}
		trips := m.monthTrips()
		if len(trips) > 0 {
			menu.Separator()
		}
		if planeMenuIcon == nil {
			planeMenuIcon, _ = mygo.NewMenuIconSVG(Icon("plane"), true)
		}
		for _, t := range trips {
			it := menu.Item(t.Name).ID(t.ID)
			if planeMenuIcon != nil {
				it.Icon(planeMenuIcon)
			}
			if a.LedgerScope == t.ID {
				it.Checked(true)
			} else {
				it.Trailing(ledgerYuan0(t.Total))
			}
			if it.Chosen() {
				a.LedgerScope = t.ID
			}
		}
	}, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd, Panel: popIn})
}

// dayTotals are a day's (or any records') income and expense.
func dayTotals(txs []store.Transaction) (income, expense int64) {
	for _, t := range txs {
		if t.Type == "income" {
			income += t.Amount
		} else {
			expense += t.Amount
		}
	}
	return
}

func (m *monthView) transactions() []store.Transaction {
	a := m.a
	scope := a.ledgerTxScope()
	key := fmt.Sprintf("ledger-txs:%s:%v:%s", a.LedgerMonth, scope.Daily, scope.Trip)
	return Load(a, key, func() ([]store.Transaction, error) { return a.Store.ListTransactions(a.LedgerMonth, scope) })
}

func (m *monthView) List(c *ui.Context) {
	a := m.a
	p := a.P()
	all := m.transactions()
	// The stats table can narrow the list to one category.
	txs := all
	if a.LedgerCat != "" {
		txs = nil
		for _, t := range all {
			if categories.In(t.Category, a.LedgerCat) {
				txs = append(txs, t)
			}
		}
	}
	m.listKeys(c, txs)
	ui.Scroll(c.Key("ledger-month-list")).Grow(1).Padding(4, 4, 16, 4).Children(func() {
		ui.Column(c).AlignItems(ui.Stretch).Children(func() {
			// The totals live in the stats pane; this row brings it back. Its
			// box lines up with the switch above (8 in from the column).
			ui.Column(c).Padding(0, 4, 8, 4).AlignItems(ui.Stretch).Children(func() {
				ov := a.ListRow(c.Key("overview"), a.TxID == "", func() {
					ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(24, 24).Shrink(0).Radius(Radius).Background(p.Surface2).Center().Children(func() {
							ui.Icon(c, Icon("chart-column")).Size(14, 14).TextColor(p.Text2)
						})
						Txt(c, "概览", Fs, p.Text).FixedLineHeight(18).NoWrap()
					})
				}).Padding(8, 4).Label("概览")
				if ov.Clicked() {
					a.TxID = ""
				}
			})
			if label := m.scopeLabel(); label != "" {
				icon := ""
				if a.LedgerScope != "daily" {
					icon = "plane"
				}
				m.filterChip(c.Key("scope-chip"), func() {
					if icon != "" {
						ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(p.Text3)
					}
				}, label, func() { a.LedgerScope = "all" })
			}
			if a.LedgerCat != "" {
				m.filterChip(c.Key("cat-chip"), func() { a.CatIcon(c, a.LedgerCat, "xs", true) },
					categories.FullLabel(a.LedgerCat), func() { a.LedgerCat = "" })
			}
			for i := 0; i < len(txs); {
				j := i
				for j < len(txs) && txs[j].Date == txs[i].Date {
					j++
				}
				m.day(c, txs[i].Date, txs[i:j])
				i = j
			}
			if len(all) == 0 {
				a.Empty(c, "没有记录", nil)
			}
		})
	})
}

// filterChip is .filter-chip: an active filter, with its clear button.
func (m *monthView) filterChip(c *ui.Context, icon func(), label string, clear func()) {
	a := m.a
	p := a.P()
	ui.Row(c).Height(Ctl).Gap(6).Padding(0, 4, 0, 8).Margin(0, 0, 8, 0).Radius(Radius).Background(p.Selected).AlignItems(ui.Center).Children(func() {
		icon()
		Txt(c, label, FsSm, p.Text).SingleLine().MinWidth(0).Grow(1)
		if a.IconBtn(c, "x", "清除筛选", CtlSm).Clicked() {
			clear()
		}
	})
}

// day is a day's header (its date, its totals) and its records.
func (m *monthView) day(c *ui.Context, date string, items []store.Transaction) {
	a := m.a
	p := a.P()
	c = c.Key("day-" + date)
	income, expense := dayTotals(items)
	ui.Row(c).Padding(16, 8, 4, 8).Gap(8).AlignItems(ui.Baseline).Children(func() {
		Txt(c, store.FriendlyDate(date)+" · "+store.Weekday(date), FsSm, p.Text3).FontWeight(500).NoWrap().Shrink(0)
		ui.Spacer(c)
		ui.Row(c).Wrap().Justify(ui.End).MinWidth(0).GapX(10).Children(func() {
			if expense > 0 {
				Money(Txt(c, "支 "+store.FormatMoney(expense, false), FsSm, p.Text3).FontWeight(500).NoWrap())
			}
			if income > 0 {
				Money(Txt(c, "收 "+store.FormatMoney(income, false), FsSm, p.Text3).FontWeight(500).NoWrap())
			}
		})
	})
	for _, t := range items {
		m.txRow(c.Key(t.ID), t)
	}
}

// txRow is a record: its category, note, trip or 订阅 tag, and amount.
func (m *monthView) txRow(c *ui.Context, t store.Transaction) {
	a := m.a
	p := a.P()
	cat := categories.Get(t.Category)
	row := a.ListRow(c, t.ID == a.TxID, func() {
		ui.Row(c).Grow(1).Gap(8).AlignItems(ui.Center).Children(func() {
			a.CatIcon(c, t.Category, "md", false)
			ui.Row(c).Grow(1).MinWidth(0).Gap(8).AlignItems(ui.Baseline).Clip().Children(func() {
				Txt(c, cat.Label, Fs, p.Text).FixedLineHeight(18).NoWrap().Shrink(0)
				if t.Note != "" {
					Txt(c, t.Note, Fs, p.Text3).SingleLine().Grow(1).Basis(0).MinWidth(0)
				} else {
					ui.Spacer(c)
				}
				if t.TripName != nil {
					m.tag(c, *t.TripName, "事项："+*t.TripName+"（我的份额）")
				}
				if t.SubID != nil {
					tip := "订阅自动扣款"
					if t.SubName != nil && *t.SubName != "" {
						tip += "：" + *t.SubName
					}
					m.tag(c, "订阅", tip)
				}
			})
			sign, color := "-", p.Text
			if t.Type == "income" {
				sign, color = "+", p.Green
			}
			Money(Txt(c, sign+store.FormatMoney(t.Amount, false), Fs, color).FontWeight(500).NoWrap().Shrink(0))
		})
	}).Label(cat.Label)
	if m.scrollTo == t.ID {
		row.ScrollIntoView()
		m.scrollTo = ""
	}
	if row.Clicked() {
		a.TxID = t.ID
	}
}

// tag is .tx-trip: a record's trip or 订阅, a small bordered label.
func (m *monthView) tag(c *ui.Context, label, tip string) {
	p := m.a.P()
	ui.Row(c).Shrink(1).MinWidth(0).MaxWidth(76).Padding(0, 4).Radius(RadiusSm).Border(1, p.BorderStrong).Tooltip(tip).Children(func() {
		Txt(c, label, FsXs, p.Text3).FixedLineHeight(16).SingleLine().MinWidth(0)
	})
}

// listKeys are ↑ / ↓, which move through the records when nothing is being
// typed in and nothing is over the window.
func (m *monthView) listKeys(c *ui.Context, txs []store.Transaction) {
	a := m.a
	if len(txs) == 0 || c.FocusTakesText() || a.QuickTxOpen || a.SearchOpen || a.Settings != "" {
		return
	}
	down := c.Shortcut(0, ui.KeyDown)
	up := !down && c.Shortcut(0, ui.KeyUp)
	if !down && !up {
		return
	}
	i := -1
	for k, t := range txs {
		if t.ID == a.TxID {
			i = k
		}
	}
	if down {
		i = min(i+1, len(txs)-1)
	} else {
		i = max(i-1, 0)
	}
	a.TxID = txs[i].ID
	m.scrollTo = a.TxID
}

func (m *monthView) Page(c *ui.Context) {
	a := m.a
	switch a.TxID {
	case "":
		m.statsPage(c)
		return
	case "new":
		m.txForm(c, "", nil)
		return
	}
	id := a.TxID
	tx := Load(a, "ledger-tx:"+id, func() (*store.TransactionRow, error) { return a.Store.GetTransaction(id) })
	if tx == nil || tx.DeletedAt != nil {
		// Gone (deleted here or by sync): back to the stats.
		a.TxID = ""
		m.statsPage(c)
		return
	}
	if tx.TripID != nil && *tx.TripID != "" {
		if LedgerTripExpensePage != nil {
			LedgerTripExpensePage(a, c, tx.ID, *tx.TripID)
			return
		}
		a.TxID = ""
		a.showLedgerView(LedgerTrips)
		a.TripID, a.TripItem = *tx.TripID, &TripItem{Kind: "expense", ID: tx.ID}
		return
	}
	m.txForm(c, id, tx)
}

// txForm is the add / edit form's state.
type txForm struct {
	key     string
	typ     string
	amount  string // as typed; store.ParseMoney reads it
	cat     string
	note    string
	date    time.Time
	amountH ui.Handle
	focus   bool
}

// centsText is an amount as the form shows it: "12", "12.50".
func centsText(cents int64) string {
	if cents%100 == 0 {
		return fmt.Sprintf("%d", cents/100)
	}
	return fmt.Sprintf("%d.%02d", cents/100, cents%100)
}

func (m *monthView) formFor(id string, tx *store.TransactionRow) *txForm {
	a := m.a
	key := a.TxID
	if m.form != nil && m.form.key == key {
		return m.form
	}
	f := &txForm{key: key, typ: "expense", cat: "food", focus: true}
	day := today()
	if !isCurrentMonth(a.LedgerMonth) {
		day = a.LedgerMonth + "-01"
	}
	if tx != nil {
		f.typ, f.amount, f.cat, f.note, day = string(tx.Type), centsText(tx.Amount), tx.Category, tx.Note, tx.Date
	}
	f.date = store.ParseISODate(day)
	m.form = f
	return f
}

func (m *monthView) txForm(c *ui.Context, id string, tx *store.TransactionRow) {
	a := m.a
	p := a.P()
	f := m.formFor(id, tx)
	cents, ok := store.ParseMoney(f.amount)
	valid := ok && cents > 0
	save := func(again bool) {
		if !valid {
			f.amountH.Focus()
			return
		}
		date := store.ToISODate(f.date)
		in := store.TxInput{Type: store.TxType(f.typ), Amount: cents, Category: f.cat, Note: strings.TrimSpace(f.note), Date: date}
		if _, err := a.Store.SaveTransaction(in, id); err != nil {
			c.Toast("保存失败")
			return
		}
		if monthOf(date) != a.LedgerMonth {
			a.SetLedgerMonth(monthOf(date))
		}
		a.Changed()
		if again {
			kind := "支出"
			if f.typ == "income" {
				kind = "收入"
			}
			c.Toast("已记录" + kind + " " + store.Yuan(cents))
			f.amount, f.note = "", ""
			f.amountH.Focus()
		} else {
			a.TxID = ""
		}
	}

	a.ledgerPageHeader(c, func() {
		title := "记一笔"
		if id != "" {
			title = "编辑记录"
		}
		a.ledgerPageTitle(c, title)
		ui.Spacer(c)
		if id != "" {
			if a.IconBtn(c, "trash-2", "删除", CtlSm).Clicked() {
				if err := a.Store.DeleteTransaction(id); err == nil {
					a.TxID = ""
					a.Changed()
					c.ToastAction("已删除记录", "撤销", func() {
						if a.Store.RestoreTransaction(id) == nil {
							a.Update(func() { a.Changed() })
						}
					})
				}
			}
		}
		if a.IconBtn(c, "x", "关闭", CtlSm).Clicked() {
			a.TxID = ""
		}
	})
	ui.Scroll(c.Key("tx-form-" + f.key)).Grow(1).Children(func() {
		ui.Row(c).Justify(ui.Center).Children(func() {
			form := ui.Column(c).Grow(1).MaxWidth(560).Padding(32, 48, 24, 48).AlignItems(ui.Stretch)
			form.Children(func() {
				if tx != nil && tx.SubID != nil && *tx.SubID != "" {
					sub := *tx.SubID
					ui.Row(c).Margin(0, 0, 16, 0).AlignItems(ui.Baseline).Wrap().Children(func() {
						Txt(c, "订阅自动记的扣款，改动只影响这一笔 · ", FsSm, p.Text3)
						l := ui.ButtonBase(c).Radius(RadiusSm)
						l.Children(func() {
							t := Txt(c, "查看订阅", FsSm, p.Accent).FontWeight(500)
							if l.Hovered() {
								t.Underline()
							}
						})
						if l.Clicked() {
							a.showLedgerView(LedgerSubs)
							a.OpenSub(sub, false)
						}
					})
				}
				m.typeTabs(c, f)
				m.amountLine(c, f)
				ledgerLabel(a, c, "分类")
				a.CatPicker(c, f.typ, &f.cat)
				ui.Grid(c).ColumnTracks(ui.Fixed(160), ui.Fr(1)).GapX(12).Margin(16, 0, 0, 0).Children(func() {
					ui.Column(c).AlignItems(ui.Stretch).Children(func() {
						ledgerLabel(a, c, "日期")
						ui.DateInput(c, &f.date).Height(CtlLg).Label("日期")
					})
					ui.Column(c).AlignItems(ui.Stretch).MinWidth(0).Children(func() {
						ledgerLabel(a, c, "备注")
						if ui.TextInput(c, &f.note).Placeholder("比如：和朋友吃火锅").Height(CtlLg).Label("备注").Submitted() {
							save(false)
						}
					})
				})
				ui.Row(c).Gap(8).Margin(24, 0, 0, 0).Children(func() {
					s := a.PrimaryBtn(c, "保存", "").Disabled(!valid)
					if !valid {
						s.Opacity(0.5)
					}
					if s.Clicked() {
						save(false)
					}
					if id == "" {
						b := a.Btn(c, "保存并继续", "").Disabled(!valid)
						if !valid {
							b.Opacity(0.5)
						}
						if b.Clicked() {
							save(true)
						}
					}
				})
			})
			// Enter in any field saves, as the form's submit did.
			if form.Shortcut(0, ui.KeyEnter) {
				save(false)
			}
		})
	})
}

// ledgerLabel is .label: a form field's name over it.
func ledgerLabel(a *App, c *ui.Context, s string) ui.Element {
	return Txt(c, s, FsSm, a.P().Text2).FontWeight(500).Margin(0, 0, 6, 0)
}

// typeTabs are 支出 / 收入 (.tabs): text with an underline under the current one.
func (m *monthView) typeTabs(c *ui.Context, f *txForm) {
	a := m.a
	p := a.P()
	ui.Row(c).Gap(16).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		for _, o := range []struct{ v, label string }{{"expense", "支出"}, {"income", "收入"}} {
			on := f.typ == o.v
			b := ui.ButtonBase(c.Key(o.v)).Height(32).Role(ui.RoleTab)
			color := p.Text3
			if on || b.Hovered() {
				color = p.Text
			}
			b.Children(func() {
				t := Txt(c, o.label, Fs, color).NoWrap()
				if on {
					t.FontWeight(500)
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(-1).Height(2).Radius(1).Background(p.Text)
				}
			})
			if b.Clicked() && !on {
				f.typ = o.v
				if !categories.OfType(f.cat, o.v) {
					f.cat = categories.Of(o.v)[0].Key
				}
			}
		}
	})
}

// amountLine is .amount-input: ¥ and the amount, ruled under, the rule in
// the accent while it has the focus.
func (m *monthView) amountLine(c *ui.Context, f *txForm) {
	a := m.a
	p := a.P()
	line := ui.Row(c).Gap(6).AlignItems(ui.Baseline).Margin(20, 0, 24, 0).Padding(0, 0, 8, 0).BorderWidth(0, 0, 1, 0)
	line.Children(func() {
		Txt(c, "¥", FsH2, p.Text3)
		in := ui.TextInputBase(c.Key("amount-"+f.key), &f.amount).Grow(1).MinWidth(0).Bind(&f.amountH).Label("金额").
			Placeholder("0.00").PlaceholderColor(p.Text4).FontSize(FsH1).FontWeight(600).TextColor(p.Text)
		Money(in)
		if f.focus {
			f.focus = false
			f.amountH.Focus()
		}
	})
	if line.FocusWithin() {
		line.BorderColor(p.Accent)
	} else {
		line.BorderColor(p.BorderStrong)
	}
}

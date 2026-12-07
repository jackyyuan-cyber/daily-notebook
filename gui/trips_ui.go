package gui

import (
	"fmt"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The pieces the ledger's trip and subscription pages share, as
// ledger-stats.css draws them: the page header (.ledger-head), the figures
// strip (.lg-sum), section heads (.lg-sec), data tables (.dtab), the budget
// meter, and the form page with its labels, hints, chips and amount field.

// trHead is a ledger page's header: an optional leading tile, the title,
// its metadata (.lg-count) and the actions on the right, 24pt controls.
func (a *App) trHead(c *ui.Context, lead func(), title, count string, actions func()) {
	p := a.P()
	a.PageHeader(c, func() {
		if lead != nil {
			lead()
		}
		a.PageTitle(c, title)
		if count != "" {
			Money(Txt(c, count, FsSm, p.Text3)).SingleLine().MinWidth(0).Shrink(100)
		}
		ui.Spacer(c)
		if actions != nil {
			actions()
		}
	})
}

// trBtn is .btn.sm (and .btn.primary.sm): 24pt, 12px text, a 13px icon.
func (a *App) trBtn(c *ui.Context, label, icon string, primary bool) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Gap(4).Radius(Radius).Shrink(0)
	bg, fg, ic := p.BgMain, p.Text, p.Text2
	if primary {
		bg, fg, ic = p.Accent, p.AccentText, p.AccentText
		if b.Hovered() || b.Pressed() {
			bg = p.AccentHover
		}
	} else {
		b.Border(1, p.BorderStrong)
		if b.Hovered() {
			bg = mix(p.BgMain, p.Text, 0.96)
		}
	}
	if b.IsDisabled() {
		b.Opacity(0.5)
	}
	b.Background(bg).Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(ic)
		}
		Txt(c, label, FsSm, fg).FontWeight(500).NoWrap()
	})
	return b
}

// trSumCell is one figure of a page's head: a label, the value, and a
// small note.
type trSumCell struct {
	K, V, Small string
	Neg         bool
}

// trSum heads a page as the month's overview does: the first figure large,
// with its note under it, and the rest smaller at the right (under it when
// the page is narrow). width is the page's.
func (a *App) trSum(c *ui.Context, width float32, cells []trSumCell) {
	p := a.P()
	if len(cells) == 0 {
		return
	}
	hero, rest := cells[0], cells[1:]
	// Up to three beside it; more go in a row under it.
	var row ui.Element
	if (width <= 0 || width >= 640) && len(rest) <= 3 {
		row = ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.End).Gap(24)
	} else {
		row = ui.Column(c).AlignItems(ui.Start).Gap(20)
	}
	row.Children(func() {
		ui.Column(c).MinWidth(0).AlignItems(ui.Start).Children(func() {
			Txt(c, hero.K, Fs, p.Text2).NoWrap()
			color := p.Text
			if hero.Neg {
				color = p.Red
			}
			bigFigure(c, hero.V, color).Margin(2, 0, 0, 0)
			if hero.Small != "" {
				Money(Txt(c, hero.Small, Fs, p.Text2)).SingleLine().MinWidth(0).Margin(4, 0, 0, 0)
			}
		})
		if len(rest) == 0 {
			return
		}
		ui.Row(c).Wrap().Gap(32).Padding(0, 0, 6, 0).Children(func() {
			for i, s := range rest {
				ui.Column(c.Key(i)).Gap(2).Children(func() {
					Txt(c, s.K, FsSm, p.Text3).NoWrap()
					ui.Row(c).Gap(6).AlignItems(ui.Baseline).Children(func() {
						color := p.Text
						if s.Neg {
							color = p.Red
						}
						Money(Txt(c, s.V, FsLg, color)).FontWeight(500).NoWrap()
						if s.Small != "" {
							Money(Txt(c, s.Small, FsSm, p.Text3)).NoWrap()
						}
					})
				})
			}
		})
	})
}

// bigFigure is a figure in large type, as bigMoney: the whole part large,
// what comes before it (¥, $) and after it (.50, / 月, 円) smaller.
func bigFigure(c *ui.Context, s string, color ui.Color) ui.Element {
	i := strings.IndexAny(s, "0123456789")
	if i < 0 {
		i = 0
	}
	j := i
	for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ',') {
		j++
	}
	pre, whole, post := strings.TrimSpace(s[:i]), s[i:j], s[j:]
	if whole == "" {
		whole, post = s, ""
	}
	return ui.Row(c).AlignItems(ui.Baseline).Children(func() {
		if pre != "" {
			Txt(c, pre, FsH2, color).FontWeight(500).Margin(0, 2, 0, 0).NoWrap()
		}
		Money(Txt(c, whole, 40, color).FontWeight(600).FixedLineHeight(48).LetterSpacing(-0.6).NoWrap())
		if post != "" {
			Money(Txt(c, post, FsH2, color).FontWeight(500).NoWrap())
		}
	})
}

// trSec is a section's head: its name, and a note at its right.
func (a *App) trSec(c *ui.Context, title, note string) {
	p := a.P()
	ui.Row(c).Padding(32, 4, 8, 4).Gap(8).AlignItems(ui.Baseline).Children(func() {
		Txt(c, title, FsLg, p.Text).FontWeight(600).NoWrap().Shrink(0).Grow(1)
		if note != "" {
			Money(Txt(c, note, FsSm, p.Text3)).SingleLine().MinWidth(0)
		}
	})
}

// trCard holds a section's table: a soft fill, rounded, its rows inset.
func (a *App) trCard(c *ui.Context, body func()) ui.Element {
	return ui.Column(c).Padding(4).Radius(RadiusLg).Background(a.P().Surface2).AlignItems(ui.Stretch).Children(body)
}

// trPage is the column a ledger page's figures and sections stand in,
// 40pt from the page's sides (24 when narrow).
func (a *App) trPage(c *ui.Context, width float32, body func()) {
	pad := float32(40)
	if width > 0 && width < 720 {
		pad = 24
	}
	ui.Column(c).FillWidth().Padding(24, pad, 32, pad).AlignItems(ui.Stretch).Children(body)
}

// trCol is a column of a .dtab: its head, its width (0 takes the room
// left) and whether it is right-aligned.
type trCol struct {
	Title string
	W     float32
	Right bool
}

// trCells lays out one row's cells by the columns, 12pt in and at the
// table's edges (8 when the page is narrow).
func trCells(c *ui.Context, cols []trCol, narrow bool, cells []func()) {
	pad, edge := float32(12), float32(12)
	if narrow {
		pad, edge = 8, 8
	}
	for i, col := range cols {
		l, r := pad, pad
		if i == 0 {
			l = edge
		}
		if i == len(cols)-1 {
			r = edge
		}
		cell := ui.Row(c.Key(i)).Padding(0, r, 0, l).AlignItems(ui.Center).MinWidth(0).Gap(8)
		if col.W > 0 {
			cell.Width(col.W + l + r).Shrink(0)
		} else {
			cell.Grow(1).Shrink(1)
		}
		if col.Right {
			cell.Justify(ui.End)
		}
		cell.Children(func() {
			if i < len(cells) && cells[i] != nil {
				cells[i]()
			}
		})
	}
}

// trTabHead is a table's head row, in a trCard.
func (a *App) trTabHead(c *ui.Context, cols []trCol, narrow bool) {
	p := a.P()
	cells := make([]func(), len(cols))
	for i, col := range cols {
		t := col.Title
		cells[i] = func() { Txt(c, t, FsSm, p.Text3).NoWrap() }
	}
	ui.Row(c).Height(32).AlignItems(ui.Stretch).Children(func() {
		trCells(c, cols, narrow, cells)
	})
}

// trTabRow is a row of a table in a trCard; hv rows highlight under the
// pointer and take clicks (Clicked on the returned element).
func (a *App) trTabRow(c *ui.Context, cols []trCol, narrow, hv bool, cells ...func()) ui.Element {
	p := a.P()
	var row ui.Element
	if hv {
		row = ui.ButtonBase(c).Justify(ui.Start)
		a.fadeHover(row)
		if row.Hovered() {
			row.Background(p.Text.Alpha(0.05))
		}
	} else {
		row = ui.Row(c)
	}
	row.Height(40).Radius(Radius).AlignItems(ui.Stretch).Children(func() {
		trCells(c, cols, narrow, cells)
	})
	return row
}

// trCellText is a table cell's text: Text, or Text3 when dim.
func (a *App) trCellText(c *ui.Context, s string, dim bool) ui.Element {
	p := a.P()
	color := p.Text
	if dim {
		color = p.Text3
	}
	return Txt(c, s, Fs, color).SingleLine().MinWidth(0)
}

// trCellNum is a figure in a cell: tabular digits, in color.
func (a *App) trCellNum(c *ui.Context, s string, color ui.Color) ui.Element {
	return Money(Txt(c, s, Fs, color)).NoWrap()
}

// trCellAmount is an amount, with its foreign original dimmed before it.
func (a *App) trCellAmount(c *ui.Context, orig, cny string, color ui.Color) {
	p := a.P()
	if orig != "" {
		Money(Txt(c, orig, Fs, p.Text3)).NoWrap()
	}
	Money(Txt(c, cny, Fs, color)).NoWrap()
}

// meter is spent against the budget, with a tick where the plan ends;
// thin in list rows.
func (a *App) trMeter(c *ui.Context, value, plan, max int64, thin bool) {
	p := a.P()
	pct := func(v int64) float32 {
		return float32(min(100, float64(v)/float64(trMax(max, 1))*100))
	}
	h, r := float32(6), float32(3)
	if !thin {
		h, r = 8, 4
	}
	bar := ui.Box(c).FillWidth().Height(h).Radius(r).Background(p.Text.Alpha(0.07))
	if thin {
		h = 3
		bar.Height(h).Background(p.Surface2)
	}
	bar.Children(func() {
		fill := p.Accent
		if value > max {
			fill = p.Red
		}
		ui.Box(c).Absolute().Top(0).Bottom(0).Left(0).WidthPercent(pct(value)).Radius(r).Background(fill)
		if plan > 0 {
			tick, out := float32(1.5), float32(3)
			if thin {
				tick, out = 1, 2
			}
			ui.Box(c).Absolute().Top(-out).Bottom(-out).LeftPercent(pct(plan)).Width(tick).Margin(0, 0, 0, -1).
				Background(p.Text2).Tooltip("计划 " + store.Yuan(plan))
		}
	})
}

func trMax(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

// trFormPage is a form in the page (FormPage): its title, delete and close
// in the header, Escape closing it, and the form in a scroll, maxW wide.
func (a *App) trFormPage(c *ui.Context, title string, maxW float32, onClose, onDelete func(), body func()) {
	if a.trNoOverlay() && c.Shortcut(0, ui.KeyEscape) {
		onClose()
		return
	}
	a.trHead(c, nil, title, "", func() {
		if onDelete != nil && a.IconBtn(c, "trash-2", "删除", Ctl).Clicked() {
			onDelete()
		}
		if a.IconBtn(c, "x", "关闭  esc", Ctl).Clicked() {
			onClose()
		}
	})
	ui.Scroll(c).Grow(1).MinHeight(0).Children(func() {
		// .doc: 32 48 24 around a centered column.
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(32, 48, 24, 48).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(maxW).AlignItems(ui.Stretch).Children(body)
		})
	})
}

// trNoOverlay reports whether nothing (a dialog, the palette) is over the
// layout, so keys are the page's.
func (a *App) trNoOverlay() bool {
	return !a.SearchOpen && a.Settings == "" && !a.QuickTxOpen && a.ShareNoteID == ""
}

// trLabel is a form's .label: 12/500 in Text2, 16pt above it (top: the first).
func (a *App) trLabel(c *ui.Context, s string, top bool) ui.Element {
	t := Txt(c, s, FsSm, a.P().Text2).FontWeight(500).Margin(16, 0, 6, 0)
	if top {
		t.Margin(0, 0, 6, 0)
	}
	return t
}

// trHint is the small line under a field, red when neg.
func (a *App) trHint(c *ui.Context, s string, neg bool) ui.Element {
	color := a.P().Text3
	if neg {
		color = a.P().Red
	}
	return Money(Txt(c, s, FsSm, color)).Margin(4, 0, 0, 0)
}

// field is a text input in a form: 32pt.
func (a *App) trField(c *ui.Context, v *string, label, placeholder string) ui.Element {
	return ui.TextInput(c, v).Placeholder(placeholder).Label(label).Height(CtlLg).FillWidth()
}

// trForm2 is two fields side by side (.form-2).
func (a *App) trForm2(c *ui.Context, left, right func()) {
	ui.Grid(c).Columns(2).GapX(12).FillWidth().AlignItems(ui.Start).Children(func() {
		ui.Column(c.Key("l")).MinWidth(0).AlignItems(ui.Stretch).Children(left)
		ui.Column(c.Key("r")).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			if right != nil {
				right()
			}
		})
	})
}

// chip is a borderless button on a soft fill, accent-tinted when chosen;
// build its content in children.
func (a *App) trChip(c *ui.Context, on bool, h float32, children func()) ui.Element {
	p := a.P()
	t := a.macTone()
	b := ui.ButtonBase(c).Height(h).Padding(0, 12).Gap(4).Radius(Radius).Background(t.Field).Shrink(0)
	a.fadeHover(b)
	switch {
	case on:
		b.Background(p.AccentSoft)
	case b.Hovered():
		b.Background(t.Sel)
	}
	b.Children(children)
	return b
}

// trChipText is a chip's label in its state's color.
func (a *App) trChipText(c *ui.Context, s string, on bool, size float32) ui.Element {
	p := a.P()
	if on {
		return Txt(c, s, size, p.Accent).FontWeight(500).NoWrap()
	}
	return Txt(c, s, size, p.Text2).NoWrap()
}

// trLink is .link-btn: accent text, underlined under the pointer.
func (a *App) trLink(c *ui.Context, s string, size float32) ui.Element {
	b := ui.ButtonBase(c).Radius(RadiusSm).Shrink(0)
	b.Children(func() {
		t := Txt(c, s, size, a.P().Accent).FontWeight(500).NoWrap()
		if b.Hovered() {
			t.Underline()
		}
	})
	return b
}

// trAmountInput is .amount-input: the currency's symbol and the amount in
// 28pt over a rule, with its value in CNY after it for a foreign currency.
func (a *App) trAmountInput(c *ui.Context, cur string, v *string, rate float64, margin [2]float32) ui.Element {
	p := a.P()
	sym := "¥"
	if cur != "" {
		sym = trTrim(store.CurrencyOf(cur).Symbol)
	}
	ph := "0.00"
	if cur != "" && store.CurrencyOf(cur).Whole {
		ph = "0"
	}
	wrap := ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Padding(0, 0, 8, 0).Margin(margin[0], 0, margin[1], 0).
		BorderWidth(0, 0, 1, 0).BorderColor(p.BorderStrong)
	if wrap.FocusWithin() {
		wrap.BorderColor(p.Accent)
	}
	var in ui.Element
	wrap.Children(func() {
		Txt(c, sym, FsH2, p.Text3).NoWrap().Shrink(0)
		in = ui.TextInputBase(c, v).Placeholder(ph).FontSize(FsH1).FontWeight(600).FontFeatures("tnum").LetterSpacing(-0.28).
			Grow(1).MinWidth(0).Keyboard(ui.KeyboardDecimal).Label("金额")
		if cents, ok := store.ParseMoney(*v); cur != "" && ok && cents > 0 {
			Money(Txt(c, "≈ "+store.Yuan(store.ToCny(cents, cur, rate)), Fs, p.Text3)).NoWrap().Shrink(0)
		}
	})
	return in
}

func trTrim(s string) string {
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
	}
	return s
}

// trAmountText is an amount's text for an input: 1250 → "12.5" (amountText).
func trAmountText(v int64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	s := fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// trCents reads an amount typed or kept by an input; false when it is
// not one (empty included).
func trCents(s string) (int64, bool) {
	if trTrim(s) == "" {
		return 0, false
	}
	return store.ParseMoney(s)
}

// trDate is the app's DateInput: a date, or with clearable an empty
// value showing placeholder until one is picked. v is YYYY-MM-DD or "".
func (a *App) trDate(c *ui.Context, v *string, clearable bool, placeholder string) bool {
	p := a.P()
	st := Local(a, fmt.Sprintf("date-%p", v), func() *trDateState { return &trDateState{} })
	changed := false
	if *v == "" {
		b := ui.ButtonBase(c).Height(CtlLg).FillWidth().Padding(0, 8).Gap(8).Radius(Radius).Border(1, p.BorderStrong).Background(p.BgMain).Justify(ui.Start)
		if b.Hovered() {
			b.Background(mix(p.BgMain, p.Text, 0.97))
		}
		b.Children(func() {
			ui.Icon(c, Icon("calendar-days")).Size(14, 14).TextColor(p.Text3)
			Txt(c, placeholder, Fs, p.Text3)
		})
		if b.Clicked() {
			*v = today()
			changed = true
		}
		return changed
	}
	if st.iso != *v {
		st.iso, st.t = *v, store.ParseISODate(*v)
	}
	ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
		if ui.DateInput(c, &st.t).Height(CtlLg).Grow(1).MinWidth(0).Changed() {
			st.iso = store.ToISODate(st.t)
			*v = st.iso
			changed = true
		}
		if clearable && a.IconBtn(c, "x", "清除日期", CtlSm).Clicked() {
			*v, st.iso = "", ""
			changed = true
		}
	})
	return changed
}

type trDateState struct {
	iso string
	t   time.Time
}

// md is "12月20日".
func trMD(d string) string {
	if len(d) < 10 {
		return d
	}
	return fmt.Sprintf("%d月%d日", trAtoi(d[5:7]), trAtoi(d[8:10]))
}

func trAtoi(s string) int {
	n := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			n = n*10 + int(r-'0')
		}
	}
	return n
}

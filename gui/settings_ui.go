package gui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The pieces the settings and share dialogs are made of, as settings.css
// and controls.css drew them: the dialog's shell, rows of settings, notes,
// errors, cards of facts, fields, buttons and steps.

// stx builds a dialog's content: the app and the frame's context.
type stx struct {
	a *App
	c *ui.Context
	p *Palette
}

func (a *App) stx(c *ui.Context) stx { return stx{a, c, a.P()} }

// modal is .overlay with a .modal in it: the dimmed window, the panel 12vh
// from the top. It returns false in the frame Escape or a click outside
// closed it.
func (s stx) modal(key string, w, h float32, label string, body func()) bool {
	p := s.p
	open := true
	ww, wh := s.c.Size()
	dim := ui.RGBA(10, 10, 12, 0.2)
	if p.Dark {
		dim = ui.RGBA(0, 0, 0, 0.5)
	}
	ui.DialogBase(s.c.Key(key), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(dim).Justify(ui.Start).Padding(wh*0.12, 0, 0, 0)
		panel.Width(min(w, ww-48)).Radius(RadiusLg).Background(p.BgMain).Border(1, p.BorderStrong).
			Clip().AlignItems(ui.Stretch).Label(label)
		if h > 0 {
			panel.Height(min(h, wh*0.8))
		} else {
			panel.MaxHeight(wh * 0.8)
		}
		p.ShadowLg.Apply(panel)
		s.a.overlayIn(s.c, backdrop, panel)
		body()
	})
	return open
}

// modalHead is .modal-head: the title and the close button.
func (s stx) modalHead(title string, close func()) {
	p := s.p
	ui.Row(s.c).Height(48).Shrink(0).Gap(8).Padding(0, 12, 0, 20).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		Txt(s.c, title, FsMd, p.Text).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
		if s.a.IconBtn(s.c, "x", "关闭  esc", Ctl).Clicked() {
			close()
		}
	})
}

// body is .modal-body: the padded column of a page.
func (s stx) body(fn func()) ui.Element {
	return ui.Column(s.c).Padding(16, 20, 20, 20).AlignItems(ui.Stretch).Children(fn)
}

// group is .settings-group, a heading over rows.
func (s stx) group(label string, first bool) {
	t := Txt(s.c, label, FsSm, s.p.Text3).FontWeight(500)
	if first {
		t.Margin(0, 0, 4, 0)
	} else {
		t.Margin(24, 0, 4, 0)
	}
}

// row is .settings-row: the label and a short note on the left, the control
// on the right. first is the row atop a body, which sits on its padding.
func (s stx) row(label string, first bool, hint func(), control func()) {
	p := s.p
	r := ui.Row(s.c).Gap(16).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	if first {
		r.MinHeight(40).Padding(0, 0, 12, 0)
	} else {
		r.MinHeight(52).Padding(12, 0)
	}
	r.Children(func() {
		ui.Column(s.c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Stretch).Children(func() {
			Txt(s.c, label, Fs, p.Text)
			if hint != nil {
				hint()
			}
		})
		ui.Row(s.c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(control)
	})
}

// rowHint is .settings-row-hint.
func (s stx) rowHint(text string) ui.Element {
	return Txt(s.c, text, FsSm, s.p.Text3).LineHeight(1.5)
}

// hint is .hint, a note in Text3; spans may set Weight 500 (b, in Text2)
// or Font mono (code).
func (s stx) hint(text string) ui.Element {
	return Txt(s.c, text, FsSm, s.p.Text3).LineHeight(1.6).Margin(8, 0, 0, 0)
}

func (s stx) hintSpans(spans ...ui.Span) ui.Element {
	return ui.RichText(s.c, spans...).FontSize(FsSm).TextColor(s.p.Text3).LineHeight(1.6).Margin(8, 0, 0, 0)
}

func (s stx) bold(text string) ui.Span {
	return ui.Span{Text: text, Weight: 500, Color: s.p.Text2}
}

func (s stx) code(text string) ui.Span {
	return ui.Span{Text: text, Font: "SF Mono", Size: FsXs, Color: s.p.Text2}
}

// hintError is .hint.error, under a field.
func (s stx) hintError(text string) ui.Element {
	return Txt(s.c, text, FsSm, s.p.Red).LineHeight(1.6)
}

// formError is .form-error: the message, its lines, and a note in Text2.
func (s stx) formError(msg string, lines []string, note string) {
	p := s.p
	ui.Column(s.c).Margin(12, 0, 0, 0).Padding(8, 12).Radius(Radius).Border(1, p.Red.Alpha(0.4)).
		AlignItems(ui.Stretch).Selectable().Children(func() {
		if msg != "" {
			Txt(s.c, msg, Fs, p.Red)
		}
		for _, l := range lines {
			Txt(s.c, "· "+l, Fs, p.Red)
		}
		if note != "" {
			Txt(s.c, note, Fs, p.Text2).Margin(6, 0, 0, 0)
		}
	})
}

// notice is .notice.ok or .notice.warn: an icon and a line of text, which
// may end in a link button.
func (s stx) notice(warn, first bool, icon string, text string, link string, onLink func()) {
	p := s.p
	tone, bg := p.Green, p.Green.Alpha(0.10)
	if warn {
		tone, bg = p.Amber, p.Amber.Alpha(0.12)
	}
	r := ui.Row(s.c).Gap(8).AlignItems(ui.Start).Padding(8, 12).Radius(Radius).Background(bg)
	if first {
		r.Margin(0, 0, 16, 0)
	} else {
		r.Margin(16, 0, 0, 0)
	}
	r.Children(func() {
		ui.Icon(s.c, Icon(icon)).Size(14, 14).TextColor(tone).Margin(2, 0, 0, 0).Shrink(0)
		ui.RichText(s.c).FontSize(Fs).LineHeight(1.5).TextColor(p.Text).Grow(1).MinWidth(0).Children(func() {
			ui.Text(s.c, text)
			if link != "" {
				l := ui.Text(s.c, "  "+link).TextColor(p.Accent).FontWeight(500).Cursor(ui.CursorPointer)
				if l.Hovered() {
					l.Underline()
				}
				if l.Clicked() && onLink != nil {
					onLink()
				}
			}
		})
	})
}

// card is .sync-card: rows of a key and a value, between hairlines.
func (s stx) card(first bool, rows func()) {
	col := ui.Column(s.c).AlignItems(ui.Stretch).BorderWidth(1, 0, 0, 0).BorderColor(s.p.Border)
	if !first {
		col.Margin(12, 0, 0, 0)
	}
	col.Children(rows)
}

// cardRow is .sync-card-row; v builds the value.
func (s stx) cardRow(k string, v func()) {
	p := s.p
	ui.Row(s.c).Gap(12).Padding(8, 0).AlignItems(ui.Start).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		Txt(s.c, k, Fs, p.Text3).Width(64).Shrink(0)
		ui.Row(s.c).Grow(1).MinWidth(0).Gap(6).AlignItems(ui.Center).Selectable().Children(v)
	})
}

func (s stx) cardText(k, v string) {
	s.cardRow(k, func() { Txt(s.c, v, Fs, s.p.Text).Grow(1).MinWidth(0) })
}

// actions is .modal-actions: aside on the left (断开, 更换链接), then the rest
// at the right, the primary last.
func (s stx) actions(aside func(), rest func()) {
	ui.Row(s.c).Margin(24, 0, 0, 0).Gap(8).AlignItems(ui.Center).Children(func() {
		if aside != nil {
			aside()
		}
		ui.Spacer(s.c)
		if rest != nil {
			rest()
		}
	})
}

// Button kinds of controls.css.
const (
	btnPlain   = iota // .btn
	btnPrimary        // .btn.primary
	btnGhost          // .btn.ghost
	btnDanger         // .btn.ghost.danger: red text, no border
	btnFill           // .btn.primary.danger-fill: filled red
)

// btnOpt is a button's look beyond its kind.
type btnOpt struct {
	kind     int
	small    bool // .sm, 24 high
	disabled bool
	spin     bool // a spinner in place of the icon
	tip      string
	square   bool // .square: icon only, as tall as a field beside it
}

// button is .btn with its variants; it reports clicks only while enabled.
func (s stx) button(label, icon string, o btnOpt) bool {
	p := s.p
	h, pad, gap, fs, glyph := float32(Ctl), float32(12), float32(6), float32(Fs), float32(14)
	if o.small {
		h, pad, gap, fs, glyph = CtlSm, 8, 4, FsSm, 13
	}
	b := ui.ButtonBase(s.c).Height(h).Padding(0, pad).Gap(gap).Radius(Radius).Disabled(o.disabled)
	if o.square {
		h = CtlLg
		b.Height(h)
	}
	if label == "" {
		b.Width(h).Padding(0)
	}
	if o.tip != "" {
		b.Tooltip(o.tip)
	}
	if label == "" && o.tip != "" {
		b.Label(o.tip)
	}
	fg := p.Text
	hot := !o.disabled && (b.Hovered() || b.Pressed())
	switch o.kind {
	case btnPrimary:
		b.Background(p.Accent).Border(1, p.Accent)
		fg = p.AccentText
		if hot {
			b.Background(p.AccentHover).Border(1, p.AccentHover)
		}
	case btnFill:
		b.Background(p.Red).Border(1, p.Red)
		fg = ui.Hex("#ffffff")
	case btnGhost, btnDanger:
		fg = p.Text2
		if o.kind == btnDanger {
			fg = p.Red
		}
		if hot {
			b.Background(p.Hover)
			if o.kind == btnGhost {
				fg = p.Text
			}
		}
	default:
		b.Background(p.BgMain).Border(1, p.BorderStrong)
		if b.Pressed() {
			b.Background(p.Active)
		} else if hot {
			b.Background(p.Hover)
		}
	}
	b.Children(func() {
		switch {
		case o.spin:
			ui.Spinner(s.c).Size(glyph, glyph).TextColor(fg)
		case icon != "":
			ui.Icon(s.c, Icon(icon)).Size(glyph, glyph).TextColor(fg)
		}
		if label != "" {
			Txt(s.c, label, fs, fg).FontWeight(500).NoWrap()
		}
	})
	return b.Clicked() && !o.disabled
}

// linkBtn is .link-btn: accent text that acts.
func (s stx) linkBtn(label string, disabled bool) bool {
	p := s.p
	b := ui.ButtonBase(s.c).Radius(RadiusSm).Disabled(disabled)
	b.Children(func() {
		l := Txt(s.c, label, FsSm, p.Accent).FontWeight(500).NoWrap()
		if b.Hovered() && !disabled {
			l.Underline()
		}
	})
	return b.Clicked() && !disabled
}

// label is .label over a field, with an optional .opt note.
func (s stx) label(text, opt string) {
	p := s.p
	ui.RichText(s.c, ui.Span{Text: text}).FontSize(FsSm).FontWeight(500).TextColor(p.Text2).Margin(0, 0, 6, 0).Children(func() {
		if opt != "" {
			Txt(s.c, " "+opt, FsSm, p.Text3).FontWeight(400)
		}
	})
}

// fieldOpt is a field's look and behavior.
type fieldOpt struct {
	mono, password, autoFocus, readOnly bool
	placeholder                         string
	label                               string
}

// field is .field: a 32 high text input with the accent ring on focus.
func (s stx) field(value *string, o fieldOpt) ui.Element {
	p := s.p
	in := ui.TextInputBase(s.c, value).FillWidth().Height(CtlLg).Padding(0, 8).Radius(Radius).
		Border(1, p.BorderStrong).Background(p.BgMain).FontSize(Fs).TextColor(p.Text).FocusRing(false)
	if o.mono {
		in.Font("SF Mono").FontSize(FsSm)
	}
	if o.placeholder != "" {
		in.Placeholder(o.placeholder).PlaceholderColor(p.Text4)
	}
	if o.password {
		in.Password()
	}
	if o.autoFocus {
		in.AutoFocus()
	}
	if o.readOnly {
		in.ReadOnly(true)
	}
	if o.label != "" {
		in.Label(o.label)
	}
	if in.Focused() {
		in.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
	}
	return in
}

// suggestField is .field with options below it: all of them on a click or
// Down, those matching while the person types. The text may be anything;
// an option is a way to write it.
func (s stx) suggestField(key string, value *string, options []string, o fieldOpt) ui.Element {
	c, p := s.c, s.p
	cb := ui.ComboboxBase(c.Key(key), value)
	in := cb.Input.FillWidth().Height(CtlLg).Padding(0, 8).Radius(Radius).
		Border(1, p.BorderStrong).Background(p.BgMain).FontSize(Fs).TextColor(p.Text).FocusRing(false).
		AutoComplete(ui.AutoCompleteList)
	if o.mono {
		in.Font("SF Mono").FontSize(FsSm)
	}
	if o.placeholder != "" {
		in.Placeholder(o.placeholder).PlaceholderColor(p.Text4)
	}
	if o.label != "" {
		in.Label(o.label)
	}
	if in.Focused() {
		in.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
	}
	shown := options
	if q := strings.ToLower(strings.TrimSpace(*value)); q != "" && cb.Filtering() {
		var starts, contains []string
		for _, opt := range options {
			switch l := strings.ToLower(opt); {
			case l == q:
			case strings.HasPrefix(l, q):
				starts = append(starts, opt)
			case strings.Contains(l, q):
				contains = append(contains, opt)
			}
		}
		shown = append(starts, contains...)
	}
	cb.Popup(func(panel ui.Element) {
		panel.Padding(4).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).AlignItems(ui.Stretch).
			Margin(4, 0, 0, 0).MaxHeight(232)
		p.Shadow.Apply(panel)
		ui.Scroll(c).Shrink(1).Children(func() {
			for _, opt := range shown {
				item := cb.Item(opt).Height(28).Padding(0, 8).Radius(RadiusSm).AlignItems(ui.Center)
				if item.Highlighted() || item.Hovered() {
					item.Background(p.Hover)
				}
				item.Children(func() {
					t := Txt(c, opt, Fs, p.Text).NoWrap()
					if o.mono {
						t.Font("SF Mono").FontSize(FsSm)
					}
				})
			}
		})
	})
	if v, ok := cb.Chosen(); ok {
		*value = v
	}
	return in
}

// segOpt is one segment of seg.
type segOpt struct {
	value, label, icon, tip string
}

// seg is .seg: segments choosing one value, each with an optional tooltip.
// It reports the value clicked, "" for none.
func (s stx) seg(key, value string, opts []segOpt, disabled bool) string {
	segs := make([]SegOption[string], len(opts))
	tips := map[string]string{}
	for i, o := range opts {
		segs[i] = SegOption[string]{Value: o.value, Label: o.label, Icon: o.icon, Disabled: disabled}
		tips[o.value] = o.tip
	}
	picked := ""
	ui.Row(s.c.Key(key)).Children(func() {
		if v, ok := segControl(s.a, s.c, "settings:"+key, value, segs, false, func(v string) string { return tips[v] }); ok {
			picked = v
		}
	})
	return picked
}

// steps is .steps: numbered steps over a line each, state "on", "done" or "".
func (s stx) steps(labels []string, state func(i int) string) {
	p := s.p
	ui.Row(s.c).Gap(4).Margin(0, 0, 16, 0).AlignItems(ui.Start).Children(func() {
		for i, l := range labels {
			line, color := p.Border, p.Text3
			weight := 400
			switch state(i) {
			case "on":
				line, color, weight = p.Accent, p.Text, 500
			case "done":
				line, color = p.Text3, p.Text2
			}
			ui.Column(s.c.Key(i)).Grow(1).Basis(0).Padding(8, 0, 0, 0).BorderWidth(2, 0, 0, 0).BorderColor(line).Children(func() {
				Txt(s.c, fmt.Sprintf("%d. %s", i+1, l), FsSm, color).FontWeight(weight)
			})
		}
	})
}

// wizardState is .wizard-state: a spinner beside what runs, with an
// optional progress bar (progress < 0 for none).
func (s stx) wizardState(title, sub string, progress float64) {
	p := s.p
	ui.Row(s.c).Gap(12).AlignItems(ui.Start).Padding(16, 0).Children(func() {
		ui.Spinner(s.c).Size(20, 20).Label(title)
		ui.Column(s.c).Grow(1).MinWidth(0).Gap(2).AlignItems(ui.Stretch).Children(func() {
			Txt(s.c, title, FsMd, p.Text).FontWeight(500)
			Txt(s.c, sub, FsSm, p.Text3)
			if progress >= 0 {
				s.bar(progress).Margin(6, 0, 0, 0)
			}
		})
	})
}

// bar is .video-progress: a 4 high bar in the accent over Border.
func (s stx) bar(v float64) ui.Element {
	return ui.Progress(s.c, min(1, max(0, v))).Height(4).TextColor(s.p.Accent).Background(s.p.Border)
}

// backLink is 返回 atop a sub-page, its text in line with the body's edge.
func (s stx) backLink() bool {
	clicked := false
	ui.Row(s.c).Margin(-4, 0, 12, -8).Children(func() {
		clicked = s.button("返回", "arrow-left", btnOpt{kind: btnGhost, small: true})
	})
	return clicked
}

// confirm is a question the dialogs ask before what cannot be undone:
// window.confirm in the React UI.
type confirm struct {
	open        bool
	title, text string
	ok          string
	run         func()
}

// ask opens the question; text after the first ？ goes to the message.
func (q *confirm) ask(question, ok string, run func()) {
	title, text := question, ""
	if i := strings.Index(question, "？"); i >= 0 && i+len("？") < len(question) {
		title, text = question[:i+len("？")], question[i+len("？"):]
	}
	*q = confirm{open: true, title: title, text: text, ok: ok, run: run}
}

// confirmGone asks before deleting what cannot be brought back, and runs
// run on a yes: with the system's alert where the app has one, else with q
// in the window.
func (a *App) confirmGone(q *confirm, question, detail, ok string, run func()) {
	native := a.Svc.Confirm
	if native == nil {
		q.ask(question+detail, ok, run)
		return
	}
	go func() {
		if native(question, detail, ok) {
			a.Update(run)
		}
	}()
}

func (q *confirm) show(c *ui.Context) {
	if !q.open {
		return
	}
	if AlertDialog(c, &q.open, q.title, q.text, "取消", q.ok) == 1 && q.run != nil {
		q.run()
	}
}

// relTime is relativeTime of src/lib/date.ts: 刚刚 / 5 分钟前 / 14:32 / 昨天 / 11月3日.
func relTime(ms int64) string {
	now := time.Now()
	t := time.UnixMilli(ms)
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "刚刚"
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d/time.Minute))
	}
	day := t.Format("2006-01-02")
	if day == now.Format("2006-01-02") {
		return t.Format("15:04")
	}
	return friendlyDay(day)
}

// friendlyDay is friendlyDate: 今天 / 昨天 / 明天 / 11月3日 / 2024年11月3日.
func friendlyDay(iso string) string {
	d, err := time.ParseInLocation("2006-01-02", iso, time.Local)
	if err != nil {
		return iso
	}
	now := time.Now()
	t := now.Format("2006-01-02")
	switch iso {
	case t:
		return "今天"
	case now.AddDate(0, 0, -1).Format("2006-01-02"):
		return "昨天"
	case now.AddDate(0, 0, 1).Format("2006-01-02"):
		return "明天"
	}
	md := fmt.Sprintf("%d月%d日", int(d.Month()), d.Day())
	if d.Year() == now.Year() {
		return md
	}
	return fmt.Sprintf("%d年%s", d.Year(), md)
}

// longDay is longDate: 2026年12月6日 周日.
func longDay(iso string) string {
	d, err := time.ParseInLocation("2006-01-02", iso, time.Local)
	if err != nil {
		return iso
	}
	wd := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[d.Weekday()]
	return fmt.Sprintf("%d年%d月%d日 %s", d.Year(), int(d.Month()), d.Day(), wd)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// toggle is .switch: a 28×16 track, the knob sliding across; it reports a
// click, having turned *on over.
func (s stx) toggle(on *bool, label string, disabled bool) bool {
	p := s.p
	b := ui.ButtonBase(s.c.Key("switch-"+label)).Size(28, 16).Radius(RadiusLg).Justify(ui.Start).Padding(2).
		Role(ui.RoleSwitch).Checked(*on).Label(label).Disabled(disabled).FocusRingColor(p.AccentLine)
	if *on {
		b.Background(p.Accent)
	} else {
		b.Background(p.BorderStrong)
	}
	b.Children(func() {
		var x float32
		if *on {
			x = 12
		}
		ui.Box(s.c).Size(12, 12).Radius(6).Background(ui.Hex("#ffffff")).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.2)).
			Translate(x, 0).Transition(ui.ElementTransition{Duration: 150 * time.Millisecond})
	})
	if b.Clicked() && !disabled {
		*on = !*on
		return true
	}
	return false
}

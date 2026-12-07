package gui

import (
	"github.com/egoist/mygo/ui"
)

// The shared controls of src/components/common.tsx and the classes of
// controls.css (.icon-btn, .btn, .seg, .list-row, kbd …), with the app's
// tokens. Modules use these rather than styling MyGo's widgets afresh, so
// that every layout looks one way.

// Txt is UI text in a size of the scale and a color of the palette.
func Txt(c *ui.Context, s string, size float32, color ui.Color) ui.Element {
	return ui.Text(c, s).FontSize(size).TextColor(color)
}

// Muted is secondary text: 12px in Text3.
func (a *App) Muted(c *ui.Context, s string) ui.Element {
	return Txt(c, s, FsSm, a.P().Text3)
}

// Money sets an amount in the UI font with tabular figures, never mono.
func Money(e ui.Element) ui.Element { return e.FontFeatures("tnum") }

// Mono is for code, keys and short bare numbers in ASCII, never Chinese.
func Mono(e ui.Element) ui.Element { return e.Font("SF Mono") }

// IconBtn is .icon-btn: a square button of an icon, Text3 until hovered.
// size is Ctl (28) or CtlSm (24); tip is its tooltip and its name for
// assistive technology.
func (a *App) IconBtn(c *ui.Context, icon, tip string, size float32) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Size(size, size).Radius(Radius).Label(tip)
	if tip != "" {
		b.Tooltip(tip)
	}
	color := p.Text3
	if b.Hovered() {
		b.Background(p.Hover)
		color = p.Text
	}
	if b.Pressed() {
		b.Background(p.Active)
	}
	a.fadeHover(b)
	color = a.fadeColor(b, "fg", color)
	glyph := float32(15)
	if size <= CtlSm {
		glyph = 14
	}
	b.Children(func() { ui.Icon(c, Icon(icon)).Size(glyph, glyph).TextColor(color) })
	return b
}

// IconBtnOn is an IconBtn showing a toggled state.
func (a *App) IconBtnOn(c *ui.Context, icon, tip string, size float32, on bool) ui.Element {
	b := a.IconBtn(c, icon, tip, size)
	if on {
		b.Background(a.P().Active)
	}
	return b
}

// Btn is .btn: a bordered button of text and an optional icon.
func (a *App) Btn(c *ui.Context, label, icon string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(Ctl).Padding(0, 12).Gap(6).Radius(Radius).
		Border(1, p.BorderStrong).Background(p.BgMain)
	if b.Hovered() {
		b.Background(mix(p.BgMain, p.Text, 0.96))
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(p.Text2)
		}
		Txt(c, label, Fs, p.Text).FontWeight(500).NoWrap()
	})
	return b
}

// PrimaryBtn is .btn.primary, filled with the accent.
func (a *App) PrimaryBtn(c *ui.Context, label, icon string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(Ctl).Padding(0, 12).Gap(6).Radius(Radius).Background(p.Accent)
	if b.Hovered() || b.Pressed() {
		b.Background(p.AccentHover)
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(p.AccentText)
		}
		Txt(c, label, Fs, p.AccentText).FontWeight(500).NoWrap()
	})
	return b
}

// DangerBtn is a bordered button in red, for deleting.
func (a *App) DangerBtn(c *ui.Context, label string) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(Ctl).Padding(0, 12).Radius(Radius).Border(1, p.BorderStrong).Background(p.BgMain)
	if b.Hovered() {
		b.Background(p.Red.Alpha(0.08))
	}
	b.Children(func() { Txt(c, label, Fs, p.Red).FontWeight(500).NoWrap() })
	return b
}

// SegOption is one segment of Seg.
type SegOption[K comparable] struct {
	Value    K
	Label    string
	Icon     string
	Disabled bool
}

// Seg is .seg: segments choosing one of a few views. It reports whether the
// choice changed.
func Seg[K comparable](a *App, c *ui.Context, value *K, opts []SegOption[K]) bool {
	p := a.P()
	changed := false
	ui.Row(c).Padding(1).Gap(2).Radius(Radius).Background(p.Surface2).Border(1, p.Border).Children(func() {
		for _, o := range opts {
			on := *value == o.Value
			b := ui.ButtonBase(c.Key(o.Value)).Height(CtlSm).Padding(0, 12).Gap(4).Radius(RadiusSm).Disabled(o.Disabled)
			color := p.Text2
			console := a.consoleMotion()
			ring := p.Border
			if p.Dark {
				ring = p.BorderStrong
			}
			if on {
				if !console {
					b.Background(p.BgMain).Shadow(0, 0, 0, 1, ring).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06))
				}
				color = p.Text
			} else if b.Hovered() {
				color = p.Text
			}
			color = a.fadeColor(b, "fg", color)
			b.Children(func() {
				if on && console {
					segThumb(a, c, b, value, ring)
				}
				if o.Icon != "" {
					ui.Icon(c, Icon(o.Icon)).Size(13, 13).TextColor(color)
				}
				if o.Label != "" {
					t := Txt(c, o.Label, FsSm, color).NoWrap()
					if on {
						t.FontWeight(500)
					}
				}
			})
			if b.Clicked() && !on {
				*value = o.Value
				changed = true
			}
		}
	})
	return changed
}

// Kbd shows a key, as the HTML kbd did.
func (a *App) Kbd(c *ui.Context, keys string) ui.Element {
	p := a.P()
	return ui.Row(c).Padding(0, 4).Radius(RadiusSm).Border(1, p.Border).Background(p.KbdBg).Children(func() {
		Mono(Txt(c, keys, FsXs, p.Text3)).FixedLineHeight(16).NoWrap()
	})
}

// Empty is the empty state: one short neutral line, centered, and optional
// content (a button) under it.
func (a *App) Empty(c *ui.Context, title string, more func()) ui.Element {
	return ui.Column(c).Grow(1).Center().Gap(12).Padding(40, 24).Children(func() {
		Txt(c, title, Fs, a.P().Text3)
		if more != nil {
			more()
		}
	})
}

// ColHeader is a column's header bar: its title and the actions to the
// right, as tall as the layout's toolbars (tabs-h, the titlebar in the
// macOS layouts), dragging the window where nothing takes the click.
func (a *App) ColHeader(c *ui.Context, title string, actions func()) ui.Element {
	return a.ColHeaderCount(c, title, "", actions)
}

// ColHeaderCount is a ColHeader with a count beside the title (.col-count).
func (a *App) ColHeaderCount(c *ui.Context, title, count string, actions func()) ui.Element {
	p := a.P()
	h := float32(TabsH)
	size := float32(Fs)
	if a.Layout().Mac() {
		h = a.Layout().Titlebar()
	}
	if a.Layout() == LayoutGlass {
		size = FsH3
	}
	return ui.Row(c).Height(h).Shrink(0).Gap(6).Padding(0, 8, 0, 12).AlignItems(ui.Center).DragWindow().Children(func() {
		if title != "" {
			t := Txt(c, title, size, p.Text).FontWeight(600).SingleLine().MinWidth(0)
			if count == "" {
				t.Grow(1)
			}
		}
		if count != "" {
			Money(Txt(c, count, FsSm, p.Text3)).Grow(1)
		} else if title == "" {
			ui.Spacer(c)
		}
		if actions != nil {
			actions()
		}
	})
}

// PageHeader is a page's header bar (.main-col > .col-header): as tall as
// the list's, ruled under except in 液态玻璃. With the panels hidden in
// 备忘录 and 液态玻璃 it starts after the traffic lights and the reveal button.
func (a *App) PageHeader(c *ui.Context, children func()) ui.Element {
	h := float32(TabsH)
	if a.Layout().Mac() {
		h = a.Layout().Titlebar()
	}
	r := ui.Row(c).Height(h).Shrink(0).Gap(6).Padding(0, 8, 0, 12+a.revealInset(c)).AlignItems(ui.Center).DragWindow()
	if a.Layout() != LayoutGlass {
		r.BorderWidth(0, 0, 1, 0).BorderColor(a.P().Border)
	}
	return r.Children(children)
}

// PageTitle is a page header's title (.col-title; 15px in 液态玻璃).
func (a *App) PageTitle(c *ui.Context, s string) ui.Element {
	size := float32(Fs)
	if a.Layout() == LayoutGlass {
		size = FsLg
	}
	return Txt(c, s, size, a.P().Text).FontWeight(600).SingleLine().MinWidth(0).Shrink(1)
}

// revealInset is the room the floating reveal button takes at the left of
// the page's top bar (revealButton), 0 when it is not shown.
func (a *App) revealInset(c *ui.Context) float32 {
	l := a.Layout()
	if !l.Mac() || l == LayoutMail || !a.PanelCollapsed || a.Focus {
		return 0
	}
	return insetLeft(c, 0) + 36
}

// ListRow is .list-row: a row of a list, hovered and selected in the
// palette's colors; build its content in children.
func (a *App) ListRow(c *ui.Context, active bool, children func()) ui.Element {
	p := a.P()
	r := ui.ButtonBase(c).FillWidth().Padding(8).Radius(Radius).AlignItems(ui.Stretch).Justify(ui.Start)
	if a.Layout() == LayoutGlass {
		r.Radius(RadiusLg)
	}
	console := a.consoleMotion()
	switch {
	case active && console:
		// The console's selection is a tile sliding from row to row (selTile).
	case active:
		r.Background(p.Selected)
	case r.Hovered():
		r.Background(p.Hover)
	}
	if !console {
		r.Children(children)
		return r
	}
	a.fadeHover(r)
	a.revealSelected(r, active)
	r.Children(func() {
		if active {
			a.selTile(c, r, "rows", Radius, false)
		}
		children()
	})
	return r
}

// NavItem is a row of a source list (the rail's tooltips, the macOS
// sidebar): an icon, a label and an optional count.
func (a *App) NavItem(c *ui.Context, icon, label, count string, active bool) ui.Element {
	p := a.P()
	r := ui.ButtonBase(c).FillWidth().Height(RowH).Padding(0, 8).Gap(8).Radius(Radius).Justify(ui.Start)
	if a.Layout() == LayoutGlass {
		r.Radius(RadiusLg)
	}
	color, iconColor := p.Text2, p.Text3
	switch {
	case active && a.Layout() == LayoutGlass:
		r.Background(p.GlassSel)
		color, iconColor = p.Text, p.Accent
	case active && a.consoleMotion():
		color, iconColor = p.Text, p.Accent
	case active:
		r.Background(p.Selected)
		color, iconColor = p.Text, p.Accent
	case r.Hovered():
		r.Background(p.Hover)
		color = p.Text
	}
	a.fadeHover(r)
	color, iconColor = a.fadeColor(r, "fg", color), a.fadeColor(r, "icon", iconColor)
	r.Children(func() {
		if active && a.consoleMotion() {
			a.selTile(c, r, "nav", Radius, false)
		}
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(15, 15).TextColor(iconColor)
		}
		Txt(c, label, Fs, color).SingleLine().Grow(1).MinWidth(0)
		if count != "" {
			Mono(Txt(c, count, FsXs, p.Text3))
		}
	})
	return r
}

// GroupLabel is a group header such as 文件夹 / 标签 / 最近: plain UI font,
// 12px, weight 500, Text3.
func (a *App) GroupLabel(c *ui.Context, s string) ui.Element {
	return Txt(c, s, FsSm, a.P().Text3).FontWeight(500).Padding(8, 8, 4, 8)
}

// Field is a labeled row of a form in settings and dialogs.
func (a *App) Field(c *ui.Context, label string, control func()) ui.Element {
	return ui.Row(c).Gap(12).AlignItems(ui.Center).MinHeight(CtlLg).Children(func() {
		Txt(c, label, Fs, a.P().Text2).Width(88).Shrink(0)
		ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(8).Children(control)
	})
}

// Dialog is a dialog over the dimmed window: a title, the body, and the
// buttons along its bottom. It closes on Escape and a click outside.
func (a *App) Dialog(c *ui.Context, open *bool, title string, width float32, body func(), buttons func()) {
	p := a.P()
	if a.consoleMotion() {
		a.consoleDialog(c, open, title, width, body, buttons)
		return
	}
	ui.Modal(c, open, func() {
		ui.Column(c).Width(width).Gap(16).Children(func() {
			if title != "" {
				Txt(c, title, FsMd, p.Text).FontWeight(600)
			}
			body()
			if buttons != nil {
				ui.Row(c).Gap(8).Justify(ui.End).Children(buttons)
			}
		})
	})
}

// Hairline is a 1px rule in Border, across its row or column.
func (a *App) Hairline(c *ui.Context, vertical bool) ui.Element {
	b := ui.Box(c).Background(a.P().Border).Shrink(0)
	if vertical {
		return b.Width(1).FillHeight()
	}
	return b.Height(1).FillWidth()
}

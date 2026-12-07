package gui

import (
	"daily-notebook/internal/categories"

	"github.com/egoist/mygo/ui"
)

// The ledger's category controls (CatIcon.tsx, CatPicker.tsx), shared by the
// month view, the trips and the subscriptions.

// catIconSizes are a size's tile, glyph and corner radius (.cat-ico, .sm, .xs).
var catIconSizes = map[string]struct{ tile, glyph, radius float32 }{
	"lg": {28, 15, RadiusLg},
	"md": {24, 14, Radius},
	"sm": {20, 12, Radius},
	"xs": {16, 11, RadiusSm},
}

// CatIcon is a category's icon in its group's color: on a tile tinted with
// it, or bare (just the colored glyph) where it sits inside a chip or a line
// of text. size is "xs", "sm", "md" or "lg".
func (a *App) CatIcon(c *ui.Context, key, size string, bare bool) ui.Element {
	s, ok := catIconSizes[size]
	if !ok {
		s = catIconSizes["md"]
	}
	cat := categories.Get(key)
	color := a.P().Text3
	if isHex(cat.Color) {
		color = ui.Hex(cat.Color)
	}
	icon := cat.Icon
	if !HasIcon(icon) {
		icon = "ellipsis"
	}
	if bare {
		return ui.Icon(c, Icon(icon)).Size(s.glyph, s.glyph).TextColor(color).Shrink(0)
	}
	return ui.Box(c).Size(s.tile, s.tile).Shrink(0).Radius(s.radius).Background(color.Alpha(0.16)).Center().Children(func() {
		ui.Icon(c, Icon(icon)).Size(s.glyph, s.glyph).TextColor(color)
	})
}

// catPickerState is what a CatPicker keeps between frames: its grid's handle, to
// fit as many columns as its width takes.
type catPickerState struct{ grid ui.Handle }

// CatPicker picks a group, then optionally narrows it to one of its subs.
// Picking a group alone saves it as 未细分; clicking the chosen sub again goes
// back to that. txType is "expense" or "income". It reports whether *value
// changed.
func (a *App) CatPicker(c *ui.Context, txType string, value *string) bool {
	p := a.P()
	st := Local(a, "cat-picker", func() *catPickerState { return &catPickerState{} })
	var active *categories.Group
	if categories.OfType(*value, txType) {
		g := categories.GroupOf(*value)
		active = &g
	}
	changed := false
	set := func(k string) {
		if *value != k {
			*value = k
			changed = true
		}
	}
	// grid-template-columns: repeat(auto-fill, minmax(96px, 1fr)), gap 6.
	cols := 5
	if w := st.grid.Bounds(c).W; w > 0 {
		cols = max(1, int((w+6)/(96+6)))
	}
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		ui.Grid(c).Columns(cols).Gap(6).Bind(&st.grid).Children(func() {
			for _, g := range categories.Of(txType) {
				on := active != nil && active.Key == g.Key
				b := ui.ButtonBase(c.Key(g.Key)).Height(CtlLg).Padding(0, 8).Gap(8).Radius(Radius).
					Justify(ui.Start).Border(1, p.BorderStrong).Background(p.BgMain).MinWidth(0)
				color := p.Text2
				if b.Hovered() {
					b.Background(p.Hover)
				}
				if on {
					b.BorderColor(p.Text)
					color = p.Text
				}
				b.Children(func() {
					a.CatIcon(c, g.Key, "sm", false)
					t := Txt(c, g.Label, Fs, color).SingleLine().MinWidth(0)
					if on {
						t.FontWeight(500)
					}
				})
				if b.Clicked() {
					set(g.Key)
				}
			}
		})
		if active == nil || len(active.Subs) == 0 {
			return
		}
		// The chosen group's subcategories, under the grid.
		ui.Row(c).Wrap().Gap(6).Padding(8).Radius(Radius).Background(p.Hover).Children(func() {
			for _, s := range active.Subs {
				on := *value == s.Key
				if a.ledgerChip(c.Key(s.Key), on, func(color ui.Color) {
					a.CatIcon(c, s.Key, "sm", true)
					Txt(c, s.Label, FsSm, color).NoWrap()
				}).Clicked() {
					if on {
						set(active.Key)
					} else {
						set(s.Key)
					}
				}
			}
		})
	})
	return changed
}

// ledgerChip is .chip-btn at 24px (.cat-subs .chip-btn): a small bordered
// button, accent-tinted when on. content gets the text color.
func (a *App) ledgerChip(c *ui.Context, on bool, content func(color ui.Color)) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Height(CtlSm).Padding(0, 8).Gap(4).Radius(Radius).Border(1, p.BorderStrong).Background(p.BgMain)
	color := p.Text2
	switch {
	case on:
		b.BorderColor(p.AccentLine).Background(p.AccentSoft)
		color = p.Accent
	case b.Hovered():
		b.Background(p.Hover)
		color = p.Text
	}
	b.Children(func() { content(color) })
	if on {
		b.FontWeight(500)
	}
	return b
}

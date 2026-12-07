package gui

import (
	"slices"
	"strings"

	"daily-notebook/internal/assistant"

	"github.com/egoist/mygo/ui"
)

// The pick of a question's choice (assistant.Choice): a field showing what
// is picked, which opens the options as a tree, as the folders are one.
// A click on an option picks it and closes the tree; its caret opens and
// closes what is inside it. The keys are a tree's: the arrows move, Right
// and Left open and close, Enter picks.

// choicePick is the state of a pick while its question waits.
type choicePick struct {
	// value is the option picked.
	value string
	// showing: the tree is open under the field.
	showing bool
	// open says which options show what is inside them, for those that
	// have something inside.
	open map[string]*bool
}

// newChoicePick starts from the option the call came with. The tree opens
// as the sidebar shows the folders (folded are the ids folded there), and
// down to the option picked.
func newChoicePick(c *assistant.Choice, folded []string) *choicePick {
	pick := &choicePick{value: c.Picked, open: map[string]*bool{}}
	for i, o := range c.Options {
		if i+1 < len(c.Options) && c.Options[i+1].Depth > o.Depth {
			open := !slices.Contains(folded, o.Value)
			pick.open[o.Value] = &open
		}
	}
	for _, i := range choiceTrail(c.Options, c.Picked) {
		if open := pick.open[c.Options[i].Value]; open != nil && c.Options[i].Value != c.Picked {
			*open = true
		}
	}
	return pick
}

// choiceTrail is the way to an option: the indexes of the options it is
// inside, from the top, and its own; nil for a value that is not there.
func choiceTrail(opts []assistant.Option, value string) []int {
	var trail []int
	for i, o := range opts {
		for len(trail) > 0 && opts[trail[len(trail)-1]].Depth >= o.Depth {
			trail = trail[:len(trail)-1]
		}
		trail = append(trail, i)
		if o.Value == value {
			return trail
		}
	}
	return nil
}

// choicePath names an option with what it is inside: 旅行 / 日本.
func choicePath(opts []assistant.Option, value string) string {
	var names []string
	for _, i := range choiceTrail(opts, value) {
		names = append(names, opts[i].Label)
	}
	return strings.Join(names, " / ")
}

func (a *App) choicePicker(c *ui.Context, choice *assistant.Choice, pick *choicePick) {
	p := a.P()
	opts := choice.Options
	path := choicePath(opts, pick.value)
	field := ui.ButtonBase(c.Key("pick")).Grow(1).Basis(0).MinWidth(0).Height(Ctl).Padding(0, 8).Gap(6).Radius(Radius).
		Border(1, p.BorderStrong).Background(p.BgMain).AlignItems(ui.Center).
		Role(ui.RolePopUpButton).Label(choice.Label).Value(path)
	if pick.showing {
		field.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
	}
	field.Children(func() {
		ui.Icon(c, Icon("folder")).Size(13, 13).TextColor(p.Text3).Shrink(0)
		Txt(c, path, FsSm, p.Text).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
		ui.Icon(c, Icon("chevron-down")).Size(12, 12).TextColor(p.Text3).Shrink(0)
	})
	if field.Clicked() {
		pick.showing = !pick.showing
	}
	ui.PopoverBase(c, field, &pick.showing, func(panel ui.Element) {
		popIn(panel)
		panel.Width(max(field.Bounds().W, 200)).MaxHeight(280).Radius(RadiusLg).Background(p.Surface).
			Border(1, p.BorderStrong).Margin(4, 0, 0, 0)
		p.Shadow.Apply(panel)
		ui.Scroll(c).Shrink(1).MinHeight(0).Padding(4).Children(func() {
			tree := ui.TreeBase(c)
			tree.Root.Gap(1).AlignItems(ui.Stretch).Label(choice.Label).Children(func() {
				// row builds the option at i and what is inside it, and
				// returns the index of the option after those.
				var row func(i int) int
				row = func(i int) int {
					o := opts[i]
					end := i + 1
					for end < len(opts) && opts[end].Depth > o.Depth {
						end++
					}
					open := pick.open[o.Value]
					c.Key("o:" + o.Value)
					item := tree.Item(open)
					picked := o.Value == pick.value
					item.Row.Height(28).Gap(6).AlignItems(ui.Center).Padding(0, 8).PaddingStart(8 + 16*float32(item.Depth())).
						Radius(RadiusSm).Label(o.Label).Selected(picked)
					switch {
					case picked:
						item.Row.Background(p.Active)
					case item.Row.Hovered() || item.Row.FocusVisible():
						item.Row.Background(p.Hover)
					}
					item.Row.Children(func() {
						if open == nil {
							ui.Box(c).Size(14, 16).Shrink(0)
						} else {
							tip := "展开"
							if *open {
								tip = "折叠"
							}
							caret := ui.ButtonBase(c).Size(14, 16).Shrink(0).Radius(RadiusSm).Label(tip + "「" + o.Label + "」")
							if caret.Hovered() {
								caret.Background(p.Active)
							}
							caret.Children(func() {
								ic := ui.Icon(c, Icon("chevron-right")).Size(12, 12).TextColor(p.Text3)
								if *open {
									ic.Rotate(90)
								}
							})
							if caret.Clicked() {
								*open = !*open
							}
						}
						ui.Icon(c, Icon("folder")).Size(13, 13).TextColor(p.Text3).Shrink(0)
						Txt(c, o.Label, FsSm, p.Text).MaxLines(1).Ellipsis("…").Grow(1).MinWidth(0)
						if picked {
							ui.Icon(c, Icon("check")).Size(13, 13).TextColor(p.Accent).Shrink(0)
						}
					})
					if item.Row.Clicked() {
						pick.value, pick.showing = o.Value, false
					}
					item.Group(func() {
						for k := i + 1; k < end; {
							k = row(k)
						}
					})
					return end
				}
				for i := 0; i < len(opts); {
					i = row(i)
				}
			})
		})
	})
}

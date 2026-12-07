package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The window is [floating card | list | page]: the source list in a card
// a gap in from the window's edges, the module's list, and the page.
// The card and the list hide and show together (layout_glass.go).

func (a *App) frame(c *ui.Context) {
	// The card shows the window's material; everything else paints itself.
	ui.Column(c).Fill().AlignItems(ui.Stretch).Background(ui.Transparent).Children(func() {
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.glassWorkspace(c, a.PanelCollapsed || a.Focus)
		})
	})
	if a.Focus {
		a.glassFocusExit(c)
	}
}

func (a *App) mainCol(c *ui.Context) {
	sv := a.SectionView(a.Section)
	ui.Column(c.Key("main")).Grow(1).MinWidth(0).Background(a.P().BgMain).AlignItems(ui.Stretch).Children(func() {
		if sv != nil {
			sv.Page(c)
		}
	})
}

// resizer is the handle at a column's right edge that drags its width; it
// takes no room, its 5 DIPs straddling the seam.
func (a *App) resizer(c *ui.Context, key string, w *float32, minW, maxW float32) {
	h := ui.Box(c.Key("resizer-"+key)).Width(5).Margin(0, -3, 0, -2).ZIndex(2).Cursor(ui.CursorResizeEW).Label("调整宽度")
	if dx, _, ok := h.Dragged(); ok {
		cw, _ := c.Size()
		hi := maxW
		if key == "list" {
			hi = max(minW, min(maxW, cw*0.45))
		}
		*w = min(hi, max(minW, *w+dx))
	}
	if h.DoubleClicked() {
		if key == "list" {
			*w = ListW
		} else {
			*w = SideW
		}
	}
	if h.Hovered() || h.Dragging() {
		h.Children(func() {
			ui.Box(c).Absolute().Top(0).Bottom(0).Left(2).Width(1).Background(a.P().AccentLine)
		})
	}
}

// shortcuts are the keys the menu does not own: G then a letter jumps
// between modules, Escape leaves focus mode.
func (a *App) shortcuts(c *ui.Context) {
	g := Local(a, "go-keys", func() *goKeys { return &goKeys{} })
	if a.Focus && !a.SearchOpen && a.Settings == "" && !a.QuickTxOpen && c.Shortcut(0, ui.KeyEscape) {
		a.SetFocus(false)
	}
	if c.FocusTakesText() || a.SearchOpen || a.Settings != "" || a.QuickTxOpen {
		return
	}
	if c.Shortcut(0, ui.KeyG) {
		g.at = c.Now()
		return
	}
	if g.at.IsZero() || c.Now().Sub(g.at).Seconds() > 1 {
		return
	}
	for _, s := range Sections {
		if c.Shortcut(0, keyOf(s.Go)) {
			g.at = g.at.AddDate(-1, 0, 0)
			a.RunCommand("go-" + string(s.ID))
		}
	}
}

func keyOf(letter string) ui.Key {
	switch letter {
	case "D":
		return ui.KeyD
	case "N":
		return ui.KeyN
	case "T":
		return ui.KeyT
	case "L":
		return ui.KeyL
	case "R":
		return ui.KeyR
	}
	return ui.KeyG
}

type goKeys struct{ at time.Time }

// listCount is the count a section shows beside its list's title, if it has one.
func listCount(sv SectionView) string {
	if lc, ok := sv.(interface{ ListCount() string }); ok {
		return lc.ListCount()
	}
	return ""
}

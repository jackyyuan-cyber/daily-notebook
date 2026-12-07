package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The window's composition in each layout (App.tsx):
//
//	工作台 console   title bar / [rail | list | page] / status bar
//	备忘录 mac       [source list | list | page], toolbars at the top of each
//	邮件 mail        [source list | toolbar over (list | page)]
//	液态玻璃 glass    [floating glass card | list | page]
//
// The source list, the title bar, the rail and the bars are in chrome.go.

func (a *App) frame(c *ui.Context) {
	p := a.P()
	layout := a.Layout()
	root := ui.Column(c).Fill().AlignItems(ui.Stretch)
	if layout.Mac() {
		// The source list shows the window's material; everything else paints itself.
		root.Background(ui.Transparent)
	} else {
		root.Background(p.BgMain)
	}
	root.Children(func() {
		if layout == LayoutConsole {
			a.consoleFold(c, "titlebar", !a.Focus, false, LayoutConsole.Titlebar(), a.titleBar)
		}
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			a.workspace(c)
		})
		if layout == LayoutConsole {
			a.consoleFold(c, "statusbar", !a.Focus, false, StatusH, a.statusBar)
		}
	})
	if a.Focus {
		a.focusExit(c)
	}
}

func (a *App) workspace(c *ui.Context) {
	layout := a.Layout()
	if layout == LayoutMac {
		a.macWorkspace(c) // layout_mac.go
		return
	}
	off := a.PanelCollapsed || a.Focus
	switch layout {
	case LayoutConsole:
		a.consoleFold(c, "rail", !a.Focus, true, RailW, a.rail)
	case LayoutGlass:
		a.glassDock(c, off)
	default:
		ui.Row(c).Hidden(off).AlignItems(ui.Stretch).Children(func() { a.macSidebar(c, a.Prefs.SideW) })
	}
	if layout.Mac() && !off {
		a.resizer(c, "side", &a.Prefs.SideW, 180, 360)
	}
	if layout == LayoutConsole {
		a.consoleList(c, off)
		a.consolePage(c)
		return
	}
	if layout == LayoutMail {
		ui.Column(c).Grow(1).MinWidth(0).Background(a.P().BgMain).AlignItems(ui.Stretch).Children(func() {
			if !a.Focus {
				a.mailToolbar(c)
			}
			ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
				a.listCol(c, off, false)
				a.mainCol(c)
			})
		})
		return
	}
	a.listCol(c, off, true)
	a.mainCol(c)
}

// listCol is the module's list, its header included unless the 邮件
// toolbar shows it. Collapsed, it keeps its state (scroll, a search typed).
func (a *App) listCol(c *ui.Context, off, header bool) {
	p := a.P()
	sv := a.SectionView(a.Section)
	bg := p.BgList
	if a.Layout().Mac() {
		bg = p.BgMain // .app.mac .list-col
	}
	col := ui.Column(c.Key("list-" + string(a.Section))).Width(a.Prefs.ListW).Shrink(0).Background(bg).AlignItems(ui.Stretch).Hidden(off)
	if a.Layout() != LayoutGlass {
		col.BorderWidth(0, 1, 0, 0).BorderColor(p.Border)
	}
	col.Children(func() {
		if sv == nil {
			return
		}
		if header {
			a.ColHeaderCount(c, sv.ListTitle(), listCount(sv), func() { sv.ListActions(c) })
		}
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
		if a.Layout() == LayoutGlass {
			// The line between the list and the page starts under the toolbar row.
			ui.Box(c).Absolute().Top(a.Layout().Titlebar()).Bottom(0).Right(0).Width(1).Background(p.Border).PassThrough()
		}
	})
	if !off {
		a.resizer(c, "list", &a.Prefs.ListW, 200, 560)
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

// glassDock is 液态玻璃's floating card around the source list, a gap in from
// the window's edges, the window's material showing through it alone.
func (a *App) glassDock(c *ui.Context, off bool) {
	p := a.P()
	fill, rim, edge, shadow := ui.Hex("#ffffff").Alpha(0.72), ui.RGBA(255, 255, 255, 0.7), ui.RGBA(0, 0, 0, 0.1), ui.RGBA(0, 0, 0, 0.08)
	if p.Dark {
		fill, rim, edge, shadow = ui.Hex("#2a2b2f").Alpha(0.70), ui.RGBA(255, 255, 255, 0.09), ui.RGBA(0, 0, 0, 0.5), ui.RGBA(0, 0, 0, 0.3)
	}
	ui.Row(c).Hidden(off).Padding(GlassGap).Background(p.BgMain).AlignItems(ui.Stretch).Children(func() {
		card := ui.Column(c).Width(a.Prefs.SideW-2*GlassGap).Radius(GlassRadius).AlignItems(ui.Stretch).
			Background(fill).InsetShadow(0, 0, 0, 0.5, rim).Shadow(0, 0, 0, 0.5, edge).Shadow(0, 4, 16, 0, shadow)
		// The page around the card is the card's own: the window's
		// material shows through the card and nowhere else.
		card.Children(func() { a.macSidebar(c, 0) })
	})
}

// focusExit is the way out of focus mode.
func (a *App) focusExit(c *ui.Context) {
	p := a.P()
	b := ui.ButtonBase(c.Key("focus-exit")).Absolute().Top(8).Right(12).Padding(4, 8).Gap(6).Radius(Radius).Background(p.Surface2)
	if a.consoleMotion() {
		a.focusExitMotion(b)
	} else if !b.Hovered() {
		b.Opacity(0.6)
	}
	b.Children(func() {
		Txt(c, "退出专注", FsSm, p.Text2)
		a.Kbd(c, "esc")
	})
	if b.Clicked() {
		a.SetFocus(false)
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

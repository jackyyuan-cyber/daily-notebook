package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The 工作台 console's motion and the pieces only it draws. Everything here
// runs in the console alone (a.consoleMotion()); the other layouts keep
// their own look and motion.
//
// The timing follows macOS: hover and press colors fade over 120 ms;
// selections, tabs and columns move over about 200 ms, decelerating, with
// springs where a change can come again on the way (j/k down a list), so a
// tile already moving turns smoothly instead of starting over. Nothing
// bounces. While the desktop asks for less motion MyGo shows moves at once
// and keeps only the fades.

const (
	motionHover   = 120 * time.Millisecond
	motionMove    = 200 * time.Millisecond
	motionOverlay = 160 * time.Millisecond
	motionExit    = 110 * time.Millisecond
)

// easeStd is the decelerating curve of AppKit's animations.
var easeStd = ui.CubicBezier(0.2, 0, 0, 1)

var (
	// animHover fades hover and press colors.
	animHover = ui.Animation{Duration: motionHover, Ease: easeStd, NonMotion: true}
	// animMove moves a value along the standard curve.
	animMove = ui.Animation{Duration: motionMove, Ease: easeStd}
	// animSlide is a spring without bounce, for what j/k and clicks send
	// from place to place: a selection, a tab's marker.
	animSlide = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond}}

	// hoverFade fades an element's background and border colors.
	hoverFade = ui.ElementTransition{Colors: true, Duration: motionHover, Ease: easeStd}
	// selSlide slides a selection tile from the row selected before.
	selSlide = ui.ElementTransition{Animation: &animSlide, Position: true, Size: true}
	// pageFade crosses one section's list or page over the last one's.
	pageFade = ui.ElementTransition{Duration: motionOverlay, Ease: easeStd, Colors: true,
		Enter: &ui.Motion{}, Exit: &ui.Motion{Opacity: 1}}
)

// consoleMotion reports whether this frame draws the console, whose
// controls take the motion in this file.
func (a *App) consoleMotion() bool { return a.Layout() == LayoutConsole }

// fadeHover fades e's hover and press colors, in the console.
func (a *App) fadeHover(e ui.Element) ui.Element {
	if a.consoleMotion() {
		e.Transition(hoverFade)
	}
	return e
}

// fadeColor is the color c for a glyph or text of e, fading to it in the
// console and set at once elsewhere.
func (a *App) fadeColor(e ui.Element, key string, c ui.Color) ui.Color {
	if !a.consoleMotion() {
		return c
	}
	return e.AnimateColor(key, c, animHover)
}

// selMatch is the identity of a list's selection tile: one per list on
// screen, so a tile slides within its list and never flies to another.
type selMatch struct{ list string }

// selTile paints the selection of a console row as a tile under its content,
// sliding from the row selected before in the same list. Build it first among
// the row's children. bar adds the accent mark at its leading edge (the
// notes list's).
//
// The row holding the tile paints under its siblings, so that on its way
// the tile passes under the rows it crosses rather than over their text.
func (a *App) selTile(c *ui.Context, row ui.Element, list string, radius float32, bar bool) {
	a.selTileColor(c, row, list, radius, a.P().Selected, bar)
}

// selTileColor is a selTile in another color (the palette's, Active).
func (a *App) selTileColor(c *ui.Context, row ui.Element, list string, radius float32, color ui.Color, bar bool) {
	p := a.P()
	row.ZIndex(-1)
	tile := ui.Box(c.Key("sel-tile")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(radius).Background(color).PassThrough().ZIndex(-1)
	tile.Transition(ui.ElementTransition{Animation: &animSlide, Position: true, Size: true, Match: selMatch{a.pageKey() + "|" + list}})
	if bar {
		tile.Children(func() {
			ui.Box(c).Absolute().Left(0).Top(8).Bottom(8).Width(2).Radius(1).Background(p.Accent)
		})
	}
}

// pageKey names what the list column and the page show: the documents share
// one (the editor stays), the ledger has one per view.
func (a *App) pageKey() string {
	switch a.Section {
	case SecNotes, SecJournal:
		return "docs"
	case SecLedger:
		return "ledger-" + string(a.LedgerView)
	}
	return string(a.Section)
}

// consoleList is the console's list column: it folds to nothing and back
// with ⌘\ and focus mode, its content keeping its width as the column
// closes over it, and a section's list crossfades over the last one's (the
// ledger's views share one, so the thumb of their switch slides).
func (a *App) consoleList(c *ui.Context, off bool) {
	p := a.P()
	sv := a.SectionView(a.Section)
	st := Local(a, "console-list", func() *consoleListState { return &consoleListState{off: off} })
	target := a.Prefs.ListW
	if off {
		target = 0
	}
	clip := ui.Column(c.Key("console-list")).Shrink(0).ClipX().AlignItems(ui.Stretch)
	if st.off != off {
		st.off, st.folding = off, true
	}
	var w float32
	if st.folding {
		w = clip.AnimateTo("w", target, animMove)
		if clip.Settled("w") {
			st.folding = false
		}
	} else {
		// Dragging the edge follows the pointer.
		w = clip.Jump("w", target)
	}
	clip.Width(w).Hidden(off && w < 0.5)
	clip.Children(func() {
		ui.Column(c.Key("list-"+string(a.Section))).Width(a.Prefs.ListW).FillHeight().Shrink(0).Background(p.BgList).
			AlignItems(ui.Stretch).BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Transition(pageFade).Children(func() {
			if sv == nil {
				return
			}
			a.ColHeaderCount(c, sv.ListTitle(), listCount(sv), func() { sv.ListActions(c) })
			ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
		})
	})
	if !off && !st.folding {
		a.resizer(c, "list", &a.Prefs.ListW, 200, 560)
	}
}

type consoleListState struct{ off, folding bool }

// consolePage is the page beside the list: a section's page crossfades over
// the last one's; the documents keep theirs, the editor in it.
func (a *App) consolePage(c *ui.Context) {
	sv := a.SectionView(a.Section)
	ui.Row(c.Key("main")).Grow(1).MinWidth(0).Background(a.P().BgMain).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("page-" + a.pageKey())).Grow(1).MinWidth(0).Background(a.P().BgMain).AlignItems(ui.Stretch).
			Transition(pageFade).Children(func() {
			if sv != nil {
				sv.Page(c)
			}
		})
	})
}

// overlayMotion brings a dialog or the palette in: the dimmed window fades
// in, the panel rising 4 DIPs into place; both fade out as it closes.
func (a *App) overlayMotion(c *ui.Context, back, panel ui.Element) {
	if !a.consoleMotion() {
		return
	}
	back.Transition(ui.ElementTransition{Duration: motionOverlay, Ease: easeStd, ExitDuration: motionExit, Colors: true,
		Enter: &ui.Motion{}, Exit: &ui.Motion{}})
	entered := ui.Local(panel, "entered", func() bool { return false })
	pose := ui.Pose{}
	if !*entered {
		pose, *entered = ui.Pose{Y: 4}, true
		c.Invalidate()
	}
	panel.AnimatePose(pose, ui.Animation{Duration: motionOverlay, Ease: easeStd})
}

// tabMark is the identity of the active tab's accent edge.
type tabMark struct{}

// tabMotion: a tab opens out of nothing and folds away as it closes, the
// tabs after it sliding over; dragged to another place, the others make room
// smoothly.
var tabMotion = ui.ElementTransition{Animation: &animSlide, Position: true, Colors: true,
	Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}, ExitDuration: 160 * time.Millisecond, ExitEase: easeStd}

// consoleTab is the console's look of a tab: cells ruled apart, the active
// one open into the page below it.
func (a *App) consoleTab(c *ui.Context, tab ui.Element, t Tab, on, hovered bool) {
	p := a.P()
	tab.Shrink(0).MinWidth(96).MaxWidth(220).Padding(0, 6, 0, 12).BorderWidth(0, 1, 1, 0).BorderColor(p.Border).Transition(tabMotion)
	switch {
	case on:
		// The active tab opens into the page: its top edge lit, its floor gone.
		tab.Background(p.BgMain).BorderWidth(0, 1, 0, 0)
	case tab.Pressed():
		tab.Background(p.Active)
	case hovered:
		tab.Background(p.Hover)
	}
	// Show the active tab when it changes, as ⌘9 or a note opened from the
	// list may pick one scrolled out of the strip.
	seen := ui.Local(tab, "seen-on", func() bool { return false })
	if on && !*seen {
		tab.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &animMove})
	}
	*seen = on
}

// consoleTabMark is the active tab's lit top edge, sliding from the tab
// active before.
func (a *App) consoleTabMark(c *ui.Context) {
	ui.Box(c.Key("tab-mark")).Absolute().Top(0).Left(0).Right(0).Height(2).Background(a.P().Accent).PassThrough().
		Transition(ui.ElementTransition{Animation: &animSlide, Position: true, Size: true, Match: tabMark{}})
}

// consoleDialog is Dialog in the console: the same panel, in the palette's
// colors and shadow, coming in with overlayMotion.
func (a *App) consoleDialog(c *ui.Context, open *bool, title string, width float32, body func(), buttons func()) {
	p := a.P()
	ww, wh := c.Size()
	dim := ui.RGBA(10, 10, 12, 0.2)
	if p.Dark {
		dim = ui.RGBA(0, 0, 0, 0.5)
	}
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(dim)
		panel.Width(min(width+40, ww-48)).MaxHeight(wh-48).Padding(20).Gap(16).Radius(RadiusLg).Background(p.BgMain).
			Border(1, p.BorderStrong).AlignItems(ui.Stretch)
		p.ShadowLg.Apply(panel)
		a.overlayMotion(c, back, panel)
		if title != "" {
			Txt(c, title, FsMd, p.Text).FontWeight(600)
		}
		body()
		if buttons != nil {
			ui.Row(c).Gap(8).Justify(ui.End).Children(buttons)
		}
	})
}

// consoleFold shows one of the console's bars (the title bar, the rail, the
// status bar) while shown, folding it away along its thin side as focus
// mode starts and back as it ends: the title bar slides up, the status bar
// down, the rail to the left, and the page grows into their room.
func (a *App) consoleFold(c *ui.Context, key string, shown, sideways bool, size float32, bar func(*ui.Context)) {
	var box ui.Element
	if sideways {
		box = ui.Row(c.Key("fold-" + key)).Shrink(0).ClipX().AlignItems(ui.Stretch).Justify(ui.End)
	} else {
		box = ui.Column(c.Key("fold-" + key)).Shrink(0).ClipY().AlignItems(ui.Stretch)
		if key == "titlebar" {
			box.Justify(ui.End)
		}
	}
	open := box.AnimateTo("open", map[bool]float32{true: 1, false: 0}[shown], animMove)
	if open <= 0.001 && !shown {
		box.Hidden(true)
		return
	}
	if sideways {
		box.Width(size * open)
	} else {
		box.Height(size * open)
	}
	box.Children(func() { bar(c) })
}

// listStep is the step a list's keys ask for: ↓ 1, ↑ -1, else 0. The
// console, keyboard first, takes j and k as well, as its todos do.
func (a *App) listStep(c *ui.Context) int {
	switch {
	case c.Shortcut(0, ui.KeyDown), a.consoleMotion() && c.Shortcut(0, ui.KeyJ):
		return 1
	case c.Shortcut(0, ui.KeyUp), a.consoleMotion() && c.Shortcut(0, ui.KeyK):
		return -1
	}
	return 0
}

// revealSelected scrolls a console row that just became selected into view,
// gliding as little as shows it, as j and k walk past the list's edge.
func (a *App) revealSelected(r ui.Element, active bool) {
	was := ui.Local(r, "was-selected", func() bool { return active })
	if active && !*was {
		r.ScrollIntoView(ui.ScrollIntoViewOptions{Animation: &animMove})
	}
	*was = active
}

// segMatch is the identity of a segmented control's thumb: the control's
// value, so each control's thumb slides within it alone.
type segMatch struct{ value any }

// segThumb is the console's selected segment: a raised thumb sliding from
// the segment chosen before.
func segThumb[K comparable](a *App, c *ui.Context, seg ui.Element, value *K, ring ui.Color) {
	p := a.P()
	seg.ZIndex(-1) // under the other segments, as selTile's row
	ui.Box(c.Key("seg-thumb")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(RadiusSm).Background(p.BgMain).
		Shadow(0, 0, 0, 1, ring).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06)).PassThrough().ZIndex(-1).
		Transition(ui.ElementTransition{Animation: &animSlide, Position: true, Size: true, Match: segMatch{value}})
}

// consoleDocPanes is DocArea's panes in the console (after its tab strip).
func (a *App) consoleDocPanes(c *ui.Context, d EditorDoc) {
	mainBody := func() {
		if d.Kind == "" {
			title := "没有打开的笔记"
			if a.Section == SecJournal {
				title = "没有打开的日记"
			}
			a.Empty(c, title, nil)
			return
		}
		if a.editors != nil && a.editors.main != nil {
			ui.WebView(c, a.editors.main).Grow(1)
		}
	}
	splitBody := func() {
		if a.editors != nil && a.editors.split != nil {
			ui.WebView(c, a.editors.split).Grow(1)
		}
	}
	a.consoleSplit(c, mainBody, splitBody)
	if a.editors != nil {
		a.editors.tell()
	}
	// Focus mode hides every way out; with nothing left to write in, leave it.
	if a.Focus && d.Kind == "" {
		a.Focus = false
	}
}

// consoleSplit is the documents' panes in the console: the second pane
// opens by pushing the first to its share of the width, and closes the
// same way back; dragging the divider follows the pointer.
func (a *App) consoleSplit(c *ui.Context, mainBody, splitBody func()) {
	p := a.P()
	open := a.Split != nil
	row := ui.Row(c.Key("panes")).Grow(1).MinHeight(0).AlignItems(ui.Stretch)
	st := ui.Local(row, "split", func() consoleListState { return consoleListState{off: !open} })
	if st.off == open {
		st.off, st.folding = !open, true
	}
	target := float32(1)
	if open {
		target = a.Prefs.SplitRatio
	}
	var share float32
	if st.folding {
		share = row.AnimateTo("share", target, animMove)
		if row.Settled("share") {
			st.folding = false
		}
	} else {
		share = row.Jump("share", target)
	}
	row.Children(func() {
		main := ui.Column(c.Key("pane-main")).MinWidth(0).AlignItems(ui.Stretch)
		if !open && share > 0.999 {
			main.Grow(1)
		} else {
			main.BasisPercent(share * 100).Grow(0).Shrink(1)
		}
		main.Children(mainBody)
		if !open && share > 0.999 {
			return
		}
		if open && !st.folding {
			a.splitDivider(c)
		}
		ui.Column(c.Key("pane-split")).Grow(1).MinWidth(0).AlignItems(ui.Stretch).BorderWidth(0, 0, 0, 1).BorderColor(p.Border).Children(func() {
			if open {
				splitBody()
			}
		})
	})
}

// focusExitMotion: focus mode's way out comes in once the bars have folded,
// and rests at 60% until the pointer comes to it.
func (a *App) focusExitMotion(b ui.Element) {
	o := float32(0.6)
	if b.Hovered() {
		o = 1
	}
	b.Opacity(b.AnimateTo("o", o, animHover))
	b.Transition(ui.ElementTransition{Duration: motionOverlay, Ease: easeStd, Colors: true,
		Animation: &ui.Animation{Duration: motionOverlay, Ease: easeStd, Delay: motionMove},
		Enter:     &ui.Motion{}, Exit: &ui.Motion{}, ExitDuration: motionExit, ExitDelay: -1})
}

// navTile is the selection of a place to go (a folder, a todo filter): a
// neutral tile, its icon in the accent, so that the accent tint stays with
// the item open in the page, the view's one primary.
func (a *App) navTile(c *ui.Context, row ui.Element, list string) {
	a.selTileColor(c, row, list, Radius, a.P().Active, false)
}

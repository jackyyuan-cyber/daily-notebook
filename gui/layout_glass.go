package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// 液态玻璃 (glass): the floating card, the capsules and the motion that only
// this layout has. Shared views call in here behind a.Layout() == LayoutGlass.
//
// Motion is short and settles without a bounce: colors fade in about 120 ms,
// a selection glides from row to row, the sidebar and the list slide away as
// one sheet, popups rise and fade in. MyGo holds positions and sizes still
// while the system asks for less motion; fades still play.

// glassPress is a capsule button giving under the pointer.
var glassPress = ui.Animation{Spring: ui.SpringOptions{Duration: 160 * time.Millisecond}}

// glassState is what the layout keeps across frames.
type glassState struct {
	// panelsW is how wide the sidebar card and the list show in this frame,
	// on their way in or out included.
	panelsW float32
}

func (a *App) glassState() *glassState {
	return Local(a, "glass", func() *glassState { return &glassState{} })
}

// ---------- Material ----------

// glassLook is a piece of glass: its fill, the light along its rim and top
// edge, its outer edge, and a near and a far shadow.
type glassLook struct {
	fill, rim, top, edge ui.Color
	near, far            Shadow
}

func (a *App) glassMaterial() glassLook {
	return a.glassMaterialOf(false)
}

// glassCardMaterial is the sidebar card: a level of its own, a shade off
// the list it floats over, with a hairline and a soft shadow at its edge.
func (a *App) glassCardMaterial() glassLook {
	p := a.P()
	if p.Dark {
		return glassLook{
			fill: p.BgSidebar,
			rim:  ui.RGBA(255, 255, 255, 0.06),
			edge: ui.RGBA(0, 0, 0, 0.5),
			near: Shadow{0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.3)},
		}
	}
	return glassLook{
		fill: p.BgSidebar,
		edge: ui.RGBA(0, 0, 0, 0.05),
		near: Shadow{0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.05)},
	}
}

// glassCapsuleMaterial is a capsule on the page's top bar, which has the
// page's own background: in light, a flat gray a shade under the white, so
// the tabs and buttons still read.
func (a *App) glassCapsuleMaterial() glassLook {
	p := a.P()
	if p.Dark {
		return a.glassMaterial()
	}
	return glassLook{fill: p.Surface2, edge: ui.RGBA(0, 0, 0, 0.04)}
}

func (a *App) glassMaterialOf(card bool) glassLook {
	if a.P().Dark {
		return glassLook{
			fill: ui.Hex("#2b2c31").Alpha(0.74),
			rim:  ui.RGBA(255, 255, 255, 0.07),
			top:  ui.RGBA(255, 255, 255, 0.09),
			edge: ui.RGBA(0, 0, 0, 0.6),
			near: Shadow{0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.24)},
			far:  Shadow{0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.32)},
		}
	}
	fill := ui.RGBA(255, 255, 255, 0.76)
	if card {
		fill = ui.RGBA(242, 242, 245, 0.72)
	}
	return glassLook{
		fill: fill,
		rim:  ui.RGBA(255, 255, 255, 0.8),
		top:  ui.RGBA(255, 255, 255, 1),
		edge: ui.RGBA(0, 0, 0, 0.075),
		near: Shadow{0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.05)},
		far:  Shadow{0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.07)},
	}
}

func (g glassLook) apply(e ui.Element) ui.Element {
	e.Background(g.fill)
	if g.rim.A > 0 {
		e.InsetShadow(0, 0, 0, 0.5, g.rim)
	}
	if g.top.A > 0 {
		e.InsetShadow(0, 1, 0, 0, g.top)
	}
	e.Shadow(0, 0, 0, 0.5, g.edge)
	g.near.Apply(e)
	if g.far.Color.A > 0 {
		g.far.Apply(e)
	}
	return e
}

// glassCapsule is a pill of glass around controls in the toolbar row. It
// eases to its new width as tabs open and close.
func (a *App) glassCapsule(c *ui.Context, children func()) ui.Element {
	e := ui.Row(c).Height(32).Shrink(0).Padding(0, 3).Gap(2).Radius(16).AlignItems(ui.Center).
		Transition(ui.ElementTransition{Width: true, Animation: &animSlide})
	a.glassCapsuleMaterial().apply(e)
	return e.Children(children)
}

// ---------- The window ----------

// glassWorkspace is [card | list | page]. The card and the list hide and
// show as one sheet sliding out to the left; collapsed, they keep their
// state (scroll, a search typed).
func (a *App) glassWorkspace(c *ui.Context, off bool) {
	st := a.glassState()
	full := a.Prefs.SideW + a.Prefs.ListW
	target := float32(1)
	if off {
		target = 0
	}
	panels := ui.Row(c.Key("glass-panels")).Shrink(0).ClipX().AlignItems(ui.Stretch)
	t := panels.AnimateTo("open", target, animPanel)
	st.panelsW = full * t
	panels.Width(st.panelsW).Hidden(off && panels.Settled("open")).Children(func() {
		ui.Row(c).Width(full).Shrink(0).AlignItems(ui.Stretch).Translate(st.panelsW-full, 0).Children(func() {
			a.glassDock(c)
			if !off {
				a.resizer(c, "side", &a.Prefs.SideW, 180, 360)
			}
			a.glassListCol(c)
		})
	})
	if !off {
		a.resizer(c, "list", &a.Prefs.ListW, 200, 560)
	}
	a.mainCol(c)
}

// glassDock is the floating card around the source list, a gap in from the
// window's edges, on the list's level.
func (a *App) glassDock(c *ui.Context) {
	ui.Row(c).Width(a.Prefs.SideW).Shrink(0).Padding(GlassGap, 0, GlassGap, GlassGap).Background(a.P().BgList).AlignItems(ui.Stretch).Children(func() {
		card := ui.Column(c).Grow(1).MinWidth(0).Radius(GlassRadius).AlignItems(ui.Stretch)
		a.glassCardMaterial().apply(card)
		card.Children(func() { a.sidebar(c) })
	})
}

// glassListCol is the module's list, its title larger; its shade alone
// sets it off from the white page, with no line between.
func (a *App) glassListCol(c *ui.Context) {
	p := a.P()
	sv := a.SectionView(a.Section)
	ui.Column(c.Key("list-" + string(a.Section))).Width(a.Prefs.ListW).Shrink(0).Background(p.BgList).AlignItems(ui.Stretch).Children(func() {
		if sv == nil {
			return
		}
		a.ColHeaderCount(c, sv.ListTitle(), listCount(sv), func() { sv.ListActions(c) })
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
	})
}

// glassRevealW is the room the reveal button and its gap take after the
// traffic lights.
func glassRevealW(c *ui.Context) float32 { return insetLeft(c, 0) + 8 + 36 + 8 }

// glassRevealInset is how far the page's top bar starts in to clear the
// reveal button: by as much as the panels sliding away leave uncovered.
func (a *App) glassRevealInset(c *ui.Context) float32 {
	if a.Focus || !a.PanelCollapsed {
		return 0
	}
	return max(0, glassRevealW(c)-8-a.glassState().panelsW)
}

// glassRevealButton shows the card and the list again: a capsule after the
// traffic lights, once the panels are out of the way.
func (a *App) glassRevealButton(c *ui.Context) {
	if !a.PanelCollapsed || a.Focus || a.glassState().panelsW > glassRevealW(c) {
		return
	}
	cap := a.glassCapsule(c.Key("glass-reveal"), func() {
		if a.toolBtn(c, "panel-left", "显示边栏和列表  ⌘\\", shapeCapsule, false).Clicked() {
			a.PanelCollapsed = false
		}
	})
	cap.Absolute().Top((TitlebarH - 32) / 2).Left(insetLeft(c, 0) + 8).ZIndex(6).
		Transition(ui.ElementTransition{Animation: &animPop, Enter: &ui.Motion{Scale: 0.9}, Exit: &ui.Motion{Scale: 0.9}, ExitDuration: motionHover})
}

// ---------- Rows and selection ----------

// glassSelColor is the selection's tint: the accent, gray while the window
// is in the background, as the system's lists do.
func (a *App) glassSelColor(c *ui.Context) ui.Color {
	if !c.WindowActive() {
		return a.macTone().Sel
	}
	return a.P().GlassSel
}

// glassSelection paints a row's selection, built first among the row's
// children: one piece per list (scope) that glides from the row selected
// before to this one.
func (a *App) glassSelection(c *ui.Context, scope any, radius float32) ui.Element {
	return a.selFill(c, scope, radius, a.glassSelColor(c))
}

// glassRowMark marks a table's selected row, built first among its
// children: the selection, gliding within scope.
func (a *App) glassRowMark(c *ui.Context, scope any) {
	a.glassSelection(c, scope, RadiusLg)
}

// glassListScope is the list column's selection: its own in each section
// and ledger view, so that it glides within a list, never across lists.
func (a *App) glassListScope() string {
	if a.Section == SecLedger {
		return "list:ledger:" + string(a.LedgerView)
	}
	return "list:" + string(a.Section)
}

// glassRowStates gives a row its hover and press, fading in and out; the
// selected row's tint is glassSelection.
func (a *App) glassRowStates(r ui.Element, active bool) {
	p := a.P()
	switch {
	case active:
	case r.Pressed():
		r.Background(p.Active)
	case r.Hovered():
		r.Background(p.Hover)
	}
	r.Transition(ui.ElementTransition{Colors: true, Duration: motionHover})
}

// glassListRow is ListRow in 液态玻璃.
func (a *App) glassListRow(c *ui.Context, active bool, children func()) ui.Element {
	r := ui.ButtonBase(c).FillWidth().Padding(8).Radius(RadiusLg).AlignItems(ui.Stretch).Justify(ui.Start)
	a.glassRowStates(r, active)
	return r.Children(func() {
		if active {
			a.glassSelection(c, a.glassListScope(), RadiusLg)
		}
		children()
	})
}

// glassTab gives a tab in the capsule its states; the open tab's tint glides to the next one opened, and tabs open
// and close by growing from and shrinking to nothing.
func (a *App) glassTab(tab ui.Element, on bool) {
	p := a.P()
	switch {
	case on:
	case tab.Pressed():
		tab.Background(p.Active)
	case tab.Hovered():
		tab.Background(p.Hover)
	}
	tab.Transition(ui.ElementTransition{
		Animation: &animSlide,
		Enter:     &ui.Motion{Collapse: true},
		Exit:      &ui.Motion{Collapse: true},
	})
}

// glassButton fades a button's hover and press; a capsule's buttons give a
// little under the pointer, as glass does.
func (a *App) glassButton(b ui.Element, press bool) {
	b.Transition(ui.ElementTransition{Colors: true, Duration: motionHover})
	if press {
		pose := ui.Pose{}
		if b.Pressed() {
			pose.Scale = 0.92
		}
		b.AnimatePose(pose, glassPress)
	}
}

// ---------- Popups ----------

// glassAppear brings e in as it first shows: a panel rises a little from
// smaller and transparent, a backdrop (panel false) only fades.
func (a *App) glassAppear(c *ui.Context, e ui.Element, panel bool) {
	from := ui.Pose{Fade: 1}
	if panel {
		from.Scale, from.Y = 0.97, -4
		e.Radius(GlassRadius).Clip()
	}
	enterWith(c, e, from, animPop)
}

// glassEnter poses e at from in the first frame it shows and moves it to
// its place from there.
func glassEnter(c *ui.Context, e ui.Element, from ui.Pose, anim ui.Animation) {
	in := ui.Local(e, "glass-in", func() bool { return false })
	pose := ui.Pose{}
	if !*in {
		*in, pose = true, from
		c.Invalidate()
	}
	e.AnimatePose(pose, anim)
}

// glassToastMotion is a toast rising into place and falling away.
var glassToastMotion = ui.ElementTransition{
	Animation:    &animPop,
	Enter:        &ui.Motion{Y: 12, Scale: 0.96},
	Exit:         &ui.Motion{Y: 8, Scale: 0.96},
	ExitDuration: 160 * time.Millisecond,
	ExitEase:     ui.EaseIn,
}

// ---------- Focus mode ----------

// glassFocusExit is the way out of focus mode: a capsule where the view
// buttons were, quiet until the pointer comes to it.
func (a *App) glassFocusExit(c *ui.Context) {
	p := a.P()
	b := ui.ButtonBase(c.Key("glass-focus-exit")).Absolute().Top((TitlebarH-32)/2).Right(8).
		Height(32).Padding(0, 8, 0, 14).Gap(8).Radius(16).AlignItems(ui.Center).Label("退出专注").Tooltip("退出专注  esc")
	a.glassCapsuleMaterial().apply(b)
	pose := ui.Pose{Fade: 0.45}
	if b.Hovered() {
		pose = ui.Pose{}
	}
	b.AnimatePose(pose, animPop)
	b.Transition(ui.ElementTransition{Animation: &animPop, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
	b.Children(func() {
		Txt(c, "退出专注", FsSm, p.Text2).NoWrap()
		a.Kbd(c, "esc")
	})
	if b.Clicked() {
		a.SetFocus(false)
	}
}

// glassPeekSheet is focus mode's left edge in 液态玻璃: the card and the
// list, each a sheet of glass over the page.
func (a *App) glassPeekSheet(c *ui.Context) {
	p := a.P()
	sheet := ui.Row(c).Padding(GlassGap).Gap(GlassGap).AlignItems(ui.Stretch)
	sheet.Children(func() {
		card := ui.Column(c).Width(a.Prefs.SideW - 2*GlassGap).Radius(GlassRadius).AlignItems(ui.Stretch).Background(p.BgSidebar)
		a.glassMaterial().apply(card).Background(p.BgSidebar)
		p.ShadowLg.Apply(card)
		card.Children(func() { a.sidebar(c) })
		if sv := a.SectionView(a.Section); sv != nil {
			col := ui.Column(c).Width(a.Prefs.ListW).Radius(GlassRadius).Background(p.BgMain).AlignItems(ui.Stretch).Clip()
			a.glassMaterial().apply(col).Background(p.BgMain)
			p.ShadowLg.Apply(col)
			col.Children(func() {
				a.ColHeader(c, sv.ListTitle(), func() { sv.ListActions(c) })
				ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
			})
		}
	})
}

// ---------- Pages ----------

// glassFlat takes the rules off elements in 液态玻璃, which separates with
// whitespace and small headings: figures in a strip, a table beside another.
func (a *App) glassFlat(es ...ui.Element) {
	for _, e := range es {
		e.BorderWidth(0, 0, 0, 0)
	}
}

// glassField makes a line that takes text over a table (新建待办) a recessed
// field of its own in 液态玻璃, instead of a ruled strip.
func (a *App) glassField(e ui.Element) {
	e.BorderWidth(0, 0, 0, 0).Height(CtlLg).Margin(8, 12, 4, 12).Padding(0, 4, 0, 10).Radius(RadiusLg).Background(a.macTone().Field)
}

// glassTableRow is a table's row in 液态玻璃: rounded and inset, its text
// where it was, with no rule under it; hover fades.
func (a *App) glassTableRow(e ui.Element) {
	if a.glassInset(e) {
		e.Padding(0, 8)
	}
}

// glassInset takes the rule off a table's row or head in 液态玻璃, insets
// it and rounds it; it reports whether it did.
func (a *App) glassInset(e ui.Element) bool {
	e.BorderWidth(0, 0, 0, 0).Margin(0, 8).Radius(RadiusLg)
	return true
}

// ---------- The split pane ----------

// glassSplitPane is the right-hand document: no rule beside it, the one
// line of the layout being the list's; it fades in as it opens.
func (a *App) glassSplitPane(e ui.Element) {
	e.BorderWidth(0, 0, 0, 0).Transition(ui.ElementTransition{Animation: &animPop, Colors: true, Enter: &ui.Motion{}})
}

// glassSplitHandle shows where the panes meet only while the pointer is on
// the handle or drags it: a thin line in the accent, fading in and out.
func (a *App) glassSplitHandle(c *ui.Context, h ui.Element) {
	p := a.P()
	on := h.Hovered() || h.Dragging()
	h.Children(func() {
		grip := ui.Box(c.Key("grip")).Absolute().Left(1).Top(0).Bottom(0).Width(3).Radius(2).PassThrough().
			Transition(ui.ElementTransition{Colors: true, Duration: motionHover})
		if on {
			grip.Background(p.AccentLine)
		} else {
			grip.Background(ui.Transparent)
		}
	})
}

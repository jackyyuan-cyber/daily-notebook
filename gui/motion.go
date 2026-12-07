package gui

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// The app's motion, shared by every layout. The timing follows macOS:
// hover and press colors fade over 120 ms; selections, segment thumbs and
// tabs glide on a spring without bounce, so one already moving (j/k down a
// list) turns smoothly instead of starting over; the sidebar, the list and
// the split pane slide on a slightly longer one; dialogs, the palette and
// popovers come in over 150–160 ms and leave quicker. Nothing bounces.
// While the desktop asks for less motion MyGo shows moves at once and
// keeps only the fades.

const (
	motionHover   = 120 * time.Millisecond
	motionMove    = 200 * time.Millisecond
	motionOverlay = 160 * time.Millisecond
	motionExit    = 110 * time.Millisecond
)

// easeStandard is the curve of the app's motion, AppKit's standard one:
// off quickly, settling gently.
var easeStandard = ui.CubicBezier(0.2, 0, 0, 1)

var (
	// animHover fades hover and press colors.
	animHover = ui.Animation{Duration: motionHover, Ease: easeStandard, NonMotion: true}
	// animMove moves a value along the standard curve: a scroll that
	// reveals a row, a bar folding away.
	animMove = ui.Animation{Duration: motionMove, Ease: easeStandard}
	// animSlide sends what j/k and clicks move from place to place: a
	// selection, a segment's thumb, a tab.
	animSlide = ui.Animation{Spring: ui.SpringOptions{Duration: 240 * time.Millisecond}}
	// animPanel slides the sidebar, the list and the split pane in and out.
	animPanel = ui.Animation{Spring: ui.SpringOptions{Duration: 260 * time.Millisecond}}
	// animPop brings in what pops up: 液态玻璃's panels, toasts.
	animPop = ui.Animation{Spring: ui.SpringOptions{Duration: 220 * time.Millisecond}}

	// hoverFade fades an element's background and border colors.
	hoverFade = ui.ElementTransition{Colors: true, Duration: motionHover, Ease: easeStandard}
)

// fadeHover fades e's hover and press colors.
func (a *App) fadeHover(e ui.Element) ui.Element { return e.Transition(hoverFade) }

// fadeColor is the color c for a glyph or text of e, fading to it.
func (a *App) fadeColor(e ui.Element, key string, c ui.Color) ui.Color {
	return e.AnimateColor(key, c, animHover)
}

// ---------- Selections ----------

// selMatch names one list's selection (the sidebar, a section's list, the
// palette, a tab strip): one per list on screen, so a selection glides
// within its list and never flies to another.
type selMatch struct{ scope any }

// segMatch names one segmented control's thumb.
type segMatch struct{ scope any }

// selFill paints a row's selection under its content, gliding there from
// the row selected before in the same scope. Build it first among the
// row's children; the row should paint under its siblings (ZIndex(-1)) so
// that on its way the selection passes under the rows it crosses.
func (a *App) selFill(c *ui.Context, scope any, radius float32, color ui.Color) ui.Element {
	t := ui.ElementTransition{Animation: &animSlide, Position: true, Size: true}
	// Focus mode's peeking panels draw a second copy of the columns; one
	// element at a time may hold a Match.
	if !a.Focus {
		t.Match = selMatch{scope}
	}
	return ui.Box(c.Key("sel")).Absolute().Left(0).Top(0).Right(0).Bottom(0).ZIndex(-1).Radius(radius).
		Background(color).PassThrough().Transition(t)
}

// ---------- Overlays ----------

// enter brings e in from a pose (a few DIPs off, faded), once, as it
// first shows, after delay. Under reduced motion it only fades.
func enter(c *ui.Context, e ui.Element, from ui.Pose, delay time.Duration) {
	enterWith(c, e, from, ui.Animation{Duration: motionOverlay, Ease: easeStandard, Delay: delay})
}

// enterWith is enter along an animation of its own.
func enterWith(c *ui.Context, e ui.Element, from ui.Pose, anim ui.Animation) {
	entered := ui.Local(e, "entered", func() bool { return false })
	pose := ui.Pose{}
	if !*entered {
		pose, *entered = from, true
		c.Invalidate()
	}
	e.AnimatePose(pose, anim)
}

// dialogExit fades a dialog out as it closes: a copy of its backdrop,
// the panel in it, goes transparent, as AppKit's sheets and alerts go.
var dialogExit = ui.ElementTransition{
	Colors:       true,
	ExitDuration: 120 * time.Millisecond,
	ExitEase:     ui.EaseIn,
	Exit:         &ui.Motion{},
}

// dialogEnter is how every dialog and the palette come and go: the dimmed
// window fades in, the panel with it from 4px higher; closed, both fade out.
func dialogEnter(c *ui.Context, backdrop, panel ui.Element) {
	enter(c, backdrop, ui.Pose{Fade: 1}, 0)
	enter(c, panel, ui.Pose{Y: -4}, 0)
	backdrop.Transition(dialogExit)
}

// overlayIn is how the palette, the dialogs and 记一笔 come and go: as
// dialogEnter in every layout, except that 液态玻璃's panel is rounder and
// rises from a touch smaller, as glass does.
func (a *App) overlayIn(c *ui.Context, backdrop, panel ui.Element) {
	if a.Layout() != LayoutGlass {
		dialogEnter(c, backdrop, panel)
		return
	}
	panel.Radius(GlassRadius).Clip()
	enter(c, backdrop, ui.Pose{Fade: 1}, 0)
	enterWith(c, panel, ui.Pose{Y: -4, Scale: 0.97}, animPop)
	backdrop.Transition(dialogExit)
}

// popMotion is how menus and popovers come and go: in from 4px towards
// what opened them, a little smaller, and out the same way, quicker, as
// AppKit's menus and popovers. Flip mirrors it for one that opened above.
var popMotion = ui.ElementTransition{
	Duration:     150 * time.Millisecond,
	Ease:         easeStandard,
	ExitDuration: 100 * time.Millisecond,
	ExitEase:     ui.EaseIn,
	Enter:        &ui.Motion{Scale: 0.96, Y: -4, Flip: true},
	Exit:         &ui.Motion{Scale: 0.96, Y: -4, Flip: true},
}

// popIn gives an attached panel (a popover, a drawn menu, a suggestion
// list) popMotion, scaling from the edge nearest what it is attached to.
func popIn(panel ui.Element) { panel.AttachedOrigin().Transition(popMotion) }

// popMenu is the options of every menu MyGo draws in the window.
var popMenu = ui.PopoverMenuOptions{Panel: popIn}

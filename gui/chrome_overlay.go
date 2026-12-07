package gui

import (
	"github.com/egoist/mygo/ui"
)

// What the chrome shows over the window: in focus mode, the edges that
// bring the chrome back while the pointer rests on them; with the panels
// hidden, the button that shows them again; and the toasts.

// peek is which of focus mode's edges show their chrome.
type peek struct{ left, top bool }

func init() {
	registerOverlay(5, func(a *App, c *ui.Context) {
		a.revealButton(c)
		a.focusPeek(c)
	})
	registerOverlay(1000, func(a *App, c *ui.Context) { a.toaster(c) })
}

// Peeking reports whether focus mode shows the chrome of an edge ("left",
// "top" or "bottom") as the pointer rests on it.
func (a *App) Peeking(edge string) bool {
	pk := Local(a, "peek", func() *peek { return &peek{} })
	if !a.Focus {
		return false
	}
	switch edge {
	case "left":
		return pk.left
	case "top":
		return pk.top
	}
	return false
}

// revealButton shows the source list and the list again, in the toolbar
// now under the traffic lights.
func (a *App) revealButton(c *ui.Context) { a.glassRevealButton(c) }

// focusPeek: resting the pointer on an edge brings that side back, floating
// over the page, until the pointer leaves it.
func (a *App) focusPeek(c *ui.Context) {
	pk := Local(a, "peek", func() *peek { return &peek{} })
	if !a.Focus {
		*pk = peek{}
		return
	}
	p := a.P()
	ui.Overlay(c, func() {
		zone := func(key string) ui.Element {
			z := ui.Box(c.Key("peek-" + key)).Absolute()
			switch key {
			case "left":
				z.Left(0).Top(0).Bottom(0).Width(14)
			case "top":
				z.Left(0).Right(0).Top(0).Height(10)
			}
			return z
		}
		show := func(on *bool, z ui.Element, panel func() ui.Element) {
			if z.Hovered() {
				*on = true
			}
			if !*on {
				return
			}
			e := panel()
			if !e.Hovered() && !z.Hovered() {
				*on = false
				c.Invalidate()
			}
		}

		left := zone("left")
		show(&pk.left, left, func() ui.Element {
			e := ui.Row(c.Key("peek-left-panel")).Absolute().Left(0).Top(0).Bottom(0).AlignItems(ui.Stretch).ZIndex(20)
			e.Children(func() { a.glassPeekSheet(c) })
			glassEnter(c, e, ui.Pose{X: -24, Fade: 1}, animPanel)
			return e
		})

		top := zone("top")
		show(&pk.top, top, func() ui.Element {
			e := ui.Column(c.Key("peek-top-panel")).Absolute().Left(0).Right(0).Top(0).AlignItems(ui.Stretch).Background(p.BgMain).ZIndex(20)
			a.glassAppear(c, e, false)
			e.Children(func() { a.peekDocBar(c) })
			return e
		})

	})
}

// peekDocBar is the documents' toolbar in focus mode, clearing the
// traffic lights.
func (a *App) peekDocBar(c *ui.Context) {
	a.headerBand(ui.Row(c).Height(TitlebarH).Shrink(0).Padding(0, 8, 0, insetLeft(c, 0)+8).Gap(8).AlignItems(ui.Center).DragWindow()).Children(func() {
		if len(a.Tabs) > 0 {
			a.glassCapsule(c, func() { a.tabBar(c) }).MinWidth(0).Shrink(1)
		}
		ui.Spacer(c)
		a.docState(c)
		a.glassCapsule(c, func() { a.docViewButtons(c) })
	})
}

// toaster draws the toasts as Toast.tsx did: one at a time, the newest, an
// inverted pill at the bottom center with its action and a close button.
func (a *App) toaster(c *ui.Context) {
	p := a.P()
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		viewport.Justify(ui.End).AlignItems(ui.Center).Padding(0, 0, 20, 0)
		if len(toasts) == 0 {
			return
		}
		t := toasts[len(toasts)-1]
		bg, fg := p.Text, p.BgMain
		if t.Type == "error" {
			bg, fg = p.Red, ui.Hex("#ffffff")
		}
		action := p.Accent
		if p.Dark {
			action = p.AccentHover
		}
		tb := ui.ToastBase(c.Key(t.ID), t)
		tb.Root.Row().Height(36).Padding(0, 4, 0, 16).Gap(4).Radius(18).Background(bg).AlignItems(ui.Center)
		p.ShadowLg.Apply(tb.Root)
		tb.Root.Transition(glassToastMotion)
		tb.Root.Children(func() {
			Txt(c, t.Title, Fs, fg).NoWrap().Margin(0, 8, 0, 0)
			if t.Action != "" {
				b := tb.ActionButton().Height(Ctl).Padding(0, 8).Radius(Radius)
				if b.Hovered() {
					b.Background(fg.Alpha(0.14))
				}
				b.Children(func() { Txt(c, t.Action, Fs, action).FontWeight(600).NoWrap() })
			}
			x := tb.CloseButton().Size(Ctl, Ctl).Radius(Ctl / 2).Label("关闭").Tooltip("关闭")
			if x.Hovered() {
				x.Background(fg.Alpha(0.14))
			}
			x.Children(func() { ui.Icon(c, Icon("x")).Size(13, 13).TextColor(fg).Opacity(0.6) })
		})
	})
}

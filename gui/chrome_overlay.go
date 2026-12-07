package gui

import (
	"github.com/egoist/mygo/ui"
)

// What the chrome shows over the layout (App.tsx): in focus mode, the
// edges that bring the chrome back while the pointer rests on them; in
// 备忘录 and 液态玻璃 with the panels hidden, the button that shows them
// again; and the toasts (Toast.tsx).

// peek is which of focus mode's edges show their chrome.
type peek struct{ left, top, bottom bool }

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
	case "bottom":
		return pk.bottom
	}
	return false
}

// revealButton shows the source list and the list again, in the toolbar
// now under the traffic lights (邮件 has it in its own toolbar).
func (a *App) revealButton(c *ui.Context) {
	l := a.Layout()
	if !l.Mac() || l == LayoutMail || l == LayoutMac || !a.PanelCollapsed || a.Focus {
		return // 备忘录 has its own (macReveal)
	}
	b := a.toolBtn(c, "panel-left", "显示边栏和列表  ⌘\\", shapeSm, false)
	b.Absolute().Top((l.Titlebar() - CtlSm) / 2).Left(insetLeft(c, 0) + 8).ZIndex(6)
	if b.Clicked() {
		a.PanelCollapsed = false
	}
}

// focusPeek: resting the pointer on an edge brings that side back, floating
// over the page, until the pointer leaves it.
func (a *App) focusPeek(c *ui.Context) {
	pk := Local(a, "peek", func() *peek { return &peek{} })
	if !a.Focus {
		*pk = peek{}
		return
	}
	p := a.P()
	l := a.Layout()
	ui.Overlay(c, func() {
		zone := func(key string) ui.Element {
			z := ui.Box(c.Key("peek-" + key)).Absolute()
			switch key {
			case "left":
				z.Left(0).Top(0).Bottom(0).Width(14)
			case "top":
				z.Left(0).Right(0).Top(0).Height(10)
			case "bottom":
				z.Left(0).Right(0).Bottom(0).Height(10)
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
			e.Children(func() {
				switch l {
				case LayoutConsole:
					a.rail(c)
				case LayoutGlass:
					ui.Row(c).Padding(GlassGap).AlignItems(ui.Stretch).Children(func() {
						card := ui.Column(c).Width(a.Prefs.SideW - 2*GlassGap).Radius(GlassRadius).AlignItems(ui.Stretch).Background(p.BgSidebar)
						p.ShadowLg.Apply(card)
						card.Children(func() { a.macSidebar(c, 0) })
					})
				default:
					ui.Row(c).Background(p.BgSidebar).AlignItems(ui.Stretch).Children(func() { a.macSidebar(c, a.Prefs.SideW) })
				}
				if sv := a.SectionView(a.Section); sv != nil {
					col := ui.Column(c).Width(a.Prefs.ListW).Background(p.BgList).AlignItems(ui.Stretch).BorderWidth(0, 1, 0, 0).BorderColor(p.Border)
					if l.Mac() {
						col.Background(p.BgMain)
					}
					col.Children(func() {
						if l == LayoutMail {
							a.mailListHead(c, sv).Height(MailBarH).Shrink(0).DragWindow()
						} else {
							a.ColHeader(c, sv.ListTitle(), func() { sv.ListActions(c) })
						}
						ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
					})
				}
			})
			if l != LayoutGlass {
				p.ShadowLg.Apply(e)
			}
			return e
		})

		top := zone("top")
		show(&pk.top, top, func() ui.Element {
			e := ui.Column(c.Key("peek-top-panel")).Absolute().Left(0).Right(0).Top(0).AlignItems(ui.Stretch).Background(p.BgMain).ZIndex(20)
			e.Children(func() {
				switch l {
				case LayoutConsole:
					a.titleBar(c)
					a.tabBar(c)
				case LayoutMail:
					a.mailToolbar(c)
					a.tabBar(c)
				default:
					a.peekDocBar(c)
				}
			})
			return e
		})

		if l == LayoutConsole || l == LayoutMail {
			bottom := zone("bottom")
			show(&pk.bottom, bottom, func() ui.Element {
				e := ui.Column(c.Key("peek-bottom-panel")).Absolute().Left(0).Right(0).Bottom(0).AlignItems(ui.Stretch).Background(p.BgMain).ZIndex(20)
				e.Children(func() {
					if l == LayoutConsole {
						a.statusBar(c)
					} else {
						a.mailPathBar(c)
					}
				})
				return e
			})
		}
	})
}

// peekDocBar is the documents' toolbar of 备忘录 and 液态玻璃 in focus
// mode, clearing the traffic lights.
func (a *App) peekDocBar(c *ui.Context) {
	p := a.P()
	l := a.Layout()
	bar := ui.Row(c).Height(l.Titlebar()).Shrink(0).Padding(0, 8, 0, insetLeft(c, 0)+8).AlignItems(ui.Center).DragWindow()
	if l == LayoutGlass {
		bar.Gap(8).Children(func() {
			if len(a.Tabs) > 0 {
				a.glassCapsule(c, func() { a.tabBar(c) }).MinWidth(0).Shrink(1)
			}
			ui.Spacer(c)
			a.docState(c)
			a.glassCapsule(c, func() { a.docViewButtons(c) })
		})
		return
	}
	bar.BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Stretch).Children(func() { a.tabBar(c) })
		ui.Row(c).Padding(0, 0, 0, 16).Gap(2).AlignItems(ui.Center).Children(func() {
			a.docState(c)
			a.docViewButtons(c)
		})
	})
}

// glassCapsule is 液态玻璃's .capsule: a pill of glass around controls.
func (a *App) glassCapsule(c *ui.Context, children func()) ui.Element {
	p := a.P()
	fill, rim, edge, shadow := ui.Hex("#ffffff").Alpha(0.72), ui.RGBA(255, 255, 255, 0.7), ui.RGBA(0, 0, 0, 0.1), ui.RGBA(0, 0, 0, 0.08)
	if p.Dark {
		fill, rim, edge, shadow = ui.Hex("#2a2b2f").Alpha(0.70), ui.RGBA(255, 255, 255, 0.09), ui.RGBA(0, 0, 0, 0.5), ui.RGBA(0, 0, 0, 0.3)
	}
	return ui.Row(c).Height(32).Shrink(0).Padding(0, 3).Gap(2).Radius(16).Background(fill).AlignItems(ui.Center).
		InsetShadow(0, 0, 0, 0.5, rim).Shadow(0, 0, 0, 0.5, edge).Shadow(0, 4, 16, 0, shadow).Children(children)
}

// toaster draws the toasts as Toast.tsx did: one at a time, the newest, an
// inverted pill at the bottom center with its action and a close button.
func (a *App) toaster(c *ui.Context) {
	p := a.P()
	ui.ToastViewportBase(c, func(viewport ui.Element, toasts []ui.Toast) {
		bottom := float32(20)
		if a.Layout() == LayoutMail && isDocSection(a.Section) && !a.Focus {
			bottom += StatusH // over 邮件's path bar
		}
		viewport.Justify(ui.End).AlignItems(ui.Center).Padding(0, 0, bottom, 0)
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
		tb.Root.Row().Height(36).Padding(0, 4, 0, 16).Gap(4).Radius(RadiusLg).Background(bg).AlignItems(ui.Center)
		p.ShadowLg.Apply(tb.Root)
		tb.Root.Transition(ui.ElementTransition{Enter: &ui.Motion{Y: 4}, Exit: &ui.Motion{Y: 4}})
		tb.Root.Children(func() {
			Txt(c, t.Title, Fs, fg).NoWrap().Margin(0, 8, 0, 0)
			if t.Action != "" {
				b := tb.ActionButton().Height(Ctl).Padding(0, 8).Radius(Radius)
				if b.Hovered() {
					b.Background(fg.Alpha(0.14))
				}
				b.Children(func() { Txt(c, t.Action, Fs, action).FontWeight(600).NoWrap() })
			}
			x := tb.CloseButton().Size(Ctl, Ctl).Radius(Radius).Label("关闭").Tooltip("关闭")
			if x.Hovered() {
				x.Background(fg.Alpha(0.14))
			}
			x.Children(func() { ui.Icon(c, Icon("x")).Size(13, 13).TextColor(fg).Opacity(0.6) })
		})
	})
}

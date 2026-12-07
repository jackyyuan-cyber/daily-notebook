package gui

import (
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// 备忘录 (LayoutMac): the window as Notes on macOS draws it. Three columns
// under one 52pt unified toolbar, each drawing its own part of it: the
// source list over the window's sidebar material, the list, and the page.
// Everything here is this layout's alone; 邮件 and 液态玻璃 share the
// source list in chrome.go, which hands over to macSourceList here.
//
// Motion is short and plain, as AppKit's is: panels slide (240 ms), the
// selection glides from row to row (180 ms), hovers fade (120 ms), folders
// fold their rows away, dialogs and the palette come in with a fade and a
// 4px drop. MyGo holds all of it still while the system asks for less motion.

// macEase is AppKit's standard curve: off quickly, settling gently.
var macEase = ui.CubicBezier(0.2, 0, 0, 1)

var (
	macPanelAnim = ui.Animation{Duration: 240 * time.Millisecond, Ease: macEase}
	macQuickAnim = ui.Animation{Duration: 120 * time.Millisecond, Ease: ui.EaseOut}
)

// macHover fades a row's or a button's background in and out.
var macHover = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond}

// macRowMotion is a source-list row: its hover fades, it moves when rows
// come and go above it, and it folds away and back with its folder.
var macRowMotion = ui.ElementTransition{
	Position: true, Colors: true,
	Duration: 180 * time.Millisecond, Ease: macEase,
	Enter: &ui.Motion{Collapse: true},
	Exit:  &ui.Motion{Collapse: true},
}

// macSelMatch names the one selection of a column (the source list, a
// module's list, the tab strip), which glides from the row it left.
type macSelMatch struct{ scope string }

// macSel draws the selection behind a row's content: built first in it, it
// fills the row and glides there from the row selected before.
func (a *App) macSel(c *ui.Context, scope string, color ui.Color) {
	t := ui.ElementTransition{Position: true, Size: true, Colors: true, Duration: 180 * time.Millisecond, Ease: macEase}
	// Focus mode's peeking panels draw a second copy of the columns; one
	// element at a time may hold a Match.
	if !a.Focus {
		t.Match = macSelMatch{scope}
	}
	ui.Box(c.Key("mac-sel")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(Radius).Background(color).ZIndex(-1).PassThrough().Transition(t)
}

// macEnter brings an overlay in (the palette, a dialog): from 4px higher
// and transparent, once, as it first shows.
func (a *App) macEnter(c *ui.Context, e ui.Element) { a.macEnterAfter(c, e, 0) }

// macEnterAfter is macEnter after a delay.
func (a *App) macEnterAfter(c *ui.Context, e ui.Element, delay time.Duration) {
	if a.Layout() != LayoutMac {
		return
	}
	entered := ui.Local(e, "mac-entered", func() bool { return false })
	pose := ui.Pose{}
	if !*entered {
		pose, *entered = ui.Pose{Y: -4, Fade: 1}, true
		c.Invalidate()
	}
	e.AnimatePose(pose, ui.Animation{Duration: 160 * time.Millisecond, Ease: macEase, Delay: delay})
}

// ---------- The window ----------

// macWorkspace is the row under the toolbars: the source list and the list,
// which slide away to the left with ⌘\ and in focus mode, then the page.
func (a *App) macWorkspace(c *ui.Context) {
	off := a.PanelCollapsed || a.Focus
	sideW, listW := a.macWidths(c)
	a.macSlide(c, "side", sideW, off, func() { a.macSourceList(c, sideW) })
	if !off {
		a.resizer(c, "side", &a.Prefs.SideW, 180, 360)
	}
	a.macSlide(c, "list", listW, off, func() { a.macListCol(c) })
	if !off {
		a.resizer(c, "list", &a.Prefs.ListW, 200, 560)
	}
	a.mainCol(c)
}

// macWidths are the source list's and the list's widths: as dragged, but
// giving way in a narrow window so the page keeps room to write in (the
// list first, down to 264, which still holds the ledger's month switch and
// its buttons, then the source list, down to 180).
func (a *App) macWidths(c *ui.Context) (side, list float32) {
	side, list = a.Prefs.SideW, a.Prefs.ListW
	w, _ := c.Size()
	const page = 440
	if over := side + list + page - w; over > 0 {
		cut := min(over, max(0, list-264))
		list -= cut
		over -= cut
		side -= min(over, max(0, side-180))
	}
	return side, list
}

// macSlide is a column that slides out to the left as it closes: its
// width goes to zero over its content, which keeps its own width and is
// clipped at its left. Hidden once closed, it keeps its state (scroll, a
// search typed). Dragged or squeezed by the window, it follows at once.
func (a *App) macSlide(c *ui.Context, key string, w float32, off bool, body func()) {
	type slide struct{ off, moving bool }
	st := Local(a, "mac-slide-"+key, func() *slide { return &slide{off: off} })
	outer := ui.Box(c.Key("mac-slide-" + key)).Shrink(0).ClipX()
	target := w
	if off {
		target = 0
	}
	if st.off != off {
		st.off, st.moving = off, true
	}
	var cur float32
	if st.moving {
		cur = outer.AnimateTo("w", target, macPanelAnim)
		if outer.Settled("w") {
			st.moving = false
		}
	} else {
		cur = outer.Jump("w", target)
	}
	outer.Width(cur).Hidden(off && !st.moving)
	outer.Children(func() {
		// Pinned to the right edge, the content goes out to the left as the column narrows.
		ui.Column(c).Absolute().Top(0).Bottom(0).Right(0).Width(w).AlignItems(ui.Stretch).Children(body)
	})
}

// macListCol is the module's list under its own part of the toolbar.
func (a *App) macListCol(c *ui.Context) {
	p := a.P()
	sv := a.SectionView(a.Section)
	ui.Column(c.Key("list-"+string(a.Section))).Grow(1).Background(p.BgMain).AlignItems(ui.Stretch).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Children(func() {
		if sv == nil {
			return
		}
		a.ColHeaderCount(c, sv.ListTitle(), listCount(sv), func() { sv.ListActions(c) })
		ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
	})
}

func init() {
	// The button that brings the panels back, where the sidebar's was.
	registerOverlay(5, func(a *App, c *ui.Context) { a.macReveal(c) })
}

// macReveal shows the source list and the list again, beside the traffic
// lights once the panels are away. It fades in as they finish leaving.
func (a *App) macReveal(c *ui.Context) {
	if a.Layout() != LayoutMac || !a.PanelCollapsed || a.Focus {
		return
	}
	l := a.Layout()
	b := a.toolBtn(c.Key("mac-reveal"), "panel-left", "显示边栏和列表  ⌘\\", shapeSm, false)
	b.Absolute().Top((l.Titlebar() - CtlSm) / 2).Left(insetLeft(c, 0) + 8).ZIndex(6)
	a.macEnterAfter(c, b, 120*time.Millisecond) // as the panels finish leaving
	if b.Clicked() {
		a.PanelCollapsed = false
	}
}

// ---------- The source list ----------

// macNavRow is a source-list row in 备忘录: 28pt, the symbol in the
// accent (Text3 while the window is in the background), the selection a
// neutral fill gliding from the row selected before.
func (a *App) macNavRow(c *ui.Context, look navLook, icon, label string, active, drop bool, pad float32, lead, trail func(hovered bool)) ui.Element {
	p := a.P()
	tone := a.macTone()
	r := ui.ButtonBase(c).FillWidth().Height(Ctl).Shrink(0).Padding(0, 8, 0, pad).Gap(8).Radius(Radius).Justify(ui.Start).
		Label(label).Transition(macRowMotion)
	hovered := r.Hovered()
	color, iconColor := p.Text, p.Accent
	if !c.WindowActive() {
		iconColor = p.Text3
	}
	if icon == "hash" && !active {
		// Tags are filters, not places: their symbols stay quiet.
		iconColor = p.Text3
	}
	if look.muted {
		color, iconColor = p.Text3, p.Text3
	}
	weight := 400
	switch {
	case drop:
		r.Background(p.AccentSoft).InsetShadow(0, 0, 0, 1, p.Accent)
		color, iconColor = p.Accent, p.Accent
	case active:
		weight = 500
	case r.Pressed():
		r.Background(tone.Sel)
	case hovered:
		r.Background(tone.Hover)
	}
	r.Children(func() {
		if active && !drop {
			a.macSel(c, "side", tone.Sel)
		}
		if lead != nil {
			lead(hovered)
		}
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(16, 16).Shrink(0).TextColor(iconColor)
		}
		Txt(c, label, Fs, color).FontWeight(weight).SingleLine().Grow(1).MinWidth(0)
		if trail != nil {
			trail(hovered)
		}
	})
	return r
}

// macCaret turns a folder's disclosure triangle as the folder opens and folds.
func macCaret(ic ui.Element, open bool) {
	deg := float32(0)
	if open {
		deg = 90
	}
	ic.Rotate(ic.AnimateTo("turn", deg, ui.Animation{Duration: 180 * time.Millisecond, Ease: macEase}))
}

// macSourceList is 备忘录's source list: the modules, the notes' folders,
// the trash and the tags, between the search field and the footer.
func (a *App) macSourceList(c *ui.Context, width float32) {
	p := a.P()
	tone := a.macTone()
	look := navLook{mac: true, h: Ctl}
	n := a.counts()
	side := ui.Column(c).Width(width).Grow(1).Shrink(0).AlignItems(ui.Stretch).MinHeight(0).BorderWidth(0, 1, 0, 0).BorderColor(tone.Sep)
	// The window's material shows through; without it, the look it stands for.
	if !c.Vibrancy() {
		bg := ui.Hex("#e9e9ec")
		if p.Dark {
			bg = ui.Hex("#222225")
		}
		side.Background(bg)
	}
	side.Children(func() {
		// The toolbar's part over the source list: the traffic lights, then
		// the button that hides the panels at its far end.
		ui.Row(c).Height(LayoutMac.Titlebar()).Shrink(0).Padding(0, 12, 0, insetLeft(c, 0)+8).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Spacer(c)
			if a.toolBtn(c, "panel-left", "隐藏边栏和列表  ⌘\\", shapeSm, false).Clicked() {
				a.PanelCollapsed = !a.PanelCollapsed
			}
		})
		a.searchBox(c, "搜索", 0).Margin(0, 12, 8, 12)
		ui.Scroll(c).Grow(1).MinHeight(0).Padding(4, 12, 16, 12).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for _, m := range macModules {
					r := a.navRow(c.Key(m.Sec), look, m.Icon, m.Label, a.Section == m.Sec, false, 8, nil, func(bool) {
						if m.Sec == SecTodos {
							a.navCount(c, n.Todos)
						}
					})
					r.Tooltip(m.Label + "  " + m.Keys)
					if r.Clicked() {
						a.Go(m.Sec)
					}
				}
				ui.Column(c).Margin(2, 0, 0, 0).AlignItems(ui.Stretch).Children(func() { a.FolderNav(c, false) })
				trash := a.navRow(c.Key("trash"), look, "trash-2", "回收站", a.Section == SecTrash, false, 8, nil, func(bool) { a.navCount(c, n.Trash) })
				trash.Tooltip("回收站  G R（可把笔记拖到这里）")
				if _, over := ui.DragOver[NoteDrag](trash); over {
					trash.Background(p.Red.Alpha(0.14)).InsetShadow(0, 0, 0, 1, p.Red)
				}
				if d, ok := ui.Drop[NoteDrag](trash); ok {
					a.navTrashNotes(c, d.IDs)
				}
				if trash.Clicked() {
					a.Go(SecTrash)
				}
				if tags := a.tags(); len(tags) > 0 {
					a.navGroupHeader(c.Key("tags-head"), "标签", 16).Transition(macRowMotion)
					for _, t := range tags {
						on := a.Section == SecNotes && a.Tag == t.Tag
						r := a.navRow(c.Key("tag:"+t.Tag), look, "hash", t.Tag, on, false, 8, nil, nil).Tooltip("#" + t.Tag)
						if r.Clicked() {
							if on {
								a.ShowNotes("", "")
							} else {
								a.ShowNotes("", t.Tag)
							}
						}
					}
				}
			})
		})
		ui.Column(c).Shrink(0).Padding(4, 12, 8, 12).AlignItems(ui.Stretch).BorderWidth(1, 0, 0, 0).BorderColor(tone.Sep).Children(func() {
			a.footStatus(c)
			ui.Row(c).Height(Ctl).Gap(2).AlignItems(ui.Center).Children(func() {
				a.syncStatus(c, true)
				ui.Box(c).Grow(1).MinWidth(4)
				if a.toolBtn(c, themeIcon[a.Prefs.Theme], "切换外观", shapeSm, false).Tooltip("外观：" + themeLabel[a.Prefs.Theme] + "  ⌘⇧D").Clicked() {
					a.cycleTheme()
				}
				if a.toolBtn(c, "keyboard", "快捷键", shapeSm, false).Clicked() {
					a.Settings = "shortcuts"
				}
				if a.toolBtn(c, "settings", "设置  ⌘,", shapeSm, a.Settings != "").Clicked() {
					a.Settings = "general"
				}
			})
		})
	})
}

// ---------- The lists ----------

// macRowLook is a note's row in 备忘录's list: no bar, the selection a
// tint gliding from the row before, hairlines between the rows.
func (s *notesSection) macRowLook(r ui.Element, active, picked bool) {
	p := s.a.P()
	r.MinHeight(0).Padding(8).Gap(2).Radius(Radius).Transition(macHover)
	switch {
	case picked:
		r.Background(p.AccentSoft).InsetShadow(0, 0, 0, 1, p.AccentLine)
	case active:
	case r.Pressed():
		r.Background(p.Active)
	case r.Hovered():
		r.Background(p.Hover)
	}
}

// macRowBody is what a note's row says, as Notes says it: the title, the
// time and the first words, then where it is filed and its tags.
func (s *notesSection) macRowBody(c *ui.Context, notes []store.NoteSummary, i int, tree *store.FolderTree, active, batching bool) {
	a := s.a
	p := a.P()
	n := notes[i]
	if active {
		a.macSel(c, "list:"+string(a.Section), p.Selected)
	}
	// A hairline over every row but the first, not touching the selection.
	if i > 0 && !active && (batching || notes[i-1].ID != a.NoteID) {
		ui.Box(c).Absolute().Top(0).Left(8).Right(8).Height(1).Background(a.macTone().Sep).PassThrough()
	}
	ui.Row(c).Gap(4).AlignItems(ui.Center).MinWidth(0).Children(func() {
		if n.Pinned != 0 {
			ui.Icon(c, Icon("pin")).Size(12, 12).TextColor(p.Text3).Shrink(0)
		}
		t := Txt(c, nlTitle(n.Title), Fs, p.Text).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
		if n.Title == "" {
			t.TextColor(p.Text3).FontWeight(400)
		}
	})
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		Txt(c, store.RelativeTime(n.UpdatedAt), FsSm, p.Text2).FontFeatures("tnum").NoWrap().Shrink(0)
		if n.Snippet != "" {
			Txt(c, n.Snippet, FsSm, p.Text3).SingleLine().MinWidth(0).Shrink(1)
		}
	})
	var folder *store.FolderNode
	if a.FolderID == "" && n.FolderID != nil {
		folder = tree.ByID[*n.FolderID]
	}
	tags := nlTags(n.Tags)
	if folder == nil && tags == "" {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		if folder != nil {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(50).Children(func() {
				ui.Icon(c, Icon("folder")).Size(12, 12).TextColor(p.Text3).Shrink(0)
				Txt(c, folder.Name, FsXs, p.Text3).SingleLine().MinWidth(0)
			})
		}
		if tags != "" {
			Txt(c, tags, FsXs, p.Text3).SingleLine().MinWidth(0).Shrink(1)
		}
	})
}

// macListRow is ListRow in 备忘录: its hover fades, its selection glides.
func (a *App) macListRow(c *ui.Context, active bool, children func()) ui.Element {
	p := a.P()
	r := ui.ButtonBase(c).FillWidth().Padding(8).Radius(Radius).AlignItems(ui.Stretch).Justify(ui.Start).Transition(macHover)
	switch {
	case active:
	case r.Pressed():
		r.Background(p.Active)
	case r.Hovered():
		r.Background(p.Hover)
	}
	r.Children(func() {
		if active {
			a.macSel(c, "list:"+string(a.Section), p.Selected)
		}
		children()
	})
	return r
}

// macNavItem is NavItem in 备忘录 (待办's filters): a source-list row in the list.
func (a *App) macNavItem(c *ui.Context, icon, label, count string, active bool) ui.Element {
	p := a.P()
	r := ui.ButtonBase(c).FillWidth().Height(Ctl).Padding(0, 8).Gap(8).Radius(Radius).Justify(ui.Start).Label(label).Transition(macHover)
	color, iconColor := p.Text, p.Text3
	switch {
	case active:
		iconColor = p.Accent
	case r.Pressed():
		r.Background(p.Active)
	case r.Hovered():
		r.Background(p.Hover)
	}
	r.Children(func() {
		if active {
			a.macSel(c, "list:"+string(a.Section), p.Selected)
		}
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(16, 16).TextColor(iconColor)
		}
		t := Txt(c, label, Fs, color).SingleLine().Grow(1).MinWidth(0)
		if active {
			t.FontWeight(500)
		}
		if count != "" {
			Txt(c, count, FsSm, p.Text3).FontFeatures("tnum")
		}
	})
	return r
}

// ---------- The toolbar ----------

// macTabTransition: a tab grows in from nothing and folds away, the
// others making room or closing up; its hover fades.
var macTabTransition = ui.ElementTransition{
	Position: true, Colors: true,
	Duration: 200 * time.Millisecond, Ease: macEase,
	Enter: &ui.Motion{Collapse: true},
	Exit:  &ui.Motion{Collapse: true},
}

// macTabLook is a tab of 备忘录's toolbar: as wide as its title, the open
// one on a neutral fill that glides to the tab opened next.
func (a *App) macTabLook(tab ui.Element, on bool) {
	tab.Height(Ctl).MaxWidth(200).Shrink(1).MinWidth(0).Padding(0, 12, 0, 8).Gap(6).Radius(Radius).Transition(macTabTransition)
	if !on && tab.Hovered() {
		tab.Background(a.macTone().Hover)
	}
}

// macTabBody is a tab's content: its symbol, which turns into the close
// button under the pointer, and its title. It reports the close.
func (a *App) macTabBody(c *ui.Context, t Tab, label string, on, hovered bool) (closed bool) {
	p := a.P()
	if on {
		a.macSel(c, "tab", a.macTone().Sel)
	}
	color := p.Text2
	if on {
		color = p.Text
	}
	icon := "calendar-days"
	if t.IsNote() {
		icon = "file-text"
	}
	x := ui.ButtonBase(c.Key("x")).Size(16, 16).Shrink(0).Radius(RadiusSm).Label("关闭").Tooltip("关闭  ⌘W").Transition(macHover)
	if x.Hovered() {
		x.Background(p.Active)
	}
	x.Children(func() {
		if hovered {
			ui.Icon(c.Key("close"), Icon("x")).Size(12, 12).TextColor(p.Text2).ContentTransition(ui.ContentTransition{})
		} else {
			ui.Icon(c.Key("close"), Icon(icon)).Size(14, 14).TextColor(color).ContentTransition(ui.ContentTransition{})
		}
	})
	Txt(c, label, FsSm, color).SingleLine().MinWidth(0).Shrink(1)
	return x.Clicked()
}

// macDocBar is the toolbar over the document: the tabs, then the
// document's count and state and the split and focus buttons. It folds up
// out of the way in focus mode, its content going up with it.
func (a *App) macDocBar(c *ui.Context) {
	p := a.P()
	full := LayoutMac.Titlebar()
	bar := ui.Row(c.Key("mac-docbar")).Shrink(0).ClipY().AlignItems(ui.End).Background(p.BgMain).DragWindow()
	target := full
	if a.Focus {
		target = 0
	}
	h := bar.AnimateTo("h", target, macPanelAnim)
	inset := bar.AnimateTo("inset", a.revealInset(c), macPanelAnim)
	bar.Height(h).Hidden(a.Focus && h < 0.5)
	if h > 0.5 {
		bar.BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	}
	bar.Children(func() {
		ui.Row(c).Height(full).Grow(1).MinWidth(0).Padding(0, 0, 0, inset).AlignItems(ui.Center).Children(func() {
			ui.Row(c).Grow(1).MinWidth(0).FillHeight().AlignItems(ui.Stretch).Children(func() { a.tabBar(c) })
			ui.Row(c).Shrink(0).Gap(2).Padding(0, 12, 0, 16).AlignItems(ui.Center).Children(func() {
				a.docState(c)
				a.docViewButtons(c)
			})
		})
	})
}

// macFade makes a button's hover and press fade in 备忘录 (a no-op elsewhere).
func (a *App) macFade(b ui.Element) {
	if a.Layout() == LayoutMac {
		b.Transition(macHover)
	}
}

// macSegMatch names one segmented control's thumb.
type macSegMatch struct{ id *int }

// macSegItem is one segment of macSegs.
type macSegItem struct {
	label, icon, tip string
	key              any
	on, disabled     bool
}

// macSegs is a segmented control as AppKit draws one: a recessed track,
// the chosen segment raised on it, the thumb sliding to the next choice.
// equal shares the width out evenly. It returns the segment clicked, or -1.
func (a *App) macSegs(c *ui.Context, items []macSegItem, equal bool) (clicked int) {
	p := a.P()
	clicked = -1
	// The track's corners are the thumb's plus the 2pt between them, so they run parallel.
	track := ui.Row(c).Padding(2).Gap(2).Radius(Radius + 2).Background(a.macTone().Field).Role(ui.RoleRadioGroup).FocusGroup(ui.Horizontal)
	if equal {
		track.Grow(1)
	}
	id := ui.Local(track, "mac-seg", func() *int { return new(int) })
	track.Children(func() {
		for i, o := range items {
			b := ui.ButtonBase(c.Key(o.key)).Height(CtlSm-2).Padding(0, 12).Gap(4).Radius(Radius).Disabled(o.disabled).
				Role(ui.RoleRadio).Checked(o.on).Label(o.label)
			if equal {
				b.Grow(1).Basis(0).MinWidth(0).Padding(0, 4)
			}
			if o.tip != "" {
				b.Tooltip(o.tip)
			}
			color := p.Text2
			if o.on || (b.Hovered() && !o.disabled) {
				color = p.Text
			}
			b.Children(func() {
				if o.on {
					thumb := p.BgMain
					if p.Dark {
						thumb = ui.RGBA(255, 255, 255, 0.14)
					}
					t := ui.Box(c.Key("thumb")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Radius(Radius).Background(thumb).
						ZIndex(-1).PassThrough().Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12)).Shadow(0, 0, 0, 0.5, ui.RGBA(0, 0, 0, 0.06))
					t.Transition(ui.ElementTransition{Position: true, Size: true, Duration: 200 * time.Millisecond, Ease: macEase, Match: macSegMatch{*id}})
				}
				if o.icon != "" {
					ui.Icon(c, Icon(o.icon)).Size(13, 13).TextColor(color)
				}
				if o.label != "" {
					t := Txt(c, o.label, FsSm, color).NoWrap()
					if o.on {
						t.FontWeight(500)
					}
				}
			})
			if b.Clicked() && !o.on && !o.disabled {
				clicked = i
			}
		}
	})
	return clicked
}

// macSeg is Seg in 备忘录.
func macSeg[K comparable](a *App, c *ui.Context, value *K, opts []SegOption[K]) bool {
	items := make([]macSegItem, len(opts))
	for i, o := range opts {
		items[i] = macSegItem{label: o.Label, icon: o.Icon, key: o.Value, on: *value == o.Value, disabled: o.Disabled}
	}
	if i := a.macSegs(c, items, false); i >= 0 {
		*value = opts[i].Value
		return true
	}
	return false
}

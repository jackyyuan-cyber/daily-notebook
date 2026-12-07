package gui

import (
	"slices"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// 邮件 (mail) is Mail.app's composition:
//
//	[source list | unified toolbar over (message list | tabs, page, path bar)]
//
// The toolbar is Mail's 52pt one, the traffic lights centred in it, its
// left part the list's title and actions, its right part the page's view
// buttons and the search field. Everything here moves the way the system's
// own windows do: the sidebar and the list slide, the selection glides
// from row to row, tabs open and close in place, overlays fade in. MyGo
// keeps still what the desktop's reduced-motion setting asks it to.

// MailBarH is the unified toolbar's height (layout.go centres the traffic
// lights in it). The panes' own header bars under it keep Titlebar's 36.
const MailBarH = 52

var (
	// mailEase is the standard macOS curve: quick out, gentle landing.
	mailEase = ui.CubicBezier(0.25, 0.1, 0.25, 1)
	// mailPanel slides the sidebar and the list in and out.
	mailPanel = ui.Animation{Duration: 240 * time.Millisecond, Ease: ui.CubicBezier(0.3, 0, 0, 1)}
	// mailHoverT fades a control's hover and press fills.
	mailHoverT = ui.ElementTransition{Colors: true, Duration: 120 * time.Millisecond}
	// mailBars come and go with focus mode, folding to nothing.
	mailBars = ui.ElementTransition{Colors: true, Duration: 200 * time.Millisecond, Ease: mailEase,
		Enter: &ui.Motion{Collapse: true}, Exit: &ui.Motion{Collapse: true}}
)

// mailState is what the toolbar, the list and the peeking chrome share in
// a frame: how far the sidebar and the list are shown, 0 to 1.
type mailState struct {
	shown float32
	// tabs is how many tabs the strip had; tabsMoved that it has another
	// count now, a tab opened or closed rather than showing another document.
	tabs      int
	tabsMoved bool
	// split is the split pane's document while it shows, kept as it
	// slides out after closing; splitShown is how far it is open.
	split      *Tab
	splitShown float32
}

func (a *App) mailState() *mailState {
	return Local(a, "mail-state", func() *mailState { return &mailState{shown: 1} })
}

// mailHover gives e 邮件's fades between its rest, hover and press fills.
func (a *App) mailHover(e ui.Element) ui.Element {
	if a.Layout() == LayoutMail {
		e.Transition(mailHoverT)
	}
	return e
}

// mailSelMatch names a list's selection, which glides to the row selected next.
type mailSelMatch struct{ scope string }

// mailSel paints a row's selection under its content. Selections of one
// scope (the sidebar, a section's list) are one shape moving between rows.
// The row goes under its siblings (mailLower), so that on its way the
// selection passes under the rows it crosses.
func (a *App) mailSel(c *ui.Context, scope string, color ui.Color, radius float32) {
	ui.Box(c.Key("mail-sel")).Absolute().Left(0).Top(0).Right(0).Bottom(0).ZIndex(-1).Radius(radius).Background(color).PassThrough().
		Transition(ui.ElementTransition{Duration: 180 * time.Millisecond, Ease: mailEase, Match: mailSelMatch{scope}})
}

// mailListSel is a list's selection fill: Selected while the window is
// active, the system's gray behind other windows.
func (a *App) mailListSel(c *ui.Context) ui.Color {
	if !c.WindowActive() {
		return a.macTone().Sel
	}
	return a.P().Selected
}

// mailRowLook styles a row of a list in 邮件 (ListRow, NavItem): no hover
// fill, as the system's lists have none, a press darkening it, and the
// gliding selection.
func (a *App) mailRowLook(c *ui.Context, r ui.Element, active bool, radius float32) {
	r.Background(ui.Transparent)
	if r.Pressed() && !active {
		r.Background(a.P().Hover)
	}
	r.Transition(mailHoverT)
	if active {
		r.ZIndex(-1)
		a.mailSel(c, "list:"+string(a.Section), a.mailListSel(c), radius)
	}
}

// ---------- The window ----------

// mailWorkspace lays out 邮件: the source list and the list slide away
// together (⌘\, focus mode), the toolbar's list part with them.
func (a *App) mailWorkspace(c *ui.Context) {
	p := a.P()
	off := a.PanelCollapsed || a.Focus
	target := float32(1)
	if off {
		target = 0
	}
	ms := a.mailState()
	side := ui.Row(c.Key("mail-side")).Shrink(0).ClipX().Justify(ui.End).AlignItems(ui.Stretch)
	ms.shown = side.AnimateTo("shown", target, mailPanel)
	side.Width(a.Prefs.SideW * ms.shown).Hidden(off && ms.shown == 0)
	side.Children(func() { a.macSidebar(c, a.Prefs.SideW) })
	if !off {
		a.resizer(c, "side", &a.Prefs.SideW, 180, 360)
	}
	ui.Column(c.Key("mail-right")).Grow(1).MinWidth(0).Background(p.BgMain).AlignItems(ui.Stretch).Children(func() {
		if !a.Focus {
			a.mailToolbar(c)
		}
		ui.Row(c.Key("mail-body")).Grow(1).MinHeight(0).AlignItems(ui.Stretch).
			Transition(ui.ElementTransition{Position: true, Height: true, Duration: 200 * time.Millisecond, Ease: mailEase}).
			Children(func() {
				a.mailList(c, off)
				a.mainCol(c)
			})
	})
}

// mailList is the message list: the section's list without its header,
// which the toolbar shows. Hidden, it keeps its state (scroll, a search).
func (a *App) mailList(c *ui.Context, off bool) {
	p := a.P()
	sv := a.SectionView(a.Section)
	f := a.mailState().shown
	col := ui.Row(c.Key("mail-list")).Width(a.Prefs.ListW * f).Shrink(0).ClipX().Justify(ui.End).AlignItems(ui.Stretch).
		Hidden(off && f == 0)
	col.Children(func() {
		ui.Column(c.Key("list-"+string(a.Section))).Width(a.Prefs.ListW).Shrink(0).Background(p.BgMain).AlignItems(ui.Stretch).
			BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Children(func() {
			if sv != nil {
				ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() { sv.List(c) })
			}
		})
	})
	if !off {
		a.resizer(c, "list", &a.Prefs.ListW, 200, 560)
	}
}

// mailToolbar is the unified toolbar across everything right of the
// source list: the list's title and actions over the list, then the
// page's view buttons and the search field. As the sidebar goes it makes
// room for the traffic lights, and the sidebar button comes into it.
func (a *App) mailToolbar(c *ui.Context) {
	p := a.P()
	sv := a.SectionView(a.Section)
	f := a.mailState().shown
	if a.Focus {
		f = 0 // focus mode's peek: the toolbar alone, across the window
	}
	lights := insetLeft(c, 0) + 8
	bar := ui.Row(c.Key("mail-bar")).Height(MailBarH).Shrink(0).Padding(0, 12, 0, max(0, lights-a.Prefs.SideW*f)).
		AlignItems(ui.Center).Background(p.BgMain).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow().Transition(mailBars)
	bar.Children(func() {
		if a.PanelCollapsed && !a.Focus {
			b := a.mailBtn(c.Key("mail-reveal"), "panel-left", "显示边栏和列表  ⌘\\", false)
			b.Opacity(1-f).Margin(0, 8, 0, 0)
			if b.Clicked() {
				a.PanelCollapsed = false
			}
		}
		ui.Row(c.Key("mail-bar-list")).Width(a.Prefs.ListW * f).Shrink(0).FillHeight().ClipX().Justify(ui.End).Hidden(f == 0).Children(func() {
			a.mailListHead(c, sv).Width(a.Prefs.ListW).Shrink(0).FillHeight()
		})
		ui.Row(c).Grow(1).MinWidth(0).FillHeight().Padding(0, 0, 0, 12*f).Gap(4).AlignItems(ui.Center).Children(func() {
			if a.PanelCollapsed {
				ui.Row(c.Key("mail-crumbs")).MinWidth(0).Shrink(1).Opacity(1 - f).Children(func() { a.crumbs(c, true) })
			}
			ui.Spacer(c)
			if isDocSection(a.Section) {
				a.mailSplitFocus(c)
			}
			a.mailSearch(c)
		})
	})
}

// mailListHead is the list's title, its count and its actions, as the
// toolbar carries them over the list (and focus mode's peek over its list).
func (a *App) mailListHead(c *ui.Context, sv SectionView) ui.Element {
	p := a.P()
	return ui.Row(c).Padding(0, 8, 0, 16).Gap(6).AlignItems(ui.Center).Children(func() {
		if sv == nil {
			return
		}
		if title := sv.ListTitle(); title != "" {
			Txt(c, title, FsLg, p.Text).FontWeight(600).SingleLine().MinWidth(0).Shrink(1)
			if n := listCount(sv); n != "" && n != "0" {
				Money(Txt(c, n, FsSm, p.Text3)).NoWrap().Shrink(0)
			}
			ui.Spacer(c)
		}
		sv.ListActions(c)
	})
}

// mailBtn is a toolbar button: a 28pt square, its symbol in Text2 (the
// toolbar's controls read as controls, not as hints), filled on hover and
// press, the accent while on.
func (a *App) mailBtn(c *ui.Context, icon, tip string, on bool) ui.Element {
	p := a.P()
	b := ui.ButtonBase(c).Size(Ctl, Ctl).Shrink(0).Radius(Radius).Label(tip).Tooltip(tip).Transition(mailHoverT)
	color := p.Text2
	switch {
	case b.Pressed():
		b.Background(p.Active)
		color = p.Text
	case b.Hovered():
		b.Background(p.Hover)
		color = p.Text
	}
	if on {
		color = p.Accent
	}
	glyph := float32(16)
	if icon == "maximize-2" {
		glyph = 15 // the focus symbol reads larger beside the split one
	}
	b.Children(func() {
		ui.Icon(c, Icon(icon)).Size(glyph, glyph).TextColor(color).ContentTransition(ui.ContentTransition{})
	})
	return b
}

// mailSplitFocus are the documents' split and focus buttons.
func (a *App) mailSplitFocus(c *ui.Context) {
	if a.mailBtn(c.Key("mail-split"), "columns-2", "分屏  ⌥⌘\\（列表里 ⌥ 点击在右侧打开）", a.Split != nil).Clicked() {
		if a.Split != nil {
			a.OpenSplit(nil)
		} else {
			a.SetSearchOpen(true, "", "split")
		}
	}
	if a.mailBtn(c.Key("mail-focus"), "maximize-2", "专注模式  ⌘.", false).Clicked() {
		a.SetFocus(true)
	}
}

// mailSearch is the toolbar's search field, Mail's: it opens the palette.
// It narrows with the window down to a field still long enough to read.
func (a *App) mailSearch(c *ui.Context) {
	p := a.P()
	label := "搜索全部内容"
	b := ui.ButtonBase(c.Key("mail-search")).Width(220).Shrink(1).MinWidth(140).Height(Ctl).Padding(0, 8).Gap(6).Margin(0, 0, 0, 8).
		Radius(Radius).Background(a.macTone().Field).Label(label).Tooltip("搜索或输入 > 执行命令  ⌘K").Justify(ui.Start).Transition(mailHoverT)
	color := p.Text3
	if b.Hovered() {
		color = p.Text2
	}
	if b.Pressed() {
		b.Background(a.macTone().Sel)
	}
	b.Children(func() {
		ui.Icon(c, Icon("search")).Size(14, 14).Shrink(0).TextColor(color)
		Txt(c, label, Fs, color).SingleLine().Grow(1).MinWidth(0)
		a.quietKbd(c, "⌘K")
	})
	if b.Clicked() {
		a.SetSearchOpen(true, "", "")
	}
}

// ---------- The path bar ----------

// mailPathBar is the path bar under the page, Finder's: where the document
// lives, each place a way back to it, then its words and its state.
func (a *App) mailPathBar(c *ui.Context) {
	p := a.P()
	d := a.docFor("main")
	type step struct {
		icon, label string
		go_         func()
	}
	var path []step
	switch d.Kind {
	case "journal":
		path = []step{
			{"calendar-days", "日记", func() { a.Go(SecJournal) }},
			{"", store.LongDate(d.Date), nil},
		}
	case "note":
		path = []step{{"book-open", "笔记", func() { a.ShowNotes("", "") }}}
		var folder *store.FolderNode
		if a.Store != nil {
			n := Load(a, "note:"+d.ID, func() (*store.Note, error) { return a.Store.GetNote(d.ID) })
			if n != nil && n.FolderID != nil {
				folder = a.folderTree().ByID[*n.FolderID]
			}
		}
		if folder == nil {
			path = append(path, step{"", "未归档", nil})
		} else {
			// Each folder from the top one down: the ancestors first.
			var chain []*store.FolderNode
			for f := folder; f != nil; {
				chain = append(chain, f)
				if f.Parent == nil {
					break
				}
				f = a.folderTree().ByID[*f.Parent]
			}
			slices.Reverse(chain)
			for _, f := range chain {
				id := f.ID
				path = append(path, step{"folder", f.Name, func() { a.ShowNotes(id, "") }})
			}
		}
	}
	ui.Row(c.Key("mail-path")).Height(StatusH).Shrink(0).Padding(0, 12, 0, 8).Gap(2).AlignItems(ui.Center).
		BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Transition(mailBars).Children(func() {
		ui.Row(c).Gap(2).MinWidth(0).Shrink(1).AlignItems(ui.Center).Children(func() {
			for i, s := range path {
				if i > 0 {
					ui.Icon(c, Icon("chevron-right")).Size(10, 10).Shrink(0).TextColor(p.Text4)
				}
				last := i == len(path)-1
				color := p.Text3
				if last {
					color = p.Text2
				}
				seg := ui.ButtonBase(c.Key(i)).Height(18).Padding(0, 4).Gap(4).Radius(RadiusSm).MinWidth(0).Shrink(1).
					Label(s.label).Disabled(s.go_ == nil).Transition(mailHoverT)
				if s.go_ != nil && seg.Hovered() {
					seg.Background(p.Hover)
					color = p.Text
				}
				seg.Children(func() {
					if s.icon != "" {
						ui.Icon(c, Icon(s.icon)).Size(12, 12).Shrink(0).TextColor(color)
					}
					Txt(c, s.label, FsXs, color).SingleLine().MinWidth(0)
				})
				if seg.Clicked() && s.go_ != nil {
					s.go_()
				}
			}
		})
		ui.Spacer(c)
		if a.Doc != nil {
			Txt(c, a.docStateText(), FsXs, p.Text3).NoWrap().FontFeatures("tnum")
		}
	})
}

// ---------- The notes list ----------

// mailRow is a note as Mail lists a message: a gutter for the pin, the
// title in bold with the time at the right, the text's start under it,
// then where it is filed. Rows are divided by rules inset from the
// leading edge, which give way around the selection.
func (s *notesSection) mailRow(c *ui.Context, notes []store.NoteSummary, i int, tree *store.FolderTree, batching bool) {
	a := s.a
	p := a.P()
	n := notes[i]
	active := n.ID == a.NoteID && !batching
	picked := batching && slices.Contains(a.Selected, n.ID)
	nextOn := i+1 < len(notes) && (notes[i+1].ID == a.NoteID && !batching || batching && slices.Contains(a.Selected, notes[i+1].ID))
	r := ui.ButtonBase(c.Key(n.ID)).Column().FillWidth().Padding(8, 12, 8, 20).Gap(2).Radius(Radius).
		AlignItems(ui.Stretch).Justify(ui.Center).Label(nlTitle(n.Title)).Transition(mailHoverT)
	if r.Pressed() && !active {
		r.Background(p.Hover)
	}
	if picked {
		r.Background(p.AccentSoft)
	}
	ids := []string{n.ID}
	if picked {
		ids = slices.Clone(a.Selected)
	}
	r.Drag(NoteDrag{IDs: ids})
	if r.Dragging() {
		r.Opacity(0.4)
	}
	if s.reveal == n.ID {
		r.ScrollIntoView()
	}
	var folder *store.FolderNode
	if a.FolderID == "" && n.FolderID != nil {
		folder = tree.ByID[*n.FolderID]
	}
	tags := nlTags(n.Tags)
	if active {
		r.ZIndex(-1) // the selection glides under the other rows (mailSel)
	}
	r.Children(func() {
		if active {
			a.mailSel(c, "list:notes", a.mailListSel(c), Radius)
		}
		if !active && !picked && !nextOn && i+1 < len(notes) {
			ui.Box(c).Absolute().Left(20).Right(12).Bottom(0).Height(1).Background(p.Border).PassThrough()
		}
		if n.Pinned != 0 {
			ui.Icon(c, Icon("pin")).Size(10, 10).TextColor(p.Text3).Absolute().Left(6).Top(12).PassThrough()
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
			title := Txt(c, nlTitle(n.Title), Fs, p.Text).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
			if n.Title == "" {
				title.TextColor(p.Text3).FontWeight(400)
			}
			Txt(c, store.RelativeTime(n.UpdatedAt), FsSm, p.Text3).FontFeatures("tnum").NoWrap().Shrink(0)
		})
		if n.Snippet != "" {
			lines := 2
			if folder != nil || tags != "" {
				lines = 1
			}
			Txt(c, n.Snippet, FsSm, p.Text3).LineHeight(1.4).MaxLines(lines)
		}
		if folder != nil || tags != "" {
			ui.Row(c).Height(16).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
				if folder != nil {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).MaxWidthPercent(50).Children(func() {
						ui.Icon(c, Icon("folder")).Size(11, 11).TextColor(p.Text3).Shrink(0)
						Txt(c, folder.Name, FsXs, p.Text3).SingleLine().MinWidth(0)
					})
				}
				if tags != "" {
					Txt(c, tags, FsXs, p.Text3).SingleLine().MinWidth(0).Shrink(1)
				}
			})
		}
	})
	if r.Clicked() {
		s.click(n.ID, r.ClickModifiers(), notes)
	}
	r.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerUp && ev.Button == 2 && !ev.Canceled {
			a.OpenNote(n.ID, true)
		}
	})
	r.ContextMenu(func(m *ui.Menu) { s.rowMenu(c, m, notes, i, tree) })
}

// ---------- Overlays ----------

// mailPopIn brings a panel in (the palette, a dialog): it fades in and
// settles 4pt down into place. The panel's view keeps whether it came in.
func (a *App) mailPopIn(c *ui.Context, panel ui.Element) {
	if a.Layout() != LayoutMail {
		return
	}
	in := ui.Local(panel, "mail-in", func() bool { return false })
	pose := ui.Pose{}
	if !*in {
		pose, *in = ui.Pose{Y: -4, Fade: 1}, true
		c.Invalidate()
	}
	panel.AnimatePose(pose, ui.Animation{Duration: 160 * time.Millisecond, Ease: ui.EaseOut})
}

// mailDim fades a dialog's backdrop in, and the dialog out with it as it goes.
func (a *App) mailDim(c *ui.Context, back ui.Element) {
	if a.Layout() != LayoutMail {
		return
	}
	back.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, ExitDuration: 120 * time.Millisecond,
		Enter: &ui.Motion{}, Exit: &ui.Motion{}})
}

// ---------- Tabs ----------

// mailTabsH is the tab bar's height, Safari's.
const mailTabsH = 30

// mailTabStrip is Safari's tab bar over the page: the tabs share its width
// up to 240pt each. It folds away with the last tab and opens with the first.
func (a *App) mailTabStrip(c *ui.Context, tabs func()) {
	if len(a.Tabs) == 0 {
		return
	}
	p := a.P()
	ms := a.mailState()
	ms.tabsMoved, ms.tabs = len(a.Tabs) != ms.tabs, len(a.Tabs)
	strip := ui.Row(c.Key("mail-tabs")).Height(mailTabsH).Shrink(0).Background(p.BgList).AlignItems(ui.Stretch).Role(ui.RoleTabList).
		Transition(mailBars)
	if !ms.tabsMoved {
		// A tab showing another document is the same tab: the one it
		// showed stays under it until it is gone, rather than folding.
		strip.ChildExit(ui.Motion{Opacity: 1})
	}
	strip.Children(func() {
		tabs()
		// What the tabs leave, taking nothing from them while they need it.
		ui.Box(c.Key("mail-tabs-rest")).Grow(0.001).BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	})
}

// mailTab is one of Safari's tabs: the open one level with the page,
// the others a shade back. Tabs open and close by folding, and slide when
// dragged to a new place; their fills fade.
func (a *App) mailTab(tab ui.Element, on, hovered bool) {
	p := a.P()
	fold := ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: mailEase, Exit: &ui.Motion{Collapse: true}}
	if a.mailState().tabsMoved {
		fold.Enter = &ui.Motion{Collapse: true}
	}
	tab.Grow(1).Shrink(1).Basis(0).MaxWidth(240).Padding(0, 24).Justify(ui.Center).BorderWidth(0, 1, 1, 0).BorderColor(p.Border).
		Transition(fold)
	switch {
	case on:
		tab.Background(p.BgMain).BorderWidth(0, 1, 0, 0)
	case hovered:
		tab.Background(mix(p.BgList, p.Text, 0.96))
	default:
		tab.Background(p.BgList)
	}
}

// mailTabClose puts a tab's close button at its leading edge, as Safari
// does, fading in while the pointer is on the tab.
func (a *App) mailTabClose(x ui.Element, shown bool) {
	target := float32(0)
	if shown {
		target = 1
	}
	x.Absolute().Left(4).Top((mailTabsH - 18) / 2).
		Opacity(x.AnimateTo("shown", target, ui.Animation{Duration: 120 * time.Millisecond, NonMotion: true}))
}

// mailThumb is a segmented control's raised segment, sliding to the one
// chosen next (the ledger's views, Seg). Its segment goes under the
// others, so that on its way it passes under their labels.
func (a *App) mailThumb(c *ui.Context, scope string) {
	p := a.P()
	ring := p.Border
	if p.Dark {
		ring = p.BorderStrong
	}
	ui.Box(c.Key("mail-thumb")).Absolute().Left(0).Top(0).Right(0).Bottom(0).ZIndex(-1).Radius(RadiusSm).Background(p.BgMain).
		Shadow(0, 0, 0, 1, ring).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.06)).PassThrough().
		Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Ease: mailEase, Match: mailSelMatch{"thumb:" + scope}})
}

// ---------- The split pane ----------

// mailSplit slides the split pane in from the window's right edge as it
// opens and out again as it closes, still showing its document until it
// is gone. It returns the document the split pane shows, nil when there
// is none, and how far the pane is in, 0 to 1. A drag on the divider
// moves the panes at once: only opening and closing animate.
func (a *App) mailSplit(panes ui.Element) (*Tab, float32) {
	ms := a.mailState()
	target := float32(0)
	if a.Split != nil {
		t := *a.Split
		ms.split, target = &t, 1
	}
	ms.splitShown = panes.AnimateTo("split", target, mailPanel)
	if a.Split == nil && ms.splitShown == 0 {
		ms.split = nil
	}
	return ms.split, ms.splitShown
}

// mailSlide places the split pane on its way: at the width it has once
// open, moved out past the right edge by what is left of the way, so the
// editor in it never lays its text out anew as it moves. The page beside
// it already has its own width (DocArea), changed once as the pane set off.
func (a *App) mailSlide(panes, pane ui.Element, shown float32) {
	w := panes.Bounds().W * (1 - a.Prefs.SplitRatio)
	pane.Absolute().Top(0).Bottom(0).Width(w).Right(-(1 - shown) * w).Background(a.P().BgMain)
}

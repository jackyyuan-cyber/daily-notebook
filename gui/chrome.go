package gui

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// The window's chrome: the console's title bar, rail and status bar, the
// macOS layouts' source list and bars, and the tab strip. A first cut that
// works in every layout; chrome agents refine each against its .tsx and css.

// titleBar is the console's 36pt bar under the traffic lights.
func (a *App) titleBar(c *ui.Context) {
	p := a.P()
	bar := c.TitleBar()
	ui.Row(c).Height(36).Shrink(0).Padding(0, bar.Right+8, 0, bar.Left+12).Gap(8).AlignItems(ui.Center).
		Background(p.BgRail).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow().Children(func() {
		Txt(c, "Daily Notebook", FsSm, p.Text3).NoWrap()
		ui.Spacer(c)
		if a.IconBtn(c, "search", "搜索  ⌘K", CtlSm).Clicked() {
			a.SetSearchOpen(true, "", "")
		}
	})
}

// rail is the console's column of module icons.
func (a *App) rail(c *ui.Context) {
	p := a.P()
	ui.Column(c).Width(RailW).Shrink(0).Padding(8, 0).Gap(4).AlignItems(ui.Center).Background(p.BgRail).
		BorderWidth(0, 1, 0, 0).BorderColor(p.Border).Children(func() {
		for _, s := range Sections {
			if a.IconBtnOn(c.Key(s.ID), s.Icon, s.Label+"  G "+s.Go, Ctl, a.Section == s.ID).Clicked() {
				a.Go(s.ID)
			}
		}
		ui.Spacer(c)
		if a.IconBtn(c, "settings", "设置  ⌘,", Ctl).Clicked() {
			a.Settings = "general"
		}
	})
}

// statusBar is the console's 24pt bar along the bottom.
func (a *App) statusBar(c *ui.Context) {
	p := a.P()
	ui.Row(c).Height(StatusH).Shrink(0).Padding(0, 12).Gap(12).AlignItems(ui.Center).
		Background(p.BgRail).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		ui.Spacer(c)
		if a.Doc != nil && isDocSection(a.Section) {
			Mono(Txt(c, fmt.Sprintf("%d 字", a.Doc.Words), FsXs, p.Text3))
		}
	})
}

// macSidebar is the source list of the macOS layouts: the modules, then the
// notes' folders and tags. width 0 fills its parent (液态玻璃's card).
func (a *App) macSidebar(c *ui.Context, width float32) {
	p := a.P()
	bar := c.TitleBar()
	side := ui.Column(c).AlignItems(ui.Stretch)
	if width > 0 {
		side.Width(width).Shrink(0).BorderWidth(0, 1, 0, 0).BorderColor(p.Border)
	} else {
		side.Grow(1)
	}
	side.Children(func() {
		top := a.Layout().Titlebar()
		if a.Layout() == LayoutGlass {
			top -= 2 * GlassGap
		}
		ui.Row(c).Height(top).Shrink(0).Padding(0, 8, 0, bar.Left+8).AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Spacer(c)
			if a.IconBtn(c, "search", "搜索  ⌘K", CtlSm).Clicked() {
				a.SetSearchOpen(true, "", "")
			}
		})
		ui.Scroll(c).Grow(1).Padding(0, 8).DragWindow().Children(func() {
			ui.Column(c).Gap(1).AlignItems(ui.Stretch).Children(func() {
				for _, s := range Sections {
					if a.NavItem(c.Key(s.ID), s.Icon, s.Label, "", a.Section == s.ID).Clicked() {
						a.Go(s.ID)
					}
				}
			})
		})
		ui.Row(c).Padding(8).Children(func() {
			if a.IconBtn(c, "settings", "设置  ⌘,", CtlSm).Clicked() {
				a.Settings = "general"
			}
		})
	})
}

// mailToolbar is 邮件's toolbar over the list and the page; the list's
// header moves into it.
func (a *App) mailToolbar(c *ui.Context) {
	p := a.P()
	sv := a.SectionView(a.Section)
	ui.Row(c).Height(a.Layout().Titlebar()).Shrink(0).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).DragWindow().Children(func() {
		ui.Row(c).Width(a.Prefs.ListW).Shrink(0).Hidden(a.PanelCollapsed).Children(func() {
			if sv != nil {
				a.ColHeader(c, sv.ListTitle(), func() { sv.ListActions(c) }).Grow(1)
			}
		})
		ui.Row(c).Grow(1).Padding(0, 8).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if isDocSection(a.Section) {
				a.docState(c)
				a.docViewButtons(c)
			}
		})
	})
}

// mailPathBar is 邮件's path under the document: where it is, its state.
func (a *App) mailPathBar(c *ui.Context) {
	p := a.P()
	ui.Row(c).Height(StatusH).Shrink(0).Padding(0, 12).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
		if a.Doc != nil {
			Mono(Txt(c, fmt.Sprintf("%d 字", a.Doc.Words), FsXs, p.Text3))
		}
	})
}

// tabBar is the strip of open documents.
func (a *App) tabBar(c *ui.Context) {
	p := a.P()
	ui.Row(c).Height(TabsH).Shrink(0).Grow(1).MinWidth(0).Padding(0, 4).Gap(2).AlignItems(ui.Center).Children(func() {
		for i, t := range a.Tabs {
			on := i == a.Tab
			tab := ui.ButtonBase(c.Key(t.Key())).Height(26).Padding(0, 8).Gap(6).Radius(Radius).MaxWidth(200)
			if on {
				tab.Background(p.Selected)
			} else if tab.Hovered() {
				tab.Background(p.Hover)
			}
			tab.Children(func() {
				icon := "calendar-days"
				if t.IsNote() {
					icon = "file-text"
				}
				ui.Icon(c, Icon(icon)).Size(13, 13).TextColor(p.Text3)
				Txt(c, a.TabTitle(t), FsSm, p.Text2).NoWrap().Ellipsis("…").MinWidth(0)
				if a.IconBtn(c, "x", "关闭  ⌘W", 16).Clicked() {
					a.CloseTab(i)
				}
			})
			if tab.Clicked() {
				a.ActivateTab(i)
			}
		}
		ui.Spacer(c)
	})
}

// TabTitle names a tab: the note's title, or the journal's day.
func (a *App) TabTitle(t Tab) string {
	if !t.IsNote() {
		return t.Date
	}
	if a.Store == nil {
		return "笔记"
	}
	n := Load(a, "note-title:"+t.ID, func() (string, error) {
		n, err := a.Store.GetNote(t.ID)
		if err != nil || n == nil {
			return "", err
		}
		return n.Title, nil
	})
	if n == "" {
		return "无标题"
	}
	return n
}

// docState shows whether the active document is saved.
func (a *App) docState(c *ui.Context) {
	if a.Doc != nil && a.Doc.Saving {
		Txt(c, "保存中", FsXs, a.P().Text3)
	}
}

// docViewButtons toggle the outline, the width and focus mode.
func (a *App) docViewButtons(c *ui.Context) {
	if a.Section == SecNotes {
		if a.IconBtnOn(c, "table-of-contents", "目录", CtlSm, a.Outline).Clicked() {
			a.Outline = !a.Outline
		}
		if a.IconBtnOn(c, "unfold-horizontal", "宽版", CtlSm, a.WideDoc).Clicked() {
			a.WideDoc = !a.WideDoc
		}
	}
	if a.IconBtn(c, "maximize-2", "专注模式  ⌘.", CtlSm).Clicked() {
		a.SetFocus(true)
	}
}

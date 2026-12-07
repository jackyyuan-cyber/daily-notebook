package gui

import (
	"fmt"
	"strings"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The tab strip of open documents across notes and journal (TabBar.tsx):
// ⌘1–9 jump, ⌘W closes, drag to reorder, middle-click closes. Each layout
// draws it its own way: the console's strip with the open tab level with
// the page, 备忘录's pills in its toolbar, 邮件's Safari tabs and 液态玻璃's
// capsule.

// tabDrag is the value a tab drags, to drop on another tab.
type tabDrag struct{ Key string }

// tabTitles are the titles of every open note tab, queried again after each write.
func (a *App) tabTitles() map[string]store.NoteTitle {
	if a.Store == nil {
		return nil
	}
	var ids []string
	for _, t := range append(append([]Tab(nil), a.Tabs...), splitTabs(a.Split)...) {
		if t.IsNote() {
			ids = append(ids, t.ID)
		}
	}
	return Load(a, "tab-titles:"+strings.Join(ids, ","), func() (map[string]store.NoteTitle, error) { return a.Store.NoteTitles(ids) })
}

func splitTabs(t *Tab) []Tab {
	if t == nil {
		return nil
	}
	return []Tab{*t}
}

// TabTitle names a tab: 今天 or the journal's day, the note's title or 无标题.
func (a *App) TabTitle(t Tab) string {
	if !t.IsNote() {
		if t.Date == today() {
			return "今天"
		}
		return store.FriendlyDate(t.Date)
	}
	if n := a.tabTitles()[t.ID].Title; n != "" {
		return n
	}
	return "无标题"
}

// tabBar is the strip of open documents: capsules in the page's toolbar.
func (a *App) tabBar(c *ui.Context) {
	var pending func()
	tabs := func() {
		for i, t := range a.Tabs {
			if f := a.docTab(c.Key(t.Key()), i, t); f != nil {
				pending = f
			}
		}
	}
	// Easing to its width with the capsule, so a tab sliding over does not clip.
	ui.Row(c).MinWidth(0).Shrink(1).ClipX().Gap(2).AlignItems(ui.Center).Role(ui.RoleTabList).
		Transition(ui.ElementTransition{Width: true, Animation: &animSlide}).Children(tabs)
	if pending != nil {
		pending()
	}
}

// docTab is one tab; what it returns (a close, a move) runs once the
// strip is built, as it changes the tabs being built.
func (a *App) docTab(c *ui.Context, i int, t Tab) (action func()) {
	p := a.P()
	label := a.TabTitle(t)
	// The active tab only lights up in its own section.
	on := i == a.Tab && t.IsNote() == (a.Section == SecNotes)
	tip := label
	if i < 9 {
		tip = fmt.Sprintf("%s  ⌘%d", label, i+1)
	}
	tab := ui.ButtonBase(c).Role(ui.RoleTab).AccessSelected(on).Label(label).Tooltip(tip).Gap(6).Drag(tabDrag{t.Key()})
	hovered := tab.Hovered()
	color := p.Text3
	switch {
	case on:
		color = p.Text
	case hovered:
		color = p.Text2
	}
	color = a.fadeColor(tab, "fg", color)
	iconColor := color
	showX := hovered || on
	tab.Height(26).MinWidth(80).MaxWidth(180).Padding(0, 4, 0, 12).Radius(13)
	a.glassTab(tab, on)
	if on {
		iconColor = p.Accent
	}
	if _, over := ui.DragOver[tabDrag](tab); over {
		tab.InsetShadow(2, 0, 0, 0, p.Accent)
	}
	if d, ok := ui.Drop[tabDrag](tab); ok {
		for from, x := range a.Tabs {
			if x.Key() == d.Key {
				action = func() { a.MoveTab(from, i) }
			}
		}
	}
	tab.PopoverMenu(func(m *ui.Menu) {
		if m.Item("在右侧打开").Disabled(i == a.Tab || (a.Split != nil && a.Split.Same(t))).Chosen() {
			tt := t
			action = func() { a.OpenSplit(&tt) }
		}
		m.Separator()
		if m.Item("关闭标签页").Chosen() {
			action = func() { a.CloseTab(i) }
		}
		if m.Item("关闭其他标签页").Disabled(len(a.Tabs) < 2).Chosen() {
			key := t.Key()
			action = func() { a.CloseTabsFor(func(x Tab) bool { return x.Key() != key }) }
		}
	}, popMenu)
	tab.Children(func() {
		if on {
			a.glassSelection(c, "tabs", 13)
		}
		icon := "calendar-days"
		if t.IsNote() {
			icon = "file-text"
		}
		ui.Icon(c, Icon(icon)).Size(13, 13).Shrink(0).TextColor(iconColor)
		Txt(c, label, FsSm, color).SingleLine().MinWidth(0).Grow(1)
		x := ui.ButtonBase(c).Size(18, 18).Shrink(0).Radius(RadiusSm).Label("关闭").Tooltip("关闭  ⌘W")
		xColor := p.Text3
		if x.Hovered() {
			x.Background(p.Active)
			xColor = p.Text
		}
		if !showX {
			x.Opacity(0)
		}
		x.Children(func() { ui.Icon(c, Icon("x")).Size(12, 12).TextColor(xColor) })
		if x.Clicked() {
			action = func() { a.CloseTab(i) }
		}
	})
	if b, ok := tab.PressedButton(); ok && b == 2 {
		action = func() { a.CloseTab(i) }
	} else if tab.Clicked() && action == nil {
		action = func() { a.ActivateTab(i) }
	}
	return action
}

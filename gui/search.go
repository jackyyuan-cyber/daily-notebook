package gui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"daily-notebook/internal/categories"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The search palette (SearchPalette.tsx): ⌘K searches everything, ">"
// lists the commands. Opened for the split pane, it only offers documents
// and opens the pick on the right.

// palItem is one row of the palette.
type palItem struct {
	key, group string
	icon       string
	// cat draws a transaction's category icon instead of icon.
	cat string
	// title and sub are highlighted where the query matches.
	title, sub string
	right      string
	// kbd shows right as a key.
	kbd      bool
	run      func()
	runSplit func()
}

type palette struct {
	open  bool
	q     string
	index int
	items []palItem
	// typed is the query the index was last reset for; hover the row the
	// pointer was over, so only moving onto another row picks it.
	typed, hover string
	scroll       bool
}

var hitIcons = map[string]string{"note": "file-text", "journal": "calendar-days", "todo": "circle-check", "transaction": "wallet"}
var hitTypes = map[string]string{"note": "笔记", "journal": "日记", "todo": "待办", "transaction": "账目"}

func init() { registerOverlay(50, func(a *App, c *ui.Context) { a.searchPalette(c) }) }

func (a *App) closePalette() { a.SetSearchOpen(false, "", "") }

// openDoc opens a document in the main pane or the split one.
func (a *App) openDoc(t Tab, split bool) {
	if split {
		a.OpenSplit(&t)
		return
	}
	if t.IsNote() {
		a.ShowNotes("", "")
		a.OpenNote(t.ID, false)
	} else {
		a.OpenJournal(t.Date, false)
	}
}

// paletteItems are the rows for what is typed.
func (a *App) paletteItems(cmdMode, forSplit bool, query string) []palItem {
	var out []palItem
	docItem := func(t Tab, group, title, sub, right string) palItem {
		icon := "calendar-days"
		if t.IsNote() {
			icon = "file-text"
		}
		return palItem{key: group + t.Key(), group: group, icon: icon, title: title, sub: sub, right: right,
			run: func() { a.openDoc(t, forSplit) }, runSplit: func() { a.openDoc(t, true) }}
	}
	cmdItem := func(cmd *Command, group string) palItem {
		keys := cmd.KeysLabel(a)
		return palItem{key: group + cmd.ID, group: group, icon: cmd.Icon, title: cmd.Label, right: keys, kbd: keys != "",
			run: func() { a.RunCommand(cmd.ID) }}
	}
	recent := a.Prefs.RecentCommands
	matching := func() []*Command {
		var list []*Command
		for _, cmd := range Commands() {
			if cmd.Shown(a) && cmd.Match(query) {
				list = append(list, cmd)
			}
		}
		return list
	}

	if cmdMode {
		list := matching()
		if query == "" {
			rank := func(id string) int {
				if i := slices.Index(recent, id); i >= 0 {
					return i
				}
				return 99
			}
			slices.SortStableFunc(list, func(x, y *Command) int { return rank(x.ID) - rank(y.ID) })
		}
		for _, cmd := range list {
			out = append(out, cmdItem(cmd, "命令"))
		}
		return out
	}

	if query == "" {
		for i, t := range a.Tabs {
			if i != a.Tab || forSplit {
				right := ""
				if i < 9 {
					right = fmt.Sprintf("⌘%d", i+1)
				}
				it := docItem(t, "标签页", a.TabTitle(t), "", right)
				it.kbd = right != ""
				out = append(out, it)
			}
		}
		if !forSplit {
			n := 0
			for _, id := range recent {
				if cmd := CommandByID(id); cmd != nil && cmd.Shown(a) && n < 4 {
					out = append(out, cmdItem(cmd, "最近使用"))
					n++
				}
			}
		}
		return out
	}

	if day, ok := store.ParseDay(query); ok {
		out = append(out, docItem(JournalTab(day), "跳转", store.FriendlyDate(day)+"的日记", "", day))
	}
	var hits []store.SearchHit
	if a.Store != nil {
		hits = Load(a, "search:"+query, func() ([]store.SearchHit, error) {
			return a.Store.Search(query, categories.KeysNamed(query), categories.FullLabel)
		})
	}
	for _, h := range hits {
		if forSplit && (h.Type == "todo" || h.Type == "transaction") {
			continue
		}
		date := ""
		if h.Date != nil {
			date = *h.Date
		}
		title := h.Title
		if h.Type == "journal" {
			title = store.FriendlyDate(date) + "的日记"
		} else if title == "" {
			title = "无标题"
		}
		right := hitTypes[h.Type]
		if date != "" && h.Type != "journal" {
			right += " · " + store.FriendlyDate(date)
		}
		switch h.Type {
		case "note", "journal":
			t := NoteTab(h.ID)
			if h.Type == "journal" {
				t = JournalTab(date)
			}
			it := docItem(t, "内容", title, h.Snippet, right)
			it.icon = hitIcons[h.Type]
			out = append(out, it)
		default:
			h := h
			out = append(out, palItem{key: h.Type + h.ID, group: "内容", icon: hitIcons[h.Type], cat: h.Category,
				title: title, sub: h.Snippet, right: right, run: func() {
					if h.Type == "todo" {
						a.Go(SecTodos)
						a.SetTodoFilter("all")
						a.TodoID = h.ID
					} else {
						a.Go(SecLedger)
						a.LedgerView, a.TripItem = LedgerMonth, nil
						a.SetLedgerMonth(store.MonthOf(date))
						a.TxID = h.ID
					}
				}})
		}
	}
	if !forSplit {
		list := matching()
		for _, cmd := range list[:min(3, len(list))] {
			out = append(out, cmdItem(cmd, "命令"))
		}
	}
	return out
}

func (a *App) pick(it palItem, split bool) {
	a.closePalette()
	if split && it.runSplit != nil {
		it.runSplit()
	} else if it.run != nil {
		it.run()
	}
	a.Invalidate()
}

func (a *App) searchPalette(c *ui.Context) {
	st := Local(a, "palette", func() *palette { return &palette{} })
	if !a.SearchOpen {
		st.open = false
		return
	}
	if !st.open {
		*st = palette{open: true, q: a.SearchSeed, typed: a.SearchSeed}
	}
	p := a.P()
	forSplit := a.SearchTarget == "split"
	cmdMode := !forSplit && strings.HasPrefix(st.q, ">")
	query := st.q
	if cmdMode {
		query = query[1:]
	}
	query = strings.TrimSpace(query)
	st.items = a.paletteItems(cmdMode, forSplit, query)
	if st.q != st.typed {
		st.typed, st.index = st.q, 0
	}
	st.index = max(0, min(st.index, len(st.items)-1))

	w, h := c.Size()
	dim := ui.RGBA(10, 10, 12, 0.2)
	if p.Dark {
		dim = ui.RGBA(0, 0, 0, 0.5)
	}
	ui.Overlay(c, func() {
		back := ui.Column(c.Key("palette")).Absolute().Left(0).Top(0).Right(0).Bottom(0).AlignItems(ui.Center).
			Padding(h*0.12, 0, 0, 0).Background(dim).Modal()
		back.Children(func() {
			panel := ui.Column(c).Width(min(600, w-48)).MaxHeight(h*0.6).Radius(RadiusLg).Background(p.Surface).
				Border(1, p.BorderStrong).Clip().AlignItems(ui.Stretch).Role(ui.RoleDialog).Label("搜索")
			p.ShadowLg.Apply(panel)
			a.overlayIn(c, back, panel)
			panel.Children(func() {
				a.paletteInput(c, st, cmdMode, forSplit)
				ui.Scroll(c).Shrink(1).MinHeight(0).Padding(4).Children(func() {
					ui.Column(c).AlignItems(ui.Stretch).Children(func() { a.paletteRows(c, st, query) })
					if len(st.items) == 0 && (query != "" || cmdMode) {
						empty := "没有找到「" + query + "」"
						if cmdMode {
							empty = "没有匹配的命令"
						}
						Txt(c, empty, Fs, p.Text3).Padding(32, 16).TextAlign(ui.Center).FillWidth()
					}
				})
				ui.Row(c).Shrink(0).Padding(6, 16).Gap(12).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.Border).Children(func() {
					hint := func(keys, label string) {
						ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
							a.Kbd(c, keys)
							Txt(c, label, FsXs, p.Text3).NoWrap()
						})
					}
					hint("↵", "打开")
					if !cmdMode && !forSplit {
						hint("⌘↵", "右侧打开")
						hint(">", "命令")
					}
				})
			})
			if panel.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				a.closePalette()
			}
		})
	})
}

func (a *App) paletteInput(c *ui.Context, st *palette, cmdMode, forSplit bool) {
	p := a.P()
	ui.Row(c).Height(48).Shrink(0).Padding(0, 16).Gap(8).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		if cmdMode {
			ui.Icon(c, Icon("chevron-right")).Size(18, 18).TextColor(p.Accent)
		} else {
			ui.Icon(c, Icon("search")).Size(17, 17).TextColor(p.Text3)
		}
		placeholder := "搜索或输入 > 执行命令"
		if forSplit {
			placeholder = "搜索笔记、日记或日期"
		}
		in := ui.TextInputBase(c.Key("palette-q"), &st.q).Placeholder(placeholder).PlaceholderColor(p.Text3).
			FontSize(FsLg).TextColor(p.Text).Grow(1).MinWidth(0).AutoFocus().Label("搜索")
		in.OnTextKey(func(k ui.TextKey) bool {
			down := k.Key == ui.KeyDown && k.Mods == 0 || k.Key == ui.KeyN && k.Mods == ui.Ctrl
			up := k.Key == ui.KeyUp && k.Mods == 0 || k.Key == ui.KeyP && k.Mods == ui.Ctrl
			switch {
			case k.Key == ui.KeyEscape:
				a.closePalette()
			case down:
				st.index, st.scroll = min(st.index+1, len(st.items)-1), true
			case up:
				st.index, st.scroll = max(st.index-1, 0), true
			case k.Key == ui.KeyEnter:
				if st.index >= 0 && st.index < len(st.items) {
					a.pick(st.items[st.index], k.Mods&(ui.Cmd|ui.Ctrl) != 0)
				}
			default:
				return false
			}
			return true
		})
		if forSplit {
			Txt(c, "右侧", FsXs, p.Accent).FontWeight(500).Padding(2, 6).Radius(RadiusSm).Background(p.AccentSoft).NoWrap()
		}
	})
}

func (a *App) paletteRows(c *ui.Context, st *palette, query string) {
	p := a.P()
	group, hover := "", ""
	var picked *palItem
	split := false
	for i, it := range st.items {
		if it.group != group {
			group = it.group
			// 10px: in line with the rows' text.
			Txt(c, group, FsSm, p.Text3).FontWeight(500).Padding(8, 10, 4, 10)
		}
		on := i == st.index
		glass := a.Layout() == LayoutGlass
		row := ui.ButtonBase(c.Key(it.key)).FillWidth().MinHeight(32).Padding(6, 10).Gap(8).Radius(Radius).AlignItems(ui.Center).Justify(ui.Start).Label(it.title)
		console, mac := a.consoleMotion(), a.Layout() == LayoutMac
		if on {
			if !console && !mac && !glass {
				row.Background(p.Active)
			}
			if st.scroll {
				row.ScrollIntoView()
				st.scroll = false
			}
		}
		if row.Hovered() {
			hover = it.key
			if st.hover != it.key && !on {
				st.index = i
			}
		}
		iconColor := p.Text3
		if on {
			iconColor = p.Text
		}
		row.Children(func() {
			switch {
			case on && console:
				a.selTileColor(c, row, "palette", Radius, p.Active, false)
			case on && mac:
				a.selFill(c, "palette", Radius, p.Active) // the highlight glides with the arrows (layout_mac.go)
			case on && glass:
				a.selFill(c, "palette", Radius, p.Active)
			}
			if it.cat != "" {
				cat := categories.Get(it.cat)
				col := ui.Hex(cat.Color)
				ui.Row(c).Size(20, 20).Shrink(0).Radius(Radius).Background(col.Alpha(0.16)).Center().Children(func() {
					ui.Icon(c, Icon(cat.Icon)).Size(12, 12).TextColor(col)
				})
			} else {
				ui.Icon(c, Icon(it.icon)).Size(15, 15).Shrink(0).TextColor(iconColor)
			}
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.RichText(c, a.marked(it.title, query, Fs, p.Text)...).SingleLine().MinWidth(0)
				if it.sub != "" {
					ui.RichText(c, a.marked(it.sub, query, FsSm, p.Text2)...).SingleLine().MinWidth(0)
				}
			})
			if it.right != "" {
				if it.kbd {
					a.Kbd(c, it.right).Shrink(0)
				} else {
					Txt(c, it.right, FsXs, p.Text3).NoWrap().FontFeatures("tnum").Shrink(0)
				}
			}
		})
		if row.Clicked() {
			it := it
			picked, split = &it, row.ClickModifiers()&(ui.Cmd|ui.Ctrl) != 0
		}
	}
	st.hover = hover
	if picked != nil {
		a.pick(*picked, split)
	}
}

// marked is text with the query's first match marked, as search results are.
func (a *App) marked(text, q string, size float32, color ui.Color) []ui.Span {
	plain := func(s string) ui.Span { return ui.Span{Text: s, Size: size, Color: color} }
	i, n := foldIndex(text, q)
	if q == "" || i < 0 {
		return []ui.Span{plain(text)}
	}
	r := []rune(text)
	return []ui.Span{plain(string(r[:i])),
		{Text: string(r[i : i+n]), Size: size, Color: color, Background: a.P().Mark, Radius: RadiusSm},
		plain(string(r[i+n:]))}
}

// foldIndex finds q in s ignoring case, in runes: where, and how long.
func foldIndex(s, q string) (int, int) {
	rs, rq := []rune(s), []rune(q)
	if len(rq) == 0 {
		return -1, 0
	}
	for i := 0; i+len(rq) <= len(rs); i++ {
		ok := true
		for j, c := range rq {
			if unicode.ToLower(rs[i+j]) != unicode.ToLower(c) {
				ok = false
				break
			}
		}
		if ok {
			return i, len(rq)
		}
	}
	return -1, 0
}

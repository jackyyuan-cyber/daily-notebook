package gui

import (
	"daily-notebook/internal/store"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Command is an action the app can take by name: the native menu, the
// shortcuts and the command palette (⌘K, then ">") all run these
// (src/commands.ts).
type Command struct {
	ID    string
	Label string
	// Keys is the shortcut as shown, e.g. "⌘⇧L" or "G D"; KeysOf is read when shown.
	Keys   string
	KeysOf func(a *App) string
	// Kw are extra words to match: pinyin initials and English.
	Kw   string
	Icon string
	Run  func(a *App)
	// When hides the command from the palette when it says no.
	When func(a *App) bool
}

// registerCommand adds commands; call it from init.
func registerCommand(cs ...*Command) { commands = append(commands, cs...) }

// Commands lists every command, in the palette's order.
func Commands() []*Command { return commands }

// CommandByID finds a command.
func CommandByID(id string) *Command {
	for _, c := range commands {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Shown reports whether the palette lists c now.
func (c *Command) Shown(a *App) bool { return c.When == nil || c.When(a) }

// KeysLabel is the shortcut as shown.
func (c *Command) KeysLabel(a *App) string {
	if c.KeysOf != nil {
		return c.KeysOf(a)
	}
	return c.Keys
}

// Match matches a command against what was typed: label, keywords, or initials.
func (c *Command) Match(q string) bool {
	s := strings.ToLower(strings.TrimSpace(q))
	if s == "" {
		return true
	}
	if strings.Contains(strings.ToLower(c.Label), s) {
		return true
	}
	for _, w := range strings.Fields(c.Kw) {
		if strings.HasPrefix(w, s) {
			return true
		}
	}
	return false
}

var tabCmd = regexp.MustCompile(`^tab-(\d)$`)

// RunCommand runs a command by id; the palette's order remembers what was used.
func (a *App) RunCommand(id string) {
	doc := isDocSection(a.Section)
	if m := tabCmd.FindStringSubmatch(id); m != nil {
		n, _ := strconv.Atoi(m[1])
		if !doc {
			return
		}
		if n == 9 {
			a.ActivateTab(len(a.Tabs) - 1)
		} else {
			a.ActivateTab(n - 1)
		}
		return
	}
	switch id {
	case "next-tab", "prev-tab":
		if !doc || len(a.Tabs) == 0 {
			return
		}
		step := 1
		if id == "prev-tab" {
			step = -1
		}
		a.ActivateTab((a.Tab + step + len(a.Tabs)) % len(a.Tabs))
		return
	case "search":
		a.SetSearchOpen(!a.SearchOpen, "", "")
		return
	case "commands":
		a.SetSearchOpen(true, ">", "")
		return
	}
	c := CommandByID(id)
	if c == nil {
		return
	}
	c.Run(a)
	recent := append([]string{id}, slices.DeleteFunc(slices.Clone(a.Prefs.RecentCommands), func(x string) bool { return x == id })...)
	a.Prefs.RecentCommands = recent[:min(6, len(recent))]
	a.Invalidate()
}

// ToggleTheme switches between light and dark, from whatever shows now.
func (a *App) ToggleTheme() {
	dark := a.P().Dark
	a.SetPrefs(func(p *Prefs) {
		if dark {
			p.Theme = "light"
		} else {
			p.Theme = "dark"
		}
	})
}

// NewNote makes a note and opens it in its own tab, so what was open stays
// (Notes.tsx newNote): in the folder in view when the notes show, else
// outside any folder; a tag view gives way to the folder's.
func (a *App) NewNote() {
	if a.Store == nil {
		return
	}
	var opts store.NewNote
	folder := ""
	if a.Section == SecNotes {
		folder = a.FolderID
	}
	if folder != "" {
		opts.FolderID = &folder
	}
	id, err := a.Store.CreateNote(opts)
	if err != nil {
		a.Toast("新建笔记失败")
		return
	}
	if a.Section != SecNotes {
		a.ShowNotes("", "")
	} else if a.Tag != "" {
		a.ShowNotes(a.FolderID, "")
	}
	a.OpenNote(id, true)
	a.Rev++
}

// FocusQuickAdd asks the todos list to focus its quick-add field.
var FocusQuickAdd bool

func init() {
	ui := func(f func(a *App)) func(a *App) { return f }
	registerCommand(
		&Command{ID: "new-note", Label: "新建笔记", Keys: "⌘N", Kw: "xjbj new note", Icon: "square-pen", Run: ui(func(a *App) { a.NewNote() })},
		&Command{ID: "today", Label: "打开今天的日记", Keys: "⌘J", Kw: "jtdrj today journal", Icon: "calendar-days", Run: func(a *App) { a.OpenJournal(today(), false) }},
		&Command{ID: "quick-capture", Label: "速记到今天的日记", Kw: "sj kj quick capture journal", Icon: "zap",
			KeysOf: func(a *App) string { return QuickKeysLabel(a) },
			Run:    func(a *App) { a.Svc.ShowQuickPanel() },
			When:   func(a *App) bool { return a.Svc.ShowQuickPanel != nil }},
		&Command{ID: "new-todo", Label: "新建待办", Keys: "⌘⇧T", Kw: "xjdb new todo", Icon: "circle-check", Run: func(a *App) {
			a.Go(SecTodos)
			if a.TodoFilter == "done" || a.TodoFilter == "notes" {
				a.SetTodoFilter("today")
			}
			FocusQuickAdd = true
		}},
		&Command{ID: "new-transaction", Label: "记一笔", Keys: "⌘⇧L", Kw: "jyb jz ledger expense", Icon: "wallet", Run: func(a *App) { a.QuickTxOpen = true }},
		&Command{ID: "go-journal", Label: "转到日记", Keys: "G D", Kw: "zd rj journal", Icon: "calendar-days", Run: func(a *App) { a.Go(SecJournal) }},
		&Command{ID: "go-notes", Label: "转到笔记", Keys: "G N", Kw: "zd bj notes", Icon: "book-open", Run: func(a *App) { a.ShowNotes(a.FolderID, a.Tag) }},
		&Command{ID: "go-todos", Label: "转到待办", Keys: "G T", Kw: "zd db todos", Icon: "circle-check", Run: func(a *App) { a.Go(SecTodos) }},
		&Command{ID: "go-ledger", Label: "转到记账", Keys: "G L", Kw: "zd jz ledger", Icon: "wallet", Run: func(a *App) { a.Go(SecLedger) }},
		&Command{ID: "go-trips", Label: "转到事项预算", Kw: "zd sxys ys lx trip budget travel 旅行 预算", Icon: "plane", Run: func(a *App) {
			a.Go(SecLedger)
			a.LedgerView, a.TripItem = LedgerTrips, nil
		}},
		&Command{ID: "new-trip", Label: "新建事项预算", Kw: "xj sx ys lx trip budget travel 旅行 预算", Icon: "plane", Run: func(a *App) {
			a.Go(SecLedger)
			a.LedgerView = LedgerTrips
			a.TripID, a.TripItem = "new", &TripItem{Kind: "edit"}
		}},
		&Command{ID: "go-subs", Label: "转到订阅", Kw: "zd dy hy subscription 订阅 会员 续费", Icon: "repeat", Run: func(a *App) {
			a.Go(SecLedger)
			a.LedgerView, a.TripItem = LedgerSubs, nil
		}},
		&Command{ID: "new-sub", Label: "新建订阅", Kw: "xj dy hy subscription 订阅 会员 续费", Icon: "repeat", Run: func(a *App) {
			a.Go(SecLedger)
			a.LedgerView, a.TripItem = LedgerSubs, nil
			a.OpenSub("new", false)
		}},
		&Command{ID: "go-trash", Label: "转到回收站", Keys: "G R", Kw: "zd hsz trash", Icon: "trash-2", Run: func(a *App) { a.Go(SecTrash) }},
		&Command{ID: "focus", Label: "专注模式", Keys: "⌘.", Kw: "zzms zz focus zen", Icon: "maximize-2", Run: func(a *App) { a.SetFocus(!a.Focus) }},
		&Command{ID: "split", Label: "在右侧打开…", Keys: "⌥⌘\\", Kw: "fp zcdk split", Icon: "columns-2", Run: func(a *App) {
			if a.Split != nil {
				a.OpenSplit(nil)
			} else {
				a.SetSearchOpen(true, "", "split")
			}
		}, When: func(a *App) bool { return a.Split == nil }},
		&Command{ID: "close-split", Label: "关闭分屏", Keys: "⌥⌘\\", Kw: "gbfp split close", Icon: "x", Run: func(a *App) { a.OpenSplit(nil) },
			When: func(a *App) bool { return a.Split != nil }},
		&Command{ID: "toggle-outline", Label: "显示/隐藏目录", Kw: "xsyc ml dg outline toc", Icon: "table-of-contents", Run: func(a *App) { a.Outline = !a.Outline },
			When: func(a *App) bool { return a.Section == SecNotes }},
		&Command{ID: "toggle-wide", Label: "切换宽版/窄版", Kw: "qhkb kb zb kd wide narrow width", Icon: "unfold-horizontal", Run: func(a *App) { a.WideDoc = !a.WideDoc },
			When: func(a *App) bool { return a.Section == SecNotes }},
		&Command{ID: "toggle-sidebar", Label: "显示/隐藏列表", Keys: "⌘\\", Kw: "lb mb panel", Icon: "panel-left", Run: func(a *App) { a.PanelCollapsed = !a.PanelCollapsed }},
		&Command{ID: "close-tab", Label: "关闭标签页", Keys: "⌘W", Kw: "gbbqy close tab", Icon: "x", Run: func(a *App) {
			if isDocSection(a.Section) {
				a.CloseTab(-1)
			}
		}, When: func(a *App) bool { return isDocSection(a.Section) && a.Tab >= 0 }},
		&Command{ID: "toggle-theme", Label: "切换浅色/深色", Keys: "⌘⇧D", Kw: "qhzt zt theme dark light ss qs", Icon: "sun-moon", Run: func(a *App) { a.ToggleTheme() }},
		&Command{ID: "theme-system", Label: "外观跟随系统", Kw: "gsxt theme system", Icon: "monitor", Run: func(a *App) {
			a.SetPrefs(func(p *Prefs) { p.Theme = "system" })
		}, When: func(a *App) bool { return a.Prefs.Theme != "system" }},
	)
	for _, l := range []struct {
		layout   Layout
		kw, icon string
	}{
		{LayoutConsole, "gzt console", "panels-top-left"},
		{LayoutMac, "bwl notes mac macos", "app-window-mac"},
		{LayoutMail, "yj mail macos", "mail"},
		{LayoutGlass, "ytbl glass liquid macos", "gallery-vertical-end"},
	} {
		registerCommand(&Command{ID: "layout-" + string(l.layout), Label: "切换到「" + LayoutLabel(l.layout) + "」布局", Kw: "qhbj bj layout " + l.kw, Icon: l.icon,
			Run:  func(a *App) { a.SetPrefs(func(p *Prefs) { p.Layout = l.layout }) },
			When: func(a *App) bool { return a.Prefs.Layout != l.layout }})
	}
	registerCommand(
		&Command{ID: "sync", Label: "立即同步", Keys: "⌥⌘S", Kw: "ljtb sync", Icon: "refresh-cw", Run: func(a *App) {
			if a.Svc.SyncNow != nil {
				a.Svc.SyncNow()
			}
		}},
		&Command{ID: "settings", Label: "设置", Keys: "⌘,", Kw: "sz settings preferences", Icon: "settings", Run: func(a *App) { a.Settings = "general" }},
		&Command{ID: "sync-settings", Label: "同步设置", Kw: "tbsz sync settings cos", Icon: "cloud", Run: func(a *App) { a.Settings = "sync" }},
		&Command{ID: "check-updates", Label: "检查更新", Kw: "jcgx bbgx check updates version", Icon: "circle-arrow-up", Run: func(a *App) {
			a.Settings = "update"
			if a.Svc.CheckForUpdates != nil {
				a.Svc.CheckForUpdates()
			}
		}, When: func(a *App) bool { return a.Svc.CheckForUpdates != nil }},
	)
}

// QuickKeysLabel is the quick-capture shortcut as shown; the settings module
// replaces it once it knows the shortcut.
var QuickKeysLabel = func(a *App) string { return "" }

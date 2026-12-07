package gui

import (
	"fmt"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The todos module (src/features/todos/Todos.tsx): the filters in the list
// column (TodoFilters), the table on the page driven from the keyboard
// (TodoTable), the open tasks of notes, and the selected todo's drawer
// (TodoDetail, todos_detail.go). Look: todos.css and todos-table.css.

type todoFilterDef struct {
	Key   TodoFilter
	Label string
	Icon  string
	Hint  string
}

var todoFilters = []todoFilterDef{
	{"today", "今天", "sun", ""},
	{"upcoming", "计划", "calendar-clock", ""},
	{"all", "全部", "inbox", ""},
	{"done", "已完成", "circle-check", ""},
	{"notes", "笔记中", "file-text", "笔记和日记里未完成的勾选项，输入 [ ] 或 /待办 创建"},
}

func todoFilterLabel(f TodoFilter) string {
	for _, d := range todoFilters {
		if d.Key == f {
			return d.Label
		}
	}
	return "今天"
}

type todoPriority struct {
	Label string
	Color func(p *Palette) ui.Color // nil for none
}

var todoPriorities = []todoPriority{
	{"无", nil},
	{"低", func(p *Palette) ui.Color { return p.Blue }},
	{"中", func(p *Palette) ui.Color { return p.Amber }},
	{"高", func(p *Palette) ui.Color { return p.Red }},
}

func todoPriorityOf(n int64) todoPriority {
	if n < 0 || int(n) >= len(todoPriorities) {
		return todoPriorities[0]
	}
	return todoPriorities[n]
}

// todoFocus names the fields the module moves the keyboard focus to
// (FocusBind); zero is none, and setting it gives the keyboard back to the table.
type todoFocus int

const (
	todoFocusNone todoFocus = iota
	todoFocusQuickAdd
	todoFocusTitle
)

// todoFlip is a row being checked off: shown done at once, written after a
// beat so the check registers before the row leaves its filter.
type todoFlip struct {
	at    time.Time
	done  bool
	title string
	next  string // the row the cursor moves on to
}

// todoFlipDelay is how long a checked row stays before it leaves.
const todoFlipDelay = 450 * time.Millisecond

type todosView struct {
	a *App
	// draft is the quick-add line.
	draft string
	focus todoFocus
	// flipping are rows being checked off, by id.
	flipping map[string]todoFlip
	// dueOpen is the todo whose due-date menu shows.
	dueOpen string
	// reveal scrolls the selected row into view in the next build.
	reveal bool
	det    todoDetail
}

func init() {
	registerSection(SecTodos, func(a *App) SectionView {
		return &todosView{a: a, flipping: map[string]todoFlip{}}
	})
}

func (s *todosView) ListTitle() string         { return "待办" }
func (s *todosView) ListActions(c *ui.Context) {}

// List is TodoFilters: the views with their counts.
func (s *todosView) List(c *ui.Context) {
	a := s.a
	counts := Load(a, "todo-counts", func() (store.TodoCounts, error) {
		if a.Store == nil {
			return store.TodoCounts{}, nil
		}
		return a.Store.TodoCounts()
	})
	ui.Scroll(c.Key("todo-filters")).Grow(1).Children(func() {
		ui.Column(c).Padding(4, 4, 16, 4).Gap(1).AlignItems(ui.Stretch).Children(func() {
			for _, f := range todoFilters {
				count := ""
				var n int64
				switch f.Key {
				case "today":
					n = counts.Today
				case "upcoming":
					n = counts.Upcoming
				case "all":
					n = counts.All
				case "done":
					n = counts.Done
				}
				if n > 0 {
					count = fmt.Sprint(n)
				}
				item := a.NavItem(c.Key(f.Key), f.Icon, f.Label, count, a.TodoFilter == f.Key)
				if f.Hint != "" {
					item.Tooltip(f.Hint)
				}
				if item.Clicked() && a.TodoFilter != f.Key {
					s.flush()
					a.SetTodoFilter(f.Key)
					s.dueOpen = ""
				}
			}
		})
	})
}

func (s *todosView) todos() []store.Todo {
	a := s.a
	f := a.TodoFilter
	if f == "notes" || a.Store == nil {
		return nil
	}
	return Load(a, "todos:"+string(f), func() ([]store.Todo, error) { return a.Store.ListTodos(store.TodoFilter(f)) })
}

func (s *todosView) openTasks() []store.OpenTask {
	a := s.a
	if a.TodoFilter != "notes" || a.Store == nil {
		return nil
	}
	return Load(a, "open-tasks", func() ([]store.OpenTask, error) { return a.Store.ListOpenTasks() })
}

// isDone is a row's state as shown: flipped while it is being checked off.
func (s *todosView) isDone(t store.Todo) bool {
	_, flipping := s.flipping[t.ID]
	return (t.Done != 0) != flipping
}

// Page is TodoTable and, beside it, the drawer of the selected todo.
func (s *todosView) Page(c *ui.Context) {
	todos := s.todos()
	s.commitFlips(c, todos)
	if FocusQuickAdd {
		FocusQuickAdd = false
		s.focus = todoFocusQuickAdd
	}
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c.Key("todo-main")).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			s.table(c, todos)
		})
		s.drawer(c, todos)
	})
	s.keys(c, todos)
}

// pageHeader is the page's ColHeader: its title and, for the notes' tasks,
// their count (the filter list shows the others').
func (s *todosView) pageHeader(c *ui.Context, title, count string) {
	a, p := s.a, s.a.P()
	h, size := float32(TabsH), float32(Fs)
	if a.Layout().Mac() {
		h = a.Layout().Titlebar()
	}
	if a.Layout() == LayoutGlass {
		size = FsLg
	}
	row := ui.Row(c).Height(h).Shrink(0).Gap(6).Padding(0, 8, 0, 12).AlignItems(ui.Center).DragWindow()
	if a.Layout() != LayoutGlass {
		row.BorderWidth(0, 0, 1, 0).BorderColor(p.Border)
	}
	row.Children(func() {
		Txt(c, title, size, p.Text).FontWeight(600).NoWrap()
		if count != "" {
			Txt(c, count, FsSm, p.Text3).FontFeatures("tnum").NoWrap()
		}
		ui.Spacer(c)
	})
}

func (s *todosView) table(c *ui.Context, todos []store.Todo) {
	a, p := s.a, s.a.P()
	f := a.TodoFilter
	if f == "notes" {
		tasks := s.openTasks()
		s.pageHeader(c, todoFilterLabel(f), fmt.Sprint(len(tasks)))
		ui.Scroll(c.Key("todo-table-notes")).Grow(1).Children(func() { s.noteTasks(c, tasks) })
		return
	}
	s.pageHeader(c, todoFilterLabel(f), "")
	if f != "done" {
		s.quickAdd(c)
	}
	// .td-head
	ui.Row(c).Height(28).Shrink(0).Padding(0, 16).Gap(12).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		head := func(s string) ui.Element { return Txt(c, s, FsSm, p.Text3).FontWeight(500).NoWrap() }
		ui.Box(c).Width(16).Shrink(0)
		head("标题").Grow(1).MinWidth(0)
		due := "截止"
		if f == "done" {
			due = "完成于"
		}
		head(due).Width(88).Shrink(0)
		head("优先级").Width(64).Shrink(0)
		head("创建").Width(64).Shrink(0).TextAlign(ui.End)
	})
	ui.Scroll(c.Key("todo-table-" + string(f))).Grow(1).Children(func() {
		ui.Column(c).Padding(0, 0, 16, 0).AlignItems(ui.Stretch).Children(func() {
			for _, t := range todos {
				s.row(c, t, todos)
			}
		})
		if len(todos) == 0 {
			title := "没有待办"
			switch f {
			case "done":
				title = "没有已完成的待办"
			case "today":
				title = "今天没有待办"
			}
			a.Empty(c, title, nil)
		}
	})
	s.reveal = false
}

// quickAdd is the new-todo line over the table.
func (s *todosView) quickAdd(c *ui.Context) {
	p := s.a.P()
	q := parseQuickTodo(s.draft, today())
	ui.Row(c).Height(40).Shrink(0).Padding(0, 16).Gap(12).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		ui.Icon(c, Icon("plus")).Size(16, 16).TextColor(p.Text3)
		in := ui.TextInputBase(c.Key("quick-add"), &s.draft).Grow(1).MinWidth(0).FontSize(Fs).TextColor(p.Text).
			Placeholder("新建待办").PlaceholderColor(p.Text3).Label("新建待办").
			Tooltip("可写「明天」「周五」「下周」设截止，「!高」「!中」「!低」设优先级  N").
			FocusBind(&s.focus, todoFocusQuickAdd).
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					s.focus = todoFocusNone
					return true
				}
				return false
			})
		if in.Submitted() {
			s.add(q)
		}
		if strings.TrimSpace(s.draft) != "" && (q.Due != "" || q.Priority > 0) {
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				if q.Due != "" {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("calendar-clock")).Size(11, 11).TextColor(p.Accent)
						Txt(c, todoFriendlyDate(q.Due), FsSm, p.Accent).NoWrap()
					})
				}
				if q.Priority > 0 {
					pr := todoPriorityOf(q.Priority)
					col := pr.Color(p)
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, Icon("flag")).Size(11, 11).TextColor(col)
						Txt(c, pr.Label, FsSm, col).NoWrap()
					})
				}
			})
		}
	})
}

// add makes the quick-add line a todo: its due date, else the filter's day.
func (s *todosView) add(q quickTodo) {
	a := s.a
	if q.Title == "" || a.Store == nil {
		return
	}
	due := q.Due
	if due == "" {
		switch a.TodoFilter {
		case "today":
			due = today()
		case "upcoming":
			due = todoAddDays(today(), 1)
		}
	}
	var dp *string
	if due != "" {
		dp = &due
	}
	id, err := a.Store.CreateTodo(q.Title, dp)
	if err != nil {
		a.Toast("新建待办失败")
		return
	}
	if q.Priority > 0 {
		pr := q.Priority
		_ = a.Store.UpdateTodo(id, store.TodoPatch{Priority: &pr})
	}
	s.draft = ""
	a.Changed()
}

// row is a .td-row: check, title and note, due, priority, created.
func (s *todosView) row(c *ui.Context, t store.Todo, todos []store.Todo) {
	a, p := s.a, s.a.P()
	done := s.isDone(t)
	active := t.ID == a.TodoID
	row := ui.Row(c.Key(t.ID)).Height(32).Shrink(0).Padding(0, 16).Gap(12).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border.Alpha(0.6)).Label(t.Title).
		Transition(ui.ElementTransition{Duration: 150 * time.Millisecond, Colors: true, Exit: &ui.Motion{Collapse: true}})
	switch {
	case active:
		row.Background(p.Selected)
	case row.Hovered():
		row.Background(p.Hover)
	}
	if row.Clicked() && !active {
		s.flush()
		a.TodoID = t.ID
	}
	if active && s.reveal {
		row.ScrollIntoView()
	}
	row.Children(func() {
		if active {
			ui.Box(c).Absolute().Left(0).Top(0).Bottom(0).Width(2).Background(p.Accent).PassThrough()
		}
		tip := "完成  X"
		if done {
			tip = "标记为未完成  X"
		}
		if s.check(c, done, 16, tip).Clicked() {
			s.toggle(t, todos)
		}
		// .td-title
		ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(8).AlignItems(ui.Center).Children(func() {
			title := t.Title
			if title == "" {
				title = "无标题"
			}
			tt := Txt(c, title, Fs, p.Text).SingleLine().MinWidth(0).Shrink(1)
			if done {
				tt.TextColor(p.Text3).Strikethrough().DecorationColor(p.Text3)
			}
			if t.Note != "" {
				Txt(c, strings.SplitN(t.Note, "\n", 2)[0], FsSm, p.Text3).SingleLine().Grow(1).Basis(0).MinWidth(0)
			}
		})
		s.dueCell(c, t, done)
		s.priorityCell(c, t, done)
		Txt(c, todoRelativeTime(t.CreatedAt), FsSm, p.Text3).FontFeatures("tnum").SingleLine().
			Width(64).Shrink(0).TextAlign(ui.End)
	})
}

// check is .check: the round box of a todo, filled with the accent when done.
func (s *todosView) check(c *ui.Context, on bool, size float32, tip string) ui.Element {
	p := s.a.P()
	b := ui.ButtonBase(c).Size(size, size).Shrink(0).Radius(size/2).Border(1.5, p.BorderStrong).Label(tip).Tooltip(tip)
	if b.Hovered() {
		b.Border(1.5, p.Text3)
	}
	if on {
		b.Background(p.Accent).Border(1.5, p.Accent)
	}
	glyph := float32(11)
	if size > 16 {
		glyph = 14
	}
	b.Children(func() {
		if on {
			ui.Icon(c, Icon("check")).Size(glyph, glyph).TextColor(p.AccentText)
		}
	})
	return b
}

// cellBtn is .td-due / .td-pr: plain cell text until hovered.
func (s *todosView) cellBtn(b ui.Element) ui.Element {
	p := s.a.P()
	b.Height(24).Padding(0, 6).Margin(0, 0, 0, -6).Gap(4).Radius(RadiusSm).Justify(ui.Start).AlignSelf(ui.Center)
	if b.Hovered() || b.Pressed() {
		b.Background(p.Active)
	}
	return b
}

func (s *todosView) dueText(t store.Todo) (string, bool) {
	switch {
	case t.Done != 0 && t.CompletedAt != nil:
		return todoRelativeTime(*t.CompletedAt), true
	case t.DueDate != nil && *t.DueDate != "":
		return todoFriendlyDate(*t.DueDate), true
	}
	return "–", false
}

func (s *todosView) dueCell(c *ui.Context, t store.Todo, done bool) {
	p := s.a.P()
	ui.Row(c).Width(88).Shrink(0).AlignItems(ui.Center).Children(func() {
		text, has := s.dueText(t)
		color := p.Text2
		switch {
		case !has:
			color = p.Text4
		case done:
			color = p.Text3
		case t.DueDate != nil && *t.DueDate < today():
			color = p.Red
		}
		label := func() { Txt(c, text, FsSm, color).FontFeatures("tnum").NoWrap() }
		if t.Done != 0 {
			s.cellBtn(ui.ButtonBase(c).Label("设截止日期").Tooltip("设截止日期  D")).Children(label)
			return
		}
		open := s.dueOpen == t.ID
		m := ui.MenuBase(c, &open)
		s.cellBtn(m.Trigger.Label("设截止日期").Tooltip("设截止日期  D")).Children(label)
		if open {
			m.Popup(func(panel ui.Element) {
				s.menuPanel(panel)
				for i, it := range s.dueChoices() {
					if it.sep {
						ui.Box(c).Height(1).Margin(4, 0).Background(p.Border)
						continue
					}
					if s.menuItem(c, m.Item(), it.label, fmt.Sprint(i+1-sepsBefore(s.dueChoices(), i))).Clicked() {
						s.setDue(c, t, it.value)
						open = false
					}
				}
			})
		}
		switch {
		case open:
			s.dueOpen = t.ID
		case s.dueOpen == t.ID:
			s.dueOpen = ""
		}
	})
}

type dueChoice struct {
	label, value string
	sep          bool
}

// dueChoices are the due-date menu's items; digits 1–5 pick them.
func (s *todosView) dueChoices() []dueChoice {
	t := today()
	return []dueChoice{
		{label: "今天", value: t},
		{label: "明天", value: todoAddDays(t, 1)},
		{label: "后天", value: todoAddDays(t, 2)},
		{label: "下周", value: todoAddDays(t, 7)},
		{sep: true},
		{label: "无日期", value: ""},
	}
}

func sepsBefore(items []dueChoice, i int) int {
	n := 0
	for _, it := range items[:i] {
		if it.sep {
			n++
		}
	}
	return n
}

// menuPanel is .menu.
func (s *todosView) menuPanel(panel ui.Element) {
	p := s.a.P()
	panel.MinWidth(180).Padding(4).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).AlignItems(ui.Stretch).Margin(4, 0, 0, 0)
	p.Shadow.Apply(panel)
}

// menuItem is .menu-item with its .menu-hint.
func (s *todosView) menuItem(c *ui.Context, item ui.Element, label, hint string) ui.Element {
	p := s.a.P()
	item.Height(28).Padding(0, 8).Gap(8).Radius(RadiusSm).AlignItems(ui.Center)
	if item.Highlighted() || item.Hovered() {
		item.Background(p.Hover)
	}
	item.Children(func() {
		Txt(c, label, Fs, p.Text).NoWrap().Grow(1)
		if hint != "" {
			Txt(c, hint, FsSm, p.Text3).Padding(0, 0, 0, 16).NoWrap()
		}
	})
	return item
}

func (s *todosView) setDue(c *ui.Context, t store.Todo, due string) {
	a := s.a
	if a.Store == nil {
		return
	}
	patch := store.TodoPatch{DueDate: store.Null[string]()}
	if due != "" {
		patch.DueDate = store.Some(due)
	}
	_ = a.Store.UpdateTodo(t.ID, patch)
	a.Changed()
	if due != "" {
		c.Toast("截止：" + todoFriendlyDate(due))
	} else {
		c.Toast("已清除截止日期")
	}
}

func (s *todosView) priorityCell(c *ui.Context, t store.Todo, done bool) {
	p := s.a.P()
	ui.Row(c).Width(64).Shrink(0).AlignItems(ui.Center).Children(func() {
		b := s.cellBtn(ui.ButtonBase(c).Label("切换优先级").Tooltip("切换优先级  P"))
		pr := todoPriorityOf(t.Priority)
		b.Children(func() {
			if t.Priority <= 0 {
				Txt(c, "–", FsSm, p.Text4)
				return
			}
			col := pr.Color(p)
			if done {
				col = p.Text3
			}
			ui.Icon(c, Icon("flag")).Size(11, 11).TextColor(col)
			Txt(c, pr.Label, FsSm, col).NoWrap()
		})
		if b.Clicked() {
			s.cyclePriority(t)
		}
	})
}

func (s *todosView) cyclePriority(t store.Todo) {
	a := s.a
	if a.Store == nil {
		return
	}
	n := (t.Priority + 1) % 4
	_ = a.Store.UpdateTodo(t.ID, store.TodoPatch{Priority: &n})
	if s.det.id == t.ID && !s.det.dirty {
		s.det.priority = n
	}
	a.Changed()
}

// neighbor is the row after id, else the one before: where the cursor goes
// when id leaves the table.
func todoNeighbor(todos []store.Todo, id string) string {
	for i, t := range todos {
		if t.ID != id {
			continue
		}
		if i+1 < len(todos) {
			return todos[i+1].ID
		}
		if i > 0 {
			return todos[i-1].ID
		}
	}
	return ""
}

// toggle checks a row off (or back on): it shows at once and is written
// after todoFlipDelay, by commitFlips.
func (s *todosView) toggle(t store.Todo, todos []store.Todo) {
	if _, ok := s.flipping[t.ID]; ok {
		return
	}
	// Its time starts with the next build's clock (commitFlips).
	s.flipping[t.ID] = todoFlip{done: t.Done == 0, title: t.Title, next: todoNeighbor(todos, t.ID)}
	s.a.Invalidate()
}

// commitFlips writes the rows checked off whose beat is over.
func (s *todosView) commitFlips(c *ui.Context, todos []store.Todo) {
	a := s.a
	for id, f := range s.flipping {
		if f.at.IsZero() {
			f.at = c.Now()
			s.flipping[id] = f
		}
		if left := todoFlipDelay - c.Now().Sub(f.at); left > 0 {
			c.After(left)
			continue
		}
		delete(s.flipping, id)
		if a.Store == nil {
			continue
		}
		if err := a.Store.SetTodoDone(id, f.done); err != nil {
			continue
		}
		// The cursor moves on to the next row, so X X X clears a list.
		if a.TodoID == id {
			a.TodoID = f.next
		}
		if s.det.id == id {
			s.det.done = f.done
		}
		a.Changed()
		if f.done {
			title := f.title
			if title == "" {
				title = "无标题"
			}
			c.ToastAction("已完成「"+title+"」", "撤销", func() {
				_ = a.Store.SetTodoDone(id, false)
				a.Changed()
			})
		} else {
			c.Toast("已移回未完成")
		}
	}
}

// deleteTodo deletes a todo, offering undo (deleteTodoWithUndo).
func (s *todosView) deleteTodo(c *ui.Context, id string, todos []store.Todo) {
	a := s.a
	if a.Store == nil {
		return
	}
	next := todoNeighbor(todos, id)
	if err := a.Store.DeleteTodo(id); err != nil {
		return
	}
	if a.TodoID == id {
		a.TodoID = next
	}
	a.Changed()
	c.ToastAction("已删除待办", "撤销", func() {
		_ = a.Store.RestoreTodo(id)
		a.Changed()
	})
}

// keys are the table's keys, when nothing takes text and nothing is over
// the window: J / K / ↓ / ↑ move, N types a new todo, X checks, E edits the
// title, D sets the due date (1–5 pick in its menu), P cycles the priority,
// ⌫ deletes and Escape closes the drawer.
func (s *todosView) keys(c *ui.Context, todos []store.Todo) {
	a := s.a
	if a.SearchOpen || a.Settings != "" || a.QuickTxOpen || a.ShareNoteID != "" {
		return
	}
	if s.dueOpen != "" {
		// Digits pick from the open due-date menu.
		keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5}
		choices := []dueChoice{}
		for _, it := range s.dueChoices() {
			if !it.sep {
				choices = append(choices, it)
			}
		}
		for i, k := range keys {
			if c.Shortcut(0, k) {
				for _, t := range todos {
					if t.ID == s.dueOpen {
						s.setDue(c, t, choices[i].value)
					}
				}
				s.dueOpen = ""
			}
		}
		return
	}
	if c.FocusTakesText() || a.TodoFilter == "notes" {
		return
	}
	i := -1
	for k, t := range todos {
		if t.ID == a.TodoID {
			i = k
		}
	}
	move := func(k int) {
		if k < 0 || k >= len(todos) || todos[k].ID == a.TodoID {
			return
		}
		s.flush()
		a.TodoID = todos[k].ID
		s.reveal = true
	}
	if len(todos) > 0 {
		if c.Shortcut(0, ui.KeyJ) || c.Shortcut(0, ui.KeyDown) {
			move(min(i+1, len(todos)-1))
		}
		if c.Shortcut(0, ui.KeyK) || c.Shortcut(0, ui.KeyUp) {
			move(max(i-1, 0))
		}
	}
	if a.TodoFilter != "done" && c.Shortcut(0, ui.KeyN) {
		s.focus = todoFocusQuickAdd
	}
	if i < 0 {
		return
	}
	cur := todos[i]
	switch {
	case c.Shortcut(0, ui.KeyX):
		s.toggle(cur, todos)
	case c.Shortcut(0, ui.KeyE):
		s.focus = todoFocusTitle
	case c.Shortcut(0, ui.KeyD):
		if cur.Done == 0 {
			s.dueOpen = cur.ID
		}
	case c.Shortcut(0, ui.KeyP):
		s.cyclePriority(cur)
	case c.Shortcut(0, ui.KeyBackspace) || c.Shortcut(0, ui.KeyDelete):
		s.flush()
		s.deleteTodo(c, cur.ID, todos)
	case c.Shortcut(0, ui.KeyEscape):
		s.flush()
		a.TodoID = ""
	}
}

// noteTasks are the open tasks of notes, grouped by note (NoteTasks).
func (s *todosView) noteTasks(c *ui.Context, tasks []store.OpenTask) {
	a, p := s.a, s.a.P()
	if len(tasks) == 0 {
		a.Empty(c, "笔记里没有未完成的待办", nil)
		return
	}
	type group struct {
		id    string
		items []store.OpenTask
	}
	var groups []*group
	byID := map[string]*group{}
	for _, t := range tasks {
		g := byID[t.NoteID]
		if g == nil {
			g = &group{id: t.NoteID}
			byID[t.NoteID] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, t)
	}
	ui.Column(c).Padding(0, 8, 16, 8).AlignItems(ui.Stretch).Children(func() {
		for _, g := range groups {
			first := g.items[0]
			label := first.NoteTitle
			if label == "" {
				label = "无标题"
			}
			if first.JournalDate != nil {
				label = "日记 · " + todoFriendlyDate(*first.JournalDate)
			}
			open := func() {
				if first.JournalDate != nil {
					a.OpenJournal(*first.JournalDate, false)
					return
				}
				a.ShowNotes("", "")
				a.OpenNote(first.NoteID, false)
			}
			ui.Column(c.Key(g.id)).AlignItems(ui.Stretch).Children(func() {
				// .list-section-label.link
				h := ui.ButtonBase(c).Padding(16, 8, 4, 8).Gap(6).Justify(ui.Start).AlignItems(ui.Center).Label(label)
				color := p.Text3
				if h.Hovered() {
					color = p.Text
				}
				h.Children(func() {
					ui.Icon(c, Icon("file-text")).Size(12, 12).TextColor(color)
					Txt(c, label, FsSm, color).FontWeight(500).SingleLine().MinWidth(0)
				})
				if h.Clicked() {
					open()
				}
				for i, t := range g.items {
					r := a.ListRow(c.Key(i), false, func() {
						ui.Row(c).Gap(8).AlignItems(ui.Start).Children(func() {
							ui.Box(c).Size(16, 16).Shrink(0).Margin(2, 0, 0, 0).Radius(8).Border(1.5, p.BorderStrong)
							Txt(c, t.Text, Fs, p.Text).Grow(1).MinWidth(0).Wrap()
						})
					}).Label(t.Text)
					if r.Clicked() {
						open()
					}
				}
			})
		}
	})
}

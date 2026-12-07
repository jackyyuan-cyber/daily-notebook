package gui

import (
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// The selected todo's drawer on the right of the table (TodoDetail /
// TodoDoc): its check and title, due date, priority and note. Edits merge
// into one pending save, written a moment after the last keystroke.

// todoDetail is the drawer's copy of the todo being edited.
type todoDetail struct {
	id        string
	loaded    bool
	missing   bool
	title     string
	note      string
	due       string // "" for none
	priority  int64
	done      bool
	createdAt int64
	// dirty: fields edited here and not yet saved; the store's copy then
	// only updates done.
	dirty bool
	timer *time.Timer
	// dateOpen shows the date field's calendar.
	dateOpen bool
}

// todoSaveDelay is how long typing pauses before the drawer saves.
const todoSaveDelay = 400 * time.Millisecond

// flush saves what the drawer holds, when it was edited.
func (s *todosView) flush() {
	d := &s.det
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	if !d.dirty || d.id == "" || s.a.Store == nil {
		return
	}
	d.dirty = false
	title, note, pr := d.title, d.note, d.priority
	patch := store.TodoPatch{Title: &title, Note: &note, Priority: &pr, DueDate: store.Null[string]()}
	if d.due != "" {
		patch.DueDate = store.Some(d.due)
	}
	_ = s.a.Store.UpdateTodo(d.id, patch)
	s.a.Changed()
}

// edited schedules the save of an edit; now saves it at once.
func (s *todosView) edited(now bool) {
	d := &s.det
	d.dirty = true
	if now || s.a.Win == nil {
		s.flush()
		return
	}
	if d.timer != nil {
		d.timer.Stop()
	}
	d.timer = time.AfterFunc(todoSaveDelay, func() { s.a.Update(s.flush) })
}

// syncDetail follows the selected todo: a new one is read in; the one shown
// takes the store's changes to the fields not being edited.
func (s *todosView) syncDetail() {
	a := s.a
	d := &s.det
	if d.id != a.TodoID {
		s.flush()
		*d = todoDetail{id: a.TodoID}
	}
	if d.id == "" || a.Store == nil {
		return
	}
	t := Load(a, "todo:"+d.id, func() (*store.Todo, error) { return a.Store.GetTodo(d.id) })
	first := !d.loaded
	d.loaded = true
	d.missing = t == nil || t.DeletedAt != nil
	if d.missing {
		return
	}
	d.done, d.createdAt = t.Done != 0, t.CreatedAt
	if !d.dirty {
		d.title, d.note, d.priority = t.Title, t.Note, t.Priority
		d.due = ""
		if t.DueDate != nil {
			d.due = *t.DueDate
		}
	}
	if first && d.title == "" {
		s.focus = todoFocusTitle
	}
}

// drawer is .todo-drawer, shown while a todo is selected.
func (s *todosView) drawer(c *ui.Context, todos []store.Todo) {
	a, p := s.a, s.a.P()
	s.syncDetail()
	if a.TodoID == "" {
		return
	}
	d := &s.det
	col := ui.Column(c.Key("todo-drawer")).Width(340).Shrink(0).Background(p.BgList).
		BorderWidth(0, 0, 0, 1).BorderColor(p.Border).AlignItems(ui.Stretch).
		Transition(ui.ElementTransition{Enter: &ui.Motion{X: 4}})
	col.Children(func() {
		if !d.loaded {
			return
		}
		if d.missing {
			s.drawerHeader(c, todos, false)
			a.Empty(c, "待办不存在", nil)
			return
		}
		s.drawerHeader(c, todos, true)
		ui.Scroll(c.Key("todo-form-" + d.id)).Grow(1).Children(func() {
			ui.Column(c).Padding(16, 16, 24, 16).AlignItems(ui.Stretch).Children(func() { s.form(c) })
		})
	})
}

func (s *todosView) drawerHeader(c *ui.Context, todos []store.Todo, found bool) {
	a, p := s.a, s.a.P()
	h := float32(TabsH)
	if a.Layout().Mac() {
		h = a.Layout().Titlebar()
	}
	ui.Row(c).Height(h).Shrink(0).Gap(6).Padding(0, 8, 0, 12).AlignItems(ui.Center).DragWindow().
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		if found {
			Txt(c, "创建于 "+todoRelativeTime(s.det.createdAt), FsSm, p.Text3).NoWrap()
		}
		ui.Spacer(c)
		if found && a.IconBtn(c, "trash-2", "删除  ⌫", CtlSm).Clicked() {
			s.flush()
			s.deleteTodo(c, s.det.id, todos)
		}
		if a.IconBtn(c, "x", "关闭  esc", CtlSm).Clicked() {
			s.flush()
			a.TodoID = ""
		}
	})
}

// form is .todo-form.
func (s *todosView) form(c *ui.Context) {
	a, p := s.a, s.a.P()
	d := &s.det
	// .todo-head
	ui.Row(c).Gap(8).AlignItems(ui.Start).Padding(0, 0, 12, 0).Margin(0, 0, 8, 0).
		BorderWidth(0, 0, 1, 0).BorderColor(p.Border).Children(func() {
		tip := "完成  X"
		if d.done {
			tip = "标记为未完成  X"
		}
		// Centred on the title's first 23px line.
		if s.check(c, d.done, 18, tip).Margin(3, 0, 0, 0).Clicked() && a.Store != nil {
			if err := a.Store.SetTodoDone(d.id, !d.done); err == nil {
				d.done = !d.done
				a.Changed()
			}
		}
		title := ui.TextAreaBase(c.Key("todo-title-"+d.id), &d.title).Grow(1).MinWidth(0).Lines(1, 12).
			FontSize(FsH3).FontWeight(600).LineHeight(1.3).TextColor(p.Text).
			Placeholder("要做什么？").PlaceholderColor(p.Text4).Label("标题").
			FocusBind(&s.focus, todoFocusTitle).
			OnTextKey(func(k ui.TextKey) bool {
				// ↵ or esc hands the keyboard back to the table.
				if (k.Key == ui.KeyEnter || k.Key == ui.KeyEscape) && k.Mods == 0 {
					s.focus = todoFocusNone
					return true
				}
				return false
			})
		if d.done {
			title.TextColor(p.Text3).Strikethrough().DecorationColor(p.Text3)
		}
		if title.Changed() {
			d.title = strings.NewReplacer("\r", "", "\n", "").Replace(d.title)
			s.edited(false)
		}
	})
	// .form-grid
	ui.Column(c).Gap(8).AlignItems(ui.Stretch).Children(func() {
		label := func(s string) { Txt(c, s, FsSm, p.Text3).FontWeight(500).Margin(8, 0, 0, 0) }
		label("截止日期")
		t := today()
		ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			for _, ch := range []struct{ label, value string }{
				{"今天", t}, {"明天", todoAddDays(t, 1)}, {"下周", todoAddDays(t, 7)}, {"无日期", ""},
			} {
				if s.chip(c.Key(ch.label), ch.label, d.due == ch.value, "", ui.Color{}).Clicked() {
					d.due = ch.value
					s.edited(true)
				}
			}
			if v, ok := s.dateField(c, d.due, "其他日期"); ok {
				d.due = v
				s.edited(true)
			}
		})
		label("优先级")
		ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
			for i, pr := range todoPriorities {
				icon, color := "", ui.Color{}
				if pr.Color != nil {
					icon, color = "flag", pr.Color(p)
				}
				if s.chip(c.Key(i), pr.Label, d.priority == int64(i), icon, color).Clicked() {
					d.priority = int64(i)
					s.edited(true)
				}
			}
		})
		label("备注")
		note := ui.TextAreaBase(c.Key("todo-note-"+d.id), &d.note).MinHeight(120).Padding(8).Radius(Radius).
			Background(p.BgMain).Border(1, p.BorderStrong).FontSize(Fs).LineHeight(1.6).TextColor(p.Text).
			Placeholder("补充说明").PlaceholderColor(p.Text4).Label("备注").
			OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEscape && k.Mods == 0 {
					s.focus = todoFocusNone
					return true
				}
				return false
			})
		if note.Focused() {
			note.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
		}
		if note.Changed() {
			s.edited(false)
		}
	})
}

// chip is .chip-btn, on when it is the value chosen.
func (s *todosView) chip(c *ui.Context, label string, on bool, icon string, iconColor ui.Color) ui.Element {
	p := s.a.P()
	b := ui.ButtonBase(c).Height(Ctl).Padding(0, 10).Gap(4).Radius(Radius).Border(1, p.BorderStrong).Background(p.BgMain).Label(label)
	color := p.Text2
	switch {
	case on:
		b.Border(1, p.AccentLine).Background(p.AccentSoft)
		color = p.Accent
	case b.Hovered():
		b.Background(p.Hover)
		color = p.Text
	}
	b.Children(func() {
		if icon != "" {
			ui.Icon(c, Icon(icon)).Size(12, 12).TextColor(iconColor)
		}
		t := Txt(c, label, Fs, color).NoWrap()
		if on {
			t.FontWeight(500)
		}
	})
	return b
}

// dateField is DateInput.tsx with clearable: a field showing the day (or
// the placeholder) and a calendar below it. It returns the day chosen, ""
// when cleared, and whether that happened in this build.
func (s *todosView) dateField(c *ui.Context, value, placeholder string) (string, bool) {
	p := s.a.P()
	d := &s.det
	picked, changed := value, false
	field := ui.ButtonBase(c.Key("todo-date")).Width(160).Height(Ctl).Padding(0, 8).Gap(6).Radius(Radius).
		Border(1, p.BorderStrong).Background(p.BgMain).Justify(ui.Start).AlignItems(ui.Center).Label(placeholder)
	switch {
	case d.dateOpen:
		field.Border(1, p.Accent)
	case field.Hovered():
		field.Border(1, p.Text3.Mix(p.BorderStrong, 0.4))
	}
	if field.FocusVisible() {
		field.Border(1, p.Accent).Shadow(0, 0, 0, 2, p.AccentLine)
	}
	field.Children(func() {
		ui.Icon(c, Icon("calendar-days")).Size(14, 14).TextColor(p.Text3)
		if value != "" {
			Txt(c, todoDateLabel(value), Fs, p.Text).FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
			x := ui.ButtonBase(c).Size(20, 20).Shrink(0).Margin(0, -4, 0, 0).Radius(RadiusSm).Label("清除日期")
			xc := p.Text3
			if x.Hovered() {
				x.Background(p.Active)
				xc = p.Text
			}
			x.Children(func() { ui.Icon(c, Icon("x")).Size(12, 12).TextColor(xc) })
			if x.Clicked() {
				picked, changed = "", true
			}
		} else {
			Txt(c, placeholder, Fs, p.Text4).SingleLine().Grow(1).MinWidth(0)
		}
	})
	if field.Clicked() && !changed {
		d.dateOpen = !d.dateOpen
	}
	ui.PopoverBase(c, field, &d.dateOpen, func(panel ui.Element) {
		popIn(panel)
		panel.Width(256).Padding(8).Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).Margin(4, 0, 0, 0)
		p.Shadow.Apply(panel)
		day := todoParseDay(today())
		if value != "" {
			day = todoParseDay(value)
		}
		cal := ui.Calendar(c, &day).Browse().AutoFocus()
		if cal.Changed() {
			picked, changed = day.Format(isoDay), true
			d.dateOpen = false
		}
	})
	return picked, changed
}

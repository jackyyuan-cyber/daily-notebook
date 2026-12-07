package gui

import (
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestParseQuickTodo(t *testing.T) {
	base := "2026-12-02" // a Wednesday
	cases := []struct {
		in    string
		title string
		due   string
		pr    int64
	}{
		{"买菜", "买菜", "", 0},
		{"买菜 明天", "买菜", "2026-12-03", 0},
		{"今天 交报告 !高", "交报告", "2026-12-02", 3},
		{"开会 周五", "开会", "2026-12-04", 0},
		{"开会 周三", "开会", "2026-12-09", 0},
		{"开会 下周五", "开会", "2026-12-11", 0},
		{"开会 下周", "开会", "2026-12-09", 0},
		{"开会 星期天 !2", "开会", "2026-12-06", 2},
		{"明天的事", "明天的事", "", 0},
		{"读书 ！低", "读书", "", 1},
	}
	for _, c := range cases {
		q := parseQuickTodo(c.in, base)
		if q.Title != c.title || q.Due != c.due || q.Priority != c.pr {
			t.Errorf("parseQuickTodo(%q) = %+v, want %q %q %d", c.in, q, c.title, c.due, c.pr)
		}
	}
}

// seedTodos adds a few todos: two today (one overdue, with a note and a
// priority), one later, one done.
func seedTodos(t *testing.T, a *App) (ids []string) {
	t.Helper()
	st := a.Store
	d := func(n int) *string { s := todoAddDays(today(), n); return &s }
	mk := func(title string, due *string, pr int64, note string) string {
		id, err := st.CreateTodo(title, due)
		if err != nil {
			t.Fatal(err)
		}
		patch := store.TodoPatch{Priority: &pr}
		if note != "" {
			patch.Note = &note
		}
		if err := st.UpdateTodo(id, patch); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
		return id
	}
	mk("交季度报告", d(-1), 3, "财务那边还缺两张表\n第二行")
	mk("买菜", d(0), 0, "")
	mk("预约体检", d(3), 2, "")
	done := mk("给猫买粮", d(-2), 1, "")
	if err := st.SetTodoDone(done, true); err != nil {
		t.Fatal(err)
	}
	a.Changed()
	return ids
}

func TestTodosSnapshots(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, l, theme)
			ids := seedTodos(t, a)
			tt := newTester(a)
			a.Go(SecTodos)
			a.SetTodoFilter("all")
			tt.Frame()
			tt.Advance(time.Second)
			snapshot(t, tt, "todos-"+string(l)+"-"+theme+"-all")
			a.TodoID = ids[0]
			tt.Frame()
			tt.Frame()
			tt.Advance(time.Second)
			snapshot(t, tt, "todos-"+string(l)+"-"+theme+"-detail")
			a.SetTodoFilter("notes")
			tt.Frame()
			tt.Advance(time.Second)
			snapshot(t, tt, "todos-"+string(l)+"-"+theme+"-notes")
			a.SetTodoFilter("done")
			tt.Frame()
			tt.Advance(time.Second)
			snapshot(t, tt, "todos-"+string(l)+"-"+theme+"-done")
		}
	}
}

func todosApp(t *testing.T) (*App, *ui.Tester, []string) {
	a := newTestApp(t, LayoutConsole, "light")
	ids := seedTodos(t, a)
	tt := newTester(a)
	a.Go(SecTodos)
	tt.Frame()
	return a, tt, ids
}

func TestTodosFilters(t *testing.T) {
	a, tt, _ := todosApp(t)
	for _, s := range []string{"今天", "计划", "全部", "已完成", "笔记中", "交季度报告", "买菜", "截止", "优先级"} {
		if !tt.HasText(s) {
			t.Errorf("today: no %q in %v", s, tt.Texts())
		}
	}
	if tt.HasText("预约体检") {
		t.Error("today shows a todo due later")
	}
	if err := tt.Click("计划"); err != nil {
		t.Fatal(err)
	}
	if a.TodoFilter != "upcoming" || !tt.HasText("预约体检") || tt.HasText("买菜") {
		t.Errorf("upcoming: %v", tt.Texts())
	}
	tt.Click("已完成")
	if !tt.HasText("给猫买粮") || !tt.HasText("完成于") || tt.HasText("新建待办") {
		t.Errorf("done: %v", tt.Texts())
	}
	tt.Click("笔记中")
	if !tt.HasText("笔记里没有未完成的待办") {
		t.Errorf("notes: %v", tt.Texts())
	}
}

func TestTodosNoteTasks(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	id, err := a.Store.CreateNote(store.NewNote{})
	if err != nil {
		t.Fatal(err)
	}
	title := "周末计划"
	if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{Title: &title, OpenTasks: []string{"洗车", "整理书架"}}); err != nil {
		t.Skipf("cannot seed open tasks: %v", err)
	}
	a.Changed()
	tt := newTester(a)
	a.Go(SecTodos)
	a.SetTodoFilter("notes")
	tt.Frame()
	snapshot(t, tt, "todos-notes-tasks")
	if !tt.HasText("周末计划") || !tt.HasText("洗车") {
		t.Fatalf("no open tasks: %v", tt.Texts())
	}
	tt.Click("洗车")
	if a.Section != SecNotes || a.NoteID != id {
		t.Errorf("clicking a task opened %s %q", a.Section, a.NoteID)
	}
}

func TestTodosQuickAdd(t *testing.T) {
	a, tt, _ := todosApp(t)
	FocusQuickAdd = true
	tt.Frame()
	tt.Frame()
	if FocusQuickAdd {
		t.Error("FocusQuickAdd not reset")
	}
	tt.Type("写周报 明天 !高")
	tt.Frame()
	if !tt.HasText("明天") || !tt.HasText("高") {
		t.Errorf("no parsed hints: %v", tt.Texts())
	}
	snapshot(t, tt, "todos-quickadd")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	todos, _ := a.Store.ListTodos(store.TodosUpcoming)
	var got *store.Todo
	for i := range todos {
		if todos[i].Title == "写周报" {
			got = &todos[i]
		}
	}
	if got == nil || got.Priority != 3 || got.DueDate == nil || *got.DueDate != todoAddDays(today(), 1) {
		t.Fatalf("added %+v", got)
	}
	// Plain titles in 今天 are due today.
	tt.Type("倒垃圾")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.HasText("倒垃圾") {
		t.Errorf("not in today: %v", tt.Texts())
	}
	// Escape gives the keyboard back to the table: N focuses the field again.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Key(0, ui.KeyN)
	tt.Frame()
	tt.Type("x")
	tt.Frame()
	if a.SectionView(SecTodos).(*todosView).draft != "x" {
		t.Errorf("N did not focus the quick-add field")
	}
}

func TestTodosKeys(t *testing.T) {
	a, tt, ids := todosApp(t)
	s := a.SectionView(SecTodos).(*todosView)
	// J selects the first row and opens the drawer.
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.TodoID != ids[0] {
		t.Fatalf("J chose %q", a.TodoID)
	}
	if !tt.HasText("截止日期") || !tt.HasText("备注") {
		t.Errorf("no drawer: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.TodoID != ids[1] {
		t.Fatalf("J again chose %q", a.TodoID)
	}
	tt.Key(0, ui.KeyK)
	tt.Frame()
	if a.TodoID != ids[0] {
		t.Fatalf("K chose %q", a.TodoID)
	}
	// P cycles the priority: 高 → 无.
	tt.Key(0, ui.KeyP)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[0]); td.Priority != 0 {
		t.Errorf("P set priority %d", td.Priority)
	}
	// D opens the due menu, 2 picks 明天.
	tt.Key(0, ui.KeyD)
	tt.Frame()
	if s.dueOpen != ids[0] {
		t.Fatalf("D did not open the menu")
	}
	snapshot(t, tt, "todos-due-menu")
	tt.Key(0, ui.Key2)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[0]); td.DueDate == nil || *td.DueDate != todoAddDays(today(), 1) {
		t.Errorf("2 set due %v", td.DueDate)
	}
	if s.dueOpen != "" {
		t.Error("menu still open")
	}
	// The todo left 今天; select the remaining one and check it off.
	tt.Frame()
	tt.Key(0, ui.KeyJ)
	tt.Frame()
	if a.TodoID != ids[1] {
		t.Fatalf("J chose %q, want %q", a.TodoID, ids[1])
	}
	tt.Key(0, ui.KeyX)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[1]); td.Done != 0 {
		t.Error("X wrote at once")
	}
	tt.Advance(500 * time.Millisecond)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[1]); td.Done == 0 {
		t.Error("X did not check it off")
	}
	if !tt.HasText("已完成「买菜」") {
		t.Errorf("no toast: %v", tt.Texts())
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	if td, _ := a.Store.GetTodo(ids[1]); td.Done != 0 {
		t.Error("undo did not uncheck it")
	}
	// ⌫ deletes, with undo.
	a.TodoID = ids[1]
	tt.Frame()
	tt.Key(0, ui.KeyBackspace)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[1]); td.DeletedAt == nil {
		t.Fatal("⌫ did not delete")
	}
	if !tt.HasText("已删除待办") {
		t.Errorf("no toast: %v", tt.Texts())
	}
	tt.Click("撤销")
	if td, _ := a.Store.GetTodo(ids[1]); td.DeletedAt != nil {
		t.Error("undo did not restore")
	}
	// Escape closes the drawer.
	a.TodoID = ids[1]
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.TodoID != "" {
		t.Error("Escape kept the drawer")
	}
}

func TestTodoDetailEdits(t *testing.T) {
	a, tt, ids := todosApp(t)
	a.TodoID = ids[1]
	tt.Frame()
	tt.Frame()
	if err := tt.Click("中"); err != nil {
		t.Fatal(err)
	}
	if td, _ := a.Store.GetTodo(ids[1]); td.Priority != 2 {
		t.Errorf("priority %d", td.Priority)
	}
	tt.Click("无日期")
	if td, _ := a.Store.GetTodo(ids[1]); td.DueDate != nil {
		t.Errorf("due %v", *td.DueDate)
	}
	tt.Frame()
	if !tt.HasText("其他日期") {
		t.Errorf("no placeholder: %v", tt.Texts())
	}
	// It left 今天; in 全部, Escape closes the drawer, E edits the title.
	tt.Click("全部")
	a.TodoID = ids[1]
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.TodoID != "" {
		t.Fatal("Escape kept the drawer")
	}
	a.TodoID = ids[1]
	tt.Frame()
	tt.Key(0, ui.KeyE)
	tt.Frame()
	tt.Type("和水果")
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[1]); td.Title != "买菜和水果" {
		t.Errorf("title %q", td.Title)
	}
	// Enter hands the keyboard back: J moves again.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if td, _ := a.Store.GetTodo(ids[1]); td.Title != "买菜和水果" {
		t.Errorf("Enter changed the title: %q", td.Title)
	}
	if tt.Focused("标题") {
		t.Error("Enter kept the focus in the title")
	}
	snapshot(t, tt, "todos-detail-edited")
	// The delete button, with undo.
	if err := tt.Click("删除  ⌫"); err != nil {
		t.Fatal(err)
	}
	if td, _ := a.Store.GetTodo(ids[1]); td.DeletedAt == nil {
		t.Error("not deleted")
	}
}

func TestTodoDetailDateField(t *testing.T) {
	a, tt, ids := todosApp(t)
	a.SetTodoFilter("done")
	a.TodoID = ids[3]
	tt.Frame()
	tt.Advance(time.Second)
	if err := tt.Click(todoDateLabel(todoAddDays(today(), -2))); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	snapshot(t, tt, "todos-detail-calendar")
	if !a.SectionView(SecTodos).(*todosView).det.dateOpen {
		t.Fatal("the calendar did not open")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if err := tt.Click("清除日期"); err != nil {
		t.Fatal(err)
	}
	if td, _ := a.Store.GetTodo(ids[3]); td.DueDate != nil {
		t.Errorf("due %v", *td.DueDate)
	}
}

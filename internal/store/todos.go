package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

// TodoFilter is a todo list view.
type TodoFilter string

const (
	// TodosToday: open, due today or overdue.
	TodosToday TodoFilter = "today"
	// TodosUpcoming: open, due after today.
	TodosUpcoming TodoFilter = "upcoming"
	// TodosAll: every open todo.
	TodosAll TodoFilter = "all"
	// TodosDone: the latest 200 done.
	TodosDone TodoFilter = "done"
)

// Todo is a todos row.
type Todo struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Note        string  `json:"note"`
	Done        int64   `json:"done"`
	DueDate     *string `json:"due_date"`
	Priority    int64   `json:"priority"`
	CompletedAt *int64  `json:"completed_at"`
	Sort        float64 `json:"sort"`
	CreatedAt   int64   `json:"created_at"`
	UpdatedAt   int64   `json:"updated_at"`
	DeletedAt   *int64  `json:"deleted_at"`
}

// ListTodos lists a view's live todos in its order.
func (s *Store) ListTodos(filter TodoFilter) ([]Todo, error) {
	t := s.today()
	switch filter {
	case TodosToday:
		return queryAll[Todo](s, `SELECT * FROM todos WHERE `+live+` AND done = 0 AND due_date IS NOT NULL AND due_date <= ?
         ORDER BY due_date, priority DESC, sort`, t)
	case TodosUpcoming:
		return queryAll[Todo](s, `SELECT * FROM todos WHERE `+live+` AND done = 0 AND due_date > ? ORDER BY due_date, priority DESC, sort`, t)
	case TodosAll:
		return queryAll[Todo](s, `SELECT * FROM todos WHERE `+live+` AND done = 0
         ORDER BY due_date IS NULL, due_date, priority DESC, sort`)
	case TodosDone:
		return queryAll[Todo](s, `SELECT * FROM todos WHERE `+live+` AND done = 1 ORDER BY completed_at DESC LIMIT 200`)
	}
	return nil, fmt.Errorf("store: unknown todo filter %q", filter)
}

// TodoCounts is how many todos each view holds ("done" counts all done).
type TodoCounts struct {
	Today    int64 `json:"today"`
	Upcoming int64 `json:"upcoming"`
	All      int64 `json:"all"`
	Done     int64 `json:"done"`
}

// TodoCounts counts each view.
func (s *Store) TodoCounts() (TodoCounts, error) {
	t := s.today()
	row, err := queryOne[TodoCounts](s, `SELECT
       SUM(done = 0 AND due_date IS NOT NULL AND due_date <= ?) AS today,
       SUM(done = 0 AND due_date > ?) AS upcoming,
       SUM(done = 0) AS "all",
       SUM(done = 1) AS done
     FROM todos WHERE `+live, t, t)
	if err != nil || row == nil {
		return TodoCounts{}, err
	}
	return *row, nil
}

// GetTodo is a todo by id, deleted or not; nil when there is none.
func (s *Store) GetTodo(id string) (*Todo, error) {
	return queryOne[Todo](s, `SELECT * FROM todos WHERE id = ?`, id)
}

// CreateTodo adds an open todo (dueDate nil for none) and returns its id.
func (s *Store) CreateTodo(title string, dueDate *string) (string, error) {
	id := NewID()
	err := s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`INSERT INTO todos(id, title, due_date, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, title, dueDate, t, t, t)
		c.add("todos", id)
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// Opt is an optional field of a patch: Set when present; Value nil sets
// NULL. In JSON a missing key leaves it unset and null sets it to NULL.
type Opt[T any] struct {
	Set   bool
	Value *T
}

// Some is an Opt set to v.
func Some[T any](v T) Opt[T] { return Opt[T]{Set: true, Value: &v} }

// Null is an Opt set to NULL.
func Null[T any]() Opt[T] { return Opt[T]{Set: true} }

// UnmarshalJSON marks the field present.
func (o *Opt[T]) UnmarshalJSON(b []byte) error {
	o.Set = true
	o.Value = nil
	if string(b) == "null" {
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Value = &v
	return nil
}

// IsZero is true when unset, for omitzero.
func (o Opt[T]) IsZero() bool { return !o.Set }

// MarshalJSON writes the value or null.
func (o Opt[T]) MarshalJSON() ([]byte, error) {
	if o.Value == nil {
		return []byte("null"), nil
	}
	return json.Marshal(*o.Value)
}

// TodoPatch is the fields of a todo to change; nil / unset ones stay.
type TodoPatch struct {
	Title    *string     `json:"title,omitempty"`
	Note     *string     `json:"note,omitempty"`
	DueDate  Opt[string] `json:"due_date,omitzero"`
	Priority *int64      `json:"priority,omitempty"`
}

// UpdateTodo changes the patch's fields; an empty patch changes nothing.
func (s *Store) UpdateTodo(id string, p TodoPatch) error {
	var sets []string
	var args []any
	if p.Title != nil {
		sets, args = append(sets, "title = ?"), append(args, *p.Title)
	}
	if p.Note != nil {
		sets, args = append(sets, "note = ?"), append(args, *p.Note)
	}
	if p.DueDate.Set {
		sets, args = append(sets, "due_date = ?"), append(args, p.DueDate.Value)
	}
	if p.Priority != nil {
		sets, args = append(sets, "priority = ?"), append(args, *p.Priority)
	}
	if len(sets) == 0 {
		return nil
	}
	return s.write(func(c *Change) error {
		_, err := s.exec(`UPDATE todos SET `+strings.Join(sets, ", ")+`, updated_at = ? WHERE id = ?`, append(args, s.nowMs(), id)...)
		c.add("todos", id)
		return err
	})
}

// SetTodoDone checks or unchecks a todo.
func (s *Store) SetTodoDone(id string, done bool) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		var completed *int64
		if done {
			completed = &t
		}
		_, err := s.exec(`UPDATE todos SET done = ?, completed_at = ?, updated_at = ? WHERE id = ?`, done, completed, t, id)
		c.add("todos", id)
		return err
	})
}

// DeleteTodo moves a todo to the tombstones (RestoreTodo undoes it).
func (s *Store) DeleteTodo(id string) error {
	return s.write(func(c *Change) error {
		t := s.nowMs()
		_, err := s.exec(`UPDATE todos SET deleted_at = ?, updated_at = ? WHERE id = ?`, t, t, id)
		c.add("todos", id)
		return err
	})
}

// RestoreTodo undoes DeleteTodo.
func (s *Store) RestoreTodo(id string) error {
	return s.write(func(c *Change) error {
		_, err := s.exec(`UPDATE todos SET deleted_at = NULL, updated_at = ? WHERE id = ?`, s.nowMs(), id)
		c.add("todos", id)
		return err
	})
}

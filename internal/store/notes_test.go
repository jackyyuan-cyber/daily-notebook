package store

import (
	"testing"
	"time"
)

func noteIDs(ns []NoteSummary) []string {
	out := []string{}
	for _, n := range ns {
		out = append(out, n.ID)
	}
	return out
}

const imageDoc = `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]},{"type":"image","attrs":{"attachment":"att1"}}]}`

func TestNotesLifecycle(t *testing.T) {
	s, _ := openTest(t)
	f := must[string](t)(s.CreateFolder("Work", nil))
	a := must[string](t)(s.CreateNote(NewNote{FolderID: &f, Title: "A"}))
	b := must[string](t)(s.CreateNote(NewNote{}))
	c := must[string](t)(s.CreateNote(NewNote{Title: "C"}))

	title := "B title"
	ok(t, s.SaveNoteContent(b, NoteContentPatch{Title: &title, Content: imageDoc, Plain: "\n  hello world \n",
		Tags: []string{"go", "rust"}, OpenTasks: []string{"buy <milk>", "call"}}))
	ok(t, s.SaveNoteContent(c, NoteContentPatch{Content: "{}", Plain: "see", Tags: []string{"go"}}))
	ok(t, s.SetNotePinned(a, true))

	// Pinned first, then newest.
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{}))), []string{a, c, b})
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{FolderID: f}))), []string{a})
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{Tag: "go"}))), []string{c, b})
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{Tag: "rus"}))), []string{})

	n := must[*Note](t)(s.GetNote(b))
	eq(t, n.Title, "B title")
	eq(t, n.Snippet, "hello world")
	eq(t, n.Chars, int64(11))
	eq(t, *n.Thumb, "att:att1")
	eq(t, n.ImageCount, int64(1))
	eq(t, n.Tags, "go rust")
	eq(t, n.OpenTasks, `["buy <milk>","call"]`)
	if n.DeletedAt != nil || n.FolderID != nil {
		t.Fatal("unexpected deleted / folder")
	}
	if must[*Note](t)(s.GetNote("nope")) != nil {
		t.Fatal("missing note should be nil")
	}

	eq(t, must[[]TagCount](t)(s.ListTags()), []TagCount{{"go", 2}, {"rust", 1}})
	eq(t, must[[]OpenTask](t)(s.ListOpenTasks()), []OpenTask{
		{NoteID: b, NoteTitle: "B title", Text: "buy <milk>"},
		{NoteID: b, NoteTitle: "B title", Text: "call"},
	})
	eq(t, must[Counts](t)(s.Counts()), Counts{Notes: 3})

	// Move, trash, restore.
	ok(t, s.MoveNote(c, &f))
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{FolderID: f}))), []string{a, c})
	ok(t, s.TrashNote(a))
	ok(t, s.TrashNote(c))
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{Trash: true}))), []string{c, a})
	eq(t, must[Counts](t)(s.Counts()), Counts{Notes: 1, Trash: 2})
	titles := must[map[string]NoteTitle](t)(s.NoteTitles([]string{a, b, "gone"}))
	eq(t, titles, map[string]NoteTitle{a: {"A", true}, b: {"B title", false}})

	ok(t, s.DeleteFolder(f)) // the folder goes; restoring c brings it back without one
	ok(t, s.RestoreNote(c))
	cn := must[*Note](t)(s.GetNote(c))
	if cn.DeletedAt != nil || cn.FolderID != nil {
		t.Fatalf("restored note %+v", cn)
	}

	// Purge only trashed notes; they are queued for remote deletion.
	ok(t, s.PurgeNote(b)) // live: nothing
	if must[*Note](t)(s.GetNote(b)) == nil {
		t.Fatal("live note purged")
	}
	ok(t, s.PurgeNote(a))
	eq(t, must[[]TableID](t)(s.PurgedRows()), []TableID{{"notes", a}})
	ok(t, s.TrashNote(b))
	ok(t, s.EmptyTrash())
	eq(t, len(must[[]TableID](t)(s.PurgedRows())), 2)
	eq(t, must[Counts](t)(s.Counts()), Counts{Notes: 1})
}

func TestDiscardIfEmpty(t *testing.T) {
	s, _ := openTest(t)
	empty := must[string](t)(s.CreateNote(NewNote{}))
	ok(t, s.SetSyncState(SyncState{Tbl: "notes", ID: empty, Etag: "e", Base: 1}))
	titled := must[string](t)(s.CreateNote(NewNote{Title: "x"}))
	img := must[string](t)(s.CreateNote(NewNote{}))
	ok(t, s.SaveNoteContent(img, NoteContentPatch{Content: imageDoc, Plain: " \n"}))
	blank := must[string](t)(s.CreateNote(NewNote{}))
	ok(t, s.SaveNoteContent(blank, NoteContentPatch{Content: "{}", Plain: "\n\t "}))

	eq(t, must[bool](t)(s.DiscardIfEmpty(empty)), true)
	eq(t, must[bool](t)(s.DiscardIfEmpty(titled)), false)
	eq(t, must[bool](t)(s.DiscardIfEmpty(img)), false)
	eq(t, must[bool](t)(s.DiscardIfEmpty(blank)), true)
	// Only the synced one needs deleting remotely.
	eq(t, must[[]TableID](t)(s.PurgedRows()), []TableID{{"notes", empty}})
}

func TestFolders(t *testing.T) {
	s, _ := openTest(t)
	a := must[string](t)(s.CreateFolder("A", nil))
	b := must[string](t)(s.CreateFolder("B", &a))
	c := must[string](t)(s.CreateFolder("C", &b))
	d := must[string](t)(s.CreateFolder("D", nil))
	n1 := must[string](t)(s.CreateNote(NewNote{FolderID: &c}))
	n2 := must[string](t)(s.CreateNote(NewNote{FolderID: &d}))
	_ = must[string](t)(s.CreateNote(NewNote{FolderID: &c}))

	tree := must[*FolderTree](t)(s.ListFolders())
	eq(t, idDepths(tree.Flat), []string{a + ":0", b + ":1", c + ":2", d + ":0"})
	eq(t, tree.ByID[c].Count, int64(2))
	eq(t, tree.ByID[c].PathLabel(), "A / B / C")

	ok(t, s.RenameFolder(d, "Dee"))
	eq(t, must[bool](t)(s.MoveFolder(a, &c)), false) // into its own subtree
	eq(t, must[bool](t)(s.MoveFolder(b, &a)), false) // already there
	eq(t, must[bool](t)(s.MoveFolder(d, &b)), true)
	tree = must[*FolderTree](t)(s.ListFolders())
	// Moved last among its new siblings.
	eq(t, ids(tree.ByID[b].Children), []string{c, d})
	eq(t, tree.ByID[d].PathLabel(), "A / B / Dee")

	// Deleting a folder deletes its subtree and trashes their notes.
	ok(t, s.DeleteFolder(b))
	tree = must[*FolderTree](t)(s.ListFolders())
	eq(t, ids(tree.Flat), []string{a})
	if must[*Note](t)(s.GetNote(n1)).DeletedAt == nil || must[*Note](t)(s.GetNote(n2)).DeletedAt == nil {
		t.Fatal("notes of deleted folders should be trashed")
	}
	eq(t, must[Counts](t)(s.Counts()), Counts{Trash: 3})
	// An unknown folder still gets its tombstone written (no-op).
	ok(t, s.DeleteFolder("unknown"))
}

func TestJournal(t *testing.T) {
	s, clk := openTest(t)
	id := must[string](t)(s.EnsureJournal(""))
	eq(t, id, "j-2026-12-06")
	eq(t, must[string](t)(s.EnsureJournal("2026-12-06")), id)
	ok(t, s.SaveNoteContent(id, NoteContentPatch{Content: "{}", Plain: "today", Tags: []string{"diary"}}))
	j2 := must[string](t)(s.EnsureJournal("2026-12-01"))
	j3 := must[string](t)(s.EnsureJournal("2026-11-30"))
	ok(t, s.SaveNoteContent(j3, NoteContentPatch{Content: imageDoc, Plain: ""}))

	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListJournal())), []string{id, j2, j3})
	from := "2026-12-01"
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListJournalBetween(&from, nil, 10))), []string{id, j2})
	eq(t, noteIDs(must[[]NoteSummary](t)(s.ListJournalBetween(nil, nil, 1))), []string{id})
	// Only entries with text or images count.
	eq(t, must[map[string]bool](t)(s.JournalDatesInMonth("2026-12")), map[string]bool{"2026-12-06": true})
	eq(t, must[map[string]bool](t)(s.JournalDatesInMonth("2026-11")), map[string]bool{"2026-11-30": true})
	// Journal entries are not notes.
	eq(t, len(must[[]NoteSummary](t)(s.ListNotes(NoteFilter{}))), 0)

	j := must[*Note](t)(s.FindJournal("2026-12-06"))
	eq(t, j.Snippet, "today")
	eq(t, j.Chars, int64(5))
	eq(t, *j.JournalDate, "2026-12-06")
	eq(t, j.Kind, KindJournal)

	// A trashed day starts over empty with the same id.
	ok(t, s.TrashNote(id))
	if must[*Note](t)(s.FindJournal("2026-12-06")) != nil {
		t.Fatal("trashed entry found")
	}
	clk.add(time.Second)
	eq(t, must[string](t)(s.EnsureJournal("2026-12-06")), id)
	j = must[*Note](t)(s.GetNote(id))
	if j.DeletedAt != nil || j.Plain != "" || j.Tags != "" || j.OpenTasks != "[]" {
		t.Fatalf("restarted entry %+v", j)
	}
}

func todoIDs(ts []Todo) []string {
	out := []string{}
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

func TestTodos(t *testing.T) {
	s, _ := openTest(t)
	overdue := must[string](t)(s.CreateTodo("overdue", sp("2026-12-01")))
	today := must[string](t)(s.CreateTodo("today", sp("2026-12-06")))
	later := must[string](t)(s.CreateTodo("later", sp("2026-12-20")))
	soon := must[string](t)(s.CreateTodo("soon", sp("2026-12-10")))
	none := must[string](t)(s.CreateTodo("none", nil))
	hi := must[string](t)(s.CreateTodo("today hi", sp("2026-12-06")))
	p := int64(2)
	ok(t, s.UpdateTodo(hi, TodoPatch{Priority: &p, Note: sp("n")}))

	eq(t, todoIDs(must[[]Todo](t)(s.ListTodos(TodosToday))), []string{overdue, hi, today})
	eq(t, todoIDs(must[[]Todo](t)(s.ListTodos(TodosUpcoming))), []string{soon, later})
	eq(t, todoIDs(must[[]Todo](t)(s.ListTodos(TodosAll))), []string{overdue, hi, today, soon, later, none})
	eq(t, must[TodoCounts](t)(s.TodoCounts()), TodoCounts{Today: 3, Upcoming: 2, All: 6})

	ok(t, s.SetTodoDone(today, true))
	ok(t, s.SetTodoDone(overdue, true))
	eq(t, todoIDs(must[[]Todo](t)(s.ListTodos(TodosDone))), []string{overdue, today})
	td := must[*Todo](t)(s.GetTodo(today))
	if td.Done != 1 || td.CompletedAt == nil {
		t.Fatalf("done todo %+v", td)
	}
	ok(t, s.SetTodoDone(today, false))
	if td = must[*Todo](t)(s.GetTodo(today)); td.Done != 0 || td.CompletedAt != nil {
		t.Fatalf("undone todo %+v", td)
	}

	// A patch can clear the due date; an empty patch changes nothing.
	ok(t, s.UpdateTodo(later, TodoPatch{DueDate: Null[string](), Title: sp("Later")}))
	td = must[*Todo](t)(s.GetTodo(later))
	if td.DueDate != nil || td.Title != "Later" {
		t.Fatalf("patched todo %+v", td)
	}
	before := td.UpdatedAt
	ok(t, s.UpdateTodo(later, TodoPatch{}))
	eq(t, must[*Todo](t)(s.GetTodo(later)).UpdatedAt, before)

	ok(t, s.DeleteTodo(none))
	eq(t, must[TodoCounts](t)(s.TodoCounts()), TodoCounts{Today: 2, Upcoming: 1, All: 4, Done: 1})
	eq(t, must[Counts](t)(s.Counts()).Todos, int64(4))
	if must[*Todo](t)(s.GetTodo(none)).DeletedAt == nil {
		t.Fatal("deleted todo has no tombstone")
	}
	ok(t, s.RestoreTodo(none))
	eq(t, must[TodoCounts](t)(s.TodoCounts()).All, int64(5))
	if _, err := s.ListTodos("bogus"); err == nil {
		t.Fatal("unknown filter should fail")
	}
}

func TestTodoPatchJSON(t *testing.T) {
	var p TodoPatch
	ok(t, jsonUnmarshal(`{"due_date":null,"title":"x"}`, &p))
	if !p.DueDate.Set || p.DueDate.Value != nil || *p.Title != "x" {
		t.Fatalf("%+v", p)
	}
	p = TodoPatch{}
	ok(t, jsonUnmarshal(`{"priority":1}`, &p))
	if p.DueDate.Set || *p.Priority != 1 {
		t.Fatalf("%+v", p)
	}
	ok(t, jsonUnmarshal(`{"due_date":"2026-12-01"}`, &p))
	eq(t, *p.DueDate.Value, "2026-12-01")
	eq(t, jsonString(TodoPatch{Title: sp("a")}), `{"title":"a"}`)
}

package store

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSearch(t *testing.T) {
	s, _ := openTest(t)
	long := strings.Repeat("前文", 20) + "关键词 after the match and more text to cut off at eighty units of length"
	n := must[string](t)(s.CreateNote(NewNote{Title: "Plan"}))
	ok(t, s.SaveNoteContent(n, NoteContentPatch{Content: "{}", Plain: long}))
	j := must[string](t)(s.EnsureJournal("2026-12-01"))
	ok(t, s.SaveNoteContent(j, NoteContentPatch{Content: "{}", Plain: "Hello 100% world"}))
	td := must[string](t)(s.CreateTodo("Buy 关键词", sp("2026-12-07")))
	tx := must[string](t)(s.SaveTransaction(TxInput{Expense, 1234, "food", "", "2026-12-02"}, ""))
	_ = must[string](t)(s.SaveTransaction(TxInput{Expense, 99, "transport", "bus", "2026-12-02"}, ""))

	hits := must[[]SearchHit](t)(s.Search("关键词", []string{"food"}, func(k string) string { return map[string]string{"food": "餐饮"}[k] }))
	eq(t, len(hits), 3)
	eq(t, hits[0].Type, "note")
	eq(t, hits[0].ID, n)
	eq(t, hits[0].Snippet, "…"+string([]rune(long)[16:96]))
	eq(t, hits[1], SearchHit{Type: "todo", ID: td, Title: "Buy 关键词", Snippet: "", Date: sp("2026-12-07")})
	eq(t, hits[2], SearchHit{Type: "transaction", ID: tx, Title: "餐饮", Snippet: "餐饮 · ¥12.34", Date: sp("2026-12-02"), Category: "food"})

	// % is literal; matching is case-insensitive; journal hits carry their date.
	hits = must[[]SearchHit](t)(s.Search("0% WORLD", nil, nil))
	eq(t, hits, []SearchHit{{Type: "journal", ID: j, Title: "", Snippet: "Hello 100% world", Date: sp("2026-12-01")}})
	eq(t, len(must[[]SearchHit](t)(s.Search("1_0", nil, nil))), 0)
	hits = must[[]SearchHit](t)(s.Search("bus", nil, nil))
	eq(t, hits[0].Title, "bus")
	eq(t, hits[0].Snippet, "transport · ¥0.99")
}

func TestNoteShares(t *testing.T) {
	s, _ := openTest(t)
	n := must[string](t)(s.CreateNote(NewNote{Title: "Shared"}))
	if err := s.SaveShare(n, SharePatch{Public: ptr(int64(1))}); err != ErrNoSlug {
		t.Fatalf("want ErrNoSlug, got %v", err)
	}
	ok(t, s.SaveShare(n, SharePatch{Slug: sp("abc"), Public: ptr(int64(1)), PublishedAt: Some(int64(42))}))
	sh := must[*Share](t)(s.GetShare(n))
	eq(t, sh.Slug, "abc")
	eq(t, *sh.PublishedAt, int64(42))
	ok(t, s.SaveShare(n, SharePatch{Auto: ptr(int64(1))}))
	sh = must[*Share](t)(s.GetShare(n))
	if sh.Public != 1 || sh.Auto != 1 || *sh.PublishedAt != 42 || sh.Slug != "abc" {
		t.Fatalf("patch lost fields: %+v", sh)
	}
	ok(t, s.SaveShare(n, SharePatch{PublishedAt: Null[int64](), Public: ptr(int64(0))}))
	if sh = must[*Share](t)(s.GetShare(n)); sh.PublishedAt != nil {
		t.Fatal("published_at should be cleared")
	}

	gone := "gone-note"
	ok(t, s.SaveShare(gone, SharePatch{Slug: sp("x"), Public: ptr(int64(1))}))
	trashed := must[string](t)(s.CreateNote(NewNote{Title: "T"}))
	ok(t, s.SaveShare(trashed, SharePatch{Slug: sp("y")}))
	ok(t, s.TrashNote(trashed))
	list := must[[]ShareListItem](t)(s.ListShares())
	eq(t, len(list), 3)
	eq(t, list[0].ID, gone)
	eq(t, list[0].NoteState, NoteMissing)
	eq(t, list[0].Kind, KindNote)
	byID := map[string]ShareListItem{}
	for _, x := range list {
		byID[x.ID] = x
	}
	eq(t, byID[trashed].NoteState, NoteDeleted)
	eq(t, byID[n].NoteState, NoteLive)
	eq(t, byID[n].Title, "Shared")
	if byID[n].NoteUpdatedAt == nil {
		t.Fatal("note_updated_at missing")
	}
}

func ptr[T any](v T) *T { return &v }

func TestAttachmentsAndMedia(t *testing.T) {
	s, clk := openTest(t)
	used := must[string](t)(s.SaveAttachment(AttachmentInput{Mime: "image/png", Data: []byte{1, 2, 3}, Width: 10, Height: 20}))
	card := must[string](t)(s.SaveAttachment(AttachmentInput{Mime: "image/jpeg", Data: []byte{4}}))
	unused := must[string](t)(s.SaveAttachment(AttachmentInput{Mime: "image/png", Data: []byte{5}}))
	a := must[*Attachment](t)(s.GetAttachment(used))
	eq(t, a.Data, []byte{1, 2, 3})
	eq(t, a.Width, int64(10))
	eq(t, count(t, s, `SELECT size AS n FROM attachments WHERE id = ?`, used), int64(3))

	n := must[string](t)(s.CreateNote(NewNote{}))
	ok(t, s.SaveNoteContent(n, NoteContentPatch{Content: `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"` + used +
		`"}},{"type":"linkCard","attrs":{"imageAttachment":"` + card + `"}},{"type":"video","attrs":{"media":"v1"}}]}`}))
	ok(t, s.TrashNote(n)) // the trash still counts

	ok(t, s.SaveMedia(MediaRow{ID: "v1", Name: "a.mp4", Mime: "video/mp4", File: "v1.mp4", Size: 100}))
	ok(t, s.SaveMedia(MediaRow{ID: "v2", Name: "b.mp4", Mime: "video/mp4", File: "v2.mp4", Size: 100}))

	// Nothing is a day old yet.
	eq(t, must[int](t)(s.GCAttachments()), 0)
	eq(t, must[[]string](t)(s.RetireUnusedMedia()), []string{})

	clk.add(25 * time.Hour)
	eq(t, must[int](t)(s.GCAttachments()), 1)
	if must[*Attachment](t)(s.GetAttachment(unused)) != nil {
		t.Fatal("unused image still live")
	}
	eq(t, count(t, s, `SELECT length(data) AS n FROM attachments WHERE id = ?`, unused), int64(0))
	if must[*Attachment](t)(s.GetAttachment(card)) == nil {
		t.Fatal("link card picture retired")
	}
	eq(t, must[[]string](t)(s.RetireUnusedMedia()), []string{"v2.mp4"})
	eq(t, must[SyncCounts](t)(s.SyncCounts()), SyncCounts{Records: 3 + 2 + 1, Files: 1})
}

func TestSyncPrimitives(t *testing.T) {
	s, clk := openTest(t)
	n := must[string](t)(s.CreateNote(NewNote{Title: "local"}))
	dirty := must[[]Row](t)(s.DirtyRows("notes"))
	eq(t, len(dirty), 1)
	eq(t, dirty[0]["id"], any(n))
	eq(t, dirty[0]["synced"], any(int64(0)))
	row := must[Row](t)(s.GetRow("notes", n))
	ok(t, s.SetSyncState(SyncState{Tbl: "notes", ID: n, Etag: "e1", Base: row["updated_at"].(int64)}))
	eq(t, len(must[[]Row](t)(s.DirtyRows("notes"))), 0)
	clk.add(time.Second)
	ok(t, s.SetNoteTitle(n, "edited"))
	dirty = must[[]Row](t)(s.DirtyRows("notes"))
	eq(t, dirty[0]["synced"], any(int64(1)))
	eq(t, must[[]SyncState](t)(s.SyncStates()), []SyncState{{"notes", n, "e1", row["updated_at"].(int64), ""}})

	// A row as it arrives from JSON.
	var wire Row
	ok(t, json.Unmarshal([]byte(`{"id":"r1","name":"Remote","parent_id":null,"sort":1.5,"created_at":1700000000000,"updated_at":1700000000001,"deleted_at":null,"future_field":"x"}`), &wire))
	ok(t, s.UpsertRow("folders", wire))
	got := must[Row](t)(s.GetRow("folders", "r1"))
	eq(t, got["updated_at"], any(int64(1700000000001)))
	eq(t, got["sort"], any(1.5))
	eq(t, PickRow("folders", wire)["future_field"], nil)
	if _, ok := PickRow("folders", wire)["future_field"]; ok {
		t.Fatal("unknown field picked")
	}
	if err := s.UpsertRow("meta", Row{}); err == nil {
		t.Fatal("unsynced table accepted")
	}
	ok(t, s.UpdateRowColumns("folders", "r1", Row{"name": "Renamed"}))
	got = must[Row](t)(s.GetRow("folders", "r1"))
	eq(t, got["name"], any("Renamed"))
	eq(t, got["updated_at"], any(int64(1700000000001)))
	eq(t, len(must[[]Row](t)(s.RowsChangedSince("folders", 1700000000000))), 1)

	ok(t, s.SetSyncExtra("folders", "r1", Row{"zeta": 1, "alpha": "a"}))
	eq(t, must[string](t)(s.GetSyncExtra("folders", "r1")), `{"alpha":"a","zeta":1}`)
	eq(t, len(must[[]SyncExtra](t)(s.SyncExtras())), 1)
	ok(t, s.SetSyncExtra("folders", "r1", nil))
	eq(t, must[string](t)(s.GetSyncExtra("folders", "r1")), "")

	ok(t, s.SetSyncState(SyncState{Tbl: "folders", ID: "r1", Etag: "e", Base: 1}))
	ok(t, s.DeleteRow("folders", "r1"))
	if must[Row](t)(s.GetRow("folders", "r1")) != nil {
		t.Fatal("row not deleted")
	}
	eq(t, len(must[[]SyncState](t)(s.SyncStates())), 1)

	ok(t, s.SetMeta("sync_remote", "x#1"))
	v, found, err := s.GetMeta("sync_remote")
	ok(t, err)
	eq(t, v, "x#1")
	eq(t, found, true)
	_, found, _ = s.GetMeta("nope")
	eq(t, found, false)

	ok(t, s.TrashNote(n))
	ok(t, s.PurgeNote(n))
	eq(t, must[[]TableID](t)(s.PurgedRows()), []TableID{{"notes", n}})
	ok(t, s.ForgetPurged("notes", n))
	eq(t, len(must[[]TableID](t)(s.PurgedRows())), 0)
	eq(t, len(must[[]SyncState](t)(s.SyncStates())), 0)
	ok(t, s.ClearSyncState())
}

// TestRealDatabaseCopy opens a copy of the real notebook (never the file
// itself) and reads every list. DN_REALDB_TEST=1 runs it.
func TestRealDatabaseCopy(t *testing.T) {
	if os.Getenv("DN_REALDB_TEST") != "1" {
		t.Skip("set DN_REALDB_TEST=1 to read a copy of the real notebook")
	}
	home, err := os.UserHomeDir()
	ok(t, err)
	src := filepath.Join(home, "Library", "Application Support", "Daily Notebook")
	if _, err := os.Stat(filepath.Join(src, DBFileName)); err != nil {
		t.Skip("no real notebook here")
	}
	dir := t.TempDir()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		in, err := os.Open(filepath.Join(src, DBFileName+suffix))
		if os.IsNotExist(err) {
			continue
		}
		ok(t, err)
		out, err := os.Create(filepath.Join(dir, DBFileName+suffix))
		ok(t, err)
		_, err = io.Copy(out, in)
		in.Close()
		out.Close()
		ok(t, err)
	}
	s, err := OpenIn(dir)
	ok(t, err)
	defer s.Close()
	t.Logf("schema version %d", must[int](t)(s.schemaVersion()))

	tree := must[*FolderTree](t)(s.ListFolders())
	notes := must[[]NoteSummary](t)(s.ListNotes(NoteFilter{}))
	trash := must[[]NoteSummary](t)(s.ListNotes(NoteFilter{Trash: true}))
	journal := must[[]NoteSummary](t)(s.ListJournal())
	for _, n := range notes[:min(len(notes), 20)] {
		_ = must[*Note](t)(s.GetNote(n.ID))
	}
	tags := must[[]TagCount](t)(s.ListTags())
	tasks := must[[]OpenTask](t)(s.ListOpenTasks())
	_ = must[Counts](t)(s.Counts())
	var todos int
	for _, f := range []TodoFilter{TodosToday, TodosUpcoming, TodosAll, TodosDone} {
		todos += len(must[[]Todo](t)(s.ListTodos(f)))
	}
	_ = must[TodoCounts](t)(s.TodoCounts())
	month := MonthOf(Today())
	txs := must[[]Transaction](t)(s.ListTransactions(month, ScopeAll))
	q := must[[]TxQueryRow](t)(s.QueryTransactions(TxQuery{Limit: 1000}))
	_ = must[[]CategoryMonth](t)(s.CategoryMonthly(AddMonths(month, -12), month, ScopeAll))
	_ = must[[]MonthTotal](t)(s.MonthlyTotals(AddMonths(month, -12), month, ScopeDaily))
	_ = must[[]TripTotal](t)(s.TripsInMonth(month))
	trips := must[[]TripSummary](t)(s.ListTrips())
	for _, tr := range trips {
		_ = must[*Trip](t)(s.GetTrip(tr.ID))
		for _, e := range must[[]TripExpense](t)(s.ListTripExpenses(tr.ID)) {
			_ = ParseSplit(&e.Split, nil)
		}
		_ = must[[]TripPlan](t)(s.ListPlans(tr.ID))
		_ = must[[]TripSettlement](t)(s.ListSettlements(tr.ID))
		_ = ParseMembers(&tr.Members)
	}
	subs := must[[]SubscriptionSummary](t)(s.ListSubscriptions())
	for _, sub := range subs {
		_ = must[[]SubscriptionCharge](t)(s.SubscriptionCharges(sub.ID))
	}
	shares := must[[]ShareListItem](t)(s.ListShares())
	_ = must[[]SearchHit](t)(s.Search("的", nil, nil))
	sc := must[SyncCounts](t)(s.SyncCounts())
	for _, tbl := range SyncTables {
		_ = must[[]Row](t)(s.DirtyRows(tbl.Name))
	}
	_ = must[[]SyncState](t)(s.SyncStates())
	_ = must[[]SyncExtra](t)(s.SyncExtras())
	t.Logf("folders %d, notes %d, trash %d, journal %d, tags %d, tasks %d, todos %d, month txs %d, queried %d, trips %d, subs %d, shares %d, records %d, files %d",
		len(tree.Flat), len(notes), len(trash), len(journal), len(tags), len(tasks), todos, len(txs), len(q), len(trips), len(subs), len(shares), sc.Records, sc.Files)
}

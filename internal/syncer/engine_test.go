package syncer

// Two devices, one remote: the port of src/sync/engine.test.ts, case by case.

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
)

type pair struct {
	t      *testing.T
	remote *memRemote
	a, b   *device
}

func setup(t *testing.T) *pair {
	return &pair{t: t, remote: newMemRemote(), a: newDevice(t), b: newDevice(t)}
}

func (p *pair) syncID(d *device, remoteID string) Result {
	p.t.Helper()
	r, err := Run(context.Background(), d.st, p.remote, Options{RemoteID: remoteID})
	if err != nil {
		p.t.Fatalf("sync: %v", err)
	}
	return r
}

func (p *pair) sync(d *device) Result { p.t.Helper(); return p.syncID(d, "r1") }

func addNote(d *device, id, title, plain string, t int64, kind string, journalDate any) {
	if kind == "" {
		kind = "note"
	}
	d.exec(`INSERT INTO notes(id, kind, title, content, plain, journal_date, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		id, kind, title, plain, plain, journalDate, t, t)
}

func editNote(d *device, id, plain string, t int64) {
	d.exec(`UPDATE notes SET plain = ?, content = ?, updated_at = ? WHERE id = ?`, plain, plain, t, id)
}

func notes(d *device) []map[string]any {
	return d.query(`SELECT id, title, plain, deleted_at FROM notes ORDER BY title, id`)
}

// eq compares as JSON, so int64 and float64 alike compare by value.
func eq(t *testing.T, got, want any) {
	t.Helper()
	g, _ := json.Marshal(got)
	w, _ := json.Marshal(want)
	if string(g) != string(w) {
		t.Fatalf("got  %s\nwant %s", g, w)
	}
}

type counts struct{ pulled, pushed, deleted, conflicts int }

func counted(r Result) counts { return counts{r.Pulled, r.Pushed, r.Deleted, r.Conflicts} }

type m = map[string]any

func TestCopiesEveryTableToANewDevice(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Hello", "world", 1000, "", nil)
	p.a.exec(`INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 1)`)
	p.a.exec(`INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at) VALUES ('x1', 'expense', 1250, 'food', '2026-11-29', 1, 1)`)
	p.a.exec(`INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)`)
	r1 := p.sync(p.a)
	if r1.Pushed != 4 {
		t.Fatalf("pushed %d", r1.Pushed)
	}
	if _, ok := p.remote.objects["notes/n1.json"]; !ok {
		t.Fatal("notes/n1.json missing")
	}
	r2 := p.sync(p.b)
	if r2.Pulled != 4 || r2.Pushed != 0 {
		t.Fatalf("%+v", r2)
	}
	eq(t, notes(p.b), []m{{"id": "n1", "title": "Hello", "plain": "world", "deleted_at": nil}})
	eq(t, p.b.query(`SELECT amount FROM transactions`)[0], m{"amount": 1250})
}

func TestSubscriptionChargeOnTwoDevicesStaysOneRecord(t *testing.T) {
	p := setup(t)
	p.a.exec(`INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, created_at, updated_at)
       VALUES ('sub1', 'iCloud+', 2100, 'cloud', 'month', 1, '2026-11-01', '2026-11-01', 1, 1)`)
	charge := func(d *device, date string, ts int64) {
		d.exec(`INSERT OR IGNORE INTO transactions(id, type, amount, category, note, date, sub_id, created_at, updated_at)
         VALUES (?, 'expense', 2100, 'cloud', 'iCloud+', ?, 'sub1', ?, ?)`, "sub1-"+strings.ReplaceAll(date, "-", ""), date, ts, ts)
	}
	charge(p.a, "2026-11-01", 10)
	p.sync(p.a)
	p.sync(p.b)
	eq(t, p.b.query(`SELECT name, unit, every, start_date FROM subscriptions`),
		[]m{{"name": "iCloud+", "unit": "month", "every": 1, "start_date": "2026-11-01"}})
	// Both devices open on Dec 1 and record that day's charge, offline.
	charge(p.a, "2026-12-01", 20)
	charge(p.b, "2026-12-01", 30)
	p.sync(p.a)
	p.sync(p.b)
	p.sync(p.a)
	for _, d := range []*device{p.a, p.b} {
		eq(t, d.query(`SELECT id, sub_id FROM transactions WHERE deleted_at IS NULL ORDER BY date`),
			[]m{{"id": "sub1-20261101", "sub_id": "sub1"}, {"id": "sub1-20261201", "sub_id": "sub1"}})
	}
}

func TestTripsPlansSettlementsAndSplitBillsReachTheOtherDevice(t *testing.T) {
	p := setup(t)
	p.a.exec(`INSERT INTO trips(id, name, budget, cur, rate, members, created_at, updated_at)
       VALUES ('tr1', '东京', 2000000, 'JPY', 0.048, '[{"id":"m1","name":"小王"}]', 1, 1)`)
	p.a.exec(`INSERT INTO trip_plans(id, trip_id, title, cur, amount, created_at, updated_at) VALUES ('p1', 'tr1', '酒店', 'JPY', 6000000, 1, 1)`)
	p.a.exec(`INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at)
       VALUES ('s1', 'tr1', 'me', 'm1', 500, '2026-12-27', 1, 1)`)
	p.a.exec(`INSERT INTO transactions(id, type, amount, category, date, trip_id, plan_id, cur, orig_amount, payer, split, created_at, updated_at)
       VALUES ('x2', 'expense', 144000, 'housing', '2026-12-20', 'tr1', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', 1, 1)`)
	if r := p.sync(p.a); r.Pushed != 4 {
		t.Fatalf("pushed %d", r.Pushed)
	}
	if r := p.sync(p.b); r.Pulled != 4 {
		t.Fatalf("pulled %d", r.Pulled)
	}
	eq(t, p.b.query(`SELECT name, rate, members FROM trips`), []m{{"name": "东京", "rate": 0.048, "members": `[{"id":"m1","name":"小王"}]`}})
	eq(t, p.b.query(`SELECT amount, trip_id, plan_id, cur, orig_amount, payer FROM transactions`),
		[]m{{"amount": 144000, "trip_id": "tr1", "plan_id": "p1", "cur": "JPY", "orig_amount": 6000000, "payer": "m1"}})
	eq(t, p.b.query(`SELECT COUNT(*) AS n FROM trip_plans`), []m{{"n": 1}})
	eq(t, p.b.query(`SELECT COUNT(*) AS n FROM trip_settlements`), []m{{"n": 1}})
}

func TestFolderNestingReachesTheOtherDevice(t *testing.T) {
	p := setup(t)
	p.a.exec(`INSERT INTO folders(id, name, created_at, updated_at) VALUES ('f1', 'Work', 1, 1)`)
	p.a.exec(`INSERT INTO folders(id, name, parent_id, created_at, updated_at) VALUES ('f2', 'Plans', 'f1', 1, 1)`)
	p.sync(p.a)
	p.sync(p.b)
	eq(t, p.b.query(`SELECT id, parent_id FROM folders ORDER BY id`), []m{{"id": "f1", "parent_id": nil}, {"id": "f2", "parent_id": "f1"}})
}

func TestIsIdempotent(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Hello", "world", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	if c := counted(p.sync(p.a)); c != (counts{}) {
		t.Fatalf("%+v", c)
	}
	if c := counted(p.sync(p.b)); c != (counts{}) {
		t.Fatalf("%+v", c)
	}
}

func TestAnEditOnOneDeviceReachesTheOther(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Hello", "v1", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.b, "n1", "v2", 2000)
	p.sync(p.b)
	r := p.sync(p.a)
	if r.Pulled != 1 || r.Conflicts != 0 || !slices.Contains(r.Changed, "n1") || !slices.Contains(r.ChangedNotes, "n1") {
		t.Fatalf("%+v", r)
	}
	if notes(p.a)[0]["plain"] != "v2" {
		t.Fatal(notes(p.a))
	}
}

func plains(d *device) []string {
	var out []string
	for _, n := range notes(d) {
		out = append(out, n["plain"].(string))
	}
	slices.Sort(out)
	return out
}

func byID(d *device, id string) map[string]any {
	for _, n := range notes(d) {
		if n["id"] == id {
			return n
		}
	}
	return nil
}

func TestAConflictKeepsTheNewerVersionAndACopyOfTheOlder(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "base", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.a, "n1", "from A", 2000)
	editNote(p.b, "n1", "from B", 3000)
	p.sync(p.a)
	if r := p.sync(p.b); r.Conflicts != 1 { // B is newer: B wins, A's text becomes a copy on B
		t.Fatalf("%+v", r)
	}
	p.sync(p.a)
	for _, d := range []*device{p.a, p.b} {
		eq(t, plains(d), []string{"from A", "from B"})
		if byID(d, "n1")["plain"] != "from B" {
			t.Fatal(notes(d))
		}
		for _, n := range notes(d) {
			if n["id"] != "n1" && n["title"] != "Plan（冲突副本）" {
				t.Fatal(n)
			}
		}
	}
}

func TestAnOlderRemoteLosesButIsKeptAsACopy(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "base", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.b, "n1", "from B (newer)", 3000)
	editNote(p.a, "n1", "from A (older)", 2000)
	p.sync(p.a)
	p.sync(p.b)
	p.sync(p.a)
	for _, d := range []*device{p.a, p.b} {
		if byID(d, "n1")["plain"] != "from B (newer)" || !slices.Contains(plains(d), "from A (older)") {
			t.Fatal(notes(d))
		}
	}
}

func TestTrashAndPurgePropagate(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Gone", "bye", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	p.a.exec(`UPDATE notes SET deleted_at = 2000, updated_at = 2000 WHERE id = 'n1'`)
	p.sync(p.a)
	p.sync(p.b)
	eq(t, notes(p.b)[0]["deleted_at"], 2000)

	// Permanently delete on B, as repo.purgeNote does.
	p.b.exec(`INSERT INTO sync_purged(tbl, id) VALUES ('notes', 'n1')`)
	p.b.exec(`DELETE FROM notes WHERE id = 'n1'`)
	p.sync(p.b)
	if _, ok := p.remote.objects["notes/n1.json"]; ok {
		t.Fatal("object still there")
	}
	if r := p.sync(p.a); r.Deleted != 1 {
		t.Fatalf("%+v", r)
	}
	eq(t, notes(p.a), []m{})
}

func TestTheSameDaysJournalWrittenOnTwoDevicesMerges(t *testing.T) {
	p := setup(t)
	addNote(p.a, "j-2026-11-29", "", "A's day", 1000, "journal", "2026-11-29")
	addNote(p.b, "j-2026-11-29", "", "B's day", 2000, "journal", "2026-11-29")
	p.sync(p.a)
	p.sync(p.b)
	p.sync(p.a)
	for _, d := range []*device{p.a, p.b} {
		rows := d.query(`SELECT id, kind, plain, title FROM notes ORDER BY kind`)
		if len(rows) != 2 {
			t.Fatal(rows)
		}
		for _, r := range rows {
			switch r["kind"] {
			case "journal":
				if r["plain"] != "B's day" {
					t.Fatal(r)
				}
			case "note":
				if r["plain"] != "A's day" || r["title"] != "2026-11-29 的日记（冲突副本）" {
					t.Fatal(r)
				}
			}
		}
	}
}

func TestImagesSyncByteForByteAndTheirDeletionToo(t *testing.T) {
	p := setup(t)
	bytes := make([]byte, 70000)
	for i := range bytes {
		bytes[i] = byte((i * 31) % 256)
	}
	p.a.exec(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, ?, 1, 1)`, bytes, len(bytes))
	addNote(p.a, "n1", "With image", "caption", 1000, "", nil)
	p.a.exec(`UPDATE notes SET content = ? WHERE id = 'n1'`, `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"img1"}}]}`)
	p.sync(p.a)
	o, ok := p.remote.objects["attachments/img1.json"]
	if !ok {
		t.Fatal("no object")
	}
	// The object is JSON with base64, not raw bytes.
	var obj map[string]any
	if err := json.Unmarshal([]byte(o.body), &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["data"].(string); !ok {
		t.Fatal("data is not a string")
	}

	p.sync(p.b)
	got := p.b.query(`SELECT data, width FROM attachments WHERE id = 'img1'`)[0]
	eq(t, got["width"], 640)
	if !reflect.DeepEqual(got["data"], bytes) {
		t.Fatal("bytes differ")
	}
	if c := counted(p.sync(p.b)); c.pulled != 0 || c.pushed != 0 { // blobs compare equal
		t.Fatalf("%+v", c)
	}

	// Retired on A (as gcAttachments does): bytes dropped, tombstone synced.
	p.a.exec(`UPDATE attachments SET deleted_at = 5, updated_at = 5, data = X'' WHERE id = 'img1'`)
	p.sync(p.a)
	p.sync(p.b)
	gone := p.b.query(`SELECT deleted_at, data FROM attachments WHERE id = 'img1'`)[0]
	eq(t, gone["deleted_at"], 5)
	if b, _ := gone["data"].([]byte); len(b) != 0 {
		t.Fatal("bytes kept")
	}
}

func TestAVideoFileUploadsBeforeItsRowOnceAndLeavesWithItsTombstone(t *testing.T) {
	p := setup(t)
	p.a.exec(`INSERT INTO media(id, name, mime, file, size, created_at, updated_at) VALUES ('v1', 'clip.mp4', 'video/mp4', 'v1.mp4', 1234, 1, 1)`)
	p.sync(p.a)
	if !p.remote.files["v1.mp4"] {
		t.Fatal("file not pushed")
	}
	if slices.Index(p.remote.log, "file:v1.mp4") >= slices.Index(p.remote.log, "put:media/v1.json") {
		t.Fatal(p.remote.log)
	}
	p.sync(p.b)
	eq(t, p.b.query(`SELECT file, size FROM media WHERE id = 'v1'`), []m{{"file": "v1.mp4", "size": 1234}})

	// Renaming the row re-uploads the row, not the file.
	p.remote.log = nil
	p.a.exec(`UPDATE media SET name = 'renamed.mp4', updated_at = 2 WHERE id = 'v1'`)
	p.sync(p.a)
	eq(t, p.remote.log, []string{"put:media/v1.json"})

	p.a.exec(`UPDATE media SET deleted_at = 3, updated_at = 3 WHERE id = 'v1'`)
	p.sync(p.a)
	if p.remote.files["v1.mp4"] {
		t.Fatal("file not deleted")
	}
}

func TestSwitchingToAnotherRemoteReuploadsInsteadOfDeleting(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Keep", "me", 1000, "", nil)
	p.syncID(p.a, "bucket-1")
	p.remote = newMemRemote() // a brand new, empty bucket
	r := p.syncID(p.a, "bucket-2")
	if r.Deleted != 0 || r.Pushed != 1 || len(notes(p.a)) != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestAWipedAndRecreatedRemoteDoesNotWipeTheDevice(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Keep", "me", 1000, "", nil)
	p.sync(p.a)
	p.remote = newMemRemote() // same settings, new sync.json id
	r := p.sync(p.a)
	if r.Deleted != 0 || r.Pushed != 1 {
		t.Fatalf("%+v", r)
	}
}

func TestAnEditOnADeviceWhoseClockIsBehindStillGoesUp(t *testing.T) {
	p := setup(t)
	// A's clock runs an hour ahead, so B's next edit is stamped earlier than
	// the row it edits.
	const ahead = 3_600_000 + 1000
	addNote(p.a, "n1", "Plan", "from A", ahead, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.b, "n1", "from B, later", 2000)
	eq(t, p.b.query(`SELECT updated_at FROM notes WHERE id = 'n1'`), []m{{"updated_at": ahead + 1}})
	if r := p.sync(p.b); r.Pushed != 1 {
		t.Fatalf("%+v", r)
	}
	p.sync(p.a)
	eq(t, plains(p.a), []string{"from B, later"})
}

func TestRowsTheSyncWritesKeepTheirTime(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "v1", 5000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.a, "n1", "v2", 6000)
	p.sync(p.a)
	p.sync(p.b)
	// Replaced by the sync, not edited: no bump, so nothing to upload.
	eq(t, p.b.query(`SELECT updated_at FROM notes WHERE id = 'n1'`), []m{{"updated_at": 6000}})
	if r := p.sync(p.b); r.Pushed != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestFieldsOfANewerVersionTravelBackUntouched(t *testing.T) {
	p := setup(t)
	// A newer version wrote a field, and a list, this one does not know.
	p.remote.set("todos/t1.json", `{"id":"t1","title":"Buy milk","note":"","done":0,"due_date":null,"priority":0,"completed_at":null,"sort":0,"created_at":1,"updated_at":1,"deleted_at":null,"remind_at":1700000000000,"tags":["a",{"b":1}]}`, "x1")
	p.sync(p.b)
	p.b.exec(`UPDATE todos SET title = 'Buy oat milk', updated_at = 2 WHERE id = 't1'`)
	if r := p.sync(p.b); r.Pushed != 1 {
		t.Fatalf("%+v", r)
	}
	text := p.remote.objects["todos/t1.json"].body
	if !strings.Contains(text, `"title":"Buy oat milk"`) || !strings.Contains(text, `"deleted_at":null,"remind_at":1700000000000,"tags":["a",{"b":1}],"sync_sum":"`) {
		t.Fatal(text)
	}
}

func TestACarriedFieldThisVersionKnowsGoesIntoItsColumn(t *testing.T) {
	p := setup(t)
	p.b.exec(`INSERT INTO todos(id, title, created_at, updated_at) VALUES ('t1', 'Buy milk', 1, 7)`)
	p.b.exec(`INSERT INTO sync_extra(tbl, id, fields) VALUES ('todos', 't1', '{"note":"oat","zz":1}')`)
	p.sync(p.b)
	eq(t, p.b.query(`SELECT note, updated_at FROM todos`), []m{{"note": "oat", "updated_at": 7}})
	eq(t, p.b.query(`SELECT fields FROM sync_extra`), []m{{"fields": `{"zz":1}`}})
}

package syncer

// Trails (trail.go): a device whose version was uploaded over, unseen,
// keeps its text; a device whose version was read and then edited does not
// make a copy.

import (
	"context"
	"fmt"
	"testing"
)

const noteKey = "notes/n1.json"

// staleList answers List with a listing taken earlier: the device listed
// before another device's upload landed, and carries on from there.
type staleList struct {
	Remote
	listed Listing
}

func (s staleList) List(context.Context) (Listing, error) { return s.listed, nil }

// overlap syncs b with the listing it took before a's sync: b uploads over
// what a uploaded without having read it.
func (p *pair) overlap(a, b *device) {
	p.t.Helper()
	listed, err := p.remote.List(context.Background())
	if err != nil {
		p.t.Fatal(err)
	}
	p.sync(a)
	if _, err := Run(context.Background(), b.st, staleList{p.remote, listed}, Options{RemoteID: "r1"}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pair) settle() {
	p.t.Helper()
	for range 3 {
		p.sync(p.a)
		p.sync(p.b)
	}
}

// withoutTrails uploads an edit the way an app that does not know trails
// does: the row it downloaded (body), changed, with every field it does not
// know sent back as it was.
func (p *pair) withoutTrails(body, plain string, t int64) {
	p.t.Helper()
	row, err := ParseObj(body)
	if err != nil {
		p.t.Fatal(err)
	}
	row.Set("content", plain)
	row.Set("plain", plain)
	row.Set("updated_at", t)
	if _, err := p.remote.Put(context.Background(), noteKey, Stringify(row)); err != nil {
		p.t.Fatal(err)
	}
}

func TestTwoDevicesSyncingAtOnceKeepBothTexts(t *testing.T) {
	for _, c := range []struct {
		name         string
		a, b         int64
		wins, copied string
	}{
		{"the later upload is newer", 2000, 3000, "from B", "from A"},
		{"the later upload is older", 3000, 2000, "from A", "from B"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := setup(t)
			addNote(p.a, "n1", "Plan", "base", 1000, "", nil)
			p.sync(p.a)
			p.sync(p.b)
			editNote(p.a, "n1", "from A", c.a)
			editNote(p.b, "n1", "from B", c.b)
			p.overlap(p.a, p.b)
			if got := plainOfBody(t, p.remote.objects[noteKey].body); got != "from B" {
				t.Fatalf("the remote holds %q: B did not upload over A", got)
			}
			// A has nothing unsent, yet B's row was not made from A's.
			if r := p.sync(p.a); r.Conflicts != 1 {
				t.Fatalf("%+v", r)
			}
			p.settle()
			for _, d := range []*device{p.a, p.b} {
				eq(t, plains(d), []string{"from A", "from B"})
				if byID(d, "n1")["plain"] != c.wins {
					t.Fatal(notes(d))
				}
				for _, n := range notes(d) {
					if n["id"] != "n1" && (n["plain"] != c.copied || n["title"] != "Plan（冲突副本）") {
						t.Fatal(n)
					}
				}
			}
		})
	}
}

func plainOfBody(t *testing.T, body string) string {
	t.Helper()
	row, err := ParseObj(body)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := row.Get("plain")
	return jsString(v)
}

func TestARowSyncedBeforeTrailsIsStillKeptWhenUploadedOver(t *testing.T) {
	p := setup(t)
	// Written by a version without trails, and synced to both devices.
	p.remote.set(noteKey, `{"id":"n1","kind":"note","title":"Plan","content":"base","plain":"base","tags":"","open_tasks":"[]","folder_id":null,"journal_date":null,"pinned":0,"thumb":null,"image_count":0,"created_at":1000,"updated_at":1000,"deleted_at":null}`, "x1")
	p.sync(p.a)
	p.sync(p.b)
	editNote(p.a, "n1", "from A", 2000)
	editNote(p.b, "n1", "from B", 3000)
	p.overlap(p.a, p.b)
	p.settle()
	for _, d := range []*device{p.a, p.b} {
		eq(t, plains(d), []string{"from A", "from B"})
	}
}

func TestEditsInTurnMakeNoCopy(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "v0", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	// Each device reads the other's edit before making its own, many times
	// over: longer than a trail gets.
	for i := 1; i <= trailMax+5; i++ {
		d, other := p.a, p.b
		if i%2 == 0 {
			d, other = p.b, p.a
		}
		editNote(d, "n1", fmt.Sprintf("v%d", i), 1000+int64(i))
		if r := p.sync(d); r.Pushed != 1 || r.Conflicts != 0 {
			t.Fatalf("edit %d: %+v", i, r)
		}
		if r := p.sync(other); r.Pulled != 1 || r.Conflicts != 0 {
			t.Fatalf("edit %d: %+v", i, r)
		}
	}
	last := fmt.Sprintf("v%d", trailMax+5)
	eq(t, plains(p.a), []string{last})
	eq(t, plains(p.b), []string{last})
	row, _ := ParseObj(p.remote.objects[noteKey].body)
	trail, ok := written(row)
	if !ok || !signed(row) || len(trail) != trailMax || trail[trailMax-1] != trailRest {
		t.Fatalf("trail %v", trail)
	}
}

func TestADeviceFarBehindTakesTheNewRowWithoutACopy(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "v0", 1000, "", nil)
	p.sync(p.a)
	p.sync(p.b)
	// B is away while A uploads more versions than a trail holds.
	for i := 1; i <= trailMax+5; i++ {
		editNote(p.a, "n1", fmt.Sprintf("v%d", i), 1000+int64(i))
		p.sync(p.a)
	}
	if r := p.sync(p.b); r.Pulled != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	eq(t, plains(p.b), []string{fmt.Sprintf("v%d", trailMax+5)})
}

func TestAnAppWithoutTrailsEditingInTurnMakesNoCopy(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "from the Mac", 1000, "", nil)
	p.sync(p.a)
	// The phone reads the Mac's row and edits it, twice.
	p.withoutTrails(p.remote.objects[noteKey].body, "phone 1", 2000)
	if r := p.sync(p.a); r.Pulled != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	p.withoutTrails(p.remote.objects[noteKey].body, "phone 2", 3000)
	if r := p.sync(p.a); r.Pulled != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	// The Mac edits what the phone wrote; the phone reads that and edits.
	editNote(p.a, "n1", "the Mac again", 4000)
	if r := p.sync(p.a); r.Pushed != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	p.withoutTrails(p.remote.objects[noteKey].body, "phone 3", 5000)
	if r := p.sync(p.a); r.Pulled != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	p.withoutTrails(p.remote.objects[noteKey].body, "phone 4", 6000)
	if r := p.sync(p.a); r.Pulled != 1 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
	eq(t, plains(p.a), []string{"phone 4"})
}

func TestAnAppWithoutTrailsUploadingOverAnUnseenVersion(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "base", 1000, "", nil)
	p.sync(p.a)
	seen := p.remote.objects[noteKey].body // what the phone has
	editNote(p.a, "n1", "from the Mac", 2000)
	p.sync(p.a)
	// The phone edits the version it has and uploads over the Mac's.
	p.withoutTrails(seen, "from the phone", 3000)
	if r := p.sync(p.a); r.Conflicts != 1 {
		t.Fatalf("%+v", r)
	}
	eq(t, plains(p.a), []string{"from the Mac", "from the phone"})
	if byID(p.a, "n1")["plain"] != "from the phone" {
		t.Fatal(notes(p.a))
	}
}

func TestEveryUploadIsSigned(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Hello", "world", 1000, "", nil)
	p.a.exec(`INSERT INTO todos(id, title, sort, created_at, updated_at) VALUES ('t1', 'Buy milk', 1764900123456.5, 1, 1)`)
	p.a.exec(`INSERT INTO trips(id, name, budget, cur, rate, members, created_at, updated_at)
       VALUES ('tr1', '东京', 2000000, 'JPY', 0.048, '[{"id":"m1","name":"小王"}]', 1, 1)`)
	p.a.exec(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', X'00FF10', 1, 1, 3, 1, 1)`)
	if r := p.sync(p.a); r.Pushed != 4 {
		t.Fatalf("%+v", r)
	}
	for key, o := range p.remote.objects {
		row, err := ParseObj(o.body)
		if err != nil {
			t.Fatal(err)
		}
		if trail, ok := written(row); !ok || len(trail) != 0 || !signed(row) {
			t.Fatalf("%s: %s", key, o.body)
		}
	}
	// Uploaded again after an edit, the row names the version it replaced.
	first := p.remote.objects[noteKey].etag
	editNote(p.a, "n1", "world!", 2000)
	p.sync(p.a)
	row, _ := ParseObj(p.remote.objects[noteKey].body)
	trail, _ := written(row)
	eq(t, trail, []string{first})
	if !signed(row) {
		t.Fatal(p.remote.objects[noteKey].body)
	}
}

func TestTheDownloadedVersionIsRecordedNotTheListedOne(t *testing.T) {
	p := setup(t)
	addNote(p.a, "n1", "Plan", "v1", 1000, "", nil)
	p.sync(p.a)
	listed, _ := p.remote.List(context.Background())
	editNote(p.a, "n1", "v2", 2000)
	p.sync(p.a)
	// B lists before A's second upload and downloads after it.
	if _, err := Run(context.Background(), p.b.st, staleList{p.remote, listed}, Options{RemoteID: "r1"}); err != nil {
		t.Fatal(err)
	}
	eq(t, plains(p.b), []string{"v2"})
	eq(t, p.b.query(`SELECT etag FROM sync_state WHERE id = 'n1'`), []m{{"etag": p.remote.objects[noteKey].etag}})
	if r := p.sync(p.b); r.Pulled != 0 || r.Conflicts != 0 {
		t.Fatalf("%+v", r)
	}
}

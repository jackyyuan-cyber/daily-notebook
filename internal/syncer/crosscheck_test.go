package syncer

// Replays testdata/crosscheck.json, recorded from the TypeScript engine by
// testdata/crosscheck.ts, with the Go engine: every sync's counts, the
// remote objects (keys, ETags and bodies) and both devices' tables must come
// out the same, byte for byte. The TypeScript engine wrote no trail
// (trail.go), so the two fields the Go engine ends a body with are left out
// of the comparison, and of the ETags, which hash the body.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"daily-notebook/internal/store"
)

var trailEnd = regexp.MustCompile(`,"sync_sum":"[0-9a-f]+","sync_trail":\[[^\]]*\]\}$`)

// untrailed is a body as the TypeScript engine wrote it: without the trail.
func untrailed(body string) string { return trailEnd.ReplaceAllString(body, "}") }

type ccStep struct {
	Op       string            `json:"op"`
	T        int64             `json:"t"`
	Dev      string            `json:"dev"`
	SQL      string            `json:"sql"`
	Params   []json.RawMessage `json:"params"`
	Key      string            `json:"key"`
	Body     string            `json:"body"`
	ID       string            `json:"id"`
	RemoteID string            `json:"remoteId"`
	Expect   json.RawMessage   `json:"expect"`
}

type ccSync struct {
	Pulled    int      `json:"pulled"`
	Pushed    int      `json:"pushed"`
	Deleted   int      `json:"deleted"`
	Conflicts int      `json:"conflicts"`
	Changed   []string `json:"changed"`
}

type ccCheck struct {
	Remote [][3]string `json:"remote"`
	Files  []string    `json:"files"`
	A      string      `json:"a"`
	B      string      `json:"b"`
}

// tsID is newId() with crypto.getRandomValues filling every byte with n.
func tsID(now int64, n int) string {
	ts := strconv.FormatInt(now, 36)
	ts = strings.Repeat("0", max(0, 9-len(ts))) + ts
	b := strconv.FormatInt(int64(n%256), 36)
	if len(b) < 2 {
		b = "0" + b
	}
	return ts + strings.Repeat(b, 8)[:12]
}

// sqlParam binds a value as sql.js did: numbers that are int32 as
// integers, other numbers as doubles; {"$blob": base64} as bytes.
func sqlParam(t *testing.T, raw json.RawMessage) any {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	switch x := v.(type) {
	case float64:
		if x == math.Trunc(x) && x >= math.MinInt32 && x <= math.MaxInt32 {
			return int64(x)
		}
		return x
	case map[string]any:
		b, err := base64.StdEncoding.DecodeString(x["$blob"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return v
}

// dumpDevice is crosscheck.ts's dump(): every synced table and the sync
// bookkeeping, as JSON.stringify writes them.
func dumpDevice(t *testing.T, d *device) string {
	rows := func(sql string) []any {
		r, err := d.db.Query(context.Background(), sql)
		if err != nil {
			t.Fatal(err)
		}
		out := []any{}
		for _, vals := range r.Values {
			o := NewObj()
			for i, c := range r.Columns {
				v := vals[i]
				if b, ok := v.([]byte); ok {
					blob := NewObj()
					blob.Set("$blob", base64.StdEncoding.EncodeToString(b))
					v = blob
				}
				o.Set(c, v)
			}
			out = append(out, o)
		}
		return out
	}
	out := NewObj()
	for _, tb := range tablesForDump() {
		out.Set(tb, rows(`SELECT * FROM `+tb+` ORDER BY id`))
	}
	out.Set("sync_state", rows(`SELECT tbl, id, etag, base FROM sync_state ORDER BY tbl, id`))
	// store.SetSyncExtra writes the top-level keys in Go's sorted order where
	// JSON.stringify put array-index keys first; nothing reads that order
	// (the engine sorts the keys again), so compare the fields as
	// JSON.stringify(JSON.parse(fields)).
	extras := rows(`SELECT tbl, id, fields FROM sync_extra ORDER BY tbl, id`)
	for _, e := range extras {
		o := e.(*Obj)
		f, _ := o.Get("fields")
		v, err := Parse(f.(string))
		if err != nil {
			t.Fatal(err)
		}
		o.Set("fields", Stringify(v))
	}
	out.Set("sync_extra", extras)
	out.Set("sync_purged", rows(`SELECT tbl, id FROM sync_purged ORDER BY tbl, id`))
	out.Set("meta", rows(`SELECT key, value FROM meta WHERE key IN ('sync_remote', 'last_sync_at') ORDER BY key`))
	return Stringify(out)
}

func tablesForDump() []string {
	var out []string
	for _, tb := range store.SyncTables {
		out = append(out, tb.Name)
	}
	return out
}

func firstDiff(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	from := max(0, i-120)
	return fmt.Sprintf("at byte %d:\n go: …%s\n ts: …%s", i, a[from:min(len(a), i+120)], b[from:min(len(b), i+120)])
}

func TestCrossCheckWithTypeScriptEngine(t *testing.T) {
	data, err := os.ReadFile("testdata/crosscheck.json")
	if err != nil {
		t.Fatal(err)
	}
	var fx struct {
		IDs   int      `json:"ids"`
		Steps []ccStep `json:"steps"`
	}
	if err := json.Unmarshal(data, &fx); err != nil {
		t.Fatal(err)
	}
	var clock int64
	ids := 0
	remote := newMemRemote()
	remote.id, remote.hashEtags, remote.etagBody = "remote-1", true, untrailed
	devs := map[string]*device{"a": newDevice(t), "b": newDevice(t)}
	syncs, checks := 0, 0
	for i, s := range fx.Steps {
		switch s.Op {
		case "clock":
			clock = s.T
		case "exec":
			args := make([]any, len(s.Params))
			for j, p := range s.Params {
				args[j] = sqlParam(t, p)
			}
			devs[s.Dev].exec(s.SQL, args...)
		case "put":
			if _, err := remote.Put(context.Background(), s.Key, s.Body); err != nil {
				t.Fatal(err)
			}
		case "newRemote":
			remote = newMemRemote()
			remote.id, remote.hashEtags, remote.etagBody = s.ID, true, untrailed
		case "sync":
			syncs++
			r, err := Run(context.Background(), devs[s.Dev].st, remote, Options{
				RemoteID: s.RemoteID,
				Now:      func() int64 { return clock },
				NewID:    func() string { ids++; return tsID(clock, ids) },
			})
			if err != nil {
				t.Fatalf("step %d: %v", i, err)
			}
			var want ccSync
			if err := json.Unmarshal(s.Expect, &want); err != nil {
				t.Fatal(err)
			}
			changed := slices.Clone(r.Changed)
			slices.Sort(changed)
			got := ccSync{r.Pulled, r.Pushed, r.Deleted, r.Conflicts, changed}
			g, _ := json.Marshal(got)
			w, _ := json.Marshal(want)
			if string(g) != string(w) {
				t.Fatalf("step %d (sync %s): got %s, want %s", i, s.Dev, g, w)
			}
		case "check":
			checks++
			var want ccCheck
			if err := json.Unmarshal(s.Expect, &want); err != nil {
				t.Fatal(err)
			}
			var got [][3]string
			for _, k := range remote.keys {
				o := remote.objects[k]
				got = append(got, [3]string{k, o.etag, untrailed(o.body)})
			}
			slices.SortFunc(got, func(x, y [3]string) int { return strings.Compare(x[0], y[0]) })
			if len(got) != len(want.Remote) {
				t.Fatalf("step %d: %d remote objects, want %d", i, len(got), len(want.Remote))
			}
			for j := range got {
				if got[j] != want.Remote[j] {
					t.Fatalf("step %d: remote object %s differs:\n go: %q\n ts: %q", i, want.Remote[j][0], got[j], want.Remote[j])
				}
			}
			var files []string
			for f := range remote.files {
				files = append(files, f)
			}
			slices.Sort(files)
			if fmt.Sprint(files) != fmt.Sprint(want.Files) {
				t.Fatalf("step %d: files %v, want %v", i, files, want.Files)
			}
			for name, wantDump := range map[string]string{"a": want.A, "b": want.B} {
				if g := dumpDevice(t, devs[name]); g != wantDump {
					t.Fatalf("step %d: device %s differs %s", i, name, firstDiff(g, wantDump))
				}
			}
		}
	}
	if ids != fx.IDs || syncs == 0 || checks == 0 {
		t.Fatalf("made %d ids (want %d); %d syncs, %d checks", ids, fx.IDs, syncs, checks)
	}
	t.Logf("%d syncs and %d checks match the TypeScript engine", syncs, checks)
}

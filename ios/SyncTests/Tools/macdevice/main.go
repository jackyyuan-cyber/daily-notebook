// Command macdevice is "the Mac" for the iOS sync tests: the Mac app's own
// store (internal/store) and sync engine (internal/syncer) on a database of
// its own. Run it from the repository root (see ios/SyncTests/README.md):
//
//	go run ./ios/SyncTests/Tools/macdevice write <out.json>
//	go run ./ios/SyncTests/Tools/macdevice verify <objects.json>
//	go run ./ios/SyncTests/Tools/macdevice device <bucketDir> <prefix> <dbFile> <command> [args]
//
// write uploads rows of every table, with awkward values, to a remote in
// memory and saves the objects (the fixture mac-objects.json). verify pulls
// the objects the iOS engine uploaded, checks a second run is idle and that
// uploading them again from here gives the same bytes. device syncs with a
// folder standing in for the bucket (plaintext locations only); its commands
// are sync, todo <title>, trash <title>, note <title> <text>,
// spend <cents> <note> and list.
package main

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"daily-notebook/internal/store"
	"daily-notebook/internal/syncer"

	"github.com/egoist/mygo/plugins/sqlite"
)

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 2 && args[0] == "write":
		err = write(args[1])
	case len(args) == 2 && args[0] == "verify":
		err = verify(args[1])
	case len(args) >= 5 && args[0] == "device":
		err = device(args[1], args[2], args[3], args[4], args[5:])
	default:
		err = errors.New("usage: macdevice write <out.json> | verify <objects.json> | device <bucketDir> <prefix> <dbFile> <command> [args]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "macdevice:", err)
		os.Exit(1)
	}
}

var ctx = context.Background()

// mac is a store on a database file, with a second connection for raw SQL.
type mac struct {
	st *store.Store
	db *sqlite.DB
}

func open(path string) (*mac, error) {
	st, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	db, err := sqlite.Open(ctx, path, sqlite.OpenOptions{})
	if err != nil {
		st.Close()
		return nil, err
	}
	return &mac{st, db}, nil
}

// fresh is a store on a new database in a temp folder.
func fresh() (*mac, func(), error) {
	dir, err := os.MkdirTemp("", "macdevice-")
	if err != nil {
		return nil, nil, err
	}
	m, err := open(filepath.Join(dir, store.DBFileName))
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	return m, func() { m.close(); os.RemoveAll(dir) }, nil
}

func (m *mac) close() { m.db.Close(); m.st.Close() }

// exec runs SQL with the parameters bound as sql.js bound JavaScript values,
// which is how the fixture was first written: numbers that are int32 as
// integers, every other number as a double.
func (m *mac) exec(sql string, params ...any) error {
	for i, p := range params {
		var f float64
		switch x := p.(type) {
		case int:
			f = float64(x)
		case int64:
			f = float64(x)
		case float64:
			f = x
		default:
			continue
		}
		if f == math.Trunc(f) && f >= math.MinInt32 && f <= math.MaxInt32 {
			params[i] = int64(f)
		} else {
			params[i] = f
		}
	}
	if _, err := m.db.Execute(ctx, sql, params...); err != nil {
		return fmt.Errorf("%s: %w", sql, err)
	}
	return nil
}

func (m *mac) query(sql string, params ...any) ([][]any, error) {
	r, err := m.db.Query(ctx, sql, params...)
	if err != nil {
		return nil, err
	}
	return r.Values, nil
}

// memRemote is a remote in memory; its listing keeps insertion order.
type memRemote struct {
	id      string
	keys    []string
	objects map[string]string
	etags   map[string]string
	n       int
}

func newMemRemote(id string) *memRemote {
	return &memRemote{id: id, objects: map[string]string{}, etags: map[string]string{}}
}

func (r *memRemote) List(context.Context) (syncer.Listing, error) {
	l := syncer.Listing{ID: r.id}
	for _, k := range r.keys {
		l.Objects = append(l.Objects, syncer.Object{Key: k, ETag: r.etags[k]})
	}
	return l, nil
}

func (r *memRemote) Get(_ context.Context, key string) (string, string, error) {
	body, ok := r.objects[key]
	if !ok {
		return "", "", errors.New("not found " + key)
	}
	return body, r.etags[key], nil
}

func (r *memRemote) Put(_ context.Context, key, body string) (string, error) {
	if _, ok := r.objects[key]; !ok {
		r.keys = append(r.keys, key)
	}
	r.n++
	r.objects[key], r.etags[key] = body, "e"+strconv.Itoa(r.n)
	return r.etags[key], nil
}

func (r *memRemote) Delete(_ context.Context, key string) error {
	delete(r.objects, key)
	delete(r.etags, key)
	r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	return nil
}

func (r *memRemote) PushFile(context.Context, string) error   { return nil }
func (r *memRemote) DeleteFile(context.Context, string) error { return nil }

// slice16 is JavaScript's s.slice(0, n): n UTF-16 code units.
func slice16(s string, n int) string {
	u := utf16.Encode([]rune(s))
	return string(utf16.Decode(u[:min(n, len(u))]))
}

func write(out string) error {
	a, done, err := fresh()
	if err != nil {
		return err
	}
	defer done()

	texts := []string{
		`He said "hi" \ back`,
		"line1\nline2\ttab\r\nend",
		"ctl:\u0001\u0008\u000b\u000c\u001f\u007f\u2028\u2029",
		"😀👨‍👩‍👧 日本語 </script> a/b <&>",
		"",
		`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"引号 \" 和 \\ 反斜杠"}]}]}`,
	}
	point1, point2 := 0.1, 0.2 // added at run time, as JavaScript does: 0.30000000000000004
	reals := []float64{0.048, 7.25, 1e-7, 0.000001, 123456789.125, 1e21, 1.5e300, point1 + point2, 5e-324, -3.5,
		1764900000000.5, 1764900000000, 0, 1, 1 << 53}
	or := func(cond bool, v any) any {
		if cond {
			return v
		}
		return nil
	}
	t := int64(1764900000000)
	var steps []func() error
	step := func(sql string, params ...any) { steps = append(steps, func() error { return a.exec(sql, params...) }) }

	for i, s := range texts {
		kind, tags := "note", ""
		if i == 1 {
			kind = "journal"
		}
		if i%2 == 1 {
			tags = "旅行 work"
		}
		imageCount := 0
		if i == 3 {
			imageCount = 1
		}
		step(`INSERT INTO notes(id, kind, title, content, plain, tags, open_tasks, folder_id, journal_date, pinned, thumb, image_count, created_at, updated_at, deleted_at)
     VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"n"+strconv.Itoa(i), kind, slice16(s, 20), s, s, tags, "[]", or(i == 0, "f1"), or(i == 1, "2026-12-04"), i%2,
			or(i == 3, "att:img1"), imageCount, t+int64(i), t+int64(i)*1000, or(i == 4, t+5))
	}
	// A note written before thumb / image_count existed keeps the column defaults.
	step(`INSERT INTO notes(id, created_at, updated_at) VALUES ('n-min', 1, 1)`)
	for i, r := range reals {
		step(`INSERT INTO folders(id, name, parent_id, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			"f"+strconv.Itoa(i), "文件夹 "+strconv.Itoa(i), or(i != 0, "f0"), r, t, t+int64(i))
		step(`INSERT INTO todos(id, title, note, done, due_date, priority, completed_at, sort, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"t"+strconv.Itoa(i), texts[i%len(texts)], "", i%2, or(i%3 != 0, "2026-12-08"), i%4, or(i%2 == 1, t), r, t, t+int64(i))
		step(`INSERT INTO trips(id, name, start_date, end_date, budget, cur, rate, members, note, archived, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"tr"+strconv.Itoa(i), "东京", "2026-12-19", nil, 2000000, "JPY", r, `[{"id":"m1","name":"小王"}]`, "", 0, t, t)
		cur := ""
		if i%2 == 1 {
			cur = "USD"
		}
		step(`INSERT INTO subscriptions(id, name, amount, category, unit, every, start_date, track_from, end_date, note, cur, rate, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			"sub"+strconv.Itoa(i), "iCloud+", 2100, "cloud", "month", 1, "2026-11-01", "2026-11-01", nil, "", cur, r, t, t)
	}
	step(`INSERT INTO trip_plans(id, trip_id, title, category, cur, amount, sort, created_at, updated_at) VALUES ('p1', 'tr0', '酒店', 'housing', 'JPY', 6000000, 1.5, ?, ?)`, t, t)
	step(`INSERT INTO trip_settlements(id, trip_id, from_id, to_id, amount, date, created_at, updated_at) VALUES ('s1', 'tr0', 'me', 'm1', 500, '2026-12-27', ?, ?)`, t, t)
	step(`INSERT INTO transactions(id, type, amount, category, note, date, trip_id, plan_id, cur, orig_amount, payer, split, sub_id, created_at, updated_at)
   VALUES ('x1', 'expense', 144000, 'housing', '午饭 和阿哲', '2026-12-20', 'tr0', 'p1', 'JPY', 6000000, 'm1', '{"mode":"equal","ids":["me","m1"]}', null, ?, ?)`, t, t)
	step(`INSERT INTO transactions(id, type, amount, category, date, created_at, updated_at, deleted_at) VALUES ('x2', 'income', -5, 'salary', '2026-12-01', ?, ?, ?)`, t, t, t)
	step(`INSERT INTO shares(id, slug, public, auto, published_at, created_at, updated_at) VALUES ('n0', 'Ab3_x-9', 1, 0, ?, ?, ?)`, t, t, t)
	step(`INSERT INTO media(id, name, mime, file, size, width, height, created_at, updated_at) VALUES ('v1', 'clip 夏.mp4', 'video/mp4', 'abcdef012345.mp4', 123456789, 1920, 1080, ?, ?)`, t, t)
	image := make([]byte, 1001)
	for i := range image {
		image[i] = byte(i * 31 % 256)
	}
	step(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at) VALUES ('img1', 'image/png', ?, 640, 480, ?, ?, ?)`, image, len(image), t, t)
	step(`INSERT INTO attachments(id, mime, data, width, height, size, created_at, updated_at, deleted_at) VALUES ('img2', 'image/jpeg', X'', 0, 0, 0, ?, ?, ?)`, t, t, t)
	for _, s := range steps {
		if err := s(); err != nil {
			return err
		}
	}

	remote := newMemRemote("remote-1")
	r, err := syncer.Run(ctx, a.st, remote, syncer.Options{RemoteID: "fixture"})
	if err != nil {
		return err
	}
	// JSON.stringify(sorted objects, null, 1).
	keys := slices.Sorted(func(yield func(string) bool) {
		for k := range remote.objects {
			if !yield(k) {
				return
			}
		}
	})
	var b strings.Builder
	b.WriteString("{")
	for i, k := range keys {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("\n " + syncer.Stringify(k) + ": " + syncer.Stringify(remote.objects[k]))
	}
	b.WriteString("\n}")
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		return err
	}
	fmt.Printf("wrote %d objects\n", r.Pushed)
	return nil
}

func verify(in string) error {
	text, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	bodies, err := syncer.ParseObj(string(text))
	if err != nil {
		return err
	}
	remote := newMemRemote("remote-1")
	for _, k := range bodies.Keys() {
		v, _ := bodies.Get(k)
		s, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: not a string", k)
		}
		remote.Put(ctx, k, s)
	}
	d, done, err := fresh()
	if err != nil {
		return err
	}
	defer done()
	n := bodies.Len()
	r1, err := syncer.Run(ctx, d.st, remote, syncer.Options{RemoteID: "ios"})
	if err != nil {
		return err
	}
	if r1.Pulled != n || r1.Pushed != 0 {
		return fmt.Errorf("first run pulled %d, pushed %d; expected %d pulled", r1.Pulled, r1.Pushed, n)
	}
	r2, err := syncer.Run(ctx, d.st, remote, syncer.Options{RemoteID: "ios"})
	if err != nil {
		return err
	}
	if r2.Pulled != 0 || r2.Pushed != 0 || r2.Deleted != 0 || r2.Conflicts != 0 {
		return fmt.Errorf("second run not idle: %+v", r2)
	}
	again := newMemRemote("remote-2")
	r3, err := syncer.Run(ctx, d.st, again, syncer.Options{RemoteID: "elsewhere"})
	if err != nil {
		return err
	}
	if r3.Pushed != n {
		return fmt.Errorf("re-upload pushed %d, expected %d", r3.Pushed, n)
	}
	bad := 0
	for _, k := range bodies.Keys() {
		v, _ := bodies.Get(k)
		if got := again.objects[k]; got != v {
			bad++
			fmt.Printf("DIFF %s\n  ios: %.300s\n  mac: %.300s\n", k, v, got)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d objects differ", bad)
	}
	fmt.Printf("ok: %d objects pulled, idle on the second run, re-uploaded byte for byte\n", n)
	return nil
}

// dirRemote is a folder standing in for the bucket: <root>/sync.json and the
// objects under <root>/data, ETags the MD5 of the bytes as COS gives them.
type dirRemote struct{ root string }

func (r dirRemote) data(key string) string {
	return filepath.Join(r.root, "data", filepath.FromSlash(key))
}

func (r dirRemote) List(context.Context) (syncer.Listing, error) {
	text, err := os.ReadFile(filepath.Join(r.root, "sync.json"))
	if err != nil {
		return syncer.Listing{}, err
	}
	var meta struct {
		ID         string `json:"id"`
		Encryption string `json:"encryption"`
	}
	if err := json.Unmarshal(text, &meta); err != nil {
		return syncer.Listing{}, err
	}
	if meta.Encryption != "none" {
		return syncer.Listing{}, errors.New("this stand-in Mac only reads plaintext locations")
	}
	l := syncer.Listing{ID: meta.ID}
	data := filepath.Join(r.root, "data")
	err = filepath.WalkDir(data, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == data {
			return filepath.SkipDir
		}
		if err != nil || e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(data, p)
		sum := md5.Sum(b)
		l.Objects = append(l.Objects, syncer.Object{Key: filepath.ToSlash(rel), ETag: hex.EncodeToString(sum[:])})
		return nil
	})
	return l, err
}

func (r dirRemote) Get(_ context.Context, key string) (string, string, error) {
	b, err := os.ReadFile(r.data(key))
	sum := md5.Sum(b)
	return string(b), hex.EncodeToString(sum[:]), err
}

func (r dirRemote) Put(_ context.Context, key, body string) (string, error) {
	p := r.data(key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return "", err
	}
	sum := md5.Sum([]byte(body))
	return hex.EncodeToString(sum[:]), nil
}

func (r dirRemote) Delete(_ context.Context, key string) error {
	if err := os.Remove(r.data(key)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (r dirRemote) PushFile(context.Context, string) error   { return nil }
func (r dirRemote) DeleteFile(context.Context, string) error { return nil }

func device(bucket, prefix, dbFile, cmd string, args []string) error {
	root, err := filepath.Abs(filepath.Join(bucket, prefix))
	if err != nil {
		return err
	}
	m, err := open(dbFile)
	if err != nil {
		return err
	}
	defer m.close()
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	today := store.ToISODate(time.Now())

	switch cmd {
	case "sync":
		r, err := syncer.Run(ctx, m.st, dirRemote{root}, syncer.Options{RemoteID: "dir:" + root})
		if err != nil {
			return err
		}
		fmt.Printf("mac sync: pulled %d, pushed %d, deleted %d, conflicts %d\n", r.Pulled, r.Pushed, r.Deleted, r.Conflicts)
	case "todo":
		_, err = m.st.CreateTodo(arg(0), &today)
	case "trash":
		rows, err := m.query(`SELECT id FROM todos WHERE title = ? AND deleted_at IS NULL`, arg(0))
		if err != nil {
			return err
		}
		for _, r := range rows {
			if err := m.st.DeleteTodo(r[0].(string)); err != nil {
				return err
			}
		}
	case "note":
		id, err := m.st.CreateNote(store.NewNote{Title: arg(0)})
		if err != nil {
			return err
		}
		doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":` + syncer.Stringify(arg(1)) + `}]}]}`
		return m.st.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: arg(1)})
	case "spend":
		cents, perr := strconv.ParseInt(arg(0), 10, 64)
		if perr != nil {
			return perr
		}
		_, err = m.st.SaveTransaction(store.TxInput{Type: store.Expense, Amount: cents, Category: "food", Note: arg(1), Date: today}, "")
	case "list":
		for _, tbl := range []string{"notes", "todos", "transactions", "folders", "attachments"} {
			rows, err := m.query(`SELECT COUNT(*), COALESCE(SUM(deleted_at IS NULL), 0) FROM ` + tbl)
			if err != nil {
				return err
			}
			fmt.Printf("%s: %v rows, %v live\n", tbl, rows[0][0], rows[0][1])
		}
		rows, err := m.query(`SELECT title, done, deleted_at FROM todos ORDER BY updated_at DESC LIMIT 8`)
		if err != nil {
			return err
		}
		for _, r := range rows {
			box, gone := "[ ]", ""
			if n, _ := r[1].(int64); n != 0 {
				box = "[x]"
			}
			if r[2] != nil {
				gone = " (deleted)"
			}
			fmt.Printf("  todo %s %v%s\n", box, r[0], gone)
		}
	default:
		return errors.New("unknown command " + cmd)
	}
	return err
}

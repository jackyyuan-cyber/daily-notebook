package syncer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/plugins/sqlite"
)

// device is a notebook on a temp database, with a second connection for
// the raw SQL the TypeScript tests ran.
type device struct {
	t  *testing.T
	st *store.Store
	db *sqlite.DB
}

func newDevice(t *testing.T) *device {
	t.Helper()
	dir := t.TempDir()
	st, err := store.OpenIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(context.Background(), filepath.Join(dir, store.DBFileName), sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); st.Close() })
	return &device{t: t, st: st, db: db}
}

func (d *device) exec(sql string, args ...any) {
	d.t.Helper()
	if _, err := d.db.Execute(context.Background(), sql, args...); err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
}

func (d *device) query(sql string, args ...any) []map[string]any {
	d.t.Helper()
	r, err := d.db.Query(context.Background(), sql, args...)
	if err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
	out := []map[string]any{}
	for _, vals := range r.Values {
		m := map[string]any{}
		for i, c := range r.Columns {
			m[c] = vals[i]
		}
		out = append(out, m)
	}
	return out
}

// memRemote is a remote in memory. Its listing keeps insertion order, as a
// JavaScript Map does.
type memRemote struct {
	mu      sync.Mutex
	id      string
	keys    []string
	objects map[string]memObject
	files   map[string]bool
	log     []string
	n       int
	// hashEtags makes ETags depend on the body only (the cross-check).
	hashEtags bool
	// etagBody, when set, is what of a body its hashed ETag covers.
	etagBody func(body string) string
}

type memObject struct{ body, etag string }

var remotes int

func newMemRemote() *memRemote {
	remotes++
	return &memRemote{id: fmt.Sprintf("remote-%d", remotes), objects: map[string]memObject{}, files: map[string]bool{}}
}

func (r *memRemote) set(key, body, etag string) {
	if _, ok := r.objects[key]; !ok {
		r.keys = append(r.keys, key)
	}
	r.objects[key] = memObject{body, etag}
}

func (r *memRemote) List(context.Context) (Listing, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	l := Listing{ID: r.id}
	for _, k := range r.keys {
		l.Objects = append(l.Objects, Object{Key: k, ETag: r.objects[k].etag})
	}
	return l, nil
}

func (r *memRemote) Get(_ context.Context, key string) (string, string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.objects[key]
	if !ok {
		return "", "", errors.New("not found " + key)
	}
	return o.body, o.etag, nil
}

func (r *memRemote) Put(_ context.Context, key, body string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.log = append(r.log, "put:"+key)
	var etag string
	if r.hashEtags {
		hashed := body
		if r.etagBody != nil {
			hashed = r.etagBody(body)
		}
		h := sha256.Sum256([]byte(hashed))
		etag = "e" + hex.EncodeToString(h[:6])
	} else {
		r.n++
		etag = fmt.Sprintf("e%d", r.n)
	}
	r.set(key, body, etag)
	return etag, nil
}

func (r *memRemote) Delete(_ context.Context, key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.objects, key)
	r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	return nil
}

func (r *memRemote) PushFile(_ context.Context, file string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.files[file] = true
	r.log = append(r.log, "file:"+file)
	return nil
}

func (r *memRemote) DeleteFile(_ context.Context, file string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.files, file)
	return nil
}

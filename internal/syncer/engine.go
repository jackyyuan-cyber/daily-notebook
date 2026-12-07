// Package syncer syncs the notebook with the remote storage: the Go port of
// src/sync/engine.ts (the algorithm) and src/sync/service.ts (when it runs,
// and its status for the window).
//
// Remote layout: one object per row, "<table>/<id>.json", holding the row as
// JSON (encrypted by the transport when enabled). There is no shared index
// file, so two devices syncing at once cannot overwrite each other's list.
// Video files are separate binary objects, moved with PushFile.
//
// One run:
//  1. list remote objects; those whose ETag differs from what we last saw
//     are downloaded and merged row by row;
//  2. local rows changed since their last sync (updated_at > base) upload;
//  3. rows purged locally have their objects deleted, and objects that
//     vanished remotely (purged on another device) are deleted here.
//
// A row changed on both sides keeps the newer version; for notes the older
// one is kept as a "conflict copy" so no writing is ever lost.
//
// Two things keep devices that disagree from losing edits (migration 11):
// a local edit always moves updated_at past what the row held (a trigger),
// so one made after pulling a row stamped by a clock that runs ahead still
// counts as unsynced; and fields a newer version wrote that this one does not
// know are kept in sync_extra and sent back with the row.
//
// A third keeps two devices that sync at the same moment from losing them.
// The remote cannot refuse an upload over an object that changed since this
// device listed it, so such an upload replaces a version its writer never
// saw. Every uploaded row therefore carries its trail: the ETags of the
// remote versions it was made from, newest first (sync_trail). A device
// that downloads a row whose trail passes one of its own version's
// ancestors without passing its own version knows the writer had not seen
// it, and treats the row as changed on both sides even though nothing here
// is unsent. See trail.go.
//
// Other devices (the TypeScript app, the iOS app) read the same objects, so
// the format is the TypeScript engine's byte for byte but for the trail:
// the same keys, rows written by JSON.stringify (see jsjson.go) with the
// columns in the order of store.SyncTables, unknown fields after them in
// sorted order and then sync_sum and sync_trail, attachment bytes as
// standard base64, and the same ETag / base bookkeeping.
package syncer

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"daily-notebook/internal/store"
)

// Object is one remote object.
type Object struct {
	Key  string
	ETag string
}

// Listing is every remote object with the remote's id, which changes when
// the remote is wiped and re-created.
type Listing struct {
	ID      string
	Objects []Object
}

// Remote is where the data goes: the Cloud in package main (which encrypts),
// or a fake in tests. Keys are relative to the data folder.
type Remote interface {
	List(ctx context.Context) (Listing, error)
	// Get returns an object's body and the ETag of what it returned, which
	// is newer than the listing's when the object was replaced since.
	Get(ctx context.Context, key string) (body, etag string, err error)
	// Put stores an object and returns its new ETag.
	Put(ctx context.Context, key, body string) (string, error)
	// Delete removes an object; a missing one is fine.
	Delete(ctx context.Context, key string) error
	// PushFile uploads a media file (by its name in the media folder).
	PushFile(ctx context.Context, file string) error
	// DeleteFile removes a media file remotely; a missing one is fine.
	DeleteFile(ctx context.Context, file string) error
}

// Result sums up one run.
type Result struct {
	Pulled, Pushed, Deleted, Conflicts int
	// Changed are the ids of rows this run changed (any table), so open
	// views can reload them.
	Changed []string
	// ChangedNotes are the notes among Changed, for the editor pages.
	ChangedNotes []string
}

// Options configure a run.
type Options struct {
	// RemoteID identifies the configured remote (bucket, region, prefix).
	// Together with the listing's id it scopes the per-row sync state: when
	// either changes the state resets and everything re-uploads; nothing
	// local is deleted.
	RemoteID string
	// Concurrency is how many objects move at once (default 6; media rows 2).
	Concurrency int
	// OnProgress is called after each pulled object.
	OnProgress func(done, total int)
	// OnPushed is called after each upload with the count so far.
	OnPushed func(pushed int)
	// Now is the time in epoch ms (default: the clock); NewID makes the id of
	// a conflict copy (default store.NewID). Tests fix both.
	Now   func() int64
	NewID func() string
}

var keyRE = regexp.MustCompile(`^(attachments|media|folders|notes|todos|trips|trip_plans|trip_settlements|transactions|subscriptions|shares)/([A-Za-z0-9_-]+)\.json$`)

// KeyOf is the object key of a row.
func KeyOf(table, id string) string { return table + "/" + id + ".json" }

type rowState struct {
	etag string
	base int64
	// trail is the remote versions the one at etag was made from; nil when
	// that is not known.
	trail []string
}

// pool runs fn over items with up to size at once; the first error stops
// handing out items and is returned once the running ones finish.
func pool[T any](items []T, size int, fn func(T) error) error {
	if size < 1 {
		size = 1
	}
	if size > len(items) {
		size = len(items)
	}
	var (
		mu    sync.Mutex
		next  int
		first error
		wg    sync.WaitGroup
	)
	for w := 0; w < size; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				mu.Lock()
				if first != nil || next >= len(items) {
					mu.Unlock()
					return
				}
				item := items[next]
				next++
				mu.Unlock()
				if err := fn(item); err != nil {
					mu.Lock()
					if first == nil {
						first = err
					}
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	return first
}

// rowValue is a column of a local row (store.Row) or a remote one (*Obj);
// absent is nil, as `row[c] ?? null`.
func rowValue(row any, c string) any {
	switch r := row.(type) {
	case store.Row:
		return r[c]
	case *Obj:
		v, _ := r.Get(c)
		return v
	}
	return nil
}

// toWire is a row as stored remotely: the synced columns in order, bytes
// as base64 (engine.ts toWire).
func toWire(table string, row any) *Obj {
	o := NewObj()
	for _, c := range store.SyncColumns(table) {
		v := rowValue(row, c)
		if c == "data" {
			if b, ok := v.([]byte); ok {
				v = base64.StdEncoding.EncodeToString(b)
			}
		}
		o.Set(c, v)
	}
	return o
}

// fromWire is a row as stored locally: the synced columns, attachment
// bytes decoded (engine.ts fromWire).
func fromWire(table string, row any) (store.Row, error) {
	out := store.Row{}
	for _, c := range store.SyncColumns(table) {
		v := rowValue(row, c)
		if table == "attachments" && c == "data" {
			if s, ok := v.(string); ok {
				b, err := fromBase64(s)
				if err != nil {
					return nil, fmt.Errorf("attachments data: %w", err)
				}
				v = b
			}
		}
		switch v.(type) {
		case *Obj, []any:
			v = Stringify(v) // not a column value: kept as its JSON text
		}
		out[c] = v
	}
	return out, nil
}

func same(table string, a, b any) bool {
	return Stringify(toWire(table, a)) == Stringify(toWire(table, b))
}

func upsert(st *store.Store, table string, row any) error {
	r, err := fromWire(table, row)
	if err != nil {
		return err
	}
	return st.UpsertRow(table, r)
}

// extraOf is the fields of a remote row this version does not know, in
// sorted order.
func extraOf(table string, row *Obj) *Obj {
	known := store.SyncColumns(table)
	keys := slices.Clone(row.Keys())
	sort.SliceStable(keys, func(i, j int) bool { return lessUTF16(keys[i], keys[j]) })
	out := NewObj()
	for _, k := range keys {
		if !slices.Contains(known, k) && k != trailField && k != sumField {
			v, _ := row.Get(k)
			out.Set(k, v)
		}
	}
	return out
}

// setExtra keeps the unknown fields of the remote row, the newest ones
// whichever side won: they cannot have been edited here.
func setExtra(st *store.Store, table, id string, extra *Obj) error {
	fields := store.Row{}
	for _, k := range extra.Keys() {
		v, _ := extra.Get(k)
		fields[k] = json.RawMessage(appendJS(nil, v))
	}
	return st.SetSyncExtra(table, id, fields)
}

func keptExtra(st *store.Store, table, id string) (*Obj, error) {
	text, err := st.GetSyncExtra(table, id)
	if err != nil || text == "" {
		return NewObj(), err
	}
	return ParseObj(text)
}

// adoptKnownExtras moves fields kept unread by an older version that this
// one knows into their columns, so the row does not upload without them.
// Writing them is not an edit (updated_at stays).
func adoptKnownExtras(st *store.Store) error {
	kept, err := st.SyncExtras()
	if err != nil {
		return err
	}
	for _, r := range kept {
		cols := store.SyncColumns(r.Tbl)
		if cols == nil {
			continue
		}
		extra, err := ParseObj(r.Fields)
		if err != nil {
			return fmt.Errorf("sync_extra %s/%s: %w", r.Tbl, r.ID, err)
		}
		values, err := fromWire(r.Tbl, extra)
		if err != nil {
			return err
		}
		set := store.Row{}
		for _, c := range cols {
			if extra.Has(c) {
				set[c] = values[c]
			}
		}
		// A trail kept by a version that did not know trails says nothing
		// about the row as it is now.
		if len(set) == 0 && !extra.Has(trailField) && !extra.Has(sumField) {
			continue
		}
		if err := st.UpdateRowColumns(r.Tbl, r.ID, set); err != nil {
			return err
		}
		if err := setExtra(st, r.Tbl, r.ID, extraOf(r.Tbl, extra)); err != nil {
			return err
		}
	}
	return nil
}

// conflictCopy saves the losing side of a note conflict as a new, ordinary
// note.
func conflictCopy(st *store.Store, note any, now int64, newID func() string) error {
	title := rowValue(note, "title")
	var label string
	if truthy(title) {
		label = jsString(title)
	} else if rowValue(note, "kind") == "journal" {
		label = jsString(rowValue(note, "journal_date")) + " 的日记"
	} else {
		label = "无标题"
	}
	cp := store.Row{}
	for _, c := range store.SyncColumns("notes") {
		cp[c] = rowValue(note, c)
	}
	cp["id"] = newID()
	cp["kind"] = "note"
	cp["journal_date"] = nil
	cp["title"] = label + "（冲突副本）"
	cp["pinned"] = int64(0)
	cp["created_at"] = now
	cp["updated_at"] = now
	cp["deleted_at"] = nil
	return upsert(st, "notes", cp)
}

// baseOf is a remote updated_at as the integer sync_state keeps.
func baseOf(f float64) int64 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int64(f)
}

// Run syncs once (engine.ts runSync).
func Run(ctx context.Context, st *store.Store, remote Remote, opts Options) (Result, error) {
	res := Result{Changed: []string{}, ChangedNotes: []string{}}
	conc := opts.Concurrency
	if conc <= 0 {
		conc = 6
	}
	now := opts.Now
	if now == nil {
		now = func() int64 { return time.Now().UnixMilli() }
	}
	newID := opts.NewID
	if newID == nil {
		newID = store.NewID
	}
	var mu sync.Mutex // guards res, state and purged
	changed := func(table, id string) {
		res.Changed = append(res.Changed, id)
		if table == "notes" {
			res.ChangedNotes = append(res.ChangedNotes, id)
		}
	}

	listing, err := remote.List(ctx)
	if err != nil {
		return res, err
	}
	remoteID := opts.RemoteID + "#" + listing.ID

	// A different remote means the stored ETags and bases mean nothing.
	if meta, ok, err := st.GetMeta("sync_remote"); err != nil {
		return res, err
	} else if !ok || meta != remoteID {
		if err := st.ClearSyncState(); err != nil {
			return res, err
		}
		if err := st.SetMeta("sync_remote", remoteID); err != nil {
			return res, err
		}
	}

	type listed struct{ tbl, id, etag string }
	var objs []listed
	for _, o := range listing.Objects {
		if m := keyRE.FindStringSubmatch(o.Key); m != nil {
			objs = append(objs, listed{m[1], m[2], o.ETag})
		}
	}

	states, err := st.SyncStates()
	if err != nil {
		return res, err
	}
	state := map[string]rowState{}
	var stateOrder []string // Map insertion order, for step 3a
	for _, s := range states {
		k := s.Tbl + "/" + s.ID
		if _, ok := state[k]; !ok {
			stateOrder = append(stateOrder, k)
		}
		state[k] = rowState{s.Etag, s.Base, decodeTrail(s.Trail)}
	}
	purgedRows, err := st.PurgedRows()
	if err != nil {
		return res, err
	}
	purged := map[string]bool{}
	for _, p := range purgedRows {
		purged[p.Tbl+"/"+p.ID] = true
	}
	if err := adoptKnownExtras(st); err != nil {
		return res, err
	}

	// 1. Pull.
	var toPull []listed
	for _, o := range objs {
		if s, ok := state[o.tbl+"/"+o.id]; !ok || s.etag != o.etag {
			toPull = append(toPull, o)
		}
	}
	done, total := 0, len(toPull)
	err = pool(toPull, conc, func(o listed) error {
		k := o.tbl + "/" + o.id
		body, etag, err := remote.Get(ctx, KeyOf(o.tbl, o.id))
		if err != nil {
			return err
		}
		if etag == "" {
			etag = o.etag
		}
		remoteRow, err := ParseObj(body)
		if err != nil {
			return fmt.Errorf("%s: %w", KeyOf(o.tbl, o.id), err)
		}
		local, err := st.GetRow(o.tbl, o.id)
		if err != nil {
			return err
		}
		mu.Lock()
		s, hasBase := state[k]
		mu.Unlock()
		rUpdated := toNumber(rowValue(remoteRow, "updated_at"))

		switch {
		case local == nil:
			// Edited elsewhere after we purged it: the edit wins, cancel the purge.
			mu.Lock()
			wasPurged := purged[k]
			delete(purged, k)
			mu.Unlock()
			if wasPurged {
				if err := st.DeletePurged(o.tbl, o.id); err != nil {
					return err
				}
			}
			if err := upsert(st, o.tbl, remoteRow); err != nil {
				return err
			}
			mu.Lock()
			res.Pulled++
			changed(o.tbl, o.id)
			mu.Unlock()
		case same(o.tbl, local, remoteRow):
			// Nothing to do; just remember the ETag.
		default:
			lUpdated := toNumber(local["updated_at"])
			// Unsent here, or written over what this device last synced by
			// someone who had not seen it: changed on both sides.
			localDirty := !hasBase || lUpdated > float64(s.base) || unseen(remoteRow, s)
			if !localDirty {
				if err := upsert(st, o.tbl, remoteRow); err != nil {
					return err
				}
				mu.Lock()
				res.Pulled++
				changed(o.tbl, o.id)
				mu.Unlock()
				break
			}
			mu.Lock()
			res.Conflicts++
			mu.Unlock()
			if rUpdated >= lUpdated {
				if o.tbl == "notes" && !truthy(local["deleted_at"]) && truthy(local["plain"]) {
					if err := conflictCopy(st, local, now(), newID); err != nil {
						return err
					}
				}
				if err := upsert(st, o.tbl, remoteRow); err != nil {
					return err
				}
				mu.Lock()
				res.Pulled++
				changed(o.tbl, o.id)
				mu.Unlock()
			} else if o.tbl == "notes" && !truthy(rowValue(remoteRow, "deleted_at")) && truthy(rowValue(remoteRow, "plain")) {
				// Local wins and uploads below; keep the remote text as a copy.
				if err := conflictCopy(st, remoteRow, now(), newID); err != nil {
					return err
				}
			}
		}
		if err := setExtra(st, o.tbl, o.id, extraOf(o.tbl, remoteRow)); err != nil {
			return err
		}
		// Base is what the remote holds now: a newer local row still uploads.
		ns := rowState{etag, baseOf(rUpdated), trailIn(remoteRow)}
		if err := st.SetSyncState(store.SyncState{Tbl: o.tbl, ID: o.id, Etag: ns.etag, Base: ns.base, Trail: encodeTrail(ns.trail)}); err != nil {
			return err
		}
		mu.Lock()
		if _, ok := state[k]; !ok {
			stateOrder = append(stateOrder, k)
		}
		state[k] = ns
		done++
		d := done
		mu.Unlock()
		if opts.OnProgress != nil {
			opts.OnProgress(d, total)
		}
		return nil
	})
	if err != nil {
		return res, err
	}

	// 3a. Objects gone remotely were purged on another device.
	present := map[string]bool{}
	for _, o := range objs {
		present[o.tbl+"/"+o.id] = true
	}
	for _, k := range stateOrder {
		if present[k] {
			continue
		}
		tbl, id, _ := strings.Cut(k, "/")
		if store.SyncColumns(tbl) == nil {
			// A table this version does not sync: forget the state only.
			if err := st.DeleteSyncState(tbl, id); err != nil {
				return res, err
			}
			continue
		}
		if err := st.DeleteRow(tbl, id); err != nil {
			return res, err
		}
		res.Deleted++
		changed(tbl, id)
	}

	// 2. Push.
	for _, t := range store.SyncTables {
		tbl := t.Name
		dirty, err := st.DirtyRows(tbl)
		if err != nil {
			return res, err
		}
		size := conc
		if tbl == "media" {
			size = 2
		}
		err = pool(dirty, size, func(row store.Row) error {
			id, _ := row["id"].(string)
			if tbl == "media" {
				file, _ := row["file"].(string)
				// The file goes up before the row that points at it, and away
				// with the row's tombstone.
				if truthy(row["deleted_at"]) {
					if err := remote.DeleteFile(ctx, file); err != nil {
						return err
					}
				} else if !truthy(row["synced"]) {
					if err := remote.PushFile(ctx, file); err != nil {
						return err
					}
				}
			}
			extra, err := keptExtra(st, tbl, id)
			if err != nil {
				return err
			}
			body := toWire(tbl, row)
			for _, k := range extraOf(tbl, extra).Keys() {
				v, _ := extra.Get(k)
				body.Set(k, v)
			}
			mu.Lock()
			s, synced := state[tbl+"/"+id]
			mu.Unlock()
			trail, err := sign(body, s, synced)
			if err != nil {
				return err
			}
			etag, err := remote.Put(ctx, KeyOf(tbl, id), Stringify(body))
			if err != nil {
				return err
			}
			if err := st.SetSyncState(store.SyncState{Tbl: tbl, ID: id, Etag: etag, Base: baseOf(toNumber(row["updated_at"])), Trail: encodeTrail(trail)}); err != nil {
				return err
			}
			mu.Lock()
			res.Pushed++
			p := res.Pushed
			mu.Unlock()
			if opts.OnPushed != nil {
				opts.OnPushed(p)
			}
			return nil
		})
		if err != nil {
			return res, err
		}
	}

	// 3b. Purged locally: delete their objects.
	purgedNow, err := st.PurgedRows()
	if err != nil {
		return res, err
	}
	err = pool(purgedNow, conc, func(p store.TableID) error {
		if err := remote.Delete(ctx, KeyOf(p.Tbl, p.ID)); err != nil {
			return err
		}
		if err := st.ForgetPurged(p.Tbl, p.ID); err != nil {
			return err
		}
		mu.Lock()
		res.Deleted++
		mu.Unlock()
		return nil
	})
	if err != nil {
		return res, err
	}

	if err := st.SetMeta("last_sync_at", strconv.FormatInt(now(), 10)); err != nil {
		return res, err
	}
	return res, nil
}

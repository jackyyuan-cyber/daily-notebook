//go:build verify

package syncer

// A bounded, exhaustive check of the promise in engine.go's package comment:
// "no writing is ever lost". It runs the real engine (Run) on real stores
// against the in-memory remote, once for every order in which the devices'
// remote calls and their users' edits can happen, within the bounds below.
//
// How to run it and read its result:
// .claude/skills/verify-sync-no-lost-writing/SKILL.md
//
// The property (NoWritingLost): once every device has synced until nothing
// moves, each text somebody typed into the note is on every device, as the
// note or as a conflict copy, unless a user saw that text and typed over it.
//
// What is one step. Devices share nothing but the remote, so a device's work
// between two of its remote calls cannot be seen by another device. A step
// is therefore one remote call (List, Get, Put, Delete) and the engine's
// local work up to its next remote call. A user's edit lands between two
// such steps of their own device, never inside one.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	vNote = "n1"
	vGap  = int64(1) << 20 // room between two chosen clock readings
)

// vBounds is how much one exploration covers.
type vBounds struct {
	devices int
	edits   int // edits in all, by any device
	syncs   int // sync runs per device before the final settling
	// overlap lets two devices sync at once; without it a sync finishes
	// before another device's starts.
	overlap bool
	// contentEtags makes an object's ETag depend on its bytes only (COS
	// without encryption); otherwise every upload gets a new one (encrypted).
	contentEtags bool
}

// vOp is a remote call the engine is about to make.
type vOp struct{ kind, key string }

// vAct is one step of the schedule: a device's user may type first, then the
// device makes its next remote call (starting a sync when none runs).
type vAct struct {
	dev   int
	edit  bool
	now   int64 // the device's clock at the edit
	start bool  // start a sync: its first call is List
	last  bool  // after the device's last sync: an edit or nothing
	op    vOp
}

// independent reports whether two steps give the same result in either
// order, so only one order needs checking: different devices, remote calls
// that do not touch the same object, and at most one edit (edits share the
// edit budget and the set of clock readings to choose from).
func independent(a, b vAct) bool {
	if a.dev == b.dev || a.last || b.last || (a.edit && b.edit) {
		return false
	}
	read := func(o vOp) bool { return o.kind == "list" || o.kind == "get" }
	switch {
	case read(a.op) && read(b.op):
		return true
	case a.op.kind == "list" || b.op.kind == "list":
		return false // a listing sees every upload
	}
	return a.op.key != b.op.key
}

type vRun struct {
	ask    chan vOp      // the engine announces its next remote call
	ok     chan struct{} // the schedule lets it happen
	done   chan error
	next   vOp
	listed map[string]string // ETags this run's List saw
}

type vDev struct {
	w         *vWorld
	name      string
	d         *device
	syncsLeft int
	lastNow   int64 // the last clock reading this device used
	nEdits    int
	nCopies   int
	run       *vRun
}

type vWorld struct {
	b         vBounds
	remote    *memRemote
	devs      []*vDev
	editsLeft int
	final     int             // devices that had their turn after the last sync
	stamps    []int64         // every updated_at an edit produced, sorted
	written   []string        // every text typed, oldest first
	replaced  map[string]bool // texts a user saw and typed over
	tracing   bool            // write each step down (only when a schedule is shown)
	trace     []string
	blind     int // uploads that replaced an object the uploader never saw
	quit      chan struct{}
	start     *vStart
}

// vStart is the starting point as the engine left it, to put back before
// each schedule.
type vStart struct {
	notes, states, meta [][]map[string]any // per device
	keys                []string
	objects             map[string]memObject
	n                   int
}

var errAbandoned = errors.New("verify: schedule abandoned")

func newWorld(t *testing.T, b vBounds) *vWorld {
	w := &vWorld{b: b}
	for i := 0; i < b.devices; i++ {
		w.devs = append(w.devs, &vDev{w: w, name: string(rune('A' + i)), d: newDevice(t)})
	}
	return w
}

// abandon stops syncs that are waiting for their turn.
func (w *vWorld) abandon() {
	if w.quit == nil {
		return
	}
	close(w.quit)
	for _, d := range w.devs {
		if d.run != nil {
			<-d.run.done
			d.run = nil
		}
	}
	w.quit = nil
}

// reset is the starting point of every schedule: one note reading "base",
// on every device and the remote, fully synced. The engine makes it once
// (the first device uploads, the others download); after that the rows it
// left are put back.
func (w *vWorld) reset(syncs []int) {
	w.abandon()
	w.remote = &memRemote{id: "verify", objects: map[string]memObject{}, files: map[string]bool{}, hashEtags: w.b.contentEtags}
	w.quit = make(chan struct{})
	w.editsLeft = w.b.edits
	w.final = 0
	w.stamps = []int64{vGap}
	w.written = []string{"base"}
	w.replaced = map[string]bool{}
	w.trace = nil
	w.blind = 0
	for i, d := range w.devs {
		d.syncsLeft, d.lastNow, d.nEdits, d.nCopies, d.run = syncs[i], 0, 0, 0, nil
		for _, tbl := range []string{"notes", "sync_state", "sync_extra", "sync_purged"} {
			d.d.exec(`DELETE FROM ` + tbl)
		}
		d.d.exec(`DELETE FROM meta WHERE key IN ('sync_remote', 'last_sync_at')`)
	}
	if st := w.start; st != nil {
		for i, d := range w.devs {
			d.load("notes", st.notes[i])
			d.load("sync_state", st.states[i])
			d.load("meta", st.meta[i])
		}
		w.remote.keys = slices.Clone(st.keys)
		for k, o := range st.objects {
			w.remote.objects[k] = o
		}
		w.remote.n = st.n
		return
	}
	addNote(w.devs[0].d, vNote, "Plan", "base", vGap, "", nil)
	st := &vStart{objects: map[string]memObject{}}
	for _, d := range w.devs {
		if _, err := d.whole(); err != nil {
			panic(fmt.Sprintf("verify: first sync: %v", err))
		}
	}
	for _, d := range w.devs {
		st.notes = append(st.notes, d.d.query(`SELECT * FROM notes`))
		st.states = append(st.states, d.d.query(`SELECT * FROM sync_state`))
		st.meta = append(st.meta, d.d.query(`SELECT * FROM meta WHERE key IN ('sync_remote', 'last_sync_at')`))
	}
	st.keys = slices.Clone(w.remote.keys)
	for k, o := range w.remote.objects {
		st.objects[k] = o
	}
	st.n = w.remote.n
	w.start = st
}

// load puts rows back as they were read.
func (d *vDev) load(table string, rows []map[string]any) {
	for _, r := range rows {
		cols := make([]string, 0, len(r))
		for c := range r {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		args := make([]any, len(cols))
		for i, c := range cols {
			args[i] = r[c]
		}
		d.d.exec(`INSERT INTO `+table+`(`+strings.Join(cols, ", ")+`) VALUES (`+strings.TrimSuffix(strings.Repeat("?, ", len(cols)), ", ")+`)`, args...)
	}
}

func (d *vDev) options() Options {
	return Options{
		RemoteID:    "r1",
		Concurrency: 1,
		Now:         func() int64 { return d.lastNow + 1 },
		NewID:       func() string { d.nCopies++; return fmt.Sprintf("copy-%s%d", d.name, d.nCopies) },
	}
}

// whole runs one sync from start to finish with nothing in between.
func (d *vDev) whole() (Result, error) {
	return Run(context.Background(), d.d.st, d.w.remote, d.options())
}

// row is the note on this device: its text and updated_at.
func (d *vDev) row() (plain string, updated int64, ok bool) {
	rows := d.d.query(`SELECT plain, updated_at FROM notes WHERE id = ?`, vNote)
	if len(rows) == 0 {
		return "", 0, false
	}
	plain, _ = rows[0]["plain"].(string)
	updated, _ = rows[0]["updated_at"].(int64)
	return plain, updated, true
}

// texts are the texts of the live notes on this device.
func (d *vDev) texts() (note string, copies []string) {
	for _, r := range d.d.query(`SELECT id, plain FROM notes WHERE deleted_at IS NULL ORDER BY id`) {
		p, _ := r["plain"].(string)
		if r["id"] == vNote {
			note = p
		} else {
			copies = append(copies, p)
		}
	}
	return note, copies
}

func (d *vDev) holds() string {
	note, copies := d.texts()
	s := fmt.Sprintf("the note reads %q", note)
	if len(copies) > 0 {
		s += fmt.Sprintf(", conflict copies %q", copies)
	}
	return s
}

// clocks are the clock readings worth trying for this device's next edit:
// one for each way the edit's updated_at can compare with those of every
// earlier edit (below, equal, between, above), and one where the clock is
// behind the row, which the store's clock trigger moves to updated_at + 1.
// A device's clock only moves forward.
func (w *vWorld) clocks(d *vDev) []int64 {
	_, old, ok := d.row()
	if !ok {
		return nil
	}
	var nows []int64
	if d.lastNow < old {
		nows = append(nows, d.lastNow+1) // behind the row
	}
	prev := max(old, d.lastNow)
	for _, s := range w.stamps {
		if s <= prev {
			continue
		}
		if s-prev >= 2 {
			nows = append(nows, prev+(s-prev)/2)
		}
		nows = append(nows, s)
		prev = s
	}
	return append(nows, prev+vGap)
}

// typeOver is a user's edit: what SaveNoteContent runs (store/notes.go),
// with the clock reading the schedule chose.
func (w *vWorld) typeOver(d *vDev, now int64) {
	seen, _, _ := d.row()
	d.nEdits++
	text := fmt.Sprintf("%s%d", d.name, d.nEdits)
	d.d.exec(`UPDATE notes SET content = ?, plain = ?, tags = '', open_tasks = '[]', thumb = NULL, image_count = 0, updated_at = ? WHERE id = ?`,
		text, text, now, vNote)
	_, stamp, _ := d.row()
	d.lastNow = now
	w.editsLeft--
	w.replaced[seen] = true
	w.written = append(w.written, text)
	if i, found := slices.BinarySearch(w.stamps, stamp); !found {
		w.stamps = slices.Insert(w.stamps, i, stamp)
	}
	if w.tracing {
		w.trace = append(w.trace, fmt.Sprintf("%s's user types over %q: the note reads %q (updated_at %d)", d.name, seen, text, stamp))
	}
}

// vRemote is the remote as one running sync sees it: each call waits for
// its turn in the schedule.
type vRemote struct {
	d   *vDev
	run *vRun
}

func (g vRemote) turn(op vOp) error {
	select {
	case g.run.ask <- op:
	case <-g.d.w.quit:
		return errAbandoned
	}
	select {
	case <-g.run.ok:
		return nil
	case <-g.d.w.quit:
		return errAbandoned
	}
}

func (w *vWorld) say(format string, args ...any) {
	if w.tracing {
		w.trace = append(w.trace, fmt.Sprintf(format, args...))
	}
}

func plainOf(body string) string {
	o, err := ParseObj(body)
	if err != nil {
		return "?"
	}
	v, _ := o.Get("plain")
	return jsString(v)
}

func (g vRemote) List(ctx context.Context) (Listing, error) {
	if err := g.turn(vOp{"list", ""}); err != nil {
		return Listing{}, err
	}
	l, err := g.d.w.remote.List(ctx)
	var seen []string
	for _, o := range l.Objects {
		g.run.listed[o.Key] = o.ETag
		seen = append(seen, o.Key+" at "+o.ETag)
	}
	g.d.w.say("%s starts a sync and lists the remote: %s", g.d.name, strings.Join(seen, ", "))
	return l, err
}

func (g vRemote) Get(ctx context.Context, key string) (string, string, error) {
	if err := g.turn(vOp{"get", key}); err != nil {
		return "", "", err
	}
	body, etag, err := g.d.w.remote.Get(ctx, key)
	if g.d.w.tracing {
		g.d.w.say("%s's sync downloads %s: %q", g.d.name, key, plainOf(body))
	}
	return body, etag, err
}

func (g vRemote) Put(ctx context.Context, key, body string) (string, error) {
	if err := g.turn(vOp{"put", key}); err != nil {
		return "", err
	}
	w := g.d.w
	over := ""
	if cur, ok := w.remote.objects[key]; ok {
		if etag, listed := g.run.listed[key]; !listed || etag != cur.etag {
			w.blind++
			if w.tracing {
				over = fmt.Sprintf(", replacing %q, an upload made after %s listed", plainOf(cur.body), g.d.name)
			}
		}
	}
	if w.tracing {
		w.say("%s's sync uploads %s: %q%s", g.d.name, key, plainOf(body), over)
	}
	return w.remote.Put(ctx, key, body)
}

func (g vRemote) Delete(ctx context.Context, key string) error {
	if err := g.turn(vOp{"delete", key}); err != nil {
		return err
	}
	g.d.w.say("%s's sync deletes %s", g.d.name, key)
	return g.d.w.remote.Delete(ctx, key)
}

func (g vRemote) PushFile(ctx context.Context, file string) error {
	return g.d.w.remote.PushFile(ctx, file)
}

func (g vRemote) DeleteFile(ctx context.Context, file string) error {
	return g.d.w.remote.DeleteFile(ctx, file)
}

// await waits until the running sync is about to make a remote call, or
// has finished.
func (d *vDev) await() {
	select {
	case op := <-d.run.ask:
		d.run.next = op
	case err := <-d.run.done:
		d.run = nil
		if err != nil {
			d.w.say("%s's sync fails: %v", d.name, err)
		}
	}
}

// step lets the running sync make its next remote call and work on to the
// one after.
func (d *vDev) step() {
	d.run.ok <- struct{}{}
	d.await()
}

func (w *vWorld) do(a vAct) {
	d := w.devs[a.dev]
	if a.edit {
		w.typeOver(d, a.now)
	}
	before := ""
	if w.tracing {
		before = d.holds()
	}
	switch {
	case a.last:
		w.final++
	case a.start:
		d.syncsLeft--
		d.run = &vRun{ask: make(chan vOp), ok: make(chan struct{}), done: make(chan error, 1), listed: map[string]string{}}
		run := d.run
		go func() {
			_, err := Run(context.Background(), d.d.st, vRemote{d, run}, d.options())
			run.done <- err
		}()
		d.await()
		d.step()
	default:
		if d.run == nil || d.run.next != a.op {
			panic(fmt.Sprintf("verify: the schedule does not replay: %s expected %v", d.name, a.op))
		}
		d.step()
	}
	if w.tracing {
		if after := d.holds(); after != before {
			w.say("    on %s %s", d.name, after)
		}
	}
}

// enabled are the steps that can come next. None means the schedule is over.
func (w *vWorld) enabled() []vAct {
	var acts []vAct
	busy := false
	for _, d := range w.devs {
		busy = busy || d.run != nil
	}
	for i, d := range w.devs {
		var a vAct
		switch {
		case d.run != nil:
			a = vAct{dev: i, op: d.run.next}
		case d.syncsLeft > 0 && (w.b.overlap || !busy):
			a = vAct{dev: i, start: true, op: vOp{"list", ""}}
		default:
			continue
		}
		acts = append(acts, a)
		if w.editsLeft > 0 {
			for _, now := range w.clocks(d) {
				e := a
				e.edit, e.now = true, now
				acts = append(acts, e)
			}
		}
	}
	if len(acts) > 0 || w.editsLeft == 0 || w.final >= len(w.devs) {
		return acts
	}
	// Every sync has run: each device in turn may be typed in once more.
	// (An edit after a device's last sync cannot be seen by the others, so
	// when exactly it happens does not matter.)
	acts = append(acts, vAct{dev: w.final, last: true})
	for _, now := range w.clocks(w.devs[w.final]) {
		acts = append(acts, vAct{dev: w.final, last: true, edit: true, now: now})
	}
	return acts
}

// vBad is a schedule that broke the property.
type vBad struct {
	steps int
	trace []string
	what  []string
	blind int
}

// vJob is a part of the exploration: every schedule that starts with
// prefix, less those sleep rules out.
type vJob struct{ prefix, sleep []vAct }

type vCheck struct {
	w       *vWorld
	syncs   []int
	nosleep bool
	ran     int // schedules run to the end
	lost    int // schedules that lost writing
	unseen  int // of those, schedules with no upload over an unseen one
	worst   *vBad
	other   *vBad // the shortest with no upload over an unseen one
}

// settle syncs every device in turn until a whole round moves nothing.
func (w *vWorld) settle() error {
	for round := 0; round < 12; round++ {
		moved := false
		for _, d := range w.devs {
			r, err := d.whole()
			if err != nil {
				return fmt.Errorf("%s's sync fails: %w", d.name, err)
			}
			moved = moved || r.Pulled+r.Pushed+r.Deleted+r.Conflicts > 0
		}
		if !moved {
			return nil
		}
	}
	return errors.New("the devices never settle: after 12 rounds a sync still moves rows")
}

// broken settles the devices and says how the property is broken, if it is.
func (w *vWorld) broken() []string {
	var what []string
	if err := w.settle(); err != nil {
		what = append(what, err.Error())
	}
	for _, text := range w.written {
		if w.replaced[text] {
			continue
		}
		for _, d := range w.devs {
			note, copies := d.texts()
			if note != text && !slices.Contains(copies, text) {
				what = append(what, fmt.Sprintf("%q is not on %s", text, d.name))
			}
		}
	}
	return what
}

// finish checks the property at the end of a schedule.
func (c *vCheck) finish(prefix []vAct) {
	w := c.w
	c.ran++
	if len(w.broken()) == 0 {
		return
	}
	c.lost++
	blind := w.blind
	if blind == 0 {
		c.unseen++
	}
	steps := 0 // lines the schedule prints: an edit and a remote call each
	for _, a := range prefix {
		if a.edit {
			steps++
		}
		if !a.last {
			steps++
		}
	}
	worst := c.worst == nil || steps < c.worst.steps
	other := blind == 0 && (c.other == nil || steps < c.other.steps)
	if !worst && !other {
		return
	}
	// Run it again, writing each step down.
	w.tracing = true
	c.replay(prefix)
	bad := &vBad{steps: steps, trace: w.trace, blind: blind}
	w.trace = nil
	bad.what = w.broken()
	w.tracing = false
	bad.trace = append(bad.trace, "every device syncs in turn until nothing moves")
	for _, d := range w.devs {
		bad.trace = append(bad.trace, fmt.Sprintf("    on %s %s", d.name, d.holds()))
	}
	if worst {
		c.worst = bad
	}
	if other {
		c.other = bad
	}
}

func (c *vCheck) replay(prefix []vAct) {
	c.w.reset(c.syncs)
	for _, a := range prefix {
		c.w.do(a)
	}
}

// asleep is the sleep set after step a: the steps already tried from here
// (and those asleep before) that a does not interfere with. A schedule that
// takes one of them next is a reordering of one already run.
func (c *vCheck) asleep(a vAct, sleep, done []vAct) []vAct {
	if !c.w.b.overlap || c.nosleep {
		return nil
	}
	var next []vAct
	for _, s := range sleep {
		if independent(a, s) {
			next = append(next, s)
		}
	}
	for _, s := range done {
		if independent(a, s) {
			next = append(next, s)
		}
	}
	return next
}

// explore runs every schedule that starts with prefix, where the world
// stands.
func (c *vCheck) explore(prefix, sleep []vAct) {
	acts := c.w.enabled()
	if len(acts) == 0 {
		c.finish(prefix)
		return
	}
	var done []vAct
	here := true // the world stands at prefix
	for _, a := range acts {
		if slices.Contains(sleep, a) {
			continue
		}
		if !here {
			c.replay(prefix)
		}
		here = false
		c.w.do(a)
		c.explore(append(slices.Clip(prefix), a), c.asleep(a, sleep, done))
		done = append(done, a)
	}
}

// split cuts the exploration into jobs that can run side by side: the
// schedules below each step sequence of the given length.
func (c *vCheck) split(depth int) []vJob {
	jobs := []vJob{{}}
	for ; depth > 0; depth-- {
		var next []vJob
		for _, j := range jobs {
			c.replay(j.prefix)
			acts := c.w.enabled()
			if len(acts) == 0 {
				next = append(next, j)
				continue
			}
			var done []vAct
			for _, a := range acts {
				if slices.Contains(j.sleep, a) {
					continue
				}
				next = append(next, vJob{append(slices.Clip(j.prefix), a), c.asleep(a, j.sleep, done)})
				done = append(done, a)
			}
		}
		jobs = next
	}
	return jobs
}

// add folds another check's result in; called in job order, so the
// schedule shown is the same on every run.
func (c *vCheck) add(o *vCheck) {
	c.ran += o.ran
	c.lost += o.lost
	c.unseen += o.unseen
	if o.worst != nil && (c.worst == nil || o.worst.steps < c.worst.steps) {
		c.worst = o.worst
	}
	if o.other != nil && (c.other == nil || o.other.steps < c.other.steps) {
		c.other = o.other
	}
}

func (b *vBad) print(title string) {
	fmt.Printf("verify-sync: %s\n", title)
	n := 0
	for _, line := range b.trace {
		if strings.HasPrefix(line, "    ") {
			fmt.Printf("verify-sync:    %s\n", line)
			continue
		}
		n++
		fmt.Printf("verify-sync:   %2d. %s\n", n, line)
	}
	fmt.Printf("verify-sync:   lost: %s\n", strings.Join(b.what, "; "))
}

func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n >= 0 {
		return n
	}
	return def
}

// budgets is every way to give each device 0..max sync runs.
func budgets(devices, most int) [][]int {
	out := [][]int{{}}
	for i := 0; i < devices; i++ {
		var next [][]int
		for _, b := range out {
			for n := 0; n <= most; n++ {
				next = append(next, append(slices.Clone(b), n))
			}
		}
		out = next
	}
	return out
}

// TestVerifyNoWritingLost prints one VERDICT line per scope:
//
//	PASS                the property holds in every schedule
//	FAIL-OVERWRITE      writing is lost, always after a device uploaded over
//	                    an object another device changed since it listed
//	FAIL                writing is lost some other way
func TestVerifyNoWritingLost(t *testing.T) {
	devices := envInt("VERIFY_DEVICES", 2)
	edits := envInt("VERIFY_EDITS", 3)
	syncs := envInt("VERIFY_SYNCS", 2)
	fmt.Printf("verify-sync: NoWritingLost: %d devices, 1 note, up to %d edits, up to %d syncs per device, any clocks\n", devices, edits, syncs)
	for _, scope := range []struct {
		name    string
		overlap bool
	}{{"one-at-a-time", false}, {"overlapping", true}} {
		t.Run(scope.name, func(t *testing.T) {
			began := time.Now()
			nosleep := os.Getenv("VERIFY_NOSLEEP") != ""
			// The work: each ETag kind, each way to hand out sync runs,
			// cut into jobs for every core.
			type work struct {
				b     vBounds
				syncs []int
				job   vJob
				res   *vCheck
			}
			var works []*work
			for _, content := range []bool{false, true} {
				b := vBounds{devices: devices, edits: edits, syncs: syncs, overlap: scope.overlap, contentEtags: content}
				w := newWorld(t, b)
				for _, syncs := range budgets(devices, syncs) {
					c := &vCheck{w: w, syncs: syncs, nosleep: nosleep}
					for _, j := range c.split(2) {
						works = append(works, &work{b: b, syncs: syncs, job: j})
					}
				}
				w.abandon()
			}
			var wg sync.WaitGroup
			var mu sync.Mutex
			next := 0
			for range runtime.GOMAXPROCS(0) {
				worlds := map[bool]*vWorld{}
				for _, content := range []bool{false, true} {
					worlds[content] = newWorld(t, vBounds{devices: devices, edits: edits, syncs: syncs, overlap: scope.overlap, contentEtags: content})
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					for {
						mu.Lock()
						if next >= len(works) {
							mu.Unlock()
							break
						}
						wk := works[next]
						next++
						mu.Unlock()
						c := &vCheck{w: worlds[wk.b.contentEtags], syncs: wk.syncs, nosleep: nosleep}
						c.replay(wk.job.prefix)
						c.explore(wk.job.prefix, wk.job.sleep)
						wk.res = c
					}
					for _, w := range worlds {
						w.abandon()
					}
				}()
			}
			wg.Wait()
			total := &vCheck{}
			for _, wk := range works {
				total.add(wk.res)
			}
			fmt.Printf("verify-sync: %s: %d schedules checked, %d lose writing (%d of them with no upload over an unseen object), %s\n",
				scope.name, total.ran, total.lost, total.unseen, time.Since(began).Round(time.Millisecond))
			switch {
			case total.lost == 0:
				fmt.Printf("verify-sync: VERDICT %s PASS\n", scope.name)
			case total.unseen == 0:
				total.worst.print("shortest schedule that loses writing:")
				fmt.Printf("verify-sync: VERDICT %s FAIL-OVERWRITE\n", scope.name)
				t.Errorf("%d of %d schedules lose writing, each after an upload over an unseen object", total.lost, total.ran)
			default:
				total.other.print("shortest schedule that loses writing with no upload over an unseen object:")
				fmt.Printf("verify-sync: VERDICT %s FAIL\n", scope.name)
				t.Errorf("%d of %d schedules lose writing, %d with no upload over an unseen object", total.lost, total.ran, total.unseen)
			}
		})
	}
}

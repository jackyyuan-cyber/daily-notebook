package gui

import "sync"

// turns has an App with no window, a test's, build its frames and run its
// updates one at a time, as the main thread does for an App with one: an
// update from a goroutine ran while a frame read what it wrote, and the
// frame found a question half made.
//
// An update that comes while a frame is built, or while another runs, waits
// for that to end and runs right after it, where it was running: the frame
// and the update may ask for one themselves, as a click's handler does.
type turns struct {
	mu      sync.Mutex
	free    *sync.Cond // told when nothing runs
	busy    bool
	waiting []func()
}

// update runs fn now, or after what is running.
func (t *turns) update(fn func()) {
	t.mu.Lock()
	if t.busy {
		t.waiting = append(t.waiting, fn)
		t.mu.Unlock()
		return
	}
	t.busy = true
	t.mu.Unlock()
	defer t.end()
	fn()
}

// begin waits for the update that is running and takes the turn, for a
// frame; end gives it back.
func (t *turns) begin() {
	t.mu.Lock()
	if t.free == nil {
		t.free = sync.NewCond(&t.mu)
	}
	for t.busy {
		t.free.Wait()
	}
	t.busy = true
	t.mu.Unlock()
}

// end runs the updates that waited, gives the turn back, and reports
// whether there were any.
func (t *turns) end() (ran bool) {
	for {
		t.mu.Lock()
		if len(t.waiting) == 0 {
			t.busy = false
			if t.free != nil {
				t.free.Broadcast()
			}
			t.mu.Unlock()
			return ran
		}
		fn := t.waiting[0]
		t.waiting = t.waiting[1:]
		t.mu.Unlock()
		fn()
		ran = true
	}
}

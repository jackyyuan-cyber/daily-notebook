package store

import (
	"crypto/rand"
	"strconv"
	"strings"
	"time"
)

// NewID returns a sortable, collision-resistant id: the time in base 36
// padded to 9 characters, then 12 random base-36 characters (lib/id.ts).
func NewID() string { return newIDAt(time.Now()) }

func newIDAt(t time.Time) string {
	ts := strconv.FormatInt(t.UnixMilli(), 36)
	if len(ts) < 9 {
		ts = strings.Repeat("0", 9-len(ts)) + ts
	}
	var b [8]byte
	_, _ = rand.Read(b[:])
	var r strings.Builder
	for _, x := range b {
		s := strconv.FormatInt(int64(x), 36)
		if len(s) < 2 {
			s = "0" + s
		}
		r.WriteString(s)
	}
	return ts + r.String()[:12]
}

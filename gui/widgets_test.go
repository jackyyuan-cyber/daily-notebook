package gui

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestPopMotion: in every layout a folder's menu comes in from a little
// above and smaller and settles, and after Escape it goes out over a few
// frames rather than at once.
func TestPopMotion(t *testing.T) {
	diff := func(x, y *image.RGBA, r ui.Rect) int {
		n := 0
		for py := int(r.Y); py < int(r.Y+r.H); py++ {
			for px := int(r.X); px < int(r.X+r.W); px++ {
				if x.RGBAAt(px, py) != y.RGBAAt(px, py) {
					n++
				}
			}
		}
		return n
	}
	copyOf := func(tt *ui.Tester) *image.RGBA {
		img := image.NewRGBA(tt.Image().Bounds())
		copy(img.Pix, tt.Image().Pix)
		return img
	}
	a := newTestApp(t, "light")
	seedNotes(t, a)
	a.ShowNotes("", "")
	tt := newTester(a)
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	if err := tt.RightClick("工作"); err != nil {
		t.Fatalf("%v", err)
	}
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	snapshot(t, tt, "pop-mid")
	mid, ok := tt.Find("新建子文件夹")
	if !ok {
		t.Fatalf("no menu")
	}
	tt.Advance(time.Second)
	tt.Frame()
	end, _ := tt.Find("新建子文件夹")
	if !(mid.Y < end.Y) {
		t.Errorf("the menu did not come down into place (%v, then %v)", mid.Y, end.Y)
	}
	open := copyOf(tt)
	panel := ui.Rect{X: end.X - 16, Y: end.Y - 40, W: 160, H: 120}

	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	snapshot(t, tt, "pop-exit")
	going := copyOf(tt)
	tt.Advance(time.Second)
	tt.Frame()
	if tt.HasText("新建子文件夹") {
		t.Fatalf("the menu stays after Escape")
	}
	gone := copyOf(tt)
	if diff(going, gone, panel) == 0 || diff(going, open, panel) == 0 {
		t.Errorf("the menu did not fade out (%d px from gone, %d from open)", diff(going, gone, panel), diff(going, open, panel))
	}
}

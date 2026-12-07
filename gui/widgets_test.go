package gui

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestAlertDialog: the alert answers as ui.AlertDialog does (a button's
// index, Escape as dismissed, Enter on the default) and moves as the
// dialogs do: in from a little higher, out fading.
func TestAlertDialog(t *testing.T) {
	open, got := false, -1
	view := func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#ffffff"))
		if r := AlertDialog(c, &open, "断开同步？", "本机和云端的数据都会保留。", "取消", "断开"); r != -1 {
			got = r
		}
	}
	tt := ui.NewTester(view, 800, 600)
	lum := func() int {
		r, g, b, _ := tt.Image().At(40, 40).RGBA()
		return int(r>>8+g>>8+b>>8) / 3
	}
	settle := func() { tt.Frame(); tt.Advance(time.Second); tt.Frame() }
	settle()
	clear := lum()

	open = true
	tt.Frame()
	tt.Advance(40 * time.Millisecond)
	tt.Frame()
	mid, ok := tt.Find("断开")
	if !ok {
		t.Fatal("no alert")
	}
	settle()
	end, _ := tt.Find("断开")
	if !(mid.Y < end.Y) {
		t.Errorf("the alert did not come down into place (%v, then %v)", mid.Y, end.Y)
	}
	dim := lum()

	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	if got != 0 || open {
		t.Errorf("取消: got %d, open %v", got, open)
	}
	tt.Frame()
	tt.Advance(50 * time.Millisecond)
	tt.Frame()
	closing := lum()
	settle()
	if !(dim < closing && closing < lum() && lum() == clear) {
		t.Errorf("brightness clear %d, dimmed %d, closing %d, closed %d", clear, dim, closing, lum())
	}

	open, got = true, -1
	settle()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got != 1 || open {
		t.Errorf("Enter: got %d, open %v", got, open)
	}
	open, got = true, -1
	settle()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got != ui.AlertDismissed || open {
		t.Errorf("Escape: got %d, open %v", got, open)
	}
}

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
	for _, l := range Layouts {
		a := newTestApp(t, l, "light")
		seedNotes(t, a)
		a.ShowNotes("", "")
		tt := newTester(a)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		if err := tt.RightClick("工作"); err != nil {
			t.Fatalf("%s: %v", l, err)
		}
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		snapshot(t, tt, "pop-mid-"+string(l))
		mid, ok := tt.Find("新建子文件夹")
		if !ok {
			t.Fatalf("%s: no menu", l)
		}
		tt.Advance(time.Second)
		tt.Frame()
		end, _ := tt.Find("新建子文件夹")
		if !(mid.Y < end.Y) {
			t.Errorf("%s: the menu did not come down into place (%v, then %v)", l, mid.Y, end.Y)
		}
		open := copyOf(tt)
		panel := ui.Rect{X: end.X - 16, Y: end.Y - 40, W: 160, H: 120}

		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		tt.Advance(40 * time.Millisecond)
		tt.Frame()
		snapshot(t, tt, "pop-exit-"+string(l))
		going := copyOf(tt)
		tt.Advance(time.Second)
		tt.Frame()
		if tt.HasText("新建子文件夹") {
			t.Fatalf("%s: the menu stays after Escape", l)
		}
		gone := copyOf(tt)
		if diff(going, gone, panel) == 0 || diff(going, open, panel) == 0 {
			t.Errorf("%s: the menu did not fade out (%d px from gone, %d from open)", l, diff(going, gone, panel), diff(going, open, panel))
		}
	}
}

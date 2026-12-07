package gui

import (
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

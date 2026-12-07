package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// newTestApp is an App on a fresh database in a temp dir, in the given
// theme ("light" or "dark"), with no window and no services.
func newTestApp(t *testing.T, theme string) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "notebook.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := New(st, Services{DataDir: dir})
	a.Prefs.Theme = theme
	return a
}

// newTester runs the app's view at the window's default size, dark when the
// app's theme says so.
func newTester(a *App) *ui.Tester {
	return ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{Dark: a.Prefs.Theme == "dark"})
}

// snapshot writes the tester's last frame to DN_SNAPSHOTS (a folder), when
// set, as name.png, to look at.
func snapshot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DN_SNAPSHOTS")
	if dir == "" {
		return
	}
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

// settle runs a frame, lets the motion finish and runs another.
func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
}

// TestSectionsRender builds every section in both themes.
func TestSectionsRender(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a := newTestApp(t, theme)
		tt := newTester(a)
		for _, s := range Sections {
			a.Go(s.ID)
			settle(tt) // the selection glides from the section before
			snapshot(t, tt, theme+"-"+string(s.ID))
		}
	}
}

// asked is a question put to the system's alert.
type asked struct{ question, detail, ok string }

// alert stands in for the system's alert: it answers each question with
// what yes holds as it is asked.
type alert struct {
	yes   bool
	asked chan asked
}

func answers(a *App) *alert {
	al := &alert{asked: make(chan asked, 8)}
	a.Svc.Confirm = func(question, detail, ok string) bool {
		yes := al.yes
		al.asked <- asked{question, detail, ok}
		return yes
	}
	return al
}

// next is the question the app asks next; what a yes runs comes after it,
// from another goroutine.
func (al *alert) next(t *testing.T, tt *ui.Tester) asked {
	t.Helper()
	for i := 0; i < 300; i++ {
		tt.Frame()
		select {
		case q := <-al.asked:
			time.Sleep(20 * time.Millisecond)
			tt.Frame()
			return q
		case <-time.After(10 * time.Millisecond):
		}
	}
	t.Fatalf("the system was not asked; texts %q", tt.Texts())
	return asked{}
}

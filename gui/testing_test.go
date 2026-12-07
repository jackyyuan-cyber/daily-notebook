package gui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

// newTestApp is an App on a fresh database in a temp dir, in the given
// layout and theme ("light" or "dark"), with no window and no services.
func newTestApp(t *testing.T, layout Layout, theme string) *App {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "notebook.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a := New(st, Services{DataDir: dir})
	a.Prefs.Layout, a.Prefs.Theme = layout, theme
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

// TestLayoutsRender builds every layout in both themes and every section.
func TestLayoutsRender(t *testing.T) {
	for _, l := range Layouts {
		for _, theme := range []string{"light", "dark"} {
			a := newTestApp(t, l, theme)
			tt := newTester(a)
			for _, s := range Sections {
				a.Go(s.ID)
				settle(tt) // the selection glides from the section before
				snapshot(t, tt, string(l)+"-"+theme+"-"+string(s.ID))
			}
		}
	}
}

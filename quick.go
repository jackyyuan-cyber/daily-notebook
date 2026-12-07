package main

// Quick capture: a global shortcut pops a small panel over whatever app is in
// front; a line typed there is appended to today's journal. The panel is a
// launcher-style window (mygo Panel), so it takes the keyboard without
// bringing the main window forward, and the app the user was in gets the
// keyboard back when it hides.

import (
	"daily-notebook/gui"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// DefaultQuickShortcut summons the quick capture panel from anywhere, until
// the user picks other keys (or none) in the settings.
const DefaultQuickShortcut = "Alt+Space"

var (
	winMu    sync.Mutex
	mainWin  *mygo.Window
	quickWin *mygo.Window
)

// Quick drives the quick capture panel.
type Quick struct{}

// Show brings up the panel, centered on the screen.
func (Quick) Show() { showQuick() }

// Hide puts the panel away.
func (Quick) Hide() {
	if w := panel(); w != nil {
		w.Hide()
	}
}

// Submit appends text to today's journal, as Enter in the panel does:
// through the editor page showing today's journal, or else to the store
// (gui.App.SubmitQuick). It reports whether the text was written.
func (Quick) Submit(text string) bool {
	var err error
	mygo.RunOnMain(func() { err = app.SubmitQuick(text) })
	if err != nil {
		log.Printf("quick capture: %v", err)
	}
	return err == nil
}

func panel() *mygo.Window {
	winMu.Lock()
	defer winMu.Unlock()
	return quickWin
}

// setupQuick creates the panel hidden, so the shortcut shows it at once, and
// registers the shortcut.
func setupQuick() {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           "速记",
		Width:           560,
		Height:          168,
		Hidden:          true,
		Frameless:       true,
		Panel:           true,
		DisableResize:   true,
		CornerRadius:    12,
		BackgroundColor: "light-dark(#ffffff, #1c1d21)", // --surface in src/styles
		// Native UI: the panel shows at once and loads no web page.
		Content: ui.View(gui.QuickView(app, Quick{}.Hide)),
	})
	// Clicking elsewhere puts it away, as Spotlight does; the draft stays.
	w.OnBlur(w.Hide)
	winMu.Lock()
	quickWin = w
	winMu.Unlock()

	if err := applyShortcut(loadShortcut()); err != nil {
		log.Printf("quick capture shortcut: %v", err)
	}
}

// ShortcutState is the quick capture shortcut and whether it works.
type ShortcutState struct {
	// Keys is the accelerator, such as "Alt+Space"; empty when turned off.
	Keys string `json:"keys"`
	// Active is false when the keys could not be claimed, most often because
	// another app (Alfred, Raycast, an input method) holds them.
	Active bool `json:"active"`
}

var (
	keyMu      sync.Mutex
	quickKeys  string
	keysActive bool
)

// Shortcut reports the quick capture shortcut.
func (Quick) Shortcut() ShortcutState {
	keyMu.Lock()
	defer keyMu.Unlock()
	return ShortcutState{Keys: quickKeys, Active: keysActive}
}

// SetShortcut switches the quick capture shortcut to keys ("" turns it off)
// and remembers it. Keys that cannot be claimed leave the old ones in place.
func (Quick) SetShortcut(keys string) error {
	old := Quick{}.Shortcut().Keys
	if err := applyShortcut(keys); err != nil {
		if keys != old {
			_ = applyShortcut(old)
		}
		return fmt.Errorf("%s 无法使用，可能已被其他应用占用", keys)
	}
	return saveShortcut(keys)
}

// applyShortcut releases the current keys and claims keys instead.
func applyShortcut(keys string) error {
	keyMu.Lock()
	defer keyMu.Unlock()
	if quickKeys != "" && mygo.GlobalShortcut.IsRegistered(quickKeys) {
		mygo.GlobalShortcut.Unregister(quickKeys)
	}
	quickKeys, keysActive = keys, false
	if keys == "" {
		return nil
	}
	err := mygo.GlobalShortcut.RegisterWith(keys, mygo.GlobalShortcutOptions{Description: "速记到今天的日记"}, toggleQuick)
	keysActive = err == nil
	return err
}

func shortcutFile() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "quick-shortcut"), nil
}

// loadShortcut reads the saved keys: the default when none were saved, ""
// when the user turned the shortcut off.
func loadShortcut() string {
	f, err := shortcutFile()
	if err != nil {
		return defaultQuickShortcut()
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return defaultQuickShortcut()
	}
	return strings.TrimSpace(string(b))
}

func saveShortcut(keys string) error {
	f, err := shortcutFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	return os.WriteFile(f, []byte(keys), 0o644)
}

func toggleQuick() {
	w := panel()
	if w == nil {
		return
	}
	if w.IsVisible() {
		w.Hide()
		return
	}
	showQuick()
}

func showQuick() {
	w := panel()
	if w == nil {
		return
	}
	w.Center()
	w.Show()
	w.Focus()
}

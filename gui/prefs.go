package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Prefs are the window's settings and the state it reopens with, which the
// React UI kept in localStorage (dn-theme, dn-accent, dn-tabs …). They are
// saved as JSON in the data folder, a moment after the last change.
type Prefs struct {
	Theme  string `json:"theme"` // "system", "light" or "dark"
	Accent Accent `json:"accent"`
	Layout Layout `json:"layout"`

	ListW      float32 `json:"listW"`
	SideW      float32 `json:"sideW"`
	SplitRatio float32 `json:"splitRatio"`

	Tabs  []Tab `json:"tabs"`
	TabAt int   `json:"tabAt"`
	// Reopen is the last section shown.
	Reopen string `json:"reopen"`

	PanelCollapsed   bool     `json:"panelCollapsed"`
	Outline          bool     `json:"outline"`
	WideDoc          bool     `json:"wideDoc"`
	FoldersCollapsed []string `json:"foldersCollapsed"`
	// FoldersH is the console's folder pane dragged to a height (0: auto).
	FoldersH       float32  `json:"foldersH,omitempty"`
	LedgerView     string   `json:"ledgerView"`
	Trip           string   `json:"trip"`
	RecentCommands []string `json:"recentCommands"`
	QuickDraft     string   `json:"quickDraft"`

	// Imported is set once the localStorage of the React UI was read in.
	Imported bool `json:"imported"`
}

func defaultPrefs() Prefs {
	return Prefs{Theme: "system", Accent: DefaultAccent, Layout: LayoutConsole, ListW: ListW, SideW: SideW, SplitRatio: 0.5}
}

// prefsFile loads and saves Prefs.
type prefsFile struct {
	path  string
	mu    sync.Mutex
	timer *time.Timer
}

func loadPrefs(dir string) (*prefsFile, Prefs) {
	f := &prefsFile{path: filepath.Join(dir, "ui-state.json")}
	p := defaultPrefs()
	if b, err := os.ReadFile(f.path); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	p.normalize()
	return f, p
}

func (p *Prefs) normalize() {
	if p.Theme != "light" && p.Theme != "dark" {
		p.Theme = "system"
	}
	if !ValidAccent(p.Accent) {
		p.Accent = DefaultAccent
	}
	switch p.Layout {
	case LayoutConsole, LayoutMac, LayoutMail, LayoutGlass:
	default:
		p.Layout = LayoutConsole
	}
	if p.ListW < 200 || p.ListW > 560 {
		p.ListW = ListW
	}
	if p.SideW < 180 || p.SideW > 360 {
		p.SideW = SideW
	}
	if p.SplitRatio < 0.25 || p.SplitRatio > 0.75 {
		p.SplitRatio = 0.5
	}
	if p.TabAt < 0 || p.TabAt >= len(p.Tabs) {
		p.TabAt = max(0, len(p.Tabs)-1)
	}
}

// save writes p after a short pause, coalescing the writes of a drag.
func (f *prefsFile) save(p Prefs) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.timer != nil {
		f.timer.Stop()
	}
	f.timer = time.AfterFunc(300*time.Millisecond, func() { f.write(p) })
}

// flush writes p now, as the app quits.
func (f *prefsFile) flush(p Prefs) {
	f.mu.Lock()
	if f.timer != nil {
		f.timer.Stop()
	}
	f.mu.Unlock()
	f.write(p)
}

func (f *prefsFile) write(p Prefs) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	tmp := f.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, f.path)
	}
}

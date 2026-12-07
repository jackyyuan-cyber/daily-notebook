package gui

import (
	"encoding/json"
	"strconv"
)

// The React UI kept its settings in the page's localStorage (dn-theme,
// dn-tabs …). The editor page is served from the same origin, so it still
// has them: on its first load it hands them over once (ImportLegacy), and
// they become Prefs.

// LegacyKeys are the localStorage keys the editor page sends.
var LegacyKeys = []string{
	"dn-theme", "dn-accent", "dn-layout", "dn-tabs", "dn-list-w", "dn-side-w", "dn-split-ratio",
	"dn-outline", "dn-wide-doc", "dn-folders-collapsed", "dn-ledger-view", "dn-trip",
	"dn-recent-commands", "dn-quick-draft", "dn-auto-localize",
}

// ImportLegacy takes the old UI's localStorage, once: later calls, and any
// after the settings were imported, do nothing.
func (e *Editor) ImportLegacy(values map[string]string) {
	e.a.Update(func() { e.a.importLegacy(values) })
}

// importLegacy applies the old UI's settings, unless they were imported
// already; it reports whether it did.
func (a *App) importLegacy(values map[string]string) bool {
	if a.Prefs.Imported {
		return false
	}
	old := a.Prefs
	next := old
	applyLegacy(&next, values)
	next.Imported = true
	next.normalize()
	// Theme and layout go through SetPrefs below, which applies them to the
	// window (a new layout may make a new window).
	theme, layout := next.Theme, next.Layout
	next.Theme, next.Layout = old.Theme, old.Layout
	// The window reopens where the old UI was: its tabs, the active one's section.
	next.Reopen = ""
	a.Prefs = next
	rev, doc := a.Rev, a.Doc
	a.UIState = newUIState(&a.Prefs)
	a.Rev, a.Doc = rev+1, doc
	if values["dn-auto-localize"] == "off" {
		a.SetAutoLocalize(false)
	}
	a.SetPrefs(func(p *Prefs) { p.Theme, p.Layout = theme, layout })
	a.Invalidate()
	return true
}

// applyLegacy maps the old keys onto p; missing or malformed ones leave
// p's value as it is.
func applyLegacy(p *Prefs, values map[string]string) {
	str := func(key string, set func(string)) {
		if v, ok := values[key]; ok && v != "" {
			set(v)
		}
	}
	num := func(key string, set func(float32)) {
		str(key, func(v string) {
			if f, err := strconv.ParseFloat(v, 32); err == nil && f > 0 {
				set(float32(f))
			}
		})
	}
	flag := func(key string, set func(bool)) {
		if v, ok := values[key]; ok {
			set(v == "1" || v == "true")
		}
	}
	list := func(key string, set func([]string)) {
		str(key, func(v string) {
			var xs []string
			if json.Unmarshal([]byte(v), &xs) == nil {
				set(xs)
			}
		})
	}

	str("dn-theme", func(v string) { p.Theme = v })
	str("dn-accent", func(v string) { p.Accent = Accent(v) })
	str("dn-layout", func(v string) { p.Layout = Layout(v) })
	str("dn-tabs", func(v string) {
		var saved struct {
			Tabs []Tab `json:"tabs"`
			Tab  int   `json:"tab"`
		}
		if json.Unmarshal([]byte(v), &saved) != nil {
			return
		}
		var tabs []Tab
		at := 0
		for i, t := range saved.Tabs {
			if t.valid() {
				if i == saved.Tab {
					at = len(tabs)
				}
				tabs = append(tabs, t)
			}
		}
		if len(tabs) > 0 {
			p.Tabs, p.TabAt = tabs, at
		}
	})
	num("dn-list-w", func(v float32) { p.ListW = v })
	num("dn-side-w", func(v float32) { p.SideW = v })
	num("dn-split-ratio", func(v float32) { p.SplitRatio = v })
	flag("dn-outline", func(v bool) { p.Outline = v })
	flag("dn-wide-doc", func(v bool) { p.WideDoc = v })
	list("dn-folders-collapsed", func(v []string) { p.FoldersCollapsed = v })
	num("dn-folders-h", func(v float32) { p.FoldersH = v })
	str("dn-ledger-view", func(v string) { p.LedgerView = v })
	str("dn-trip", func(v string) { p.Trip = v })
	list("dn-recent-commands", func(v []string) { p.RecentCommands = v })
	str("dn-quick-draft", func(v string) { p.QuickDraft = v })
}

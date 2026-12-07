package main

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// The page's layout decides where the traffic lights go: centred in the
// 36pt toolbar of 工作台, and in the 52pt ones of the others. AppKit only
// takes their position when the window is made, so the window is made for
// the layout the page last chose, and made again when that changes.

// The layouts with a 52pt toolbar: 液态玻璃, and the unified toolbars of
// 备忘录 (Notes) and 邮件 (Mail).
const (
	glassLayout = "glass"
	macLayout   = "mac"
	mailLayout  = "mail"
)

// windowLayout is the layout the main window was made for. Guarded by winMu.
var windowLayout string

func layoutPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "layout"), nil
}

// savedLayout is the layout the page last chose, "console" before it ever did.
func savedLayout() string {
	p, err := layoutPath()
	if err != nil {
		return "console"
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return "console"
	}
	return strings.TrimSpace(string(b))
}

func saveLayout(layout string) {
	if p, err := layoutPath(); err == nil {
		_ = os.WriteFile(p, []byte(layout), 0o644)
	}
}

// trafficLights centres the 14pt buttons in the layout's top toolbar, the
// same height as the page's (--titlebar, and 52px for .app.glass).
func trafficLights(layout string) (pos *mygo.Point, toolbar int) {
	switch layout {
	case glassLayout, macLayout, mailLayout:
		// Where AppKit puts them in a 52pt toolbar, 20pt in (液态玻璃's
		// sidebar floats 6pt in from the window's edges, which this clears).
		return &mygo.Point{X: 20, Y: 19}, 52
	}
	return &mygo.Point{X: 13, Y: 11}, 36
}

// sameLights reports whether windows made for a and b put the traffic lights in one place.
func sameLights(a, b string) bool {
	pa, ta := trafficLights(a)
	pb, tb := trafficLights(b)
	return *pa == *pb && ta == tb
}

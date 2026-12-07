package gui

import (
	"embed"
	"log"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The lucide icons the React UI used, as SVG files (scripts/gen-icons.ts
// writes them). Look one up by its lucide file name: Icon("folder-plus").
//
//go:embed icons/*.svg
var iconFiles embed.FS

var icons sync.Map // name → *ui.SVG

// Icon returns a lucide icon, parsed once. An unknown name logs and returns
// an empty icon rather than failing the frame.
func Icon(name string) *ui.SVG {
	if s, ok := icons.Load(name); ok {
		return s.(*ui.SVG)
	}
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		log.Printf("gui: no icon %q (add it to scripts/gen-icons.ts)", name)
		b = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"></svg>`)
	}
	s := ui.MustParseSVG(b)
	icons.Store(name, s)
	return s
}

// HasIcon reports whether the icon set has name.
func HasIcon(name string) bool {
	_, err := iconFiles.Open("icons/" + name + ".svg")
	return err == nil
}

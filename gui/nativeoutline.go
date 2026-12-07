package gui

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The outline of a note in the native editor (Outline.tsx): its headings to
// the right of the text, indented by level, the one being read marked, a
// click scrolling to it. 显示目录 shows it, among the editor's buttons.

// outlineHeading is a heading of the outline: its paragraph, from 0.
type outlineHeading struct {
	para, level int
	text        string
}

// outlineReadLine is how far below the top of the text a heading still
// counts as the one being read.
const outlineReadLine = 80

// headingsOf are the headings of t with text.
func headingsOf(t richtext.Text) []outlineHeading {
	var out []outlineHeading
	i := 0
	for _, p := range t.Paragraphs() {
		if p.Style.Heading > 0 {
			var b strings.Builder
			for _, r := range p.Runs {
				b.WriteString(r.Text)
			}
			if s := strings.TrimSpace(strings.NewReplacer("￼", "", " ", " ").Replace(b.String())); s != "" {
				out = append(out, outlineHeading{para: i, level: p.Style.Heading, text: s})
			}
		}
		i++
	}
	return out
}

// outlineCurrent is the heading being read: the last one above the read
// line, those scrolled out above the text included; -1 for none. The
// boxes' tops are shift below where they would be, the page unscrolled.
func outlineCurrent(hs []outlineHeading, boxes []richtext.ParagraphBox, shift float32) int {
	if len(boxes) == 0 {
		return -1
	}
	top := map[int]float32{}
	for _, b := range boxes {
		top[b.Index] = b.Top
	}
	at := -1
	for i, h := range hs {
		if t, ok := top[h.para]; h.para < boxes[0].Index || ok && t+shift <= outlineReadLine {
			at = i
		}
	}
	return at
}

// nativeOutline is the outline, .outline: 216 wide.
func (a *App) nativeOutline(c *ui.Context, nd *nativeDoc) {
	p := a.P()
	if v := nd.rt.Version(); v != nd.headingsAt || nd.headingsAt == 0 {
		nd.headings, nd.headingsAt = headingsOf(nd.rt.Text()), v
	}
	hs := nd.headings
	// The editor is as tall as its text, on the page the pane scrolls:
	// the read line goes down the pane with the start of the text.
	boxes := nd.rt.VisibleParagraphs()
	current := outlineCurrent(hs, boxes, -nd.scroll.Y)
	// No rule: 液态玻璃 keeps one, between the list and the text.
	side := ui.Column(c.Key("outline")).Width(216).Shrink(0).MinHeight(0).Padding(40, 8, 16, 4).AlignItems(ui.Stretch).Label("目录")
	side.Children(func() {
		Txt(c, "目录", FsSm, p.Text3).FontWeight(500).Padding(0, 8, 8, 8)
		if len(hs) == 0 {
			Txt(c, "没有标题", FsSm, p.Text4).Padding(4, 8).Tooltip("用 / 插入标题后显示在这里")
			return
		}
		base := hs[0].level
		for _, h := range hs {
			base = min(base, h.level)
		}
		ui.Scroll(c.Key("outline-list")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for i, h := range hs {
					on := i == current
					b := ui.ButtonBase(c.Key(i)).MinHeight(26).Padding(4, 8, 4, 8+float32(h.level-base)*12).Radius(RadiusSm).
						AlignItems(ui.Center).Justify(ui.Start).Label(h.text).Tooltip(h.text)
					a.fadeHover(b)
					color := p.Text3
					if on {
						color = p.Text
					}
					if b.Hovered() {
						b.Background(p.Hover)
						color = p.Text
					}
					color = a.fadeColor(b, "fg", color)
					b.Children(func() {
						if on {
							ui.Box(c).Absolute().Left(0).Top(6).Bottom(6).Width(2).Radius(1).Background(p.Accent)
						}
						Txt(c, h.text, Fs, color).MaxLines(1).Ellipsis("…").MinWidth(0)
					})
					if b.Clicked() {
						for _, bx := range boxes {
							if bx.Index == h.para {
								nd.scroll.ScrollTo(0, max(0, nd.textTop+bx.Top-24), ui.Smooth)
								a.Invalidate()
								break
							}
						}
					}
				}
			})
		})
	})
}

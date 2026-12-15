package gui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Mermaid diagrams in the native editor: a block of code in the language
// "mermaid" stays its JSON, carried whole (internal/richdoc), and shows as
// the diagram it describes, centered in the text's column, never wider than
// it. A diagram is laid out by the Mermaid library, which needs a web page:
// the editor page draws it and hands its picture over (editor/src/lib/
// mermaid.ts), once for each code and theme. A click on the diagram, or 编辑
// 图表 in its menu, opens its code in a dialog beside the diagram it makes,
// drawn again after a pause in typing; 完成 writes the code back, as one step
// of undo. The "/" menu puts one in, and so does ```mermaid and Return, and
// Markdown pasted with such a block.

const (
	// chartScale is how many pixels a diagram's picture has to the DIP.
	chartScale = 2
	// chartPad is the room over and under a diagram.
	chartPad = 8
	// chartPreviewDelay is how long typing goes on before the dialog draws
	// the code again, as the HTML block's.
	chartPreviewDelay = 400 * time.Millisecond
	// chartRetry is how long after the page did not answer it is asked
	// again, chartTries times at most: it may still be loading.
	chartRetry = 2 * time.Second
	chartTries = 5
	// chartKeep is how many pictures are kept.
	chartKeep = 200
	// chartName is what a diagram is called.
	chartName = "Mermaid 图表"
)

// chartTemplate is the code of a diagram the "/" menu puts in.
const chartTemplate = "flowchart TD\n    A[开始] --> B{判断}\n    B -->|是| C[处理]\n    B -->|否| D[结束]\n    C --> D"

// chartKey is what a picture is of: the code, in a theme.
type chartKey struct {
	code string
	dark bool
}

// chartPic is the picture of a diagram, once done: the diagram at its size
// in DIPs, or what is wrong with its code.
type chartPic struct {
	bmp      *ui.Bitmap
	w, h     float32
	err      string
	done     bool
	tries    int
	failedAt time.Time // when the page last did not answer
}

// gaveUp reports a picture the page never answered for.
func (p *chartPic) gaveUp() bool { return !p.done && p.tries >= chartTries && !p.failedAt.IsZero() }

// chartDrawn is the page's answer: a PNG (a data: URL) and its size in CSS
// pixels, or what is wrong with the code.
type chartDrawn struct {
	PNG    string  `json:"png"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
	Error  string  `json:"error"`
}

// chartStore holds the pictures drawn, by code and theme.
type chartStore struct {
	pics  map[chartKey]*chartPic
	order []chartKey
	// draw asks for a diagram's picture: the page's, unless a test sets it.
	draw func(code string, dark bool) (chartDrawn, error)
}

func (a *App) chartStore() *chartStore {
	return Local(a, "charts", func() *chartStore { return &chartStore{pics: map[chartKey]*chartPic{}} })
}

// chart is the picture of the diagram code describes in the theme: asked
// for when first wanted, and done in a later frame.
func (a *App) chart(code string, dark bool) *chartPic {
	cs := a.chartStore()
	key := chartKey{code, dark}
	pic := cs.pics[key]
	switch {
	case pic == nil:
		pic = &chartPic{}
		cs.pics[key] = pic
		cs.order = append(cs.order, key)
		if len(cs.order) > chartKeep {
			delete(cs.pics, cs.order[0])
			cs.order = cs.order[1:]
		}
	case pic.done || pic.failedAt.IsZero() || pic.tries >= chartTries || time.Since(pic.failedAt) < chartRetry:
		return pic // done, on its way, given up, or not yet asked again
	}
	pic.tries++
	pic.failedAt = time.Time{}
	draw := cs.draw
	if draw == nil {
		draw = a.pageChart
	}
	run := func() {
		res, err := draw(code, dark)
		var bmp *ui.Bitmap
		if err == nil && res.Error == "" {
			bmp, err = decodeChart(res)
		}
		a.Update(func() {
			switch {
			case err != nil:
				log.Printf("gui: a diagram: %v", err)
				pic.failedAt = time.Now()
				if a.Win != nil && pic.tries < chartTries {
					time.AfterFunc(chartRetry, func() { a.Update(a.Invalidate) })
				}
			case res.Error != "":
				pic.err, pic.done = res.Error, true
			default:
				pic.bmp, pic.w, pic.h, pic.done = bmp, res.Width, res.Height, true
			}
			a.Invalidate()
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
	return pic
}

// decodeChart is the bitmap of the page's answer.
func decodeChart(res chartDrawn) (*ui.Bitmap, error) {
	_, b64, ok := strings.Cut(res.PNG, ";base64,")
	if !ok || res.Width <= 0 || res.Height <= 0 {
		return nil, errors.New("no picture")
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return nil, err
	}
	return ui.DecodeBitmap(data)
}

// pageChart asks the editor page of the main pane, which is there whether
// or not it shows, for a diagram's picture. The page may still be loading:
// the script waits for it.
func (a *App) pageChart(code string, dark bool) (chartDrawn, error) {
	if a.editors == nil || a.editors.main == nil || a.editors.main.IsDestroyed() {
		return chartDrawn{}, errors.New("no editor page")
	}
	src, _ := json.Marshal(code)
	return mygo.EvalAs[chartDrawn](a.editors.main.Page(), fmt.Sprintf(
		"for (let i = 0; !window.dnMermaid && i < 100; i++) await new Promise((r) => setTimeout(r, 100));\n"+
			"return await window.dnMermaid.png(%s, %t, %d);", src, dark, chartScale))
}

// chartSpot is a diagram of a document, as last drawn, in window DIPs.
type chartSpot struct {
	code  string
	rect  ui.Rect
	at    float32 // the page's scroll it was drawn there at (scrolledBlocks)
	shown bool
	hover bool
	last  *chartPic // the picture last shown, which stays while the other theme's is drawn
}

// chartFor is the picture the diagram shows now: this theme's once done,
// until then the one it showed; nil for a diagram with no code.
func (a *App) chartFor(s *chartSpot) *chartPic {
	if strings.TrimSpace(s.code) == "" {
		return nil
	}
	pic := a.chart(s.code, a.P().Dark)
	if pic.done {
		s.last = pic
		return pic
	}
	if s.last != nil {
		return s.last
	}
	return pic
}

// chartHeight is how high a diagram's box is in room: the diagram's height
// at its own size, or scaled down to the room's width, with the room around
// it; a card's, when there is nothing to draw; and a low place until the
// picture comes.
func (a *App) chartHeight(s *chartSpot, room float32) float32 {
	pic := a.chartFor(s)
	switch {
	case pic == nil || pic.err != "" || pic.gaveUp():
		return nativeCardH
	case pic.bmp != nil && pic.w > 0:
		return min(pic.w, room)*pic.h/pic.w + 2*chartPad
	}
	return nativeImageHold
}

// nativeChart gives the diagram att stands for its look, as wide as the
// text's column of textW, and reports whether att is one.
func (a *App) nativeChart(nd *nativeDoc, att *richtext.Attachment, raw json.RawMessage, textW float32) bool {
	code, ok := richdoc.MermaidCode(raw)
	if !ok {
		return false
	}
	if nd.charts[att] != nil {
		return true
	}
	spot := &chartSpot{code: code}
	if nd.charts == nil {
		nd.charts = map[*richtext.Attachment]*chartSpot{}
	}
	nd.charts[att] = spot
	att.Name, att.Width, att.Height = chartName, textW, a.chartHeight(spot, textW)
	att.Draw = func(pt *ui.Painter, r ui.Rect) {
		spot.rect, spot.at, spot.shown = r, nd.scroll.Y, true
		a.noteRoom(nd, att, r)
		a.drawChart(pt, r, spot)
	}
	nd.spansGen++ // laid out again, if the text has it already
	return true
}

// drawChart draws a diagram in its box: the picture, centered; a card that
// says what is wrong with its code, or that it has none; a quiet place
// until the picture comes.
func (a *App) drawChart(pt *ui.Painter, r ui.Rect, s *chartSpot) {
	p := a.P()
	pic := a.chartFor(s)
	note := func(sub string) {
		a.drawCard(pt, r, card{icon: "workflow", title: chartName, sub: sub}, &cardSpot{hover: -1})
		if s.hover {
			pt.Fill(r, p.Hover, Radius)
		}
	}
	switch {
	case pic == nil:
		note("还没有代码")
	case pic.err != "":
		note(firstLine(pic.err))
	case pic.gaveUp():
		note("暂时画不出来")
	case pic.bmp != nil:
		if s.hover {
			pt.Fill(r, p.Hover, RadiusLg)
		}
		pt.Image(pic.bmp, fitChart(pic, ui.Rect{X: r.X, Y: r.Y + chartPad, W: r.W, H: r.H - 2*chartPad}), ui.Contain)
	default:
		pt.Fill(r, p.Surface2, RadiusLg)
	}
}

// fitChart is where a diagram shows in box: at its own size or smaller,
// whole, in the middle.
func fitChart(pic *chartPic, box ui.Rect) ui.Rect {
	k := min(1, box.W/pic.w, box.H/pic.h)
	w, h := pic.w*k, pic.h*k
	return ui.Rect{X: box.X + (box.W-w)/2, Y: box.Y + (box.H-h)/2, W: w, H: h}
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// chartInput follows the pointer over the diagrams: one lights under it,
// and a click opens its code. It reports whether the click was a diagram's.
func (a *App) chartInput(nd *nativeDoc, x, y float32, over, clicked bool) bool {
	took := false
	for att, s := range nd.charts {
		r := s.rect
		in := over && s.shown && x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
		if in != s.hover {
			s.hover = in
			a.Invalidate()
		}
		if clicked && in && !took && attachmentAt(nd.rt.Text(), att) >= 0 {
			took = true
			a.editChart(nd, att)
		}
	}
	return took
}

// chartEdit is the diagram whose code the dialog edits.
type chartEdit struct {
	att       *richtext.Attachment
	code      *richtext.Document
	open      bool
	shown     string    // the code the preview draws
	last      *chartPic // the diagram last drawn, which stays while the next is on its way
	focus     bool      // give the code the keyboard
	changedAt time.Time // when the code was last typed, to draw it after a pause
}

// text is the code as the dialog's editor has it.
func (ce *chartEdit) text() string { return ce.code.Text().PlainText() }

// editChart opens the dialog on the diagram att stands for.
func (a *App) editChart(nd *nativeDoc, att *richtext.Attachment) {
	data, _ := att.Data.(richdoc.Block)
	code, ok := richdoc.MermaidCode(json.RawMessage(data))
	if !ok {
		return
	}
	var paras []richtext.Paragraph
	for _, line := range strings.Split(code, "\n") {
		var runs []richtext.Run
		if line != "" {
			runs = []richtext.Run{{Text: line}}
		}
		paras = append(paras, richtext.Paragraph{Runs: runs})
	}
	doc := richtext.NewDocument(richtext.TextOf(paras...))
	doc.SetSelection(0, 0)
	nd.chart = &chartEdit{att: att, code: doc, open: true, shown: code, focus: true}
}

// saveChart writes the code back to its block, when it changed.
func (a *App) saveChart(c *ui.Context, nd *nativeDoc) {
	ce := nd.chart
	data, _ := ce.att.Data.(richdoc.Block)
	was, _ := richdoc.MermaidCode(json.RawMessage(data))
	at := attachmentAt(nd.rt.Text(), ce.att)
	code := strings.TrimRight(ce.text(), " \t\n")
	if at < 0 || code == was {
		return
	}
	para := richdoc.Carry(richdoc.WithMermaidCode(json.RawMessage(data), code))
	nd.rt.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		e.Replace(at, at+1, richtext.TextOf(para))
		e.Select(anchor, caret)
	})
	a.nativeCards(nd, nd.rt.Text(), a.blockW(nd))
	a.nativeChanged(c, nd, false)
}

// nativeChartDialog is the dialog of the diagram being edited: its code,
// and beside it the diagram the code makes, or what is wrong with it.
func (a *App) nativeChartDialog(c *ui.Context, nd *nativeDoc) {
	ce := nd.chart
	if ce == nil {
		return
	}
	if attachmentAt(nd.rt.Text(), ce.att) < 0 {
		nd.chart = nil // the block went, as by a sync
		return
	}
	p := a.P()
	done := false
	a.Dialog(c, &ce.open, chartName, 880, func() {
		ui.Row(c).Height(440).Gap(12).AlignItems(ui.Stretch).Children(func() {
			colors := codeColors(p)
			opts := richtext.EditorOptions{
				Label:      "图表代码",
				Font:       ui.Font{Family: "monospace", Size: Fs, LineHeight: 1.6},
				NoMarkdown: true,
				Theme:      &richtext.Theme{Text: p.Text, Muted: p.Text3, Caret: p.Accent},
				Spans: func(_ int, _ richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
					return codeSpans(spans, "mermaid", colors)
				},
			}
			if p.Dark {
				opts.SpansVersion = 1
			}
			ui.Box(c).Grow(1).Basis(0).MinWidth(0).Padding(8, 0, 8, 12).Radius(Radius).Background(p.Surface2).
				AlignItems(ui.Stretch).Children(func() {
				ed := richtext.EditorBase(c.Key(ce), ce.code, opts).Grow(1)
				if ce.focus {
					ed.Focus()
					ce.focus = false
				}
				if ed.Changed() {
					ce.changedAt = c.Now()
				}
			})
			var pic *chartPic
			if strings.TrimSpace(ce.shown) != "" {
				pic = a.chart(ce.shown, p.Dark)
				if pic.done && pic.bmp != nil {
					ce.last = pic
				}
			}
			box := ui.Box(c.Key("chart-preview")).Grow(1).Basis(0).MinWidth(0).Radius(Radius).Border(1, p.Border).
				Background(p.BgMain).AlignItems(ui.Stretch).Label("预览")
			box.Children(func() {
				switch {
				case pic == nil:
					Txt(c, "预览", FsSm, p.Text4).Margin(12)
				case pic.err != "":
					// What the library says, its lines as it wrote them: one
					// points at the place.
					ui.Scroll(c).Grow(1).MinHeight(0).Padding(12).Children(func() {
						Mono(Txt(c, pic.err, FsSm, p.Text3)).LineHeight(1.5)
					})
				case pic.gaveUp():
					Txt(c, "暂时画不出来", FsSm, p.Text4).Margin(12)
				default:
					show := pic
					if show.bmp == nil {
						show = ce.last
					}
					ui.Box(c).Grow(1).MinHeight(0).Draw(func(pt *ui.Painter, r ui.Rect) {
						if show == nil || show.bmp == nil {
							return
						}
						in := ui.Rect{X: r.X + 16, Y: r.Y + 16, W: r.W - 32, H: r.H - 32}
						pt.Image(show.bmp, fitChart(show, in), ui.Contain)
					})
				}
			})
		})
	}, func() {
		if ui.Button(c, "取消").Clicked() {
			ce.open = false
		}
		if ui.PrimaryButton(c, "完成").Clicked() {
			done = true
		}
	})
	// The preview draws the code again after a pause in typing.
	if !ce.changedAt.IsZero() {
		if wait := ce.changedAt.Add(chartPreviewDelay).Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else if code := ce.text(); code != ce.shown {
			ce.shown = code
			a.Invalidate()
		}
	}
	if done {
		a.saveChart(c, nd)
		ce.open = false
	}
	if !ce.open {
		nd.chart = nil
	}
}

// insertChart puts a diagram of code in the caret's line, on a line of its
// own, and returns where it is plus 1, for its dialog to open.
func insertChart(d *richtext.Document, code string) int {
	return insertBlocks(d, richdoc.Carry(richdoc.NewMermaid(code))) + 1
}

// fenceChart makes the line ```mermaid, with the caret at its end, a
// diagram with no code yet, whose dialog opens: the editor's own ``` would
// make it a block of code in no language. It reports whether it did.
func fenceChart(nd *nativeDoc) bool {
	d := nd.rt
	t := d.Text()
	anchor, caret := d.Selection()
	st := t.ParagraphStyleAt(caret)
	start, end := t.ParagraphRange(caret)
	if anchor != caret || caret != end || st != (richtext.ParagraphStyle{ID: st.ID}) {
		return false
	}
	if line := strings.TrimSpace(t.Slice(start, end).PlainText()); !strings.EqualFold(line, "```mermaid") {
		return false
	}
	d.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, end, "", richtext.Attributes{})
		e.Select(start, start)
	})
	nd.slash.chart = insertChart(d, "")
	return true
}

// A fence of Markdown: three or more ` or ~ after up to three spaces, and
// what follows them on the line.
var fenceRe = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})(.*)$")

// parseMarkdown reads Markdown as the editor's paste does, its blocks of
// Mermaid code (```mermaid, outside lists and quotes) as diagrams: the
// editor's parser keeps no language, and would make them code.
func parseMarkdown(s string) richtext.Text {
	lines := strings.Split(s, "\n")
	var paras []richtext.Paragraph
	found := false
	from := 0 // the first line not yet read
	flush := func(to int) {
		if md := strings.Join(lines[from:to], "\n"); strings.TrimSpace(md) != "" {
			for _, p := range richtext.ParseMarkdown(strings.Trim(md, "\n")).Paragraphs() {
				paras = append(paras, p)
			}
		}
	}
	for i := 0; i < len(lines); i++ {
		m := fenceRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		// The fence closes with as many of its marks, or more, alone on a
		// line; one never closed runs to the end.
		closes := len(lines)
		for j := i + 1; j < len(lines); j++ {
			if c := fenceRe.FindStringSubmatch(lines[j]); c != nil && c[1][0] == m[1][0] && len(c[1]) >= len(m[1]) && strings.TrimSpace(c[2]) == "" {
				closes = j
				break
			}
		}
		if richdoc.IsMermaid(m[2]) && closes < len(lines) {
			flush(i)
			paras = append(paras, richdoc.Carry(richdoc.NewMermaid(strings.Join(lines[i+1:closes], "\n"))))
			from, found = closes+1, true
		}
		i = closes
	}
	if !found {
		return richtext.ParseMarkdown(s)
	}
	flush(len(lines))
	return richtext.TextOf(paras...)
}

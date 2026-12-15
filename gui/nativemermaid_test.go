package gui

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"daily-notebook/internal/richdoc"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// fakeCharts answers for the page: a picture of 200 by 100 DIPs for any
// code, but one holding "oops", which is wrong on its second line. It
// returns the codes asked for, in order.
func fakeCharts(t *testing.T, a *App) *[]string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 400, 200))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	url := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	var asked []string
	a.chartStore().draw = func(code string, dark bool) (chartDrawn, error) {
		asked = append(asked, code)
		if strings.Contains(code, "oops") {
			return chartDrawn{Error: "Parse error on line 2:\n...oops\n---^"}, nil
		}
		return chartDrawn{PNG: url, Width: 200, Height: 100}, nil
	}
	return &asked
}

func onlyChart(t *testing.T, nd *nativeDoc) (*richtext.Attachment, *chartSpot) {
	t.Helper()
	if nd == nil || len(nd.charts) != 1 {
		t.Fatalf("not one diagram: %+v", nd)
	}
	for att, s := range nd.charts {
		return att, s
	}
	return nil, nil
}

// TestNativeEditorMermaid: a note with a block of Mermaid code opens in the
// native editor, the block shown as its diagram, as high as the picture; a
// click opens its code beside the diagram, drawn again after a pause in
// typing, and 完成 writes the code back; code that is wrong shows a card
// that says so.
func TestNativeEditorMermaid(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	asked := fakeCharts(t, a)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "图"})
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"上面"}]},` +
		`{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"graph TD\n  A-->B"}]},{"type":"paragraph"}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "上面", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	att, spot := onlyChart(t, nd)
	if spot.code != "graph TD\n  A-->B" || len(*asked) != 1 {
		t.Fatalf("code %q, asked %q", spot.code, *asked)
	}
	if want := float32(100 + 2*chartPad); att.Height != want || att.Name != chartName {
		t.Errorf("a box of %v high named %q, want %v", att.Height, att.Name, want)
	}
	tt.Image()
	snapshot(t, tt, "native-mermaid")
	if spot.rect.W <= 0 || spot.rect.H != att.Height {
		t.Fatalf("drawn in %+v", spot.rect)
	}

	// A click opens the code, with the diagram beside it.
	tt.ClickAt(spot.rect.X+spot.rect.W/2, spot.rect.Y+spot.rect.H/2)
	tt.Frame()
	tt.Frame()
	if nd.chart == nil || !tt.HasText("完成") || !tt.HasText(chartName) {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("graph LR")
	tt.Key(0, ui.KeyEnter)
	tt.Type("  X-->Y")
	tt.Frame()
	if len(*asked) != 1 {
		t.Errorf("drawn while typing: %q", *asked)
	}
	tt.Advance(chartPreviewDelay + 50_000_000)
	tt.Frame()
	tt.Frame()
	if n := len(*asked); n != 2 || (*asked)[1] != "graph LR\n  X-->Y" {
		t.Fatalf("after a pause, asked %q", *asked)
	}
	snapshot(t, tt, "native-mermaid-dialog")
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if nd.chart != nil {
		t.Fatal("the dialog stayed")
	}
	pause(tt)
	n, _ := a.Store.GetNote(id)
	want := `{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"graph LR\n  X-->Y"}]}`
	if !strings.Contains(n.Content, want) {
		t.Errorf("no %s in %s", want, n.Content)
	}
	if len(*asked) != 2 {
		t.Errorf("the saved code was drawn again: %q", *asked)
	}

	// The menu opens it too; 取消 leaves the code. Code that is wrong
	// says so in the dialog.
	tt.Image()
	_, spot = onlyChart(t, nd)
	tt.RightClickAt(spot.rect.X+spot.rect.W/2, spot.rect.Y+spot.rect.H/2)
	tt.Frame()
	if err := tt.ChooseMenuItem("编辑图表"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	tt.Frame()
	tt.Frame()
	if nd.chart == nil {
		t.Fatal("no dialog from the menu")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("oops")
	tt.Advance(chartPreviewDelay + 50_000_000)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Parse error on line 2:\n...oops\n---^") {
		t.Errorf("no error shown: %q", tt.Texts())
	}
	snapshot(t, tt, "native-mermaid-error")
	if err := tt.Click("取消"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pause(tt)
	if n, _ := a.Store.GetNote(id); !strings.Contains(n.Content, want) {
		t.Errorf("取消 wrote %s", n.Content)
	}
}

// TestNativeEditorMermaidWrong: code the library cannot read shows as a
// card with what is wrong, a card's height; a diagram wider than the column
// is scaled down to it.
func TestNativeEditorMermaidWrong(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "dark")
	fakeCharts(t, a)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "图"})
	doc := `{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"Mermaid"},"content":[{"type":"text","text":"oops"}]},{"type":"paragraph"}]}`
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	att, spot := onlyChart(t, nd)
	if att.Height != nativeCardH {
		t.Errorf("a box of %v high, want a card's", att.Height)
	}
	tt.Image()
	snapshot(t, tt, "native-mermaid-wrong")

	if h := a.chartHeight(&chartSpot{code: "wide"}, 100); h != 50+2*chartPad {
		t.Errorf("in a column of 100, %v high", h)
	}
	if h := a.chartHeight(&chartSpot{code: " "}, 600); h != nativeCardH {
		t.Errorf("with no code, %v high", h)
	}
	_ = spot
}

// TestNativeEditorMermaidNew: the "/" menu puts a diagram in and opens its
// code; so does ```mermaid and Return, with no code yet.
func TestNativeEditorMermaidNew(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	fakeCharts(t, a)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "图"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Type("/mermaid")
	tt.Frame()
	if !tt.HasText(chartName) {
		t.Fatalf("no menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	nd := a.nativeDocs()["note:"+id]
	if _, spot := onlyChart(t, nd); spot.code != chartTemplate {
		t.Errorf("code %q", spot.code)
	}
	if nd.chart == nil || !tt.HasText("完成") {
		t.Fatalf("no dialog: %q", tt.Texts())
	}
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if !strings.Contains(n.Content, `{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"flowchart TD\n`) {
		t.Errorf("saved %s", n.Content)
	}

	// The fence, typed.
	nd.rt.SetText(richtext.NewText(""))
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.Type("```mermaid")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if _, spot := onlyChart(t, nd); spot.code != "" {
		t.Errorf("code %q", spot.code)
	}
	if nd.chart == nil {
		t.Fatalf("no dialog after the fence: %q", tt.Texts())
	}
	tt.Type("pie")
	tt.Frame()
	if err := tt.Click("完成"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	pause(tt)
	n, _ = a.Store.GetNote(id)
	if want := `{"type":"doc","content":[{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"pie"}]},{"type":"paragraph"}]}`; n.Content != want {
		t.Errorf("saved %s", n.Content)
	}
}

// TestNativeEditorMermaidPaste: Markdown pasted with a block of Mermaid
// code brings a diagram.
func TestNativeEditorMermaidPaste(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	fakeCharts(t, a)
	id, _ := a.Store.CreateNote(store.NewNote{Title: "粘贴"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	tt.SetClipboard("## 流程\n\n```mermaid\ngraph TD\n  A-->B\n```\n\n之后")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	tt.Frame()
	pause(tt)
	n, _ := a.Store.GetNote(id)
	for _, want := range []string{
		`{"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"流程"}]}`,
		`{"type":"codeBlock","attrs":{"language":"mermaid"},"content":[{"type":"text","text":"graph TD\n  A-->B"}]}`,
		`{"type":"paragraph","content":[{"type":"text","text":"之后"}]}`,
	} {
		if !strings.Contains(n.Content, want) {
			t.Errorf("no %s in %s", want, n.Content)
		}
	}
	onlyChart(t, a.nativeDocs()["note:"+id])
}

func TestParseMarkdown(t *testing.T) {
	kinds := func(s string) string {
		var out []string
		for _, p := range parseMarkdown(s).Paragraphs() {
			if raw, ok := richdoc.Carried(p); ok {
				code, _ := richdoc.MermaidCode(raw)
				out = append(out, "chart("+code+")")
				continue
			}
			text := ""
			for _, r := range p.Runs {
				text += r.Text
			}
			if p.Style.CodeBlock {
				text = "code(" + text + ")"
			}
			out = append(out, text)
		}
		return strings.Join(out, "|")
	}
	for _, c := range []struct{ md, want string }{
		{"a\n\n```mermaid\npie\n```\n\nb", "a|chart(pie)|b"},
		{"~~~ Mermaid \ngraph TD\n\n  A-->B\n~~~~", "chart(graph TD\n\n  A-->B)"},
		// Another language's block stays code, and so does a fence shown
		// inside one, and one never closed.
		{"```go\nx := 1\n```", "code(x := 1)"},
		{"````md\n```mermaid\npie\n```\n````", "code(```mermaid)|code(pie)|code(```)"},
		{"```mermaid\npie", "code(pie)"},
		{"```mermaid\n```\n```mermaid\npie\n```", "chart()|chart(pie)"},
	} {
		if got := kinds(c.md); got != c.want {
			t.Errorf("%q reads as %q, want %q", c.md, got, c.want)
		}
	}
}

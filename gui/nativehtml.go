package gui

import (
	"encoding/json"
	"html"
	"log"
	"strings"
	"time"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// HTML blocks in the native editor: the block shows as a card (nativecards.go);
// a click on it, or 编辑 HTML in its menu, opens its code in a dialog, colored
// as the page's code view colors it, beside the page it makes, run as the
// page runs it (html.tsx): in a frame sandboxed with allow-scripts and no
// allow-same-origin, so that its scripts reach nothing of the app's. 完成
// writes the code back, as one step of undo.

// htmlPreviewDelay is how long typing goes on before the preview runs the
// code again, as html.tsx's.
const htmlPreviewDelay = 400 * time.Millisecond

// htmlEdit is the HTML block whose code the dialog edits.
type htmlEdit struct {
	att       *richtext.Attachment
	code      *richtext.Document
	open      bool
	shown     string    // the code the preview runs
	loaded    bool      // the preview ran the code it opened with
	focus     bool      // give the code the keyboard
	changedAt time.Time // when the code was last typed, to run it after a pause
}

// editHTML opens the dialog on the HTML block att stands for.
func (a *App) editHTML(nd *nativeDoc, att *richtext.Attachment) {
	data, ok := att.Data.(richdoc.Block)
	if !ok || blockType(json.RawMessage(data)) != "htmlBlock" {
		return
	}
	code := richdoc.HTMLCode(json.RawMessage(data))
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
	nd.html = &htmlEdit{att: att, code: doc, open: true, shown: code, focus: true}
}

// text is the code as the dialog's editor has it.
func (he *htmlEdit) text() string { return he.code.Text().PlainText() }

// saveHTML writes the code back to its block, when it changed.
func (a *App) saveHTML(c *ui.Context, nd *nativeDoc) {
	he := nd.html
	data, _ := he.att.Data.(richdoc.Block)
	at := attachmentAt(nd.rt.Text(), he.att)
	code := he.text()
	if at < 0 || code == richdoc.HTMLCode(json.RawMessage(data)) {
		return
	}
	para := richdoc.Carry(richdoc.WithHTMLCode(json.RawMessage(data), code))
	nd.rt.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		e.Replace(at, at+1, richtext.TextOf(para))
		e.Select(anchor, caret)
	})
	a.nativeCards(nd, nd.rt.Text(), nativeTextW(a.WideDoc))
	a.nativeChanged(c, nd, false)
}

// htmlFrame is the page the preview shows: the code in a sandboxed frame,
// on the page's body of 14 with 12 of padding, as html.tsx's frameDoc.
func htmlFrame(code string) string {
	doc := code
	if !strings.Contains(strings.ToLower(code), "<html") {
		doc = `<!doctype html><html><head><meta charset="utf-8"><base target="_blank"><meta name="color-scheme" content="light dark">` +
			`<style>html,body{margin:0}body{padding:12px;font:14px/1.5 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif}</style>` +
			`</head><body>` + code + `</body></html>`
	}
	return `<!doctype html><html><head><meta charset="utf-8"><style>html,body{margin:0;height:100%}` +
		`iframe{display:block;border:0;width:100%;height:100%}</style></head><body>` +
		`<iframe sandbox="allow-scripts" srcdoc="` + html.EscapeString(doc) + `"></iframe></body></html>`
}

// htmlPreview is the web view the preview shows in, made once, and none
// without a window, as in tests.
func (a *App) htmlPreview() *mygo.WebView {
	if a.Win == nil {
		return nil
	}
	v := Local(a, "html-preview", func() **mygo.WebView { var v *mygo.WebView; return &v })
	if *v == nil || (*v).IsDestroyed() {
		wv, err := a.Win.NewWebView(mygo.WebViewOptions{BackgroundColor: "light-dark(#ffffff, #121315)"})
		if err != nil {
			log.Printf("gui: html preview: %v", err)
			return nil
		}
		*v = wv
	}
	return *v
}

// nativeHTMLDialog is the dialog of the HTML block being edited.
func (a *App) nativeHTMLDialog(c *ui.Context, nd *nativeDoc) {
	he := nd.html
	if he == nil {
		return
	}
	if attachmentAt(nd.rt.Text(), he.att) < 0 {
		nd.html = nil // the block went, as by a sync
		return
	}
	p := a.P()
	done := false
	preview := a.htmlPreview()
	run := func(code string) {
		he.shown = code
		if preview != nil {
			preview.Page().LoadHTML(htmlFrame(code), "about:blank")
		}
	}
	a.Dialog(c, &he.open, "HTML", 880, func() {
		ui.Row(c).Height(440).Gap(12).AlignItems(ui.Stretch).Children(func() {
			colors := codeColors(p)
			opts := richtext.EditorOptions{
				Label:      "HTML 代码",
				Font:       ui.Font{Family: "monospace", Size: Fs, LineHeight: 1.6},
				NoMarkdown: true,
				Theme:      &richtext.Theme{Text: p.Text, Muted: p.Text3, Caret: p.Accent},
				Spans: func(_ int, _ richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
					return codeSpans(spans, "html", colors)
				},
			}
			if p.Dark {
				opts.SpansVersion = 1
			}
			ui.Box(c).Grow(1).Basis(0).MinWidth(0).Padding(8, 0, 8, 12).Radius(Radius).Background(p.Surface2).
				AlignItems(ui.Stretch).Children(func() {
				ed := richtext.EditorBase(c.Key(he), he.code, opts).Grow(1)
				if he.focus {
					ed.Focus()
					he.focus = false
				}
				if ed.Changed() {
					he.changedAt = c.Now()
				}
			})
			box := ui.Box(c.Key("html-preview")).Grow(1).Basis(0).MinWidth(0).Radius(Radius).Border(1, p.Border).
				Background(p.BgMain).AlignItems(ui.Stretch)
			box.Children(func() {
				if preview != nil {
					ui.WebView(c, preview).Grow(1)
				} else {
					Txt(c, "预览", FsSm, p.Text4).Margin(12)
				}
			})
		})
	}, func() {
		if ui.Button(c, "在网页编辑器中编辑").Clicked() {
			he.open = false
			a.toPage(nd)
		}
		ui.Box(c).Grow(1)
		if ui.Button(c, "取消").Clicked() {
			he.open = false
		}
		if ui.PrimaryButton(c, "完成").Clicked() {
			done = true
		}
	})
	// The preview runs the code as it opens, and after a pause in typing.
	if !he.changedAt.IsZero() {
		if wait := he.changedAt.Add(htmlPreviewDelay).Sub(c.Now()); wait > 0 {
			c.After(wait)
		} else if code := he.text(); code != he.shown {
			run(code)
		}
	} else if he.shown != "" && preview != nil && !he.loaded {
		he.loaded = true
		run(he.shown)
	}
	if done {
		a.saveHTML(c, nd)
		he.open = false
	}
	if !he.open {
		nd.html = nil
	}
}

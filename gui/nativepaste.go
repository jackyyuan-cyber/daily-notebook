package gui

import (
	"encoding/json"
	"regexp"
	"strings"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Pasting Markdown in the native editor (markdownPaste.ts): plain text that
// reads as Markdown pastes as its formatting, headings, lists, tasks,
// quotes, code, links and pictures, and a toast offers it back as the text
// it was (粘贴为纯文本). A rich clipboard, as a web page's or the editor's
// own, pastes as the editor pastes it; a block of code takes the text as
// it is; ⌥⇧⌘V pastes plain text, as everywhere.

var (
	mdBlockRe  = regexp.MustCompile(`(?m)^(#{1,6}\s|\s*[-*+]\s|\s*\d+[.)]\s|>\s?|` + "```" + `|\|.+\||\s*[-*+]\s\[[ xX]\]\s)`)
	mdInlineRe = regexp.MustCompile("(\\*\\*[^*\\n]+\\*\\*|`[^`\\n]+`|\\[[^\\]\\n]+\\]\\([^)\\s]+\\)|~~[^~\\n]+~~|==[^=\\n]+==)")
)

// looksLikeMarkdown is markdownPaste.ts's: a line that starts a block, or
// lines with an inline mark.
func looksLikeMarkdown(s string) bool {
	return mdBlockRe.MatchString(s) || strings.Contains(s, "\n") && mdInlineRe.MatchString(s)
}

// nativePasted is a paste as Markdown the toast can take back: the text it
// was, and the document's version after it.
type nativePasted struct {
	plain   string
	version uint64
	told    bool
}

// pasteMarkdown pastes plain text that reads as Markdown as its formatting,
// reporting whether it did; false leaves the paste to the editor.
func (a *App) pasteMarkdown(svc ui.Services, nd *nativeDoc) bool {
	d := svc.ReadClipboardData(richtext.Format, transfer.HTML, richtext.RTF, transfer.Markdown, transfer.Text)
	for _, f := range []transfer.Format{richtext.Format, transfer.HTML, richtext.RTF, transfer.Markdown} {
		if b, err := d.Read(f); err == nil && len(b) > 0 {
			return false
		}
	}
	b, err := d.Read(transfer.Text)
	s := string(b)
	if err != nil || s == "" {
		s = svc.ReadClipboard()
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !looksLikeMarkdown(s) {
		return false
	}
	anchor, caret := nd.rt.Selection()
	start, end := min(anchor, caret), max(anchor, caret)
	if nd.rt.Text().ParagraphStyleAt(start).CodeBlock {
		return false // code stays verbatim
	}
	t := markdownPictures(richtext.ParseMarkdown(s))
	nd.images = append(nd.images, a.nativeImages(t, nativeTextW(a.WideDoc))...)
	nd.rt.Edit(func(e *richtext.Edit) {
		e.Replace(start, end, t)
		e.Select(start+t.Len(), start+t.Len())
	})
	nd.pasted = &nativePasted{plain: s, version: nd.rt.Version()}
	nd.slash.picked = true // an edit of the app's, which Changed doesn't report
	return true
}

// markdownPictures makes the pictures of pasted Markdown that stand alone
// in their paragraphs the page's image blocks, carried whole, which the
// editor shows as it shows those of the page; one inside a line has no
// place in a note's JSON, and keeps its text.
func markdownPictures(t richtext.Text) richtext.Text {
	for _, p := range t.Paragraphs() {
		if len(p.Runs) != 1 || p.Runs[0].Attributes.Attachment == nil {
			continue
		}
		att := p.Runs[0].Attributes.Attachment
		if att.Data != nil || att.URL == "" {
			continue
		}
		st := p.Style
		if st.Heading != 0 || st.List != richtext.NoList || st.Quote || st.CodeBlock {
			continue
		}
		// As the editor writes an image block: its attributes in the
		// schema's order, the size unknown (0) until the page measures it.
		src, _ := json.Marshal(att.URL)
		alt, _ := json.Marshal(att.Name)
		// The Text was parsed just now: its attachment is the paste's own.
		att.Data = richdoc.Block(`{"type":"image","attrs":{"attachment":null,"src":` + string(src) + `,"alt":` + string(alt) + `,"width":0,"height":0,"widthPct":null}}`)
	}
	return t
}

// nativePasteToast offers a paste as Markdown back as plain text, once,
// while nothing else changed the document.
func (a *App) nativePasteToast(c *ui.Context, nd *nativeDoc) {
	pd := nd.pasted
	if pd == nil || pd.told {
		return
	}
	pd.told = true
	c.ToastAction("已按 Markdown 粘贴", "粘贴为纯文本", func() {
		if nd.pasted != pd || nd.rt.Version() != pd.version {
			return
		}
		// Undone, the paste leaves the text and the caret as they were; the
		// text goes in as the editor pastes plain text.
		nd.rt.Undo()
		nd.rt.InsertText(pd.plain)
		nd.pasted = nil
		a.nativeChanged(c, nd, false)
		a.Invalidate()
	})
}

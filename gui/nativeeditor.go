package gui

import (
	"log"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"

	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/richdoc"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The native editor: a note or a journal day edited in MyGo's own rich
// text editor, drawn with the rest of the window, instead of the Tiptap page
// in a web view. It is the second step of moving off the web view, behind
// a switch while it grows: it opens the documents whose every block it can
// edit (internal/richdoc: text, headings, lists, tasks, quotes, code), and
// leaves the others, with pictures, files, tables and the like, to the
// page. What it saves is the page's JSON, with the text, tags and open tasks
// the page derives (mcptools.DocPatch), so sync, search, the todo overview
// and the iOS app see no difference.

// NativeEditor turns the native editor on: DN_NATIVE_EDITOR=1 in the
// environment, for development. Off, every document opens in the page.
var NativeEditor = os.Getenv("DN_NATIVE_EDITOR") == "1"

// nativeSaveDelay is how long typing goes on before it is saved.
const nativeSaveDelay = 500 * time.Millisecond

// nativeDoc is a document open in the native editor.
type nativeDoc struct {
	id, date string // the note's ID (a journal day's once it has one), the day's date
	journal  bool
	doc      *richdoc.Doc
	rt       *richtext.Document
	// stored and storedTitle are what the store held when last read or
	// written: a change from elsewhere (sync, the MCP server) shows when
	// the store holds something else.
	stored, storedTitle string
	title               string
	dirty, titleDirty   bool
	saveAt              time.Time
	words               int
	wordsAt             uint64
	focusText           bool // Return in the title: the text takes the keyboard
}

// nativeDocs are the documents the native editor opened, by docKey.
func (a *App) nativeDocs() map[string]*nativeDoc {
	return *Local(a, "native-docs", func() *map[string]*nativeDoc { m := map[string]*nativeDoc{}; return &m })
}

func docKey(d EditorDoc) string {
	if d.Kind == "journal" {
		return "journal:" + d.Date
	}
	return "note:" + d.ID
}

// nativePane shows the document of pane ("main" or "split") in the native
// editor and reports true, when the switch is on and the editor can hold
// every block of it; false leaves it to the page.
func (a *App) nativePane(c *ui.Context, pane string) bool {
	if !NativeEditor || a.Store == nil {
		return false
	}
	d := a.docFor(pane)
	if d.Kind == "" {
		return false
	}
	key := docKey(d)
	// Leaving a document saves what is pending in it at once.
	shown := Local(a, "native-shown-"+pane, func() *string { s := ""; return &s })
	if *shown != key {
		a.flushNative(c.Now(), true)
		*shown = key
	}
	note := Load(a, "native:"+key, func() (*store.Note, error) {
		if d.Kind == "journal" {
			return a.Store.FindJournal(d.Date)
		}
		return a.Store.GetNote(d.ID)
	})
	if d.Kind == "note" && (note == nil || note.DeletedAt != nil) {
		return false // the page says the note is gone
	}
	docs := a.nativeDocs()
	nd := docs[key]
	content, title := "", ""
	if note != nil {
		content, title = note.Content, note.Title
	}
	if nd == nil {
		doc := richdoc.Parse(content)
		if carries(doc.Text) {
			return false
		}
		nd = &nativeDoc{id: d.ID, date: d.Date, journal: d.Kind == "journal", doc: doc, rt: richtext.NewDocument(doc.Text),
			stored: content, storedTitle: title, title: title}
		if note != nil {
			nd.id = note.ID
		}
		docs[key] = nd
	} else if content != nd.stored && !nd.dirty {
		// Changed elsewhere, as by a sync: show what the store holds now.
		doc := richdoc.Parse(content)
		if carries(doc.Text) {
			delete(docs, key)
			return false
		}
		nd.doc, nd.stored = doc, content
		nd.rt.SetText(doc.Text)
	}
	if title != nd.storedTitle && !nd.titleDirty {
		nd.title, nd.storedTitle = title, title
	}
	a.nativeView(c, pane, d, nd)
	a.flushNative(c.Now(), false)
	if pane == "main" {
		if v := nd.rt.Version(); v != nd.wordsAt || nd.wordsAt == 0 {
			nd.words, nd.wordsAt = countWords(nd.rt.Text().PlainText()), v
		}
		a.Doc = &DocStats{Words: nd.words, Saving: nd.dirty || nd.titleDirty}
	}
	return true
}

// carries reports whether t holds a block the native editor carries whole,
// which only the page edits.
func carries(t richtext.Text) bool {
	for _, p := range t.Paragraphs() {
		if _, ok := richdoc.Carried(p); ok {
			return true
		}
	}
	return false
}

// nativeView draws the document: its title (a note's, editable) or its
// date (a journal day's), and the text, in the page's column.
func (a *App) nativeView(c *ui.Context, pane string, d EditorDoc, nd *nativeDoc) {
	p := a.P()
	col := ui.Column(c.Key("native-" + pane)).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Background(p.BgMain)
	// The text's column: 720 wide less the page's padding of 48, or 1120 in
	// 宽版, centered, the scroll bar at the pane's edge.
	maxW := float32(720)
	if d.Wide {
		maxW = 1120
	}
	side := max(float32(24), (col.LayoutBounds().W-maxW)/2+48)
	col.Children(func() {
		head := ui.Column(c).Padding(32, side, 0, side).Gap(4).Shrink(0).AlignItems(ui.Stretch)
		head.Children(func() {
			if nd.journal {
				a.nativeDayHead(c, nd.date)
				return
			}
			in := ui.TextInput(c.Key("title"), &nd.title).Placeholder("无标题").Label("标题").FontSize(FsH1).FontWeight(600).
				Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).Height(FsH1 * 1.3)
			if in.Changed() {
				a.nativeChanged(c, nd, true)
			}
			if in.Submitted() {
				// Return in the title goes on in the text.
				nd.rt.SetSelection(0, 0)
				nd.focusText = true
			}
		})
		ui.Box(c).Height(1).Margin(12, side, 16, side).Background(p.Border).Shrink(0)
		// Editor, not EditorBase, for its padding, which keeps the scroll
		// bar at the pane's edge; its text area's look taken away.
		opts := a.nativeOptions()
		opts.Theme.Padding = [2]float32{side, 0}
		ed := richtext.Editor(c.Key("native-text-"+pane), nd.rt, opts).Grow(1).MinHeight(0).
			Background(p.BgMain).Border(0, ui.Transparent).Radius(0)
		if nd.focusText {
			ed.Focus()
			nd.focusText = false
		}
		if ed.Changed() {
			a.nativeChanged(c, nd, false)
		}
	})
}

// nativeDayHead is a journal day's heading: 11月30日, then 周一 · 2026年.
func (a *App) nativeDayHead(c *ui.Context, date string) {
	p := a.P()
	day, err := time.Parse("2006-01-02", date)
	if err != nil {
		Txt(c, date, FsH1, p.Text).FontWeight(600)
		return
	}
	wd := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[day.Weekday()]
	ui.Row(c).Gap(12).AlignItems(ui.Baseline).Children(func() {
		Txt(c, day.Format("1月2日"), FsH1, p.Text).FontWeight(600)
		Txt(c, wd+" · "+day.Format("2006年"), Fs, p.Text3)
	})
}

// nativeOptions are the editor's look: the page's body of 15 on lines of
// 1.7, headings of 22, 18 and 16, #tags in the accent.
func (a *App) nativeOptions() richtext.EditorOptions {
	p := a.P()
	h := func(size float32, above, below float32) richtext.HeadingStyle {
		return richtext.HeadingStyle{Size: size / FsLg, Weight: 600, LineHeight: 1.4, Top: above, Bottom: below}
	}
	return richtext.EditorOptions{
		Label:       "正文",
		Placeholder: "写点什么",
		Font:        ui.Font{Size: FsLg, LineHeight: 1.7},
		Theme: &richtext.Theme{
			Text: p.Text, Muted: p.Text3, Link: p.Accent, Caret: p.Accent,
			Headings:         [6]richtext.HeadingStyle{h(FsH2, 1.3, 0.3), h(FsH3, 1.2, 0.25), h(16, 1.1, 0.2)},
			ParagraphSpacing: 0.5,
			Marker:           p.Text3, Checkbox: p.Accent,
			QuoteBar: p.BorderStrong, QuoteText: p.Text2, QuoteBarWidth: 2,
		},
		Spans: func(_ int, st richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
			if st.CodeBlock {
				return spans
			}
			return tagSpans(spans, p.Accent)
		},
	}
}

// tagRe is the page's TAG_RE (editor/.../tags.ts): a # after a space or
// the start, up to punctuation.
var tagRe = regexp.MustCompile(`(^|\s)(#[^\s#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)`)

// tagSpans colors the #tags in spans, as the page does, but for those
// all digits (#1234, an issue's number).
func tagSpans(spans []ui.Span, color ui.Color) []ui.Span {
	var out []ui.Span
	for _, s := range spans {
		if s.Font != "" && strings.Contains(strings.ToLower(s.Font), "mono") {
			out = append(out, s)
			continue
		}
		rest := s.Text
		for {
			m := tagRe.FindStringSubmatchIndex(rest)
			if m == nil {
				break
			}
			start, end := m[4], m[5]
			if allDigits(rest[start+1 : end]) {
				// Not a tag; keep looking after it.
				t := s
				t.Text = rest[:end]
				out = append(out, t)
				rest = rest[end:]
				continue
			}
			if start > 0 {
				t := s
				t.Text = rest[:start]
				out = append(out, t)
			}
			t := s
			t.Text, t.Color = rest[start:end], color
			out = append(out, t)
			rest = rest[end:]
		}
		if rest != "" {
			t := s
			t.Text = rest
			out = append(out, t)
		}
	}
	return out
}

func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// nativeChanged notes an edit to save once typing pauses: in a frame of
// the pane's, or from a timer while the window shows something else.
func (a *App) nativeChanged(c *ui.Context, nd *nativeDoc, title bool) {
	if title {
		nd.titleDirty = true
	} else {
		nd.dirty = true
	}
	nd.saveAt = c.Now().Add(nativeSaveDelay)
	c.After(nativeSaveDelay)
	if a.Win != nil {
		time.AfterFunc(nativeSaveDelay+50*time.Millisecond, func() { a.Update(func() { a.flushNative(time.Now(), false) }) })
	}
}

// flushNative saves the documents whose typing paused by at, the window's
// time, or every edited one when all (before a sync reads the store, or as
// a pane leaves its document).
func (a *App) flushNative(at time.Time, all bool) {
	for _, nd := range a.nativeDocs() {
		if (nd.dirty || nd.titleDirty) && (all || !at.Before(nd.saveAt)) {
			a.saveNative(nd)
		}
	}
}

// saveNative writes a document as the page would: its JSON with its text,
// tags and open tasks, and a note's title.
func (a *App) saveNative(nd *nativeDoc) {
	if nd.titleDirty && !nd.journal {
		if err := a.Store.SetNoteTitle(nd.id, nd.title); err != nil {
			log.Printf("gui: saving a title: %v", err)
			return
		}
		nd.titleDirty, nd.storedTitle = false, nd.title
		a.Rev++ // the lists show the title; and the next read is this
	}
	if !nd.dirty {
		return
	}
	content, err := nd.doc.Encode(nd.rt.Text())
	if err != nil {
		log.Printf("gui: writing a document: %v", err)
		return
	}
	patch, err := mcptools.DocPatch(content)
	if err != nil {
		log.Printf("gui: writing a document: %v", err)
		return
	}
	if nd.id == "" {
		// A journal day gets its note as something is first written in it.
		if nd.id, err = a.Store.EnsureJournal(nd.date); err != nil {
			log.Printf("gui: a journal day: %v", err)
			return
		}
	}
	if err := a.Store.SaveNoteContent(nd.id, patch); err != nil {
		log.Printf("gui: saving a document: %v", err)
		return
	}
	nd.dirty, nd.stored = false, patch.Content
	// What the store holds now is read again, as the page's Editor.Changed
	// has it: the lists show it, and the pane doesn't take the old text
	// read before for a change from elsewhere.
	a.Rev++
}

// countWords is the page's countWords: CJK characters one by one, other
// words by the spaces between them.
func countWords(s string) int {
	n, inWord := 0, false
	for _, r := range s {
		switch {
		case r >= 0x3400 && r <= 0x9fff || r >= 0xf900 && r <= 0xfaff:
			n++
			inWord = false
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '\'' || r == '-'):
			if !inWord {
				n++
			}
			inWord = true
		default:
			inWord = false
		}
	}
	return n
}

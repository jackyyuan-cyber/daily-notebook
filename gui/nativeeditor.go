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
// in a web view. It opens the documents whose every block it edits or shows
// (internal/richdoc: text, headings, lists, tasks, quotes, code; tables,
// pictures, cards and Mermaid diagrams carried whole) and leaves the others, as those with
// merged cells, to the page, which also takes a document the user hands it, to edit what
// only it edits. What it saves is the page's JSON, with the text, tags and
// open tasks the page derives (mcptools.DocPatch), so sync, search, the todo
// overview and the iOS app see no difference.

// NativeEditor turns the native editor on, as it is unless
// DN_NATIVE_EDITOR=0 is in the environment: off, every document opens in
// the page.
var NativeEditor = os.Getenv("DN_NATIVE_EDITOR") != "0"

// nativeSaveDelay is how long typing goes on before it is saved.
const nativeSaveDelay = 500 * time.Millisecond

// nativeDoc is a document open in the native editor.
type nativeDoc struct {
	id, date string // the note's ID (a journal day's once it has one), the day's date
	journal  bool
	doc      *richdoc.Doc
	rt       *richtext.Document
	images   []*nativeImage                        // the pictures of the text, in its order
	pics     map[*richtext.Attachment]*nativeImage // every picture the document had, which an undo brings back
	picsAt   uint64                                // the version the pictures were looked for in
	pic      picTools                              // the tools of the picture under the pointer
	colW     float32                               // the text's column as the pane has it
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
	focusTitle          bool // a new note: the caret starts in its title
	trashed             bool // moved to the trash, not left empty
	slash               slashState
	ask                 *mdAsk           // the question about Markdown files on their way in
	headings            []outlineHeading // the outline's, read at headingsAt
	headingsAt          uint64
	langs               []string // the code's languages by paragraph, read at langsAt
	langsAt             uint64
	kinds               []paraKind // the paragraphs' kinds, read at kindsAt (nativetype.go)
	kindsAt             uint64
	spansGen            int
	pasted              *nativePasted // the last paste as Markdown, which the toast takes back
	tables              map[*richtext.Attachment]*nativeTable
	tablesAt            uint64                              // the version the tables, cards and rules were looked for in
	rules               []*richtext.Attachment              // the rules of the text
	rooms               map[*richtext.Attachment]blockRoom  // the blocks in lines narrower than the column
	cell                *cellEdit                           // the cell being edited
	hover               *tableCell                          // the cell under the pointer
	press               *cellPress                          // the press on a table that lasts
	spots               map[*richtext.Attachment]*cardSpot  // the HTML blocks' cards, which a click opens
	videos              map[*richtext.Attachment]*videoSpot // the videos that play here (nativevideo.go)
	html                *htmlEdit                           // the HTML block being edited
	charts              map[*richtext.Attachment]*chartSpot // the Mermaid diagrams, which a click opens
	chart               *chartEdit                          // the diagram being edited
	scroll              ui.ScrollState                      // the page's, heading and text
	textTop             float32                             // where the text starts on the page
	revealed            [3]uint64                           // the version and selection the page last scrolled to
	keyed               bool                                // a key went to the text since
	viewH               float32                             // how much of the page the pane shows
	edited              bool                                // a key of writing changed the text (nativekeys.go)
	typed               typedState                          // the text as the last frame left it
	dragFrom            float32                             // where in the pane the press on the text began, and
	dragging            bool                                // whether it has moved since: a selection dragged
	dragAt              time.Time                           // when the page last scrolled under it
	backspaceAt         time.Time                           // when ⌫ was last pressed in the text
}

// codeLanguage is the language of paragraph i, a line of code: read for
// the text's version, and the editor's spans laid out again when the
// languages of the lines changed, as a block split in two.
func (nd *nativeDoc) codeLanguage(i int) string {
	if v := nd.rt.Version(); v != nd.langsAt || nd.langs == nil {
		langs := nd.doc.CodeLanguages(nd.rt.Text())
		if strings.Join(langs, "\x00") != strings.Join(nd.langs, "\x00") && nd.langs != nil {
			nd.spansGen++
		}
		nd.langs, nd.langsAt = langs, v
	}
	if i < len(nd.langs) {
		return nd.langs[i]
	}
	return ""
}

// empty reports whether the document holds nothing: no title, no text, no
// picture. A note left so is discarded.
func (nd *nativeDoc) empty() bool {
	if strings.TrimSpace(nd.title) != "" {
		return false
	}
	for _, p := range nd.rt.Text().Paragraphs() {
		for _, r := range p.Runs {
			if r.Attributes.Attachment != nil || strings.TrimSpace(r.Text) != "" {
				return false
			}
		}
	}
	return true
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
// editor and reports true, when the switch is on and the editor can show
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
	if a.pageDocs()[key] {
		return false // handed to the page, to edit what only it edits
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
	textW := nativeTextW(d.Wide)
	if nd != nil && nd.colW > 0 {
		textW = nd.colW // the column as the pane has it
	}
	if nd == nil {
		doc := richdoc.Parse(content)
		if pageOnly(doc.Text) {
			return false
		}
		nd = &nativeDoc{id: d.ID, date: d.Date, journal: d.Kind == "journal", doc: doc, rt: richtext.NewDocument(doc.Text),
			stored: content, storedTitle: title, title: title, slash: slashState{closed: -1}}
		a.nativeImages(nd, doc.Text, textW)
		a.nativeCards(nd, doc.Text, textW)
		a.nativeTables(nd, doc.Text, textW)
		// It opens at its top: a new Document has its caret at the end,
		// which the editor would scroll to.
		nd.rt.SetSelection(0, 0)
		if note != nil {
			nd.id = note.ID
		}
		// A new note opens with the caret in its title, as the page's.
		nd.focusTitle = pane == "main" && !nd.journal && nd.empty()
		docs[key] = nd
	} else if content != nd.stored && !nd.dirty {
		// Changed elsewhere, as by a sync: show what the store holds now.
		doc := richdoc.Parse(content)
		if pageOnly(doc.Text) {
			nd.closeVideos()
			delete(docs, key)
			return false
		}
		nd.doc, nd.stored = doc, content
		// The pictures read go on with the blocks that still show them.
		was := nd.images
		nd.pics, nd.pic = nil, picTools{}
		a.nativeImages(nd, doc.Text, textW)
		keepBitmaps(was, nd.images)
		nd.tables, nd.cell, nd.spots, nd.html, nd.charts, nd.chart = nil, nil, nil, nil, nil, nil
		nd.closeVideos()
		a.nativeCards(nd, doc.Text, textW)
		a.nativeTables(nd, doc.Text, textW)
		nd.rt.SetText(doc.Text)
	}
	if nd.journal && !nd.dirty {
		// A day's entry trashed starts the day over; restored, it is back.
		nd.id = ""
		if note != nil {
			nd.id = note.ID
		}
	}
	if title != nd.storedTitle && !nd.titleDirty {
		nd.title, nd.storedTitle = title, title
	}
	if v := nd.rt.Version(); v != nd.wordsAt || nd.wordsAt == 0 {
		nd.words, nd.wordsAt = countWords(nd.rt.Text().PlainText()+tablesText(nd)), v
	}
	a.nativeView(c, pane, d, nd, note)
	a.flushNative(c.Now(), false)
	if pane == "main" {
		a.Doc = &DocStats{Words: nd.words, Saving: nd.dirty || nd.titleDirty}
	}
	return true
}

// nativeTextW is the width of the text's column at its widest: the page's
// 720, or 1120 in 宽版, less its padding. A pane narrower than that has a
// narrower column (nativeDoc.colW), which pictures, cards and tables are
// sized to.
func nativeTextW(wide bool) float32 {
	if wide {
		return 1120 - 96
	}
	return 720 - 96
}

// blockW is the width the document's cards and tables are sized to: the
// text's column as the pane has it, or at its widest until a pane shows it.
func (a *App) blockW(nd *nativeDoc) float32 {
	if nd.colW > 0 {
		return nd.colW
	}
	return nativeTextW(a.WideDoc)
}

// refreshBlocks looks for the tables, cards and rules again when the text
// changed, as by a paste, an undo or the / menu, and sizes them all to the
// pane's column.
func (a *App) refreshBlocks(nd *nativeDoc) {
	if v := nd.rt.Version(); v != nd.tablesAt {
		nd.tablesAt = v
		a.nativeTables(nd, nd.rt.Text(), nd.colW)
		a.nativeCards(nd, nd.rt.Text(), nd.colW)
		for att := range nd.rooms {
			if nd.spots[att] == nil && nd.tables[att] == nil && nd.charts[att] == nil && nd.videos[att] == nil {
				delete(nd.rooms, att)
			}
		}
	}
	a.sizeBlocks(nd, nd.colW)
}

// blockRoom is the width the editor had for a block in a line narrower than
// the column of colW, as one in a quote or a list.
type blockRoom struct{ w, colW float32 }

// noteRoom is told the box r a card or a table was drawn in: one narrower
// than the block is a line with less room than the column, which the block
// is sized to from the next frame on.
func (a *App) noteRoom(nd *nativeDoc, att *richtext.Attachment, r ui.Rect) {
	if nd.colW <= 0 || r.W >= att.Width-0.5 {
		return
	}
	if nd.rooms == nil {
		nd.rooms = map[*richtext.Attachment]blockRoom{}
	}
	nd.rooms[att] = blockRoom{w: r.W, colW: nd.colW}
	a.Invalidate()
}

// roomFor is the width a block has in a column of colW: the column's, or
// its line's when that was found narrower in this column.
func (nd *nativeDoc) roomFor(att *richtext.Attachment, colW float32) float32 {
	if rm, ok := nd.rooms[att]; ok {
		if rm.colW == colW {
			return min(colW, rm.w)
		}
		delete(nd.rooms, att) // another column: found again if it is still so
	}
	return colW
}

// sizeBlocks gives the cards, rules and tables the size they show at in a
// column of colW, and has the text laid out again when one changed, as the
// pane goes narrow with the assistant beside it. The editor shrinks a box
// wider than its column as it does a picture, its height with its width:
// a card would be squeezed flat, and a table, laid out again for the
// narrower column and taller for it, cut short. So none is ever wider than
// the column: a card is as wide and as tall as ever, a table as tall as its
// rows are in it.
func (a *App) sizeBlocks(nd *nativeDoc, colW float32) {
	if colW <= 0 {
		return
	}
	changed := false
	size := func(att *richtext.Attachment, w, h float32) {
		if dw, dh := w-att.Width, h-att.Height; dw > 0.5 || dw < -0.5 || dh > 0.5 || dh < -0.5 {
			att.Width, att.Height = w, h
			changed = true
		}
	}
	for att := range nd.spots {
		size(att, nd.roomFor(att, colW), nativeCardH)
	}
	for _, att := range nd.rules {
		size(att, colW, nativeRuleH)
	}
	for att, v := range nd.videos {
		w, h := videoSize(nd.roomFor(att, colW), v.ratio)
		size(att, w, h)
	}
	for att, s := range nd.charts {
		w := nd.roomFor(att, colW)
		size(att, w, a.chartHeight(s, w))
	}
	for att, nt := range nd.tables {
		w := nd.roomFor(att, colW)
		if d := nt.fit - w; d > 0.5 || d < -0.5 {
			a.layoutTable(nt, w)
		}
		size(att, nt.width, nt.height())
	}
	if changed {
		// The editor keeps a paragraph's layout while its runs are the
		// same: the spans' version has it laid out again.
		nd.spansGen++
		a.Invalidate()
	}
}

// nativeLeave saves the documents no pane shows any more and forgets them;
// a note left with nothing in it is discarded, as the page discards it.
// The window calls it after building each frame.
func (a *App) nativeLeave() {
	docs, page := a.nativeDocs(), a.pageDocs()
	if len(docs)+len(page) == 0 || a.Store == nil {
		return
	}
	shown := map[string]bool{}
	for _, pane := range []string{"main", "split"} {
		if d := a.docFor(pane); d.Kind != "" {
			shown[docKey(d)] = true
		}
	}
	// A document handed to the page comes back to the native editor once
	// no pane shows it.
	for key := range page {
		if !shown[key] {
			delete(page, key)
		}
	}
	for key, nd := range docs {
		if shown[key] {
			continue
		}
		a.saveNative(nd)
		nd.closeVideos()
		delete(docs, key)
		if nd.journal || nd.trashed || nd.id == "" || !nd.empty() {
			continue
		}
		if gone, _ := a.Store.DiscardIfEmpty(nd.id); gone {
			id := nd.id
			a.CloseTabsFor(func(t Tab) bool { return t.IsNote() && t.ID == id })
			a.Rev++
		}
	}
}

// pageDoc is what the page of pane is told to show: nothing while the
// native editor shows the pane's document. Hidden, the page would still
// load it, and take the keyboard for a new note, report its length over
// the native editor's and discard it as empty with the native editor's
// text unsaved.
func (a *App) pageDoc(pane string) EditorDoc {
	d := a.docFor(pane)
	if d.Kind != "" && a.nativeDocs()[docKey(d)] != nil {
		d.Kind, d.ID, d.Date = "", "", ""
	}
	return d
}

// pageDocs are the documents handed to the page, by docKey, while a pane
// shows them.
func (a *App) pageDocs() map[string]bool {
	return *Local(a, "page-docs", func() *map[string]bool { m := map[string]bool{}; return &m })
}

// toPage hands a document to the page, to edit what only the page edits,
// as a table or a video: what is pending saves first, and the page, which
// may hold the document from before, reads it again.
func (a *App) toPage(nd *nativeDoc) {
	key := "note:" + nd.id
	if nd.journal {
		key = "journal:" + nd.date
	}
	a.saveNative(nd)
	nd.closeVideos()
	delete(a.nativeDocs(), key)
	a.pageDocs()[key] = true
	if nd.id != "" {
		a.DocsReplaced([]string{nd.id})
	}
}

// nativeView draws the document: its title (a note's, editable) and line
// of folder, time and tags, or its date (a journal day's), and the text,
// in the page's column, with the buttons at the pane's top right.
func (a *App) nativeView(c *ui.Context, pane string, d EditorDoc, nd *nativeDoc, note *store.Note) {
	p := a.P()
	// The pane: the text, and a note's outline to its right when shown and
	// there is room for both (the page's doc-body, under 640 wide).
	row := ui.Row(c.Key("native-" + pane)).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch).Background(p.BgMain)
	outline := a.Outline && !nd.journal && !a.Focus && row.LayoutBounds().W > 640
	row.Children(func() {
		a.nativeColumn(c, pane, d, nd, note)
		if outline {
			a.nativeOutline(c, nd)
		}
		a.nativeActions(c, pane, nd, note)
	})
}

// nativeColumn is the text's column, with its heading.
func (a *App) nativeColumn(c *ui.Context, pane string, d EditorDoc, nd *nativeDoc, note *store.Note) {
	p := a.P()
	col := ui.Column(c.Key("native-col-" + pane)).Grow(1).MinHeight(0).MinWidth(0).AlignItems(ui.Stretch)
	// The text's column: 720 wide less the page's padding of 48, or 1120 in
	// 宽版, centered, the scroll bar at the pane's edge.
	maxW := float32(720)
	if d.Wide {
		maxW = 1120
	}
	side := max(float32(24), (col.LayoutBounds().W-maxW)/2+48)
	// The heading and the text scroll as one page, in the app's scroll
	// container, which glides on the wheel's notches as a browser does:
	// the editor is as tall as its text, and draws only what shows.
	col.Children(func() {
		sc := ui.Scroll(c.Key("native-scroll-" + pane)).Grow(1).MinHeight(0).MinWidth(0).TrackScroll(&nd.scroll)
		viewH := sc.LayoutBounds().H
		nd.viewH = viewH
		sc.Children(func() {
			page := ui.Column(c.Key("native-page")).FillWidth().AlignItems(ui.Stretch).MinHeight(viewH)
			// The page around the text, as under a short note, has the
			// note's settings for a context menu; the text has them too.
			if !nd.journal && note != nil {
				page.ContextMenu(func(m *ui.Menu) { a.nativeViewItems(m, nd, note) })
			}
			// Files dropped from Finder go in at the caret.
			if files := page.DroppedFiles(); files != nil {
				a.putFiles(nd, files)
			}
			// The text's column as the pane has it, which the pictures are
			// sized to: those an edit of the app's put in, as one picked or
			// dropped, are known before the text is laid out.
			nd.colW = nativeTextW(d.Wide)
			if w := col.LayoutBounds().W; w > 0 {
				nd.colW = min(nd.colW, w-2*side)
			}
			a.refreshImages(c, nd)
			// Cards and tables too: none is ever wider than the column.
			a.refreshBlocks(nd)
			page.Children(func() {
				head := ui.Column(c).Padding(32, side, 0, side).Gap(8).Shrink(0).AlignItems(ui.Stretch)
				head.Children(func() {
					if nd.journal {
						a.nativeDayHead(c, nd.date)
						return
					}
					in := ui.TextInput(c.Key("title"), &nd.title).Placeholder("无标题").Label("标题").FontSize(FsH1).FontWeight(600).
						Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).Height(FsH1 * 1.3)
					if nd.focusTitle {
						in.Focus()
						nd.focusTitle = false
					}
					if in.Changed() {
						a.nativeChanged(c, nd, true)
					}
					if in.Submitted() || in.Shortcut(0, ui.KeyDown) {
						// Return in the title goes on in the text, and so
						// does ↓, as ↑ on the text's first line comes back.
						nd.rt.SetSelection(0, 0)
						nd.focusText = true
					}
					if note != nil {
						a.nativeMeta(c, nd, note)
					}
				})
				// 液态玻璃 keeps one rule, between the list and the text: room here
				// where the page's doc-meta rule was.
				ui.Box(c).Margin(0, side, 28, side).Shrink(0)
				// Editor, not EditorBase, for its padding, which keeps the text
				// in the column and the scroll bar at the pane's edge; its text
				// area's look taken away.
				opts := a.nativeOptions()
				opts.Theme.Padding = [2]float32{side, 0}
				opts.NoScrollbar = true
				opts.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
					return a.askKey(nd, key, mods) || nd.slash.key(nd.rt, key, mods) || a.writingKey(nd, key, mods)
				}
				opts.Menu = func(m *ui.Menu) { a.nativeMenu(c, m, nd, note) }
				svc := c.Services()
				opts.OnCommand = func(name string) bool {
					return name == "paste" && (a.pasteImage(svc, nd) || a.pasteMarkdown(svc, nd))
				}
				slashKey := opts.OnKey
				opts.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
					nd.keyed = true // the caret moves by the keys: the page follows it
					if key == ui.KeyV && mods == ui.Cmd && (a.pasteImage(svc, nd) || a.pasteMarkdown(svc, nd)) {
						return true
					}
					return slashKey(key, mods)
				}
				// Code colored by its block's language (nativecode.go), read again
				// as the text changes, and only once a line of code is drawn.
				colors, tags := codeColors(p), opts.Spans
				opts.Spans = func(i int, st richtext.ParagraphStyle, spans []ui.Span) []ui.Span {
					if !st.CodeBlock {
						return tags(i, st, spans)
					}
					lang := nd.codeLanguage(i)
					if lang == "" && proseLine(spans) {
						return spans
					}
					return codeSpans(spans, lang, colors)
				}
				opts.Space = nd.blockSpace
				opts.SpansVersion = nd.spansGen * 2
				if p.Dark {
					opts.SpansVersion++
				}
				box := ui.Box(c.Key("native-box-" + pane)).Shrink(0).AlignItems(ui.Stretch)
				// Where the text starts on the page, and how much of it the pane
				// shows, as the last frame laid them out.
				nd.textTop = box.Bounds().Y - page.Bounds().Y
				shownTop := nd.scroll.Y - nd.textTop
				shownBottom := shownTop + viewH
				box.Children(func() {
					h, ok := nd.rt.ContentHeight()
					if !ok {
						h = float32(nd.rt.Text().ParagraphCount()) * FsLg * 1.7 * 1.5 // till it's laid out
					}
					ed := richtext.Editor(c.Key("native-text-"+pane), nd.rt, opts).Height(h).
						Background(p.BgMain).Border(0, ui.Transparent).Radius(0)
					if nd.focusText {
						ed.Focus()
						nd.focusText = false
					}
					if ed.Changed() {
						a.nativeChanged(c, nd, false)
					}
					// The question about Markdown files goes as the text is
					// typed in, and its files with it.
					if nd.ask != nil && ed.Changed() {
						nd.ask = nil
					}
					if nd.ask != nil {
						a.nativeAsk(c, nd, box, shownTop, shownBottom, side)
					} else if ed.Focused() || nd.slash.over {
						a.nativeSlash(c, nd, box, shownTop, shownBottom)
					}
					a.revealCaret(nd, ed.Focused(), shownTop, viewH)
					// What the typing left: a mark of a Chinese keyboard's to
					// make a block of, formats that ended where they were typed.
					if nd.afterTyping(ed.Focused()) {
						nd.edited = true
					}
					if nd.slash.picked || nd.edited {
						nd.slash.picked, nd.edited = false, false
						a.nativeChanged(c, nd, false)
					}
					// A selection dragged to the pane's edge, or past it, scrolls
					// the page: the press lasts wherever the pointer goes.
					_, py, _ := ed.PointerPosition()
					button, pressed := ed.PressedButton()
					a.dragScroll(c, nd, pressed && button == 0, py, shownTop, viewH)
					if nd.slash.image {
						nd.slash.image = false
						a.pickImages(nd)
					}
					if nd.slash.file {
						nd.slash.file = false
						a.pickFiles(nd)
					}
					// Pictures come with edits too, as a paste or an undo.
					a.refreshImages(c, nd)
					// Tables and cards come with edits too, as a paste or the /
					// menu's.
					a.refreshBlocks(nd)
					if at := nd.slash.table; at > 0 {
						nd.slash.table = 0
						if t := nd.rt.Text(); at-1 < t.Len() {
							if att := t.AttributesAt(at - 1).Attachment; att != nil {
								a.editCell(nd, att, 0, 0)
							}
						}
					}
					a.nativeBlockInput(c, nd, ed, box, opts.Menu)
					a.nativePictureTools(c, nd, box, ed, shownTop, nd.colW)
					a.nativeCellEditor(c, nd, box, ed.Focused())
					a.nativeHTMLDialog(c, nd)
					if at := nd.slash.chart; at > 0 {
						nd.slash.chart = 0
						if t := nd.rt.Text(); at-1 < t.Len() {
							if att := t.AttributesAt(at - 1).Attachment; att != nil {
								a.editChart(nd, att)
							}
						}
					}
					a.nativeChartDialog(c, nd)
					a.nativePasteToast(c, nd)
				})
				// The room under the text, a screen's at least, as the page's: a
				// click there goes on at the end of the text.
				end := ui.Box(c.Key("native-end")).Grow(1).MinHeight(160).Cursor(ui.CursorText)
				if end.Clicked() {
					n := nd.rt.Text().Len()
					nd.rt.SetSelection(n, n)
					nd.focusText = true
					a.Invalidate()
				}
			})
		})
	})
}

// revealCaret scrolls the page to the caret, as a browser does while one
// types in a page, when the text changed or a key moved the caret: not for
// a click, which leaves the page where it is, nor for a selection made all
// at once (⌘A), which shows from where it is.
func (a *App) revealCaret(nd *nativeDoc, focused bool, shownTop, viewH float32) {
	anchor, caret := nd.rt.Selection()
	at := [3]uint64{nd.rt.Version(), uint64(anchor), uint64(caret)}
	was, keyed := nd.revealed, nd.keyed
	nd.revealed, nd.keyed = at, false
	if !focused || at == was || at[0] == was[0] && (!keyed || at[1] != was[1] && anchor != caret) {
		return
	}
	r, ok := nd.rt.CaretRect()
	if !ok || viewH <= 0 {
		return
	}
	const room = 48 // as much as shows around it
	switch {
	case r.Y-room < shownTop:
		nd.scroll.Y = max(0, nd.scroll.Y+r.Y-room-shownTop)
		if nd.scroll.Y < nd.textTop {
			nd.scroll.Y = 0 // the first lines show with the heading over them
		}
	case r.Y+r.H+room > shownTop+viewH:
		nd.scroll.Y += r.Y + r.H + room - shownTop - viewH
	default:
		return
	}
	a.Invalidate()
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
			return uprightHan(tagSpans(spans, p.Accent), p.Text2)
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

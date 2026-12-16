package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"image/color"
	"regexp"
	"strings"

	"daily-notebook/internal/richdoc"
	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The page's other objects in the native editor: a video, an HTML block, a
// spreadsheet, a PDF, a file and a link card stay their JSON, carried whole
// (internal/richdoc), and show as a card of their icon, name and a line
// about them, as the page's attachment card; a rule shows as a rule. They
// move and go with the text as one character; their own editing, as
// playing a video or changing a table, is the page's, which the more menu
// and the card's menu switch the document to.

// nativeCardTypes are the blocks the native editor shows as cards.
var nativeCardTypes = map[string]bool{
	"video": true, "htmlBlock": true, "sheet": true, "pdf": true, "attachment": true, "linkCard": true, "horizontalRule": true,
}

// nativeShows reports whether the native editor shows a block of type typ
// it carries whole: a picture, a card or a rule; it shows Mermaid diagrams
// too, which are code by their type (pageOnly). Other blocks carried whole hold text
// in a shape the editor has no paragraphs for, as a table or a list item of
// two paragraphs; documents with them stay the page's.
func nativeShows(typ string) bool { return typ == "image" || nativeCardTypes[typ] }

// card is what a card shows: an icon, a title, a line under it, and the web
// address it opens, if any.
type card struct {
	icon, title, sub, link string
	file                   string // the stored original's media name, once it is saved
}

// cardAttrs are the attributes of the blocks shown as cards, together.
type cardAttrs struct {
	Name, Title, Site, Href, Src, Embed, EmbedID, Code, Mime, File string
	Size, Pages                                                    float64
	Data                                                           *struct {
		Sheets []json.RawMessage `json:"sheets"`
	} `json:"data"`
}

func (c *cardAttrs) UnmarshalJSON(b []byte) error {
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	num := func(k string) float64 { n, _ := m[k].(float64); return n }
	*c = cardAttrs{Name: str("name"), Title: str("title"), Site: str("site"), Href: str("href"), Src: str("src"),
		Embed: str("embed"), EmbedID: str("embedId"), Code: str("code"), Mime: str("mime"), File: str("file"),
		Size: num("size"), Pages: num("pages")}
	if d, ok := m["data"].(map[string]any); ok {
		if sh, ok := d["sheets"].([]any); ok {
			c.Data = &struct {
				Sheets []json.RawMessage `json:"sheets"`
			}{Sheets: make([]json.RawMessage, len(sh))}
		}
	}
	return nil
}

var tagsRe = regexp.MustCompile(`<[^>]*>`)

// cardOf describes a block shown as a card.
func cardOf(raw json.RawMessage) card {
	var n struct {
		Type  string    `json:"type"`
		Attrs cardAttrs `json:"attrs"`
	}
	_ = json.Unmarshal(raw, &n)
	at := n.Attrs
	or := func(s, def string) string {
		if strings.TrimSpace(s) == "" {
			return def
		}
		return s
	}
	web := func(s string) string {
		if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
			return s
		}
		return ""
	}
	switch n.Type {
	case "video":
		c := card{icon: "film", title: or(at.Name, "视频"), sub: "视频", link: web(at.Src), file: at.File}
		switch at.Embed {
		case "youtube":
			c.sub, c.link = "YouTube", "https://www.youtube.com/watch?v="+at.EmbedID
		case "bilibili":
			c.sub, c.link = "B 站", "https://www.bilibili.com/video/"+at.EmbedID
		}
		if c.link != "" && at.Embed == "" {
			c.sub = c.link
		}
		return c
	case "htmlBlock":
		text := strings.Join(strings.Fields(html.UnescapeString(tagsRe.ReplaceAllString(at.Code, " "))), " ")
		return card{icon: "file-code-corner", title: "HTML", sub: or(text, "网页代码")}
	case "sheet":
		sub := "Excel"
		if at.Data != nil && len(at.Data.Sheets) > 1 {
			sub += fmt.Sprintf(" · %d 个工作表", len(at.Data.Sheets))
		}
		if at.Size > 0 {
			sub += " · " + fileSize(at.Size)
		}
		return card{icon: "file-spreadsheet", title: or(at.Name, "表格"), sub: sub, file: at.File}
	case "pdf":
		sub := "PDF"
		if at.Pages > 0 {
			sub += fmt.Sprintf(" · %d 页", int(at.Pages))
		}
		if at.Size > 0 {
			sub += " · " + fileSize(at.Size)
		}
		return card{icon: "file-text", title: or(at.Name, "PDF"), sub: sub, file: at.File}
	case "attachment":
		// The page's: the extension, then the size.
		sub := "文件"
		if i := strings.LastIndex(at.Name, "."); i >= 0 && i < len(at.Name)-1 {
			sub = strings.ToUpper(at.Name[i+1:])
		}
		if at.Size > 0 {
			sub += " · " + fileSize(at.Size)
		}
		return card{icon: "paperclip", title: or(at.Name, "文件"), sub: sub, file: at.File}
	case "linkCard":
		site := at.Site
		if site == "" {
			site = at.Href
		}
		return card{icon: "link", title: or(at.Title, at.Href), sub: site, link: web(at.Href)}
	}
	return card{icon: "file", title: n.Type}
}

// fileSize is 2 KB, 1.5 MB.
func fileSize(n float64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", int(n))
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", int(n/1024+0.5))
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", n/1024/1024), ".0") + " MB"
}

// nativeCardH is a card's height: 8 of padding around the icon's 32, and
// the border.
const nativeCardH = 50

// nativeRuleH is a rule's height: .prose hr, a line with 1.6em of room
// around it.
const nativeRuleH = 2 * 1.6 * FsLg

// cardSpot is a card as last drawn, in window DIPs, with its buttons, which
// a click on the card runs where it lands.
type cardSpot struct {
	rect    ui.Rect
	at      float32 // the page's scroll it was drawn there at (scrolledBlocks)
	shown   bool
	html    bool // an HTML block's: a click elsewhere on it opens its code
	buttons []cardButton
	hover   int // the button under the pointer, or -1
}

// cardButton is a button at a card's right: Quick Look, open, save, the
// page's FileActions; play a video, open a link, edit HTML.
type cardButton struct {
	icon, tip string
	off       bool // its file is not saved yet
	run       func(c *ui.Context)
}

// cardButtonSize is a button's square, as the page's .html-btn.
const cardButtonSize = 26

// buttonRect is the box of button i, in window DIPs.
func (s *cardSpot) buttonRect(i int) ui.Rect {
	n := len(s.buttons)
	x := s.rect.X + s.rect.W - 10 - float32(n-i)*(cardButtonSize+2) + 2
	return ui.Rect{X: x, Y: s.rect.Y + (s.rect.H-cardButtonSize)/2, W: cardButtonSize, H: cardButtonSize}
}

// buttonAt is the button at (x, y), or -1.
func (s *cardSpot) buttonAt(x, y float32) int {
	for i := range s.buttons {
		if r := s.buttonRect(i); x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H {
			return i
		}
	}
	return -1
}

// FilesAPI opens and saves the stored originals of files, as package
// main's Media does for the page; and, for files going into a note
// (nativefiles.go), asks for them with the system's panel and copies one
// into the media folder.
type FilesAPI interface {
	QuickLook(ctx context.Context, file, name string) error
	OpenCopy(ctx context.Context, file, name string) error
	SaveAs(ctx context.Context, file, name string) (string, error)
	Pick(ctx context.Context) ([]string, error)
	Import(ctx context.Context, path string) (StoredFile, error)
}

func (a *App) filesAPI() FilesAPI { return svcOf[FilesAPI](a, "files") }

// fileAction runs fn on the files, away from the window, as it may fetch
// the file from the cloud first, and tells what went wrong, or done.
func (a *App) fileAction(fn func(f FilesAPI) (done string, err error)) {
	f := a.filesAPI()
	if f == nil {
		a.Toast("原文件不可用")
		return
	}
	run := func() {
		done, err := fn(f)
		a.Update(func() {
			switch {
			case err != nil:
				a.Toast(err.Error())
			case done != "":
				a.Toast(done)
			}
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
}

// cardButtons are the buttons of a card of type typ.
func (a *App) cardButtons(nd *nativeDoc, att *richtext.Attachment, typ string, cd card) []cardButton {
	ctx := context.Background()
	open := func(url string) func(*ui.Context) { return func(c *ui.Context) { c.OpenURL(url) } }
	files := func(lead cardButton) []cardButton {
		off := cd.file == ""
		file, name := cd.file, cd.title
		out := []cardButton{lead}
		if lead.icon == "" {
			out = nil
		}
		return append(out,
			cardButton{icon: "square-arrow-up-right-exit", tip: "用默认应用打开副本", off: off, run: func(*ui.Context) {
				a.fileAction(func(f FilesAPI) (string, error) { return "", f.OpenCopy(ctx, file, name) })
			}},
			cardButton{icon: "download", tip: "另存为…", off: off, run: func(*ui.Context) {
				a.fileAction(func(f FilesAPI) (string, error) {
					if p, err := f.SaveAs(ctx, file, name); err != nil || p == "" {
						return "", err
					}
					return "已另存", nil
				})
			}})
	}
	look := cardButton{icon: "eye", tip: "快速查看", off: cd.file == "", run: func(*ui.Context) {
		file, name := cd.file, cd.title
		a.fileAction(func(f FilesAPI) (string, error) { return "", f.QuickLook(ctx, file, name) })
	}}
	switch typ {
	case "attachment", "pdf", "sheet":
		return files(look)
	case "video":
		if cd.file != "" {
			look.icon, look.tip = "play", "播放"
			return files(look)
		}
		if cd.link != "" {
			return []cardButton{{icon: "external-link", tip: "打开链接", run: open(cd.link)}}
		}
	case "linkCard":
		if cd.link != "" {
			return []cardButton{{icon: "external-link", tip: "打开链接", run: open(cd.link)}}
		}
	case "htmlBlock":
		return []cardButton{{icon: "code-xml", tip: "编辑 HTML", run: func(*ui.Context) { a.editHTML(nd, att) }}}
	}
	return nil
}

// nativeCards gives the cards and rules of t their look, as wide as the
// text's column of textW, and forgets the cards t no longer holds: one an
// edit replaced comes back with an undo, and gets its look again then.
func (a *App) nativeCards(nd *nativeDoc, t richtext.Text, textW float32) {
	if textW <= 0 {
		textW = a.blockW(nd)
	}
	present := map[*richtext.Attachment]bool{}
	nd.rules = nd.rules[:0]
	for _, p := range t.Paragraphs() {
		raw, ok := richdoc.Carried(p)
		if !ok {
			continue
		}
		typ := blockType(raw)
		att := p.Runs[0].Attributes.Attachment
		if a.nativeChart(nd, att, raw, textW) {
			present[att] = true // a Mermaid diagram (nativemermaid.go)
			continue
		}
		if typ == "video" && a.nativeVideo(nd, att, raw) {
			present[att] = true // one that plays here (nativevideo.go)
			continue
		}
		if !nativeCardTypes[typ] {
			continue
		}
		if typ == "horizontalRule" {
			nd.rules = append(nd.rules, att)
			if att.Draw == nil {
				att.Name, att.Width, att.Height = "分割线", textW, nativeRuleH
				att.Draw = func(pt *ui.Painter, r ui.Rect) {
					pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: 1}, a.P().Border, 0)
				}
				nd.spansGen++ // laid out again, if the text has it already
			}
			continue
		}
		if nd.spots[att] != nil {
			present[att] = true
			continue
		}
		cd := cardOf(raw)
		att.Name, att.Width, att.Height = cd.title, textW, nativeCardH
		spot := &cardSpot{html: typ == "htmlBlock", hover: -1}
		spot.buttons = a.cardButtons(nd, att, typ, cd)
		if nd.spots == nil {
			nd.spots = map[*richtext.Attachment]*cardSpot{}
		}
		nd.spots[att], present[att] = spot, true
		att.Draw = func(pt *ui.Painter, r ui.Rect) {
			spot.rect, spot.at, spot.shown = r, nd.scroll.Y, true
			a.noteRoom(nd, att, r)
			a.drawCard(pt, r, cd, spot)
		}
		nd.spansGen++ // laid out again, if the text has it already
	}
	for att := range nd.spots {
		if !present[att] {
			delete(nd.spots, att)
		}
	}
	for att := range nd.charts {
		if !present[att] {
			delete(nd.charts, att)
		}
	}
	for att, v := range nd.videos {
		if !present[att] {
			if v.player != nil {
				v.player.Close()
			}
			delete(nd.videos, att)
		}
	}
}

// drawCard is .attachment-card: the icon in a square of Surface2, then the
// title over its line, clipped before the buttons at the right.
func (a *App) drawCard(pt *ui.Painter, r ui.Rect, cd card, spot *cardSpot) {
	p := a.P()
	pt.Fill(r, p.BgMain, Radius)
	pt.Stroke(r, p.Border, Radius, 1)
	box := ui.Rect{X: r.X + 12, Y: r.Y + (r.H-32)/2, W: 32, H: 32}
	pt.Fill(box, p.Surface2, Radius)
	if bmp := a.iconBitmap(cd.icon, p.Text2); bmp != nil {
		pt.Image(bmp, ui.Rect{X: box.X + 8, Y: box.Y + 8, W: 16, H: 16}, ui.Contain)
	}
	right := r.X + r.W - 12
	for i, b := range spot.buttons {
		br := spot.buttonRect(i)
		right = min(right, br.X-8)
		color := p.Text2
		if b.off {
			color = p.Text4
		} else if i == spot.hover {
			pt.Fill(br, p.Hover, RadiusSm)
			color = p.Text
		}
		if bmp := a.iconBitmap(b.icon, color); bmp != nil {
			pt.Image(bmp, ui.Rect{X: br.X + (br.W-14)/2, Y: br.Y + (br.H-14)/2, W: 14, H: 14}, ui.Contain)
		}
	}
	x := box.X + box.W + 12
	pt.Clip(ui.Rect{X: x, Y: r.Y, W: max(0, right-x), H: r.H}, 0, func() {
		titleH, subH := float32(Fs*1.4), float32(FsSm*1.4)
		if cd.sub == "" {
			pt.Text(x, r.Y+(r.H-titleH)/2, cd.title, Fs, p.Text)
			return
		}
		top := r.Y + (r.H-titleH-2-subH)/2
		pt.Text(x, top, cd.title, Fs, p.Text)
		pt.Text(x, top+titleH+2, cd.sub, FsSm, p.Text3)
	})
}

// iconBitmap is a lucide icon drawn in color, for a painter, which draws an
// SVG in the theme's text color: 48 pixels square, for 16 on a screen of
// up to three pixels to the point.
func (a *App) iconBitmap(name string, c ui.Color) *ui.Bitmap {
	cache := Local(a, "icon-bitmaps", func() *map[string]*ui.Bitmap { m := map[string]*ui.Bitmap{}; return &m })
	key := fmt.Sprintf("%s/%d,%d,%d,%d", name, c.R, c.G, c.B, c.A)
	if b, ok := (*cache)[key]; ok {
		return b
	}
	b := ui.NewBitmap(Icon(name).Image(48, 48, color.NRGBA{c.R, c.G, c.B, c.A}))
	(*cache)[key] = b
	return b
}

// cardAt is the block carried whole that the caret is at, as a right-click
// puts it there, and its card.
func cardAt(d *richtext.Document) (card, string, bool) {
	_, caret := d.Selection()
	t := d.Text()
	for _, p := range t.Slice(t.ParagraphRange(caret)).Paragraphs() {
		if raw, ok := richdoc.Carried(p); ok {
			typ := blockType(raw)
			if typ == "image" {
				return card{title: "图片"}, typ, true
			}
			return cardOf(raw), typ, true
		}
	}
	return card{}, "", false
}

// caretAttachment is the attachment of the block carried whole the caret
// is at.
func caretAttachment(d *richtext.Document) *richtext.Attachment {
	_, caret := d.Selection()
	t := d.Text()
	start, _ := t.ParagraphRange(caret)
	for at, p := range t.Paragraphs() {
		if at == start {
			if _, ok := richdoc.Carried(p); ok {
				return p.Runs[0].Attributes.Attachment
			}
			break
		}
	}
	return nil
}

// nativeMenu is the editor's context menu: on a picture or a card, open its
// link and edit it in the page, then cut, copy and paste.
func (a *App) nativeMenu(c *ui.Context, m *ui.Menu, nd *nativeDoc, note *store.Note) {
	if a.tableMenu(c, m, nd) {
		m.Separator()
		if nlIcon(m.Item("在网页编辑器中编辑").ID("page"), "app-window").Chosen() {
			a.toPage(nd)
		}
		m.Separator()
	} else if a.pictureMenu(c, m, nd) {
		m.Separator()
		if nlIcon(m.Item("在网页编辑器中编辑").ID("page"), "app-window").Chosen() {
			a.toPage(nd)
		}
		m.Separator()
	} else if att := caretAttachment(nd.rt); att != nil && nd.charts[att] != nil {
		if nlIcon(m.Item("编辑图表").ID("chart"), "pencil").Chosen() {
			a.editChart(nd, att)
		}
		if nlIcon(m.Item("复制代码").ID("chart-code"), "copy").Chosen() {
			c.WriteClipboard(nd.charts[att].code)
		}
		if nlIcon(m.Item("在网页编辑器中编辑").ID("page"), "app-window").Chosen() {
			a.toPage(nd)
		}
		m.Separator()
	} else if cd, typ, ok := cardAt(nd.rt); ok {
		if typ == "htmlBlock" {
			if att := caretAttachment(nd.rt); att != nil && nlIcon(m.Item("编辑 HTML").ID("html"), "code-xml").Chosen() {
				a.editHTML(nd, att)
			}
		}
		if cd.link != "" {
			if nlIcon(m.Item("打开链接").ID("open"), "external-link").Chosen() {
				c.OpenURL(cd.link)
			}
		}
		if nlIcon(m.Item("在网页编辑器中编辑").ID("page"), "app-window").Chosen() {
			a.toPage(nd)
		}
		m.Separator()
	}
	m.EditItems()
	if !nd.journal && note != nil {
		m.Separator()
		a.nativeViewItems(m, nd, note)
	}
}

// nativeViewItems are a note's settings, each checked while on: the wide
// column, the outline and the pin. The text's context menu has them under
// the editing, apart from it; the rest of the page's, alone.
func (a *App) nativeViewItems(m *ui.Menu, nd *nativeDoc, note *store.Note) {
	if nd.journal || nd.id == "" || note == nil {
		return
	}
	if nlIcon(m.Item("宽版").ID("wide").Checked(a.WideDoc), "unfold-horizontal").Chosen() {
		a.WideDoc = !a.WideDoc
	}
	if nlIcon(m.Item("显示目录").ID("outline").Checked(a.Outline), "table-of-contents").Chosen() {
		a.Outline = !a.Outline
	}
	pinned := note.Pinned != 0
	if nlIcon(m.Item("置顶").ID("pin").Checked(pinned), "pin").Chosen() {
		_ = a.Store.SetNotePinned(nd.id, !pinned)
		a.Rev++
	}
}

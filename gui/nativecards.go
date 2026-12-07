package gui

import (
	"encoding/json"
	"fmt"
	"html"
	"image/color"
	"regexp"
	"strings"

	"daily-notebook/internal/richdoc"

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

// nativeShows reports whether the native editor shows a block it carries
// whole: a picture, a card or a rule. Other blocks carried whole hold text
// in a shape the editor has no paragraphs for, as a table or a list item of
// two paragraphs; documents with them stay the page's.
func nativeShows(typ string) bool { return typ == "image" || nativeCardTypes[typ] }

// card is what a card shows: an icon, a title, a line under it, and the web
// address it opens, if any.
type card struct {
	icon, title, sub, link string
}

// cardAttrs are the attributes of the blocks shown as cards, together.
type cardAttrs struct {
	Name, Title, Site, Href, Src, Embed, EmbedID, Code, Mime string
	Size, Pages                                              float64
	Data                                                     *struct {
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
		Embed: str("embed"), EmbedID: str("embedId"), Code: str("code"), Mime: str("mime"), Size: num("size"), Pages: num("pages")}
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
		c := card{icon: "film", title: or(at.Name, "视频"), sub: "视频", link: web(at.Src)}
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
		return card{icon: "file-spreadsheet", title: or(at.Name, "表格"), sub: sub}
	case "pdf":
		sub := "PDF"
		if at.Pages > 0 {
			sub += fmt.Sprintf(" · %d 页", int(at.Pages))
		}
		if at.Size > 0 {
			sub += " · " + fileSize(at.Size)
		}
		return card{icon: "file-text", title: or(at.Name, "PDF"), sub: sub}
	case "attachment":
		sub := "文件"
		if at.Size > 0 {
			sub = fileSize(at.Size)
		}
		return card{icon: "paperclip", title: or(at.Name, "文件"), sub: sub}
	case "linkCard":
		site := at.Site
		if site == "" {
			site = at.Href
		}
		return card{icon: "link", title: or(at.Title, at.Href), sub: site, link: web(at.Href)}
	}
	return card{icon: "file", title: n.Type}
}

// cardSpot is where a card was drawn last, in window DIPs.
type cardSpot struct {
	rect  ui.Rect
	shown bool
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

// nativeCards gives the cards and rules of t not drawn yet their look, as
// wide as the text's column of textW, and forgets the HTML blocks t no
// longer holds.
func (a *App) nativeCards(nd *nativeDoc, t richtext.Text, textW float32) {
	present := map[*richtext.Attachment]bool{}
	defer func() {
		for att := range nd.spots {
			if !present[att] {
				delete(nd.spots, att)
			}
		}
	}()
	for _, p := range t.Paragraphs() {
		raw, ok := richdoc.Carried(p)
		if !ok {
			continue
		}
		typ := blockType(raw)
		att := p.Runs[0].Attributes.Attachment
		if typ == "htmlBlock" && nd.spots[att] != nil {
			present[att] = true
			continue
		}
		if !nativeCardTypes[typ] || att.Draw != nil && typ != "htmlBlock" {
			continue
		}
		if typ == "horizontalRule" {
			// .prose hr: a line with 1.6em of room around it.
			att.Name, att.Width, att.Height = "分割线", textW, 2*1.6*FsLg
			att.Draw = func(pt *ui.Painter, r ui.Rect) {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y + r.H/2, W: r.W, H: 1}, a.P().Border, 0)
			}
			continue
		}
		cd := cardOf(raw)
		att.Name, att.Width, att.Height = cd.title, textW, nativeCardH
		if typ != "htmlBlock" {
			att.Draw = func(pt *ui.Painter, r ui.Rect) { a.drawCard(pt, r, cd) }
			continue
		}
		// An HTML block's card opens its code where a click lands.
		spot := &cardSpot{}
		if nd.spots == nil {
			nd.spots = map[*richtext.Attachment]*cardSpot{}
		}
		nd.spots[att], present[att] = spot, true
		att.Draw = func(pt *ui.Painter, r ui.Rect) {
			spot.rect, spot.shown = r, true
			a.drawCard(pt, r, cd)
		}
	}
}

// drawCard is .attachment-card: the icon in a square of Surface2, then the
// title over its line, clipped at the card's edge.
func (a *App) drawCard(pt *ui.Painter, r ui.Rect, cd card) {
	p := a.P()
	pt.Fill(r, p.BgMain, Radius)
	pt.Stroke(r, p.Border, Radius, 1)
	box := ui.Rect{X: r.X + 12, Y: r.Y + (r.H-32)/2, W: 32, H: 32}
	pt.Fill(box, p.Surface2, Radius)
	if bmp := a.iconBitmap(cd.icon, p.Text2); bmp != nil {
		pt.Image(bmp, ui.Rect{X: box.X + 8, Y: box.Y + 8, W: 16, H: 16}, ui.Contain)
	}
	x := box.X + box.W + 12
	pt.Clip(ui.Rect{X: x, Y: r.Y, W: max(0, r.X+r.W-12-x), H: r.H}, 0, func() {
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
func (a *App) nativeMenu(c *ui.Context, m *ui.Menu, nd *nativeDoc) {
	if a.tableMenu(c, m, nd) {
		m.Separator()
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
}

package gui

import (
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The "/" menu of the native editor (slash.tsx): a "/" typed at the start
// of a line or after a space opens a list of blocks under the caret, which
// what is typed after it filters; the arrows move in it, Enter or Tab
// turns the paragraph into the block, Escape closes it. The blocks are
// those the native editor edits, tables, pictures and Mermaid diagrams among
// them, and files (nativefiles.go); videos stay the page's.

// slashItem is a block of the menu: its title, the Markdown that types it,
// the words (and pinyin) it is found by, and what it does to the paragraph.
type slashItem struct {
	title, hint, keywords, icon string
	run                         func(d *richtext.Document)
}

// plainPara makes a paragraph plain text, out of headings, lists, quotes
// and code.
func plainPara(p *richtext.ParagraphStyle) {
	p.Heading, p.List, p.Checked, p.Indent, p.Quote, p.QuoteDepth, p.CodeBlock = 0, richtext.NoList, false, 0, false, 0, false
}

func slashBlock(fn func(p *richtext.ParagraphStyle)) func(d *richtext.Document) {
	return func(d *richtext.Document) {
		d.FormatParagraphs(func(p *richtext.ParagraphStyle) { plainPara(p); fn(p) })
	}
}

var slashItems = []slashItem{
	{"正文", "", "text paragraph zhengwen p", "pilcrow", slashBlock(func(*richtext.ParagraphStyle) {})},
	{"一级标题", "#", "h1 heading biaoti", "heading-1", slashBlock(func(p *richtext.ParagraphStyle) { p.Heading = 1 })},
	{"二级标题", "##", "h2 heading biaoti", "heading-2", slashBlock(func(p *richtext.ParagraphStyle) { p.Heading = 2 })},
	{"三级标题", "###", "h3 heading biaoti", "heading-3", slashBlock(func(p *richtext.ParagraphStyle) { p.Heading = 3 })},
	{"待办清单", "[ ]", "todo task check daiban", "list-checks", slashBlock(func(p *richtext.ParagraphStyle) { p.List = richtext.Tasks })},
	{"无序列表", "-", "bullet list ul liebiao", "list", slashBlock(func(p *richtext.ParagraphStyle) { p.List = richtext.Bullets })},
	{"有序列表", "1.", "ordered number list ol liebiao", "list-ordered", slashBlock(func(p *richtext.ParagraphStyle) { p.List = richtext.Numbers })},
	{"引用", ">", "quote blockquote yinyong", "quote", slashBlock(func(p *richtext.ParagraphStyle) { p.Quote = true })},
	{"代码块", "```", "code block daima", "code", slashBlock(func(p *richtext.ParagraphStyle) { p.CodeBlock = true })},
	{"图片", "", "image picture photo tupian zhaopian", "image", nil},                                 // pickImages
	{"文件", "", "file attachment markdown md wenjian fujian", "paperclip", nil},                      // pickFiles
	{"表格", "", "table biaoge grid", "table-2", nil},                                                 // insertTable
	{chartName, "```mermaid", "mermaid diagram chart flowchart tubiao liuchengtu", "workflow", nil}, // insertChart
	{"今天日期", "", "date today riqi jintian", "calendar-days", func(d *richtext.Document) { d.InsertText(longDate(time.Now()) + " ") }},
	{"当前时间", "", "time now shijian", "clock", func(d *richtext.Document) { d.InsertText(time.Now().Format("15:04") + " ") }},
}

// longDate is date.ts's longDate: 2026年12月6日 周日.
func longDate(t time.Time) string {
	return t.Format("2006年1月2日") + " " + []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[t.Weekday()]
}

// slashMatches are the items query finds, by title or keywords, spaces
// left out: pinyin is often typed run together.
func slashMatches(query string) []slashItem {
	q := strings.ToLower(strings.Join(strings.Fields(query), ""))
	if q == "" {
		return slashItems
	}
	var out []slashItem
	for _, it := range slashItems {
		if strings.Contains(strings.ToLower(it.title), q) || strings.Contains(strings.ReplaceAll(it.keywords, " ", ""), q) {
			out = append(out, it)
		}
	}
	return out
}

// slashState is the menu of one document.
type slashState struct {
	at, caret int    // where the "/" is, and the caret after what follows it
	query     string // what is typed after the "/"
	index     int    // the item picked
	closed    int    // the "/" Escape closed the menu of, else -1
	scroll    bool   // the item picked moved: scroll it into view
	picked    bool   // an item changed the document, which Changed doesn't report
	table     int    // a table the menu put in, where it is plus 1, to edit its first cell
	chart     int    // a diagram put in, where it is plus 1, to open its code
	image     bool   // 图片 was picked: ask for pictures
	file      bool   // 文件 was picked: ask for files
	over      bool   // the pointer is on the menu: a press there, which takes the keyboard from the text, is still the menu's
}

// slashAt finds the "/" the caret is typing after: in the caret's
// paragraph, not code, at its start or after a space, with no space
// between it and the caret.
func slashAt(d *richtext.Document) (at int, query string, ok bool) {
	anchor, caret := d.Selection()
	if anchor != caret {
		return 0, "", false
	}
	t := d.Text()
	if t.ParagraphStyleAt(caret).CodeBlock {
		return 0, "", false
	}
	start, _ := t.ParagraphRange(caret)
	before := []rune(t.Slice(start, caret).String())
	for i := len(before) - 1; i >= 0; i-- {
		r := before[i]
		if r == '/' {
			if i > 0 && !unicode.IsSpace(before[i-1]) {
				return 0, "", false
			}
			return start + i, string(before[i+1:]), true
		}
		if unicode.IsSpace(r) || r == '￼' {
			return 0, "", false
		}
	}
	return 0, "", false
}

// update reports whether the menu shows, reading where the caret is.
func (s *slashState) update(d *richtext.Document) bool {
	at, q, ok := slashAt(d)
	if !ok {
		s.closed = -1
		return false
	}
	if at == s.closed {
		return false
	}
	if at != s.at || q != s.query {
		s.index = 0
	}
	_, s.caret = d.Selection()
	s.at, s.query = at, q
	return len(slashMatches(q)) > 0
}

// pick turns the paragraph into the item: the "/" and what follows it go.
func (s *slashState) pick(d *richtext.Document, it slashItem) {
	d.Edit(func(e *richtext.Edit) {
		e.ReplaceString(s.at, s.caret, "", richtext.Attributes{})
		e.Select(s.at, s.at)
	})
	switch {
	case it.run != nil:
		it.run(d)
	case it.title == "图片":
		s.image = true
	case it.title == "文件":
		s.file = true
	case it.title == chartName:
		s.chart = insertChart(d, chartTemplate)
	default:
		s.table = insertTable(d) + 1
	}
	s.closed, s.picked = -1, true
}

// key is the menu's part of EditorOptions.OnKey: true takes the key.
func (s *slashState) key(d *richtext.Document, key ui.Key, mods ui.Modifiers) bool {
	if mods != 0 {
		return false
	}
	at, _, ok := slashAt(d)
	if !ok || at == s.closed {
		return false
	}
	items := slashMatches(s.query)
	n := len(items)
	if n == 0 {
		return false
	}
	switch key {
	case ui.KeyDown:
		s.index, s.scroll = (s.index+1)%n, true
	case ui.KeyUp:
		s.index, s.scroll = (s.index+n-1)%n, true
	case ui.KeyEnter, ui.KeyTab:
		s.pick(d, items[min(s.index, n-1)])
	case ui.KeyEscape:
		s.closed = at
	default:
		return false
	}
	return true
}

// nativeSlash draws the menu under the caret, or above it when it would
// go out of the pane, over the window: under the last lines of a note it
// reaches past the editor, where an element of the editor's box would get
// no pointer. box holds the editor, which the pane shows from top to
// bottom, in the box's coordinates.
func (a *App) nativeSlash(c *ui.Context, nd *nativeDoc, box ui.Element, top, bottom float32) {
	p := a.P()
	s := &nd.slash
	caret, ok := nd.rt.CaretRect()
	if !ok || !s.update(nd.rt) {
		s.over = false
		return
	}
	items := slashMatches(s.query)
	const rowH, maxH = float32(32), float32(320)
	h := min(maxH, float32(len(items))*rowH+8)
	at := caret.Y + caret.H + 6
	if at+h > bottom && caret.Y-6-h >= top {
		at = caret.Y - 6 - h
	}
	origin := box.Bounds()
	ui.Overlay(c, func() {
		list := ui.Scroll(c.Key("slash")).Absolute().Left(origin.X+caret.X).Top(origin.Y+at).Width(220).MaxHeight(maxH).Padding(4).
			Radius(RadiusLg).Background(p.Surface).Border(1, p.BorderStrong).Label("插入")
		p.Shadow.Apply(list).Children(func() {
			ui.Column(c).AlignItems(ui.Stretch).Children(func() {
				for i, it := range items {
					active := i == s.index
					row := ui.Row(c.Key(it.title)).Height(rowH-4).Padding(0, 8).Gap(8).Radius(RadiusSm).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Label(it.title)
					if active {
						row.Background(p.Active)
					}
					row.Children(func() {
						ui.Icon(c, Icon(it.icon)).Size(15, 15).TextColor(p.Text2).Shrink(0)
						Txt(c, it.title, Fs, p.Text).NoWrap()
						ui.Spacer(c)
						if it.hint != "" {
							Txt(c, it.hint, FsXs, p.Text3).NoWrap()
						}
					})
					if row.Hovered() && !active {
						s.index = i
						c.Invalidate()
					}
					if active && s.scroll {
						row.ScrollIntoView()
						s.scroll = false
					}
					if row.Clicked() {
						s.pick(nd.rt, it)
						nd.focusText = true
					}
				}
			})
		})
		s.over = list.Hovered()
	})
}

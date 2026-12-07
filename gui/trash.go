package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// The trash (src/features/notes/Trash.tsx): the trashed notes and journal
// entries, and the one picked, read-only, to restore or delete for good.

func init() {
	registerSection(SecTrash, func(a *App) SectionView { return &trashSection{a: a} })
	registerOverlay(40, trashConfirmDialog)
}

type trashSection struct{ a *App }

// trashConfirm is the confirmation before deleting for good: one note
// (id), or the whole trash (all).
type trashConfirm struct {
	open bool
	all  bool
	id   string
	n    int
}

func trashConfirmOf(a *App) *trashConfirm {
	return Local(a, "tr-confirm", func() *trashConfirm { return &trashConfirm{} })
}

func (s *trashSection) items() []store.NoteSummary {
	a := s.a
	if a.Store == nil {
		return nil
	}
	return Load(a, "tr-items", func() ([]store.NoteSummary, error) { return a.Store.ListNotes(store.NoteFilter{Trash: true}) })
}

func (s *trashSection) ListTitle() string { return "回收站" }

// ListCount is the count beside the title, none when empty.
func (s *trashSection) ListCount() string {
	if n := len(s.items()); n > 0 {
		return strconv.Itoa(n)
	}
	return ""
}

func (s *trashSection) ListActions(c *ui.Context) {
	a := s.a
	if n := len(s.items()); n > 0 {
		if nlGhostBtn(a, c.Key("tr-empty"), "清空", "", true).Clicked() {
			*trashConfirmOf(a) = trashConfirm{open: true, all: true, n: n}
		}
	}
}

func (s *trashSection) List(c *ui.Context) {
	a := s.a
	p := a.P()
	items := s.items()
	if a.consoleMotion() {
		ids := make([]string, len(items))
		for i, n := range items {
			ids[i] = n.ID
		}
		if id, ok := trListKeys(a, c, ids, a.TrashID); ok {
			a.TrashID = id
		}
	}
	ui.Scroll(c.Key("tr-scroll")).Grow(1).MinHeight(0).Padding(4, 4, 16, 4).Children(func() {
		ui.Column(c).Gap(1).AlignItems(ui.Stretch).Children(func() {
			for _, n := range items {
				title := trTitle(n)
				r := a.ListRow(c.Key(n.ID), n.ID == a.TrashID, func() {
					ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
						t := Txt(c, title, Fs, p.Text).FontWeight(500).SingleLine()
						if n.Title == "" && n.JournalDate == nil {
							t.TextColor(p.Text3).FontWeight(400)
						}
						if n.Snippet != "" {
							Txt(c, n.Snippet, FsSm, p.Text2).LineHeight(1.5).MaxLines(2).Margin(2, 0, 0, 0)
						}
						Txt(c, "删除于 "+store.RelativeTime(n.UpdatedAt), FsXs, p.Text3).Margin(4, 0, 0, 0)
					})
				}).Label(title)
				if r.Clicked() {
					a.TrashID = n.ID
				}
			}
		})
		if len(items) == 0 {
			a.Empty(c, "回收站是空的", nil)
		}
	})
}

// trTitle names a trashed item: 日记 · 11月3日, or the note's title.
func trTitle(n store.NoteSummary) string {
	if n.Kind == store.KindJournal && n.JournalDate != nil {
		return "日记 · " + store.FriendlyDate(*n.JournalDate)
	}
	return nlTitle(n.Title)
}

func (s *trashSection) Page(c *ui.Context) {
	a := s.a
	p := a.P()
	var note *store.Note
	if a.Store != nil && a.TrashID != "" {
		id := a.TrashID
		note = Load(a, "tr-note:"+id, func() (*store.Note, error) { return a.Store.GetNote(id) })
	}
	if note == nil || note.DeletedAt == nil {
		trHeader(a, c, nil)
		a.Empty(c, "未选择", nil)
		return
	}
	trHeader(a, c, func() {
		Txt(c, "只读", FsSm, p.Text3).NoWrap()
		ui.Spacer(c)
		if nlSmallBtn(a, c.Key("tr-restore"), "恢复", "rotate-ccw").Clicked() {
			if a.Store.RestoreNote(note.ID) == nil {
				a.TrashID = ""
				a.Rev++
				if note.Kind == store.KindJournal {
					a.DocsReplaced([]string{note.ID})
					c.Toast("日记已恢复")
				} else {
					c.Toast("笔记已恢复")
				}
			}
		}
		if nlGhostBtn(a, c.Key("tr-purge"), "永久删除", "", true).Clicked() {
			*trashConfirmOf(a) = trashConfirm{open: true, id: note.ID}
		}
	})
	title := nlTitle(note.Title)
	if note.Kind == store.KindJournal && note.JournalDate != nil {
		title = store.FriendlyDate(*note.JournalDate)
	}
	src := trMarkdown(note.Content, note.Plain)
	md := trMarkdownOptions(a, c)
	ui.Scroll(c.Key("tr-doc:" + note.ID)).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(720).Margin(0, ui.Auto).Padding(32, 48, 24, 48).AlignItems(ui.Stretch).Children(func() {
			Txt(c, title, FsH1, p.Text).FontWeight(600).LineHeight(1.3).Margin(0, 0, 24, 0).Selectable()
			markdown.View(c, src, md)
		})
	})
}

// trHeader is the page's bar, as tall as the list's header.
func trHeader(a *App, c *ui.Context, children func()) {
	h := float32(TabsH)
	if a.Layout().Mac() && a.Layout() != LayoutMail {
		h = a.Layout().Titlebar()
	}
	row := ui.Row(c).Height(h).Shrink(0).Gap(6).Padding(0, 8, 0, 12).AlignItems(ui.Center).DragWindow()
	if children != nil {
		row.Children(children)
	}
}

// trashConfirmDialog asks before deleting for good (confirm() in Trash.tsx).
func trashConfirmDialog(a *App, c *ui.Context) {
	st := trashConfirmOf(a)
	if !st.open || a.Store == nil {
		return
	}
	msg := "永久删除这篇内容？此操作无法撤销。"
	action := "永久删除"
	if st.all {
		msg = fmt.Sprintf("永久删除回收站中的 %d 篇内容？此操作无法撤销。", st.n)
		action = "清空"
	}
	p := a.P()
	a.Dialog(c, &st.open, "", 360, func() {
		Txt(c, msg, Fs, p.Text).LineHeight(1.5)
	}, func() {
		if a.Btn(c.Key("tr-cancel"), "取消", "").Clicked() {
			st.open = false
		}
		danger := a.DangerBtn(c.Key("tr-ok"), action).AutoFocus()
		if danger.Clicked() {
			var err error
			if st.all {
				err = a.Store.EmptyTrash()
			} else {
				err = a.Store.PurgeNote(st.id)
			}
			if err != nil {
				c.Toast("删除失败")
			}
			st.open = false
			a.TrashID = ""
			a.Rev++
		}
	})
}

// trMarkdownOptions are the markdown view's options in the editor's look
// (.prose: 15px, line height 1.7, headings 22 / 18 / 16), made again when
// the palette changes; attachments load from the store.
func trMarkdownOptions(a *App, c *ui.Context) *markdown.Options {
	type mdState struct {
		key  string
		opts markdown.Options
	}
	st := Local(a, "tr-md", func() *mdState { return &mdState{} })
	p := a.P()
	key := fmt.Sprint(p.Dark, p.Accent)
	if st.key != key {
		st.key = key
		th := markdown.DefaultTheme(c.Theme())
		th.FontSize = FsLg
		th.LineHeight = 1.7
		th.Text, th.Muted, th.Strong = p.Text, p.Text3, p.Text
		th.Link = p.Accent
		th.CodeBackground = p.CodeBg
		th.CodeBlockBackground, th.CodeBlockBorder = p.CodeBg, p.Border
		th.QuoteBar, th.QuoteText = p.Border, p.Text2
		th.Rule = p.Border
		th.Headings[0] = markdown.HeadingStyle{Size: 1.4667, Weight: 600, Top: 1.3, Bottom: 0.3}
		th.Headings[1] = markdown.HeadingStyle{Size: 1.2, Weight: 600, Top: 1.2, Bottom: 0.25}
		th.Headings[2] = markdown.HeadingStyle{Size: 1.0667, Weight: 600, Top: 1.1, Bottom: 0.2}
		st.opts.Theme = th
		st.opts.WrapCode = true
		st.opts.LoadImage = func(url string) (ui.ImageSource, error) {
			id, ok := strings.CutPrefix(url, "att:")
			if !ok {
				return nil, fmt.Errorf("not an attachment: %s", url)
			}
			att, err := a.Store.GetAttachment(id)
			if err != nil || att == nil {
				return nil, fmt.Errorf("no attachment %s", id)
			}
			return ui.DecodeBitmapScaled(att.Data, 1600)
		}
	}
	return &st.opts
}

// trMarkdown turns a note's document (Tiptap's JSON) into Markdown to show
// it read-only; a document that does not parse shows its plain text.
func trMarkdown(content, plain string) string {
	var doc map[string]any
	d := json.NewDecoder(strings.NewReader(content))
	d.UseNumber()
	if content == "" || d.Decode(&doc) != nil || doc["type"] != "doc" {
		var b strings.Builder
		for _, l := range strings.Split(plain, "\n") {
			b.WriteString(mdEscape(l))
			b.WriteString("\n\n")
		}
		return b.String()
	}
	var w mdWriter
	w.blocks(mdContent(doc), "")
	return w.String()
}

type mdWriter struct{ bytes.Buffer }

func mdContent(n any) []any {
	m, _ := n.(map[string]any)
	c, _ := m["content"].([]any)
	return c
}

func mdAttr(n any, k string) any {
	m, _ := n.(map[string]any)
	attrs, _ := m["attrs"].(map[string]any)
	return attrs[k]
}

func mdType(n any) string {
	m, _ := n.(map[string]any)
	t, _ := m["type"].(string)
	return t
}

func mdString(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	}
	return ""
}

// blocks writes block nodes, each line prefixed with prefix (quotes, list
// continuation), separated by blank lines.
func (w *mdWriter) blocks(nodes []any, prefix string) {
	for i, n := range nodes {
		if i > 0 {
			w.WriteString(strings.TrimRight(prefix, " ") + "\n")
		}
		w.block(n, prefix)
	}
}

func (w *mdWriter) line(prefix, s string) {
	w.WriteString(prefix + s + "\n")
}

func (w *mdWriter) block(n any, prefix string) {
	switch mdType(n) {
	case "paragraph":
		text := mdInline(mdContent(n))
		for _, l := range strings.Split(text, "\n") {
			w.line(prefix, l)
		}
	case "heading":
		lv, _ := strconv.Atoi(mdString(mdAttr(n, "level")))
		lv = min(3, max(1, lv))
		w.line(prefix, strings.Repeat("#", lv)+" "+strings.ReplaceAll(mdInline(mdContent(n)), "\n", " "))
	case "horizontalRule":
		w.line(prefix, "---")
	case "blockquote":
		w.blocks(mdContent(n), prefix+"> ")
	case "bulletList", "taskList":
		w.list(n, prefix, false)
	case "orderedList":
		w.list(n, prefix, true)
	case "codeBlock":
		var code strings.Builder
		for _, t := range mdContent(n) {
			code.WriteString(mdString(t.(map[string]any)["text"]))
		}
		fence := "```"
		for strings.Contains(code.String(), fence) {
			fence += "`"
		}
		w.line(prefix, fence+mdString(mdAttr(n, "language")))
		for _, l := range strings.Split(code.String(), "\n") {
			w.line(prefix, l)
		}
		w.line(prefix, fence)
	case "table":
		w.table(n, prefix)
	case "image":
		src := mdString(mdAttr(n, "src"))
		if id := mdString(mdAttr(n, "attachment")); id != "" {
			src = "att:" + id
		}
		w.line(prefix, "!["+mdEscape(mdString(mdAttr(n, "alt")))+"]("+mdURL(src)+")")
	case "video":
		w.line(prefix, "*[视频] "+mdEscape(mdString(mdAttr(n, "name")))+"*")
	case "pdf":
		w.line(prefix, "*[PDF] "+mdEscape(mdString(mdAttr(n, "name")))+"*")
	case "attachment":
		w.line(prefix, "*[附件] "+mdEscape(mdString(mdAttr(n, "name")))+"*")
	case "sheet":
		w.line(prefix, "*[表格]*")
	case "htmlBlock":
		w.line(prefix, "*[HTML]*")
	case "linkCard":
		href := mdString(mdAttr(n, "href"))
		if href == "" {
			href = mdString(mdAttr(n, "url"))
		}
		title := mdString(mdAttr(n, "title"))
		if title == "" {
			title = href
		}
		w.line(prefix, "["+mdEscape(title)+"]("+mdURL(href)+")")
	default:
		// Unknown nodes keep their text.
		if c := mdContent(n); len(c) > 0 {
			if mdType(c[0]) == "text" {
				w.line(prefix, mdInline(c))
			} else {
				w.blocks(c, prefix)
			}
		}
	}
}

func (w *mdWriter) list(n any, prefix string, ordered bool) {
	start := 1
	if s, err := strconv.Atoi(mdString(mdAttr(n, "start"))); err == nil && s > 0 {
		start = s
	}
	for i, item := range mdContent(n) {
		marker := "- "
		if ordered {
			marker = strconv.Itoa(start+i) + ". "
		}
		if mdType(item) == "taskItem" {
			if c, _ := mdAttr(item, "checked").(bool); c {
				marker += "[x] "
			} else {
				marker += "[ ] "
			}
		}
		pad := prefix + strings.Repeat(" ", len([]rune(marker)))
		// The item's first line takes the marker, the rest the indent.
		var sub mdWriter
		sub.blocks(mdContent(item), "")
		lines := strings.Split(strings.TrimRight(sub.String(), "\n"), "\n")
		for j, l := range lines {
			switch {
			case j == 0:
				w.line(prefix+marker, l)
			case l == "":
				w.line(strings.TrimRight(pad, " "), "")
			default:
				w.line(pad, l)
			}
		}
	}
}

func (w *mdWriter) table(n any, prefix string) {
	rows := mdContent(n)
	for i, r := range rows {
		var cells []string
		for _, cell := range mdContent(r) {
			var parts []string
			for _, b := range mdContent(cell) {
				parts = append(parts, mdInline(mdContent(b)))
			}
			cells = append(cells, strings.ReplaceAll(strings.ReplaceAll(strings.Join(parts, " "), "\n", " "), "|", "\\|"))
		}
		w.line(prefix, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 {
			sep := make([]string, len(cells))
			for k := range sep {
				sep[k] = "---"
			}
			w.line(prefix, "| "+strings.Join(sep, " | ")+" |")
		}
	}
}

// mdInline writes text nodes with their marks; hard breaks become new lines.
func mdInline(nodes []any) string {
	var b strings.Builder
	for _, n := range nodes {
		m, _ := n.(map[string]any)
		switch mdType(n) {
		case "hardBreak":
			b.WriteString("\\\n")
		case "text":
			s := mdEscape(mdString(m["text"]))
			marks, _ := m["marks"].([]any)
			var link string
			for _, mk := range marks {
				switch mdType(mk) {
				case "code":
					s = "`" + mdString(m["text"]) + "`"
				}
			}
			for _, mk := range marks {
				switch mdType(mk) {
				case "bold":
					s = "**" + s + "**"
				case "italic":
					s = "*" + s + "*"
				case "strike":
					s = "~~" + s + "~~"
				case "highlight":
					s = "<mark>" + s + "</mark>"
				case "link":
					link = mdString(mdAttr(mk, "href"))
				}
			}
			if link != "" {
				s = "[" + s + "](" + mdURL(link) + ")"
			}
			b.WriteString(s)
		default:
			b.WriteString(mdInline(mdContent(n)))
		}
	}
	return b.String()
}

var mdEscaper = strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", `\<`, "#", `\#`, "~", `\~`, "|", `\|`)

// mdEscape keeps text from reading as Markdown syntax; a leading list or
// heading marker is escaped too.
func mdEscape(s string) string {
	s = mdEscaper.Replace(s)
	if t := strings.TrimLeft(s, " "); strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "+ ") || strings.HasPrefix(t, "> ") {
		i := len(s) - len(t)
		s = s[:i] + `\` + s[i:]
	} else if j := strings.Index(t, ". "); j > 0 && j < 10 && strings.Trim(t[:j], "0123456789") == "" {
		i := len(s) - len(t) + j
		s = s[:i] + `\` + s[i:]
	}
	return s
}

func mdURL(u string) string {
	return "<" + strings.NewReplacer("<", "%3C", ">", "%3E", " ", "%20").Replace(u) + ">"
}

package mcptools

// Tiptap JSON → Markdown: MarkdownManager.serialize with the render
// handlers of the note editor's extensions.

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// docToMarkdown is markdown.ts docToMarkdown.
func docToMarkdown(doc *jnode) string {
	if len(doc.Content) == 0 {
		return ""
	}
	out := renderNode(doc, doc, 0, 0)
	if isEmptyOutput(out) {
		return ""
	}
	return jsTrim(out)
}

func isEmptyOutput(s string) bool {
	if jsTrim(s) == "" {
		return true
	}
	s = strings.ReplaceAll(s, "&nbsp;", "")
	s = strings.ReplaceAll(s, " ", "")
	return jsTrim(s) == ""
}

var indentingTypes = map[string]bool{"bulletList": true, "orderedList": true, "taskList": true}

type renderCtx struct {
	node   *jnode
	parent *jnode
	index  int
	level  int
}

func (c *renderCtx) childLevel() int {
	if indentingTypes[c.node.Type] {
		return c.level + 1
	}
	return c.level
}

// renderChildren is the helpers' renderChildren for an array of nodes.
func (c *renderCtx) renderChildren(nodes []*jnode, sep string) string {
	return renderNodes(nodes, c.node, sep, c.childLevel())
}

func (c *renderCtx) renderChild(child *jnode, idx int) string {
	return renderNode(child, c.node, idx, c.childLevel())
}

func (c *renderCtx) previous() *jnode {
	if c.parent != nil && c.index > 0 && c.index-1 < len(c.parent.Content) {
		return c.parent.Content[c.index-1]
	}
	return nil
}

func encodeTextForMarkdown(text string, n, parent *jnode) string {
	if parent != nil && (parent.Type == "codeBlock") {
		return text
	}
	for _, m := range n.Marks {
		if m.Type == "code" {
			return text
		}
	}
	return escapeMarkdownSyntax(encodeHTMLEntities(text))
}

func escapeMarkdownSyntax(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '~':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// renderNode is renderNodeToMarkdown.
func renderNode(n, parent *jnode, index, level int) string {
	if n.Type == "text" {
		return encodeTextForMarkdown(n.text(), n, parent)
	}
	c := &renderCtx{node: n, parent: parent, index: index, level: level}
	switch n.Type {
	case "doc":
		if n.Content == nil {
			return ""
		}
		return c.renderChildren(n.Content, "\n\n")
	case "paragraph":
		if len(n.Content) == 0 {
			if p := c.previous(); p != nil && p.Type == "paragraph" && len(p.Content) == 0 {
				return "&nbsp;"
			}
			return ""
		}
		return c.renderChildren(n.Content, "")
	case "heading":
		lvl := 1
		if n.Attrs.truthy("level") {
			v, _ := n.Attrs.get("level")
			lvl = parseIntJS(rawJSString(v))
		}
		if n.Content == nil {
			return ""
		}
		return strings.Repeat("#", max(lvl, 0)) + " " + c.renderChildren(n.Content, "")
	case "blockquote":
		if n.Content == nil {
			return ""
		}
		parts := make([]string, 0, len(n.Content))
		for i, ch := range n.Content {
			lines := strings.Split(c.renderChild(ch, i), "\n")
			for j, l := range lines {
				if jsTrim(l) == "" {
					lines[j] = ">"
				} else {
					lines[j] = "> " + l
				}
			}
			parts = append(parts, strings.Join(lines, "\n"))
		}
		return strings.Join(parts, "\n>\n")
	case "bulletList", "orderedList", "taskList":
		if n.Content == nil {
			return ""
		}
		return c.renderChildren(n.Content, "\n")
	case "listItem":
		return renderListItem(c)
	case "taskItem":
		prefix := "- [ ] "
		if n.Attrs.truthy("checked") {
			prefix = "- [x] "
		}
		return renderNested(c, prefix, false, true)
	case "codeBlock":
		lang := ""
		if n.Attrs.truthy("language") {
			v, _ := n.Attrs.get("language")
			lang = rawJSString(v)
		}
		if n.Content == nil {
			return "```" + lang + "\n\n```"
		}
		return strings.Join([]string{"```" + lang, c.renderChildren(n.Content, ""), "```"}, "\n")
	case "horizontalRule":
		return "---"
	case "hardBreak":
		return "  \n"
	case "table":
		return renderTable(c)
	case "image":
		return imageToMarkdown(n.Attrs)
	case "video":
		a := n.Attrs
		src, ok := embedSrc(a)
		if !ok {
			if s, has := a.strOrNil("src"); has {
				src = s
			} else {
				src = "media:" + a.jsString("file")
			}
		}
		name := "video"
		if a.truthy("name") {
			name = a.jsString("name")
		}
		return "[视频：" + name + "](" + src + ")"
	case "htmlBlock":
		code := ""
		if s, ok := n.Attrs.strOrNil("code"); ok {
			code = s
		}
		return "```html\n" + code + "\n```"
	case "sheet":
		name := ""
		if s, ok := n.Attrs.strOrNil("name"); ok {
			name = s
		}
		return sheetMarkdown(n.Attrs, name)
	case "pdf":
		return "[PDF：" + nullish(n.Attrs, "name") + "](media:" + nullish(n.Attrs, "file") + ")"
	case "attachment":
		return "[附件：" + nullish(n.Attrs, "name") + "](media:" + nullish(n.Attrs, "file") + ")"
	case "linkCard":
		label := ""
		if n.Attrs.truthy("title") {
			label = n.Attrs.jsString("title")
		} else if n.Attrs.truthy("href") {
			label = n.Attrs.jsString("href")
		}
		label = strings.NewReplacer("[", `\[`, "]", `\]`).Replace(label)
		return "[" + label + "](" + nullish(n.Attrs, "href") + ")"
	}
	return ""
}

// nullish is `${attrs.k ?? ""}`.
func nullish(a attrList, k string) string {
	v, ok := a.get(k)
	if !ok || string(v) == "null" {
		return ""
	}
	return rawJSString(v)
}

func parseIntJS(s string) int {
	s = jsTrim(s)
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	n := 0
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		n = n*10 + int(s[i]-'0')
		i++
	}
	if neg {
		return -n
	}
	return n
}

func hasEmptyLeadingParagraph(n *jnode) bool {
	if len(n.Content) == 0 {
		return false
	}
	f := n.Content[0]
	return f.Type == "paragraph" && len(f.Content) == 0
}

func listPrefix(c *renderCtx) string {
	pt := ""
	if c.parent != nil {
		pt = c.parent.Type
	}
	switch pt {
	case "bulletList":
		return "- "
	case "orderedList":
		start := 1
		if c.parent.Attrs.truthy("start") {
			v, _ := c.parent.Attrs.get("start")
			var f float64
			_ = json.Unmarshal(v, &f)
			start = int(f)
		}
		typ := ""
		if s, ok := c.parent.Attrs.strOrNil("type"); ok {
			typ = s
		}
		return listMarker(typ, start-1+c.index)
	}
	return "- "
}

func renderListItem(c *renderCtx) string {
	prefix := listPrefix(c)
	pt := ""
	if c.parent != nil {
		pt = c.parent.Type
	}
	out := renderNested(c, prefix, pt == "orderedList", false)
	if !hasEmptyLeadingParagraph(c.node) || c.level <= 1 {
		return out
	}
	return prefix + "&nbsp;" + out[min(len(prefix), len(out)):]
}

func columnWidth(s string) int {
	w := 0
	for _, r := range s {
		if r == '\t' {
			w += 4 - w%4
		} else {
			w++
		}
	}
	return w
}

// renderNested is renderNestedMarkdownContent.
func renderNested(c *renderCtx, prefix string, alignNested, indentMain bool) string {
	n := c.node
	if n.Content == nil {
		return ""
	}
	first, children := n.Content[0], n.Content[1:]
	main := c.renderChildren([]*jnode{first}, "")
	if indentMain {
		lines := strings.Split(main, "\n")
		for i := 1; i < len(lines); i++ {
			lines[i] = "  " + lines[i]
		}
		main = strings.Join(lines, "\n")
	}
	out := prefix + main
	for i, ch := range children {
		content := c.renderChild(ch, i+1)
		indent := "  "
		if alignNested {
			if pw := columnWidth(prefix); columnWidth("  ") < pw {
				indent = strings.Repeat(" ", pw)
			}
		}
		lines := strings.Split(content, "\n")
		for j, l := range lines {
			lines[j] = indent + l
		}
		ind := strings.Join(lines, "\n")
		if ch.Type == "paragraph" {
			out += "\n\n" + ind
		} else {
			out += "\n" + ind
		}
	}
	return out
}

var imageHrefNeedsBrackets = mustRe(`[\s()<>]`, "")

// imageToMarkdown is markdownImages.ts imageToMarkdown.
func imageToMarkdown(a attrList) string {
	alt := ""
	if v, ok := a.get("alt"); ok && string(v) != "null" {
		alt = rawJSString(v)
	}
	alt = strings.NewReplacer("[", `\[`, "]", `\]`, `\`, `\\`).Replace(alt)
	href := ""
	if a.truthy("src") {
		href = a.jsString("src")
	} else {
		href = "attachment:" + a.jsString("attachment")
	}
	if imageHrefNeedsBrackets.test(href) {
		href = "<" + href + ">"
	}
	return "![" + alt + "](" + href + ")"
}

var avPrefix = mustRe(`^av`, "i")

func embedSrc(a attrList) (string, bool) {
	embed, _ := a.strOrNil("embed")
	switch embed {
	case "youtube":
		return "https://www.youtube-nocookie.com/embed/" + encodeURIComponent(a.jsString("embedId")), true
	case "bilibili":
		id := a.jsString("embedId")
		q := "bvid=" + id
		if avPrefix.test(id) {
			q = "aid=" + sliceChars(id, 2)
		}
		return "https://player.bilibili.com/player.html?" + q + "&autoplay=0&high_quality=1&danmaku=0", true
	}
	return "", false
}

func encodeURIComponent(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// sheetMarkdown is lib/sheets.ts sheetMarkdown: the first sheet as a table.
func sheetMarkdown(a attrList, title string) string {
	v, ok := a.get("data")
	if !ok || string(v) == "null" {
		v = raw(`{"sheets":[]}`)
	}
	var wb struct {
		Sheets []struct {
			Rows [][]json.RawMessage `json:"rows"`
		} `json:"sheets"`
	}
	_ = json.Unmarshal(v, &wb)
	if len(wb.Sheets) == 0 || len(wb.Sheets[0].Rows) == 0 {
		return "[表格：" + title + "]"
	}
	esc := func(c json.RawMessage) string {
		s := rawJSString(c)
		s = strings.ReplaceAll(s, "|", `\|`)
		return strings.ReplaceAll(s, "\n", " ")
	}
	rows := wb.Sheets[0].Rows
	if len(rows) > 100 {
		rows = rows[:100]
	}
	line := func(r []json.RawMessage) string {
		cells := make([]string, len(r))
		for i, c := range r {
			cells[i] = esc(c)
		}
		return "| " + strings.Join(cells, " | ") + " |"
	}
	out := []string{line(rows[0])}
	seps := make([]string, len(rows[0]))
	for i := range seps {
		seps[i] = "---"
	}
	out = append(out, "| "+strings.Join(seps, " | ")+" |")
	for _, r := range rows[1:] {
		out = append(out, line(r))
	}
	return strings.Join(out, "\n")
}

// ---------- Tables ----------

var (
	cellBreakRe = mustRe(`[ \t]*\r?\n[ \t]*`, "g")
	wsRunRe     = mustRe(`\s+`, "g")
	cellPipeRe  = mustRe(`\\.|\|`, "g")
)

func renderTable(c *renderCtx) string {
	n := c.node
	if len(n.Content) == 0 {
		return ""
	}
	type cell struct {
		text   string
		header bool
		align  string
	}
	var rows [][]cell
	for _, row := range n.Content {
		var cells []cell
		for _, cn := range row.Content {
			raw := ""
			if len(cn.Content) > 1 {
				parts := make([]string, len(cn.Content))
				for i, ch := range cn.Content {
					// renderChildren of a single node renders its content.
					if ch.Content != nil {
						parts[i] = renderNodes(ch.Content, c.node, "", c.childLevel())
					} else {
						parts[i] = renderNode(ch, c.node, c.index, c.childLevel())
					}
				}
				raw = strings.Join(parts, "\n")
			} else if cn.Content != nil {
				raw = c.renderChildren(cn.Content, "")
			}
			single := cellBreakRe.replaceAll(raw, "<br>")
			single = strings.ReplaceAll(single, "\u001f", " ")
			single = jsTrim(wsRunRe.replaceAll(single, " "))
			text := cellPipeRe.replaceAllFunc(single, func(m []int) string {
				if single[m[0]:m[1]] == "|" {
					return `\|`
				}
				return single[m[0]:m[1]]
			})
			al, _ := cn.Attrs.strOrNil("align")
			if al != "left" && al != "right" && al != "center" {
				al = ""
			}
			cells = append(cells, cell{text, cn.Type == "tableHeader", al})
		}
		rows = append(rows, cells)
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return ""
	}
	widths := make([]int, cols)
	for _, r := range rows {
		for i := 0; i < cols; i++ {
			t := ""
			if i < len(r) {
				t = r[i].text
			}
			if l := utf16Len(t); l > widths[i] {
				widths[i] = l
			}
			if widths[i] < 3 {
				widths[i] = 3
			}
		}
	}
	pad := func(s string, w int) string { return s + strings.Repeat(" ", max(0, w-utf16Len(s))) }
	hasHeader := false
	for _, ce := range rows[0] {
		if ce.header {
			hasHeader = true
		}
	}
	aligns := make([]string, cols)
	for _, r := range rows {
		for i := 0; i < cols; i++ {
			if aligns[i] == "" && i < len(r) && r[i].align != "" {
				aligns[i] = r[i].align
			}
		}
	}
	var b strings.Builder
	b.WriteString("\n")
	heads := make([]string, cols)
	for i := range heads {
		t := ""
		if hasHeader && i < len(rows[0]) {
			t = rows[0][i].text
		}
		heads[i] = pad(t, widths[i])
	}
	b.WriteString("| " + strings.Join(heads, " | ") + " |\n")
	seps := make([]string, cols)
	for i, w := range widths {
		d := strings.Repeat("-", max(3, w))
		switch aligns[i] {
		case "left":
			d = ":" + d
		case "right":
			d = d + ":"
		case "center":
			d = ":" + d + ":"
		}
		seps[i] = d
	}
	b.WriteString("| " + strings.Join(seps, " | ") + " |\n")
	body := rows
	if hasHeader {
		body = rows[1:]
	}
	for _, r := range body {
		cs := make([]string, cols)
		for i := range cs {
			t := ""
			if i < len(r) {
				t = r[i].text
			}
			cs[i] = pad(t, widths[i])
		}
		b.WriteString("| " + strings.Join(cs, " | ") + " |\n")
	}
	return b.String()
}

// ---------- Marks ----------

// orderedMarks is a JavaScript Map of mark type → mark.
type orderedMarks struct {
	keys []string
	vals map[string]jmark
}

func newOM() *orderedMarks { return &orderedMarks{vals: map[string]jmark{}} }

func (m *orderedMarks) set(k string, v jmark) {
	if _, ok := m.vals[k]; !ok {
		m.keys = append(m.keys, k)
	}
	m.vals[k] = v
}

func (m *orderedMarks) has(k string) bool { _, ok := m.vals[k]; return ok }

func (m *orderedMarks) get(k string) (jmark, bool) { v, ok := m.vals[k]; return v, ok }

func (m *orderedMarks) del(k string) {
	if _, ok := m.vals[k]; !ok {
		return
	}
	delete(m.vals, k)
	for i, x := range m.keys {
		if x == k {
			m.keys = append(m.keys[:i:i], m.keys[i+1:]...)
			break
		}
	}
}

func (m *orderedMarks) clear() { m.keys = nil; m.vals = map[string]jmark{} }

func marksMap(ms []jmark) *orderedMarks {
	om := newOM()
	for _, x := range ms {
		om.set(x.Type, x)
	}
	return om
}

func hasSameMark(ms []jmark, typ string, attrs attrList) bool {
	for _, m := range ms {
		if m.Type == typ && attrsEqual(m.Attrs, attrs) {
			return true
		}
	}
	return false
}

var htmlReopen = map[string][2]string{"bold": {"<strong>", "</strong>"}, "italic": {"<em>", "</em>"}}

func shortestUnusedBacktickRun(text string) int {
	runs := map[int]bool{}
	n := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && text[i] == '`' {
			n++
			continue
		}
		if n > 0 {
			runs[n] = true
		}
		n = 0
	}
	l := 1
	for runs[l] {
		l++
	}
	return l
}

func markDelims(typ string, attrs attrList, markText string) (string, string) {
	switch typ {
	case "bold":
		return "**", "**"
	case "italic":
		return "*", "*"
	case "strike":
		return "~~", "~~"
	case "underline":
		return "<u>", "</u>"
	case "highlight":
		return "==", "=="
	case "code":
		fence := strings.Repeat("`", shortestUnusedBacktickRun(markText))
		pad := ""
		if strings.HasPrefix(markText, "`") || strings.HasSuffix(markText, "`") {
			pad = " "
		}
		return fence + pad, pad + fence
	case "link":
		href := nullish(attrs, "href")
		title := nullish(attrs, "title")
		if title != "" {
			return "[", "](" + href + ` "` + title + `")`
		}
		return "[", "](" + href + ")"
	}
	return "", ""
}

func markOpening(typ string, m jmark, mode, markText string) string {
	if mode == "html" {
		return htmlReopen[typ][0]
	}
	o, _ := markDelims(typ, m.Attrs, markText)
	return o
}

func markClosing(typ string, m jmark, mode, markText string) string {
	if mode == "html" {
		return htmlReopen[typ][1]
	}
	_, c := markDelims(typ, m.Attrs, markText)
	return c
}

type piece struct {
	node  *jnode
	index int
}

func expelMarkWhitespace(nodes []*jnode) []*piece {
	var pieces []*piece
	for i, n := range nodes {
		if n.Type != "text" || len(n.Marks) == 0 || n.text() == "" {
			pieces = append(pieces, &piece{n, i})
			continue
		}
		t := n.text()
		trimmed := jsTrim(t)
		if trimmed == "" || trimmed == t {
			pieces = append(pieces, &piece{n, i})
			continue
		}
		start := len(t) - len(jsTrimStart(t))
		end := start + len(trimmed)
		for _, s := range []string{t[:start], trimmed, t[end:]} {
			if s != "" {
				c := n.copy()
				s := s
				c.Text = &s
				pieces = append(pieces, &piece{c, i})
			}
		}
	}
	trim := func(order []*piece) {
		var continuing []jmark
		for _, p := range order {
			n := p.node
			var marks []jmark
			if n.Type == "text" {
				marks = n.Marks
			}
			if len(marks) == 0 || jsTrim(n.text()) != "" {
				continuing = marks
				continue
			}
			var keep []jmark
			for _, m := range marks {
				if hasSameMark(continuing, m.Type, m.Attrs) {
					keep = append(keep, m)
				}
			}
			continuing = keep
			if len(keep) != len(marks) {
				c := n.copy()
				c.Marks = keep
				if c.Marks == nil {
					c.Marks = []jmark{}
				}
				p.node = c
			}
		}
	}
	trim(pieces)
	rev := make([]*piece, len(pieces))
	for i, p := range pieces {
		rev[len(pieces)-1-i] = p
	}
	trim(rev)
	return pieces
}

func collectMarkSpanTexts(nodes []*jnode) []map[string]string {
	span := make([]map[string]string, len(nodes))
	for i := range span {
		span[i] = map[string]string{}
	}
	type run struct {
		idx  []int
		text string
	}
	open := map[string]*run{}
	var order []string
	flush := func(t string) {
		r, ok := open[t]
		if !ok {
			return
		}
		for _, i := range r.idx {
			span[i][t] = r.text
		}
		delete(open, t)
		for i, x := range order {
			if x == t {
				order = append(order[:i:i], order[i+1:]...)
				break
			}
		}
	}
	for i, n := range nodes {
		if n.Type != "text" {
			for _, t := range append([]string(nil), order...) {
				flush(t)
			}
			continue
		}
		types := map[string]bool{}
		var typeOrder []string
		for _, m := range n.Marks {
			if !types[m.Type] {
				types[m.Type] = true
				typeOrder = append(typeOrder, m.Type)
			}
		}
		for _, t := range append([]string(nil), order...) {
			if !types[t] {
				flush(t)
			}
		}
		for _, t := range typeOrder {
			r, ok := open[t]
			if !ok {
				r = &run{}
				open[t] = r
				order = append(order, t)
			}
			r.idx = append(r.idx, i)
			r.text += n.text()
		}
	}
	for _, t := range append([]string(nil), order...) {
		flush(t)
	}
	return span
}

type openMark struct {
	typ  string
	mark jmark
}

func marksToOpenFor(active, current *orderedMarks, next *jnode) []openMark {
	var out []openMark
	for _, k := range current.keys {
		m := current.vals[k]
		a, ok := active.get(k)
		if !ok || !attrsEqual(a.Attrs, m.Attrs) {
			out = append(out, openMark{k, m})
		}
	}
	if len(out) <= 1 {
		return out
	}
	var nextMarks []jmark
	if next != nil {
		nextMarks = next.Marks
	}
	cont := func(o openMark) bool { return hasSameMark(nextMarks, o.typ, o.mark.Attrs) }
	rank := func(t string) int {
		if s, ok := schemaMarks[t]; ok {
			return s.rank
		}
		return 1 << 30
	}
	sortInner := func(xs []openMark) {
		for i := 1; i < len(xs); i++ {
			for j := i; j > 0; j-- {
				a, b := xs[j-1], xs[j]
				ra, rb := rank(a.typ), rank(b.typ)
				less := rb > ra || (ra == rb && b.typ < a.typ) // b before a?
				if less {
					xs[j-1], xs[j] = b, a
				} else {
					break
				}
			}
		}
	}
	var ending, continuing []openMark
	for _, o := range out {
		if cont(o) {
			continuing = append(continuing, o)
		} else {
			ending = append(ending, o)
		}
	}
	sortInner(ending)
	sortInner(continuing)
	return append(ending, continuing...)
}

func marksToClose(current *orderedMarks, next *jnode) []string {
	var out []string
	for _, k := range current.keys {
		m := current.vals[k]
		if next == nil || !hasSameMark(next.Marks, k, m.Attrs) {
			out = append(out, k)
		}
	}
	return out
}

func markSetsEqual(a, b *orderedMarks) bool {
	if len(a.keys) != len(b.keys) {
		return false
	}
	for _, k := range a.keys {
		o, ok := b.get(k)
		if !ok || !attrsEqual(a.vals[k].Attrs, o.Attrs) {
			return false
		}
	}
	return true
}

func marksToCloseAtEnd(active, current *orderedMarks, next *jnode) []string {
	isLast := next == nil
	noMarks := next != nil && len(next.Marks) == 0
	different := next != nil && next.Marks != nil && !markSetsEqual(current, marksMap(next.Marks))
	var out []string
	if isLast || noMarks || different {
		if next != nil && next.Marks != nil {
			for i := len(active.keys) - 1; i >= 0; i-- {
				k := active.keys[i]
				if !hasSameMark(next.Marks, k, active.vals[k].Attrs) {
					out = append(out, k)
				}
			}
		} else {
			for i := len(active.keys) - 1; i >= 0; i-- {
				out = append(out, active.keys[i])
			}
		}
	}
	return out
}

var leadingWS = mustRe(`^\s+`, "")
var trailingBangs = mustRe(`(\\*)!$`, "")
var codeIndentStart = mustRe(`^(?: {4}| {0,3}\t)`, "")

// renderNodes renders an array of sibling nodes, opening and closing marks
// at their boundaries (renderNodesWithMarkBoundaries).
func renderNodes(nodes []*jnode, parent *jnode, sep string, level int) string {
	type res struct {
		idx int
		s   string
	}
	var result []*res
	byIdx := map[int]*res{}
	put := func(i int, s string, appendTo bool) {
		r, ok := byIdx[i]
		if !ok {
			r = &res{idx: i}
			byIdx[i] = r
			result = append(result, r)
		}
		if appendTo {
			r.s += s
		} else {
			r.s = s
		}
	}
	pieces := expelMarkWhitespace(nodes)
	active := newOM()
	reopenHTML := map[string]bool{}
	modes := map[string]string{}
	pnodes := make([]*jnode, len(pieces))
	for i, p := range pieces {
		pnodes[i] = p.node
	}
	spans := collectMarkSpanTexts(pnodes)
	spanAt := func(i int, t string) string {
		if i < 0 || i >= len(spans) {
			return ""
		}
		return spans[i][t]
	}
	for i, p := range pieces {
		n := p.node
		var next *jnode
		if i+1 < len(pieces) {
			next = pieces[i+1].node
		}
		if n.Type == "" {
			continue
		}
		if n.Type == "text" {
			text := encodeTextForMarkdown(n.text(), n, parent)
			current := marksMap(n.Marks)
			toOpen := marksToOpenFor(active, current, next)
			toClose := marksToClose(current, next)
			var closingHere []string
			for _, t := range toClose {
				if active.has(t) {
					closingHere = append(closingHere, t)
				}
			}
			crossed := len(closingHere) > 0 && len(toOpen) > 0
			if !crossed {
				for j := len(toClose) - 1; j >= 0; j-- {
					t := toClose[j]
					if !active.has(t) {
						continue
					}
					m, _ := current.get(t)
					text += markClosing(t, m, modes[t], spanAt(i, t))
					active.del(t)
					delete(modes, t)
				}
			}
			lead := ""
			if len(toOpen) > 0 {
				if mm := leadingWS.match(text); mm != nil {
					lead = mm[0]
				}
			}
			text = text[len(lead):]
			for _, o := range toOpen {
				mode := "markdown"
				if reopenHTML[o.typ] {
					mode = "html"
				}
				text = markOpening(o.typ, o.mark, mode, spanAt(i, o.typ)) + text
				modes[o.typ] = mode
				delete(reopenHTML, o.typ)
			}
			if !crossed {
				for j := len(toOpen) - 1; j >= 0; j-- {
					active.set(toOpen[j].typ, toOpen[j].mark)
				}
			}
			var atEnd []string
			if crossed {
				nextTypes := map[string]bool{}
				if next != nil {
					for _, m := range next.Marks {
						nextTypes[m.Type] = true
					}
				}
				for _, o := range toOpen {
					if _, ok := htmlReopen[o.typ]; ok && nextTypes[o.typ] {
						reopenHTML[o.typ] = true
					}
				}
				pos := func(t string) int {
					for x, k := range active.keys {
						if k == t {
							return x
						}
					}
					return -1
				}
				lifo := append([]string(nil), closingHere...)
				for a := 1; a < len(lifo); a++ {
					for b := a; b > 0 && pos(lifo[b]) > pos(lifo[b-1]); b-- {
						lifo[b], lifo[b-1] = lifo[b-1], lifo[b]
					}
				}
				for _, o := range toOpen {
					atEnd = append(atEnd, o.typ)
				}
				atEnd = append(atEnd, lifo...)
			} else {
				atEnd = marksToCloseAtEnd(active, current, next)
			}
			for _, t := range atEnd {
				m, ok := active.get(t)
				if !ok {
					m, _ = current.get(t)
				}
				text += markClosing(t, m, modes[t], spanAt(i, t))
				active.del(t)
				delete(modes, t)
			}
			put(p.index, lead+text, true)
			continue
		}
		nodeTypes := map[string]bool{}
		for _, m := range n.Marks {
			nodeTypes[m.Type] = true
		}
		reopen := newOM()
		reopenModes := map[string]string{}
		for _, k := range active.keys {
			m := active.vals[k]
			if nodeTypes[k] && next != nil && hasSameMark(next.Marks, k, m.Attrs) {
				reopen.set(k, m)
				md := modes[k]
				if md == "" {
					md = "markdown"
				}
				reopenModes[k] = md
			}
		}
		before := ""
		for j := len(active.keys) - 1; j >= 0; j-- {
			k := active.keys[j]
			if c := markClosing(k, active.vals[k], modes[k], spanAt(i-1, k)); c != "" {
				before = c + before
			}
		}
		active.clear()
		modes = map[string]string{}
		content := renderNode(n, parent, p.index, level)
		after := ""
		if n.Type != "hardBreak" {
			for _, k := range reopen.keys {
				md := reopenModes[k]
				if md == "" {
					md = "markdown"
				}
				modes[k] = md
				after += markOpening(k, reopen.vals[k], md, spanAt(i+1, k))
				active.set(k, reopen.vals[k])
			}
		}
		put(p.index, before+content+after, false)
	}
	rendered := make([]string, len(result))
	for i, r := range result {
		rendered[i] = r.s
	}
	if sep == "" {
		prev := -1
		for i, s := range rendered {
			if s == "" {
				continue
			}
			if prev >= 0 && strings.HasPrefix(s, "[") {
				if m := trailingBangs.match(rendered[prev]); m != nil && len(m[1])%2 == 0 {
					rendered[prev] = rendered[prev][:len(rendered[prev])-1] + `\!`
				}
			}
			prev = i
		}
	}
	md := strings.Join(rendered, sep)
	if parent != nil && parent.Type == "paragraph" && codeIndentStart.test(md) {
		for _, p := range pieces {
			if p.node.Type != "text" || jsTrim(p.node.text()) != "" {
				if len(p.node.Marks) > 0 {
					r, w := utf8.DecodeRuneInString(md)
					return "&#" + strconv.Itoa(int(r)) + ";" + md[w:]
				}
				break
			}
		}
	}
	return md
}

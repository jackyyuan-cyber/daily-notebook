package mcptools

// Markdown → Tiptap JSON: @tiptap/markdown's MarkdownManager.parse with the
// parse handlers of the note editor's extensions (StarterKit, task lists,
// tables, highlight, the image block…), then content.ts's parseMarkdown,
// which lifts images out of the paragraphs Markdown puts them in.

import (
	"strings"
)

type mdParser struct {
	lx *mdLexer // the parse's lexer, for tokenizeInline
}

// parseMarkdownDoc is editor.markdown.parse(md) followed by liftImages,
// then liftVideos (mdvideo.go), which the editor has no counterpart of.
func parseMarkdownDoc(md string) *jnode {
	p := &mdParser{lx: newLexer()}
	tokens := p.lx.lex(md)
	content := p.parseTokens(tokens, true)
	if content == nil {
		content = []*jnode{}
	}
	doc := liftImages(&jnode{Type: "doc", Content: content})
	doc.Content = liftVideos(doc.Content)
	return doc
}

var trailingBlankLines = mustRe(`\n[^\S\n]*(?:\n[^\S\n]*)+$`, "")

func extractAbsorbedBlankLines(tokens []*mdToken) []*mdToken {
	var out []*mdToken
	for i, t := range tokens {
		if t.Type == "space" || (i+1 < len(tokens) && tokens[i+1].Type == "space") {
			out = append(out, t)
			continue
		}
		m := trailingBlankLines.match(t.Raw)
		if m == nil {
			out = append(out, t)
			continue
		}
		c := t.clone()
		c.Raw = t.Raw[:len(t.Raw)-len(m[0])]
		out = append(out, c, &mdToken{Type: "space", Raw: m[0]})
	}
	return out
}

func (p *mdParser) parseTokens(tokens []*mdToken, implicit bool) []*jnode {
	if implicit {
		tokens = extractAbsorbedBlankLines(tokens)
	}
	var nonSpace []int
	for i, t := range tokens {
		if t.Type != "space" {
			nonSpace = append(nonSpace, i)
		}
	}
	prev := -1
	ptr := 0
	out := []*jnode{}
	for i, t := range tokens {
		for ptr < len(nonSpace) && nonSpace[ptr] < i {
			prev = nonSpace[ptr]
			ptr++
		}
		if implicit && t.Type == "space" {
			next := -1
			if ptr < len(nonSpace) {
				next = nonSpace[ptr]
			}
			out = append(out, implicitParagraphs(t, prev, next)...)
			continue
		}
		out = append(out, p.parseToken(t, implicit)...)
	}
	return out
}

func implicitParagraphs(t *mdToken, prev, next int) []*jnode {
	n := strings.Count(strings.ReplaceAll(t.Raw, "\r\n", "\n"), "\n\n")
	if n == 0 {
		return nil
	}
	boundary := prev == -1 || next == -1
	count := n
	if !boundary {
		count = n - 1
	}
	var out []*jnode
	for i := 0; i < count; i++ {
		out = append(out, &jnode{Type: "paragraph", Content: []*jnode{}})
	}
	return out
}

// parseToken returns the nodes for a block token (nil: nothing).
func (p *mdParser) parseToken(t *mdToken, implicit bool) []*jnode {
	if t.Type == "" {
		return nil
	}
	if t.Type == "list" {
		return p.parseListToken(t)
	}
	if out, ok := p.runHandlers(t); ok {
		return out
	}
	return p.fallback(t, implicit)
}

// runHandlers tries the extensions registered for the token's type; ok is
// false when none produced anything.
func (p *mdParser) runHandlers(t *mdToken) ([]*jnode, bool) {
	switch t.Type {
	case "paragraph":
		return p.paragraph(t), true
	case "heading":
		lvl := t.Depth
		if lvl < 1 {
			lvl = 1
		}
		if lvl > 3 {
			return []*jnode{{Type: "paragraph", Content: p.parseInline(t.Tokens)}}, true
		}
		return []*jnode{{Type: "heading", Attrs: attrList{{"level", rawNum(float64(lvl))}}, Content: p.parseInline(t.Tokens)}}, true
	case "blockquote":
		return []*jnode{{Type: "blockquote", Content: p.parseTokens(t.Tokens, true)}}, true
	case "hr":
		return []*jnode{{Type: "horizontalRule"}}, true
	case "br":
		return []*jnode{{Type: "hardBreak"}}, true
	case "code":
		if !strings.HasPrefix(t.Raw, "```") && !strings.HasPrefix(t.Raw, "~~~") && t.CodeBlockStyle != "indented" {
			return nil, false
		}
		lang := rawNull
		if t.Lang != "" {
			lang = rawStr(t.Lang)
		}
		var content []*jnode = []*jnode{}
		if t.Text != "" {
			content = []*jnode{textNode(t.Text)}
		}
		return []*jnode{{Type: "codeBlock", Attrs: attrList{{"language", lang}}, Content: content}}, true
	case "list":
		// bulletList, then orderedList.
		if !t.Ordered {
			return []*jnode{{Type: "bulletList", Content: p.parseTokens(t.Items, false)}}, true
		}
		return []*jnode{p.orderedList(t)}, true
	case "list_item":
		return []*jnode{p.listItem(t)}, true
	case "taskList":
		return []*jnode{{Type: "taskList", Content: p.parseTokens(t.Items, false)}}, true
	case "taskItem":
		return []*jnode{p.taskItem(t)}, true
	case "table":
		return []*jnode{p.tableNode(t)}, true
	case "image":
		return []*jnode{imageFromToken(t)}, true
	case "text":
		return []*jnode{textNode(t.Text)}, true
	case "strong", "em", "del", "codespan", "link", "underline", "highlight":
		m := p.markResult(t)
		return m.content, true
	}
	return nil, false
}

func (p *mdParser) fallback(t *mdToken, implicit bool) []*jnode {
	switch t.Type {
	case "paragraph":
		return []*jnode{{Type: "paragraph", Content: p.parseInline(t.Tokens)}}
	case "text":
		return []*jnode{textNode(decodeHTMLEntities(t.Text))}
	case "html":
		return p.parseHTMLToken(t)
	case "escape":
		return []*jnode{textNode(t.Text)}
	case "space":
		return nil
	}
	if t.Tokens != nil {
		return p.parseTokens(t.Tokens, implicit)
	}
	return nil
}

var (
	taskItemRawRe = mustRe(`^(\s*)[-+*]\s+\[([ xX])\]\s+`, "")
	taskFirstLine = mustRe(`^\s*[-+*]\s+\[([ xX])\]\s+(.*)$`, "")
)

func isTaskItem(t *mdToken) (bool, bool, int) {
	raw := t.Raw
	if raw == "" {
		raw = t.Text
	}
	m := taskItemRawRe.match(raw)
	if m == nil {
		return false, false, 0
	}
	return true, strings.ToLower(m[2]) == "x", utf16Len(m[1])
}

func (p *mdParser) parseListToken(t *mdToken) []*jnode {
	if len(t.Items) == 0 {
		return p.parseWithHandlers(t)
	}
	hasTask, hasNon := false, false
	for _, it := range t.Items {
		if ok, _, _ := isTaskItem(it); ok {
			hasTask = true
		} else {
			hasNon = true
		}
	}
	if !hasTask || !hasNon {
		return p.parseWithHandlers(t)
	}
	type group struct {
		typ   string
		items []*mdToken
	}
	var groups []group
	var cur []*mdToken
	curType := ""
	for _, item := range t.Items {
		isTask, checked, indent := isTaskItem(item)
		processed := item
		if isTask {
			raw := item.Raw
			if raw == "" {
				raw = item.Text
			}
			lines := strings.Split(raw, "\n")
			main := ""
			if m := taskFirstLine.match(lines[0]); m != nil {
				main = m[2]
			}
			var nested []*mdToken
			if len(lines) > 1 {
				rest := lines[1:]
				if jsTrim(strings.Join(rest, "\n")) != "" {
					minIndent := -1
					for _, l := range rest {
						if jsTrim(l) != "" {
							ind := utf16Len(l) - utf16Len(jsTrimStart(l))
							if minIndent < 0 || ind < minIndent {
								minIndent = ind
							}
						}
					}
					if minIndent >= 0 {
						trimmed := make([]string, len(rest))
						for i, l := range rest {
							if jsTrim(l) == "" {
								trimmed[i] = ""
							} else {
								trimmed[i] = sliceChars(l, minIndent)
							}
						}
						if nc := jsTrim(strings.Join(trimmed, "\n")); nc != "" {
							nested = newLexer().lex(nc + "\n")
						}
					}
				}
			}
			processed = &mdToken{Type: "taskItem", MainContent: main, IndentLevel: indent, Checked: checked, Text: main,
				Tokens: p.lx.inlineTokens(main, nil), NestedTokens: nested}
		}
		typ := "list"
		if isTask {
			typ = "taskList"
		}
		if curType != typ {
			if len(cur) > 0 {
				groups = append(groups, group{curType, cur})
			}
			cur = []*mdToken{processed}
			curType = typ
		} else {
			cur = append(cur, processed)
		}
	}
	if len(cur) > 0 {
		groups = append(groups, group{curType, cur})
	}
	var out []*jnode
	for _, g := range groups {
		sub := t.clone()
		sub.Type = g.typ
		sub.Items = g.items
		out = append(out, p.parseToken(sub, false)...)
	}
	return out
}

func (p *mdParser) parseWithHandlers(t *mdToken) []*jnode {
	if out, ok := p.runHandlers(t); ok {
		return out
	}
	return p.fallback(t, false)
}

func (p *mdParser) paragraph(t *mdToken) []*jnode {
	toks := t.Tokens
	if len(toks) == 1 && toks[0].Type == "image" {
		return p.parseTokens([]*mdToken{toks[0]}, false)
	}
	content := p.parseInline(toks)
	if len(toks) == 1 && toks[0].Type == "text" &&
		(toks[0].Raw == "&nbsp;" || toks[0].Text == "&nbsp;" || toks[0].Raw == " " || toks[0].Text == " ") &&
		len(content) == 1 && content[0].Type == "text" && (content[0].text() == "&nbsp;" || content[0].text() == " ") {
		return []*jnode{{Type: "paragraph", Content: []*jnode{}}}
	}
	return []*jnode{{Type: "paragraph", Content: content}}
}

// orderedList is OrderedList.parseMarkdown.
func (p *mdParser) orderedList(t *mdToken) *jnode {
	start := t.Start
	if start == 0 {
		start = 1
	}
	var content []*jnode = []*jnode{}
	if t.Items != nil {
		content = p.parseListItems(t.Items)
	}
	var attrs attrList
	if start != 1 {
		attrs = append(attrs, attrKV{"start", rawNum(float64(start))})
	}
	if t.TypeMarker != "" {
		attrs = append(attrs, attrKV{"type", rawStr(t.TypeMarker)})
	}
	return &jnode{Type: "orderedList", Attrs: attrs, Content: content}
}

func (p *mdParser) parseListItems(items []*mdToken) []*jnode {
	out := []*jnode{}
	for _, item := range items {
		if item.Type != "list_item" {
			got := p.parseTokens([]*mdToken{item}, false)
			if len(got) > 0 {
				out = append(out, got[0])
			} else {
				out = append(out, nil)
			}
			continue
		}
		content := []*jnode{}
		for _, it := range item.Tokens {
			switch {
			case it.Type == "paragraph" || it.Type == "list" || it.Type == "blockquote" || it.Type == "code":
				content = append(content, p.parseTokens([]*mdToken{it}, false)...)
			case it.Type == "text" && it.Tokens != nil:
				content = append(content, &jnode{Type: "paragraph", Content: p.parseTokens([]*mdToken{it}, false)})
			default:
				content = append(content, p.parseTokens([]*mdToken{it}, false)...)
			}
		}
		out = append(out, &jnode{Type: "listItem", Content: content})
	}
	return out
}

// listItem is ListItem.parseMarkdown.
func (p *mdParser) listItem(t *mdToken) *jnode {
	var content []*jnode
	if len(t.Tokens) > 0 {
		if first := t.Tokens[0]; t.Text != "" && len(t.Tokens) == 1 && first.Type == "list" && first.Ordered && first.Raw == t.Text {
			return &jnode{Type: "listItem", Content: []*jnode{{Type: "paragraph", Content: p.parseInline(p.lx.inlineTokens(t.Text, nil))}}}
		}
		first, rest := t.Tokens[0], t.Tokens[1:]
		if first.Type == "heading" {
			c := []*jnode{{Type: "paragraph", Content: p.parseInline(first.Tokens)}}
			if len(rest) > 0 {
				c = append(c, p.parseTokens(rest, true)...)
			}
			return &jnode{Type: "listItem", Content: c}
		}
		hasPara := false
		for _, x := range t.Tokens {
			if x.Type == "paragraph" {
				hasPara = true
			}
		}
		if hasPara {
			content = p.parseTokens(t.Tokens, true)
		} else if first.Type == "text" && len(first.Tokens) > 0 {
			content = []*jnode{{Type: "paragraph", Content: p.parseInline(first.Tokens)}}
			if len(t.Tokens) > 1 {
				content = append(content, p.parseTokens(t.Tokens[1:], true)...)
			}
		} else {
			content = p.parseTokens(t.Tokens, true)
		}
	}
	if len(content) == 0 {
		content = []*jnode{{Type: "paragraph", Content: []*jnode{}}}
	}
	if content[0] != nil && content[0].Type != "paragraph" {
		content = append([]*jnode{{Type: "paragraph", Content: []*jnode{}}}, content...)
	}
	return &jnode{Type: "listItem", Content: content}
}

// taskItem is TaskItem.parseMarkdown.
func (p *mdParser) taskItem(t *mdToken) *jnode {
	var content []*jnode
	if len(t.Tokens) > 0 {
		content = append(content, &jnode{Type: "paragraph", Content: p.parseInline(t.Tokens)})
	} else if t.Text != "" {
		content = append(content, &jnode{Type: "paragraph", Content: []*jnode{{Type: "text", Attrs: attrList{{"text", rawStr(t.Text)}}}}})
	} else {
		content = append(content, &jnode{Type: "paragraph", Content: []*jnode{}})
	}
	if len(t.NestedTokens) > 0 {
		content = append(content, p.parseTokens(t.NestedTokens, false)...)
	}
	checked := "false"
	if t.Checked {
		checked = "true"
	}
	return &jnode{Type: "taskItem", Attrs: attrList{{"checked", []byte(checked)}}, Content: content}
}

func (p *mdParser) tableNode(t *mdToken) *jnode {
	rows := []*jnode{}
	align := func(i int, cell *mdToken) attrList {
		a := ""
		if i < len(t.Align) {
			a = t.Align[i]
		}
		if a == "left" || a == "right" || a == "center" {
			return attrList{{"align", rawStr(a)}}
		}
		return nil
	}
	if t.Header != nil {
		cells := []*jnode{}
		for i, c := range t.Header {
			cells = append(cells, &jnode{Type: "tableHeader", Attrs: align(i, c), Content: []*jnode{{Type: "paragraph", Content: p.parseInline(c.Tokens)}}})
		}
		rows = append(rows, &jnode{Type: "tableRow", Content: cells})
	}
	for _, row := range t.Rows {
		cells := []*jnode{}
		for i, c := range row {
			cells = append(cells, &jnode{Type: "tableCell", Attrs: align(i, c), Content: []*jnode{{Type: "paragraph", Content: p.parseInline(c.Tokens)}}})
		}
		rows = append(rows, &jnode{Type: "tableRow", Content: cells})
	}
	return &jnode{Type: "table", Content: rows}
}

var attachmentHref = mustRe(`^attachment:([\w-]+)$`, "")

// imageFromToken is markdownImages.ts imageFromToken.
func imageFromToken(t *mdToken) *jnode {
	href := jsTrim(t.Href)
	alt := t.Text
	if m := attachmentHref.match(href); m != nil {
		return &jnode{Type: "image", Attrs: attrList{{"attachment", rawStr(m[1])}, {"alt", rawStr(alt)}}}
	}
	src := rawNull
	if href != "" {
		src = rawStr(href)
	}
	return &jnode{Type: "image", Attrs: attrList{{"src", src}, {"alt", rawStr(alt)}}}
}

type markRes struct {
	mark    string
	attrs   attrList
	content []*jnode
}

func (p *mdParser) markResult(t *mdToken) markRes {
	switch t.Type {
	case "strong":
		return markRes{mark: "bold", content: p.parseInline(t.Tokens)}
	case "em":
		return markRes{mark: "italic", content: p.parseInline(t.Tokens)}
	case "del":
		return markRes{mark: "strike", content: p.parseInline(t.Tokens)}
	case "underline":
		return markRes{mark: "underline", content: p.parseInline(t.Tokens)}
	case "highlight":
		return markRes{mark: "highlight", content: p.parseInline(t.Tokens)}
	case "codespan":
		return markRes{mark: "code", content: []*jnode{textNode(t.Text)}}
	case "link":
		title := rawNull
		if t.Title != "" {
			title = rawStr(t.Title)
		}
		return markRes{mark: "link", attrs: attrList{{"href", rawStr(t.Href)}, {"title", title}}, content: p.parseInline(t.Tokens)}
	}
	return markRes{}
}

func applyMarkToContent(mark string, attrs attrList, content []*jnode) []*jnode {
	out := make([]*jnode, 0, len(content))
	for _, n := range content {
		c := n.copy()
		if n.Type == "text" {
			m := jmark{Type: mark, Attrs: attrs}
			c.Marks = append(append([]jmark{}, n.Marks...), m)
		} else if n.Content != nil {
			c.Content = applyMarkToContent(mark, attrs, n.Content)
		} else {
			c.Content = nil
		}
		out = append(out, c)
	}
	return out
}

var (
	htmlClosingRe = mustRe(`^<\/[\s]*[\w-]+`, "i")
	htmlOpenRe    = mustRe(`^<[\s]*([\w-]+)(\s|>|\/|$)`, "i")
)

func (p *mdParser) parseInline(tokens []*mdToken) []*jnode {
	result := []*jnode{}
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch t.Type {
		case "text":
			result = append(result, textNode(decodeHTMLEntities(t.Text)))
		case "escape":
			result = append(result, textNode(t.Text))
		case "html":
			raw := t.Raw
			if raw == "" {
				raw = t.Text
			}
			isClosing := htmlClosingRe.test(raw)
			om := htmlOpenRe.match(raw)
			if !isClosing && om != nil && !strings.HasSuffix(raw, "/>") {
				closing := mustRe(`^<\/\s*`+regexpQuote(om[1])+`\b`, "i")
				found := -1
				parts := []string{raw}
				for j := i + 1; j < len(tokens); j++ {
					tr := tokens[j].Raw
					if tr == "" {
						tr = tokens[j].Text
					}
					parts = append(parts, tr)
					if tokens[j].Type == "html" && closing.test(tr) {
						found = j
						break
					}
				}
				if found != -1 {
					merged := strings.Join(parts, "")
					result = append(result, p.parseHTMLToken(&mdToken{Type: "html", Raw: merged, Text: merged})...)
					i = found
					continue
				}
			}
			result = append(result, p.parseHTMLToken(t)...)
		case "":
		default:
			if out, ok := p.inlineHandler(t); ok {
				result = append(result, out...)
			} else if t.Tokens != nil {
				result = append(result, p.parseInline(t.Tokens)...)
			}
		}
	}
	// Merge adjacent text nodes with the same marks.
	for i := len(result) - 1; i > 0; i-- {
		cur, prev := result[i], result[i-1]
		if cur.Type == "text" && prev.Type == "text" && marksEqual(cur.Marks, prev.Marks) {
			s := prev.text() + cur.text()
			c := prev.copy()
			c.Text = &s
			result[i-1] = c
			result = append(result[:i], result[i+1:]...)
		}
	}
	return result
}

// inlineHandler runs a handler for an inline token; ok false: none registered.
func (p *mdParser) inlineHandler(t *mdToken) ([]*jnode, bool) {
	switch t.Type {
	case "strong", "em", "del", "codespan", "link", "underline", "highlight":
		m := p.markResult(t)
		return applyMarkToContent(m.mark, m.attrs, m.content), true
	case "br":
		return []*jnode{{Type: "hardBreak"}}, true
	case "image":
		return []*jnode{imageFromToken(t)}, true
	case "paragraph", "heading", "blockquote", "hr", "code", "list", "list_item", "taskList", "taskItem", "table":
		out, _ := p.runHandlers(t)
		return out, true
	}
	return nil, false
}

func regexpQuote(s string) string {
	var b strings.Builder
	for _, c := range s {
		if strings.ContainsRune(`.*+?^${}()|[]\`, c) {
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func marksEqual(a, b []jmark) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, ma := range a {
		found := false
		for i, mb := range b {
			if !used[i] && ma.Type == mb.Type && attrsEqual(ma.Attrs, mb.Attrs) {
				used[i] = true
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// attrsEqual compares attribute objects (nil is undefined).
func attrsEqual(a, b attrList) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if len(a) != len(b) {
		return false
	}
	for _, kv := range a {
		v, ok := b.get(kv.Key)
		if !ok || string(v) != string(kv.Val) {
			return false
		}
	}
	return true
}

// ---------- HTML in Markdown ----------

// parseHTMLToken: without a DOM, Tiptap keeps HTML as the literal text it is.
func (p *mdParser) parseHTMLToken(t *mdToken) []*jnode {
	html := t.Text
	if html == "" {
		html = t.Raw
	}
	if jsTrim(html) == "" {
		return nil
	}
	text := jsTrimEnd(html)
	if text == "" {
		return nil
	}
	if t.Block {
		return []*jnode{{Type: "paragraph", Content: []*jnode{textNode(text)}}}
	}
	return []*jnode{textNode(text)}
}

// ---------- Entities ----------

var entityRe = mustRe(`&(?:#(\d{1,7})|#[xX]([0-9a-fA-F]{1,6})|(lt|gt|quot|amp));`, "g")

var windows1252 = map[int]rune{
	0x80: 0x20ac, 0x82: 0x201a, 0x83: 0x0192, 0x84: 0x201e, 0x85: 0x2026, 0x86: 0x2020, 0x87: 0x2021,
	0x88: 0x02c6, 0x89: 0x2030, 0x8a: 0x0160, 0x8b: 0x2039, 0x8c: 0x0152, 0x8e: 0x017d, 0x91: 0x2018,
	0x92: 0x2019, 0x93: 0x201c, 0x94: 0x201d, 0x95: 0x2022, 0x96: 0x2013, 0x97: 0x2014, 0x98: 0x02dc,
	0x99: 0x2122, 0x9a: 0x0161, 0x9b: 0x203a, 0x9c: 0x0153, 0x9e: 0x017e, 0x9f: 0x0178,
}

func decodeCodePoint(cp int) string {
	if cp == 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff) {
		return "�"
	}
	if r, ok := windows1252[cp]; ok {
		return string(r)
	}
	return string(rune(cp))
}

func decodeHTMLEntities(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	return entityRe.replaceAllFunc(s, func(c []int) string {
		switch {
		case capHas(c, 1):
			n := 0
			for _, d := range s[c[2]:c[3]] {
				n = n*10 + int(d-'0')
			}
			return decodeCodePoint(n)
		case capHas(c, 2):
			n := 0
			for _, d := range strings.ToLower(s[c[4]:c[5]]) {
				if d >= 'a' {
					n = n*16 + int(d-'a') + 10
				} else {
					n = n*16 + int(d-'0')
				}
			}
			return decodeCodePoint(n)
		}
		return map[string]string{"lt": "<", "gt": ">", "quot": `"`, "amp": "&"}[s[c[6]:c[7]]]
	})
}

func encodeHTMLEntities(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}

// ---------- liftImages (markdownImages.ts) ----------

func isBreakNode(n *jnode) bool {
	return n.Type == "hardBreak" || (n.Type == "text" && jsTrim(n.text()) == "")
}

func trimInline(run []*jnode) []*jnode {
	from, to := 0, len(run)
	for from < to && isBreakNode(run[from]) {
		from++
	}
	for to > from && isBreakNode(run[to-1]) {
		to--
	}
	out := append([]*jnode(nil), run[from:to]...)
	if len(out) > 0 && out[0].Type == "text" {
		c := out[0].copy()
		s := jsTrimStart(c.text())
		c.Text = &s
		out[0] = c
	}
	if len(out) > 0 && out[len(out)-1].Type == "text" {
		c := out[len(out)-1].copy()
		s := jsTrimEnd(c.text())
		c.Text = &s
		out[len(out)-1] = c
	}
	return out
}

func liftImages(doc *jnode) *jnode {
	if doc.Content == nil {
		return doc
	}
	c := doc.copy()
	c.Content = liftIn(doc.Content, "doc")
	return c
}

func liftIn(nodes []*jnode, parent string) []*jnode {
	out := []*jnode{}
	for _, n := range nodes {
		if n == nil {
			out = append(out, n)
			continue
		}
		spec, known := schemaNodes[n.Type]
		if n.Content == nil {
			out = append(out, n)
		} else if known && spec.textblock && hasImage(n.Content) {
			var run []*jnode
			flush := func() {
				kept := trimInline(run)
				if len(kept) > 0 {
					c := n.copy()
					c.Content = kept
					out = append(out, c)
				}
				run = nil
			}
			for _, ch := range n.Content {
				if ch != nil && ch.Type == "image" {
					flush()
					out = append(out, ch)
				} else {
					run = append(run, ch)
				}
			}
			flush()
		} else {
			c := n.copy()
			pt := ""
			if known {
				pt = n.Type
			}
			c.Content = liftIn(n.Content, pt)
			out = append(out, c)
		}
	}
	// A list item must open with a paragraph.
	if parent != "" && len(out) > 0 && out[0] != nil {
		if _, known := schemaNodes[out[0].Type]; known && !firstMatches(parent, out[0].Type) && firstMatches(parent, "paragraph") {
			out = append([]*jnode{{Type: "paragraph"}}, out...)
		}
	}
	return out
}

func hasImage(nodes []*jnode) bool {
	for _, n := range nodes {
		if n != nil && n.Type == "image" {
			return true
		}
	}
	return false
}

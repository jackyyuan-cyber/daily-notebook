package mcptools

// The tokenizers the editor's extensions add to marked: ordered lists
// (Tiptap's own, with roman and letter markers), task lists, tables whose
// code spans hold pipes, ==highlight== and <u>underline</u>. marked tries
// them before its own rules, the last registered first.

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// blockExtension runs the block tokenizers: table, taskList, orderedList.
func (lx *mdLexer) blockExtension(src string, tokens []*mdToken) *mdToken {
	if t := lx.tableExt(src); t != nil {
		return t
	}
	if t := lx.taskListExt(src); t != nil {
		return t
	}
	if t := lx.orderedListExt(src); t != nil {
		return t
	}
	return nil
}

// blockStartIndex is the nearest start any block extension reports, -1 for none.
func blockStartIndex(src string) int {
	best := -1
	for _, i := range []int{-1, taskListStart(src), tableStart(src)} {
		if i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

func (lx *mdLexer) inlineExtension(src string) *mdToken {
	if t := lx.highlightExt(src); t != nil {
		return t
	}
	if t := lx.underlineExt(src); t != nil {
		return t
	}
	return nil
}

func inlineStartIndex(src string) int {
	best := -1
	for _, i := range []int{underlineStart(src), strings.Index(src, "==")} {
		if i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	return best
}

// ---------- Highlight and underline ----------

var highlightRe = mustRe(`^(==)(?!\s)([^=]*[^=\s])(==)`, "")

func (lx *mdLexer) highlightExt(src string) *mdToken {
	m := highlightRe.match(src)
	if m == nil {
		return nil
	}
	inner := jsTrim(m[2])
	return &mdToken{Type: "highlight", Raw: m[0], Text: inner, Tokens: lx.inlineTokens(inner, nil)}
}

func underlineStart(src string) int {
	for i := 0; i+3 <= len(src); i++ {
		if src[i] == '<' && (src[i+1] == 'u' || src[i+1] == 'U') && src[i+2] == '>' {
			return i
		}
	}
	return -1
}

var (
	underlineOpen  = mustRe(`^<u>`, "i")
	underlineDelim = mustRe(r(`\\[\s\S]|¤+|<\/u>`), "gi")
	underlineCode  = mustRe(r(`^(¤+)([^¤]|[^¤][\s\S]*?[^¤])\1(?!¤)`), "")
)

func (lx *mdLexer) underlineExt(src string) *mdToken {
	if !underlineOpen.test(src) {
		return nil
	}
	at := 3
	for {
		c := underlineDelim.execAt(src, at)
		if c == nil {
			return nil
		}
		m := src[c[0]:c[1]]
		at = c[1]
		if strings.HasPrefix(m, "`") {
			if cs := underlineCode.exec(src[c[0]:]); cs != nil {
				at = c[0] + cs[1]
			}
		} else if !strings.HasPrefix(m, `\`) {
			text := src[3:c[0]]
			if text == "" {
				return nil
			}
			return &mdToken{Type: "underline", Raw: src[:at], Text: text, Tokens: lx.inlineTokens(text, nil)}
		}
	}
}

// ---------- Tables with pipes in code ----------

var tableSepRe = mustRe(`^[ \t|:]*-[ \t|:-]*$`, "")

func tableStart(src string) int {
	lines := strings.Split(src, "\n")
	if len(lines) < 2 {
		return -1
	}
	sep := lines[1]
	if !tableSepRe.test(sep) || !strings.Contains(sep, "|") {
		return -1
	}
	if strings.Contains(lines[0], "|") {
		return 0
	}
	return -1
}

func (lx *mdLexer) tableExt(src string) *mdToken {
	candidate := src
	if i := strings.Index(src, "\n\n"); i >= 0 {
		candidate = src[:i]
	}
	lines := strings.Split(candidate, "\n")
	if len(lines) < 2 {
		return nil
	}
	sep := lines[1]
	if !tableSepRe.test(sep) || !strings.Contains(sep, "|") {
		return nil
	}
	pre := preprocessTablePipes(candidate)
	if pre == candidate {
		return nil
	}
	top := lx.top
	block := lx.blockTokens(pre, nil, false)
	lx.top = top
	if len(block) == 0 || block[0].Type != "table" || block[0].Raw == "" {
		return nil
	}
	n := strings.Count(block[0].Raw, "\n") + 1
	all := strings.Split(src, "\n")
	if n > len(all) {
		n = len(all)
	}
	t := block[0].clone()
	t.Raw = strings.Join(all[:n], "\n")
	return t
}

func preprocessTablePipes(src string) string {
	lines := strings.Split(src, "\n")
	for i, l := range lines {
		if strings.Contains(l, "|") && strings.Contains(l, "`") {
			lines[i] = escapeTableCellPipes(l)
		}
	}
	return strings.Join(lines, "\n")
}

func escapeTableCellPipes(line string) string {
	var b strings.Builder
	i := 0
	for i < len(line) {
		if line[i] == '\\' && i+1 < len(line) {
			_, w := utf8.DecodeRuneInString(line[i+1:])
			b.WriteString(line[i : i+1+w])
			i += 1 + w
			continue
		}
		if line[i] != '`' {
			b.WriteByte(line[i])
			i++
			continue
		}
		run := 0
		for i+run < len(line) && line[i+run] == '`' {
			run++
		}
		j := i + run
		found := false
		for j < len(line) {
			if line[j] != '`' {
				j++
				continue
			}
			closeLen := 0
			for j+closeLen < len(line) && line[j+closeLen] == '`' {
				closeLen++
			}
			if closeLen == run {
				span := line[i+run : j]
				var sb strings.Builder
				for k := 0; k < len(span); k++ {
					if span[k] == '\\' && k+1 < len(span) && span[k+1] == '|' {
						sb.WriteString(`\|`)
						k++
					} else if span[k] == '|' {
						sb.WriteString(`\|`)
					} else {
						sb.WriteByte(span[k])
					}
				}
				b.WriteString(line[i : i+run])
				b.WriteString(sb.String())
				b.WriteString(line[j : j+run])
				i = j + run
				found = true
				break
			}
			j += closeLen
		}
		if !found {
			b.WriteString(line[i : i+run])
			i += run
		}
	}
	return b.String()
}

// ---------- Task lists ----------

var (
	taskStartRe = mustRe(`^\s*[-+*]\s+\[([ xX])\]\s+`, "")
	taskItemRe  = mustRe(`^(\s*)([-+*])\s+\[([ xX])\]\s+(.*)$`, "")
	leadingWSRe = mustRe(`^(\s*)`, "")
)

func taskListStart(src string) int {
	if taskStartRe.test(src) {
		return 0
	}
	return -1
}

func (lx *mdLexer) newTaskItem(m []string, nested []*mdToken, main string) *mdToken {
	return &mdToken{
		Type: "taskItem", MainContent: main, IndentLevel: utf16Len(m[1]),
		Checked: strings.ToLower(m[3]) == "x", Text: main,
		Tokens: lx.inlineTokens(main, nil), NestedTokens: nested,
	}
}

func (lx *mdLexer) taskListContent(content string) []*mdToken {
	res := lx.parseIndentedTasks(content)
	if res != nil {
		tl := &mdToken{Type: "taskList", Raw: res.raw, Items: res.items}
		remainder := content[min(len(res.raw), len(content)):]
		if jsTrim(remainder) != "" {
			return append([]*mdToken{tl}, lx.helperBlockTokens(remainder)...)
		}
		return []*mdToken{tl}
	}
	return lx.helperBlockTokens(content)
}

// helperBlockTokens is the tokenizer helper's blockTokens: it keeps the
// lexer's top-level state.
func (lx *mdLexer) helperBlockTokens(src string) []*mdToken {
	top := lx.top
	out := lx.blockTokens(src, nil, false)
	lx.top = top
	return out
}

func (lx *mdLexer) taskListExt(src string) *mdToken {
	res := lx.parseIndentedTasks(src)
	if res == nil {
		return nil
	}
	return &mdToken{Type: "taskList", Raw: res.raw, Items: res.items}
}

type indentedResult struct {
	items []*mdToken
	raw   string
}

func leadingSpaceCount(s string) int {
	m := leadingWSRe.match(s)
	if m == nil {
		return 0
	}
	return utf16Len(m[1])
}

func dedentLine(line string, indentSize int) string {
	i := 0
	cols := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		if line[i] == '\t' {
			cols += 4 - cols%4
		} else {
			cols++
		}
		i++
	}
	n := cols - indentSize
	if n < 0 {
		n = 0
	}
	return strings.Repeat(" ", n) + line[i:]
}

// parseIndentedTasks is parseIndentedBlocks with the task list's config.
func (lx *mdLexer) parseIndentedTasks(src string) *indentedResult {
	lines := strings.Split(src, "\n")
	var items []*mdToken
	totalRaw := ""
	i := 0
	const baseIndent = 2
	for i < len(lines) {
		cur := lines[i]
		m := taskItemRe.match(cur)
		if m == nil {
			if len(items) > 0 {
				break
			} else if jsTrim(cur) == "" {
				i++
				totalRaw += cur + "\n"
				continue
			}
			return nil
		}
		indentLevel := utf16Len(m[1])
		main := m[4]
		totalRaw += cur + "\n"
		content := []string{main}
		i++
		for i < len(lines) {
			next := lines[i]
			if jsTrim(next) == "" {
				k := -1
				for x := i + 1; x < len(lines); x++ {
					if jsTrim(lines[x]) != "" {
						k = x
						break
					}
				}
				if k < 0 {
					break
				}
				if leadingSpaceCount(lines[k]) > indentLevel {
					content = append(content, next)
					totalRaw += next + "\n"
					i++
					continue
				}
				break
			}
			if leadingSpaceCount(next) > indentLevel {
				content = append(content, next)
				totalRaw += next + "\n"
				i++
			} else {
				break
			}
		}
		var nested []*mdToken
		if len(content) > 1 {
			ded := make([]string, 0, len(content)-1)
			for _, l := range content[1:] {
				ded = append(ded, dedentLine(l, indentLevel+baseIndent))
			}
			mainC, nestedC := lx.parseContinuation(main, strings.Join(ded, "\n"))
			main = mainC
			if jsTrim(nestedC) != "" {
				nested = lx.taskListContent(nestedC)
			}
		}
		items = append(items, lx.newTaskItem(m, nested, main))
	}
	if len(items) == 0 {
		return nil
	}
	raw := totalRaw
	if len(raw) > len(src) {
		raw = raw[:len(src)]
	}
	return &indentedResult{items: items, raw: raw}
}

func (lx *mdLexer) parseContinuation(main, nested string) (string, string) {
	lines := strings.Split(nested, "\n")
	n := 0
	for _, l := range lines {
		if jsTrim(l) == "" || !lx.isParagraphContinuation(l) {
			break
		}
		n++
	}
	parts := []string{main}
	for _, l := range lines[:n] {
		parts = append(parts, jsTrimStart(l))
	}
	return strings.Join(parts, "\n"), strings.Join(lines[n:], "\n")
}

// isParagraphContinuation: whether a line would continue an open paragraph
// rather than start a block (MarkdownManager.createTokenizerHelpers).
func (lx *mdLexer) isParagraphContinuation(line string) bool {
	probe := newLexer()
	probe.noExtension = true
	source := "text\n" + line + "\n"
	toks := probe.blockTokens(source, nil, false)
	if len(toks) == 0 || toks[0].Type != "paragraph" || toks[0].Raw != source {
		return false
	}
	if taskListStart(line) >= 0 || tableStart(line) >= 0 {
		return false
	}
	ext := newLexer()
	ext.top = lx.top
	ext.links = lx.links
	return ext.blockExtension(line+"\n", nil) == nil
}

// ---------- Ordered lists (Tiptap's tokenizer) ----------

var (
	orderedItemRe = mustRe(`^(\s*)(\d+|[ivxlcdmIVXLCDM]+|[a-zA-Z]{1,2})([.)])\s+(.*)$`, "")
	allDigitsRe   = mustRe(`^\d+$`, "")
	romanRe       = mustRe(`^[ivxlcdmIVXLCDM]+$`, "")
	lowerAlphaRe  = mustRe(`^[a-z]{1,2}$`, "")
	upperAlphaRe  = mustRe(`^[A-Z]{1,2}$`, "")
	indentedRe    = mustRe(`^\s`, "")
	piHeading     = mustRe(`^#{1,6}(?:\s|$)`, "")
	piBullet      = mustRe(`^[-+*]\s+`, "")
	piFence       = mustRe(r(`^(?:¤¤¤|~~~)`), "")
	piMath        = mustRe(`^\$\$`, "")
	piBreak       = mustRe(`^(?:(?:-[ \t]*){3,}|(?:_[ \t]*){3,}|(?:\*[ \t]*){3,})$`, "")
	quoteStartRe  = mustRe(`^>\s?`, "")
)

var romanNumerals = []struct {
	v int
	s string
}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}}

func toRoman(n int) string {
	var b strings.Builder
	for _, rn := range romanNumerals {
		for n >= rn.v {
			b.WriteString(rn.s)
			n -= rn.v
		}
	}
	return b.String()
}

func fromRoman(s string) int {
	lower := strings.ToLower(s)
	i, res := 0, 0
	for i < len(lower) {
		matched := false
		for _, rn := range romanNumerals {
			if strings.HasPrefix(lower[i:], rn.s) {
				res += rn.v
				i += len(rn.s)
				matched = true
				break
			}
		}
		if !matched {
			return 0
		}
	}
	return res
}

func isValidRoman(m string) bool {
	if !romanRe.test(m) {
		return false
	}
	v := fromRoman(m)
	if v <= 0 {
		return false
	}
	exp := toRoman(v)
	if m != strings.ToLower(m) {
		exp = strings.ToUpper(exp)
	}
	return exp == m
}

func detectMarkerType(m string) string {
	if m == "" || allDigitsRe.test(m) {
		return ""
	}
	if isValidRoman(m) {
		if m == strings.ToLower(m) {
			return "i"
		}
		return "I"
	}
	if lowerAlphaRe.test(m) {
		return "a"
	}
	if upperAlphaRe.test(m) {
		return "A"
	}
	return ""
}

func fromAlpha(m string) int {
	l := strings.ToLower(m)
	if len(l) == 1 {
		return int(l[0]-'a') + 1
	}
	if len(l) == 2 {
		return (int(l[0]-'a')+1)*26 + int(l[1]-'a') + 1
	}
	return 0
}

func markerToStart(m string) int {
	if allDigitsRe.test(m) {
		n, _ := strconv.Atoi(m)
		return n
	}
	switch detectMarkerType(m) {
	case "i", "I":
		return fromRoman(m)
	case "a", "A":
		if s := fromAlpha(m); s > 0 {
			return s
		}
		return 1
	}
	return 1
}

func toRomanAlpha(n int) string {
	const alpha = "abcdefghijklmnopqrstuvwxyz"
	if n <= 26 {
		if n < 1 {
			return ""
		}
		return alpha[n-1 : n]
	}
	first := (n-1)/26 - 1
	second := (n - 1) % 26
	if first < 0 {
		return alpha[second : second+1]
	}
	if first >= 26 {
		return "undefined" + alpha[second:second+1]
	}
	return alpha[first:first+1] + alpha[second:second+1]
}

// listMarker is getListMarker: the marker of the item at index.
func listMarker(typ string, index int) string {
	pos := index + 1
	switch typ {
	case "a":
		return toRomanAlpha(pos) + ". "
	case "A":
		return strings.ToUpper(toRomanAlpha(pos)) + ". "
	case "i":
		return toRoman(pos) + ". "
	case "I":
		return strings.ToUpper(toRoman(pos)) + ". "
	}
	return strconv.Itoa(pos) + ". "
}

func matchOrderedLine(line string) []string {
	m := orderedItemRe.match(line)
	if m == nil {
		return nil
	}
	if allDigitsRe.test(m[2]) || detectMarkerType(m[2]) != "" {
		return m
	}
	return nil
}

type orderedItem struct {
	indent       int
	number       int
	typ          string
	contentLines []string
	raw          string
}

func isBlockContentLine(line string) bool {
	t := jsTrimStart(line)
	return piBullet.test(t) || matchOrderedLine(jsTrimStart(t)) != nil || piHeading.test(t) ||
		(piBreak.test(t) && !strings.HasPrefix(t, "-")) || quoteStartRe.test(t) || piFence.test(t) || piMath.test(t)
}

func interruptsLazy(line string) bool {
	return piHeading.test(line) || piBullet.test(line) || piFence.test(line) || piMath.test(line) || piBreak.test(line)
}

func splitItemContent(lines []string) (para, block []string) {
	reached := false
	for _, l := range lines {
		if reached {
			block = append(block, l)
			continue
		}
		if jsTrim(l) == "" {
			reached = true
			block = append(block, l)
			continue
		}
		if len(para) > 0 && isBlockContentLine(l) {
			reached = true
			block = append(block, l)
			continue
		}
		para = append(para, l)
	}
	return
}

func parseIntPrefix(s string) (int, bool) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 {
		return 0, false
	}
	n, err := strconv.Atoi(s[:i])
	return n, err == nil
}

func collectOrderedItems(lines []string) ([]orderedItem, int) {
	var items []orderedItem
	cur, consumed := 0, 0
	for cur < len(lines) {
		line := lines[cur]
		m := matchOrderedLine(line)
		if m == nil {
			break
		}
		indent := utf16Len(m[1])
		marker := m[2]
		number, isNum := parseIntPrefix(marker)
		typ := ""
		if !isNum {
			typ = detectMarkerType(marker)
			number = markerToStart(marker)
		}
		content := []string{m[4]}
		next := cur + 1
		itemLines := []string{line}
		sawBlank := false
		for next < len(lines) {
			nl := lines[next]
			if matchOrderedLine(nl) != nil {
				break
			}
			if jsTrim(nl) == "" {
				itemLines = append(itemLines, nl)
				content = append(content, "")
				sawBlank = true
				next++
			} else if indentedRe.test(nl) {
				lead := utf16Len(nl) - utf16Len(jsTrimStart(nl))
				contentIndent := indent + utf16Len(marker) + 1
				itemLines = append(itemLines, nl)
				content = append(content, sliceChars(nl, min(lead, contentIndent)))
				next++
			} else {
				if sawBlank || interruptsLazy(nl) {
					break
				}
				itemLines = append(itemLines, nl)
				content = append(content, nl)
				next++
			}
		}
		items = append(items, orderedItem{indent: indent, number: number, typ: typ, contentLines: content, raw: strings.Join(itemLines, "\n")})
		consumed = next
		cur = next
	}
	return items, consumed
}

func takeLines(src string, max int) []string {
	var lines []string
	start := 0
	for len(lines) < max {
		end := strings.IndexByte(src[start:], '\n')
		if end < 0 {
			return append(lines, src[start:])
		}
		lines = append(lines, src[start:start+end])
		start += end + 1
	}
	return lines
}

func (lx *mdLexer) orderedListExt(src string) *mdToken {
	if matchOrderedLine(firstLine(src)) == nil {
		return nil
	}
	window := 64
	lines := takeLines(src, window)
	items, consumed := collectOrderedItems(lines)
	for consumed == len(lines) && len(lines) == window {
		window *= 2
		lines = takeLines(src, window)
		items, consumed = collectOrderedItems(lines)
	}
	if len(items) == 0 {
		return nil
	}
	built := lx.buildNested(items, items[0].indent)
	if len(built) == 0 {
		return nil
	}
	start := items[0].number
	if start == 0 {
		start = 1
	}
	return &mdToken{Type: "list", Ordered: true, Start: start, TypeMarker: items[0].typ, Items: built, Raw: strings.Join(lines[:consumed], "\n")}
}

func (lx *mdLexer) buildNested(items []orderedItem, base int) []*mdToken {
	var out []*mdToken
	i := 0
	for i < len(items) {
		it := items[i]
		if it.indent != base {
			i++
			continue
		}
		para, block := splitItemContent(it.contentLines)
		mainText := jsTrim(strings.Join(para, "\n"))
		var toks []*mdToken
		if mainText != "" {
			toks = append(toks, &mdToken{Type: "paragraph", Raw: mainText, Tokens: lx.inlineTokens(mainText, nil)})
		}
		if add := jsTrim(strings.Join(block, "\n")); add != "" {
			toks = append(toks, lx.helperBlockTokens(add)...)
		}
		j := i + 1
		var nested []orderedItem
		for j < len(items) && items[j].indent > base {
			nested = append(nested, items[j])
			j++
		}
		if len(nested) > 0 {
			next := nested[0].indent
			for _, n := range nested {
				if n.indent < next {
					next = n.indent
				}
			}
			raws := make([]string, len(nested))
			for k, n := range nested {
				raws[k] = n.raw
			}
			start := nested[0].number
			toks = append(toks, &mdToken{Type: "list", Ordered: true, Start: start, TypeMarker: nested[0].typ, Items: lx.buildNested(nested, next), Raw: strings.Join(raws, "\n")})
		}
		out = append(out, &mdToken{Type: "list_item", Raw: it.raw, Tokens: toks})
		i = j
	}
	return out
}

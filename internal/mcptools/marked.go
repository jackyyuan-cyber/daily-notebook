package mcptools

// The Markdown lexer: marked 17 (rules.ts, Tokenizer.ts, Lexer.ts) as the
// editor's Markdown extension configures it (GFM, no breaks), ported with
// its patterns verbatim. Notes become Tiptap documents from these tokens
// (mdparse.go), so a note an agent writes is exactly what the app's own
// Markdown import makes of it.

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// mdToken is a marked token; fields are those its type uses.
type mdToken struct {
	Type   string
	Raw    string
	Text   string
	Tokens []*mdToken

	Depth          int    // heading
	Lang           string // code
	CodeBlockStyle string // code: "indented"

	Ordered    bool // list
	Start      int
	Loose      bool
	Items      []*mdToken
	TypeMarker string // ordered list (Tiptap's tokenizer): "a", "I"…

	Task    bool // list_item
	Checked bool // list_item, checkbox, taskItem

	Href     string // link, image
	Title    string
	HasTitle bool

	Block bool // html
	Pre   bool

	Header []*mdToken // table: cells (Type "cell")
	Align  []string
	Rows   [][]*mdToken
	IsHead bool // cell

	MainContent  string     // taskItem
	IndentLevel  int        // taskItem
	NestedTokens []*mdToken // taskItem
}

func (t *mdToken) clone() *mdToken { c := *t; return &c }

// r turns ¤ into a backtick: Go's raw strings cannot hold one.
func r(s string) string { return strings.ReplaceAll(s, "¤", "`") }

// ---------- rules.ts ----------

type editor struct {
	src   string
	flags string
}

var caretRe = mustRe(`(^|[^\[])\^`, "g")

func edit(src, flags string) *editor { return &editor{src: src, flags: flags} }

// replace substitutes the first occurrence of name (all, when all is set),
// stripping the anchors of the value as rules.ts's edit does.
func (e *editor) replace(name, val string, all bool) *editor {
	val = caretRe.replaceAll(val, "$1")
	if all {
		e.src = strings.ReplaceAll(e.src, name, val)
	} else {
		e.src = strings.Replace(e.src, name, val, 1)
	}
	return e
}

func (e *editor) re() *jsRegex { return mustRe(e.src, e.flags) }

type rulesT struct {
	// other
	codeRemoveIndent, outputLinkReplace, indentCodeCompensation, beginningSpace, endingHash,
	startingSpaceChar, endingSpaceChar, nonSpaceChar, blankLine, doubleBlankLine, blockquoteStart,
	blockquoteSetextReplace, blockquoteSetextReplace2, listIsTask, listReplaceTask, listTaskCheckbox,
	anyLine, hrefBrackets, tableDelimiter, tableAlignChars, tableRowBlankLine, tableAlignRight,
	tableAlignCenter, tableAlignLeft, startATag, endATag, startPreScriptTag, endPreScriptTag,
	unicodeAlphaNumeric, multipleSpaceGlobal *jsRegex

	// block
	newline, code, fences, hr, heading, blockquote, list, html, def, table, lheading, paragraph, text *jsRegex

	// inline
	escape, tag, link, reflink, nolink, reflinkSearch, emStrongLDelim, emStrongRDelimAst,
	emStrongRDelimUnd, delLDelim, delRDelim, codeSpan, br, del, autolink, url, backpedal,
	inlineText, punctuation, anyPunctuation, blockSkip *jsRegex
}

var rules = buildRules()

func buildRules() *rulesT {
	o := &rulesT{}
	o.codeRemoveIndent = mustRe(`^(?: {1,4}| {0,3}\t)`, "gm")
	o.outputLinkReplace = mustRe(`\\([\[\]])`, "g")
	o.indentCodeCompensation = mustRe(r(`^(\s+)(?:¤¤¤)`), "")
	o.beginningSpace = mustRe(`^\s+`, "")
	o.endingHash = mustRe(`#$`, "")
	o.startingSpaceChar = mustRe(`^ `, "")
	o.endingSpaceChar = mustRe(` $`, "")
	o.nonSpaceChar = mustRe(`[^ ]`, "")
	o.blankLine = mustRe(`^[ \t]*$`, "")
	o.doubleBlankLine = mustRe(`\n[ \t]*\n[ \t]*$`, "")
	o.blockquoteStart = mustRe(`^ {0,3}>`, "")
	o.blockquoteSetextReplace = mustRe(`\n {0,3}((?:=+|-+) *)(?=\n|$)`, "g")
	o.blockquoteSetextReplace2 = mustRe(`^ {0,3}>[ \t]?`, "gm")
	o.listIsTask = mustRe(`^\[[ xX]\] +\S`, "")
	o.listReplaceTask = mustRe(`^\[[ xX]\] +`, "")
	o.listTaskCheckbox = mustRe(`\[[ xX]\]`, "")
	o.anyLine = mustRe(`\n.*\n`, "")
	o.hrefBrackets = mustRe(`^<(.*)>$`, "")
	o.tableDelimiter = mustRe(`[:|]`, "")
	o.tableAlignChars = mustRe(`^\||\| *$`, "g")
	o.tableRowBlankLine = mustRe(`\n[ \t]*$`, "")
	o.tableAlignRight = mustRe(`^ *-+: *$`, "")
	o.tableAlignCenter = mustRe(`^ *:-+: *$`, "")
	o.tableAlignLeft = mustRe(`^ *:-+ *$`, "")
	o.startATag = mustRe(`^<a `, "i")
	o.endATag = mustRe(`^<\/a>`, "i")
	o.startPreScriptTag = mustRe(`^<(pre|code|kbd|script)(\s|>)`, "i")
	o.endPreScriptTag = mustRe(`^<\/(pre|code|kbd|script)(\s|>)`, "i")
	o.unicodeAlphaNumeric = mustRe(`[\p{L}\p{N}]`, "u")
	o.multipleSpaceGlobal = mustRe(`\s+`, "g")

	// Block grammar (GFM).
	o.newline = mustRe(`^(?:[ \t]*(?:\n|$))+`, "")
	o.code = mustRe(`^((?: {4}| {0,3}\t)[^\n]+(?:\n(?:[ \t]*(?:\n|$))*)?)+`, "")
	o.fences = mustRe(r(`^ {0,3}(¤{3,}(?=[^¤\n]*(?:\n|$))|~{3,})([^\n]*)(?:\n|$)(?:|([\s\S]*?)(?:\n|$))(?: {0,3}\1[~¤]* *(?=\n|$)|$)`), "")
	hr := `^ {0,3}((?:-[\t ]*){3,}|(?:_[ \t]*){3,}|(?:\*[ \t]*){3,})(?:\n+|$)`
	o.hr = mustRe(hr, "")
	o.heading = mustRe(`^ {0,3}(#{1,6})(?=\s|$)(.*)(?:\n+|$)`, "")
	bullet := ` {0,3}(?:[*+-]|\d{1,9}[.)])`
	lheadingCore := `^(?!bull |blockCode|fences|blockquote|heading|html|table)((?:.|\n(?!\s*?\n|bull |blockCode|fences|blockquote|heading|html|table))+?)\n {0,3}(=+|-+) *(?:\n+|$)`
	o.lheading = edit(lheadingCore, "").
		replace("bull", bullet, true).
		replace("blockCode", `(?: {4}| {0,3}\t)`, true).
		replace("fences", r(` {0,3}(?:¤{3,}|~{3,})`), true).
		replace("blockquote", ` {0,3}>`, true).
		replace("heading", ` {0,3}#{1,6}`, true).
		replace("html", ` {0,3}<[^\n>]+>\n`, true).
		replace("table", ` {0,3}\|?(?:[:\- ]*\|)+[\:\- ]*\n`, true).re()
	paragraphSrc := `^([^\n]+(?:\n(?!hr|heading|lheading|blockquote|fences|list|html|table| +\n)[^\n]+)*)`
	blockLabel := `(?!\s*\])(?:\\[\s\S]|[^\[\]\\])+`
	o.def = edit(`^ {0,3}\[(label)\]: *(?:\n[ \t]*)?([^<\s][^\s]*|<.*?>)(?:(?: +(?:\n[ \t]*)?| *\n[ \t]*)(title))? *(?:\n+|$)`, "").
		replace("label", blockLabel, false).
		replace("title", `(?:"(?:\\"?|[^"\\])*"|'[^'\n]*(?:\n[^'\n]+)*\n?'|\([^()]*\))`, false).re()
	o.list = edit(`^(bull)([ \t][^\n]+?)?(?:\n|$)`, "").replace("bull", bullet, true).re()
	tagNames := "address|article|aside|base|basefont|blockquote|body|caption" +
		"|center|col|colgroup|dd|details|dialog|dir|div|dl|dt|fieldset|figcaption" +
		"|figure|footer|form|frame|frameset|h[1-6]|head|header|hr|html|iframe" +
		"|legend|li|link|main|menu|menuitem|meta|nav|noframes|ol|optgroup|option" +
		"|p|param|search|section|summary|table|tbody|td|tfoot|th|thead|title" +
		"|tr|track|ul"
	comment := `<!--(?:-?>|[\s\S]*?(?:-->|$))`
	o.html = edit("^ {0,3}(?:"+
		`<(script|pre|style|textarea)[\s>][\s\S]*?(?:</\1>[^\n]*\n+|$)`+
		`|comment[^\n]*(\n+|$)`+
		`|<\?[\s\S]*?(?:\?>\n*|$)`+
		`|<![A-Z][\s\S]*?(?:>\n*|$)`+
		`|<!\[CDATA\[[\s\S]*?(?:\]\]>\n*|$)`+
		"|</?(tag)(?: +|\\n|/?>)[\\s\\S]*?(?:(?:\\n[ \t]*)+\\n|$)"+
		"|<(?!script|pre|style|textarea)([a-z][\\w-]*)(?:attribute)*? */?>(?=[ \\t]*(?:\\n|$))[\\s\\S]*?(?:(?:\\n[ \t]*)+\\n|$)"+
		"|</(?!script|pre|style|textarea)[a-z][\\w-]*\\s*>(?=[ \\t]*(?:\\n|$))[\\s\\S]*?(?:(?:\\n[ \t]*)+\\n|$)"+
		")", "i").
		replace("comment", comment, false).
		replace("tag", tagNames, false).
		replace("attribute", ` +[a-zA-Z:_][\w.:-]*(?: *= *"[^"\n]*"| *= *'[^'\n]*'| *= *[^\s"'=<>¤]+)?`, false).re()
	// The attribute value class holds a backtick.
	o.html = mustRe(r(o.html.src), "i")
	gfmTable := edit("^ *([^\\n ].*)\\n"+
		" {0,3}((?:\\| *)?:?-+:? *(?:\\| *:?-+:? *)*(?:\\| *)?)"+
		"(?:\\n((?:(?! *\\n|hr|heading|blockquote|code|fences|list|html).*(?:\\n|$))*)\\n*|$)", "").
		replace("hr", hr, false).
		replace("heading", ` {0,3}#{1,6}(?:\s|$)`, false).
		replace("blockquote", ` {0,3}>`, false).
		replace("code", "(?: {4}| {0,3}\t)[^\\n]", false).
		replace("fences", r(` {0,3}(?:¤{3,}(?=[^¤\n]*\n)|~{3,})[^\n]*\n`), false).
		replace("list", ` {0,3}(?:[*+-]|1[.)])[ \t]`, false).
		replace("html", `</?(?:tag)(?: +|\n|/?>)|<(?:script|pre|style|textarea|!--)`, false).
		replace("tag", tagNames, false)
	o.table = gfmTable.re()
	o.paragraph = edit(paragraphSrc, "").
		replace("hr", hr, false).
		replace("heading", ` {0,3}#{1,6}(?:\s|$)`, false).
		replace("|lheading", "", false).
		replace("table", gfmTable.src, false).
		replace("blockquote", ` {0,3}>`, false).
		replace("fences", r(` {0,3}(?:¤{3,}(?=[^¤\n]*\n)|~{3,})[^\n]*\n`), false).
		replace("list", ` {0,3}(?:[*+-]|1[.)])[ \t]`, false).
		replace("html", `</?(?:tag)(?: +|\n|/?>)|<(?:script|pre|style|textarea|!--)`, false).
		replace("tag", tagNames, false).re()
	// The blockquote rule embeds the CommonMark paragraph (no table).
	normalParagraph := edit(paragraphSrc, "").
		replace("hr", hr, false).
		replace("heading", ` {0,3}#{1,6}(?:\s|$)`, false).
		replace("|lheading", "", false).
		replace("|table", "", false).
		replace("blockquote", ` {0,3}>`, false).
		replace("fences", r(` {0,3}(?:¤{3,}(?=[^¤\n]*\n)|~{3,})[^\n]*\n`), false).
		replace("list", ` {0,3}(?:[*+-]|1[.)])[ \t]`, false).
		replace("html", `</?(?:tag)(?: +|\n|/?>)|<(?:script|pre|style|textarea|!--)`, false).
		replace("tag", tagNames, false)
	o.blockquote = edit(`^( {0,3}> ?(paragraph|[^\n]*)(?:\n|$))+`, "").replace("paragraph", r(normalParagraph.src), false).re()
	o.text = mustRe(`^[^\n]+`, "")

	// Inline grammar (GFM).
	o.escape = mustRe(r(`^\\([!"#$%&'()*+,\-./:;<=>?@\[\]\\^_¤{|}~])`), "")
	o.codeSpan = mustRe(r(`^(¤+)([^¤]|[^¤][\s\S]*?[^¤])\1(?!¤)`), "")
	o.br = mustRe(`^( {2,}|\\)\n(?!\s*$)`, "")
	punctuation := `[\p{P}\p{S}]`
	punctuationOrSpace := `[\s\p{P}\p{S}]`
	notPunctuationOrSpace := `[^\s\p{P}\p{S}]`
	o.punctuation = edit(`^((?![*_])punctSpace)`, "u").replace("punctSpace", punctuationOrSpace, true).re()
	punctGfm := `(?!~)[\p{P}\p{S}]`
	punctOrSpaceGfm := `(?!~)[\s\p{P}\p{S}]`
	notPunctOrSpaceGfm := `(?:[^\s\p{P}\p{S}]|~)`
	o.blockSkip = edit(`link|precode-code|html`, "g").
		replace("link", r(`\[(?:[^\[\]¤]|(?<a>¤+)[^¤]+\k<a>(?!¤))*?\]\((?:\\[\s\S]|[^\\\(\)]|\((?:\\[\s\S]|[^\\\(\)])*\))*\)`), false).
		replace("precode-", "(?<!`)()", false).
		replace("code", r(`(?<b>¤+)[^¤]+\k<b>(?!¤)`), false).
		replace("html", `<(?! )[^<>]*?>`, false).re()
	emL := `^(?:\*+(?:((?!\*)punct)|([^\s*]))?)|^_+(?:((?!_)punct)|([^\s_]))?`
	o.emStrongLDelim = edit(emL, "u").replace("punct", punctGfm, true).re()
	emRAst := `^[^_*]*?__[^_*]*?\*[^_*]*?(?=__)` +
		`|[^*]+(?=[^*])` +
		`|(?!\*)punct(\*+)(?=[\s]|$)` +
		`|notPunctSpace(\*+)(?!\*)(?=punctSpace|$)` +
		`|(?!\*)punctSpace(\*+)(?=notPunctSpace)` +
		`|[\s](\*+)(?!\*)(?=punct)` +
		`|(?!\*)punct(\*+)(?!\*)(?=punct)` +
		`|notPunctSpace(\*+)(?=notPunctSpace)`
	o.emStrongRDelimAst = edit(emRAst, "gu").
		replace("notPunctSpace", notPunctOrSpaceGfm, true).
		replace("punctSpace", punctOrSpaceGfm, true).
		replace("punct", punctGfm, true).re()
	o.emStrongRDelimUnd = edit(`^[^_*]*?\*\*[^_*]*?_[^_*]*?(?=\*\*)`+
		`|[^_]+(?=[^_])`+
		`|(?!_)punct(_+)(?=[\s]|$)`+
		`|notPunctSpace(_+)(?!_)(?=punctSpace|$)`+
		`|(?!_)punctSpace(_+)(?=notPunctSpace)`+
		`|[\s](_+)(?!_)(?=punct)`+
		`|(?!_)punct(_+)(?!_)(?=punct)`, "gu").
		replace("notPunctSpace", notPunctuationOrSpace, true).
		replace("punctSpace", punctuationOrSpace, true).
		replace("punct", punctuation, true).re()
	o.delLDelim = edit(`^~~?(?:((?!~)punct)|[^\s~])`, "u").replace("punct", punctuation, true).re()
	o.delRDelim = edit(`^[^~]+(?=[^~])`+
		`|(?!~)punct(~~?)(?=[\s]|$)`+
		`|notPunctSpace(~~?)(?!~)(?=punctSpace|$)`+
		`|(?!~)punctSpace(~~?)(?=notPunctSpace)`+
		`|[\s](~~?)(?!~)(?=punct)`+
		`|(?!~)punct(~~?)(?!~)(?=punct)`+
		`|notPunctSpace(~~?)(?=notPunctSpace)`, "gu").
		replace("notPunctSpace", notPunctuationOrSpace, true).
		replace("punctSpace", punctuationOrSpace, true).
		replace("punct", punctuation, true).re()
	o.anyPunctuation = edit(`\\(punct)`, "gu").replace("punct", punctuation, true).re()
	o.autolink = edit(`^<(scheme:[^\s\x00-\x1f<>]*|email)>`, "").
		replace("scheme", `[a-zA-Z][a-zA-Z0-9+.-]{1,31}`, false).
		replace("email", r(`[a-zA-Z0-9.!#$%&'*+/=?^_¤{|}~-]+(@)[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+(?![-_])`), false).re()
	inlineComment := strings.Replace(comment, `(?:-->|$)`, `-->`, 1)
	o.tag = edit(`^comment`+
		`|^</[a-zA-Z][\w:-]*\s*>`+
		`|^<[a-zA-Z][\w-]*(?:attribute)*?\s*/?>`+
		`|^<\?[\s\S]*?\?>`+
		`|^<![a-zA-Z]+\s[\s\S]*?>`+
		`|^<!\[CDATA\[[\s\S]*?\]\]>`, "").
		replace("comment", inlineComment, false).
		replace("attribute", r(`\s+[a-zA-Z:_][\w.:-]*(?:\s*=\s*"[^"]*"|\s*=\s*'[^']*'|\s*=\s*[^\s"'=<>¤]+)?`), false).re()
	inlineLabel := r(`(?:\[(?:\\[\s\S]|[^\[\]\\])*\]|\\[\s\S]|¤+(?!¤)[^¤]*?¤+(?!¤)|¤¤+(?=\])|[^\[\]\\¤])*?`)
	o.link = edit(`^!?\[(label)\]\(\s*(href)(?:(?:[ \t]+(?:\n[ \t]*)?|\n[ \t]*)(title))?\s*\)`, "").
		replace("label", inlineLabel, false).
		replace("href", `<(?:\\.|[^\n<>\\])+>|[^ \t\n\x00-\x1f]*`, false).
		replace("title", `"(?:\\"?|[^"\\])*"|'(?:\\'?|[^'\\])*'|\((?:\\\)?|[^)\\])*\)`, false).re()
	o.reflink = edit(`^!?\[(label)\]\[(ref)\]`, "").replace("label", inlineLabel, false).replace("ref", blockLabel, false).re()
	o.nolink = edit(`^!?\[(ref)\](?:\[\])?`, "").replace("ref", blockLabel, false).re()
	o.reflinkSearch = edit(`reflink|nolink(?!\()`, "g").replace("reflink", o.reflink.src, false).replace("nolink", o.nolink.src, false).re()
	protocol := `[hH][tT][tT][pP][sS]?|[fF][tT][pP]`
	o.url = edit(`^((?:protocol):\/\/|www\.)(?:[a-zA-Z0-9\-]+\.?)+[^\s<]*|^email`, "").
		replace("protocol", protocol, false).
		replace("email", `[A-Za-z0-9._+-]+(@)[a-zA-Z0-9-_]+(?:\.[a-zA-Z0-9-_]*[a-zA-Z0-9])+(?![-_])`, false).re()
	o.backpedal = mustRe(`(?:[^?!.,:;*_'"~()&]+|\([^)]*\)|&(?![a-zA-Z0-9]+;$)|[?!.,:;*_'"~)]+(?!$))+`, "")
	o.del = mustRe(`^(~~?)(?=[^\s~])((?:\\[\s\S]|[^\\])*?(?:\\[\s\S]|[^\s~\\]))\1(?=[^~]|$)`, "")
	o.inlineText = edit(r(`^([¤~]+|[^¤~])(?:(?= {2,}\n)|(?=[a-zA-Z0-9.!#$%&'*+\/=?_¤{\|}~-]+@)|[\s\S]*?(?:(?=[\\<!\[¤*~_]|\b_|protocol:\/\/|www\.|$)|[^ ](?= {2,}\n)|[^a-zA-Z0-9.!#$%&'*+\/=?_¤{\|}~-](?=[a-zA-Z0-9.!#$%&'*+\/=?_¤{\|}~-]+@)))`), "").
		replace("protocol", protocol, false).re()
	return o
}

// ---------- helpers.ts ----------

// rtrim removes trailing c's (invert: the trailing run of non-c's).
func rtrim(s string, c byte, invert bool) string {
	n := len(s)
	for n > 0 {
		ch := s[n-1]
		if (ch == c) != invert {
			n--
		} else {
			break
		}
	}
	return s[:n]
}

func splitCells(row string, count int) []string {
	var b strings.Builder
	for i := 0; i < len(row); i++ {
		if row[i] == '|' {
			escaped := false
			for j := i - 1; j >= 0 && row[j] == '\\'; j-- {
				escaped = !escaped
			}
			if escaped {
				b.WriteByte('|')
			} else {
				b.WriteString(" |")
			}
			continue
		}
		b.WriteByte(row[i])
	}
	cells := strings.Split(b.String(), " |")
	if len(cells) > 0 && jsTrim(cells[0]) == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && jsTrim(cells[len(cells)-1]) == "" {
		cells = cells[:len(cells)-1]
	}
	if count > 0 {
		if len(cells) > count {
			cells = cells[:count]
		} else {
			for len(cells) < count {
				cells = append(cells, "")
			}
		}
	}
	for i := range cells {
		cells[i] = strings.ReplaceAll(jsTrim(cells[i]), `\|`, "|")
	}
	return cells
}

func findClosingBracket(s string, open, close byte) int {
	if strings.IndexByte(s, close) < 0 {
		return -1
	}
	level := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case open:
			level++
		case close:
			level--
			if level < 0 {
				return i
			}
		}
	}
	if level > 0 {
		return -2
	}
	return -1
}

func expandTabs(line string, indent int) string {
	col := indent
	var b strings.Builder
	for _, ch := range line {
		if ch == '\t' {
			added := 4 - col%4
			b.WriteString(strings.Repeat(" ", added))
			col += added
		} else {
			b.WriteRune(ch)
			col++
		}
	}
	return b.String()
}

// jsTrim is String.prototype.trim (JavaScript's white space and line terminators).
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

func jsTrimStart(s string) string { return strings.TrimLeftFunc(s, isJSSpace) }

func jsTrimEnd(s string) string { return strings.TrimRightFunc(s, isJSSpace) }

// firstLine is s.split('\n', 1)[0].
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// ---------- The lexer ----------

type inlineJob struct {
	src string
	tok *mdToken // receives the tokens
}

type mdLexer struct {
	links       map[string]mdLinkDef
	queue       []*inlineJob
	inLink      bool
	inRawBlock  bool
	top         bool
	noExtension bool // the probe lexer of isParagraphContinuation
}

type mdLinkDef struct {
	href, title string
	hasTitle    bool
}

func newLexer() *mdLexer { return &mdLexer{links: map[string]mdLinkDef{}, top: true} }

// lex is marked.lexer: block tokens, then their inline tokens.
func (lx *mdLexer) lex(src string) []*mdToken {
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	tokens := lx.blockTokens(src, nil, false)
	for i := 0; i < len(lx.queue); i++ {
		j := lx.queue[i]
		j.tok.Tokens = lx.inlineTokens(j.src, j.tok.Tokens)
	}
	lx.queue = nil
	return tokens
}

// inline queues a token's text for inline lexing.
func (lx *mdLexer) inline(src string, tok *mdToken) {
	lx.queue = append(lx.queue, &inlineJob{src: src, tok: tok})
}

func last(tokens []*mdToken) *mdToken {
	if len(tokens) == 0 {
		return nil
	}
	return tokens[len(tokens)-1]
}

func (lx *mdLexer) blockTokens(src string, tokens []*mdToken, lastParagraphClipped bool) []*mdToken {
	if tokens == nil {
		tokens = []*mdToken{}
	}
	for src != "" {
		if !lx.noExtension {
			if tok := lx.blockExtension(src, tokens); tok != nil {
				src = src[len(tok.Raw):]
				tokens = append(tokens, tok)
				continue
			}
		}
		if tok := lx.space(src); tok != nil {
			src = src[len(tok.Raw):]
			if lt := last(tokens); len(tok.Raw) == 1 && lt != nil {
				lt.Raw += "\n"
			} else {
				tokens = append(tokens, tok)
			}
			continue
		}
		if tok := lx.code(src); tok != nil {
			src = src[len(tok.Raw):]
			if lt := last(tokens); lt != nil && (lt.Type == "paragraph" || lt.Type == "text") {
				if !strings.HasSuffix(lt.Raw, "\n") {
					lt.Raw += "\n"
				}
				lt.Raw += tok.Raw
				lt.Text += "\n" + tok.Text
				lx.queue[len(lx.queue)-1].src = lt.Text
			} else {
				tokens = append(tokens, tok)
			}
			continue
		}
		if tok := lx.fences(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.heading(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.hr(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.blockquote(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.list(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.html(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok, tag := lx.def(src); tok != nil {
			src = src[len(tok.Raw):]
			if lt := last(tokens); lt != nil && (lt.Type == "paragraph" || lt.Type == "text") {
				if !strings.HasSuffix(lt.Raw, "\n") {
					lt.Raw += "\n"
				}
				lt.Raw += tok.Raw
				lt.Text += "\n" + tok.Raw
				lx.queue[len(lx.queue)-1].src = lt.Text
			} else if _, ok := lx.links[tag]; !ok {
				lx.links[tag] = mdLinkDef{href: tok.Href, title: tok.Title, hasTitle: tok.HasTitle}
				tokens = append(tokens, tok)
			}
			continue
		}
		if tok := lx.table(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok := lx.lheading(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		cutSrc := src
		if !lx.noExtension {
			_, w := utf8.DecodeRuneInString(src)
			if idx := blockStartIndex(src[w:]); idx >= 0 {
				cutSrc = src[:idx+w]
			}
		}
		if lx.top {
			if tok := lx.paragraph(cutSrc); tok != nil {
				lt := last(tokens)
				if lastParagraphClipped && lt != nil && lt.Type == "paragraph" {
					if !strings.HasSuffix(lt.Raw, "\n") {
						lt.Raw += "\n"
					}
					lt.Raw += tok.Raw
					lt.Text += "\n" + tok.Text
					lx.queue = lx.queue[:len(lx.queue)-1]
					lx.queue[len(lx.queue)-1].src = lt.Text
				} else {
					tokens = append(tokens, tok)
				}
				lastParagraphClipped = len(cutSrc) != len(src)
				src = src[len(tok.Raw):]
				continue
			}
		}
		if tok := lx.textBlock(src); tok != nil {
			src = src[len(tok.Raw):]
			if lt := last(tokens); lt != nil && lt.Type == "text" {
				if !strings.HasSuffix(lt.Raw, "\n") {
					lt.Raw += "\n"
				}
				lt.Raw += tok.Raw
				lt.Text += "\n" + tok.Text
				lx.queue = lx.queue[:len(lx.queue)-1]
				lx.queue[len(lx.queue)-1].src = lt.Text
			} else {
				tokens = append(tokens, tok)
			}
			continue
		}
		break // unreachable: the text rule takes any line
	}
	lx.top = true
	return tokens
}

// ---------- Block tokenizers ----------

func (lx *mdLexer) space(src string) *mdToken {
	if c := rules.newline.exec(src); c != nil && c[1] > 0 {
		return &mdToken{Type: "space", Raw: src[:c[1]]}
	}
	return nil
}

func (lx *mdLexer) code(src string) *mdToken {
	c := rules.code.exec(src)
	if c == nil {
		return nil
	}
	raw := src[:c[1]]
	text := rules.codeRemoveIndent.replaceAll(raw, "")
	return &mdToken{Type: "code", Raw: raw, CodeBlockStyle: "indented", Text: rtrim(text, '\n', false)}
}

func indentCodeCompensation(raw, text string) string {
	m := rules.indentCodeCompensation.match(raw)
	if m == nil {
		return text
	}
	indentToCode := m[1]
	lines := strings.Split(text, "\n")
	for i, node := range lines {
		mm := rules.beginningSpace.match(node)
		if mm == nil {
			continue
		}
		if utf16Len(mm[0]) >= utf16Len(indentToCode) {
			lines[i] = sliceChars(node, utf16Len(indentToCode))
		}
	}
	return strings.Join(lines, "\n")
}

func (lx *mdLexer) fences(src string) *mdToken {
	c := rules.fences.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	raw := m[0]
	text := indentCodeCompensation(raw, m[3])
	lang := m[2]
	if lang != "" {
		lang = rules.anyPunctuation.replaceAll(jsTrim(lang), "$1")
	}
	return &mdToken{Type: "code", Raw: raw, Lang: lang, Text: text}
}

func (lx *mdLexer) heading(src string) *mdToken {
	c := rules.heading.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	text := jsTrim(m[2])
	if rules.endingHash.test(text) {
		trimmed := rtrim(text, '#', false)
		if trimmed == "" || rules.endingSpaceChar.test(trimmed) {
			text = jsTrim(trimmed)
		}
	}
	tok := &mdToken{Type: "heading", Raw: m[0], Depth: len(m[1]), Text: text}
	lx.inline(text, tok)
	return tok
}

func (lx *mdLexer) hr(src string) *mdToken {
	c := rules.hr.exec(src)
	if c == nil {
		return nil
	}
	return &mdToken{Type: "hr", Raw: rtrim(src[:c[1]], '\n', false)}
}

func (lx *mdLexer) blockquote(src string) *mdToken {
	c := rules.blockquote.exec(src)
	if c == nil {
		return nil
	}
	lines := strings.Split(rtrim(src[:c[1]], '\n', false), "\n")
	raw, text := "", ""
	var tokens []*mdToken
	for len(lines) > 0 {
		inBlockquote := false
		var current []string
		i := 0
		for i = 0; i < len(lines); i++ {
			if rules.blockquoteStart.test(lines[i]) {
				current = append(current, lines[i])
				inBlockquote = true
			} else if !inBlockquote {
				current = append(current, lines[i])
			} else {
				break
			}
		}
		lines = lines[i:]
		currentRaw := strings.Join(current, "\n")
		currentText := rules.blockquoteSetextReplace.replaceAll(currentRaw, "\n    $1")
		currentText = rules.blockquoteSetextReplace2.replaceAll(currentText, "")
		if raw != "" {
			raw = raw + "\n" + currentRaw
		} else {
			raw = currentRaw
		}
		if text != "" {
			text = text + "\n" + currentText
		} else {
			text = currentText
		}
		top := lx.top
		lx.top = true
		tokens = lx.blockTokens(currentText, tokens, true)
		lx.top = top
		if len(lines) == 0 {
			break
		}
		lt := last(tokens)
		if lt != nil && lt.Type == "code" {
			break
		} else if lt != nil && lt.Type == "blockquote" {
			newText := lt.Raw + "\n" + strings.Join(lines, "\n")
			nt := lx.blockquote(newText)
			tokens[len(tokens)-1] = nt
			raw = raw[:len(raw)-len(lt.Raw)] + nt.Raw
			text = text[:len(text)-len(lt.Text)] + nt.Text
			break
		} else if lt != nil && lt.Type == "list" {
			newText := lt.Raw + "\n" + strings.Join(lines, "\n")
			nt := lx.list(newText)
			tokens[len(tokens)-1] = nt
			raw = raw[:len(raw)-len(lt.Raw)] + nt.Raw
			text = text[:len(text)-len(lt.Raw)] + nt.Raw
			lines = strings.Split(newText[len(nt.Raw):], "\n")
			continue
		}
	}
	if tokens == nil {
		tokens = []*mdToken{}
	}
	return &mdToken{Type: "blockquote", Raw: raw, Tokens: tokens, Text: text}
}

func indentRe(kind string, indent int) *jsRegex {
	n := indent - 1
	if n > 3 {
		n = 3
	}
	if n < 0 {
		// {0,-1} is not a quantifier in JavaScript: the braces are literal.
		return listBeginRegex(kind, "{0,"+strconv.Itoa(n)+"}")
	}
	return listBeginRegex(kind, "{0,"+strconv.Itoa(n)+"}")
}

var listBeginCache = map[string]*jsRegex{}

func listBeginRegex(kind, q string) *jsRegex {
	key := kind + q
	if re, ok := listBeginCache[key]; ok {
		return re
	}
	var src, flags string
	switch kind {
	case "bullet":
		src = "^ " + q + `(?:[*+-]|\d{1,9}[.)])((?:[ \t][^\n]*)?(?:\n|$))`
	case "hr":
		src = "^ " + q + `((?:- *){3,}|(?:_ *){3,}|(?:\* *){3,})(?:\n+|$)`
	case "fences":
		src = "^ " + q + r(`(?:¤¤¤|~~~)`)
	case "heading":
		src = "^ " + q + "#"
	case "html":
		src = "^ " + q + `<(?:[a-z].*>|!--)`
		flags = "i"
	case "blockquote":
		src = "^ " + q + ">"
	}
	re := mustRe(src, flags)
	listBeginCache[key] = re
	return re
}

var listItemCache = map[string]*jsRegex{}

func (lx *mdLexer) list(src string) *mdToken {
	c := rules.list.exec(src)
	if c == nil {
		return nil
	}
	bull := jsTrim(src[c[2]:c[3]])
	isOrdered := len(bull) > 1
	list := &mdToken{Type: "list", Ordered: isOrdered, Items: []*mdToken{}}
	if isOrdered {
		list.Start, _ = strconv.Atoi(bull[:len(bull)-1])
	}
	if isOrdered {
		bull = `\d{1,9}\` + bull[len(bull)-1:]
	} else {
		bull = `\` + bull
	}
	itemRegex, ok := listItemCache[bull]
	if !ok {
		itemRegex = mustRe("^( {0,3}"+bull+")((?:[\t ][^\\n]*)?(?:\\n|$))", "")
		listItemCache[bull] = itemRegex
	}
	endsWithBlankLine := false
	for src != "" {
		endEarly := false
		cap := itemRegex.exec(src)
		if cap == nil {
			break
		}
		if rules.hr.test(src) {
			break
		}
		m := capStrings(src, cap)
		raw := m[0]
		src = src[len(raw):]
		line := expandTabs(firstLine(m[2]), len(m[1]))
		nextLine := firstLine(src)
		blankLine := jsTrim(line) == ""
		indent := 0
		itemContents := ""
		if blankLine {
			indent = len(m[1]) + 1
		} else {
			indent = rules.nonSpaceChar.search(line)
			if indent > 4 {
				indent = 1
			}
			itemContents = line[indent:]
			indent += len(m[1])
		}
		if blankLine && rules.blankLine.test(nextLine) {
			raw += nextLine + "\n"
			src = cut(src, len(nextLine)+1)
			endEarly = true
		}
		if !endEarly {
			nextBullet := indentRe("bullet", indent)
			hrRe := indentRe("hr", indent)
			fencesBegin := indentRe("fences", indent)
			headingBegin := indentRe("heading", indent)
			htmlBegin := indentRe("html", indent)
			blockquoteBegin := indentRe("blockquote", indent)
			for src != "" {
				rawLine := firstLine(src)
				nextLine = rawLine
				nextLineWithoutTabs := strings.ReplaceAll(nextLine, "\t", "    ")
				if fencesBegin.test(nextLine) || headingBegin.test(nextLine) || htmlBegin.test(nextLine) ||
					blockquoteBegin.test(nextLine) || nextBullet.test(nextLine) || hrRe.test(nextLine) {
					break
				}
				if ns := rules.nonSpaceChar.search(nextLineWithoutTabs); ns >= indent || jsTrim(nextLine) == "" {
					itemContents += "\n" + sliceBytesSafe(nextLineWithoutTabs, indent)
				} else {
					if blankLine {
						break
					}
					if rules.nonSpaceChar.search(strings.ReplaceAll(line, "\t", "    ")) >= 4 {
						break
					}
					if fencesBegin.test(line) || headingBegin.test(line) || hrRe.test(line) {
						break
					}
					itemContents += "\n" + nextLine
				}
				blankLine = jsTrim(nextLine) == ""
				raw += rawLine + "\n"
				src = cut(src, len(rawLine)+1)
				line = sliceBytesSafe(nextLineWithoutTabs, indent)
			}
		}
		if !list.Loose {
			if endsWithBlankLine {
				list.Loose = true
			} else if rules.doubleBlankLine.test(raw) {
				endsWithBlankLine = true
			}
		}
		list.Items = append(list.Items, &mdToken{
			Type: "list_item", Raw: raw, Task: rules.listIsTask.test(itemContents), Text: itemContents, Tokens: []*mdToken{},
		})
		list.Raw += raw
	}
	if len(list.Items) == 0 {
		return nil
	}
	li := list.Items[len(list.Items)-1]
	li.Raw = jsTrimEnd(li.Raw)
	li.Text = jsTrimEnd(li.Text)
	list.Raw = jsTrimEnd(list.Raw)
	for _, item := range list.Items {
		lx.top = false
		item.Tokens = lx.blockTokens(item.Text, nil, false)
		if item.Task {
			item.Text = rules.listReplaceTask.replaceFirst(item.Text, "")
			if len(item.Tokens) > 0 && (item.Tokens[0].Type == "text" || item.Tokens[0].Type == "paragraph") {
				item.Tokens[0].Raw = rules.listReplaceTask.replaceFirst(item.Tokens[0].Raw, "")
				item.Tokens[0].Text = rules.listReplaceTask.replaceFirst(item.Tokens[0].Text, "")
				for i := len(lx.queue) - 1; i >= 0; i-- {
					if rules.listIsTask.test(lx.queue[i].src) {
						lx.queue[i].src = rules.listReplaceTask.replaceFirst(lx.queue[i].src, "")
						break
					}
				}
			}
			if tr := rules.listTaskCheckbox.match(item.Raw); tr != nil {
				cb := &mdToken{Type: "checkbox", Raw: tr[0] + " ", Checked: tr[0] != "[ ]"}
				item.Checked = cb.Checked
				if list.Loose {
					if len(item.Tokens) > 0 && (item.Tokens[0].Type == "paragraph" || item.Tokens[0].Type == "text") && item.Tokens[0].Tokens != nil {
						item.Tokens[0].Raw = cb.Raw + item.Tokens[0].Raw
						item.Tokens[0].Text = cb.Raw + item.Tokens[0].Text
						item.Tokens[0].Tokens = append([]*mdToken{cb}, item.Tokens[0].Tokens...)
					} else {
						item.Tokens = append([]*mdToken{{Type: "paragraph", Raw: cb.Raw, Text: cb.Raw, Tokens: []*mdToken{cb}}}, item.Tokens...)
					}
				} else {
					item.Tokens = append([]*mdToken{cb}, item.Tokens...)
				}
			}
		}
		if !list.Loose {
			multiple := false
			for _, t := range item.Tokens {
				if t.Type == "space" && rules.anyLine.test(t.Raw) {
					multiple = true
				}
			}
			list.Loose = multiple
		}
	}
	if list.Loose {
		for _, item := range list.Items {
			item.Loose = true
			for _, t := range item.Tokens {
				if t.Type == "text" {
					t.Type = "paragraph"
				}
			}
		}
	}
	return list
}

// cut is src.substring(n): past the end gives "".
func cut(s string, n int) string {
	if n >= len(s) {
		return ""
	}
	return s[n:]
}

// sliceBytesSafe is s.slice(n) for an n counted in leading ASCII columns;
// it never splits a character.
func sliceBytesSafe(s string, n int) string {
	if n >= len(s) {
		return ""
	}
	for n > 0 && n < len(s) && !utf8.RuneStart(s[n]) {
		n++
	}
	return s[n:]
}

func (lx *mdLexer) html(src string) *mdToken {
	c := rules.html.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	return &mdToken{Type: "html", Block: true, Raw: m[0], Pre: m[1] == "pre" || m[1] == "script" || m[1] == "style", Text: m[0]}
}

func (lx *mdLexer) def(src string) (*mdToken, string) {
	c := rules.def.exec(src)
	if c == nil {
		return nil, ""
	}
	m := capStrings(src, c)
	tag := rules.multipleSpaceGlobal.replaceAll(strings.ToLower(m[1]), " ")
	href := ""
	if m[2] != "" {
		href = rules.anyPunctuation.replaceAll(rules.hrefBrackets.replaceFirst(m[2], "$1"), "$1")
	}
	tok := &mdToken{Type: "def", Raw: m[0], Href: href}
	if capHas(c, 3) {
		tok.HasTitle = true
		tok.Title = rules.anyPunctuation.replaceAll(m[3][1:len(m[3])-1], "$1")
	}
	return tok, tag
}

func (lx *mdLexer) table(src string) *mdToken {
	c := rules.table.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	if !rules.tableDelimiter.test(m[2]) {
		return nil
	}
	headers := splitCells(m[1], 0)
	aligns := strings.Split(rules.tableAlignChars.replaceAll(m[2], ""), "|")
	var rows []string
	if jsTrim(m[3]) != "" {
		rows = strings.Split(rules.tableRowBlankLine.replaceFirst(m[3], ""), "\n")
	}
	item := &mdToken{Type: "table", Raw: m[0]}
	if len(headers) != len(aligns) {
		return nil
	}
	for _, a := range aligns {
		switch {
		case rules.tableAlignRight.test(a):
			item.Align = append(item.Align, "right")
		case rules.tableAlignCenter.test(a):
			item.Align = append(item.Align, "center")
		case rules.tableAlignLeft.test(a):
			item.Align = append(item.Align, "left")
		default:
			item.Align = append(item.Align, "")
		}
	}
	for i, h := range headers {
		cell := &mdToken{Type: "cell", Text: h, IsHead: true, Tokens: []*mdToken{}}
		lx.inline(h, cell)
		item.Header = append(item.Header, cell)
		_ = i
	}
	for _, row := range rows {
		var cells []*mdToken
		for _, txt := range splitCells(row, len(item.Header)) {
			cell := &mdToken{Type: "cell", Text: txt, Tokens: []*mdToken{}}
			lx.inline(txt, cell)
			cells = append(cells, cell)
		}
		item.Rows = append(item.Rows, cells)
	}
	return item
}

func (lx *mdLexer) lheading(src string) *mdToken {
	c := rules.lheading.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	text := jsTrim(m[1])
	depth := 2
	if m[2][0] == '=' {
		depth = 1
	}
	tok := &mdToken{Type: "heading", Raw: m[0], Depth: depth, Text: text}
	lx.inline(text, tok)
	return tok
}

func (lx *mdLexer) paragraph(src string) *mdToken {
	c := rules.paragraph.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	text := m[1]
	if strings.HasSuffix(text, "\n") {
		text = text[:len(text)-1]
	}
	tok := &mdToken{Type: "paragraph", Raw: m[0], Text: text, Tokens: []*mdToken{}}
	lx.inline(text, tok)
	return tok
}

func (lx *mdLexer) textBlock(src string) *mdToken {
	c := rules.text.exec(src)
	if c == nil {
		return nil
	}
	tok := &mdToken{Type: "text", Raw: src[:c[1]], Text: src[:c[1]], Tokens: []*mdToken{}}
	lx.inline(tok.Text, tok)
	return tok
}

// ---------- Inline ----------

func (lx *mdLexer) inlineTokens(src string, tokens []*mdToken) []*mdToken {
	if tokens == nil {
		tokens = []*mdToken{}
	}
	masked := src
	if len(lx.links) > 0 {
		for i := 0; ; {
			c := rules.reflinkSearch.execAt(masked, i)
			if c == nil {
				break
			}
			m := masked[c[0]:c[1]]
			label := m[strings.LastIndexByte(m, '[')+1 : len(m)-1]
			if _, ok := lx.links[label]; ok {
				masked = masked[:c[0]] + "[" + strings.Repeat("a", len(m)-2) + "]" + masked[c[1]:]
			}
			i = c[1]
			if c[1] == c[0] {
				i++
			}
		}
	}
	for i := 0; ; {
		c := rules.anyPunctuation.execAt(masked, i)
		if c == nil {
			break
		}
		masked = masked[:c[0]] + strings.Repeat("+", c[1]-c[0]) + masked[c[1]:]
		i = c[1]
	}
	for i := 0; ; {
		c := rules.blockSkip.execAt(masked, i)
		if c == nil {
			break
		}
		offset := 0
		if capHas(c, 2) {
			offset = c[5] - c[4]
		}
		n := c[1] - c[0] - offset - 2
		if n < 0 {
			n = 0
		}
		masked = masked[:c[0]+offset] + "[" + strings.Repeat("a", n) + "]" + masked[c[1]:]
		i = c[1]
		if c[1] == c[0] {
			i++
		}
	}

	keepPrevChar := false
	prevChar := ""
	for src != "" {
		if !keepPrevChar {
			prevChar = ""
		}
		keepPrevChar = false
		var tok *mdToken
		if !lx.noExtension {
			if tok = lx.inlineExtension(src); tok != nil {
				src = src[len(tok.Raw):]
				tokens = append(tokens, tok)
				continue
			}
		}
		if tok = lx.escapeTok(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.tagTok(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.linkTok(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.reflinkTok(src); tok != nil {
			src = src[len(tok.Raw):]
			if lt := last(tokens); tok.Type == "text" && lt != nil && lt.Type == "text" {
				lt.Raw += tok.Raw
				lt.Text += tok.Text
			} else {
				tokens = append(tokens, tok)
			}
			continue
		}
		if tok = lx.emStrong(src, masked, prevChar); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.codespan(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if c := rules.br.exec(src); c != nil {
			tok = &mdToken{Type: "br", Raw: src[:c[1]]}
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.delTok(src, masked, prevChar); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if tok = lx.autolinkTok(src); tok != nil {
			src = src[len(tok.Raw):]
			tokens = append(tokens, tok)
			continue
		}
		if !lx.inLink {
			if tok = lx.urlTok(src); tok != nil {
				src = src[len(tok.Raw):]
				tokens = append(tokens, tok)
				continue
			}
		}
		cutSrc := src
		if !lx.noExtension {
			_, w := utf8.DecodeRuneInString(src)
			if idx := inlineStartIndex(src[w:]); idx >= 0 {
				cutSrc = src[:idx+w]
			}
		}
		if c := rules.inlineText.exec(cutSrc); c != nil {
			raw := cutSrc[:c[1]]
			src = src[len(raw):]
			if !strings.HasSuffix(raw, "_") {
				_, w := utf8.DecodeLastRuneInString(raw)
				prevChar = raw[len(raw)-w:]
			}
			keepPrevChar = true
			if lt := last(tokens); lt != nil && lt.Type == "text" {
				lt.Raw += raw
				lt.Text += raw
			} else {
				tokens = append(tokens, &mdToken{Type: "text", Raw: raw, Text: raw})
			}
			continue
		}
		// marked throws "Infinite loop"; keep the rest as text.
		tokens = append(tokens, &mdToken{Type: "text", Raw: src, Text: src})
		break
	}
	return tokens
}

func (lx *mdLexer) escapeTok(src string) *mdToken {
	c := rules.escape.exec(src)
	if c == nil {
		return nil
	}
	return &mdToken{Type: "escape", Raw: src[:c[1]], Text: src[c[2]:c[3]]}
}

func (lx *mdLexer) tagTok(src string) *mdToken {
	c := rules.tag.exec(src)
	if c == nil {
		return nil
	}
	raw := src[:c[1]]
	if !lx.inLink && rules.startATag.test(raw) {
		lx.inLink = true
	} else if lx.inLink && rules.endATag.test(raw) {
		lx.inLink = false
	}
	if !lx.inRawBlock && rules.startPreScriptTag.test(raw) {
		lx.inRawBlock = true
	} else if lx.inRawBlock && rules.endPreScriptTag.test(raw) {
		lx.inRawBlock = false
	}
	return &mdToken{Type: "html", Raw: raw, Text: raw}
}

func (lx *mdLexer) outputLink(m []string, href, title string, hasTitle bool, raw string) *mdToken {
	text := rules.outputLinkReplace.replaceAll(m[1], "$1")
	lx.inLink = true
	typ := "link"
	if strings.HasPrefix(m[0], "!") {
		typ = "image"
	}
	tok := &mdToken{Type: typ, Raw: raw, Href: href, Title: title, HasTitle: hasTitle && title != "", Text: text}
	tok.Tokens = lx.inlineTokens(text, nil)
	lx.inLink = false
	return tok
}

func (lx *mdLexer) linkTok(src string) *mdToken {
	c := rules.link.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	trimmedURL := jsTrim(m[2])
	if strings.HasPrefix(trimmedURL, "<") {
		if !strings.HasSuffix(trimmedURL, ">") {
			return nil
		}
		rs := rtrim(trimmedURL[:len(trimmedURL)-1], '\\', false)
		if (len(trimmedURL)-len(rs))%2 == 0 {
			return nil
		}
	} else {
		lastParen := findClosingBracket(m[2], '(', ')')
		if lastParen == -2 {
			return nil
		}
		if lastParen > -1 {
			start := 4
			if strings.HasPrefix(m[0], "!") {
				start = 5
			}
			linkLen := start + len(m[1]) + lastParen
			m[2] = m[2][:lastParen]
			m[0] = jsTrim(m[0][:linkLen])
			m[3] = ""
		}
	}
	href := m[2]
	title := ""
	if m[3] != "" {
		title = m[3][1 : len(m[3])-1]
	}
	href = jsTrim(href)
	if strings.HasPrefix(href, "<") {
		href = href[1 : len(href)-1]
	}
	if href != "" {
		href = rules.anyPunctuation.replaceAll(href, "$1")
	}
	if title != "" {
		title = rules.anyPunctuation.replaceAll(title, "$1")
	}
	return lx.outputLink(m, href, title, title != "", m[0])
}

func (lx *mdLexer) reflinkTok(src string) *mdToken {
	c := rules.reflink.exec(src)
	if c == nil {
		c = rules.nolink.exec(src)
	}
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	ls := m[1]
	if capHas(c, 2) && m[2] != "" {
		ls = m[2]
	}
	ls = rules.multipleSpaceGlobal.replaceAll(ls, " ")
	link, ok := lx.links[strings.ToLower(ls)]
	if !ok {
		_, w := utf8.DecodeRuneInString(m[0])
		return &mdToken{Type: "text", Raw: m[0][:w], Text: m[0][:w]}
	}
	return lx.outputLink(m, link.href, link.title, link.hasTitle, m[0])
}

func (lx *mdLexer) emStrong(src, masked, prevChar string) *mdToken {
	c := rules.emStrongLDelim.exec(src)
	if c == nil {
		return nil
	}
	if !capHas(c, 1) && !capHas(c, 2) && !capHas(c, 3) && !capHas(c, 4) {
		return nil
	}
	if capHas(c, 4) && rules.unicodeAlphaNumeric.test(prevChar) {
		return nil
	}
	nextChar := ""
	if capHas(c, 1) {
		nextChar = src[c[2]:c[3]]
	} else if capHas(c, 3) {
		nextChar = src[c[6]:c[7]]
	}
	if !(nextChar == "" || prevChar == "" || rules.punctuation.test(prevChar)) {
		return nil
	}
	m0 := src[c[0]:c[1]]
	lLength := utf8.RuneCountInString(m0) - 1
	delimTotal, midDelimTotal := lLength, 0
	endReg := rules.emStrongRDelimAst
	if m0[0] != '*' {
		endReg = rules.emStrongRDelimUnd
	}
	// maskedSrc.slice(-1 * src.length + lLength)
	from := len(masked) - len(src) + lLength
	if from < 0 {
		from = 0
	}
	ms := masked[from:]
	for i := 0; ; {
		e := endReg.execAt(ms, i)
		if e == nil {
			return nil
		}
		i = e[1]
		if e[1] == e[0] {
			i++
		}
		g := 0
		for x := 1; x <= 6 && x < len(e)/2; x++ {
			if capHas(e, x) && e[2*x+1] > e[2*x] {
				g = x
				break
			}
		}
		if g == 0 {
			continue
		}
		rLength := e[2*g+1] - e[2*g]
		if g == 3 || g == 4 {
			delimTotal += rLength
			continue
		} else if g == 5 || g == 6 {
			if lLength%3 != 0 && (lLength+rLength)%3 == 0 {
				midDelimTotal += rLength
				continue
			}
		}
		delimTotal -= rLength
		if delimTotal > 0 {
			continue
		}
		if x := rLength + delimTotal + midDelimTotal; x < rLength {
			rLength = x
		}
		_, lastCharLength := utf8.DecodeRuneInString(ms[e[0]:])
		end := lLength + e[0] + lastCharLength + rLength
		if end > len(src) {
			end = len(src)
		}
		raw := src[:end]
		if min(lLength, rLength)%2 == 1 {
			text := raw[1 : len(raw)-1]
			return &mdToken{Type: "em", Raw: raw, Text: text, Tokens: lx.inlineTokens(text, nil)}
		}
		text := raw[2 : len(raw)-2]
		return &mdToken{Type: "strong", Raw: raw, Text: text, Tokens: lx.inlineTokens(text, nil)}
	}
}

func (lx *mdLexer) codespan(src string) *mdToken {
	c := rules.codeSpan.exec(src)
	if c == nil {
		return nil
	}
	text := strings.ReplaceAll(src[c[4]:c[5]], "\n", " ")
	if rules.nonSpaceChar.test(text) && strings.HasPrefix(text, " ") && strings.HasSuffix(text, " ") {
		text = text[1 : len(text)-1]
	}
	return &mdToken{Type: "codespan", Raw: src[:c[1]], Text: text}
}

func (lx *mdLexer) delTok(src, masked, prevChar string) *mdToken {
	c := rules.delLDelim.exec(src)
	if c == nil {
		return nil
	}
	nextChar := ""
	if capHas(c, 1) {
		nextChar = src[c[2]:c[3]]
	}
	if !(nextChar == "" || prevChar == "" || rules.punctuation.test(prevChar)) {
		return nil
	}
	m0 := src[c[0]:c[1]]
	lLength := utf8.RuneCountInString(m0) - 1
	delimTotal := lLength
	from := len(masked) - len(src) + lLength
	if from < 0 {
		from = 0
	}
	ms := masked[from:]
	for i := 0; ; {
		e := rules.delRDelim.execAt(ms, i)
		if e == nil {
			return nil
		}
		i = e[1]
		if e[1] == e[0] {
			i++
		}
		g := 0
		for x := 1; x <= 6 && x < len(e)/2; x++ {
			if capHas(e, x) && e[2*x+1] > e[2*x] {
				g = x
				break
			}
		}
		if g == 0 {
			continue
		}
		rLength := e[2*g+1] - e[2*g]
		if rLength != lLength {
			continue
		}
		if g == 3 || g == 4 {
			delimTotal += rLength
			continue
		}
		delimTotal -= rLength
		if delimTotal > 0 {
			continue
		}
		if x := rLength + delimTotal; x < rLength {
			rLength = x
		}
		_, lastCharLength := utf8.DecodeRuneInString(ms[e[0]:])
		end := lLength + e[0] + lastCharLength + rLength
		if end > len(src) {
			end = len(src)
		}
		raw := src[:end]
		text := raw[lLength : len(raw)-lLength]
		return &mdToken{Type: "del", Raw: raw, Text: text, Tokens: lx.inlineTokens(text, nil)}
	}
}

func (lx *mdLexer) autolinkTok(src string) *mdToken {
	c := rules.autolink.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	text, href := m[1], m[1]
	if capHas(c, 2) && m[2] == "@" {
		href = "mailto:" + text
	}
	return &mdToken{Type: "link", Raw: m[0], Text: text, Href: href, Tokens: []*mdToken{{Type: "text", Raw: text, Text: text}}}
}

func (lx *mdLexer) urlTok(src string) *mdToken {
	c := rules.url.exec(src)
	if c == nil {
		return nil
	}
	m := capStrings(src, c)
	var text, href string
	if capHas(c, 2) && m[2] == "@" {
		text = m[0]
		href = "mailto:" + text
	} else {
		for {
			prev := m[0]
			if b := rules.backpedal.match(m[0]); b != nil {
				m[0] = b[0]
			} else {
				m[0] = ""
			}
			if prev == m[0] {
				break
			}
		}
		text = m[0]
		if m[1] == "www." {
			href = "http://" + m[0]
		} else {
			href = m[0]
		}
	}
	return &mdToken{Type: "link", Raw: m[0], Text: text, Href: href, Tokens: []*mdToken{{Type: "text", Raw: text, Text: text}}}
}

// ---------- Small string helpers (JavaScript's UTF-16 view) ----------

// utf16Len is a string's JavaScript length.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// sliceChars is s.slice(n) with n in UTF-16 units.
func sliceChars(s string, n int) string {
	if n <= 0 {
		return s
	}
	i := 0
	for i < len(s) && n > 0 {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		if r >= 0x10000 {
			n -= 2
		} else {
			n--
		}
	}
	return s[i:]
}

// headChars is s.slice(0, n) with n in UTF-16 units.
func headChars(s string, n int) string {
	i := 0
	for i < len(s) && n > 0 {
		r, w := utf8.DecodeRuneInString(s[i:])
		i += w
		if r >= 0x10000 {
			n -= 2
		} else {
			n--
		}
	}
	return s[:i]
}

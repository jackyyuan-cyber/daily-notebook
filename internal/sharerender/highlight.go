package sharerender

// Code block highlighting. render.ts used lowlight (highlight.js) with its
// "common" languages, and auto-detection when the block names none. There
// is no highlight.js in Go, so this is a small tokenizer that emits the
// same markup (<span class="hljs-…">) and classes the page CSS colors:
// keywords, literals, built-ins, strings, comments, numbers, and tags for
// markup. It agrees with highlight.js on simple code; on richer constructs
// (function titles, params, template substitutions) highlight.js adds
// spans this does not, and a block naming no known language is left plain
// instead of guessed. The text inside is always the same.

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Highlighter turns a code block's text into HTML for inside <code>. lang
// is the block's language ("" when none); the result must be escaped.
type Highlighter func(code, lang string) string

type strDelim struct {
	open, close string
	multiline   bool
	escapes     bool
}

type langSpec struct {
	keywords, literals, builtins map[string]bool
	lineComments                 []string
	blockComments                [][2]string
	strings                      []strDelim
	foldCase                     bool // SQL
	identExtra                   string
	jsonKeys                     bool // JSON: keys, punctuation, nested literals
	markup                       bool
	diff                         bool
	// funcKeywords name a function next (function, def): its name is a
	// title and its parameter list a params span; emptyParams keeps the
	// span when the list is empty.
	funcKeywords, classKeywords map[string]bool
	emptyParams                 bool
	// calls marks name( as a function title, props .name as a property.
	calls, props bool
	// langVars are this/console and the like (hljs "variable language_").
	langVars map[string]bool
	// callBuiltins are built-ins only when called (SQL count( ).
	callBuiltins map[string]bool
	operators    []string // longest first
	shellVars    bool     // $NAME, ${…}, also inside double quotes
	noNumbers    bool     // shell: 1 is a word
	types        map[string]bool
}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

var (
	cStrings  = []strDelim{{`"`, `"`, false, true}, {`'`, `'`, false, true}}
	cComments = [][2]string{{"/*", "*/"}}
)

var jsSpec = &langSpec{
	keywords:      words(`as in of if for while finally var new function do return void else break catch instanceof with throw case default try switch continue typeof delete let yield const class debugger async await static import from export extends get set`),
	literals:      words(`true false null undefined NaN Infinity`),
	builtins:      words(`Object Function Boolean Symbol Math Date Number BigInt String RegExp Array Map Set WeakMap WeakSet Promise JSON Reflect Proxy Error TypeError RangeError require exports globalThis parseInt parseFloat isNaN isFinite setTimeout setInterval clearTimeout clearInterval`),
	langVars:      words(`this super console window document localStorage sessionStorage module global`),
	funcKeywords:  words(`function`),
	classKeywords: words(`class`),
	emptyParams:   true,
	calls:         true,
	props:         true,
	lineComments:  []string{"//"},
	blockComments: cComments,
	strings:       append([]strDelim{{"`", "`", true, true}}, cStrings...),
	identExtra:    "$",
}

var tsSpec = func() *langSpec {
	s := *jsSpec
	s.keywords = words(`as in of if for while finally var new function do return else break catch instanceof with throw case default try switch continue typeof delete let yield const class debugger async await static import from export extends get set type interface enum declare implements namespace abstract private protected public readonly keyof infer is satisfies`)
	s.builtins = words(`Object Function Boolean Symbol Math Date Number BigInt String RegExp Array Map Set Promise JSON Error any unknown never string number boolean object symbol bigint void Record Partial Readonly Pick Omit`)
	return &s
}()

var langs = map[string]*langSpec{
	"javascript": jsSpec,
	"typescript": tsSpec,
	"python": {
		keywords:      words(`and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield`),
		literals:      words(`True False None`),
		builtins:      words(`print len range str int float list dict set tuple open type isinstance super enumerate zip map filter sorted min max sum abs any all`),
		langVars:      words(`self cls`),
		funcKeywords:  words(`def`),
		classKeywords: words(`class`),
		lineComments:  []string{"#"},
		strings:       []strDelim{{`"""`, `"""`, true, true}, {`'''`, `'''`, true, true}, {`"`, `"`, false, true}, {`'`, `'`, false, true}},
	},
	"go": {
		keywords:      words(`break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var`),
		literals:      words(`true false iota nil`),
		builtins:      words(`append cap close complex copy imag len make new panic print println real recover delete`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       []strDelim{{"`", "`", true, false}, {`"`, `"`, false, true}, {`'`, `'`, false, true}},
	},
	"bash": {
		keywords:     words(`if then else elif fi for while until in do done case esac function select return break continue`),
		literals:     words(`true false`),
		builtins:     words(`echo cd pwd printf read set unset shift source exit eval exec test alias kill trap wait local declare export readonly ls cat grep sed awk mkdir rm cp mv chmod chown touch find sort head tail`),
		shellVars:    true,
		noNumbers:    true,
		lineComments: []string{"#"},
		strings:      []strDelim{{`"`, `"`, true, true}, {`'`, `'`, true, false}},
	},
	"c": {
		keywords:      words(`auto break case const continue default do else enum extern for goto if inline register restrict return sizeof static struct switch typedef union volatile while`),
		types:         words(`char double float int long short signed unsigned void bool size_t`),
		literals:      words(`true false NULL`),
		builtins:      words(`printf scanf malloc free memcpy strlen`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       cStrings,
	},
	"cpp": {
		keywords:      words(`alignas alignof auto break case catch class const constexpr const_cast continue decltype default delete do dynamic_cast else enum explicit export extern for friend goto if inline mutable namespace new noexcept operator private protected public register reinterpret_cast return sizeof static static_cast struct switch template this throw try typedef typeid typename union using virtual volatile while override final`),
		types:         words(`bool char double float int long short signed unsigned void size_t`),
		literals:      words(`true false nullptr NULL`),
		builtins:      words(`std string vector map cout cin endl`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       cStrings,
	},
	"java": {
		keywords:      words(`abstract assert boolean break byte case catch char class const continue default do double else enum extends final finally float for goto if implements import instanceof int interface long native new package private protected public return short static strictfp super switch synchronized this throw throws transient try var void volatile while record`),
		literals:      words(`true false null`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       cStrings,
	},
	"csharp": {
		keywords:      words(`abstract as base bool break byte case catch char checked class const continue decimal default delegate do double else enum event explicit extern finally fixed float for foreach goto if implicit in int interface internal is lock long namespace new object operator out override params private protected public readonly ref return sbyte sealed short sizeof stackalloc static string struct switch this throw try typeof uint ulong unchecked unsafe ushort using virtual void volatile while var async await`),
		literals:      words(`true false null`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       cStrings,
	},
	"kotlin": {
		keywords:      words(`abstract as break class continue do else enum false for fun if import in interface is null object override package private protected public return super this throw true try typealias val var when while`),
		literals:      words(`true false null`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       cStrings,
	},
	"swift": {
		keywords:      words(`associatedtype class deinit enum extension fileprivate func import init inout internal let open operator private protocol public rethrows static struct subscript typealias var break case continue default defer do else fallthrough for guard if in repeat return switch where while as catch is super self throw throws try async await`),
		literals:      words(`true false nil`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       []strDelim{{`"""`, `"""`, true, true}, {`"`, `"`, false, true}},
	},
	"rust": {
		keywords:      words(`abstract as async await become box break const continue crate do dyn else enum extern false final fn for if impl in let loop macro match mod move mut override priv pub ref return self Self static struct super trait true try type typeof unsafe unsized use virtual where while yield`),
		literals:      words(`true false Some None Ok Err`),
		builtins:      words(`i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 str char bool String Vec Option Result Box`),
		lineComments:  []string{"//"},
		blockComments: cComments,
		strings:       []strDelim{{`"`, `"`, true, true}},
	},
	"ruby": {
		keywords:     words(`and then defined module in return redo if BEGIN retry end for self when next until do begin unless END rescue else break undef not super class case require yield alias while ensure elsif or include attr_reader attr_writer attr_accessor def`),
		literals:     words(`true false nil`),
		lineComments: []string{"#"},
		strings:      cStrings,
	},
	"php": {
		keywords:      words(`abstract and array as break callable case catch class clone const continue declare default do echo else elseif empty enddeclare endfor endforeach endif endswitch endwhile enum extends final finally fn for foreach function global goto if implements include include_once instanceof insteadof interface isset list match namespace new or print private protected public readonly require require_once return static switch throw trait try unset use var while xor yield`),
		literals:      words(`true false null TRUE FALSE NULL`),
		lineComments:  []string{"//", "#"},
		blockComments: cComments,
		strings:       cStrings,
		identExtra:    "$",
	},
	"sql": {
		keywords:      words(`select from where and or not insert into values update set delete create table drop alter add index view as join left right inner outer full cross on group by order having limit offset union all distinct case when then else end in is like between exists primary key foreign references default unique check begin commit rollback with returning asc desc`),
		literals:      words(`true false null`),
		callBuiltins:  words(`count sum avg min max coalesce lower upper length substr round now abs`),
		operators:     []string{"<>", "!=", "<=", ">=", "||", "=", "<", ">", "*", "+", "-", "/", "%"},
		lineComments:  []string{"--"},
		blockComments: cComments,
		strings:       []strDelim{{`'`, `'`, true, false}, {`"`, `"`, true, false}},
		foldCase:      true,
	},
	"css":  {blockComments: cComments, strings: cStrings, identExtra: "-"},
	"scss": {lineComments: []string{"//"}, blockComments: cComments, strings: cStrings, identExtra: "-"},
	"less": {lineComments: []string{"//"}, blockComments: cComments, strings: cStrings, identExtra: "-"},
	"json": {literals: words(`true false null`), lineComments: []string{"//"}, blockComments: cComments, strings: []strDelim{{`"`, `"`, false, true}}, jsonKeys: true},
	"yaml": {literals: words(`true false null yes no`), lineComments: []string{"#"}, strings: cStrings},
	"lua": {
		keywords:      words(`and break do else elseif end for goto if in local not or repeat return then until while function`),
		literals:      words(`true false nil`),
		lineComments:  []string{"--"},
		blockComments: [][2]string{{"--[[", "]]"}},
		strings:       cStrings,
	},
	"r": {
		keywords:     words(`function if else repeat while for in next break`),
		literals:     words(`TRUE FALSE NULL NA NaN Inf T F`),
		lineComments: []string{"#"},
		strings:      cStrings,
	},
	"perl": {
		keywords:     words(`my our local sub if elsif else unless while until for foreach last next redo return use require package print`),
		lineComments: []string{"#"},
		strings:      cStrings,
		identExtra:   "$@%",
	},
	"graphql": {
		keywords:     words(`query mutation subscription fragment on type interface union enum input scalar schema extend implements directive`),
		literals:     words(`true false null`),
		lineComments: []string{"#"},
		strings:      []strDelim{{`"""`, `"""`, true, true}, {`"`, `"`, false, true}},
	},
	"xml":       {markup: true},
	"diff":      {diff: true},
	"plaintext": {},
}

// Language names and aliases highlight.js knows (the lowlight "common" set).
// Those without a spec of their own here render plain.
var langAlias = map[string]string{
	"js": "javascript", "jsx": "javascript", "mjs": "javascript", "cjs": "javascript", "javascript": "javascript",
	"ts": "typescript", "tsx": "typescript", "mts": "typescript", "cts": "typescript", "typescript": "typescript",
	"py": "python", "gyp": "python", "ipython": "python", "python": "python",
	"go": "go", "golang": "go",
	"sh": "bash", "zsh": "bash", "bash": "bash", "shell": "bash", "console": "bash", "shellsession": "bash",
	"c": "c", "h": "c",
	"cpp": "cpp", "cc": "cpp", "c++": "cpp", "h++": "cpp", "hpp": "cpp", "hh": "cpp", "hxx": "cpp", "cxx": "cpp", "arduino": "cpp", "ino": "cpp",
	"objectivec": "cpp", "mm": "cpp", "objc": "cpp", "obj-c": "cpp", "obj-c++": "cpp", "objective-c++": "cpp",
	"java": "java", "jsp": "java",
	"csharp": "csharp", "cs": "csharp", "c#": "csharp",
	"kotlin": "kotlin", "kt": "kotlin", "kts": "kotlin",
	"swift": "swift",
	"rust":  "rust", "rs": "rust",
	"ruby": "ruby", "rb": "ruby", "gemspec": "ruby", "podspec": "ruby", "thor": "ruby", "irb": "ruby",
	"php": "php",
	"sql": "sql",
	"css": "css", "scss": "scss", "less": "less",
	"json": "json", "jsonc": "json",
	"yaml": "yaml", "yml": "yaml",
	"lua": "lua", "r": "r", "perl": "perl", "pl": "perl", "pm": "perl",
	"graphql": "graphql", "gql": "graphql",
	"xml": "xml", "html": "xml", "xhtml": "xml", "rss": "xml", "atom": "xml", "xjb": "xml", "xsd": "xml", "xsl": "xml", "plist": "xml", "wsf": "xml", "svg": "xml",
	"diff": "diff", "patch": "diff",
	"plaintext": "plaintext", "text": "plaintext", "txt": "plaintext",
}

// Highlight is the default Highlighter.
func Highlight(code, lang string) string {
	spec := langs[langAlias[lang]]
	if spec == nil {
		return Esc(code)
	}
	switch {
	case spec.markup:
		return highlightMarkup(code)
	case spec.diff:
		return highlightDiff(code)
	}
	return spec.highlight(code)
}

func span(b *strings.Builder, class, text string) {
	b.WriteString(`<span class="` + class + `">`)
	b.WriteString(Esc(text))
	b.WriteString(`</span>`)
}

func (l *langSpec) isIdent(r rune, first bool) bool {
	if r == '_' || unicode.IsLetter(r) || strings.ContainsRune(l.identExtra, r) {
		return true
	}
	return !first && unicode.IsDigit(r)
}

func (l *langSpec) highlight(code string) string {
	var b, plain strings.Builder
	flush := func() {
		b.WriteString(Esc(plain.String()))
		plain.Reset()
	}
	prevIdent := false
	var pending string // "func" or "class": the next name is a title
	for i := 0; i < len(code); {
		rest := code[i:]
		if tok, ok := l.comment(rest); ok {
			flush()
			span(&b, "hljs-comment", tok)
			i += len(tok)
			prevIdent, pending = false, ""
			continue
		}
		if l.shellVars {
			if n := shellVarLen(rest); n > 0 {
				flush()
				span(&b, "hljs-variable", rest[:n])
				i += n
				prevIdent = false
				continue
			}
		}
		if tok, ok := l.str(rest); ok {
			flush()
			class := "hljs-string"
			if l.jsonKeys && strings.HasPrefix(strings.TrimLeft(code[i+len(tok):], " \t\r\n"), ":") {
				class = "hljs-attr"
			}
			if l.shellVars && tok[0] == '"' {
				b.WriteString(`<span class="` + class + `">` + shellString(tok) + `</span>`)
			} else {
				span(&b, class, tok)
			}
			i += len(tok)
			prevIdent, pending = false, ""
			continue
		}
		if l.jsonKeys && strings.IndexByte("{}[],:", rest[0]) >= 0 {
			flush()
			span(&b, "hljs-punctuation", rest[:1])
			i++
			continue
		}
		if op := l.operator(rest); op != "" {
			flush()
			span(&b, "hljs-operator", op)
			i += len(op)
			prevIdent = false
			continue
		}
		r, size := utf8.DecodeRuneInString(rest)
		if !prevIdent && !l.noNumbers && (isASCIIDigit(rest[0]) || rest[0] == '.' && len(rest) > 1 && isASCIIDigit(rest[1]) ||
			l.jsonKeys && rest[0] == '-' && len(rest) > 1 && isASCIIDigit(rest[1])) {
			n := numberLen(rest)
			if rest[0] == '-' {
				n = 1 + numberLen(rest[1:])
			}
			flush()
			span(&b, "hljs-number", rest[:n])
			i += n
			continue
		}
		if l.isIdent(r, true) && !prevIdent {
			n := 0
			for n < len(rest) {
				r2, s2 := utf8.DecodeRuneInString(rest[n:])
				if !l.isIdent(r2, false) {
					break
				}
				n += s2
			}
			word := rest[:n]
			key := word
			if l.foldCase {
				key = strings.ToLower(word)
			}
			after := strings.TrimLeft(rest[n:], " \t")
			called := strings.HasPrefix(after, "(")
			afterDot := i > 0 && code[i-1] == '.'
			class := ""
			switch {
			case pending == "func":
				class = "hljs-title function_"
			case pending == "class":
				class = "hljs-title class_"
			case afterDot && l.props && !called:
				class = "hljs-property"
			case afterDot && l.calls && called:
				class = "hljs-title function_"
			case l.keywords[key]:
				class = "hljs-keyword"
			case l.types[key]:
				class = "hljs-type"
			case l.literals[key]:
				class = "hljs-literal"
				if l.jsonKeys {
					// highlight.js nests a keyword in JSON literals.
					flush()
					b.WriteString(`<span class="hljs-literal"><span class="hljs-keyword">` + Esc(word) + `</span></span>`)
					i += n
					prevIdent = true
					continue
				}
			case l.langVars[key]:
				class = "hljs-variable language_"
			case l.builtins[key]:
				class = "hljs-built_in"
			case called && l.callBuiltins[key]:
				class = "hljs-built_in"
			case called && l.calls:
				class = "hljs-title function_"
			}
			wasFunc := pending == "func"
			pending = ""
			switch {
			case l.funcKeywords[key] && class == "hljs-keyword":
				pending = "func"
			case l.classKeywords[key] && class == "hljs-keyword":
				pending = "class"
			}
			if class != "" {
				flush()
				span(&b, class, word)
			} else {
				plain.WriteString(word)
			}
			i += n
			prevIdent = true
			if wasFunc && strings.HasPrefix(rest[n:], "(") {
				if end := matchParen(rest[n:]); end > 0 {
					inner := rest[n+1 : n+end]
					plain.WriteString("(")
					flush()
					if inner != "" || l.emptyParams {
						b.WriteString(`<span class="hljs-params">` + l.highlight(inner) + `</span>`)
					}
					plain.WriteString(")")
					i += end + 1
					prevIdent = false
				}
			}
			continue
		}
		if !isJSSpace(r) {
			pending = ""
		}
		plain.WriteString(rest[:size])
		prevIdent = l.isIdent(r, false)
		i += size
	}
	flush()
	return b.String()
}

// matchParen is the index of the ")" closing the "(" s starts with, or -1.
func matchParen(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		case '\n':
			return -1
		}
	}
	return -1
}

func (l *langSpec) operator(s string) string {
	for _, op := range l.operators {
		if strings.HasPrefix(s, op) {
			return op
		}
	}
	return ""
}

// shellVarLen measures $NAME, ${…}, $1, $? and the like at the start of s.
func shellVarLen(s string) int {
	if len(s) < 2 || s[0] != '$' {
		return 0
	}
	if s[1] == '{' {
		if j := strings.IndexByte(s, '}'); j > 0 {
			return j + 1
		}
		return 0
	}
	if strings.IndexByte("?!#@*$0123456789-", s[1]) >= 0 {
		return 2
	}
	n := 1
	for n < len(s) && (isASCIIAlpha(s[n]) || isASCIIDigit(s[n]) || s[n] == '_') {
		n++
	}
	if n == 1 {
		return 0
	}
	return n
}

// shellString escapes a double-quoted shell string, marking variables.
func shellString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && i+1 < len(s) {
			b.WriteString(Esc(s[i : i+2]))
			i += 2
			continue
		}
		if n := shellVarLen(s[i:]); n > 0 {
			span(&b, "hljs-variable", s[i:i+n])
			i += n
			continue
		}
		b.WriteString(Esc(s[i : i+1]))
		i++
	}
	return b.String()
}

func (l *langSpec) comment(s string) (string, bool) {
	for _, bc := range l.blockComments {
		if strings.HasPrefix(s, bc[0]) {
			if j := strings.Index(s[len(bc[0]):], bc[1]); j >= 0 {
				return s[:len(bc[0])+j+len(bc[1])], true
			}
			return s, true
		}
	}
	for _, lc := range l.lineComments {
		if strings.HasPrefix(s, lc) {
			if j := strings.IndexByte(s, '\n'); j >= 0 {
				return s[:j], true
			}
			return s, true
		}
	}
	return "", false
}

func (l *langSpec) str(s string) (string, bool) {
	for _, d := range l.strings {
		if !strings.HasPrefix(s, d.open) {
			continue
		}
		for j := len(d.open); j < len(s); {
			if d.escapes && s[j] == '\\' {
				j += 2
				continue
			}
			if !d.multiline && s[j] == '\n' {
				return s[:j], true
			}
			if strings.HasPrefix(s[j:], d.close) {
				return s[:j+len(d.close)], true
			}
			j++
		}
		return s, true
	}
	return "", false
}

// numberLen measures a numeric literal: decimal, hex/octal/binary, a
// fraction, an exponent and a type suffix (10L, 1.5f, 10n, 8u32).
func numberLen(s string) int {
	n := 0
	for n < len(s) && (isASCIIDigit(s[n]) || isASCIIAlpha(s[n]) || s[n] == '_') {
		if (s[n] == 'e' || s[n] == 'E') && n+1 < len(s) && (s[n+1] == '+' || s[n+1] == '-') && !strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X") {
			n += 2
			continue
		}
		n++
	}
	if n < len(s)-1 && s[n] == '.' && isASCIIDigit(s[n+1]) {
		return n + 1 + numberLen(s[n+1:])
	}
	if n == 0 && s[0] == '.' {
		return 1 + numberLen(s[1:])
	}
	return n
}

// highlightMarkup marks HTML/XML tags, attributes and comments the way
// highlight.js's xml language does.
func highlightMarkup(code string) string {
	var b strings.Builder
	for i := 0; i < len(code); {
		rest := code[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			end := strings.Index(rest, "-->")
			if end < 0 {
				end = len(rest)
			} else {
				end += 3
			}
			span(&b, "hljs-comment", rest[:end])
			i += end
			continue
		case rest[0] == '<' && len(rest) > 1 && (isASCIIAlpha(rest[1]) || rest[1] == '/' && len(rest) > 2 && isASCIIAlpha(rest[2])):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				break
			}
			b.WriteString(markupTag(rest[:end+1]))
			i += end + 1
			continue
		}
		if m := entityRE.FindString(rest); m != "" {
			span(&b, "hljs-symbol", m)
			i += len(m)
			continue
		}
		b.WriteString(Esc(rest[:1]))
		i++
	}
	return b.String()
}

var entityRE = regexp.MustCompile(`^&(?:[A-Za-z0-9]+|#[0-9]+|#[xX][0-9a-fA-F]+);`)

func markupTag(tag string) string {
	var b strings.Builder
	b.WriteString(`<span class="hljs-tag">`)
	j := 1
	b.WriteString("&lt;")
	if tag[j] == '/' {
		b.WriteString("/")
		j++
	}
	k := j
	for k < len(tag) && (isASCIIAlpha(tag[k]) || isASCIIDigit(tag[k]) || tag[k] == '-' || tag[k] == ':') {
		k++
	}
	span(&b, "hljs-name", tag[j:k])
	inner := tag[k : len(tag)-1]
	for p := 0; p < len(inner); {
		c := inner[p]
		switch {
		case c == '"' || c == '\'':
			e := strings.IndexByte(inner[p+1:], c)
			if e < 0 {
				e = len(inner) - p - 1
			} else {
				e++
			}
			span(&b, "hljs-string", inner[p:p+e+1])
			p += e + 1
		case isASCIIAlpha(c):
			q := p
			for q < len(inner) && !strings.ContainsRune(" \t\n=/>\"'", rune(inner[q])) {
				q++
			}
			span(&b, "hljs-attr", inner[p:q])
			p = q
		default:
			b.WriteString(Esc(inner[p : p+1]))
			p++
		}
	}
	b.WriteString("&gt;</span>")
	return b.String()
}

func highlightDiff(code string) string {
	lines := strings.SplitAfter(code, "\n")
	var b strings.Builder
	for _, ln := range lines {
		body := strings.TrimSuffix(ln, "\n")
		nl := ln[len(body):]
		class := ""
		switch {
		case strings.HasPrefix(body, "@@"):
			class = "hljs-meta"
		case strings.HasPrefix(body, "+++") || strings.HasPrefix(body, "---") || strings.HasPrefix(body, "***"):
			class = "hljs-comment"
		case strings.HasPrefix(body, "+"):
			class = "hljs-addition"
		case strings.HasPrefix(body, "-"):
			class = "hljs-deletion"
		}
		if class != "" && body != "" {
			span(&b, class, body)
		} else {
			b.WriteString(Esc(body))
		}
		b.WriteString(nl)
	}
	return b.String()
}

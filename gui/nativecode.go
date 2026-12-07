package gui

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// Code in the native editor, colored as the page's lowlight colors it
// (editor.css): comments in Text3, keywords and literals in a rose, strings
// green, numbers and variables amber, the names of functions blue, types
// and attributes violet. It reads a line at a time, by the block's
// language or, without one, by what most languages share; a comment or a
// string running over several lines is colored on its first.

// codeTok is a kind of token.
type codeTok uint8

const (
	tokPlain codeTok = iota
	tokComment
	tokKeyword
	tokString
	tokNumber
	tokTitle
	tokType
)

// codeRange is a token of a line, in bytes.
type codeRange struct {
	start, end int
	tok        codeTok
}

// codeLang is how a language is read.
type codeLang struct {
	keywords, types map[string]bool
	lineComments    []string // "//", "#", "--"
	blockComments   bool     // /* … */
	htmlComments    bool     // <!-- … -->
	hashAtStart     bool     // # starts a comment only at the start of a line, not #include
	backticks       bool     // `…` is a string
	charQuote       bool     // '…' holds one character, and else is no string ('a in Rust)
	vars            bool     // $name is a variable
	keys            bool     // a name before : or = is an attribute
	noCase          bool     // keywords in any case
	declare         []string // the keywords after which a name is a function's or a type's
}

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

const (
	cKeywords  = "auto break case catch char class const continue default delete do double else enum extern final finally float for friend goto if implements import inline int interface long namespace new operator package private protected public register return short signed sizeof static struct switch template this throw throws try typedef typename union unsigned using virtual void volatile while var val fun func let guard defer extension protocol override init self super true false null nullptr nil async await yield in is as where"
	jsKeywords = "break case catch class const continue debugger default delete do else export extends finally for from function if import in instanceof let new of return super switch this throw try typeof var void while with yield async await static get set as implements interface type enum declare readonly public private protected namespace abstract keyof satisfies true false null undefined NaN Infinity console"
)

var codeLangs = func() map[string]*codeLang {
	goLang := &codeLang{
		keywords:      words("break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var true false nil iota append cap close copy delete len make new panic print println recover min max clear"),
		types:         words("bool byte complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr any comparable"),
		lineComments:  []string{"//"},
		blockComments: true, backticks: true, charQuote: true,
		declare: []string{"func", "type"},
	}
	js := &codeLang{
		keywords:      words(jsKeywords),
		types:         words("string number boolean any unknown never object symbol bigint"),
		lineComments:  []string{"//"},
		blockComments: true, backticks: true,
		declare: []string{"function", "class", "interface", "type", "enum"},
	}
	py := &codeLang{
		keywords:     words("and as assert async await break class continue def del elif else except finally for from global if import in is lambda nonlocal not or pass raise return try while with yield match case True False None self print len range super isinstance enumerate zip open"),
		types:        words("int str float list dict set tuple bool bytes object"),
		lineComments: []string{"#"},
		declare:      []string{"def", "class"},
	}
	rust := &codeLang{
		keywords:      words("as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type unsafe use where while true false Some None Ok Err"),
		types:         words("i8 i16 i32 i64 i128 isize u8 u16 u32 u64 u128 usize f32 f64 bool char str String Vec Option Result Box"),
		lineComments:  []string{"//"},
		blockComments: true, charQuote: true,
		declare: []string{"fn", "struct", "enum", "trait", "impl", "type"},
	}
	c := &codeLang{
		keywords:      words(cKeywords),
		types:         words("int long short char float double bool void byte boolean string String size_t uint8_t uint16_t uint32_t uint64_t int8_t int16_t int32_t int64_t Int Double Float Bool"),
		lineComments:  []string{"//"},
		blockComments: true, charQuote: true,
		declare: []string{"class", "struct", "interface", "enum", "func", "fun", "protocol"},
	}
	sh := &codeLang{
		keywords:     words("if then else elif fi for while until do done case esac in function return local export source alias echo exit set unset readonly shift cd true false sudo"),
		lineComments: []string{"#"},
		vars:         true,
		declare:      []string{"function"},
	}
	sql := &codeLang{
		keywords:      words("select from where and or not insert into values update set delete create table index view drop alter add column join left right inner outer full cross on group by order having limit offset as distinct union all null is in like between exists case when then else end primary key foreign references default unique check asc desc with returning true false begin commit rollback"),
		types:         words("int integer bigint smallint text varchar char boolean real float double numeric decimal date time timestamp blob json"),
		lineComments:  []string{"--"},
		blockComments: true, noCase: true,
	}
	css := &codeLang{blockComments: true, keys: true, keywords: words("important inherit initial unset none auto")}
	html := &codeLang{htmlComments: true, keys: true}
	yaml := &codeLang{lineComments: []string{"#"}, keys: true, keywords: words("true false null yes no on off")}
	json := &codeLang{keys: true, keywords: words("true false null")}
	generic := &codeLang{
		keywords:      words(cKeywords + " " + jsKeywords + " def elif except lambda pass raise not and or None True fn impl mut pub use mod match chan go range package type map"),
		types:         words("int long float double bool boolean string str char byte void"),
		lineComments:  []string{"//", "#"},
		blockComments: true, hashAtStart: true, backticks: true,
		declare: []string{"func", "function", "def", "fn", "class", "struct", "interface", "type"},
	}
	m := map[string]*codeLang{"": generic}
	for names, l := range map[string]*codeLang{
		"go golang": goLang,
		"js javascript jsx mjs cjs ts typescript tsx": js,
		"py python python3":                           py,
		"rs rust":                                     rust,
		"c h cpp c++ cc hpp objc objectivec java cs csharp kotlin kt swift scala dart php": c,
		"sh bash zsh shell console fish powershell ps1":                                    sh,
		"sql mysql postgres postgresql sqlite plsql":                                       sql,
		"css scss sass less":                                   css,
		"html xml svg vue xhtml":                               html,
		"yaml yml toml ini dockerfile makefile ruby rb perl r": yaml,
		"json jsonc json5":                                     json,
	} {
		for _, n := range strings.Fields(names) {
			m[n] = l
		}
	}
	m["ruby"].keywords = words("def end if elsif else unless while until for in do return class module self nil true false yield begin rescue ensure require")
	return m
}()

// langOf is how a block of language lang is read.
func langOf(lang string) *codeLang {
	if l, ok := codeLangs[strings.ToLower(strings.TrimSpace(lang))]; ok {
		return l
	}
	return codeLangs[""]
}

func identStart(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) }
func identPart(r rune) bool  { return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) }

// highlightLine reads a line of code, returning its tokens in order.
func highlightLine(line string, l *codeLang) []codeRange {
	var out []codeRange
	emit := func(s, e int, t codeTok) {
		if e > s {
			out = append(out, codeRange{s, e, t})
		}
	}
	lastWord := ""
	for i := 0; i < len(line); {
		rest := line[i:]
		// Comments.
		if l.blockComments && strings.HasPrefix(rest, "/*") {
			end := len(line)
			if j := strings.Index(rest[2:], "*/"); j >= 0 {
				end = i + 2 + j + 2
			}
			emit(i, end, tokComment)
			i = end
			continue
		}
		if l.htmlComments && strings.HasPrefix(rest, "<!--") {
			end := len(line)
			if j := strings.Index(rest[4:], "-->"); j >= 0 {
				end = i + 4 + j + 3
			}
			emit(i, end, tokComment)
			i = end
			continue
		}
		comment := false
		for _, lc := range l.lineComments {
			if !strings.HasPrefix(rest, lc) {
				continue
			}
			if lc == "#" && l.hashAtStart && (strings.TrimSpace(line[:i]) != "" || hashDirective(rest)) {
				continue
			}
			if lc == "#" && l.vars && i > 0 && line[i-1] == '$' {
				continue // $#
			}
			comment = true
		}
		if comment {
			emit(i, len(line), tokComment)
			break
		}
		r, size := utf8.DecodeRuneInString(rest)
		switch {
		case r == '\'' && l.charQuote:
			// 'x' or '\n', else a lifetime or a label.
			end := -1
			if m := charLit.FindStringIndex(rest); m != nil {
				end = i + m[1]
			}
			if end < 0 {
				i += size
				continue
			}
			emit(i, end, tokString)
			i = end
		case r == '"' || r == '\'' || r == '`' && l.backticks:
			end, closed := i+1, false
			for end < len(line) {
				if line[end] == '\\' {
					end += 2
					continue
				}
				if rune(line[end]) == r {
					end++
					closed = true
					break
				}
				end++
			}
			end = min(end, len(line))
			if !closed && r == '\'' {
				// An apostrophe, or Rust's 'a: not a string.
				i += size
				continue
			}
			tok := tokString
			if l.keys && keyFollows(line[end:]) {
				tok = tokType
			}
			emit(i, end, tok)
			i = end
		case r == '$' && l.vars:
			end := i + 1
			if end < len(line) && line[end] == '{' {
				if j := strings.IndexByte(line[end:], '}'); j >= 0 {
					end += j + 1
				}
			} else {
				for end < len(line) && identPart(rune(line[end])) {
					end++
				}
			}
			emit(i, end, tokNumber)
			i = end
		case unicode.IsDigit(r) && (i == 0 || !identPart(lastRune(line[:i]))):
			end := i + 1
			for end < len(line) {
				c := line[end]
				if c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' || c == '_' || c == '.' || c == 'x' || c == 'X' || c == 'o' || c == 'O' {
					end++
					continue
				}
				if (c == '+' || c == '-') && (line[end-1] == 'e' || line[end-1] == 'E') {
					end++
					continue
				}
				break
			}
			// A unit or a type's suffix: 12px, 3u8, 1.5s.
			for end < len(line) && identPart(rune(line[end])) {
				end++
			}
			emit(i, end, tokNumber)
			i = end
		case identStart(r):
			end := i + size
			for end < len(line) {
				r2, s2 := utf8.DecodeRuneInString(line[end:])
				if !identPart(r2) {
					break
				}
				end += s2
			}
			w := line[i:end]
			key := w
			if l.noCase {
				key = strings.ToLower(w)
			}
			after := strings.TrimLeft(line[end:], " \t")
			switch {
			case l.keywords[key]:
				emit(i, end, tokKeyword)
			case l.types[key]:
				emit(i, end, tokType)
			case l.keys && keyFollows(line[end:]):
				emit(i, end, tokType)
			case slicesContains(l.declare, lastWord):
				emit(i, end, tokTitle)
			case strings.HasPrefix(after, "("):
				emit(i, end, tokTitle)
			}
			lastWord = w
			i = end
		default:
			if !unicode.IsSpace(r) {
				lastWord = ""
			}
			i += size
		}
	}
	return out
}

// charLit is a character in single quotes, escaped or not.
var charLit = regexp.MustCompile(`^'(\\(u\{[0-9a-fA-F]+\}|x[0-9a-fA-F]{2}|.)|[^'\\])'`)

// hashDirective reports a C preprocessor line or a Markdown-ish heading,
// whose # starts no comment.
func hashDirective(rest string) bool {
	for _, d := range []string{"#include", "#define", "#if", "#endif", "#else", "#pragma", "#import", "#undef", "#!"} {
		if strings.HasPrefix(rest, d) {
			return true
		}
	}
	return false
}

// keyFollows reports whether a name is a key: a : or an = next, not :: or ==.
func keyFollows(after string) bool {
	after = strings.TrimLeft(after, " \t")
	return strings.HasPrefix(after, ":") && !strings.HasPrefix(after, "::") ||
		strings.HasPrefix(after, "=") && !strings.HasPrefix(after, "==")
}

func lastRune(s string) rune {
	r, _ := utf8.DecodeLastRuneInString(s)
	return r
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s && s != "" {
			return true
		}
	}
	return false
}

// codeColors are the tokens' colors: the page's, in the palette.
func codeColors(p *Palette) [7]ui.Color {
	kw, ty := ui.Hex("#b5487c"), ui.Hex("#7d5bc4")
	if p.Dark {
		kw, ty = ui.Hex("#e48db6"), ui.Hex("#b9a3e8")
	}
	return [7]ui.Color{tokComment: p.Text3, tokKeyword: kw, tokString: p.Green, tokNumber: p.Amber, tokTitle: p.Blue, tokType: ty}
}

// codeSpans colors the spans of a line of code of lang.
func codeSpans(spans []ui.Span, lang string, colors [7]ui.Color) []ui.Span {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	toks := highlightLine(b.String(), langOf(lang))
	if len(toks) == 0 {
		return spans
	}
	var out []ui.Span
	off, k := 0, 0
	for _, s := range spans {
		start, end := off, off+len(s.Text)
		at := start
		for at < end {
			for k < len(toks) && toks[k].end <= at {
				k++
			}
			piece := s
			switch {
			case k < len(toks) && toks[k].start <= at:
				// Inside a token, to its end or the span's.
				e := min(toks[k].end, end)
				piece.Text, piece.Color = s.Text[at-start:e-start], colors[toks[k].tok]
				at = e
			default:
				// Plain, to the next token or the span's end.
				e := end
				if k < len(toks) {
					e = min(toks[k].start, end)
				}
				piece.Text = s.Text[at-start : e-start]
				at = e
			}
			out = append(out, piece)
		}
		off = end
	}
	return out
}

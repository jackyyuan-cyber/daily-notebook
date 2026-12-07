package mcptools

// A small backtracking regular expression engine with JavaScript's syntax and
// semantics (lookahead, lookbehind, backreferences, lazy quantifiers,
// \p{…} classes), so marked's grammar (rules.ts) and the Tiptap tokenizers
// can be ported with their patterns copied verbatim: Go's regexp has no
// lookaround. It works on Go strings; indices are byte offsets.

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type jsRegex struct {
	src       string
	ignore    bool // i
	multiline bool // m
	ncap      int  // capture groups, group 0 included
	names     map[string]int
	root      reNode
	anchored  bool // every alternative starts with ^ (and not multiline)
}

type reNode interface {
	match(st *reState, i int, k func(int) bool) bool
}

type reState struct {
	re   *jsRegex
	s    string
	caps []int
}

// mustRe compiles a JavaScript pattern; flags are those of a regex literal
// (g and u change nothing here: matching is always by code point).
func mustRe(src, flags string) *jsRegex {
	re, err := compileRe(src, flags)
	if err != nil {
		panic(fmt.Sprintf("jsregex %q: %v", src, err))
	}
	return re
}

func compileRe(src, flags string) (*jsRegex, error) {
	re := &jsRegex{src: src, ignore: strings.Contains(flags, "i"), multiline: strings.Contains(flags, "m"), names: map[string]int{}}
	p := &reParser{src: src, re: re, ncap: 1}
	// Named groups may be referenced before they are seen: count first.
	p.prescan()
	node, err := p.parseAlt()
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.src) {
		return nil, fmt.Errorf("unexpected %q at %d", p.src[p.pos], p.pos)
	}
	re.root = node
	re.ncap = p.ncap
	re.anchored = !re.multiline && startsAnchored(node)
	return re, nil
}

func startsAnchored(n reNode) bool {
	switch n := n.(type) {
	case *reAlt:
		for _, a := range n.alts {
			if !startsAnchored(a) {
				return false
			}
		}
		return len(n.alts) > 0
	case *reSeq:
		return len(n.items) > 0 && startsAnchored(n.items[0])
	case *reAssert:
		return n.kind == '^'
	case *reGroup:
		return startsAnchored(n.inner)
	}
	return false
}

// execAt finds the first match starting at or after start; nil when none.
// The result holds byte offsets, two per group, -1 for groups not taking part.
func (re *jsRegex) execAt(s string, start int) []int {
	if start > len(s) {
		return nil
	}
	st := &reState{re: re, s: s, caps: make([]int, re.ncap*2)}
	for i := start; i <= len(s); {
		for j := range st.caps {
			st.caps[j] = -1
		}
		at := i
		if re.root.match(st, i, func(e int) bool { st.caps[0], st.caps[1] = at, e; return true }) {
			return st.caps
		}
		if re.anchored || i == len(s) {
			break
		}
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return nil
}

func (re *jsRegex) exec(s string) []int { return re.execAt(s, 0) }

func (re *jsRegex) test(s string) bool { return re.exec(s) != nil }

// match is exec as strings: m[0] the whole match, "" for a group that did not take part.
func (re *jsRegex) match(s string) []string {
	c := re.exec(s)
	if c == nil {
		return nil
	}
	return capStrings(s, c)
}

func capStrings(s string, c []int) []string {
	out := make([]string, len(c)/2)
	for g := range out {
		if c[2*g] >= 0 {
			out[g] = s[c[2*g]:c[2*g+1]]
		}
	}
	return out
}

// has reports whether group g took part in a match.
func capHas(c []int, g int) bool { return 2*g < len(c) && c[2*g] >= 0 }

// search is String.prototype.search: the byte offset of the first match, -1 for none.
func (re *jsRegex) search(s string) int {
	c := re.exec(s)
	if c == nil {
		return -1
	}
	return c[0]
}

// replaceAll is String.prototype.replace with a global regex and a function.
func (re *jsRegex) replaceAllFunc(s string, fn func(c []int) string) string {
	var b strings.Builder
	last := 0
	for i := 0; i <= len(s); {
		c := re.execAt(s, i)
		if c == nil {
			break
		}
		b.WriteString(s[last:c[0]])
		b.WriteString(fn(c))
		last = c[1]
		if c[1] == c[0] {
			if c[1] >= len(s) {
				break
			}
			_, w := utf8.DecodeRuneInString(s[c[1]:])
			b.WriteString(s[c[1] : c[1]+w])
			last = c[1] + w
			i = last
		} else {
			i = c[1]
		}
	}
	b.WriteString(s[last:])
	return b.String()
}

// replaceAll replaces every match with repl, which may use $1… and $&.
func (re *jsRegex) replaceAll(s, repl string) string {
	return re.replaceAllFunc(s, func(c []int) string { return expandRepl(s, c, repl) })
}

// replaceFirst is replace with a non-global regex.
func (re *jsRegex) replaceFirst(s, repl string) string {
	c := re.exec(s)
	if c == nil {
		return s
	}
	return s[:c[0]] + expandRepl(s, c, repl) + s[c[1]:]
}

func expandRepl(s string, c []int, repl string) string {
	if !strings.Contains(repl, "$") {
		return repl
	}
	var b strings.Builder
	for i := 0; i < len(repl); i++ {
		if repl[i] == '$' && i+1 < len(repl) {
			n := repl[i+1]
			switch {
			case n == '&':
				b.WriteString(s[c[0]:c[1]])
				i++
				continue
			case n == '$':
				b.WriteByte('$')
				i++
				continue
			case n >= '1' && n <= '9':
				g := int(n - '0')
				if g < len(c)/2 {
					if c[2*g] >= 0 {
						b.WriteString(s[c[2*g]:c[2*g+1]])
					}
					i++
					continue
				}
			}
		}
		b.WriteByte(repl[i])
	}
	return b.String()
}

// ---------- Nodes ----------

type reSeq struct{ items []reNode }

func (n *reSeq) match(st *reState, i int, k func(int) bool) bool {
	return n.from(0, st, i, k)
}

func (n *reSeq) from(idx int, st *reState, i int, k func(int) bool) bool {
	if idx == len(n.items) {
		return k(i)
	}
	return n.items[idx].match(st, i, func(j int) bool { return n.from(idx+1, st, j, k) })
}

type reAlt struct{ alts []reNode }

func (n *reAlt) match(st *reState, i int, k func(int) bool) bool {
	for _, a := range n.alts {
		if a.match(st, i, k) {
			return true
		}
	}
	return false
}

// reChar matches one code point by a predicate.
type reChar struct{ ok func(r rune) bool }

func (n *reChar) match(st *reState, i int, k func(int) bool) bool {
	if i >= len(st.s) {
		return false
	}
	r, w := utf8.DecodeRuneInString(st.s[i:])
	if !n.ok(r) {
		return false
	}
	return k(i + w)
}

// reLit matches a literal run (case-insensitively under i).
type reLit struct{ s string }

func (n *reLit) match(st *reState, i int, k func(int) bool) bool {
	if !st.re.ignore {
		if !strings.HasPrefix(st.s[i:], n.s) {
			return false
		}
		return k(i + len(n.s))
	}
	j := i
	for _, r := range n.s {
		if j >= len(st.s) {
			return false
		}
		c, w := utf8.DecodeRuneInString(st.s[j:])
		if !foldEq(c, r) {
			return false
		}
		j += w
	}
	return k(j)
}

func foldEq(a, b rune) bool {
	if a == b {
		return true
	}
	return unicode.ToLower(a) == unicode.ToLower(b) || unicode.ToUpper(a) == unicode.ToUpper(b)
}

type reGroup struct {
	inner reNode
	index int // 0 for a non-capturing group
}

func (n *reGroup) match(st *reState, i int, k func(int) bool) bool {
	if n.index == 0 {
		return n.inner.match(st, i, k)
	}
	os, oe := st.caps[2*n.index], st.caps[2*n.index+1]
	if n.inner.match(st, i, func(j int) bool {
		ps, pe := st.caps[2*n.index], st.caps[2*n.index+1]
		st.caps[2*n.index], st.caps[2*n.index+1] = i, j
		if k(j) {
			return true
		}
		st.caps[2*n.index], st.caps[2*n.index+1] = ps, pe
		return false
	}) {
		return true
	}
	st.caps[2*n.index], st.caps[2*n.index+1] = os, oe
	return false
}

type reRepeat struct {
	inner    reNode
	min, max int // max -1: unbounded
	lazy     bool
	groups   []int // capture groups inside, reset each iteration as JS does
}

func (n *reRepeat) match(st *reState, i int, k func(int) bool) bool {
	return n.rep(st, 0, i, k)
}

func (n *reRepeat) rep(st *reState, count, i int, k func(int) bool) bool {
	more := func() bool {
		if n.max >= 0 && count >= n.max {
			return false
		}
		var saved []int
		if len(n.groups) > 0 {
			saved = make([]int, 0, 2*len(n.groups))
			for _, g := range n.groups {
				saved = append(saved, st.caps[2*g], st.caps[2*g+1])
				st.caps[2*g], st.caps[2*g+1] = -1, -1
			}
		}
		ok := n.inner.match(st, i, func(j int) bool {
			if j == i && count >= n.min {
				return false // an empty iteration ends the loop
			}
			return n.rep(st, count+1, j, k)
		})
		if !ok && saved != nil {
			for x, g := range n.groups {
				st.caps[2*g], st.caps[2*g+1] = saved[2*x], saved[2*x+1]
			}
		}
		return ok
	}
	if n.lazy {
		if count >= n.min && k(i) {
			return true
		}
		return more()
	}
	if more() {
		return true
	}
	return count >= n.min && k(i)
}

type reLook struct {
	inner  reNode
	ahead  bool
	negate bool
	width  int // for lookbehind: fixed width in code points, -1 when not fixed
}

func (n *reLook) match(st *reState, i int, k func(int) bool) bool {
	saved := append([]int(nil), st.caps...)
	matched := false
	if n.ahead {
		matched = n.inner.match(st, i, func(int) bool { return true })
	} else {
		starts := []int{}
		if n.width >= 0 {
			j := i
			ok := true
			for c := 0; c < n.width; c++ {
				if j <= 0 {
					ok = false
					break
				}
				_, w := utf8.DecodeLastRuneInString(st.s[:j])
				j -= w
			}
			if ok {
				starts = append(starts, j)
			}
		} else {
			for j := i; ; {
				starts = append(starts, j)
				if j == 0 {
					break
				}
				_, w := utf8.DecodeLastRuneInString(st.s[:j])
				j -= w
			}
		}
		for _, j := range starts {
			if n.inner.match(st, j, func(e int) bool { return e == i }) {
				matched = true
				break
			}
		}
	}
	if matched == n.negate {
		copy(st.caps, saved)
		return false
	}
	if n.negate {
		copy(st.caps, saved)
	}
	if k(i) {
		return true
	}
	copy(st.caps, saved)
	return false
}

type reAssert struct{ kind byte } // ^ $ b B

func isLineTerm(r rune) bool { return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 }

func isWordRune(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func (n *reAssert) match(st *reState, i int, k func(int) bool) bool {
	s := st.s
	switch n.kind {
	case '^':
		if i == 0 {
			return k(i)
		}
		if st.re.multiline {
			r, _ := utf8.DecodeLastRuneInString(s[:i])
			if isLineTerm(r) {
				return k(i)
			}
		}
		return false
	case '$':
		if i == len(s) {
			return k(i)
		}
		if st.re.multiline {
			r, _ := utf8.DecodeRuneInString(s[i:])
			if isLineTerm(r) {
				return k(i)
			}
		}
		return false
	default:
		a, b := false, false
		if i > 0 {
			r, _ := utf8.DecodeLastRuneInString(s[:i])
			a = isWordRune(r)
		}
		if i < len(s) {
			r, _ := utf8.DecodeRuneInString(s[i:])
			b = isWordRune(r)
		}
		if (a != b) == (n.kind == 'b') {
			return k(i)
		}
		return false
	}
}

type reBackref struct {
	index int
	name  string
}

func (n *reBackref) match(st *reState, i int, k func(int) bool) bool {
	g := n.index
	if n.name != "" {
		g = st.re.names[n.name]
	}
	s, e := st.caps[2*g], st.caps[2*g+1]
	if s < 0 {
		return k(i) // an unset group matches the empty string
	}
	return (&reLit{s: st.s[s:e]}).match(st, i, k)
}

// ---------- Parser ----------

type reParser struct {
	src  string
	pos  int
	re   *jsRegex
	ncap int
	// groups opened so far, for the repeat's capture reset
	open []int
}

func (p *reParser) prescan() {
	n := 1
	for i := 0; i < len(p.src); i++ {
		switch p.src[i] {
		case '\\':
			i++
		case '[':
			for i++; i < len(p.src) && p.src[i] != ']'; i++ {
				if p.src[i] == '\\' {
					i++
				}
			}
		case '(':
			if i+1 < len(p.src) && p.src[i+1] == '?' {
				if strings.HasPrefix(p.src[i:], "(?<") && i+3 < len(p.src) && p.src[i+3] != '=' && p.src[i+3] != '!' {
					end := strings.IndexByte(p.src[i:], '>')
					p.re.names[p.src[i+3:i+end]] = n
					n++
				}
			} else {
				n++
			}
		}
	}
}

func (p *reParser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *reParser) parseAlt() (reNode, error) {
	var alts []reNode
	for {
		seq, err := p.parseSeq()
		if err != nil {
			return nil, err
		}
		alts = append(alts, seq)
		if p.peek() != '|' {
			break
		}
		p.pos++
	}
	if len(alts) == 1 {
		return alts[0], nil
	}
	return &reAlt{alts: alts}, nil
}

func (p *reParser) parseSeq() (reNode, error) {
	seq := &reSeq{}
	for p.pos < len(p.src) && p.peek() != '|' && p.peek() != ')' {
		firstGroup := p.ncap
		atom, err := p.parseAtom()
		if err != nil {
			return nil, err
		}
		if atom == nil {
			continue
		}
		atom, err = p.parseQuant(atom, firstGroup)
		if err != nil {
			return nil, err
		}
		// Merge adjacent literals.
		if l, ok := atom.(*reLit); ok && len(seq.items) > 0 {
			if prev, ok := seq.items[len(seq.items)-1].(*reLit); ok {
				prev.s += l.s
				continue
			}
		}
		seq.items = append(seq.items, atom)
	}
	return seq, nil
}

func (p *reParser) parseQuant(atom reNode, firstGroup int) (reNode, error) {
	min, max := -1, -1
	switch p.peek() {
	case '*':
		min, max = 0, -1
		p.pos++
	case '+':
		min, max = 1, -1
		p.pos++
	case '?':
		min, max = 0, 1
		p.pos++
	case '{':
		end := strings.IndexByte(p.src[p.pos:], '}')
		if end < 0 {
			return atom, nil
		}
		body := p.src[p.pos+1 : p.pos+end]
		lo, hi, ok := parseBraces(body)
		if !ok {
			return atom, nil // a literal brace
		}
		min, max = lo, hi
		p.pos += end + 1
	default:
		return atom, nil
	}
	lazy := false
	if p.peek() == '?' {
		lazy = true
		p.pos++
	}
	// A literal run quantifies only its last character.
	if l, ok := atom.(*reLit); ok {
		_, w := utf8.DecodeLastRuneInString(l.s)
		if len(l.s) > w {
			head := &reLit{s: l.s[:len(l.s)-w]}
			tail := &reLit{s: l.s[len(l.s)-w:]}
			return &reSeq{items: []reNode{head, &reRepeat{inner: tail, min: min, max: max, lazy: lazy}}}, nil
		}
	}
	var groups []int
	for g := firstGroup; g < p.ncap; g++ {
		groups = append(groups, g)
	}
	return &reRepeat{inner: atom, min: min, max: max, lazy: lazy, groups: groups}, nil
}

func parseBraces(body string) (int, int, bool) {
	if body == "" {
		return 0, 0, false
	}
	parts := strings.SplitN(body, ",", 2)
	lo, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, 0, false
	}
	if len(parts) == 1 {
		return lo, lo, true
	}
	if parts[1] == "" {
		return lo, -1, true
	}
	hi, err := strconv.Atoi(parts[1])
	if err != nil {
		return 0, 0, false
	}
	return lo, hi, true
}

func (p *reParser) parseAtom() (reNode, error) {
	c := p.src[p.pos]
	switch c {
	case '^':
		p.pos++
		return &reAssert{kind: '^'}, nil
	case '$':
		p.pos++
		return &reAssert{kind: '$'}, nil
	case '.':
		p.pos++
		return &reChar{ok: func(r rune) bool { return !isLineTerm(r) }}, nil
	case '(':
		return p.parseGroup()
	case '[':
		return p.parseClass()
	case '\\':
		return p.parseEscape()
	}
	r, w := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += w
	return p.lit(r), nil
}

func (p *reParser) lit(r rune) reNode {
	return &reLit{s: string(r)}
}

func (p *reParser) parseGroup() (reNode, error) {
	p.pos++ // (
	kind := "cap"
	name := ""
	if strings.HasPrefix(p.src[p.pos:], "?:") {
		kind = "nc"
		p.pos += 2
	} else if strings.HasPrefix(p.src[p.pos:], "?=") {
		kind = "la"
		p.pos += 2
	} else if strings.HasPrefix(p.src[p.pos:], "?!") {
		kind = "nla"
		p.pos += 2
	} else if strings.HasPrefix(p.src[p.pos:], "?<=") {
		kind = "lb"
		p.pos += 3
	} else if strings.HasPrefix(p.src[p.pos:], "?<!") {
		kind = "nlb"
		p.pos += 3
	} else if strings.HasPrefix(p.src[p.pos:], "?<") {
		end := strings.IndexByte(p.src[p.pos:], '>')
		name = p.src[p.pos+2 : p.pos+end]
		p.pos += end + 1
	}
	index := 0
	if kind == "cap" {
		index = p.ncap
		p.ncap++
		_ = name
	}
	inner, err := p.parseAlt()
	if err != nil {
		return nil, err
	}
	if p.peek() != ')' {
		return nil, fmt.Errorf("missing ) at %d", p.pos)
	}
	p.pos++
	switch kind {
	case "la":
		return &reLook{inner: inner, ahead: true}, nil
	case "nla":
		return &reLook{inner: inner, ahead: true, negate: true}, nil
	case "lb", "nlb":
		return &reLook{inner: inner, negate: kind == "nlb", width: fixedWidth(inner)}, nil
	}
	return &reGroup{inner: inner, index: index}, nil
}

// fixedWidth is how many code points a node always matches, -1 if it varies.
func fixedWidth(n reNode) int {
	switch n := n.(type) {
	case *reLit:
		return utf8.RuneCountInString(n.s)
	case *reChar:
		return 1
	case *reAssert, *reLook:
		return 0
	case *reGroup:
		return fixedWidth(n.inner)
	case *reSeq:
		t := 0
		for _, it := range n.items {
			w := fixedWidth(it)
			if w < 0 {
				return -1
			}
			t += w
		}
		return t
	case *reAlt:
		w := -2
		for _, a := range n.alts {
			x := fixedWidth(a)
			if x < 0 || (w != -2 && x != w) {
				return -1
			}
			w = x
		}
		if w < 0 {
			return -1
		}
		return w
	case *reRepeat:
		if n.min == n.max {
			w := fixedWidth(n.inner)
			if w < 0 {
				return -1
			}
			return w * n.min
		}
	}
	return -1
}

var jsSpaceTable = []rune{'\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff}

// isJSSpace is JavaScript's \s.
func isJSSpace(r rune) bool {
	if r >= 0x2000 && r <= 0x200a {
		return true
	}
	for _, s := range jsSpaceTable {
		if r == s {
			return true
		}
	}
	return false
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

type classItem func(r rune) bool

// escapeClass is a class escape (\d \w \s \p{…} and their negations), or nil.
func (p *reParser) escapeClass(c byte) (classItem, error) {
	switch c {
	case 'd':
		return isDigit, nil
	case 'D':
		return func(r rune) bool { return !isDigit(r) }, nil
	case 'w':
		return isWordRune, nil
	case 'W':
		return func(r rune) bool { return !isWordRune(r) }, nil
	case 's':
		return isJSSpace, nil
	case 'S':
		return func(r rune) bool { return !isJSSpace(r) }, nil
	case 'p', 'P':
		if p.peek() != '{' {
			return nil, fmt.Errorf("bad \\p")
		}
		end := strings.IndexByte(p.src[p.pos:], '}')
		name := p.src[p.pos+1 : p.pos+end]
		p.pos += end + 1
		var tab *unicode.RangeTable
		switch name {
		case "P":
			tab = unicode.P
		case "S":
			tab = unicode.S
		case "L":
			tab = unicode.L
		case "N":
			tab = unicode.N
		default:
			return nil, fmt.Errorf("unsupported \\p{%s}", name)
		}
		if c == 'P' {
			return func(r rune) bool { return !unicode.Is(tab, r) }, nil
		}
		return func(r rune) bool { return unicode.Is(tab, r) }, nil
	}
	return nil, nil
}

// escapeRune is a single-character escape's code point.
func (p *reParser) escapeRune(c byte) rune {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case 'v':
		return '\v'
	case 'f':
		return '\f'
	case '0':
		return 0
	case 'x':
		v, _ := strconv.ParseUint(p.src[p.pos:p.pos+2], 16, 32)
		p.pos += 2
		return rune(v)
	case 'u':
		if p.peek() == '{' {
			end := strings.IndexByte(p.src[p.pos:], '}')
			v, _ := strconv.ParseUint(p.src[p.pos+1:p.pos+end], 16, 32)
			p.pos += end + 1
			return rune(v)
		}
		v, _ := strconv.ParseUint(p.src[p.pos:p.pos+4], 16, 32)
		p.pos += 4
		return rune(v)
	}
	r, w := utf8.DecodeRuneInString(p.src[p.pos-1:])
	p.pos += w - 1
	return r
}

func (p *reParser) parseEscape() (reNode, error) {
	p.pos++ // backslash
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 'b':
		return &reAssert{kind: 'b'}, nil
	case 'B':
		return &reAssert{kind: 'B'}, nil
	case 'k':
		end := strings.IndexByte(p.src[p.pos:], '>')
		name := p.src[p.pos+1 : p.pos+end]
		p.pos += end + 1
		return &reBackref{name: name}, nil
	}
	if c >= '1' && c <= '9' {
		n := int(c - '0')
		for p.pos < len(p.src) && isDigit(rune(p.src[p.pos])) {
			n = n*10 + int(p.src[p.pos]-'0')
			p.pos++
		}
		return &reBackref{index: n}, nil
	}
	cls, err := p.escapeClass(c)
	if err != nil {
		return nil, err
	}
	if cls != nil {
		return &reChar{ok: cls}, nil
	}
	return p.lit(p.escapeRune(c)), nil
}

func (p *reParser) parseClass() (reNode, error) {
	p.pos++ // [
	negate := false
	if p.peek() == '^' {
		negate = true
		p.pos++
	}
	var items []classItem
	var singles []rune
	type rng struct{ lo, hi rune }
	var ranges []rng
	first := true
	for {
		if p.pos >= len(p.src) {
			return nil, fmt.Errorf("unterminated class")
		}
		c := p.src[p.pos]
		if c == ']' && !(first && false) {
			p.pos++
			break
		}
		first = false
		var lo rune
		isChar := true
		if c == '\\' {
			p.pos++
			e := p.src[p.pos]
			p.pos++
			if e == 'b' {
				lo = '\b'
			} else {
				cls, err := p.escapeClass(e)
				if err != nil {
					return nil, err
				}
				if cls != nil {
					items = append(items, cls)
					isChar = false
				} else {
					lo = p.escapeRune(e)
				}
			}
		} else {
			r, w := utf8.DecodeRuneInString(p.src[p.pos:])
			p.pos += w
			lo = r
		}
		if !isChar {
			continue
		}
		// A range?
		if p.peek() == '-' && p.pos+1 < len(p.src) && p.src[p.pos+1] != ']' {
			p.pos++
			var hi rune
			if p.src[p.pos] == '\\' {
				p.pos++
				e := p.src[p.pos]
				p.pos++
				hi = p.escapeRune(e)
			} else {
				r, w := utf8.DecodeRuneInString(p.src[p.pos:])
				p.pos += w
				hi = r
			}
			ranges = append(ranges, rng{lo, hi})
			continue
		}
		singles = append(singles, lo)
	}
	ignore := p.re.ignore
	in := func(r rune) bool {
		for _, s := range singles {
			if r == s {
				return true
			}
		}
		for _, g := range ranges {
			if r >= g.lo && r <= g.hi {
				return true
			}
		}
		for _, it := range items {
			if it(r) {
				return true
			}
		}
		return false
	}
	ok := in
	if ignore {
		ok = func(r rune) bool {
			return in(r) || in(unicode.ToLower(r)) || in(unicode.ToUpper(r))
		}
	}
	if negate {
		inner := ok
		ok = func(r rune) bool { return !inner(r) }
	}
	return &reChar{ok: ok}, nil
}

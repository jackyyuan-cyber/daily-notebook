package gui

import (
	"strings"
	"unicode"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo/ui"
)

// Typesetting the native editor does over richtext's, for long writing as
// an article saved through MCP is: room around blocks of code, Chinese in
// italics standing upright, and prose quoted in a block of code left plain.

// paraKind is what a paragraph of the text is, for the room around it.
type paraKind uint8

const (
	paraBody paraKind = iota
	paraCode
	paraHeading
)

// paraKinds are the kinds of the text's paragraphs, read for its version.
func (nd *nativeDoc) paraKinds() []paraKind {
	if v := nd.rt.Version(); v != nd.kindsAt || nd.kinds == nil {
		kinds := nd.kinds[:0]
		for _, p := range nd.rt.Text().Paragraphs() {
			k := paraBody
			switch {
			case p.Style.Heading > 0:
				k = paraHeading
			case p.Style.CodeBlock:
				if _, carried := richdoc.Carried(p); !carried {
					k = paraCode
				}
			}
			kinds = append(kinds, k)
		}
		nd.kinds, nd.kindsAt = kinds, v
	}
	return nd.kinds
}

// codeRoom is the room between a block of code and what is above or below
// it, as the page's .code-block margin of 0.8em.
const codeRoom = 0.8 * FsLg

// blockSpace is EditorOptions.Space: a block of code sits apart from the
// text around it, as the page's does, not against it. A heading below one
// keeps its own room.
func (nd *nativeDoc) blockSpace(i int) float32 {
	k := nd.paraKinds()
	if i <= 0 || i >= len(k) || k[i] == paraHeading {
		return 0
	}
	if (k[i] == paraCode) != (k[i-1] == paraCode) {
		return codeRoom
	}
	return 0
}

// hasHan reports whether s holds Chinese characters.
func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// uprightHan sets the italic spans holding Chinese upright, in color c:
// Chinese has no italics, and the system's slanting of its characters
// reads as a mistake. A caption or an aside so set stays apart by its
// quieter color, as the quotation's text does.
func uprightHan(spans []ui.Span, c ui.Color) []ui.Span {
	var out []ui.Span
	for i, s := range spans {
		if !s.Italic || !hasHan(s.Text) {
			continue
		}
		if out == nil {
			out = append([]ui.Span(nil), spans...)
		}
		out[i].Italic = false
		if s.Color.A == 0 {
			out[i].Color = c
		}
	}
	if out == nil {
		return spans
	}
	return out
}

// proseLine reports whether a line of a block of code of no language is
// prose quoted there, as a prompt is: Chinese, and none of code's
// punctuation or a comment's start. It is left uncolored, its numbers and
// words not taken for code's.
func proseLine(spans []ui.Span) bool {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.Text)
	}
	line := strings.TrimSpace(b.String())
	if !hasHan(line) || strings.ContainsAny(line, "{};=") {
		return false
	}
	for _, start := range []string{"//", "#", "--", "/*", "<!--"} {
		if strings.HasPrefix(line, start) {
			return false
		}
	}
	return true
}

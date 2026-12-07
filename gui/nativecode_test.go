package gui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// tokens writes a line's tokens as kind:text, for the tests.
func tokens(line, lang string) string {
	names := []string{"", "comment", "keyword", "string", "number", "title", "type"}
	var out []string
	for _, r := range highlightLine(line, langOf(lang)) {
		out = append(out, names[r.tok]+":"+line[r.start:r.end])
	}
	return strings.Join(out, " ")
}

func TestHighlightLine(t *testing.T) {
	for _, c := range []struct{ lang, line, want string }{
		{"go", `func main() { x := len("hi") + 0x1F // 注释`, `keyword:func title:main keyword:len string:"hi" number:0x1F comment:// 注释`},
		{"go", "var s string = `raw`", "keyword:var type:string string:`raw`"},
		{"go", `r := '中' + '\n'`, `string:'中' string:'\n'`},
		{"python", `def f(n): return None  # 说明`, `keyword:def title:f keyword:return keyword:None comment:# 说明`},
		{"typescript", `const a: number = await load('x', 1.5e-3)`, `keyword:const type:number keyword:await title:load string:'x' number:1.5e-3`},
		{"sql", `SELECT id FROM notes WHERE kind = 'note' -- 只要笔记`, `keyword:SELECT keyword:FROM keyword:WHERE string:'note' comment:-- 只要笔记`},
		{"bash", `echo "$HOME" $PATH # done`, `keyword:echo string:"$HOME" number:$PATH comment:# done`},
		{"json", `{"name": "x", "n": 2, "ok": true}`, `type:"name" string:"x" type:"n" number:2 type:"ok" keyword:true`},
		{"rust", `fn id<'a>(x: &'a str) -> &'a str { x }`, `keyword:fn title:id type:str type:str`},
		{"", `#include <stdio.h>`, ``},
		{"", `# a comment`, `comment:# a comment`},
		{"css", `.a { color: red; /* 红 */ margin: 12px }`, `type:color comment:/* 红 */ type:margin number:12px`},
	} {
		if got := tokens(c.line, c.lang); got != c.want {
			t.Errorf("%s %q:\n got %s\nwant %s", c.lang, c.line, got, c.want)
		}
	}
}

// TestCodeSpans: a line split across spans is colored across them, each
// piece keeping its span's font.
func TestCodeSpans(t *testing.T) {
	colors := [7]ui.Color{tokKeyword: ui.Hex("#ff0000"), tokString: ui.Hex("#00ff00")}
	spans := []ui.Span{{Text: "ret", Font: "A"}, {Text: `urn "x"`, Font: "B"}}
	var got []string
	for _, s := range codeSpans(spans, "go", colors) {
		got = append(got, fmt.Sprintf("%s|%s|%v", s.Text, s.Font, s.Color == colors[tokKeyword] || s.Color == colors[tokString]))
	}
	want := []string{"ret|A|true", "urn|B|true", " |B|false", `"x"|B|true`}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("spans %q", got)
	}
}

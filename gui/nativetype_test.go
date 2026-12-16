package gui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestProseLine(t *testing.T) {
	span := func(s string) []ui.Span { return []ui.Span{{Text: s}} }
	for s, want := range map[string]bool{
		"结账页面在廉价安卓机上用起来发卡，跑 10 遍。":    true,
		"/goal 没有任何角色能光靠按住上方向键就赢下竞速赛": true,
		"const n = 10 // 十次":        false,
		"// 计算总和":                   false,
		"for i := 0; i < 10; i++ {": false,
		"plain english 10 times":    false,
	} {
		if got := proseLine(span(s)); got != want {
			t.Errorf("proseLine(%q) = %v", s, got)
		}
	}
}

func TestUprightHan(t *testing.T) {
	gray := ui.RGB(1, 2, 3)
	spans := []ui.Span{{Text: "图注：", Italic: true}, {Text: "English", Italic: true}, {Text: "正文"}}
	out := uprightHan(spans, gray)
	if out[0].Italic || out[0].Color != gray {
		t.Errorf("Chinese in italics: %+v", out[0])
	}
	if !out[1].Italic || out[2].Italic || out[2].Color == gray {
		t.Errorf("others changed: %+v", out[1:])
	}
	if !spans[0].Italic {
		t.Error("the spans given were changed")
	}
}

func TestClock(t *testing.T) {
	for d, want := range map[time.Duration]string{0: "0:00", 46 * time.Second: "0:46", 65 * time.Second: "1:05", 3725 * time.Second: "1:02:05"} {
		if got := clock(d); got != want {
			t.Errorf("clock(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestVideoSize(t *testing.T) {
	if w, h := videoSize(624, 720.0/1694); w != 624 || h < 265 || h > 266 {
		t.Errorf("landscape: %v×%v", w, h)
	}
	if w, h := videoSize(624, 16.0/9); h != nativeVideoMaxH || w > 316 || w < 314 {
		t.Errorf("portrait: %v×%v", w, h)
	}
}

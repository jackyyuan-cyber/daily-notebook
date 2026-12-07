package gui

import (
	"strings"
	"testing"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/ui"
)

func TestCaptureToJournal(t *testing.T) {
	a := newTestApp(t, LayoutConsole, "light")
	at := time.Date(2026, 12, 6, 9, 5, 0, 0, time.Local)
	// The day's entry has text and a trailing empty line, which the thought replaces.
	id, err := a.Store.EnsureJournal("2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"早上"}]},{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"买菜"}]}]}]},{"type":"paragraph"}]}`
	if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "早上\n买菜", Tags: []string{"旧"}, OpenTasks: []string{"买菜"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.captureAt("想到 #灵感 和 #123 的事\n\n第二行 <b>", at); err != nil {
		t.Fatal(err)
	}
	n, err := a.Store.GetNote(id)
	if err != nil || n == nil {
		t.Fatal(err)
	}
	want := `{"content":[{"content":[{"text":"早上","type":"text"}],"type":"paragraph"},{"content":[{"attrs":{"checked":false},"content":[{"content":[{"text":"买菜","type":"text"}],"type":"paragraph"}],"type":"taskItem"}],"type":"taskList"},` +
		`{"content":[{"text":"09:05 想到 #灵感 和 #123 的事","type":"text"}],"type":"paragraph"},{"type":"paragraph"},{"content":[{"text":"第二行 <b>","type":"text"}],"type":"paragraph"}],"type":"doc"}`
	if n.Content != want {
		t.Errorf("content\n got %s\nwant %s", n.Content, want)
	}
	if n.Plain != "早上\n买菜\n09:05 想到 #灵感 和 #123 的事\n第二行 <b>" {
		t.Errorf("plain %q", n.Plain)
	}
	if n.Tags != "旧 灵感" {
		t.Errorf("tags %q", n.Tags)
	}
	if !strings.Contains(n.OpenTasks, "买菜") {
		t.Errorf("open tasks lost: %q", n.OpenTasks)
	}

	// A day without an entry gets one.
	if err := a.captureAt("hello", at.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	j, _ := a.Store.FindJournal("2026-12-07")
	if j == nil || j.Content != `{"content":[{"content":[{"text":"09:05 hello","type":"text"}],"type":"paragraph"}],"type":"doc"}` {
		t.Errorf("new day: %+v", j)
	}
	// Empty text writes nothing.
	if err := a.CaptureToJournal("  \n "); err != nil {
		t.Fatal(err)
	}
}

func TestQuickTags(t *testing.T) {
	got := quickTags("#a b#c #d，#1234 #e.f　#全角")
	if strings.Join(got, ",") != "a,d,e,全角" {
		t.Errorf("tags %q", got)
	}
}

func TestQuickView(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		a := newTestApp(t, LayoutConsole, theme)
		hidden := 0
		view := QuickView(a, func() { hidden++ })
		tt := ui.NewTesterWith(view, 560, 168, ui.TesterOptions{Dark: theme == "dark"})
		tt.Frame()
		if !tt.HasText("记到日记") || !tt.HasText("今天") {
			t.Fatalf("texts %q", tt.Texts())
		}
		snapshot(t, tt, "quick-"+theme+"-empty")
		tt.Type("记一下想法")
		tt.Frame()
		if a.Prefs.QuickDraft != "记一下想法" {
			t.Fatalf("draft %q", a.Prefs.QuickDraft)
		}
		snapshot(t, tt, "quick-"+theme)
		// Escape puts it away with the draft kept.
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if hidden != 1 || a.Prefs.QuickDraft != "记一下想法" {
			t.Fatalf("esc: hidden %d, draft %q", hidden, a.Prefs.QuickDraft)
		}
		// Shift+Enter breaks the line; Enter writes it down.
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("第二行")
		tt.Key(0, ui.KeyEnter)
		tt.Frame()
		if hidden != 2 || a.Prefs.QuickDraft != "" {
			t.Fatalf("enter: hidden %d, draft %q", hidden, a.Prefs.QuickDraft)
		}
		n, _ := a.Store.FindJournal(today())
		if n == nil || !strings.Contains(n.Plain, "记一下想法\n第二行") {
			t.Fatalf("journal %+v", n)
		}
	}
}

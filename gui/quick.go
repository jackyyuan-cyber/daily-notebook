package gui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Quick capture (src/features/journal/QuickCapture.tsx and quick.ts): the
// floating panel a global shortcut brings up over any app, one box whose
// text lands at the end of today's journal, each thought led by the time it
// was written. The panel is a window of its own (quick.go in package main);
// this is its view and what it does with the text.

// QuickView is the quick capture panel's view. Enter writes the thought down
// and puts the panel away (hide), Shift+Enter breaks the line, Escape puts
// it away; a draft put away is there next time (Prefs.QuickDraft).
func QuickView(a *App, hide func()) func(c *ui.Context) {
	q := &quickPanel{}
	return func(c *ui.Context) {
		dark := c.Theme().Dark
		switch a.Prefs.Theme {
		case "light":
			dark = false
		case "dark":
			dark = true
		}
		// A palette of its own: the main window's (App.P) is per frame of that window.
		p := NewPalette(dark, a.Prefs.Accent, LayoutConsole)
		c.SetTheme(p.Theme(c.Theme()))
		for _, msg := range q.toasts {
			c.Toast(msg)
		}
		q.toasts = nil

		submit := func(text string) bool {
			if strings.TrimSpace(text) == "" {
				return false
			}
			if err := a.SubmitQuick(text); err != nil {
				q.toasts = append(q.toasts, "没有记下："+err.Error())
				return false
			}
			if hide != nil {
				hide()
			}
			return true
		}

		ui.Column(c).Fill().Background(p.Surface).Padding(12, 16).AlignItems(ui.Stretch).DragWindow().Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
				Txt(c, "记到日记", FsSm, p.Text3)
				Txt(c, store.FriendlyDate(today()), FsSm, p.Accent)
			})
			in := ui.TextAreaBase(c.Key("quick-input"), &a.Prefs.QuickDraft).Grow(1).MinHeight(0).Margin(8, 0, 0, 0).
				FontSize(FsLg).LineHeight(1.6).TextColor(p.Text).CaretColor(p.Accent).
				Placeholder("写点什么").PlaceholderColor(p.Text4).Label("记到日记").
				Tooltip("↵ 记下　⇧↵ 换行　esc 收起")
			in.OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEnter && k.Mods == 0:
					if submit(k.Text()) {
						k.SetText("")
					}
					return true
				case k.Key == ui.KeyEscape:
					if hide != nil {
						hide()
					}
					return true
				}
				return false
			})
			// Shown again, the panel puts the caret back in the box.
			active := c.WindowActive()
			if active && !q.active {
				in.Focus()
			}
			q.active = active
		})
		// The draft is saved with the settings, the main window open or not.
		a.persist()
	}
}

type quickPanel struct {
	active bool
	toasts []string
}

// SubmitQuick appends a thought to today's journal. When an editor page
// shows today's journal it goes through that page (QuickNote), which
// appends it to what it holds: written to the store behind its back, the
// page's next save would put back the document without it. Otherwise it is
// written to the store.
func (a *App) SubmitQuick(text string) error {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if page := a.todayJournalPage(); page != nil {
		if err := QuickNote.EmitPage(page, text); err == nil {
			return nil
		}
	}
	// The native editor showing today saves what it holds first, and reads
	// the day again once the thought is written (nativeeditor.go).
	nd := a.nativeDocs()["journal:"+today()]
	if nd != nil {
		a.saveNative(nd)
	}
	err := a.CaptureToJournal(text)
	if nd != nil {
		a.Rev++
	}
	return err
}

// todayJournalPage is the editor page showing today's journal, nil for none.
func (a *App) todayJournalPage() *mygo.Page {
	if a.editors == nil || a.Win == nil {
		return nil
	}
	t := today()
	for _, wv := range []*mygo.WebView{a.editors.main, a.editors.split} {
		if wv == nil {
			continue
		}
		if d, ok := a.editors.told[wv]; ok && d.Kind == "journal" && d.Date == t {
			return wv.Page()
		}
	}
	return nil
}

// CaptureToJournal appends a thought to the end of today's journal in the
// store, creating the day's entry if needed (captureToJournal in quick.ts).
func (a *App) CaptureToJournal(text string) error {
	return a.captureAt(text, time.Now())
}

func (a *App) captureAt(text string, at time.Time) error {
	if strings.TrimSpace(text) == "" || a.Store == nil {
		return nil
	}
	nodes, plain := quickCaptured(text, at)
	id, err := a.Store.EnsureJournal(store.ToISODate(at))
	if err != nil {
		return err
	}
	note, err := a.Store.GetNote(id)
	if err != nil {
		return err
	}
	var content, oldPlain, oldTags, openTasks string
	if note != nil {
		content, oldPlain, oldTags, openTasks = note.Content, note.Plain, note.Tags, note.OpenTasks
	}
	doc := quickParseDoc(content)
	blocks, _ := doc["content"].([]any)
	for len(blocks) > 0 && quickEmptyParagraph(blocks[len(blocks)-1]) {
		blocks = blocks[:len(blocks)-1]
	}
	blocks = append(blocks, nodes...)
	doc["content"] = blocks
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	var plains []string
	if p := strings.TrimSpace(oldPlain); p != "" {
		plains = append(plains, p)
	}
	plains = append(plains, plain)
	tags := strings.Fields(oldTags)
	for _, t := range quickTags(plain) {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	var open []string
	if json.Unmarshal([]byte(openTasks), &open) != nil {
		open = nil
	}
	if tags == nil {
		tags = []string{}
	}
	if open == nil {
		open = []string{}
	}
	if err := a.Store.SaveNoteContent(id, store.NoteContentPatch{
		Content:   strings.TrimSuffix(buf.String(), "\n"),
		Plain:     strings.Join(plains, "\n"),
		Tags:      tags,
		OpenTasks: open,
	}); err != nil {
		return err
	}
	return nil
}

// quickCaptured is the thought as paragraphs, the first led by the time
// (captured.ts), and its plain text.
func quickCaptured(text string, at time.Time) ([]any, string) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	lines[0] = fmt.Sprintf("%02d:%02d %s", at.Hour(), at.Minute(), lines[0])
	var nodes []any
	var plain []string
	for _, l := range lines {
		if l == "" {
			nodes = append(nodes, map[string]any{"type": "paragraph"})
		} else {
			nodes = append(nodes, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": l}}})
		}
		if strings.TrimSpace(l) != "" {
			plain = append(plain, l)
		}
	}
	return nodes, strings.Join(plain, "\n")
}

// quickParseDoc reads a stored document; text that isn't Tiptap's JSON is
// kept as plain lines.
func quickParseDoc(content string) map[string]any {
	if content == "" {
		return map[string]any{"type": "doc", "content": []any{}}
	}
	var doc map[string]any
	d := json.NewDecoder(strings.NewReader(content))
	d.UseNumber()
	if d.Decode(&doc) == nil && doc["type"] == "doc" {
		return doc
	}
	var blocks []any
	for _, l := range strings.Split(content, "\n") {
		if l == "" {
			blocks = append(blocks, map[string]any{"type": "paragraph"})
		} else {
			blocks = append(blocks, map[string]any{"type": "paragraph", "content": []any{map[string]any{"type": "text", "text": l}}})
		}
	}
	return map[string]any{"type": "doc", "content": blocks}
}

func quickEmptyParagraph(n any) bool {
	m, _ := n.(map[string]any)
	if m["type"] != "paragraph" {
		return false
	}
	c, _ := m["content"].([]any)
	return len(c) == 0
}

// quickTagRe is TAG_RE of the editor's tags.ts: #name after a space or the
// start, up to a space or punctuation.
var quickTagRe = regexp.MustCompile(`(?:^|[\s\x{00a0}\x{3000}])#([^\s\x{00a0}\x{3000}#.,，。、;；:：!！?？()（）\[\]【】《》〈〉「」『』"'“”‘’]+)`)

var quickDigits = regexp.MustCompile(`^\d+$`)

// quickTags are the #tags in text; #1234 is an issue number, not a tag.
func quickTags(text string) []string {
	var out []string
	for _, m := range quickTagRe.FindAllStringSubmatch(text, -1) {
		if !quickDigits.MatchString(m[1]) && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

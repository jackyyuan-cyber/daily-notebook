package gui

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The keys of writing in the native editor, as the page has them (keys.ts):
// code keeps its indentation, Tab and ⇧Tab indent it and never take the
// keyboard out of the text, ⌘↩ ticks a task, ↑ on the first line and ⌫ at
// the start go to the title, and Page Up and Page Down turn a screen of the
// page. And what typing needs around the editor's own: formats that end
// where they were typed, Markdown's marks as a Chinese keyboard types them,
// and a page that scrolls under a selection dragged to its edge.

// codeIndent is a level of indentation in code: the page's two spaces.
const codeIndent = "  "

// writingKey is asked about a key before the editor acts on it, after the
// "/" menu: true takes the key.
func (a *App) writingKey(nd *nativeDoc, key ui.Key, mods ui.Modifiers) bool {
	d := nd.rt
	t := d.Text()
	anchor, caret := d.Selection()
	lo, hi := min(anchor, caret), max(anchor, caret)
	st := t.ParagraphStyleAt(lo)
	// A ⌫ after a pause is one pressed for itself: not one of a run, as the
	// key held down to delete a line.
	lone := false
	if key == ui.KeyBackspace {
		now := time.Now()
		lone = now.Sub(nd.backspaceAt) > 500*time.Millisecond
		nd.backspaceAt = now
	}
	switch {
	case key == ui.KeyTab && mods&^ui.Shift == 0:
		switch {
		case st.CodeBlock:
			nd.edited = indentCode(d, mods&ui.Shift != 0) || nd.edited
		case st.List != richtext.NoList:
			return false // the editor's: a level in or out
		}
		// Elsewhere Tab does nothing, and the keyboard stays in the text:
		// ⇧Tab went to the button before it, and the typing after with it.
		return true
	case key == ui.KeyEnter && mods == 0 && fenceChart(nd):
		// ```mermaid: a diagram, whose code opens.
		nd.edited = true
		return true
	case key == ui.KeyEnter && mods == 0 && st.CodeBlock && lo == hi:
		if !codeEnter(d) {
			return false
		}
		nd.edited = true
		return true
	case key == ui.KeyEnter && mods == ui.Cmd:
		if t.ParagraphStyleAt(caret).List != richtext.Tasks {
			return false
		}
		d.ToggleChecked(caret)
		nd.edited = true
		return true
	case key == ui.KeyUp && mods == 0 && !nd.journal && lo == hi && nd.onFirstLine(caret):
		nd.focusTitle, nd.scroll.Y = true, 0
		return true
	case key == ui.KeyBackspace && mods == 0 && !nd.journal && hi == 0:
		// At the very start there is nothing to delete: a paragraph leaves
		// the keyboard to the title, a heading or a list's item is made one
		// first, by the editor. Not the ⌫ held down that just deleted its
		// way here, which would go on through the title.
		if st != (richtext.ParagraphStyle{ID: st.ID}) || !lone {
			return false
		}
		nd.focusTitle, nd.scroll.Y = true, 0
		return true
	case (key == ui.KeyPageDown || key == ui.KeyPageUp) && mods == 0:
		// A screen of the page, less the two lines that tell where one
		// was: the caret stays, as in a Mac's text. The editor, as tall as
		// its text, took the whole text for a screen and went to its end.
		by := max(nd.viewH-2*FsLg*1.7, 40)
		if key == ui.KeyPageUp {
			by = -by
		}
		nd.scroll.Y = max(0, min(nd.scroll.Y+by, nd.scroll.MaxY))
		a.Invalidate()
		return true
	}
	return false
}

// onFirstLine reports whether the caret is on the first line of the text,
// as the editor last showed it.
func (nd *nativeDoc) onFirstLine(caret int) bool {
	if _, end := nd.rt.Text().ParagraphRange(0); caret > end {
		return false
	}
	r, ok := nd.rt.CaretRect()
	boxes := nd.rt.VisibleParagraphs()
	return ok && len(boxes) > 0 && boxes[0].Index == 0 && r.Y < boxes[0].Top+r.H*0.75
}

// codeEnter breaks a line of code at the caret, the new line indented as
// the one it leaves, and a level more after an opening bracket or a colon.
// An empty line, or one with nothing to keep, is left to the editor, whose
// Enter on an empty line leaves the block.
func codeEnter(d *richtext.Document) bool {
	t := d.Text()
	_, caret := d.Selection()
	start, _ := t.ParagraphRange(caret)
	before := t.Slice(start, caret).PlainText()
	indent := before[:len(before)-len(strings.TrimLeft(before, " \t"))]
	if s := strings.TrimRight(before, " \t"); s != "" && strings.ContainsRune("{[(:", rune(s[len(s)-1])) {
		indent += codeIndent
	}
	if indent == "" {
		return false
	}
	d.InsertText("\n" + indent)
	return true
}

// indentCode indents the lines of code the selection touches a level, or
// takes a level away: at a caret, Tab types the level where it is. It
// reports whether the text changed.
func indentCode(d *richtext.Document, out bool) bool {
	t := d.Text()
	anchor, caret := d.Selection()
	lo, hi := min(anchor, caret), max(anchor, caret)
	if !out && lo == hi {
		d.InsertText(codeIndent)
		return true
	}
	// The lines, from the last up, so that those before keep their places;
	// a selection ending at the start of a line doesn't take that line.
	var starts []int
	for at := hi; ; {
		start, _ := t.ParagraphRange(at)
		if (start < hi || lo == hi) && t.ParagraphStyleAt(start).CodeBlock {
			starts = append(starts, start)
		}
		if start <= lo {
			break
		}
		at = start - 1
	}
	changed := false
	d.Edit(func(e *richtext.Edit) {
		for _, start := range starts {
			if !out {
				e.ReplaceString(start, start, codeIndent, richtext.Attributes{})
				changed = true
				continue
			}
			_, end := t.ParagraphRange(start)
			line := t.Slice(start, min(end, start+len(codeIndent))).PlainText()
			lead := 0
			switch {
			case strings.HasPrefix(line, "\t"):
				lead = 1
			default:
				lead = len(line) - len(strings.TrimLeft(line, " "))
			}
			if lead > 0 {
				e.ReplaceString(start, start+lead, "", richtext.Attributes{})
				changed = true
			}
		}
	})
	return changed
}

// typedState is the text as the last frame left it, by which the next
// tells what was typed since.
type typedState struct {
	version       uint64
	n, caret      int
	focused, seen bool
}

// afterTyping looks at what the frame's typing left, once the editor took
// it: the Markdown marks of a Chinese keyboard, and the formats the next
// typing gets at the end of the text. It reports whether it changed the
// text.
func (nd *nativeDoc) afterTyping(focused bool) bool {
	d := nd.rt
	t := d.Text()
	anchor, caret := d.Selection()
	was := nd.typed
	now := typedState{version: d.Version(), n: t.Len(), caret: caret, focused: focused, seen: true}
	if anchor != caret {
		now.caret = -1 // a range: nothing is typed into a caret
	}
	nd.typed = now
	if now == was || !was.seen || now.caret < 0 {
		return false
	}
	// One character typed at the caret: a space after a mark at the start
	// of its paragraph.
	if now.version != was.version && now.n == was.n+1 && now.caret == was.caret+1 && cjkShortcut(d, t, caret) {
		nd.typed.version, nd.typed.n = d.Version(), d.Text().Len()
		_, nd.typed.caret = d.Selection()
		nd.plainEnd()
		return true
	}
	nd.plainEnd()
	return false
}

// plainEnd keeps the formats of a **bold**, *italic*, `code` or
// ~~struck~~ typed at the end of the text from going on in what is typed in
// an empty last paragraph. The editor formats what the marks hold up to the
// end of the text, the end itself included, whose attributes are those
// typing gets in the last paragraph while it is empty: so the first "- ",
// "> " or list left after such a mark, and all that was typed from there
// on, came out bold, italic and struck through. The caret come to an empty
// last paragraph that would type so types plain; ⌘B there afterwards is
// the user's, and stays.
func (nd *nativeDoc) plainEnd() {
	d := nd.rt
	t := d.Text()
	n := t.Len()
	anchor, caret := d.Selection()
	if start, _ := t.ParagraphRange(n); anchor != n || caret != n || start != n {
		return
	}
	end := t.AttributesAt(n)
	if end.Weight == 0 && !end.Italic && !end.Strikethrough && !end.Underline && !end.Code {
		return
	}
	typing := d.TypingAttributes()
	if typing.Weight != end.Weight || typing.Italic != end.Italic || typing.Strikethrough != end.Strikethrough || typing.Underline != end.Underline {
		return // set otherwise since: as the Enter after bold typed with ⌘B
	}
	typing.Weight, typing.Italic, typing.Strikethrough, typing.Underline, typing.Code = 0, false, false, false, false
	d.SetTypingAttributes(typing)
}

// cjkMarks are the marks of blocks as a Chinese input method types them,
// which a space after them at the start of a paragraph makes the block of,
// as the editor does of "> ", "1. " and "[ ] ": the keys are the same, and
// switching to English for each is what the marks are there to save.
var cjkMarks = []struct {
	mark string
	set  func(p *richtext.ParagraphStyle)
}{
	{"》", func(p *richtext.ParagraphStyle) { p.Quote = true }},
	{"【】", func(p *richtext.ParagraphStyle) { p.List, p.Heading, p.Checked = richtext.Tasks, 0, false }},
	{"【 】", func(p *richtext.ParagraphStyle) { p.List, p.Heading, p.Checked = richtext.Tasks, 0, false }},
	{"、", nil}, // after digits: a numbered list
	{"。", nil},
}

// cjkShortcut makes the paragraph the block its first characters, a mark
// and the space just typed at the caret, stand for, and reports whether it
// did. Undo brings back what was typed.
func cjkShortcut(d *richtext.Document, t richtext.Text, caret int) bool {
	start, _ := t.ParagraphRange(caret)
	if caret-start < 2 || caret-start > 6 || t.ParagraphStyleAt(caret).CodeBlock {
		return false
	}
	typed := t.Slice(start, caret).PlainText()
	prefix, ok := strings.CutSuffix(typed, " ")
	if !ok {
		return false
	}
	var set func(p *richtext.ParagraphStyle)
	for _, m := range cjkMarks {
		switch {
		case m.set != nil && prefix == m.mark:
			set = m.set
		case m.set == nil && strings.HasSuffix(prefix, m.mark) && len(prefix) > len(m.mark) && strings.Trim(strings.TrimSuffix(prefix, m.mark), "0123456789") == "":
			set = func(p *richtext.ParagraphStyle) { p.List, p.Heading = richtext.Numbers, 0 }
		}
	}
	if set == nil {
		return false
	}
	n := utf8.RuneCountInString(typed)
	d.Edit(func(e *richtext.Edit) {
		e.ReplaceString(start, start+n, "", richtext.Attributes{})
		e.FormatParagraphs(start, start, set)
		e.Select(start, start)
	})
	return true
}

// dragScroll scrolls the page under a selection dragged to the top or the
// bottom of the pane, faster the further the pointer is past it, as the
// editor scrolls its own text: the page is the app's, and the editor, as
// tall as its text, has no edge to drag to. y is the pointer in the text,
// from its top; shownTop and viewH are what the pane shows of it.
func (a *App) dragScroll(c *ui.Context, nd *nativeDoc, pressed bool, y, shownTop, viewH float32) {
	if !pressed || viewH <= 0 {
		nd.dragFrom, nd.dragging = 0, false
		return
	}
	if !nd.dragging {
		// A press is no drag until it moves: a click near an edge scrolls
		// nothing.
		if nd.dragFrom == 0 {
			nd.dragFrom = y - shownTop + 1
			return
		}
		if d := y - shownTop + 1 - nd.dragFrom; d < 4 && d > -4 {
			return
		}
		nd.dragging = true
	}
	// The pane's last 36 at each end scroll: 18 a second for each point the
	// pointer is into them or past the pane, 1400 at most, by the time since
	// the last frame, so that every display scrolls as fast.
	const edge, fastest = 36, 1400
	now := c.Now()
	dt := now.Sub(nd.dragAt)
	if dt <= 0 || dt > 50*time.Millisecond {
		dt = 16 * time.Millisecond // the first frame at the edge
	}
	nd.dragAt = now
	var by float32
	switch {
	case y < shownTop+edge:
		by = max((y-shownTop-edge)*18, -fastest) * float32(dt.Seconds())
	case y > shownTop+viewH-edge:
		by = min((y-shownTop-viewH+edge)*18, fastest) * float32(dt.Seconds())
	}
	to := max(0, min(nd.scroll.Y+by, nd.scroll.MaxY))
	if to == nd.scroll.Y {
		return
	}
	nd.scroll.Y = to
	c.After(16 * time.Millisecond) // and so on while it is held there
	a.Invalidate()
	// The editor moves the selection's end when the pointer moves, and a
	// pointer held at the edge doesn't: the end follows the page by
	// paragraphs, to the one now under the pointer, until the pointer's
	// next move puts it at the character.
	y += by
	anchor, caret := nd.rt.Selection()
	for _, b := range nd.rt.VisibleParagraphs() {
		if y < b.Top || y >= b.Top+b.Height {
			continue
		}
		if _, end := nd.rt.Text().ParagraphRange(b.Start); by < 0 && end < caret {
			nd.rt.SetSelection(anchor, end)
		} else if by > 0 && b.Start > caret {
			nd.rt.SetSelection(anchor, b.Start)
		}
		break
	}
}

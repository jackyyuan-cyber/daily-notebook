// Package richdoc opens a note's document, the editor's JSON (Tiptap's, a
// ProseMirror document), as text for MyGo's native editor (ui/richtext),
// and writes the text back as the same JSON.
//
// The native text is a sequence of styled paragraphs. What fits it becomes
// paragraphs: body text, headings, lists and tasks (as flat items with an
// indent), quotes and blocks of code, with bold, italic, underline,
// strikethrough, code, highlight and links on runs of text. Every other
// block (pictures, videos, files, tables, sheets, HTML, link cards, rules,
// Mermaid diagrams, and any list or quote holding more than lines of text)
// is carried whole:
// a paragraph holding one attachment whose Data is the block's JSON, written
// back as it came, as the iOS editor keeps the blocks it cannot edit.
//
// A block becomes paragraphs only if they write back as the block itself,
// so a document opened and saved without an edit comes back the same. What
// the text cannot hold of a block (where it starts, next to a block of its
// kind; a code block's language, a numbered list's first number) is kept by
// the ID of its first paragraph, which the editor carries with the text.
package richdoc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Doc is a document opened as native text.
type Doc struct {
	// Text is what the editor edits.
	Text richtext.Text
	// starts are the blocks begun by the paragraphs of these IDs.
	starts map[string]blockStart
	next   int
}

// blockStart is a block's kind and its attributes, as the JSON had them.
type blockStart struct {
	typ   string
	attrs map[string]any
}

// Block is the JSON of a block the text carries whole: the Data of the
// attachment standing for it.
type Block json.RawMessage

// Highlight is the background the editor's highlight mark gives a run of
// text. Any background on a run writes the mark.
var Highlight = ui.RGBA(250, 204, 21, 0.35)

const (
	// lineBreak stands for a line break inside a paragraph (hardBreak).
	lineBreak = "\u2028"
	// object is the character an attachment stands on.
	object = "\uFFFC"
)

// node is a node of the JSON: a block, an inline or a mark.
type node struct {
	Type    string            `json:"type"`
	Attrs   map[string]any    `json:"attrs,omitempty"`
	Content []json.RawMessage `json:"content,omitempty"`
	Marks   []node            `json:"marks,omitempty"`
	Text    string            `json:"text,omitempty"`
}

// Parse opens content, a note's stored body: the editor's JSON, or plain
// text (a line a paragraph), as notes made outside the editor have.
func Parse(content string) *Doc {
	d := &Doc{starts: map[string]blockStart{}}
	var root node
	if strings.TrimSpace(content) == "" {
		d.Text = richtext.TextOf(richtext.Paragraph{})
		return d
	}
	if err := json.Unmarshal([]byte(content), &root); err != nil || root.Type != "doc" {
		var paras []richtext.Paragraph
		for _, line := range strings.Split(content, "\n") {
			paras = append(paras, richtext.Paragraph{Runs: runOf(line)})
		}
		d.Text = richtext.TextOf(paras...)
		return d
	}
	var paras []richtext.Paragraph
	for _, raw := range root.Content {
		paras = append(paras, d.block(raw)...)
	}
	if len(paras) == 0 {
		paras = []richtext.Paragraph{{}}
	}
	d.Text = richtext.TextOf(paras...)
	return d
}

// block is the paragraphs of the top-level block raw: as text where they
// write back as raw, else one carrying it whole.
func (d *Doc) block(raw json.RawMessage) []richtext.Paragraph {
	var n node
	if err := json.Unmarshal(raw, &n); err == nil {
		id := fmt.Sprintf("b%d", d.next+1)
		if paras, ok := decodeBlock(n); ok && len(paras) > 0 {
			paras[0].Style.ID = id
			starts := map[string]blockStart{id: {typ: n.Type, attrs: n.Attrs}}
			back := encodeParas(paras, starts)
			if len(back) == 1 && sameJSON(back[0], raw) {
				d.next++
				d.starts[id] = starts[id]
				return paras
			}
		}
	}
	return []richtext.Paragraph{carried(raw)}
}

// carried is a paragraph holding the block raw whole.
func carried(raw json.RawMessage) richtext.Paragraph {
	var n node
	_ = json.Unmarshal(raw, &n)
	a := &richtext.Attachment{Name: n.Type, Data: Block(bytes.Clone(raw))}
	return richtext.Paragraph{Runs: []richtext.Run{{Text: object, Attributes: richtext.Attributes{Attachment: a}}}}
}

// Carried is the JSON of the block p carries whole, if it is one standing
// for such a block.
func Carried(p richtext.Paragraph) (json.RawMessage, bool) {
	if len(p.Runs) != 1 || p.Runs[0].Attributes.Attachment == nil {
		return nil, false
	}
	b, ok := p.Runs[0].Attributes.Attachment.Data.(Block)
	return json.RawMessage(b), ok
}

// Encode writes t, the document's text as edited, as the editor's JSON.
func (d *Doc) Encode(t richtext.Text) (string, error) {
	var paras []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		paras = append(paras, p)
	}
	blocks := encodeParas(paras, d.starts)
	if len(blocks) == 0 {
		blocks = []json.RawMessage{json.RawMessage(`{"type":"paragraph"}`)}
	}
	var b bytes.Buffer
	b.WriteString(`{"type":"doc","content":[`)
	for i, blk := range blocks {
		if i > 0 {
			b.WriteByte(',')
		}
		// Without spaces, and with HTML unescaped, as JSON.stringify writes.
		if err := json.Compact(&b, blk); err != nil {
			return "", err
		}
	}
	b.WriteString(`]}`)
	return b.String(), nil
}

// ---- JSON to paragraphs

// decodeBlock is the paragraphs of the block n, false if text cannot hold it.
func decodeBlock(n node) ([]richtext.Paragraph, bool) {
	switch n.Type {
	case "paragraph":
		runs, ok := decodeInline(n.Content)
		return []richtext.Paragraph{{Runs: runs}}, ok
	case "heading":
		level, ok := intAttr(n.Attrs, "level", 1)
		if !ok || level < 1 || level > 3 {
			return nil, false
		}
		runs, ok := decodeInline(n.Content)
		return []richtext.Paragraph{{Style: richtext.ParagraphStyle{Heading: level}, Runs: runs}}, ok
	case "codeBlock":
		if IsMermaid(n.Attrs["language"]) {
			return nil, false // a diagram: carried whole, and shown drawn
		}
		var text strings.Builder
		for _, raw := range n.Content {
			var t node
			if json.Unmarshal(raw, &t) != nil || t.Type != "text" || len(t.Marks) > 0 || strings.Contains(t.Text, object) {
				return nil, false
			}
			text.WriteString(t.Text)
		}
		var paras []richtext.Paragraph
		for _, line := range strings.Split(text.String(), "\n") {
			paras = append(paras, richtext.Paragraph{Style: richtext.ParagraphStyle{CodeBlock: true}, Runs: runOf(line)})
		}
		return paras, true
	case "blockquote":
		var paras []richtext.Paragraph
		for _, raw := range n.Content {
			var p node
			if json.Unmarshal(raw, &p) != nil || p.Type != "paragraph" {
				return nil, false
			}
			runs, ok := decodeInline(p.Content)
			if !ok {
				return nil, false
			}
			paras = append(paras, richtext.Paragraph{Style: richtext.ParagraphStyle{Quote: true}, Runs: runs})
		}
		return paras, len(paras) > 0
	case "bulletList", "orderedList", "taskList":
		var paras []richtext.Paragraph
		if !decodeList(n, 0, &paras) {
			return nil, false
		}
		return paras, true
	}
	return nil, false
}

var listKinds = map[string]richtext.ListKind{"bulletList": richtext.Bullets, "orderedList": richtext.Numbers, "taskList": richtext.Tasks}

// decodeList adds the items of the list n at indent to paras: each item a
// paragraph, the lists inside it after it, a level in.
func decodeList(n node, indent int, paras *[]richtext.Paragraph) bool {
	kind := listKinds[n.Type]
	for _, raw := range n.Content {
		var item node
		if json.Unmarshal(raw, &item) != nil || item.Type != itemType(kind) || len(item.Content) == 0 {
			return false
		}
		st := richtext.ParagraphStyle{List: kind, Indent: indent}
		if kind == richtext.Tasks {
			if c, ok := item.Attrs["checked"]; ok && c != nil {
				checked, ok := c.(bool)
				if !ok {
					return false
				}
				st.Checked = checked
			}
		}
		var first node
		if json.Unmarshal(item.Content[0], &first) != nil || first.Type != "paragraph" {
			return false
		}
		runs, ok := decodeInline(first.Content)
		if !ok {
			return false
		}
		*paras = append(*paras, richtext.Paragraph{Style: st, Runs: runs})
		for _, raw := range item.Content[1:] {
			var sub node
			if json.Unmarshal(raw, &sub) != nil || listKinds[sub.Type] == richtext.NoList || !decodeList(sub, indent+1, paras) {
				return false
			}
		}
	}
	return len(n.Content) > 0
}

// decodeInline is the runs of a block's inline content.
func decodeInline(content []json.RawMessage) ([]richtext.Run, bool) {
	var runs []richtext.Run
	for _, raw := range content {
		var t node
		if json.Unmarshal(raw, &t) != nil {
			return nil, false
		}
		var a richtext.Attributes
		for _, m := range t.Marks {
			switch m.Type {
			case "bold":
				a.Weight = 700
			case "italic":
				a.Italic = true
			case "strike":
				a.Strikethrough = true
			case "underline":
				a.Underline = true
			case "code":
				a.Code = true
			case "highlight":
				a.Background = Highlight
			case "link":
				href, _ := m.Attrs["href"].(string)
				if href == "" {
					return nil, false
				}
				a.Link = href
			default:
				return nil, false
			}
		}
		switch t.Type {
		case "text":
			if t.Text == "" || strings.ContainsAny(t.Text, "\n"+lineBreak+object) {
				return nil, false
			}
			runs = append(runs, richtext.Run{Text: t.Text, Attributes: a})
		case "hardBreak":
			runs = append(runs, richtext.Run{Text: lineBreak, Attributes: a})
		default:
			return nil, false
		}
	}
	return runs, true
}

// CodeLanguages is the language of each line of code in t, by paragraph
// from 0, as saving groups the lines into blocks: that of the block its
// first line began when opened, "" for one without, or typed since.
func (d *Doc) CodeLanguages(t richtext.Text) []string {
	var out []string
	lang, inCode := "", false
	for _, p := range t.Paragraphs() {
		code := p.Style.CodeBlock
		if _, carried := Carried(p); carried {
			code = false
		}
		if code {
			start, begins := d.starts[p.Style.ID]
			if !inCode || begins && p.Style.ID != "" {
				lang = ""
				if s, ok := start.attrs["language"].(string); ok && start.typ == "codeBlock" {
					lang = s
				}
			}
		}
		inCode = code
		if code {
			out = append(out, lang)
		} else {
			out = append(out, "")
		}
	}
	return out
}

// ---- paragraphs to JSON

// encodeParas writes paragraphs as blocks, grouping the items of a list,
// the lines of a quote and those of a block of code; a paragraph whose ID
// starts a block starts one there.
func encodeParas(paras []richtext.Paragraph, starts map[string]blockStart) []json.RawMessage {
	var out []json.RawMessage
	for i := 0; i < len(paras); {
		p := paras[i]
		if raw, ok := Carried(p); ok {
			out = append(out, raw)
			i++
			continue
		}
		kind := groupOf(p.Style)
		j := i + 1
		for kind != groupSingle && j < len(paras) && groupOf(paras[j].Style) == kind {
			if _, ok := starts[paras[j].Style.ID]; ok {
				break
			}
			if _, ok := Carried(paras[j]); ok {
				break
			}
			if kind == groupList && paras[j].Style.Indent == 0 && paras[j].Style.List != p.Style.List {
				break
			}
			j++
		}
		out = append(out, encodeGroup(kind, paras[i:j], starts[p.Style.ID])...)
		i = j
	}
	return out
}

type group int

const (
	groupSingle group = iota
	groupList
	groupQuote
	groupCode
)

func groupOf(st richtext.ParagraphStyle) group {
	switch {
	case st.CodeBlock:
		return groupCode
	case st.List != richtext.NoList:
		return groupList
	case st.Quote:
		return groupQuote
	}
	return groupSingle
}

func encodeGroup(kind group, paras []richtext.Paragraph, start blockStart) []json.RawMessage {
	switch kind {
	case groupCode:
		lines := make([]string, len(paras))
		for i, p := range paras {
			lines[i] = strings.ReplaceAll(plain(p.Runs), object, "")
		}
		var lang any
		if start.typ == "codeBlock" {
			lang = start.attrs["language"]
		}
		code := node{Type: "codeBlock", Attrs: map[string]any{"language": lang}}
		if text := strings.Join(lines, "\n"); text != "" {
			code.Content = []json.RawMessage{encode(node{Type: "text", Text: text})}
		}
		return []json.RawMessage{encode(code)}
	case groupQuote:
		q := node{Type: "blockquote"}
		for _, p := range paras {
			q.Content = append(q.Content, encode(paragraph(p.Runs)))
		}
		return []json.RawMessage{encode(q)}
	case groupList:
		var attrs map[string]any
		if start.typ == "orderedList" {
			attrs = start.attrs
		}
		lists, _ := encodeList(paras, attrs)
		return lists
	}
	p := paras[0]
	n := paragraph(p.Runs)
	if h := p.Style.Heading; h > 0 {
		// The editor's headings go to level 3.
		n.Type, n.Attrs = "heading", map[string]any{"level": min(h, 3)}
	}
	return []json.RawMessage{encode(n)}
}

var listTypes = map[richtext.ListKind]string{richtext.Bullets: "bulletList", richtext.Numbers: "orderedList", richtext.Tasks: "taskList"}

// encodeList writes the items of paras from the first, at its indent, as
// lists, the deeper items after an item as lists inside it, and returns
// them with how many paragraphs they took. A list ends where the kind of
// its items changes, and the next begins. firstAttrs are the first list's,
// a numbered list's.
func encodeList(paras []richtext.Paragraph, firstAttrs map[string]any) ([]json.RawMessage, int) {
	level := paras[0].Style.Indent
	var out []json.RawMessage
	i := 0
	for i < len(paras) && paras[i].Style.Indent >= level {
		kind := paras[i].Style.List
		if paras[i].Style.Indent > level {
			// Deeper than the items before it: the first item of this level
			// is empty, the deeper ones inside it.
			kind = paras[0].Style.List
		}
		list := node{Type: listTypes[kind]}
		if kind == richtext.Numbers {
			if len(out) == 0 && firstAttrs != nil {
				list.Attrs = withDefaults("orderedList", firstAttrs)
			} else {
				list.Attrs = withDefaults("orderedList", nil)
			}
		}
		for i < len(paras) && (paras[i].Style.Indent > level || paras[i].Style.Indent == level && paras[i].Style.List == kind) {
			item := node{Type: itemType(kind), Content: []json.RawMessage{encode(node{Type: "paragraph"})}}
			checked := false
			if paras[i].Style.Indent == level {
				item.Content[0] = encode(paragraph(paras[i].Runs))
				checked = paras[i].Style.Checked
				i++
			}
			if kind == richtext.Tasks {
				item.Attrs = map[string]any{"checked": checked}
			}
			if i < len(paras) && paras[i].Style.Indent > level {
				sub, n := encodeList(paras[i:], nil)
				item.Content = append(item.Content, sub...)
				i += n
			}
			list.Content = append(list.Content, encode(item))
		}
		out = append(out, encode(list))
	}
	return out, i
}

func itemType(k richtext.ListKind) string {
	if k == richtext.Tasks {
		return "taskItem"
	}
	return "listItem"
}

// paragraph writes runs as a paragraph's inline content: text with its
// marks, a line break as hardBreak.
func paragraph(runs []richtext.Run) node {
	n := node{Type: "paragraph"}
	var text strings.Builder
	var marks []node
	flush := func() {
		if text.Len() > 0 {
			n.Content = append(n.Content, encode(node{Type: "text", Marks: marks, Text: text.String()}))
			text.Reset()
		}
	}
	for _, r := range runs {
		if m := marksOf(r.Attributes); !reflect.DeepEqual(m, marks) {
			flush()
			marks = m
		}
		for _, part := range strings.SplitAfter(r.Text, lineBreak) {
			s, br := strings.CutSuffix(part, lineBreak)
			// An attachment inside a line has no place in the editor's
			// paragraphs.
			text.WriteString(strings.ReplaceAll(s, object, ""))
			if br {
				flush()
				n.Content = append(n.Content, encode(node{Type: "hardBreak"}))
			}
		}
	}
	flush()
	return n
}

// marksOf is the marks of a run, in the order of the editor's schema.
func marksOf(a richtext.Attributes) []node {
	var m []node
	if a.Link != "" {
		m = append(m, node{Type: "link", Attrs: withDefaults("link", map[string]any{"href": a.Link})})
	}
	if a.Bold() {
		m = append(m, node{Type: "bold"})
	}
	if a.Code {
		m = append(m, node{Type: "code"})
	}
	if a.Italic {
		m = append(m, node{Type: "italic"})
	}
	if a.Strikethrough {
		m = append(m, node{Type: "strike"})
	}
	if a.Underline {
		m = append(m, node{Type: "underline"})
	}
	if a.Background != (ui.Color{}) {
		m = append(m, node{Type: "highlight"})
	}
	return m
}

// ---- JSON helpers

// defaults are the attributes the editor's schema gives the nodes and marks
// written here, in its order (editor/src/components/editor/content.ts).
var defaults = map[string][][2]any{
	"heading":     {{"level", 1.0}},
	"codeBlock":   {{"language", nil}},
	"orderedList": {{"start", 1.0}, {"type", nil}},
	"taskItem":    {{"checked", false}},
	"image":       {{"attachment", nil}, {"src", nil}, {"alt", ""}, {"width", 0.0}, {"height", 0.0}, {"widthPct", nil}},
	"link":        {{"href", nil}, {"target", "_blank"}, {"rel", "noopener noreferrer nofollow"}, {"class", nil}, {"title", nil}},
}

func withDefaults(typ string, attrs map[string]any) map[string]any {
	out := map[string]any{}
	for _, kv := range defaults[typ] {
		out[kv[0].(string)] = kv[1]
	}
	for k, v := range attrs {
		out[k] = v
	}
	return out
}

// encode writes n as the editor does: its keys in ProseMirror's order, its
// attributes in the schema's.
func encode(n node) json.RawMessage {
	var b bytes.Buffer
	writeNode(&b, n)
	return b.Bytes()
}

func writeNode(b *bytes.Buffer, n node) {
	b.WriteString(`{"type":`)
	writeValue(b, n.Type)
	if len(n.Attrs) > 0 {
		b.WriteString(`,"attrs":{`)
		seen := map[string]bool{}
		put := func(k string, v any) {
			if len(seen) > 0 {
				b.WriteByte(',')
			}
			seen[k] = true
			writeValue(b, k)
			b.WriteByte(':')
			writeValue(b, v)
		}
		for _, kv := range defaults[n.Type] {
			if v, ok := n.Attrs[kv[0].(string)]; ok {
				put(kv[0].(string), v)
			}
		}
		for k, v := range n.Attrs {
			if !seen[k] {
				put(k, v)
			}
		}
		b.WriteByte('}')
	}
	if len(n.Content) > 0 {
		b.WriteString(`,"content":[`)
		for i, c := range n.Content {
			if i > 0 {
				b.WriteByte(',')
			}
			b.Write(c)
		}
		b.WriteByte(']')
	}
	if len(n.Marks) > 0 {
		b.WriteString(`,"marks":[`)
		for i, m := range n.Marks {
			if i > 0 {
				b.WriteByte(',')
			}
			writeNode(b, m)
		}
		b.WriteByte(']')
	}
	if n.Type == "text" {
		b.WriteString(`,"text":`)
		writeValue(b, n.Text)
	}
	b.WriteByte('}')
}

func writeValue(b *bytes.Buffer, v any) {
	e := json.NewEncoder(b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	b.Truncate(b.Len() - 1) // the encoder's newline
}

func runOf(s string) []richtext.Run {
	if s == "" {
		return nil
	}
	return []richtext.Run{{Text: s}}
}

func plain(runs []richtext.Run) string {
	var s strings.Builder
	for _, r := range runs {
		s.WriteString(r.Text)
	}
	return s.String()
}

func intAttr(attrs map[string]any, key string, def int) (int, bool) {
	v, ok := attrs[key]
	if !ok || v == nil {
		return def, true
	}
	f, ok := v.(float64)
	if !ok || f != float64(int(f)) {
		return 0, false
	}
	return int(f), true
}

// sameJSON reports whether a and b are the same document, once each has
// the attributes the editor's schema fills in.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(Normalize(x), Normalize(y))
}

// Normalize is the JSON value v as the editor would write it: the
// attributes the schema gives the nodes and marks written here filled in;
// empty contents, marks and attributes left out.
func Normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, x := range t {
			out[k] = Normalize(x)
		}
		typ, _ := out["type"].(string)
		if _, ok := defaults[typ]; ok {
			attrs, _ := out["attrs"].(map[string]any)
			out["attrs"] = withDefaults(typ, attrs)
		}
		for _, k := range []string{"attrs", "content", "marks"} {
			switch x := out[k].(type) {
			case map[string]any:
				if len(x) == 0 {
					delete(out, k)
				}
			case []any:
				if len(x) == 0 {
					delete(out, k)
				}
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Normalize(x)
		}
		return out
	}
	return v
}

package richdoc

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/egoist/mygo/ui/richtext"
)

// Table is a table block opened as cells of text, for the native editor to
// show and edit a cell at a time. Only a table of single cells (no merged
// ones) holding lines of text opens: one that writes back as it came.
type Table struct {
	Rows [][]Cell
}

// Cell is a cell of a table: a header's (tableHeader) or the body's, its
// attributes as the JSON had them, and its lines, as paragraphs of text.
type Cell struct {
	Header bool
	Attrs  map[string]any
	Paras  []richtext.Paragraph
}

func init() {
	cell := [][2]any{{"colspan", 1.0}, {"rowspan", 1.0}, {"colwidth", nil}, {"align", nil}}
	defaults["tableCell"], defaults["tableHeader"] = cell, cell
	defaults["htmlBlock"] = [][2]any{{"code", ""}, {"editing", false}, {"collapsed", false}}
	defaults["attachment"] = [][2]any{{"media", nil}, {"file", nil}, {"name", ""}, {"size", 0.0}, {"mime", ""}, {"uploadKey", nil}}
}

// ParseTable opens raw, a table block, as cells of text.
func ParseTable(raw json.RawMessage) (*Table, bool) {
	var n node
	if json.Unmarshal(raw, &n) != nil || n.Type != "table" || len(n.Content) == 0 {
		return nil, false
	}
	t := &Table{}
	for _, rr := range n.Content {
		var row node
		if json.Unmarshal(rr, &row) != nil || row.Type != "tableRow" || len(row.Content) == 0 {
			return nil, false
		}
		var cells []Cell
		for _, cr := range row.Content {
			var cn node
			if json.Unmarshal(cr, &cn) != nil || cn.Type != "tableCell" && cn.Type != "tableHeader" {
				return nil, false
			}
			if span, ok := intAttr(cn.Attrs, "colspan", 1); !ok || span != 1 {
				return nil, false
			}
			if span, ok := intAttr(cn.Attrs, "rowspan", 1); !ok || span != 1 {
				return nil, false
			}
			c := Cell{Header: cn.Type == "tableHeader", Attrs: cn.Attrs}
			for _, pr := range cn.Content {
				var p node
				if json.Unmarshal(pr, &p) != nil || p.Type != "paragraph" || len(p.Attrs) > 0 {
					return nil, false
				}
				runs, ok := decodeInline(p.Content)
				if !ok {
					return nil, false
				}
				c.Paras = append(c.Paras, richtext.Paragraph{Runs: runs})
			}
			cells = append(cells, c)
		}
		if len(t.Rows) > 0 && len(cells) != len(t.Rows[0]) {
			return nil, false // a ragged table, as merged cells leave
		}
		t.Rows = append(t.Rows, cells)
	}
	if !sameJSON(t.JSON(), raw) {
		return nil, false
	}
	return t, true
}

// NewTable is the page's new table: rows by cols, the first row a header.
func NewTable(rows, cols int) *Table {
	t := &Table{}
	for r := range rows {
		row := make([]Cell, cols)
		for i := range row {
			row[i].Header = r == 0
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// Cols is the number of columns.
func (t *Table) Cols() int {
	if len(t.Rows) == 0 {
		return 0
	}
	return len(t.Rows[0])
}

// Text is the cell's lines, for an editor.
func (c Cell) Text() richtext.Text {
	if len(c.Paras) == 0 {
		return richtext.TextOf(richtext.Paragraph{})
	}
	return richtext.TextOf(c.Paras...)
}

// Plain is the cell's lines as plain text.
func (c Cell) Plain() string {
	var b bytes.Buffer
	for i, p := range c.Paras {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(plain(p.Runs))
	}
	return b.String()
}

// SetText makes text the cell's lines, their runs only: a cell's lines are
// paragraphs of text, as the page's.
func (c *Cell) SetText(text richtext.Text) {
	c.Paras = nil
	for _, p := range text.Paragraphs() {
		c.Paras = append(c.Paras, richtext.Paragraph{Runs: p.Runs})
	}
}

// InsertRow adds an empty row of body cells before row at.
func (t *Table) InsertRow(at int) {
	row := make([]Cell, t.Cols())
	t.Rows = append(t.Rows[:at], append([][]Cell{row}, t.Rows[at:]...)...)
}

// InsertCol adds an empty column before column at, a header in a header row.
func (t *Table) InsertCol(at int) {
	for r, row := range t.Rows {
		c := Cell{Header: len(row) > 0 && row[min(at, len(row)-1)].Header}
		t.Rows[r] = append(row[:at], append([]Cell{c}, row[at:]...)...)
	}
}

// DeleteRow takes row at away.
func (t *Table) DeleteRow(at int) { t.Rows = append(t.Rows[:at], t.Rows[at+1:]...) }

// DeleteCol takes column at away.
func (t *Table) DeleteCol(at int) {
	for r, row := range t.Rows {
		t.Rows[r] = append(row[:at], row[at+1:]...)
	}
}

// JSON writes the table as the editor does.
func (t *Table) JSON() json.RawMessage {
	var rows []json.RawMessage
	for _, row := range t.Rows {
		var cells []json.RawMessage
		for _, c := range row {
			typ := "tableCell"
			if c.Header {
				typ = "tableHeader"
			}
			paras := c.Paras
			if len(paras) == 0 {
				paras = []richtext.Paragraph{{}}
			}
			var content []json.RawMessage
			for _, p := range paras {
				content = append(content, encode(paragraph(p.Runs)))
			}
			cells = append(cells, encode(node{Type: typ, Attrs: withDefaults(typ, c.Attrs), Content: content}))
		}
		rows = append(rows, encode(node{Type: "tableRow", Content: cells}))
	}
	return encode(node{Type: "table", Content: rows})
}

// Paragraph is a paragraph carrying the table whole, as the text holds it.
func (t *Table) Paragraph() richtext.Paragraph { return carried(t.JSON()) }

// Carry is a paragraph carrying raw, a block, whole.
func Carry(raw json.RawMessage) richtext.Paragraph { return carried(raw) }

// HTMLCode is the code of an HTML block.
func HTMLCode(raw json.RawMessage) string {
	var n struct {
		Attrs struct {
			Code string `json:"code"`
		} `json:"attrs"`
	}
	_ = json.Unmarshal(raw, &n)
	return n.Attrs.Code
}

// WithHTMLCode is the HTML block raw with code for its code, as the editor
// writes it after its code view: no longer in it.
func WithHTMLCode(raw json.RawMessage, code string) json.RawMessage {
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return raw
	}
	n.Attrs = withDefaults("htmlBlock", n.Attrs)
	n.Attrs["code"], n.Attrs["editing"] = code, false
	return encode(n)
}

// NewImage is the page's image block of a stored picture: its attachment,
// its name and its size in pixels, shown at its own size.
func NewImage(attachment, alt string, width, height int64) json.RawMessage {
	return encode(node{Type: "image", Attrs: withDefaults("image", map[string]any{
		"attachment": attachment, "alt": alt, "width": float64(width), "height": float64(height),
	})})
}

// NewAttachment is the page's attachment block of a file kept as it is: its
// media row and the file's name in the media folder, the name it had, its
// size in bytes and its type.
func NewAttachment(media, file, name string, size int64, mime string) json.RawMessage {
	return encode(node{Type: "attachment", Attrs: withDefaults("attachment", map[string]any{
		"media": media, "file": file, "name": name, "size": float64(size), "mime": mime,
	})})
}

// WithImageWidth is the image block raw shown pct of the text's column
// wide, or at its own size when pct is 0.
func WithImageWidth(raw json.RawMessage, pct float64) json.RawMessage {
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return raw
	}
	n.Attrs = withDefaults("image", n.Attrs)
	if pct > 0 {
		n.Attrs["widthPct"] = pct
	} else {
		n.Attrs["widthPct"] = nil
	}
	return encode(n)
}

// IsMermaid reports whether lang, a code block's language, is Mermaid's: its
// code describes a diagram, which the editors show drawn.
func IsMermaid(lang any) bool {
	s, _ := lang.(string)
	return strings.EqualFold(strings.TrimSpace(s), "mermaid")
}

// MermaidCode is the code of raw, if it is a block of Mermaid code.
func MermaidCode(raw json.RawMessage) (string, bool) {
	var n node
	if json.Unmarshal(raw, &n) != nil || n.Type != "codeBlock" || !IsMermaid(n.Attrs["language"]) {
		return "", false
	}
	var code strings.Builder
	for _, c := range n.Content {
		var t node
		if json.Unmarshal(c, &t) == nil {
			code.WriteString(t.Text)
		}
	}
	return code.String(), true
}

// NewMermaid is a block of Mermaid code, as the page writes one.
func NewMermaid(code string) json.RawMessage {
	n := node{Type: "codeBlock", Attrs: map[string]any{"language": "mermaid"}}
	if code != "" {
		n.Content = []json.RawMessage{encode(node{Type: "text", Text: code})}
	}
	return encode(n)
}

// WithMermaidCode is the block of Mermaid code raw with code for its code.
func WithMermaidCode(raw json.RawMessage, code string) json.RawMessage {
	var n node
	if json.Unmarshal(raw, &n) != nil {
		return raw
	}
	n.Content = nil
	if code != "" {
		n.Content = []json.RawMessage{encode(node{Type: "text", Text: code})}
	}
	return encode(n)
}

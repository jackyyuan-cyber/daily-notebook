package gui

import (
	"encoding/json"
	"strings"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// Tables in the native editor: a table block stays its JSON, carried whole
// (internal/richdoc), and shows as the page's .prose table, its columns as
// wide, its cells' text wrapped in them. A click in a cell edits the cell
// in place, in an editor of its own over it, its bold, links and lines
// kept; Tab goes on to the next cell, and from the last adds a row, as in
// the page. A bar over the table and the table's context menu add and take
// away rows and columns. Each change writes the table back as one step of
// undo. Tables with merged cells or more than lines in a cell stay the
// page's (richdoc.ParseTable).

// nativeTable is a table as it is laid out to draw: the cells' text shaped
// for columns of a width, and where it was last drawn.
type nativeTable struct {
	tb    *richdoc.Table
	fit   float32 // the column's width it was laid out for
	width float32 // its own: the column's, or less when every column has a width given
	cols  []float32
	rows  []float32
	cells [][]*ui.TextLayout
	rect  ui.Rect // where it was drawn last, in window DIPs
	shown bool
}

// The page's th and td: 6 by 12 of padding, text of 14 on lines of 1.5.
const (
	cellPadX, cellPadY = 12, 6
	cellFont           = FsMd
	cellLine           = 1.5
)

// tableOf is the table raw is, if the native editor edits it.
func tableOf(raw json.RawMessage) (*richdoc.Table, bool) {
	if blockType(raw) != "table" {
		return nil, false
	}
	return richdoc.ParseTable(raw)
}

// cellSpans are the runs of a cell's lines as spans to shape: bold, italic,
// underline, strikethrough, code and links as the page shows them.
func (a *App) cellSpans(c richdoc.Cell) []ui.Span {
	p := a.P()
	var out []ui.Span
	for i, para := range c.Paras {
		if i > 0 {
			out = append(out, ui.Span{Text: "\n"})
		}
		for _, r := range para.Runs {
			at := r.Attributes
			s := ui.Span{Text: strings.ReplaceAll(r.Text, "\u2028", "\n"), Italic: at.Italic, Underline: at.Underline || at.Link != "",
				Strikethrough: at.Strikethrough}
			if at.Bold() || c.Header {
				s.Weight = 600
			}
			if at.Link != "" {
				s.Color = p.Accent
			}
			if at.Code {
				s.Font = "monospace"
			}
			out = append(out, s)
		}
	}
	return out
}

// layout shapes the table's cells for a width: columns of a width the
// table gives them (colwidth) as wide, the others of a share of the rest,
// as the page's fixed layout lays them out, a table of only such columns
// as wide as they are; rows as tall as their tallest cell; each cell's
// lines aligned as it says (align).
func (a *App) layoutTable(nt *nativeTable, width float32) {
	nt.fit = width
	nt.cols = tableCols(nt.tb, width)
	nt.width = 0
	for _, w := range nt.cols {
		nt.width += w
	}
	font := ui.Font{Size: cellFont, LineHeight: cellLine}
	line := float32(cellFont * cellLine)
	nt.rows = make([]float32, len(nt.tb.Rows))
	nt.cells = make([][]*ui.TextLayout, len(nt.tb.Rows))
	for r, row := range nt.tb.Rows {
		nt.cells[r] = make([]*ui.TextLayout, len(row))
		h := line
		for ci, cell := range row {
			l := ui.ShapeRichTextWith(a.cellSpans(cell), font, ui.TextShape{Width: max(1, nt.cols[ci]-2*cellPadX), Align: cellAlign(cell)})
			nt.cells[r][ci] = l
			_, th := l.Size()
			h = max(h, th)
		}
		nt.rows[r] = h + 2*cellPadY
	}
}

// tableCols are the widths of the columns in a width.
func tableCols(tb *richdoc.Table, width float32) []float32 {
	n := tb.Cols()
	cols := make([]float32, n)
	fixed, free := float32(0), 0
	for i := range cols {
		for _, row := range tb.Rows {
			if w := cellWidth(row[i]); w > 0 {
				cols[i] = w
				break
			}
		}
		if cols[i] > 0 {
			fixed += cols[i]
		} else {
			free++
		}
	}
	if free > 0 {
		// The others share what is left, 48 at least.
		share := max(width-fixed, float32(free)*48) / float32(free)
		for i := range cols {
			if cols[i] == 0 {
				cols[i] = share
			}
		}
	}
	total := float32(0)
	for _, w := range cols {
		total += w
	}
	if total > width {
		for i := range cols {
			cols[i] *= width / total
		}
	}
	return cols
}

// cellWidth is the width a cell's column is given (colwidth), or 0.
func cellWidth(c richdoc.Cell) float32 {
	ws, _ := c.Attrs["colwidth"].([]any)
	if len(ws) == 0 {
		return 0
	}
	w, _ := ws[0].(float64)
	return float32(w)
}

// cellAlign is how a cell's lines align (align).
func cellAlign(c richdoc.Cell) ui.Align {
	switch c.Attrs["align"] {
	case "center":
		return ui.Center
	case "right":
		return ui.End
	}
	return ui.Start
}

// height is the table's height, borders in.
func (nt *nativeTable) height() float32 {
	h := float32(1)
	for _, r := range nt.rows {
		h += r
	}
	return h
}

// cellRect is the box of a cell, in window DIPs, as last drawn.
func (nt *nativeTable) cellRect(row, col int) ui.Rect {
	x, y := nt.rect.X, nt.rect.Y
	for i := range col {
		x += nt.cols[i]
	}
	for i := range row {
		y += nt.rows[i]
	}
	return ui.Rect{X: x, Y: y, W: nt.cols[col], H: nt.rows[row]}
}

// cellAt is the cell at (x, y), in window DIPs.
func (nt *nativeTable) cellAt(x, y float32) (row, col int, ok bool) {
	r := nt.rect
	if !nt.shown || x < r.X || y < r.Y || x >= r.X+r.W || y >= r.Y+r.H {
		return 0, 0, false
	}
	row, col = len(nt.rows)-1, len(nt.cols)-1
	for at, i := r.Y, 0; i < len(nt.rows); i++ {
		if at += nt.rows[i]; y < at {
			row = i
			break
		}
	}
	for at, i := r.X, 0; i < len(nt.cols); i++ {
		if at += nt.cols[i]; x < at {
			col = i
			break
		}
	}
	return row, col, true
}

// nativeTables gives the tables of t their look, as wide as the text's
// column of textW, and forgets those t no longer holds: one an edit
// replaced comes back with an undo, and is laid out again then.
func (a *App) nativeTables(nd *nativeDoc, t richtext.Text, textW float32) {
	if textW <= 0 {
		textW = a.blockW(nd)
	}
	present := map[*richtext.Attachment]bool{}
	for _, p := range t.Paragraphs() {
		raw, ok := richdoc.Carried(p)
		if !ok {
			continue
		}
		att := p.Runs[0].Attributes.Attachment
		if nd.tables[att] != nil {
			present[att] = true
			continue
		}
		tb, ok := tableOf(raw)
		if !ok {
			continue
		}
		nt := &nativeTable{tb: tb}
		a.layoutTable(nt, textW)
		if nd.tables == nil {
			nd.tables = map[*richtext.Attachment]*nativeTable{}
		}
		nd.tables[att], present[att] = nt, true
		att.Name, att.Width, att.Height = "表格", nt.width, nt.height()
		att.Draw = func(pt *ui.Painter, r ui.Rect) {
			a.noteRoom(nd, att, r)
			a.drawTable(pt, r, nt)
		}
		// Laid out again, if the text has it already: a table the / menu or
		// a paste put in was laid out before it had a size, as a box of
		// nothing.
		nd.spansGen++
		a.Invalidate()
	}
	for att := range nd.tables {
		if !present[att] {
			delete(nd.tables, att)
		}
	}
}

// drawTable is .prose table: a header's cells on Surface2, a rule of
// BorderStrong around every cell.
func (a *App) drawTable(pt *ui.Painter, r ui.Rect, nt *nativeTable) {
	if r.W < nt.width-0.5 || r.H < nt.height()-0.5 {
		// A box smaller than the table: the text was laid out before the
		// table had its size for this room (sizeBlocks), as while the
		// window is dragged narrower, and is laid out again for the next
		// frame. What fits of it shows till then; its cells are not where
		// this box says, so it is not where a click or a cell's editor
		// finds it.
		a.Invalidate()
		pt.Clip(r, 0, func() { a.paintTable(pt, r, nt) })
		return
	}
	nt.rect, nt.shown = r, true
	a.paintTable(pt, r, nt)
}

// paintTable draws the table as it is laid out, from r's corner.
func (a *App) paintTable(pt *ui.Painter, r ui.Rect, nt *nativeTable) {
	p := a.P()
	pt.Fill(r, p.BgMain, 0)
	y := r.Y
	for ri, row := range nt.tb.Rows {
		x := r.X
		for ci, cell := range row {
			box := ui.Rect{X: x, Y: y, W: nt.cols[ci], H: nt.rows[ri]}
			if cell.Header {
				pt.Fill(box, p.Surface2, 0)
			}
			pt.Clip(box, 0, func() { pt.TextLayout(nt.cells[ri][ci], x+cellPadX, y+cellPadY, p.Text) })
			x += nt.cols[ci]
		}
		y += nt.rows[ri]
	}
	// The rules, a pixel wide, over the cells' edges.
	line := p.BorderStrong
	h := min(r.H, y-r.Y)
	for x, i := r.X, 0; i <= len(nt.cols); i++ {
		pt.Fill(ui.Rect{X: min(x, r.X+r.W-1), Y: r.Y, W: 1, H: h}, line, 0)
		if i < len(nt.cols) {
			x += nt.cols[i]
		}
	}
	for y, i := r.Y, 0; i <= len(nt.rows); i++ {
		pt.Fill(ui.Rect{X: r.X, Y: min(y, r.Y+h-1), W: r.W, H: 1}, line, 0)
		if i < len(nt.rows) {
			y += nt.rows[i]
		}
	}
}

// tablesText is the text of the document's tables, which the page counts
// in its words.
func tablesText(nd *nativeDoc) string {
	var b strings.Builder
	for att, nt := range nd.tables {
		if attachmentAt(nd.rt.Text(), att) < 0 {
			continue // taken back by undo, or replaced by an edit
		}
		for _, row := range nt.tb.Rows {
			for _, c := range row {
				b.WriteString("\n" + c.Plain())
			}
		}
	}
	return b.String()
}

// attachmentAt is where att stands in t, or -1.
func attachmentAt(t richtext.Text, att *richtext.Attachment) int {
	for start, p := range t.Paragraphs() {
		if len(p.Runs) == 1 && p.Runs[0].Attributes.Attachment == att {
			return start
		}
	}
	return -1
}

// cellEdit is a cell being edited: the table's attachment, the cell, and
// its text in an editor of its own.
type cellEdit struct {
	att      *richtext.Attachment
	row, col int
	doc      *richtext.Document
	focus    bool // give the cell's editor the keyboard
	had      bool // it had the keyboard
}

// editCell starts editing a cell of the table att stands for.
func (a *App) editCell(nd *nativeDoc, att *richtext.Attachment, row, col int) {
	nt := nd.tables[att]
	if nt == nil || row >= len(nt.tb.Rows) || col >= nt.tb.Cols() {
		return
	}
	cell := nt.tb.Rows[row][col]
	text := cell.Text()
	if al := cellAlign(cell); al != ui.Start {
		text = text.FormatParagraphs(0, text.Len(), func(p *richtext.ParagraphStyle) { p.Align = al })
	}
	nd.cell = &cellEdit{att: att, row: row, col: col, doc: richtext.NewDocument(text), focus: true}
}

// changeTable writes the table att stands for back after fn changes it,
// as one step of undo, and returns the attachment that stands for it now.
func (a *App) changeTable(c *ui.Context, nd *nativeDoc, att *richtext.Attachment, fn func(tb *richdoc.Table)) *richtext.Attachment {
	at := attachmentAt(nd.rt.Text(), att)
	data, ok := att.Data.(richdoc.Block)
	if at < 0 || !ok {
		return nil
	}
	tb, ok := richdoc.ParseTable(json.RawMessage(data))
	if !ok {
		return nil
	}
	fn(tb)
	if len(tb.Rows) == 0 || tb.Cols() == 0 {
		// The last row or column gone: the table goes.
		nd.rt.Edit(func(e *richtext.Edit) {
			e.Replace(at, at+1, richtext.NewText(""))
			e.Select(at, at)
		})
		a.nativeChanged(c, nd, false)
		return nil
	}
	para := tb.Paragraph()
	next := para.Runs[0].Attributes.Attachment
	nd.rt.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		e.Replace(at, at+1, richtext.TextOf(para))
		e.Select(anchor, caret)
	})
	old := nd.tables[att]
	a.nativeTables(nd, nd.rt.Text(), a.blockW(nd))
	if nt := nd.tables[next]; nt != nil && old != nil {
		nt.rect, nt.shown = old.rect, old.shown // there until drawn again
		nt.rect.H = nt.height()
	}
	a.nativeChanged(c, nd, false)
	return next
}

// tableOp is a change of the table's rows and columns, at a cell.
type tableOp struct {
	label, icon string
	run         func(tb *richdoc.Table, row, col int)
}

var tableOps = []tableOp{
	{"在上方插入行", "arrow-up-to-line", func(tb *richdoc.Table, r, _ int) { tb.InsertRow(max(r, headerRows(tb))) }},
	{"在下方插入行", "arrow-down-to-line", func(tb *richdoc.Table, r, _ int) { tb.InsertRow(r + 1) }},
	{"在左侧插入列", "arrow-left-to-line", func(tb *richdoc.Table, _, c int) { tb.InsertCol(c) }},
	{"在右侧插入列", "arrow-right-to-line", func(tb *richdoc.Table, _, c int) { tb.InsertCol(c + 1) }},
	{"删除行", "rows-3", func(tb *richdoc.Table, r, _ int) { tb.DeleteRow(r) }},
	{"删除列", "columns-3", func(tb *richdoc.Table, _, c int) { tb.DeleteCol(c) }},
	{"删除表格", "trash-2", func(tb *richdoc.Table, _, _ int) { tb.Rows = nil }},
}

// headerRows is how many rows at the top are headers: a row added above
// one goes under them.
func headerRows(tb *richdoc.Table) int {
	n := 0
	for _, row := range tb.Rows {
		if len(row) == 0 || !row[0].Header {
			break
		}
		n++
	}
	return n
}

// runTableOp changes the table at a cell, and moves the cell being edited
// with it.
func (a *App) runTableOp(c *ui.Context, nd *nativeDoc, att *richtext.Attachment, row, col int, op tableOp) {
	ce := nd.cell
	editing := ce != nil && ce.att == att
	if editing {
		a.saveCell(c, nd) // what was typed first
		att = ce.att
	}
	var rows, cols int
	next := a.changeTable(c, nd, att, func(tb *richdoc.Table) {
		op.run(tb, row, col)
		rows, cols = len(tb.Rows), tb.Cols()
	})
	if !editing {
		return
	}
	if next == nil {
		nd.cell = nil
		nd.focusText = true
		return
	}
	r, cl := ce.row, ce.col
	switch op.label {
	case "在上方插入行":
		r++
	case "在左侧插入列":
		cl++
	}
	a.editCell(nd, next, min(r, rows-1), min(cl, cols-1))
}

// saveCell writes the cell being edited back to its table, when it changed.
func (a *App) saveCell(c *ui.Context, nd *nativeDoc) {
	ce := nd.cell
	nt := nd.tables[ce.att]
	if nt == nil || ce.row >= len(nt.tb.Rows) || ce.col >= nt.tb.Cols() {
		return
	}
	text := ce.doc.Text()
	if nt.tb.Rows[ce.row][ce.col].Text().Equal(text) {
		return
	}
	if next := a.changeTable(c, nd, ce.att, func(tb *richdoc.Table) { tb.Rows[ce.row][ce.col].SetText(text) }); next != nil {
		ce.att = next
	}
}

// moveCell goes on to the next cell (by +1) or the one before (-1), Tab
// from the last adding a row.
func (a *App) moveCell(c *ui.Context, nd *nativeDoc, by int) {
	a.saveCell(c, nd)
	ce := nd.cell
	nt := nd.tables[ce.att]
	if nt == nil {
		return
	}
	cols := nt.tb.Cols()
	i := ce.row*cols + ce.col + by
	switch {
	case i < 0:
		return
	case i >= len(nt.tb.Rows)*cols:
		next := a.changeTable(c, nd, ce.att, func(tb *richdoc.Table) { tb.InsertRow(len(tb.Rows)) })
		if next == nil {
			return
		}
		a.editCell(nd, next, ce.row+1, 0)
		return
	}
	a.editCell(nd, ce.att, i/cols, i%cols)
}

// closeCell ends editing the cell, the caret after its table.
func (a *App) closeCell(c *ui.Context, nd *nativeDoc, focusText bool) {
	a.saveCell(c, nd)
	if at := attachmentAt(nd.rt.Text(), nd.cell.att); at >= 0 && focusText {
		nd.rt.SetSelection(at+1, at+1)
	}
	nd.cell = nil
	if focusText {
		nd.focusText = true
	}
}

// nativeBlockInput follows the pointer over the tables and starts editing
// the cell a click lands in, or the code of an HTML block clicked. ed is
// the editor; it runs after the editor is built.
func (a *App) nativeBlockInput(c *ui.Context, nd *nativeDoc, ed ui.Element) {
	if len(nd.tables) == 0 && len(nd.spots) == 0 {
		return
	}
	px, py, over := ed.PointerPosition()
	b := ed.Bounds()
	x, y := b.X+px, b.Y+py
	// The cards' buttons light under the pointer; a click runs one, or
	// opens the code of an HTML block clicked elsewhere.
	clicked := over && ed.Clicked()
	for att, s := range nd.spots {
		r := s.rect
		in := over && s.shown && x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H
		hover := -1
		if in {
			hover = s.buttonAt(x, y)
		}
		if hover != s.hover {
			s.hover = hover
			a.Invalidate()
		}
		if !clicked || !in || attachmentAt(nd.rt.Text(), att) < 0 {
			continue
		}
		clicked = false
		switch {
		case hover >= 0 && !s.buttons[hover].off:
			s.buttons[hover].run(c)
		case hover < 0 && s.html:
			a.editHTML(nd, att)
		}
	}
	if over && ed.Clicked() && !clicked {
		return // a card's
	}
	nd.hover = nil
	if over {
		for att, nt := range nd.tables {
			if r, col, ok := nt.cellAt(x, y); ok && attachmentAt(nd.rt.Text(), att) >= 0 {
				nd.hover = &tableCell{att: att, row: r, col: col}
				break
			}
		}
	}
	if ed.Clicked() && nd.hover != nil {
		if nd.cell != nil {
			a.closeCell(c, nd, false)
		}
		h := nd.hover
		att := h.att
		if nd.tables[att] == nil {
			return
		}
		a.editCell(nd, att, h.row, h.col)
	}
}

// tableCell is a cell of the table att stands for.
type tableCell struct {
	att      *richtext.Attachment
	row, col int
}

// nativeCellEditor is the editor of the cell being edited, over the cell,
// and the table's bar over the table. box holds the text's editor.
func (a *App) nativeCellEditor(c *ui.Context, nd *nativeDoc, box ui.Element, edFocused bool) {
	ce := nd.cell
	if ce == nil {
		return
	}
	nt := nd.tables[ce.att]
	if nt == nil || attachmentAt(nd.rt.Text(), ce.att) < 0 || ce.row >= len(nt.tb.Rows) || ce.col >= nt.tb.Cols() {
		nd.cell = nil // the table went, as by undo
		return
	}
	if ce.had && edFocused {
		// A click in the text, not in a cell: done.
		a.closeCell(c, nd, false)
		return
	}
	if !nt.shown {
		// A table just put in, not drawn yet: its cells are nowhere. The
		// cell's editor comes with the frame that draws it.
		a.Invalidate()
		return
	}
	p := a.P()
	origin := box.Bounds()
	cell := nt.cellRect(ce.row, ce.col)
	bg := p.BgMain
	if nt.tb.Rows[ce.row][ce.col].Header {
		bg = p.Surface2
	}
	opts := richtext.EditorOptions{
		Label:       "单元格",
		NoScrollbar: true,
		Font:        ui.Font{Size: cellFont, LineHeight: cellLine},
		NoMarkdown:  true,
		Theme:       &richtext.Theme{Text: p.Text, Muted: p.Text3, Link: p.Accent, Caret: p.Accent},
	}
	if nt.tb.Rows[ce.row][ce.col].Header {
		opts.Font.Weight = 600
	}
	opts.OnKey = func(key ui.Key, mods ui.Modifiers) bool {
		switch {
		case key == ui.KeyTab && mods == 0:
			a.moveCell(c, nd, 1)
		case key == ui.KeyTab && mods == ui.Shift:
			a.moveCell(c, nd, -1)
		case key == ui.KeyEscape && mods == 0:
			a.closeCell(c, nd, true)
		default:
			return false
		}
		a.Invalidate()
		return true
	}
	frame := ui.Box(c.Key("cell-edit")).Absolute().Left(cell.X-origin.X).Top(cell.Y-origin.Y).Width(cell.W).MinHeight(cell.H).
		Padding(cellPadY-2, cellPadX-2).Background(bg).Border(2, p.Accent).Radius(2).AlignItems(ui.Stretch) // the text where the cell's is
	frame.Children(func() {
		ed := richtext.EditorBase(c.Key(ce), ce.doc, opts).Grow(1)
		if ce.focus {
			ed.Focus()
			ce.focus = false
		}
		if ed.Focused() {
			ce.had = true
		}
		if ed.Changed() {
			a.saveCell(c, nd)
		}
	})
	// The bar: rows and columns, over the table's top right, or under it
	// when its top is scrolled out of the pane.
	top := nt.rect.Y - origin.Y - 34
	if top < nd.scroll.Y-nd.textTop {
		top = nt.rect.Y - origin.Y + nt.rect.H + 6
	}
	bar := ui.Row(c.Key("table-bar")).Absolute().Top(top).Right(origin.X+origin.W-nt.rect.X-nt.rect.W).Gap(2).Padding(2).
		Radius(RadiusSm).Background(p.BgMain).Border(1, p.Border).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.08)).AlignItems(ui.Center)
	bar.Children(func() {
		for _, op := range []int{1, 3, 4, 5, 6} {
			o := tableOps[op]
			label := map[int]string{1: "+ 行", 3: "+ 列", 4: "删行", 5: "删列", 6: ""}[op]
			b := ui.ButtonBase(c.Key("op-"+o.label)).Height(24).Padding(0, 8).Radius(RadiusSm).AlignItems(ui.Center).
				Label(o.label).Tooltip(o.label).TabStop(false)
			if b.Hovered() {
				b.Background(p.Hover)
			}
			b.Children(func() {
				if label == "" {
					ui.Icon(c, Icon(o.icon)).Size(14, 14).TextColor(p.Text2)
				} else {
					Txt(c, label, FsSm, p.Text2)
				}
			})
			if b.Clicked() {
				ce.focus = true
				a.runTableOp(c, nd, ce.att, ce.row, ce.col, o)
			}
		}
	})
}

// tableMenu is the context menu's part for a table, at the cell clicked:
// the one under the pointer, which stays there while the menu, a native
// one, is open.
func (a *App) tableMenu(c *ui.Context, m *ui.Menu, nd *nativeDoc) bool {
	h := nd.hover
	if h == nil || nd.tables[h.att] == nil {
		return false
	}
	for i, op := range tableOps {
		if i == 4 || i == 6 {
			m.Separator()
		}
		if nlIcon(m.Item(op.label).ID("table-"+op.label), op.icon).Chosen() {
			a.runTableOp(c, nd, h.att, h.row, h.col, op)
		}
	}
	return true
}

// insertTable puts the page's new table, 3 by 3 with a header row, in the
// caret's line when it is empty, else after it, a line after it to go on,
// and returns where it is.
func insertTable(d *richtext.Document) int {
	_, caret := d.Selection()
	t := d.Text()
	start, end := caret, caret
	for s, p := range t.Paragraphs() {
		e := s
		for _, r := range p.Runs {
			e += len([]rune(r.Text))
		}
		if caret >= s && caret <= e {
			start, end = s, e
			break
		}
	}
	tbl := richdoc.NewTable(3, 3).Paragraph()
	at := start
	d.Edit(func(e *richtext.Edit) {
		if start == end {
			e.Replace(start, end, richtext.TextOf(tbl, richtext.Paragraph{}))
		} else {
			e.Replace(end, end, richtext.TextOf(richtext.Paragraph{}, tbl))
			at = end + 1
		}
		// Lines inserted take the style of the line they go into: the
		// table's and the one after it are plain.
		e.FormatParagraphs(at, at+2, plainPara)
		e.Select(at+2, at+2)
	})
	return at
}

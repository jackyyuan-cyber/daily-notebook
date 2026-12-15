// Package sharerender renders a note to the static web page published on
// the share server (cmd/share-server), and lists the files that page uses.
// It is the Go port of src/share/render.ts.
//
// The note's document (Tiptap/ProseMirror JSON) is walked into plain HTML:
// no editor and no scripts of its own (the server's /_/share.js is the one
// script, and the page's CSP runs nothing else). Images stored in the
// database become files of the page, stored media files (videos, PDFs,
// spreadsheets, attachments) are sent from the media folder, and HTML
// blocks become sandboxed pages of their own. A block of Mermaid code shows
// as its diagram: two pictures drawn when the page is made (Options.Chart),
// one for each look, so the page runs no script for them. Everything is
// escaped here; nothing relies on the CSP alone.
//
// The page sets <base href="/s/<slug>/">, so every file it uses is
// referenced as "f/<name>" and served by the share server at
// /s/<slug>/f/<name>. File names always match the server's name rule
// (^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$).
package sharerender

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"daily-notebook/internal/richdoc"
)

// Note is what the page is made from (a notes row).
type Note struct {
	Title string
	// Kind is "note" or "journal".
	Kind string
	// JournalDate is YYYY-MM-DD for journal days, "" otherwise.
	JournalDate string
	// Content is the editor's JSON document; older notes hold plain text.
	Content string
	// UpdatedAt is in Unix milliseconds; the footer shows it.
	UpdatedAt int64
}

// File is one file the page uses, served at f/<Name> next to it. Exactly
// one of Media and Data is set.
type File struct {
	Name string
	// Media names a file in the media folder, to be sent from disk. It
	// equals Name.
	Media string
	// Data holds the bytes of a file made here (stored images, HTML
	// blocks).
	Data []byte
}

// Attachment is a stored image (an attachments row).
type Attachment struct {
	Mime string
	Data []byte
}

// Chart is a Mermaid diagram drawn for one look of the page.
type Chart struct {
	PNG []byte
	// Width and Height are its size on the page, in CSS pixels; the
	// picture may hold more, for sharp screens.
	Width, Height float64
}

// Options are what rendering needs from outside.
type Options struct {
	// Attachment loads a stored image by id; nil (and no error) when it is
	// not on this device. Rendering stops on an error.
	Attachment func(id string) (*Attachment, error)
	// Location is the time zone of the footer's "updated at"; nil means
	// time.Local (render.ts used the system zone).
	Location *time.Location
	// Highlight renders code blocks; nil means Highlight.
	Highlight Highlighter
	// Chart draws the diagram a block of Mermaid code describes, for the
	// light look or the dark one. Nil (and no error) is code that describes
	// no diagram; an error is that nothing can be drawn now (no editor page
	// to draw on). Either way, and with no Chart, the block shows as its
	// code; after an error Chart is not asked again and Result.Undrawn is
	// set.
	Chart func(code string, dark bool) (*Chart, error)
}

// Result is the page and its files.
type Result struct {
	HTML string
	// Files the page references, in first-use order, each once.
	Files []File
	// Warnings are things that could not be included, to tell the user
	// (deduplicated, in order).
	Warnings []string
	// Undrawn reports a diagram that shows as its code only because
	// Options.Chart failed: the page is whole, and would be better made
	// again later.
	Undrawn bool
}

// Esc escapes text for HTML text and double- or single-quoted attributes.
func Esc(s string) string { return escReplacer.Replace(s) }

var escReplacer = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func esc(v any) string { return Esc(jsString(v)) }

var mimeExt = map[string]string{
	"image/png":     "png",
	"image/jpeg":    "jpg",
	"image/gif":     "gif",
	"image/webp":    "webp",
	"image/svg+xml": "svg",
	"image/avif":    "avif",
	"image/heic":    "heic",
}

var (
	numericRE = regexp.MustCompile(`^[-+(]?[¥$€£]?[\d,]*\.?\d+%?\)?$`)
	nameOK    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	idOK      = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// Sheet limits of src/lib/sheets.ts: a snapshot keeps at most this much.
const (
	MaxRows = 1000
	MaxCols = 50
)

// MissingImageWarning is the warning for a stored image not on this device.
const MissingImageWarning = "有一张图片不在这台设备上，没有包含"

// UndrawnChartWarning is the warning for diagrams Options.Chart failed on.
const UndrawnChartWarning = "图表暂时画不出来，显示为代码"

func fmtSize(n float64) string {
	switch {
	case n == 0 || math.IsNaN(n):
		return ""
	case n < 1024:
		return numStr(n) + " B"
	case n < 1024*1024:
		return toFixed(n/1024, 0) + " KB"
	}
	return toFixed(n/1024/1024, 1) + " MB"
}

func embedSrc(embed, id any) string {
	v := jsString(id)
	if v == "" {
		return ""
	}
	switch embed {
	case "youtube":
		return "https://www.youtube-nocookie.com/embed/" + encodeURIComponent(v)
	case "bilibili":
		q := "bvid=" + encodeURIComponent(v)
		if len(v) >= 2 && strings.EqualFold(v[:2], "av") {
			q = "aid=" + encodeURIComponent(v[2:])
		}
		return "https://player.bilibili.com/player.html?" + q + "&autoplay=0&high_quality=1&danmaku=0"
	}
	return ""
}

// ColumnName is a spreadsheet column label: "A", "B", … "Z", "AA" …
func ColumnName(i int) string {
	s := ""
	for n := i + 1; n > 0; n = (n - 1) / 26 {
		s = string(rune('A'+(n-1)%26)) + s
	}
	return s
}

type renderer struct {
	opt      Options
	files    []File
	fileIdx  map[string]int
	warnings []string
	err      error
	// charts holds the diagrams made, by code ("" for one that shows as
	// its code); undrawn is set once Options.Chart failed.
	charts  map[string]string
	undrawn bool
}

func (r *renderer) setFile(f File) {
	if i, ok := r.fileIdx[f.Name]; ok {
		r.files[i] = f // a Map keeps the first position
		return
	}
	r.fileIdx[f.Name] = len(r.files)
	r.files = append(r.files, f)
}

func (r *renderer) addMedia(file any) (string, bool) {
	f := jsString(file)
	if !nameOK.MatchString(f) {
		return "", false
	}
	r.setFile(File{Name: f, Media: f})
	return "f/" + f, true
}

func (r *renderer) marks(text string, marks any) string {
	out := strings.ReplaceAll(Esc(text), "\n", "<br>")
	list, _ := marks.([]any)
	for _, m := range list {
		switch prop(m, "type") {
		case "bold":
			out = "<strong>" + out + "</strong>"
		case "italic":
			out = "<em>" + out + "</em>"
		case "strike":
			out = "<s>" + out + "</s>"
		case "underline":
			out = "<u>" + out + "</u>"
		case "code":
			out = "<code>" + out + "</code>"
		case "highlight":
			out = "<mark>" + out + "</mark>"
		case "link":
			if href, ok := SafeHref(jsString(prop(prop(m, "attrs"), "href"))); ok {
				out = `<a href="` + Esc(href) + `" target="_blank" rel="noopener noreferrer">` + out + `</a>`
			}
		}
	}
	return out
}

func content(n any) []any {
	c, _ := prop(n, "content").([]any)
	return c
}

func (r *renderer) children(n any) string {
	var b strings.Builder
	for _, c := range content(n) {
		b.WriteString(r.node(c))
	}
	return b.String()
}

func attrsOf(n any) map[string]any {
	a, _ := prop(n, "attrs").(map[string]any)
	if a == nil {
		return map[string]any{}
	}
	return a
}

func get(a map[string]any, k string) any {
	v, ok := a[k]
	if !ok {
		return undef
	}
	return v
}

func (r *renderer) node(n any) string {
	if r.err != nil {
		return ""
	}
	a := attrsOf(n)
	typ, _ := prop(n, "type").(string)
	switch typ {
	case "doc":
		return r.children(n)
	case "text":
		return r.marks(jsString(prop(n, "text")), prop(n, "marks"))
	case "paragraph":
		inner := r.children(n)
		if inner == "" {
			inner = "<br>"
		}
		return "<p>" + inner + "</p>"
	case "heading":
		lv := jsNumber(get(a, "level"))
		if lv == 0 || math.IsNaN(lv) {
			lv = 1
		}
		l := numStr(math.Min(3, math.Max(1, lv)) + 1) // the page title is the h1
		return "<h" + l + ">" + r.children(n) + "</h" + l + ">"
	case "hardBreak":
		return "<br>"
	case "horizontalRule":
		return "<hr>"
	case "blockquote":
		return "<blockquote>" + r.children(n) + "</blockquote>"
	case "bulletList":
		return "<ul>" + r.children(n) + "</ul>"
	case "orderedList":
		start := jsNumber(get(a, "start"))
		if start == 0 || math.IsNaN(start) {
			start = 1
		}
		attr := ""
		if start != 1 {
			attr = ` start="` + numStr(start) + `"`
		}
		return "<ol" + attr + ">" + r.children(n) + "</ol>"
	case "listItem":
		return "<li>" + r.children(n) + "</li>"
	case "taskList":
		return `<ul class="tasks">` + r.children(n) + "</ul>"
	case "taskItem":
		if truthy(get(a, "checked")) {
			return `<li class="task done"><span class="box" aria-label="已完成">✓</span><div>` + r.children(n) + "</div></li>"
		}
		return `<li class="task"><span class="box" aria-label="未完成"></span><div>` + r.children(n) + "</div></li>"
	case "codeBlock":
		var code strings.Builder
		for _, c := range content(n) {
			code.WriteString(jsString(prop(c, "text")))
		}
		lang, _ := get(a, "language").(string)
		if richdoc.IsMermaid(lang) {
			if fig := r.chart(code.String()); fig != "" {
				return fig
			}
		}
		attr := ""
		if lang != "" {
			attr = ` data-lang="` + Esc(lang) + `"`
		}
		hl := r.opt.Highlight
		if hl == nil {
			hl = Highlight
		}
		return "<pre" + attr + "><code>" + hl(code.String(), lang) + "</code></pre>"
	case "table":
		return `<div class="table"><table>` + r.children(n) + "</table></div>"
	case "tableRow":
		return "<tr>" + r.children(n) + "</tr>"
	case "tableHeader", "tableCell":
		tag := "td"
		if typ == "tableHeader" {
			tag = "th"
		}
		span := ""
		if c := jsNumber(get(a, "colspan")); c > 1 {
			span += ` colspan="` + numStr(c) + `"`
		}
		if c := jsNumber(get(a, "rowspan")); c > 1 {
			span += ` rowspan="` + numStr(c) + `"`
		}
		return "<" + tag + span + ">" + r.children(n) + "</" + tag + ">"
	case "image":
		return r.image(a)
	case "video":
		return r.video(a)
	case "htmlBlock":
		return r.htmlBlock(jsString(get(a, "code")))
	case "sheet":
		return r.sheet(a)
	case "pdf":
		return r.pdf(a)
	case "attachment":
		return r.attachment(a)
	case "linkCard":
		return r.linkCard(a)
	}
	// Unknown nodes keep their text.
	return r.children(n)
}

// attachmentFile adds a stored image to the page's files and returns its
// address there.
func (r *renderer) attachmentFile(id string) (string, bool) {
	var att *Attachment
	if r.opt.Attachment != nil {
		var err error
		if att, err = r.opt.Attachment(id); err != nil {
			r.err = fmt.Errorf("attachment %s: %w", id, err)
			return "", false
		}
	}
	if att == nil || len(att.Data) == 0 || !idOK.MatchString(id) {
		r.warnings = append(r.warnings, MissingImageWarning)
		return "", false
	}
	ext, ok := mimeExt[att.Mime]
	if !ok {
		ext = "bin"
	}
	name := id + "." + ext
	r.setFile(File{Name: name, Data: att.Data})
	return "f/" + name, true
}

func widthStyle(a map[string]any) string {
	pct := jsNumber(get(a, "widthPct"))
	if pct == 0 || math.IsNaN(pct) {
		return ""
	}
	return ` style="width:` + numStr(math.Min(100, pct)) + `%"`
}

func orZero(f float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return f
}

func (r *renderer) image(a map[string]any) string {
	var src string
	var ok bool
	if v := get(a, "attachment"); truthy(v) {
		src, ok = r.attachmentFile(jsString(v))
	} else {
		src, ok = safeHTTPS(get(a, "src"))
	}
	if !ok {
		return ""
	}
	w := orZero(jsNumber(get(a, "width")))
	h := orZero(jsNumber(get(a, "height")))
	size := ""
	if w != 0 && h != 0 {
		size = ` width="` + numStr(w) + `" height="` + numStr(h) + `"`
	}
	img := `<img src="` + Esc(src) + `" alt="` + esc(get(a, "alt")) + `"` + size + widthStyle(a) + ` loading="lazy">`
	if strings.HasPrefix(src, "f/") {
		img = `<a href="` + Esc(src) + `" target="_blank">` + img + `</a>`
	}
	return `<figure class="image">` + img + `</figure>`
}

func (r *renderer) video(a map[string]any) string {
	style := widthStyle(a)
	if embed := embedSrc(get(a, "embed"), get(a, "embedId")); embed != "" {
		title := get(a, "name")
		if !truthy(title) {
			title = "视频"
		}
		return `<div class="video embed"` + style + `><iframe src="` + Esc(embed) + `" allow="fullscreen; picture-in-picture" allowfullscreen referrerpolicy="no-referrer" loading="lazy" title="` + esc(title) + `"></iframe></div>`
	}
	var src string
	var ok bool
	if f := get(a, "file"); truthy(f) {
		src, ok = r.addMedia(f)
	} else {
		src, ok = safeHTTPS(get(a, "src"))
	}
	if !ok {
		return ""
	}
	return `<div class="video"` + style + `><video src="` + Esc(src) + `" controls preload="metadata" playsinline></video></div>`
}

// ChartName is the file a diagram's picture is published as.
func ChartName(png []byte) string {
	sum := sha256.Sum256(png)
	return "m-" + hex.EncodeToString(sum[:8]) + ".png"
}

// chart is the diagram code describes: a picture for each look, the
// reader's system choosing between them. It is "" when there is none to
// show, and the block stays code.
func (r *renderer) chart(code string) string {
	if r.opt.Chart == nil || jsTrim(code) == "" {
		return ""
	}
	if fig, ok := r.charts[code]; ok {
		return fig
	}
	if r.undrawn {
		return "" // not asked again: each failure may be a long wait
	}
	var pics [2]*Chart
	for i := range pics {
		pic, err := r.opt.Chart(code, i == 1)
		if err != nil {
			r.undrawn = true
			r.warnings = append(r.warnings, UndrawnChartWarning)
			return ""
		}
		if pic == nil || len(pic.PNG) == 0 || !(pic.Width > 0) || !(pic.Height > 0) {
			pics[0] = nil
			break
		}
		pics[i] = pic
	}
	fig := ""
	if light, dark := pics[0], pics[1]; light != nil {
		size := func(c *Chart) string {
			return ` width="` + numStr(math.Round(c.Width)) + `" height="` + numStr(math.Round(c.Height)) + `"`
		}
		ln, dn := ChartName(light.PNG), ChartName(dark.PNG)
		r.setFile(File{Name: ln, Data: light.PNG})
		r.setFile(File{Name: dn, Data: dark.PNG})
		fig = `<figure class="chart"><picture><source media="(prefers-color-scheme:dark)" srcset="f/` + dn + `"` + size(dark) +
			`><img src="f/` + ln + `" alt="图表"` + size(light) + ` loading="lazy"></picture></figure>`
	}
	if r.charts == nil {
		r.charts = map[string]string{}
	}
	r.charts[code] = fig
	return fig
}

// HTMLBlockName is the file an HTML block's code is published as.
func HTMLBlockName(code string) string {
	sum := sha256.Sum256([]byte(code))
	return "h-" + hex.EncodeToString(sum[:8]) + ".html"
}

func (r *renderer) htmlBlock(code string) string {
	if jsTrim(code) == "" {
		return ""
	}
	name := HTMLBlockName(code)
	// The reporter in FrameDoc posts the height; /_/share.js applies it.
	r.setFile(File{Name: name, Data: []byte(FrameDoc(code, name))})
	return `<div class="html-block"><iframe data-dn-html src="f/` + name + `" sandbox="allow-scripts allow-popups allow-forms allow-modals" loading="lazy" title="HTML"></iframe></div>`
}

func fileHead(icon, name, meta, href string) string {
	dl := ""
	if href != "" {
		dl = `<a class="dl" href="` + Esc(href) + `" download="` + Esc(name) + `">下载</a>`
	}
	return `<div class="file-head"><span class="file-icon">` + icon + `</span><span class="file-name">` + Esc(name) + `</span><span class="file-meta">` + Esc(meta) + `</span>` + dl + `</div>`
}

func nameOr(v any, def string) string {
	if isNullish(v) {
		return def
	}
	return jsString(v)
}

func (r *renderer) mediaHref(a map[string]any) string {
	if f := get(a, "file"); truthy(f) {
		h, _ := r.addMedia(f)
		return h
	}
	return ""
}

func (r *renderer) sheet(a map[string]any) string {
	var sheets []any
	if d := get(a, "data"); !isNullish(d) {
		sheets, _ = prop(d, "sheets").([]any)
	}
	href := r.mediaHref(a)
	active := orZero(jsNumber(get(a, "active")))
	active = math.Min(active, math.Max(float64(len(sheets)-1), 0))
	var b strings.Builder
	b.WriteString(`<div class="sheet-block">` + fileHead("▦", nameOr(get(a, "name"), ""), fmtSize(jsNumber(get(a, "size"))), href))
	if len(sheets) > 1 {
		b.WriteString(`<div class="sheet-tabs">`)
		for i, s := range sheets {
			on := ""
			if float64(i) == active {
				on = ` class="on"`
			}
			b.WriteString(`<button type="button" data-i="` + strconv.Itoa(i) + `"` + on + `>` + esc(prop(s, "name")) + `</button>`)
		}
		b.WriteString(`</div>`)
	}
	for i, s := range sheets {
		rows, _ := prop(s, "rows").([]any)
		cols := 0
		for _, row := range rows {
			if rr, ok := row.([]any); ok && len(rr) > cols {
				cols = len(rr)
			}
		}
		hidden := " hidden"
		if float64(i) == active {
			hidden = ""
		}
		b.WriteString(`<div class="sheet-pane" data-i="` + strconv.Itoa(i) + `"` + hidden + `><div class="sheet-scroll"><table class="grid"><thead><tr><th></th>`)
		for c := 0; c < cols; c++ {
			b.WriteString(`<th>` + ColumnName(c) + `</th>`)
		}
		b.WriteString(`</tr></thead><tbody>`)
		for ri, row := range rows {
			rr, _ := row.([]any)
			b.WriteString(`<tr><th>` + strconv.Itoa(ri+1) + `</th>`)
			for c := 0; c < cols; c++ {
				var v any = ""
				if c < len(rr) && !isNullish(rr[c]) {
					v = rr[c]
				}
				t := jsString(v)
				num := ""
				if numericRE.MatchString(jsTrim(t)) {
					num = ` class="num"`
				}
				b.WriteString(`<td` + num + `>` + Esc(t) + `</td>`)
			}
			b.WriteString(`</tr>`)
		}
		b.WriteString(`</tbody></table></div>`)
		tr, tc := prop(s, "totalRows"), prop(s, "totalCols")
		trn, tcn := jsNumber(tr), jsNumber(tc)
		if trn > MaxRows || tcn > MaxCols {
			more := ""
			if href != "" {
				more = "，完整内容请下载原文件"
			}
			b.WriteString(`<div class="sheet-foot">只显示前 ` + numStr(jsMin(trn, MaxRows)) + ` 行 × ` + numStr(jsMin(tcn, MaxCols)) +
				` 列（共 ` + rawStr(tr) + ` 行 × ` + rawStr(tc) + ` 列）` + more + `</div>`)
		}
		b.WriteString(`</div>`)
	}
	if len(sheets) == 0 {
		b.WriteString(`<div class="sheet-foot">这个表格是空的</div>`)
	}
	b.WriteString(`</div>`)
	return b.String()
}

// jsMin is Math.min of two numbers (NaN wins).
func jsMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}

// rawStr is a value in a template literal: undefined shows as such.
func rawStr(v any) string {
	switch v.(type) {
	case undefined:
		return "undefined"
	case nil:
		return "null"
	}
	return jsString(v)
}

func (r *renderer) pdf(a map[string]any) string {
	href := r.mediaHref(a)
	var meta []string
	if p := get(a, "pages"); truthy(p) {
		meta = append(meta, numStr(jsNumber(p))+" 页")
	}
	if s := fmtSize(jsNumber(get(a, "size"))); s != "" {
		meta = append(meta, s)
	}
	name := nameOr(get(a, "name"), "PDF")
	out := `<div class="pdf-block">` + fileHead("▤", name, strings.Join(meta, " · "), href)
	if href != "" {
		out += `<iframe class="pdf-frame" src="` + Esc(href) + `#view=FitH" title="` + Esc(name) + `" loading="lazy"></iframe>`
	}
	return out + `</div>`
}

func (r *renderer) attachment(a map[string]any) string {
	href := r.mediaHref(a)
	return `<div class="attachment">` + fileHead("▢", nameOr(get(a, "name"), "附件"), fmtSize(jsNumber(get(a, "size"))), href) + `</div>`
}

func (r *renderer) linkCard(a map[string]any) string {
	href, ok := SafeHref(jsString(get(a, "href")))
	if !ok {
		return ""
	}
	var title any = href
	if t := get(a, "title"); truthy(t) {
		title = t
	} else if s := get(a, "site"); truthy(s) {
		title = s
	}
	t := jsString(title)
	if get(a, "view") == "embed" && strings.HasPrefix(href, "http") {
		h := jsNumber(get(a, "height"))
		if h == 0 || math.IsNaN(h) {
			h = 480
		}
		h = math.Min(math.Max(h, 120), 2000)
		return `<div class="link-embed"><a class="link-embed-head" href="` + Esc(href) + `" target="_blank" rel="noopener noreferrer">` + Esc(t) + `<span>` + esc(get(a, "site")) + `</span></a><iframe src="` + Esc(href) + `" style="height:` + numStr(h) + `px" sandbox="allow-scripts allow-same-origin allow-popups allow-forms allow-presentation" allow="fullscreen" referrerpolicy="no-referrer" loading="lazy" title="` + Esc(t) + `"></iframe></div>`
	}
	var image string
	if ia := get(a, "imageAttachment"); truthy(ia) {
		image, _ = r.attachmentFile(jsString(ia))
	} else {
		image, _ = safeHTTPS(get(a, "image"))
	}
	desc := ""
	if d := get(a, "description"); truthy(d) {
		desc = `<span class="link-desc">` + esc(d) + `</span>`
	}
	img := ""
	if image != "" {
		img = `<img src="` + Esc(image) + `" alt="" loading="lazy" referrerpolicy="no-referrer">`
	}
	return `<a class="link-card" href="` + Esc(href) + `" target="_blank" rel="noopener noreferrer"><span class="link-text"><span class="link-title">` + Esc(t) + `</span>` + desc + `<span class="link-url">` + Esc(href) + `</span></span>` + img + `</a>`
}

var weekdays = [...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}

// LongDate is a journal day as the app writes it: 2026年12月2日 周三.
func LongDate(iso string) string {
	parts := strings.Split(iso, "-")
	num := func(i int, def float64) float64 {
		if i >= len(parts) {
			return def
		}
		return strNumber(parts[i])
	}
	y, m, d := num(0, math.NaN()), num(1, 1), num(2, 1)
	for _, f := range []float64{y, m, d} {
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 1e8 {
			return "NaN年NaN月NaN日 undefined"
		}
	}
	yi := int(math.Trunc(y))
	if 0 <= yi && yi <= 99 { // new Date(y, …) reads two-digit years as 19xx
		yi += 1900
	}
	t := time.Date(yi, time.Month(int(math.Trunc(m))), int(math.Trunc(d)), 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("%d年%d月%d日 %s", t.Year(), int(t.Month()), t.Day(), weekdays[t.Weekday()])
}

// PageTitle is the page's title: the note's, or the journal day, or 无标题.
func PageTitle(n Note) string {
	if t := jsTrim(n.Title); t != "" {
		return t
	}
	if n.Kind == "journal" && n.JournalDate != "" {
		return LongDate(n.JournalDate)
	}
	return "无标题"
}

func stamp(ms int64, loc *time.Location) string {
	t := time.UnixMilli(ms).In(loc)
	return fmt.Sprintf("%d-%02d-%02d %02d:%02d", t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute())
}

var jsSpaceRun = regexp.MustCompile(`[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]+`)

// summary is plain text for the description meta tag (link previews in
// chat apps). A diagram's code is not part of it.
func summary(doc any) string {
	var parts []string
	total := 0
	var walk func(n any)
	walk = func(n any) {
		if total > 200 {
			return
		}
		if prop(n, "type") == "codeBlock" && richdoc.IsMermaid(prop(prop(n, "attrs"), "language")) {
			return
		}
		if t := prop(n, "text"); truthy(t) {
			s := jsString(t)
			parts = append(parts, s)
			total += utf16Len(s)
		}
		for _, c := range content(n) {
			walk(c)
		}
		if typ := prop(n, "type"); typ == "paragraph" || typ == "heading" {
			parts = append(parts, " ")
			total++
		}
	}
	walk(doc)
	s := jsTrim(jsSpaceRun.ReplaceAllString(strings.Join(parts, ""), " "))
	return utf16Prefix(s, 160)
}

// parseDoc reads the note's content: the editor's JSON, or plain text from
// before the editor stored JSON.
func parseDoc(content string) any {
	if content == "" {
		return map[string]any{"type": "doc", "content": []any{}}
	}
	var doc any
	if err := json.Unmarshal([]byte(content), &doc); err == nil {
		return doc
	}
	var paras []any
	for _, t := range strings.Split(content, "\n") {
		p := map[string]any{"type": "paragraph", "content": []any{}}
		if t != "" {
			p["content"] = []any{map[string]any{"type": "text", "text": t}}
		}
		paras = append(paras, p)
	}
	return map[string]any{"type": "doc", "content": paras}
}

// Render makes the page for a note shared at /s/<slug>, and the files it
// uses. It fails only when opt.Attachment does. For a well-formed document
// the page is byte-identical to render.ts's except inside code blocks (see
// Highlight); malformed nodes (null children or marks, non-array content)
// render as nothing where render.ts threw.
func Render(n Note, slug string, opt Options) (Result, error) {
	doc := parseDoc(n.Content)
	r := &renderer{opt: opt, fileIdx: map[string]int{}}
	body := r.node(doc)
	if r.err != nil {
		return Result{}, r.err
	}
	loc := opt.Location
	if loc == nil {
		loc = time.Local
	}
	title := PageTitle(n)
	sub := ""
	if n.Kind == "journal" && n.JournalDate != "" && jsTrim(n.Title) != "" {
		sub = `<div class="sub">` + Esc(LongDate(n.JournalDate)) + `</div>`
	}
	html := `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow">
<meta name="referrer" content="no-referrer">
<meta name="color-scheme" content="light dark">
<base href="/s/` + Esc(slug) + `/">
<link rel="icon" href="/favicon.ico" sizes="16x16 32x32 48x48">
<link rel="apple-touch-icon" href="/apple-touch-icon.png">
<title>` + Esc(title) + `</title>
<meta property="og:title" content="` + Esc(title) + `">
<meta name="description" content="` + Esc(summary(doc)) + `">
<style>` + CSS + `</style>
</head>
<body>
<main>
<header><h1>` + Esc(title) + `</h1>` + sub + `</header>
<article class="prose">
` + body + `
</article>
<footer>更新于 ` + Esc(stamp(n.UpdatedAt, loc)) + `</footer>
</main>
<script src="/_/share.js"></script>
</body>
</html>
`
	var warnings []string
	seen := map[string]bool{}
	for _, w := range r.warnings {
		if !seen[w] {
			seen[w] = true
			warnings = append(warnings, w)
		}
	}
	return Result{HTML: html, Files: r.files, Warnings: warnings, Undrawn: r.undrawn}, nil
}

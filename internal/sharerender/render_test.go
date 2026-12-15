package sharerender

// Ported from src/share/render.test.ts.

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const testSlug = "AbCdEfGhIjKlMnOpQrStUv"

var testPNG = []byte{137, 80, 78, 71}

func testOpts() Options {
	return Options{
		Attachment: func(id string) (*Attachment, error) {
			if id == "img1" {
				return &Attachment{Mime: "image/png", Data: testPNG}, nil
			}
			return nil, nil
		},
		Location: time.UTC,
	}
}

type jm = map[string]any

func doc(content ...any) string {
	b, _ := json.Marshal(jm{"type": "doc", "content": content})
	return string(b)
}

func para(content ...any) jm { return jm{"type": "paragraph", "content": content} }

func text(t string, marks ...any) jm {
	n := jm{"type": "text", "text": t}
	if len(marks) > 0 {
		n["marks"] = marks
	}
	return n
}

func testNote(content string) Note {
	return Note{Title: "标题", Kind: "note", Content: content, UpdatedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC).UnixMilli()}
}

func render(t *testing.T, n Note) Result {
	t.Helper()
	r, err := Render(n, testSlug, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func mustContain(t *testing.T, s, sub string) {
	t.Helper()
	if !strings.Contains(s, sub) {
		t.Errorf("missing %q", sub)
	}
}

func mustNotContain(t *testing.T, s, sub string) {
	t.Helper()
	if strings.Contains(s, sub) {
		t.Errorf("unexpected %q", sub)
	}
}

func TestEscapesTextAndTitle(t *testing.T) {
	n := testNote(doc(para(text(`<script>alert(1)</script> & "x"`))))
	n.Title = "<b>t</b>"
	r := render(t, n)
	mustNotContain(t, r.HTML, "<script>alert")
	mustContain(t, r.HTML, "&lt;script&gt;alert(1)&lt;/script&gt; &amp; &quot;x&quot;")
	mustContain(t, r.HTML, "<title>&lt;b&gt;t&lt;/b&gt;</title>")
	mustContain(t, r.HTML, `<base href="/s/`+testSlug+`/">`)
	// The only script is the server's.
	if c := strings.Count(r.HTML, "<script"); c != 1 {
		t.Errorf("%d scripts", c)
	}
	mustContain(t, r.HTML, `<script src="/_/share.js">`)
}

func TestDropsUnsafeLinks(t *testing.T) {
	for _, bad := range []string{"javascript:alert(1)", "file:///etc/passwd"} {
		if h, ok := SafeHref(bad); ok {
			t.Errorf("SafeHref(%q) = %q", bad, h)
		}
	}
	if h, _ := SafeHref("https://example.com/a?b=1"); h != "https://example.com/a?b=1" {
		t.Errorf("got %q", h)
	}
	link := func(href string) jm { return jm{"type": "link", "attrs": jm{"href": href}} }
	r := render(t, testNote(doc(para(text("bad", link("javascript:alert(1)")), text("good", link("https://ok.example"))))))
	mustNotContain(t, r.HTML, "javascript:")
	mustContain(t, r.HTML, `href="https://ok.example/"`)
}

func TestFiles(t *testing.T) {
	r := render(t, testNote(doc(
		jm{"type": "image", "attrs": jm{"attachment": "img1", "alt": "a", "width": 10, "height": 20}},
		jm{"type": "image", "attrs": jm{"attachment": "gone"}},
		jm{"type": "video", "attrs": jm{"file": "abcdef123456.mp4", "name": "v.mp4"}},
		jm{"type": "video", "attrs": jm{"embed": "bilibili", "embedId": "BV1xx411c7mD"}},
		jm{"type": "pdf", "attrs": jm{"file": "0123456789ab.pdf", "name": "a.pdf", "size": 2048}},
		jm{"type": "attachment", "attrs": jm{"file": "fedcba987654.docx", "name": "报告.docx", "size": 10}},
		jm{"type": "attachment", "attrs": jm{"file": "../../etc/passwd", "name": "x"}},
		jm{"type": "htmlBlock", "attrs": jm{"code": "<b>hi</b>"}},
	)))
	byName := map[string]File{}
	var names []string
	for _, f := range r.Files {
		byName[f.Name] = f
		names = append(names, f.Name)
	}
	for _, n := range []string{"img1.png", "abcdef123456.mp4", "0123456789ab.pdf", "fedcba987654.docx"} {
		if _, ok := byName[n]; !ok {
			t.Errorf("no file %s in %v", n, names)
		}
	}
	if slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "..") }) {
		t.Errorf("path escape in %v", names)
	}
	var html *File
	for i := range r.Files {
		if strings.HasSuffix(r.Files[i].Name, ".html") {
			html = &r.Files[i]
		}
	}
	if html == nil || !bytes.Contains(html.Data, []byte("<b>hi</b>")) {
		t.Errorf("html block file: %+v", html)
	}
	if !bytes.Equal(byName["img1.png"].Data, testPNG) {
		t.Error("image bytes")
	}
	if byName["abcdef123456.mp4"].Media != "abcdef123456.mp4" {
		t.Error("video is not a media file")
	}
	mustContain(t, r.HTML, `<img src="f/img1.png"`)
	mustContain(t, r.HTML, `<video src="f/abcdef123456.mp4"`)
	mustContain(t, r.HTML, "player.bilibili.com/player.html?bvid=BV1xx411c7mD")
	mustContain(t, r.HTML, `download="报告.docx"`)
	mustContain(t, r.HTML, `sandbox="allow-scripts allow-popups allow-forms allow-modals"`)
	if len(r.Warnings) != 1 {
		t.Errorf("warnings %v", r.Warnings)
	}
}

func TestTasksCodeTables(t *testing.T) {
	r := render(t, testNote(doc(
		jm{"type": "taskList", "content": []any{jm{"type": "taskItem", "attrs": jm{"checked": true}, "content": []any{para(text("done"))}}}},
		jm{"type": "codeBlock", "attrs": jm{"language": "js"}, "content": []any{text("const a = '<x>';")}},
		jm{"type": "table", "content": []any{jm{"type": "tableRow", "content": []any{
			jm{"type": "tableHeader", "attrs": jm{"colspan": 2}, "content": []any{para(text("h"))}},
		}}}},
	)))
	mustContain(t, r.HTML, `class="task done"`)
	mustContain(t, r.HTML, "hljs-keyword")
	mustContain(t, r.HTML, "&lt;x&gt;")
	mustContain(t, r.HTML, `<th colspan="2">`)
}

func TestJournalWithoutTitleUsesDate(t *testing.T) {
	n := testNote(doc(para(text("x"))))
	n.Title, n.Kind, n.JournalDate = "", "journal", "2026-12-02"
	mustContain(t, render(t, n).HTML, "<h1>2026年12月2日")
}

func TestLinkCardStoredImage(t *testing.T) {
	card := func(attrs jm) jm {
		a := jm{"href": "https://site.com/post", "title": "Post"}
		for k, v := range attrs {
			a[k] = v
		}
		return jm{"type": "linkCard", "attrs": a}
	}
	r := render(t, testNote(doc(card(jm{"image": "", "imageAttachment": "img1"}), card(jm{"image": "https://site.com/og.png"}))))
	mustContain(t, r.HTML, `<img src="f/img1.png"`)
	if len(r.Files) != 1 || r.Files[0].Name != "img1.png" {
		t.Errorf("files %+v", r.Files)
	}
	mustContain(t, r.HTML, `<img src="https://site.com/og.png"`)
}

// Beyond render.test.ts.

func TestCodeWithoutLanguageKeepsText(t *testing.T) {
	// render.ts lost the text here: lowlight's auto-detection returned an
	// empty tree when no language matched.
	r := render(t, testNote(doc(jm{"type": "codeBlock", "content": []any{text("hello world")}})))
	mustContain(t, r.HTML, "<pre><code>hello world</code></pre>")
}

func TestAttachmentErrorStops(t *testing.T) {
	opt := testOpts()
	opt.Attachment = func(string) (*Attachment, error) { return nil, errTest }
	if _, err := Render(testNote(doc(jm{"type": "image", "attrs": jm{"attachment": "x"}})), testSlug, opt); err == nil {
		t.Error("no error")
	}
}

var errTest = errors.New("boom")

func TestPlainTextContent(t *testing.T) {
	r := render(t, testNote("line one\n\n<b>two</b>"))
	mustContain(t, r.HTML, "<p>line one</p><p><br></p><p>&lt;b&gt;two&lt;/b&gt;</p>")
}

func TestHighlight(t *testing.T) {
	for _, c := range []struct{ lang, code, want string }{
		{"js", "const a = '<x>';", `<span class="hljs-keyword">const</span> a = <span class="hljs-string">&#39;&lt;x&gt;&#39;</span>;`},
		{"python", "return 'a' # c", `<span class="hljs-keyword">return</span> <span class="hljs-string">&#39;a&#39;</span> <span class="hljs-comment"># c</span>`},
		{"html", `<div class="a">x</div>`, `<span class="hljs-tag">&lt;<span class="hljs-name">div</span> <span class="hljs-attr">class</span>=<span class="hljs-string">&quot;a&quot;</span>&gt;</span>x<span class="hljs-tag">&lt;/<span class="hljs-name">div</span>&gt;</span>`},
		{"nope", "a < b", "a &lt; b"},
	} {
		if got := Highlight(c.code, c.lang); got != c.want {
			t.Errorf("%s %q:\n got %s\nwant %s", c.lang, c.code, got, c.want)
		}
	}
}

func TestReconcile(t *testing.T) {
	for _, c := range []struct {
		row  ShareRow
		want Action
	}{
		{ShareRow{Public: false, NoteState: "deleted"}, Keep},
		{ShareRow{Public: true, NoteState: "deleted"}, Unpublish},
		{ShareRow{Public: true, NoteState: "missing"}, Unpublish},
		{ShareRow{Public: true, NoteState: "live", Auto: true, NoteUpdatedAt: 5, PublishedAt: 4}, Republish},
		{ShareRow{Public: true, NoteState: "live", Auto: true, NoteUpdatedAt: 4, PublishedAt: 4}, Keep},
		{ShareRow{Public: true, NoteState: "live", Auto: false, NoteUpdatedAt: 5, PublishedAt: 4}, Keep},
	} {
		if got := Reconcile(c.row); got != c.want {
			t.Errorf("%+v: %v, want %v", c.row, got, c.want)
		}
	}
}

func TestPublishHelpers(t *testing.T) {
	s := NewSlug()
	if len(s) != 22 || strings.ContainsAny(s, "+/=") || s == NewSlug() {
		t.Errorf("slug %q", s)
	}
	files := []File{{Name: "a.mp4", Media: "a.mp4"}, {Name: "img.png", Data: []byte{1, 2}}}
	w := WireFiles(files)
	if w[0] != (WireFile{Name: "a.mp4", Media: "a.mp4"}) || w[1] != (WireFile{Name: "img.png", Data: "AQI="}) {
		t.Errorf("wire %+v", w)
	}
	if err := CheckMedia(files, func(string) bool { return true }); err != nil {
		t.Error(err)
	}
	if err := CheckMedia(files, func(string) bool { return false }); err == nil || !strings.Contains(err.Error(), "有 1 个文件") {
		t.Errorf("err %v", err)
	}
	if PageURL("https://s.example", "abc") != "https://s.example/s/abc" {
		t.Error("PageURL")
	}
}

func mermaidDoc(codes ...string) string {
	var blocks []any
	for _, c := range codes {
		blocks = append(blocks, jm{"type": "codeBlock", "attrs": jm{"language": "mermaid"}, "content": []any{text(c)}})
	}
	return doc(blocks...)
}

func TestMermaidShowsAsAPictureForEachLook(t *testing.T) {
	opt := testOpts()
	var asked []string
	opt.Chart = func(code string, dark bool) (*Chart, error) {
		asked = append(asked, code)
		if code == "bad" {
			return nil, nil
		}
		png := []byte("light " + code)
		if dark {
			png = []byte("dark " + code)
		}
		return &Chart{PNG: png, Width: 320, Height: 180.4}, nil
	}
	r, err := Render(testNote(mermaidDoc("graph TD; A-->B", "bad", "graph TD; A-->B")), testSlug, opt)
	if err != nil {
		t.Fatal(err)
	}
	light, dark := ChartName([]byte("light graph TD; A-->B")), ChartName([]byte("dark graph TD; A-->B"))
	fig := `<figure class="chart"><picture><source media="(prefers-color-scheme:dark)" srcset="f/` + dark + `" width="320" height="180">` +
		`<img src="f/` + light + `" alt="图表" width="320" height="180" loading="lazy"></picture></figure>`
	if strings.Count(r.HTML, fig) != 2 {
		t.Errorf("the diagram is not there twice:\n%s", r.HTML)
	}
	// Code that describes no diagram stays code, and says nothing.
	mustContain(t, r.HTML, `<pre data-lang="mermaid"><code>bad</code></pre>`)
	// Its code is nowhere in the page, the link preview's text included.
	mustNotContain(t, r.HTML, "graph TD")
	if len(r.Files) != 2 || r.Files[0].Name != light || r.Files[1].Name != dark || string(r.Files[1].Data) != "dark graph TD; A-->B" {
		t.Errorf("files %+v", r.Files)
	}
	if r.Undrawn || len(r.Warnings) != 0 {
		t.Errorf("undrawn %v, warnings %v", r.Undrawn, r.Warnings)
	}
	// Each code is drawn once: light, dark, and the bad one's light.
	if !slices.Equal(asked, []string{"graph TD; A-->B", "graph TD; A-->B", "bad"}) {
		t.Errorf("asked %q", asked)
	}
	if !nameOK.MatchString(light) {
		t.Errorf("name %q", light)
	}
}

func TestMermaidStaysCodeWithNothingToDrawOn(t *testing.T) {
	// No drawer at all: code, and nothing to say.
	r := render(t, testNote(mermaidDoc("graph TD; A-->B")))
	mustContain(t, r.HTML, `<pre data-lang="mermaid"><code>graph TD; A--&gt;B</code></pre>`)
	if r.Undrawn || len(r.Warnings) != 0 || len(r.Files) != 0 {
		t.Errorf("undrawn %v, warnings %v, files %v", r.Undrawn, r.Warnings, r.Files)
	}
	// A drawer that fails: code, a warning, and it is asked once.
	opt := testOpts()
	asked := 0
	opt.Chart = func(string, bool) (*Chart, error) {
		asked++
		return nil, errors.New("no editor page")
	}
	r, err := Render(testNote(mermaidDoc("graph TD; A-->B", "graph LR; C-->D")), testSlug, opt)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, r.HTML, `<code>graph TD; A--&gt;B</code>`)
	mustContain(t, r.HTML, `<code>graph LR; C--&gt;D</code>`)
	mustNotContain(t, r.HTML, "<figure")
	if !r.Undrawn || !slices.Equal(r.Warnings, []string{UndrawnChartWarning}) || asked != 1 || len(r.Files) != 0 {
		t.Errorf("undrawn %v, warnings %v, asked %d, files %v", r.Undrawn, r.Warnings, asked, r.Files)
	}
	// One look drawn and the other not: no half of a diagram.
	opt.Chart = func(code string, dark bool) (*Chart, error) {
		if dark {
			return nil, errors.New("gone")
		}
		return &Chart{PNG: testPNG, Width: 10, Height: 10}, nil
	}
	if r, err = Render(testNote(mermaidDoc("graph TD; A-->B")), testSlug, opt); err != nil {
		t.Fatal(err)
	}
	mustNotContain(t, r.HTML, "<figure")
	if !r.Undrawn || len(r.Files) != 0 {
		t.Errorf("undrawn %v, files %v", r.Undrawn, r.Files)
	}
}

package gui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"daily-notebook/internal/store"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// testPNG is a picture of w by h pixels, a ramp of colors.
func testPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x * 255 / w), 120, uint8(y * 255 / h), 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// pictureNote opens a note of a line, a picture of w by h pixels whose
// block says attrs of its size, and a line.
func pictureNote(t *testing.T, a *App, w, h int, attrs string) (id string, tt *ui.Tester, nd *nativeDoc) {
	t.Helper()
	att, err := a.Store.SaveAttachment(store.AttachmentInput{Mime: "image/png", Data: testPNG(w, h), Width: int64(w), Height: int64(h)})
	if err != nil {
		t.Fatal(err)
	}
	block := `{"type":"image","attrs":{"attachment":"` + att + `","src":null,"alt":"渐变",` + attrs + `}}`
	doc := `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"上面"}]},` + block + `,{"type":"paragraph","content":[{"type":"text","text":"下面"}]}]}`
	id, _ = a.Store.CreateNote(store.NewNote{Title: "带图"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "上面\n下面", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt = newTester(a)
	tt.Frame()
	tt.Frame()
	tt.Image() // drawn: the picture knows where it is
	nd = a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.images) != 1 || nd.images[0].bmp == nil {
		t.Fatalf("the picture was not read: %+v", nd)
	}
	return id, tt, nd
}

// hoverPicture rests the pointer on the document's picture.
func hoverPicture(tt *ui.Tester, nd *nativeDoc) ui.Rect {
	r := nd.images[0].rect
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	tt.Frame()
	tt.Frame()
	tt.Image()
	return nd.images[0].rect
}

// TestNativeImageWhole: a picture whose block has no size, as one pasted
// from Markdown, shows whole, in its own shape, not cut to a place of
// another; and at its own width.
func TestNativeImageWhole(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	_, tt, nd := pictureNote(t, a, 400, 100, `"width":0,"height":0,"widthPct":null`)
	img := nd.images[0]
	if r := img.rect; r.W < 399 || r.W > 401 || r.H < 99 || r.H > 101 {
		t.Fatalf("a 400 by 100 picture shows at %+v", r)
	}
	// Its right edge is the picture's, not a cut through its middle: the
	// ramp's last column is red all the way.
	frame := tt.Image()
	scale := float32(frame.Bounds().Dx()) / 1280
	px := frame.RGBAAt(int((img.rect.X+img.rect.W-3)*scale), int((img.rect.Y+img.rect.H/2)*scale))
	if px.R < 230 {
		t.Errorf("the right edge shows %v, not the picture's", px)
	}
	snapshot(t, tt, "native-picture-whole")

	// A size the block has wrong: the picture's own shape still.
	b := newTestApp(t, "light")
	_, _, nd = pictureNote(t, b, 400, 100, `"width":400,"height":400,"widthPct":null`)
	if r := nd.images[0].rect; r.W < 399 || r.W > 401 || r.H < 99 || r.H > 101 {
		t.Errorf("a 400 by 100 picture said square shows at %+v", r)
	}
}

// TestNativeImageMissing: a picture not here says so, in a low place.
func TestNativeImageMissing(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	doc := `{"type":"doc","content":[{"type":"image","attrs":{"attachment":"gone","src":null,"alt":"","width":0,"height":0,"widthPct":null}},{"type":"paragraph"}]}`
	id, _ := a.Store.CreateNote(store.NewNote{Title: "缺图"})
	_ = a.Store.SaveNoteContent(id, store.NoteContentPatch{Content: doc, Plain: "", OpenTasks: []string{}})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	tt.Frame()
	tt.Image()
	nd := a.nativeDocs()["note:"+id]
	if nd == nil || len(nd.images) != 1 || !nd.images[0].missing() {
		t.Fatalf("pictures %+v", nd)
	}
	if r := nd.images[0].rect; r.H != nativeImageHold {
		t.Errorf("a missing picture's place %+v", r)
	}
	snapshot(t, tt, "native-picture-missing")
}

// fakeImages stands for the system's panels and the web.
type fakeImages struct {
	pick  []string
	saved map[string][]byte
}

func (f *fakeImages) Pick(context.Context) ([]string, error) { return f.pick, nil }
func (f *fakeImages) Save(_ context.Context, name string, data []byte) (string, error) {
	if f.saved == nil {
		f.saved = map[string][]byte{}
	}
	f.saved[name] = data
	return "/tmp/" + name, nil
}
func (f *fakeImages) Fetch(context.Context, string) (string, []byte, error) {
	return "image/png", testPNG(8, 8), nil
}

func withImages(a *App, f *fakeImages) {
	a.Svc.Get = func(name string) any {
		if name == "images" {
			return f
		}
		return nil
	}
}

// buttonCenter is the middle of the element named name.
func buttonCenter(t *testing.T, tt *ui.Tester, name string) (float32, float32) {
	t.Helper()
	info, ok := tt.Access(name)
	if !ok {
		t.Fatalf("nothing is named %q", name)
	}
	return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2
}

// TestNativeImageBar: the pointer on a picture shows its bar, which looks
// at it large, copies it as a PNG, saves it under its name and deletes it;
// a double click looks at it large too.
func TestNativeImageBar(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	files := &fakeImages{}
	withImages(a, files)
	id, tt, nd := pictureNote(t, a, 400, 200, `"width":400,"height":200,"widthPct":null`)
	if _, ok := tt.Access("复制图片"); ok {
		t.Fatal("the bar shows with the pointer elsewhere")
	}
	r := hoverPicture(tt, nd)
	snapshot(t, tt, "native-picture-bar")
	for _, name := range []string{"查看大图", "复制图片", "另存为…", "删除图片", "调整图片宽度"} {
		info, ok := tt.Access(name)
		if !ok {
			t.Fatalf("no %s on the picture", name)
		}
		if b := info.Bounds; b.X < r.X || b.X+b.W > r.X+r.W+8 || b.Y < r.Y || b.Y+b.H > r.Y+r.H {
			t.Errorf("%s at %+v, off the picture at %+v", name, b, r)
		}
	}
	click := func(name string) {
		x, y := buttonCenter(t, tt, name)
		tt.Move(x, y)
		tt.Frame()
		tt.ClickAt(x, y)
		tt.Frame()
		tt.Frame()
	}

	// Large, then closed with Escape; and by a double click, closed with a
	// click.
	click("查看大图")
	if a.lightbox().src == nil {
		t.Fatal("查看大图 opened nothing")
	}
	tt.Image()
	snapshot(t, tt, "native-picture-large")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.lightbox().src != nil {
		t.Fatal("Escape left the picture large")
	}
	settle(tt)
	hoverPicture(tt, nd)
	tt.ClickAt(r.X+40, r.Y+r.H-20)
	tt.ClickAt(r.X+40, r.Y+r.H-20)
	tt.Frame()
	if a.lightbox().src == nil {
		t.Fatal("a double click opened nothing")
	}
	tt.Frame()
	tt.ClickAt(20, 20)
	tt.Frame()
	if a.lightbox().src != nil {
		t.Fatal("a click left the picture large")
	}
	settle(tt)

	hoverPicture(tt, nd)
	click("复制图片")
	if b, err := tt.ClipboardData().Read(transfer.PNG); err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
		t.Errorf("the clipboard has no PNG: %v", err)
	}
	if !tt.HasText("已复制图片") {
		t.Errorf("no toast: %q", tt.Texts())
	}
	hoverPicture(tt, nd)
	click("另存为…")
	if len(files.saved["渐变.png"]) == 0 {
		t.Errorf("saved %v", files.saved)
	}

	hoverPicture(tt, nd)
	click("删除图片")
	pause(tt)
	n, _ := a.Store.GetNote(id)
	if strings.Contains(n.Content, `"type":"image"`) || strings.Count(n.Content, `"type":"paragraph"`) != 2 {
		t.Errorf("after 删除图片: %s", n.Content)
	}
	if _, ok := tt.Access("删除图片"); ok {
		t.Error("the bar stayed after its picture went")
	}
	// Undo brings it back, read as it was.
	clickAccess(t, tt, "正文")
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	tt.Frame()
	if len(nd.images) != 1 || nd.images[0].bmp == nil {
		t.Errorf("undo: %+v", nd.images)
	}
}

// TestNativeImageWidth: dragging a picture's right edge sets its width in
// whole % of the column, as does the context menu, which also gives it its
// own size back; each is a step of undo.
func TestNativeImageWidth(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	id, tt, nd := pictureNote(t, a, 400, 200, `"width":400,"height":200,"widthPct":null`)
	r := hoverPicture(tt, nd)
	x, y := buttonCenter(t, tt, "调整图片宽度")
	tt.Press(x, y)
	tt.Frame()
	for _, dx := range []float32{-20, -60, -100} {
		tt.Move(x+dx, y+5)
		tt.Frame()
	}
	tt.Image()
	if nd.images[0].pct == 0 {
		t.Fatal("the edge dragged nothing")
	}
	if w := nd.images[0].rect.W; w < r.W-104 || w > r.W-96 {
		t.Errorf("dragged 100 narrower, from %v to %v", r.W, w)
	}
	snapshot(t, tt, "native-picture-drag")
	tt.Release(x-100, y+5)
	tt.Frame()
	tt.Frame()
	pause(tt)
	want := int((r.W-100)/nd.colW*100 + 0.5)
	n, _ := a.Store.GetNote(id)
	if !strings.Contains(n.Content, `"width":400,"height":200,"widthPct":`+strconv.Itoa(want)+`}`) {
		t.Errorf("after the drag, want %d%%: %s", want, n.Content)
	}
	tt.Image()
	img := nd.images[0]
	if img.bmp == nil {
		t.Error("the picture is read again after a change of width")
	}
	if w := img.rect.W; w < nd.colW*float32(want)/100-1 || w > nd.colW*float32(want)/100+1 || img.rect.H < w/2-1 || img.rect.H > w/2+1 {
		t.Errorf("at %d%% of %v it shows at %+v", want, nd.colW, img.rect)
	}

	// The context menu: the column's whole width, then its own again.
	menu := func(item string) {
		r := nd.images[0].rect
		tt.RightClickAt(r.X+30, r.Y+r.H-20)
		tt.Frame()
		if err := tt.ChooseMenuItem("宽度", item); err != nil {
			t.Fatalf("%v: %q", err, tt.Menu())
		}
		tt.Frame()
		tt.Frame()
		pause(tt)
		tt.Image()
	}
	menu("100%")
	if n, _ = a.Store.GetNote(id); !strings.Contains(n.Content, `"widthPct":100}`) {
		t.Errorf("after 100%%: %s", n.Content)
	}
	if w := nd.images[0].rect.W; w < nd.colW-1 || w > nd.colW+1 {
		t.Errorf("at 100%% it is %v wide in a column of %v", w, nd.colW)
	}
	menu("原始大小")
	if n, _ = a.Store.GetNote(id); !strings.Contains(n.Content, `"widthPct":null}`) {
		t.Errorf("after 原始大小: %s", n.Content)
	}
	if w := nd.images[0].rect.W; w < 399 || w > 401 {
		t.Errorf("at its own size it is %v wide", w)
	}
	clickAccess(t, tt, "正文")
	tt.Key(ui.Cmd, ui.KeyZ)
	tt.Frame()
	pause(tt)
	if n, _ = a.Store.GetNote(id); !strings.Contains(n.Content, `"widthPct":100}`) {
		t.Errorf("after undo: %s", n.Content)
	}
}

// TestNativeImageAdd: pictures come in from the / menu's 图片, pasted from
// the clipboard and dropped from Finder, each stored as an attachment with
// its size, on a line of its own.
func TestNativeImageAdd(t *testing.T) {
	nativeOn(t)
	a := newTestApp(t, "light")
	dir := t.TempDir()
	file := filepath.Join(dir, "合影.png")
	if err := os.WriteFile(file, testPNG(300, 150), 0o644); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dir, "说明.txt")
	_ = os.WriteFile(notes, []byte("x"), 0o644)
	withImages(a, &fakeImages{pick: []string{file}})
	id, _ := a.Store.CreateNote(store.NewNote{Title: "加图"})
	a.Go(SecNotes)
	a.OpenNote(id, false)
	tt := newTester(a)
	tt.Frame()
	clickAccess(t, tt, "正文")
	nd := a.nativeDocs()["note:"+id]
	count := func(want int, what string) string {
		t.Helper()
		tt.Frame()
		tt.Frame()
		pause(tt)
		n, _ := a.Store.GetNote(id)
		if c := strings.Count(n.Content, `"type":"image"`); c != want {
			t.Fatalf("%s: %d pictures in %s", what, c, n.Content)
		}
		if len(nd.images) != want || nd.images[want-1].bmp == nil {
			t.Fatalf("%s: read %+v", what, nd.images)
		}
		return n.Content
	}

	tt.Type("开头")
	tt.Key(0, ui.KeyEnter)
	tt.Type("/tupian")
	tt.Frame()
	if !tt.HasText("图片") {
		t.Fatalf("no 图片 in the menu: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	content := count(1, "the / menu")
	if !strings.Contains(content, `"src":null,"alt":"合影","width":300,"height":150,"widthPct":null}}`) || strings.Contains(content, "tupian") {
		t.Errorf("the / menu's picture: %s", content)
	}
	tt.Image()
	if r := nd.images[0].rect; r.W < 299 || r.W > 301 || r.H < 149 || r.H > 151 {
		t.Errorf("it shows at %+v", r)
	}

	// Pasted: a screenshot on the clipboard.
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, testPNG(120, 60)))))
	tt.Key(ui.Cmd, ui.KeyV)
	content = count(2, "a paste")
	if !strings.Contains(content, `"alt":"","width":120,"height":60,"widthPct":null}}`) {
		t.Errorf("the pasted picture: %s", content)
	}
	// Text that comes with a picture of it pastes as text.
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, testPNG(10, 10)), transfer.Bytes(transfer.Text, []byte("表格里的字")))))
	tt.Key(ui.Cmd, ui.KeyV)
	if content = count(2, "a paste of text"); !strings.Contains(content, "表格里的字") {
		t.Errorf("the text was not pasted: %s", content)
	}

	// Dropped from Finder: the picture goes in, the other file doesn't.
	tt.Image()
	info, _ := tt.Access("正文")
	if !tt.DropFiles(info.Bounds.X+40, info.Bounds.Y+10, file, notes) {
		t.Fatal("the page took no files")
	}
	count(3, "a drop")
	snapshot(t, tt, "native-picture-added")
	if !tt.DropFiles(info.Bounds.X+40, info.Bounds.Y+10, notes) {
		t.Fatal("the page took no files")
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("这种文件暂时要在网页编辑器中插入") {
		t.Errorf("no word about a file that is the page's: %q", tt.Texts())
	}
}

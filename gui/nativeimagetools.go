package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

// The pictures' tools in the native editor, as the page's image block has
// them and a little more: over the picture under the pointer, a bar to look
// at it large (a double click does too), copy it, save it and delete it,
// and its right edge to drag it wider or narrower; the same in its context
// menu, with widths to pick. Pictures come in from the "/" menu, pasted, or
// dropped from Finder, stored as the page stores them (lib/images.ts).

// ImagesAPI is what the pictures need outside the window, as package
// main's Images: the system's panels to pick pictures and to save one, and
// a web picture's bytes.
type ImagesAPI interface {
	Pick(ctx context.Context) ([]string, error)
	Save(ctx context.Context, name string, data []byte) (string, error)
	Fetch(ctx context.Context, url string) (mime string, data []byte, err error)
}

func (a *App) imagesAPI() ImagesAPI { return svcOf[ImagesAPI](a, "images") }

// picTools is the state of a document's picture tools.
type picTools struct {
	over      *nativeImage // the picture the bar shows on
	barHover  bool         // the pointer is on the bar
	drag      *nativeImage // the picture whose edge is dragged
	grab      float32      // where in the edge's handle the pointer took it
	clicked   *nativeImage // the picture last clicked, at clickedAt: another click then is a double one
	clickedAt time.Time
}

// The bar's buttons are 24 square, 2 apart, in 2 of padding and a border.
const (
	picBtn  = 24
	picBarH = picBtn + 2*2 + 2
	picBarW = 4*picBtn + 3*2 + 2*2 + 2
)

// picWidths are the widths the context menu offers, in % of the column; 0
// is the picture's own.
var picWidths = []float32{0, 25, 50, 75, 100}

// nativePictureTools follows the pointer over the pictures and builds the
// bar and the edge of the one under it. box holds the text's editor, ed;
// the pane shows box from shownTop down; colW is the text's column.
func (a *App) nativePictureTools(c *ui.Context, nd *nativeDoc, box, ed ui.Element, shownTop, colW float32) {
	pt := &nd.pic
	if len(nd.images) == 0 {
		*pt = picTools{}
		return
	}
	// The pictures in view: one scrolled out keeps the place it was last
	// drawn at.
	live := map[*richtext.Attachment]bool{}
	t := nd.rt.Text()
	for _, b := range nd.rt.VisibleParagraphs() {
		if b.Start < t.Len() {
			if att := t.AttributesAt(b.Start).Attachment; att != nil {
				live[att] = true
			}
		}
	}
	origin := box.Bounds()
	px, py, over := box.PointerPosition()
	x, y := origin.X+px, origin.Y+py
	var hover *nativeImage
	for _, img := range nd.images {
		img.live = live[img.att]
		if r := img.rect; over && img.live && x >= r.X && y >= r.Y && x < r.X+r.W && y < r.Y+r.H {
			hover = img
		}
	}
	// A double click looks at it large: two clicks on it within the
	// system's half second, in one frame or two, since the editor, which
	// takes the pointer for its selection, reports single ones.
	if hover != nil && ed.Clicked() {
		now := c.Now()
		if (ed.Clicks() >= 2 || pt.clicked == hover && now.Sub(pt.clickedAt) < 500*time.Millisecond) && hover.bmp != nil {
			pt.clicked = nil
			a.zoomImage(hover)
		} else {
			pt.clicked, pt.clickedAt = hover, now
		}
	}
	pic := hover
	switch {
	case pt.drag != nil:
		pic = pt.drag // the edge follows the pointer wherever it goes
	case pic == nil && pt.barHover && pt.over != nil && pt.over.live:
		pic = pt.over // on the bar's part outside a small picture
	}
	if pic != nil && (nd.pics[pic.att] != pic || attachmentAt(t, pic.att) < 0) {
		pic = nil // gone, as by undo
	}
	if pic != pt.over {
		pt.over = pic
		a.Invalidate()
	}
	if pic == nil {
		pt.barHover, pt.drag = false, nil
		return
	}
	p := a.P()
	r := pic.rect
	left, top := r.X-origin.X, r.Y-origin.Y

	// The edge: a handle inside the picture's right side, which drags it
	// to a width in whole % of the column.
	edge := ui.Box(c.Key("pic-edge")).Absolute().Left(left + r.W - 14).Top(top).Width(20).Height(r.H).
		Cursor(ui.CursorResizeEW).Label("调整图片宽度").ZIndex(2)
	edge.Draw(func(g *ui.Painter, er ui.Rect) {
		h := min(40, er.H-16)
		if h < 12 {
			return
		}
		pill := ui.Rect{X: er.X + 4, Y: er.Y + (er.H-h)/2, W: 4, H: h}
		g.Fill(pill, ui.RGBA(255, 255, 255, 0.95), 2)
		g.Stroke(pill, ui.RGBA(0, 0, 0, 0.3), 2, 1)
	})
	if _, _, moved := edge.Dragged(); moved && colW > 0 {
		if pt.drag != pic {
			pt.drag, pt.grab = pic, x-(r.X+r.W)
		}
		pct := float32(int((x-pt.grab-r.X)/colW*100 + 0.5))
		if pct = max(10, min(100, pct)); pct != pic.pct {
			pic.pct = pct
			a.Invalidate()
		}
	} else if pt.drag == pic && !edge.Pressed() {
		// Let go: the width is the block's from now.
		pct := pic.pct
		pt.drag, pic.pct = nil, 0
		if cur := pic.at.WidthPct; pct > 0 && (cur == nil || *cur != pct) {
			a.setImageWidth(nd, pic, pct, colW)
		}
		a.Invalidate()
		return
	}
	if pt.drag != nil {
		return // no bar while the edge is dragged
	}

	// The bar, inside the picture's top right, under the pane's top when
	// the picture's own is scrolled out; from the left of a picture
	// narrower than it.
	barTop := max(top+8, shownTop+8)
	barTop = min(barTop, top+r.H-picBarH-8)
	barTop = max(barTop, top+min(8, max(0, (r.H-picBarH)/2)))
	bar := ui.Row(c.Key("pic-bar")).Absolute().Top(barTop).Gap(2).Padding(2).Radius(RadiusSm).
		Background(p.BgMain).Border(1, p.Border).Shadow(0, 2, 8, 0, ui.RGBA(0, 0, 0, 0.12)).AlignItems(ui.Center).ZIndex(3)
	if r.W >= picBarW+16 {
		bar.Left(left + r.W - 8 - picBarW)
	} else {
		bar.Left(left)
	}
	svc := c.Services()
	bar.Children(func() {
		btn := func(icon, tip string) bool {
			b := ui.ButtonBase(c.Key("pic-"+icon)).Size(picBtn, picBtn).Radius(RadiusSm).AlignItems(ui.Center).
				Justify(ui.Center).Label(tip).Tooltip(tip).TabStop(false)
			color := p.Text2
			if b.Hovered() {
				b.Background(p.Hover)
				color = p.Text
			}
			b.Children(func() { ui.Icon(c, Icon(icon)).Size(14, 14).TextColor(color) })
			return b.Clicked()
		}
		if btn("maximize-2", "查看大图") && pic.bmp != nil {
			a.zoomImage(pic)
		}
		if btn("copy", "复制图片") {
			a.copyImage(svc, pic)
		}
		if btn("download", "另存为…") {
			a.saveImage(pic)
		}
		if btn("trash-2", "删除图片") {
			a.deleteImage(nd, pic)
		}
	})
	pt.barHover = bar.Hovered()
}

// pictureMenu is the context menu's part for the picture the caret is at,
// as a right-click puts it there.
func (a *App) pictureMenu(c *ui.Context, m *ui.Menu, nd *nativeDoc) bool {
	img := nd.pics[caretAttachment(nd.rt)]
	if img == nil {
		return false
	}
	svc := c.Services()
	if nlIcon(m.Item("查看大图").ID("pic-zoom").Disabled(img.bmp == nil), "maximize-2").Chosen() {
		a.zoomImage(img)
	}
	nlIcon(m.Submenu("宽度", func(m *ui.Menu) {
		cur := float32(0)
		if img.at.WidthPct != nil {
			cur = *img.at.WidthPct
		}
		for _, pct := range picWidths {
			label := "原始大小"
			if pct > 0 {
				label = strconv.Itoa(int(pct)) + "%"
			}
			if m.Item(label).ID("pic-width-" + label).Radio(cur == pct).Chosen() {
				a.setImageWidth(nd, img, pct, nd.colW)
			}
		}
	}), "scaling")
	m.Separator()
	if nlIcon(m.Item("复制图片").ID("pic-copy"), "copy").Chosen() {
		a.copyImage(svc, img)
	}
	if nlIcon(m.Item("另存为…").ID("pic-save"), "download").Chosen() {
		a.saveImage(img)
	}
	if nlIcon(m.Item("删除图片").ID("pic-delete"), "trash-2").Chosen() {
		a.deleteImage(nd, img)
	}
	return true
}

// setImageWidth shows a picture pct of the column wide, or at its own size
// when pct is 0, as one step of undo: its block is written again, and the
// picture read goes on with the block's new attachment.
func (a *App) setImageWidth(nd *nativeDoc, img *nativeImage, pct, colW float32) {
	at := attachmentAt(nd.rt.Text(), img.att)
	data, ok := img.att.Data.(richdoc.Block)
	if at < 0 || !ok {
		return
	}
	para := richdoc.Carry(richdoc.WithImageWidth(json.RawMessage(data), float64(pct)))
	next := *img
	next.att, next.pct = para.Runs[0].Attributes.Attachment, 0
	next.at.WidthPct = nil
	if pct > 0 {
		next.at.WidthPct = &pct
	}
	a.adoptImage(nd, &next)
	if colW <= 0 {
		colW = nativeTextW(a.WideDoc)
	}
	next.att.Width, next.att.Height = next.box(colW)
	nd.rt.Edit(func(e *richtext.Edit) {
		anchor, caret := e.Selection()
		e.Replace(at, at+1, richtext.TextOf(para))
		e.Select(anchor, caret)
	})
	a.nativeEdited(nd)
}

// deleteImage takes a picture out of the text, with its line.
func (a *App) deleteImage(nd *nativeDoc, img *nativeImage) {
	t := nd.rt.Text()
	at := attachmentAt(t, img.att)
	if at < 0 {
		return
	}
	start, end := at, at+1
	switch {
	case end < t.Len():
		end++ // the line's end with it
	case start > 0:
		start-- // the last line: the end of the one before
	}
	nd.rt.Edit(func(e *richtext.Edit) {
		e.Replace(start, end, richtext.NewText(""))
		e.Select(start, start)
	})
	nd.pic = picTools{}
	a.nativeEdited(nd)
}

// nativeEdited notes an edit the app made in the document, which the
// editor's Changed doesn't report: the pane's next frame has it saved.
func (a *App) nativeEdited(nd *nativeDoc) {
	nd.slash.picked = true
	a.Invalidate()
}

// ---- Looking at a picture large

// lightbox is the picture shown large over the window.
type lightbox struct {
	src  ui.ImageSource
	name string
}

func init() {
	registerOverlay(45, func(a *App, c *ui.Context) { a.lightboxOverlay(c) })
}

func (a *App) lightbox() *lightbox {
	return Local(a, "lightbox", func() *lightbox { return &lightbox{} })
}

// zoomImage shows a picture large.
func (a *App) zoomImage(img *nativeImage) {
	lb := a.lightbox()
	lb.src, lb.name = img.bmp, img.name()
	a.Invalidate()
}

// lightboxOverlay is .lightbox: the picture at its own size, or as large
// as fits with 48 around it, on the window dimmed; a click or Escape
// closes it.
func (a *App) lightboxOverlay(c *ui.Context) {
	lb := a.lightbox()
	if lb.src == nil {
		return
	}
	ui.Overlay(c, func() {
		back := ui.Box(c.Key("lightbox")).Absolute().Left(0).Top(0).Right(0).Bottom(0).Padding(48).
			Background(ui.RGBA(0, 0, 0, 0.78)).Cursor(ui.CursorZoomOut).AlignItems(ui.Stretch).
			Role(ui.RoleDialog).Label("查看大图").Modal()
		enter(c, back, ui.Pose{Fade: 1}, 0)
		back.Transition(dialogExit)
		back.Children(func() {
			ui.Image(c, lb.src).Grow(1).MinHeight(0).MinWidth(0).Fit(ui.ScaleDown).Label(lb.name)
		})
		if back.Clicked() || back.OverlayShortcut(0, ui.KeyEscape) {
			lb.src = nil
			a.Invalidate()
		}
	})
}

// ---- Copying and saving a picture

// imageData is a picture's bytes as they are stored, or as its site sends
// them.
func (a *App) imageData(img *nativeImage) (mime string, data []byte, err error) {
	switch {
	case img.attID != "":
		att, err := a.Store.GetAttachment(img.attID)
		if err != nil || att == nil || len(att.Data) == 0 {
			return "", nil, errors.New("图片未同步")
		}
		return att.Mime, att.Data, nil
	case img.src != "":
		api := a.imagesAPI()
		if api == nil {
			return "", nil, errors.New("图片不可用")
		}
		return api.Fetch(context.Background(), img.src)
	}
	return "", nil, errors.New("图片不可用")
}

// imageWork reads a picture's bytes and runs fn on them, away from the
// window, as a web picture is downloaded first; then tells what went wrong,
// or done, and runs then, if any, in the window.
func (a *App) imageWork(img *nativeImage, fn func(mime string, data []byte) (done string, then func(), err error)) {
	run := func() {
		mime, data, err := a.imageData(img)
		done, then := "", func() {}
		if err == nil {
			var t func()
			if done, t, err = fn(mime, data); t != nil {
				then = t
			}
		}
		a.Update(func() {
			if err != nil {
				a.Toast(err.Error())
				return
			}
			then()
			if done != "" {
				a.Toast(done)
			}
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
}

// copyImage puts a picture on the clipboard, as a PNG, which every app
// pastes.
func (a *App) copyImage(svc ui.Services, img *nativeImage) {
	a.imageWork(img, func(mime string, data []byte) (string, func(), error) {
		if mime != "image/png" {
			m, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return "", nil, errors.New("这种图片无法复制")
			}
			var buf bytes.Buffer
			if err := png.Encode(&buf, m); err != nil {
				return "", nil, errors.New("这种图片无法复制")
			}
			data = buf.Bytes()
		}
		return "已复制图片", func() {
			svc.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, data))))
		}, nil
	})
}

// imageExts are the file name extensions of the pictures' types.
var imageExts = map[string]string{
	"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp",
	"image/svg+xml": ".svg", "image/bmp": ".bmp", "image/tiff": ".tiff", "image/avif": ".avif", "image/heic": ".heic",
}

// saveImage asks where to save a picture, under its name.
func (a *App) saveImage(img *nativeImage) {
	api := a.imagesAPI()
	if api == nil {
		a.Toast("图片不可用")
		return
	}
	a.imageWork(img, func(mime string, data []byte) (string, func(), error) {
		name := img.name()
		if ext := imageExts[mime]; ext != "" && !strings.EqualFold(filepath.Ext(name), ext) {
			name += ext
		}
		if p, err := api.Save(context.Background(), name, data); err != nil || p == "" {
			return "", nil, err
		}
		return "已另存", nil, nil
	})
}

// ---- Adding pictures

// newPicture is a picture to put in a note: its name, type and bytes.
type newPicture struct {
	name, mime string
	data       []byte
}

// imageFile reports whether a file is a picture, by its name.
func imageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".svg", ".avif", ".heic":
		return true
	}
	return false
}

// readPictures reads the pictures among files: their names without the
// extension, as the page names them, and their types by the extension, or
// by what their bytes say.
func readPictures(paths []string) ([]newPicture, error) {
	var out []newPicture
	var failed error
	for _, path := range paths {
		if !imageFile(path) {
			continue
		}
		data, err := os.ReadFile(path)
		base := filepath.Base(path)
		if err != nil {
			failed = errors.New("无法读取图片「" + base + "」")
			continue
		}
		typ, _, _ := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(path))))
		if !strings.HasPrefix(typ, "image/") {
			typ = http.DetectContentType(data)
		}
		out = append(out, newPicture{name: strings.TrimSuffix(base, filepath.Ext(base)), mime: typ, data: data})
	}
	return out, failed
}

// addPictures stores the pictures read gives, away from the window, as a
// large one is scaled down first, and puts them in the document at the
// caret, if a pane still shows it.
func (a *App) addPictures(nd *nativeDoc, read func() ([]newPicture, error)) {
	run := func() {
		pics, err := read()
		var blocks []richtext.Paragraph
		for _, pic := range pics {
			in, perr := mcptools.PrepareImage(pic.mime, pic.data)
			if perr == nil {
				var id string
				if id, perr = a.Store.SaveAttachment(in); perr == nil {
					blocks = append(blocks, richdoc.Carry(richdoc.NewImage(id, pic.name, in.Width, in.Height)))
					continue
				}
			}
			err = errors.New("无法读取图片「" + pic.name + "」")
		}
		a.Update(func() {
			if err != nil {
				a.Toast(err.Error())
			}
			if len(blocks) == 0 {
				return
			}
			for _, open := range a.nativeDocs() {
				if open == nd {
					insertBlocks(nd.rt, blocks...)
					a.nativeEdited(nd)
				}
			}
		})
	}
	if a.Win == nil {
		run() // at once in tests, with no window
	} else {
		go run()
	}
}

// insertBlocks puts blocks carried whole in the caret's line when it is
// empty, else after it, each on a line of its own, with a line after them
// to go on in, where the caret goes; and returns where the first is.
func insertBlocks(d *richtext.Document, blocks ...richtext.Paragraph) int {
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
	at, n := start, len(blocks)
	d.Edit(func(e *richtext.Edit) {
		if start == end {
			e.Replace(start, end, richtext.TextOf(append(blocks[:n:n], richtext.Paragraph{})...))
		} else {
			e.Replace(end, end, richtext.TextOf(append(append([]richtext.Paragraph{{}}, blocks...), richtext.Paragraph{})...))
			at = end + 1
		}
		// Lines inserted take the style of the line they go into: the
		// pictures' and the one after them are plain.
		e.FormatParagraphs(at, at+2*n, plainPara)
		e.Select(at+2*n, at+2*n)
	})
	return at
}

// pickImages asks for pictures with the system's panel and puts them in
// the document.
func (a *App) pickImages(nd *nativeDoc) {
	api := a.imagesAPI()
	if api == nil {
		a.Toast("无法选择图片")
		return
	}
	a.addPictures(nd, func() ([]newPicture, error) {
		paths, err := api.Pick(context.Background())
		if err != nil {
			return nil, err
		}
		return readPictures(paths)
	})
}

// dropFiles puts the pictures among files dropped on the page in the
// document; the page's other files, as videos, stay the page's.
func (a *App) dropFiles(nd *nativeDoc, paths []string) {
	var pics []string
	for _, p := range paths {
		if imageFile(p) {
			pics = append(pics, p)
		}
	}
	if len(pics) == 0 {
		a.Toast("暂时只支持插入图片")
		return
	}
	a.addPictures(nd, func() ([]newPicture, error) { return readPictures(pics) })
}

// pasteImage pastes a picture on the clipboard, a screenshot or one copied
// from another app, or picture files copied in Finder, reporting whether it
// did; false leaves the paste to the editor. Text that comes with a
// picture of it, as a spreadsheet's cells, pastes as text.
func (a *App) pasteImage(svc ui.Services, nd *nativeDoc) bool {
	d := svc.ReadClipboardData(richtext.Format, transfer.FileList, transfer.PNG, transfer.Text)
	if b, err := d.Read(richtext.Format); err == nil && len(b) > 0 {
		return false
	}
	if files, err := d.Files(); err == nil && len(files) > 0 {
		var pics []string
		for _, f := range files {
			if imageFile(f) {
				pics = append(pics, f)
			}
		}
		if len(pics) == 0 {
			return false
		}
		a.addPictures(nd, func() ([]newPicture, error) { return readPictures(pics) })
		return true
	}
	data, err := d.Read(transfer.PNG)
	if err != nil || len(data) == 0 {
		return false
	}
	if text, err := d.Read(transfer.Text); err == nil && strings.TrimSpace(string(text)) != "" {
		return false
	}
	a.addPictures(nd, func() ([]newPicture, error) {
		return []newPicture{{mime: "image/png", data: data}}, nil
	})
	return true
}

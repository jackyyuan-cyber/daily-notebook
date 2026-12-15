package gui

import (
	"encoding/json"
	"strings"

	"daily-notebook/internal/richdoc"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
	"github.com/egoist/mygo/ui/richtext"
)

// Pictures in the native editor: an image block of the page stays its JSON,
// carried whole (internal/richdoc), and shows as the picture, read from the
// attachments or the web, whole, at the width the page gives it. It moves
// and goes with the text around it as one character. Its tools, to look at
// it, size it, copy, save and delete it, and adding pictures, are in
// nativeimagetools.go.

// nativeImageMax is the longest side in pixels a picture is decoded to:
// twice the text's wide column, for a Retina screen.
const nativeImageMax = 2048

// nativeImageHold is how high a picture of a size not known yet holds its
// place, as the page's .image-loading.
const nativeImageHold = 80

// nativeImage is a picture of a document.
type nativeImage struct {
	att        *richtext.Attachment
	at         imageAttrs
	attID, src string
	bmp        ui.ImageSource
	loading    bool
	failed     bool    // a web picture that did not come
	tried      int     // the revision a picture not found was looked for in
	rect       ui.Rect // where it was last drawn, in window DIPs
	live       bool    // in view in this frame
	pct        float32 // its width as its edge is dragged, in % of the column; 0 when not
}

// imageAttrs are the attributes of the page's image block.
type imageAttrs struct {
	Attachment *string  `json:"attachment"`
	Src        *string  `json:"src"`
	Alt        string   `json:"alt"`
	Width      float32  `json:"width"`
	Height     float32  `json:"height"`
	WidthPct   *float32 `json:"widthPct"`
}

// blockType is the type of a block carried whole.
func blockType(raw json.RawMessage) string {
	var n struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(raw, &n)
	return n.Type
}

// pageOnly reports whether t holds a block only the page shows: one carried
// whole that is no picture, card or rule (nativecards.go), no Mermaid
// diagram (nativemermaid.go), nor a table the editor edits (nativetable.go).
func pageOnly(t richtext.Text) bool {
	for _, p := range t.Paragraphs() {
		if raw, ok := richdoc.Carried(p); ok && !nativeShows(blockType(raw)) {
			if _, ok := richdoc.MermaidCode(raw); ok {
				continue
			}
			if _, ok := tableOf(raw); !ok {
				return true
			}
		}
	}
	return false
}

// missing reports a picture that is not here: an attachment a sync has yet
// to bring, or a web picture that did not come.
func (img *nativeImage) missing() bool {
	return img.bmp == nil && !img.loading && (img.failed || img.attID != "" && img.tried >= 0)
}

// name is what the picture is called: its alternative text.
func (img *nativeImage) name() string {
	if s := strings.TrimSpace(img.at.Alt); s != "" {
		return s
	}
	return "图片"
}

// box is the picture's size in a column of textW: the block's N% of the
// column, or its own width up to the column's, and as high as its own shape
// makes that. The picture read gives the shape, so that all of it shows; a
// block without a size, as one pasted from Markdown, has it from nowhere
// else, and holds a low place until then.
func (img *nativeImage) box(textW float32) (w, h float32) {
	natW, natH := img.at.Width, img.at.Height
	if bw, bh := ui.ImageSize(img.bmp); bw > 0 && bh > 0 {
		if natW <= 0 {
			natW = bw
		}
		natH = natW * bh / bw
	}
	w = textW
	switch {
	case img.pct > 0:
		w = textW * img.pct / 100
	case img.at.WidthPct != nil && *img.at.WidthPct > 0:
		w = textW * min(*img.at.WidthPct, 100) / 100
	case natW > 0:
		w = min(natW, textW)
	}
	if natW > 0 && natH > 0 {
		return w, w * natH / natW
	}
	return w, nativeImageHold
}

// imageFor is the picture att stands for, of the block raw: the one the
// document knows already, which an undo brings back with what it read, or
// a new one.
func (a *App) imageFor(nd *nativeDoc, att *richtext.Attachment, raw json.RawMessage) *nativeImage {
	if img := nd.pics[att]; img != nil {
		return img
	}
	var n struct {
		Attrs imageAttrs `json:"attrs"`
	}
	_ = json.Unmarshal(raw, &n)
	img := &nativeImage{att: att, at: n.Attrs, tried: -1}
	if n.Attrs.Attachment != nil {
		img.attID = *n.Attrs.Attachment
	}
	if s := n.Attrs.Src; s != nil && (strings.HasPrefix(*s, "http://") || strings.HasPrefix(*s, "https://")) {
		img.src = *s
	}
	a.adoptImage(nd, img)
	return img
}

// adoptImage makes img the picture of its attachment: its name and how it
// is drawn.
func (a *App) adoptImage(nd *nativeDoc, img *nativeImage) {
	if nd.pics == nil {
		nd.pics = map[*richtext.Attachment]*nativeImage{}
	}
	nd.pics[img.att] = img
	img.att.Name = img.name()
	img.att.Draw = func(pt *ui.Painter, r ui.Rect) {
		img.rect = r
		a.drawImage(pt, r, img)
	}
}

// drawImage is .image-block img: the picture with a line around it, or the
// place of one that is coming or not here.
func (a *App) drawImage(pt *ui.Painter, r ui.Rect, img *nativeImage) {
	p := a.P()
	if img.bmp != nil {
		pt.Clip(r, Radius, func() { pt.Image(img.bmp, r, ui.Contain) })
	} else {
		pt.Fill(r, p.Surface2, Radius)
		if img.missing() {
			// .image-missing: the icon and a word, in the middle.
			label := "图片未同步"
			if img.failed {
				label = "图片无法加载"
			}
			l := ui.ShapeText(label, ui.Font{Size: Fs}, 0)
			tw, th := l.Size()
			x := r.X + (r.W-16-8-tw)/2
			pt.Clip(r, Radius, func() {
				if bmp := a.iconBitmap("image-off", p.Text3); bmp != nil {
					pt.Image(bmp, ui.Rect{X: x, Y: r.Y + (r.H-16)/2, W: 16, H: 16}, ui.Contain)
				}
				pt.TextLayout(l, x+16+8, r.Y+(r.H-th)/2, p.Text3)
			})
		}
	}
	if img.pct > 0 {
		pt.Stroke(r, p.Accent, Radius, 2) // its edge is being dragged
		return
	}
	pt.Stroke(r, p.Border, Radius, 1)
}

// adoptImages gives the pictures of t their look and returns them: those of
// a text about to go in the document, as a paste, sized before it is laid
// out.
func (a *App) adoptImages(nd *nativeDoc, t richtext.Text, textW float32) []*nativeImage {
	var out []*nativeImage
	for _, p := range t.Paragraphs() {
		raw, ok := richdoc.Carried(p)
		if !ok || blockType(raw) != "image" {
			continue
		}
		img := a.imageFor(nd, p.Runs[0].Attributes.Attachment, raw)
		if img.att.Width <= 0 {
			img.att.Width, img.att.Height = img.box(textW)
			nd.spansGen++ // laid out again, if the text has it already
		}
		out = append(out, img)
	}
	return out
}

// nativeImages are the pictures of t, the document's text, to load and to
// size.
func (a *App) nativeImages(nd *nativeDoc, t richtext.Text, textW float32) {
	nd.images = a.adoptImages(nd, t, textW)
}

// refreshImages looks for the pictures again when the text changed, reads
// those not read yet and sizes them all to the pane's column.
func (a *App) refreshImages(c *ui.Context, nd *nativeDoc) {
	if v := nd.rt.Version(); v != nd.picsAt {
		gen := nd.spansGen
		nd.picsAt = v
		a.nativeImages(nd, nd.rt.Text(), nd.colW)
		if nd.spansGen != gen {
			a.Invalidate()
		}
	}
	a.loadImages(c, nd.images)
	a.sizeImages(nd, nd.colW)
}

// keepBitmaps hands the pictures read in was to those of now that show
// the same attachment or address, as a document a sync rewrote is read
// again: its pictures stay as they are.
func keepBitmaps(was, now []*nativeImage) {
	read := map[string]ui.ImageSource{}
	for _, img := range was {
		if img.bmp != nil {
			read[img.attID+"\x00"+img.src] = img.bmp
		}
	}
	for _, img := range now {
		if img.bmp == nil {
			img.bmp = read[img.attID+"\x00"+img.src]
		}
	}
}

// sizeImages gives the pictures the size they show at in a column of
// textW, and has the text laid out again when one changed: as a picture
// is read and tells its shape, the column goes wide, or an edge is dragged.
func (a *App) sizeImages(nd *nativeDoc, textW float32) {
	changed := false
	for _, img := range nd.images {
		w, h := img.box(textW)
		if dw, dh := w-img.att.Width, h-img.att.Height; dw > 0.5 || dw < -0.5 || dh > 0.5 || dh < -0.5 {
			img.att.Width, img.att.Height = w, h
			changed = true
		}
	}
	if changed {
		// The editor keeps a paragraph's layout while its runs are the
		// same: the spans' version has it laid out again.
		nd.spansGen++
		a.Invalidate()
	}
}

// loadImages reads the pictures not read yet: an attachment in the
// background (at once in tests, with no window), a web picture through
// netimage, which asks for a frame when it comes.
func (a *App) loadImages(c *ui.Context, imgs []*nativeImage) {
	for _, img := range imgs {
		if img.bmp != nil || img.loading {
			continue
		}
		if img.attID != "" {
			if img.tried == a.Rev {
				continue // not there; a sync may bring it
			}
			img.loading = true
			st := a.Store
			load := func() {
				var bmp *ui.Bitmap
				if att, err := st.GetAttachment(img.attID); err == nil && att != nil && len(att.Data) > 0 {
					bmp, _ = ui.DecodeBitmapScaled(att.Data, nativeImageMax)
				}
				a.Update(func() {
					img.loading = false
					if bmp != nil {
						img.bmp = bmp
					} else {
						img.tried = a.Rev
					}
					a.Invalidate()
				})
			}
			if a.Win == nil {
				load()
			} else {
				go load()
			}
			continue
		}
		if img.src != "" {
			src, err := netimage.Load(c, img.src, netimage.Options{MaxSide: nativeImageMax})
			if src != nil {
				img.bmp = src
			}
			img.failed = src == nil && err != nil
		}
	}
}

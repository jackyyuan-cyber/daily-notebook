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
// attachments or the web, at the size the page gives it. It moves and goes
// with the text around it as one character; resizing it, zooming it and
// adding pictures stay the page's.

// nativeImageMax is the longest side in pixels a picture is decoded to:
// twice the text's wide column, for a Retina screen.
const nativeImageMax = 2048

// nativeImage is a picture of a document.
type nativeImage struct {
	att, src string
	bmp      ui.ImageSource
	loading  bool
	tried    int // the revision a picture not found was looked for in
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
// whole that is no picture, card or rule (nativecards.go), nor a table the
// editor edits (nativetable.go).
func pageOnly(t richtext.Text) bool {
	for _, p := range t.Paragraphs() {
		if raw, ok := richdoc.Carried(p); ok && !nativeShows(blockType(raw)) {
			if _, ok := tableOf(raw); !ok {
				return true
			}
		}
	}
	return false
}

// nativeImages gives the pictures of t their look, at the size the page
// shows them in a column of textW, and returns them to load.
func (a *App) nativeImages(t richtext.Text, textW float32) []*nativeImage {
	var out []*nativeImage
	for _, p := range t.Paragraphs() {
		raw, ok := richdoc.Carried(p)
		if !ok || blockType(raw) != "image" {
			continue
		}
		var n struct {
			Attrs imageAttrs `json:"attrs"`
		}
		_ = json.Unmarshal(raw, &n)
		at := n.Attrs
		img := &nativeImage{tried: -1}
		if at.Attachment != nil {
			img.att = *at.Attachment
		}
		if at.Src != nil && (strings.HasPrefix(*at.Src, "http://") || strings.HasPrefix(*at.Src, "https://")) {
			img.src = *at.Src
		}
		// width: N% of the column, or the picture's own width up to it.
		w := textW
		if at.WidthPct != nil && *at.WidthPct > 0 {
			w = textW * min(*at.WidthPct, 100) / 100
		} else if at.Width > 0 {
			w = min(at.Width, textW)
		}
		h := w * 9 / 16
		if at.Width > 0 && at.Height > 0 {
			h = w * at.Height / at.Width
		}
		name := at.Alt
		if name == "" {
			name = "图片"
		}
		att := p.Runs[0].Attributes.Attachment
		att.Name, att.Width, att.Height = name, w, h
		att.Draw = func(pt *ui.Painter, r ui.Rect) {
			pal := a.P()
			if img.bmp != nil {
				pt.Clip(r, Radius, func() { pt.Image(img.bmp, r, ui.Cover) })
			} else {
				pt.Fill(r, pal.Surface2, Radius)
			}
			pt.Stroke(r, pal.Border, Radius, 1)
		}
		out = append(out, img)
	}
	return out
}

// loadImages reads the pictures not read yet: an attachment in the
// background (at once in tests, with no window), a web picture through
// netimage, which asks for a frame when it comes.
func (a *App) loadImages(c *ui.Context, imgs []*nativeImage) {
	for _, img := range imgs {
		if img.bmp != nil || img.loading {
			continue
		}
		if img.att != "" {
			if img.tried == a.Rev {
				continue // not there; a sync may bring it
			}
			img.loading = true
			st := a.Store
			load := func() {
				var bmp *ui.Bitmap
				if att, err := st.GetAttachment(img.att); err == nil && att != nil && len(att.Data) > 0 {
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
			if src, _ := netimage.Load(c, img.src, netimage.Options{MaxSide: nativeImageMax}); src != nil {
				img.bmp = src
			}
		}
	}
}

package mcptools

// Turning a downloaded image into an attachment (lib/images.ts prepareImage):
// a large one is scaled to at most 2000px and re-encoded (JPEG for photos,
// PNG where there is transparency); GIFs and SVGs keep their bytes so
// animation and vectors survive.

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"

	"daily-notebook/internal/store"

	_ "golang.org/x/image/bmp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	maxSide   = 2000
	keepBytes = 800 * 1024 // smaller than this and not oversized: keep as-is
)

// PrepareImage makes the attachment of a picture of type mime (PNG when
// not known): its bytes as they are stored and its size in pixels.
func PrepareImage(mime string, data []byte) (store.AttachmentInput, error) {
	if mime == "" {
		mime = "image/png"
	}
	if mime == "image/svg+xml" {
		w, h := svgSize(data)
		return store.AttachmentInput{Mime: mime, Data: data, Width: w, Height: h}, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		// A format Go can't read (AVIF, HEIC): kept as it came, size unknown.
		return store.AttachmentInput{Mime: mime, Data: data}, nil
	}
	width, height := cfg.Width, cfg.Height
	keep := mime == "image/gif" || (len(data) <= keepBytes && float64(max(width, height)) <= maxSide*1.2)
	if keep {
		return store.AttachmentInput{Mime: mime, Data: data, Width: int64(width), Height: int64(height)}, nil
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return store.AttachmentInput{}, errors.New("图片解码失败")
	}
	scale := min(1, float64(maxSide)/float64(max(width, height)))
	w := int(jsRound(float64(width) * scale))
	h := int(jsRound(float64(height) * scale))
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	var buf bytes.Buffer
	outMime := "image/jpeg"
	if mime != "image/jpeg" && hasAlpha(dst) {
		outMime = "image/png"
		err = png.Encode(&buf, dst)
	} else {
		err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 86})
	}
	if err != nil {
		return store.AttachmentInput{}, errors.New("图片编码失败")
	}
	// Re-encoding a small-but-oversized PNG can make it bigger: keep the smaller.
	if buf.Len() < len(data) {
		return store.AttachmentInput{Mime: outMime, Data: buf.Bytes(), Width: int64(w), Height: int64(h)}, nil
	}
	return store.AttachmentInput{Mime: mime, Data: data, Width: int64(width), Height: int64(height)}, nil
}

// hasAlpha reports transparency anywhere, sampled on at most 64×64 points.
func hasAlpha(m *image.NRGBA) bool {
	b := m.Bounds()
	sw, sh := min(b.Dx(), 64), min(b.Dy(), 64)
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			px := b.Min.X + x*b.Dx()/sw
			py := b.Min.Y + y*b.Dy()/sh
			if m.NRGBAAt(px, py).A < 250 {
				return true
			}
		}
	}
	return false
}

// svgSize is an SVG's intrinsic size: its width and height, else its
// viewBox, else the 300×150 a browser gives a replaced element.
func svgSize(data []byte) (int64, int64) {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		tok, err := d.Token()
		if err != nil {
			return 300, 150
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if se.Name.Local != "svg" {
			return 300, 150
		}
		var w, h float64
		var vb []float64
		for _, a := range se.Attr {
			switch a.Name.Local {
			case "width":
				w = svgLength(a.Value)
			case "height":
				h = svgLength(a.Value)
			case "viewBox":
				for _, f := range strings.FieldsFunc(a.Value, func(r rune) bool { return r == ' ' || r == ',' }) {
					v, _ := strconv.ParseFloat(f, 64)
					vb = append(vb, v)
				}
			}
		}
		if w == 0 && h == 0 && len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
			w, h = vb[2], vb[3]
		} else if len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
			if w == 0 {
				w = h * vb[2] / vb[3]
			} else if h == 0 {
				h = w * vb[3] / vb[2]
			}
		}
		if w == 0 || h == 0 {
			return 300, 150
		}
		return int64(jsRound(w)), int64(jsRound(h))
	}
}

func svgLength(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "px"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}

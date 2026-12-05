//go:build ignore

// Makes the share site's icons from the app icon (resources/icon.png):
//
//	go run ./cmd/share-server/icons/gen.go
//
// favicon.ico holds 16, 32 and 48 px PNGs of the icon's rounded square
// (cropped out of its transparent margin, so it fills the tab slot);
// apple-touch-icon.png is 180 px and opaque, as iOS masks the corners
// itself and paints transparency black.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"path/filepath"
)

// The rounded square inside the 1024 px app icon.
const sqMin, sqMax = 100, 924

func main() {
	f, err := os.Open("resources/icon.png")
	if err != nil {
		log.Fatal("run from the project root: ", err)
	}
	src, err := png.Decode(f)
	if err != nil {
		log.Fatal(err)
	}
	out := filepath.Join("cmd", "share-server", "icons")

	var entries [][]byte
	var sizes []int
	for _, n := range []int{16, 32, 48} {
		entries = append(entries, encode(scale(src, n, false)))
		sizes = append(sizes, n)
	}
	write(filepath.Join(out, "favicon.ico"), ico(entries, sizes))
	write(filepath.Join(out, "apple-touch-icon.png"), encode(scale(src, 180, true)))
}

// scale averages the square's pixels down to n×n (premultiplied, so the
// soft corner edges stay clean). opaque fills the corners with the
// gradient's colour there, leaving no transparency.
func scale(src image.Image, n int, opaque bool) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, n, n))
	span := float64(sqMax - sqMin)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			x0 := sqMin + int(float64(x)*span/float64(n))
			x1 := sqMin + int(float64(x+1)*span/float64(n))
			y0 := sqMin + int(float64(y)*span/float64(n))
			y1 := sqMin + int(float64(y+1)*span/float64(n))
			var r, g, b, a, cnt float64
			for sy := y0; sy < y1; sy++ {
				for sx := x0; sx < x1; sx++ {
					c := color.NRGBAModel.Convert(src.At(sx, sy)).(color.NRGBA)
					ca := float64(c.A) / 255
					if opaque && ca < 1 {
						bg := gradientAt(sx, sy)
						r += float64(c.R)*ca + float64(bg.R)*(1-ca)
						g += float64(c.G)*ca + float64(bg.G)*(1-ca)
						b += float64(c.B)*ca + float64(bg.B)*(1-ca)
						a += 1
					} else {
						r += float64(c.R) * ca
						g += float64(c.G) * ca
						b += float64(c.B) * ca
						a += ca
					}
					cnt++
				}
			}
			if a == 0 {
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r/a + 0.5), G: uint8(g/a + 0.5), B: uint8(b/a + 0.5),
				A: uint8(a/cnt*255 + 0.5),
			})
		}
	}
	return dst
}

// gradientAt continues the icon's diagonal gradient into its transparent
// corners, sampled from opaque pixels on the same diagonal.
func gradientAt(x, y int) color.NRGBA {
	// Along x+y: the top-left corner is blue, the bottom-right violet.
	t := float64(x+y-2*sqMin) / float64(2*(sqMax-sqMin))
	lerp := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5) }
	from := color.NRGBA{0x48, 0x7c, 0xf6, 0xff}
	to := color.NRGBA{0x9a, 0x58, 0xf5, 0xff}
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return color.NRGBA{lerp(from.R, to.R), lerp(from.G, to.G), lerp(from.B, to.B), 0xff}
}

func encode(img image.Image) []byte {
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, img); err != nil {
		log.Fatal(err)
	}
	return buf.Bytes()
}

// ico packs PNG images into an .ico (PNG entries: every current browser).
func ico(pngs [][]byte, sizes []int) []byte {
	var buf bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&buf, le, [3]uint16{0, 1, uint16(len(pngs))})
	offset := 6 + 16*len(pngs)
	for i, p := range pngs {
		s := uint8(sizes[i])
		_ = binary.Write(&buf, le, struct {
			W, H, Colors, Reserved uint8
			Planes, Bits           uint16
			Size, Offset           uint32
		}{s, s, 0, 0, 1, 32, uint32(len(p)), uint32(offset)})
		offset += len(p)
	}
	for _, p := range pngs {
		buf.Write(p)
	}
	return buf.Bytes()
}

func write(path string, data []byte) {
	if err := os.WriteFile(path, data, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("%s  %d bytes", path, len(data))
}

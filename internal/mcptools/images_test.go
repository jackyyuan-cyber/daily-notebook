package mcptools

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Ported from src/mcp/images.test.ts.

func img(src string, extra ...string) *jnode {
	a := attrList{{"src", rawStr(src)}, {"alt", rawStr("a")}}
	for i := 0; i+1 < len(extra); i += 2 {
		a = a.set(extra[i], []byte(extra[i+1]))
	}
	return &jnode{Type: "image", Attrs: a}
}

func TestKeepImagesOncePerAddress(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	blocks := []*jnode{
		img("https://a.com/1.png", "widthPct", "50"),
		{Type: "bulletList", Content: []*jnode{{Type: "listItem", Content: []*jnode{{Type: "paragraph"}, img("https://a.com/1.png")}}}},
		img("http://b.com/2.jpg"),
		{Type: "image", Attrs: attrList{{"attachment", rawStr("old")}, {"src", rawNull}, {"alt", rawStr("")}}},
		img("data:image/png;base64,AAAA"),
	}
	r := keepImages(blocks, func(url string) (storedImage, error) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, url)
		return storedImage{ID: "att-" + itoa(len(asked)), Width: 10, Height: 20}, nil
	})
	sort.Strings(asked)
	if strings.Join(asked, " ") != "http://b.com/2.jpg https://a.com/1.png" {
		t.Errorf("asked %q", asked)
	}
	if r.Kept != 3 || len(r.Failed) != 0 {
		t.Errorf("kept %d, failed %v", r.Kept, r.Failed)
	}
	first := r.Blocks[0].Attrs
	if got := first.jsonOf(); !strings.HasPrefix(got, `{"src":null,"alt":"a","widthPct":50,"attachment":"att-`) || !strings.HasSuffix(got, `","width":10,"height":20}`) {
		t.Errorf("first = %s", got)
	}
	if r.Blocks[1].Content[0].Content[1].Attrs.str("attachment") != first.str("attachment") {
		t.Error("the same address got two copies")
	}
	if r.Blocks[3] != blocks[3] {
		t.Error("an image already stored was touched")
	}
	if r.Blocks[4].Attrs.str("src") != "data:image/png;base64,AAAA" {
		t.Error("a data: image was changed")
	}
}

func TestKeepImagesFailure(t *testing.T) {
	r := keepImages([]*jnode{img("https://a.com/ok.png"), img("https://a.com/gone.png")}, func(url string) (storedImage, error) {
		if strings.Contains(url, "gone") {
			return storedImage{}, errors.New("网站返回 404 Not Found")
		}
		return storedImage{ID: "x", Width: 1, Height: 1}, nil
	})
	if r.Kept != 1 {
		t.Errorf("kept %d", r.Kept)
	}
	if len(r.Failed) != 1 || r.Failed[0] != (imageFailure{"https://a.com/gone.png", "网站返回 404 Not Found"}) {
		t.Errorf("failed %v", r.Failed)
	}
	if r.Blocks[1].Attrs.str("src") != "https://a.com/gone.png" {
		t.Error("a failed image lost its address")
	}
}

func TestKeepImagesNone(t *testing.T) {
	blocks := []*jnode{{Type: "paragraph", Content: []*jnode{textNode("hi")}}}
	r := keepImages(blocks, func(string) (storedImage, error) { return storedImage{}, errors.New("should not be called") })
	if r.Kept != 0 || len(r.Failed) != 0 || jsonOfNodes(r.Blocks) != jsonOfNodes(blocks) {
		t.Errorf("%+v", r)
	}
}

func TestPrepareImage(t *testing.T) {
	small := testPNG(10, 20)
	a, err := PrepareImage("image/png", small)
	if err != nil || a.Width != 10 || a.Height != 20 || a.Mime != "image/png" || len(a.Data) != len(small) {
		t.Errorf("small: %v %+v", err, a)
	}
	big := testPNG(4000, 1000) // oversized: scaled to 2000 wide
	a, err = PrepareImage("image/png", big)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Data) < len(big) {
		if a.Width != 2000 || a.Height != 500 {
			t.Errorf("scaled to %dx%d", a.Width, a.Height)
		}
	} else if a.Width != 4000 {
		t.Errorf("kept the original but said %dx%d", a.Width, a.Height)
	}
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 12"></svg>`)
	if a, _ := PrepareImage("image/svg+xml", svg); a.Width != 24 || a.Height != 12 || len(a.Data) != len(svg) {
		t.Errorf("svg: %+v", a)
	}
}

func (a attrList) jsonOf() string {
	var b strings.Builder
	writeAttrs(&b, a)
	return b.String()
}

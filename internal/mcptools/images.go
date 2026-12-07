package mcptools

// download_images on the note tools (src/mcp/images.ts): web images in the
// Markdown an agent writes are downloaded and stored as attachments, like an
// image file dropped into the note, so they show offline and sync with the
// note. One that cannot be downloaded stays a web image and is reported back.

import (
	"strconv"
	"sync"
)

type storedImage struct {
	ID            string
	Width, Height int64
}

type imageFailure struct {
	URL   string
	Error string
}

type keptImages struct {
	Blocks []*jnode
	// Kept is how many images now point at a stored copy.
	Kept   int
	Failed []imageFailure
}

var webSrcRe = mustRe(`^https?:\/\/`, "i")

const imageParallel = 4

// webSrc is an image node's src when it is a web address.
func webSrc(n *jnode) (string, bool) {
	if n.Type != "image" {
		return "", false
	}
	v, ok := n.Attrs.get("src")
	if !ok || jsonKind(v) != 's' {
		return "", false
	}
	s := rawString(v)
	return s, webSrcRe.test(s)
}

func webSources(nodes []*jnode, seen map[string]bool, into []string) []string {
	for _, n := range nodes {
		if s, ok := webSrc(n); ok && !seen[s] {
			seen[s] = true
			into = append(into, s)
		}
		if n.Content != nil {
			into = webSources(n.Content, seen, into)
		}
	}
	return into
}

func replaceImages(nodes []*jnode, stored map[string]storedImage) ([]*jnode, int) {
	count := 0
	out := make([]*jnode, len(nodes))
	for i, n := range nodes {
		if s, ok := webSrc(n); ok {
			if got, ok := stored[s]; ok {
				count++
				c := n.copy()
				c.Attrs = n.Attrs.set("src", rawNull).
					set("attachment", rawStr(got.ID)).
					set("width", json64(got.Width)).
					set("height", json64(got.Height))
				out[i] = c
				continue
			}
		}
		if n.Content == nil {
			out[i] = n
			continue
		}
		content, k := replaceImages(n.Content, stored)
		count += k
		c := n.copy()
		c.Content = content
		out[i] = c
	}
	return out, count
}

func json64(n int64) []byte { return []byte(strconv.FormatInt(n, 10)) }

// keepImages is blocks with their web images stored; each address is
// downloaded once, a few at a time. Failures are listed in the order the
// images appear.
func keepImages(blocks []*jnode, store func(url string) (storedImage, error)) keptImages {
	queue := webSources(blocks, map[string]bool{}, nil)
	results := make([]*storedImage, len(queue))
	errs := make([]error, len(queue))
	var wg sync.WaitGroup
	next := make(chan int)
	workers := min(imageParallel, len(queue))
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				img, err := store(queue[i])
				if err != nil {
					errs[i] = err
				} else {
					results[i] = &img
				}
			}
		}()
	}
	for i := range queue {
		next <- i
	}
	close(next)
	wg.Wait()
	stored := map[string]storedImage{}
	failed := []imageFailure{}
	for i, u := range queue {
		if results[i] != nil {
			stored[u] = *results[i]
		} else {
			failed = append(failed, imageFailure{u, errs[i].Error()})
		}
	}
	out, kept := replaceImages(blocks, stored)
	return keptImages{Blocks: out, Kept: kept, Failed: failed}
}

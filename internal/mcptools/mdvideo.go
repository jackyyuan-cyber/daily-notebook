package mcptools

// Videos in Markdown. Markdown has no video of its own, so two ways of
// writing one become a video block, each alone on its line:
//
//   - HTML's <video src="…"> (or its first <source src="…">), which is how
//     a writer puts a video in Markdown, with its width and height if given;
//   - a link written as docToMarkdown writes a video, [视频：name](src), so
//     that a note read with get_note and written back keeps its videos.
//
// The editor would otherwise keep the first as its literal text and the
// second as a link.

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// liftVideos replaces the top-level paragraphs that are a video, and those
// in quotations, by video blocks.
func liftVideos(blocks []*jnode) []*jnode {
	for i, b := range blocks {
		switch b.Type {
		case "paragraph":
			if v := videoOfParagraph(b); v != nil {
				blocks[i] = v
			}
		case "blockquote":
			b.Content = liftVideos(b.Content)
		}
	}
	return blocks
}

var (
	videoTagRe   = regexp.MustCompile(`(?is)^<video\b([^>]*)>(?:(.*)</video\s*>)?$`)
	sourceTagRe  = regexp.MustCompile(`(?is)<source\b([^>]*)>`)
	htmlAttrRe   = regexp.MustCompile(`(?is)([\w-]+)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	videoLabelRe = regexp.MustCompile(`^视频[：:]\s*`)
	bilibiliRe   = regexp.MustCompile(`(?i)/video/(BV\w+|av\d+)`)
	youtubePath  = regexp.MustCompile(`^/(?:shorts|embed|live)/([\w-]+)`)
)

// videoOfParagraph is the video a paragraph is, or nil.
func videoOfParagraph(p *jnode) *jnode {
	if len(p.Content) == 0 {
		return nil
	}
	// [视频：name](src): one text with a link and nothing else.
	if len(p.Content) == 1 && p.Content[0].Type == "text" && len(p.Content[0].Marks) == 1 && p.Content[0].Marks[0].Type == "link" {
		t := p.Content[0]
		label := videoLabelRe.FindString(t.text())
		if label == "" {
			return nil
		}
		attrs, ok := videoSource(t.Marks[0].Attrs.str("href"))
		if !ok {
			return nil
		}
		if name := strings.TrimSpace(t.text()[len(label):]); name != "" && name != "video" {
			attrs = attrs.set("name", rawStr(name))
		}
		return &jnode{Type: "video", Attrs: attrs}
	}
	// <video …>: the HTML the parser kept as its text, unmarked.
	var b strings.Builder
	for _, c := range p.Content {
		if c.Type != "text" || len(c.Marks) > 0 {
			return nil
		}
		b.WriteString(c.text())
	}
	m := videoTagRe.FindStringSubmatch(strings.TrimSpace(b.String()))
	if m == nil {
		return nil
	}
	tag := htmlAttrs(m[1])
	src := tag["src"]
	if src == "" {
		if s := sourceTagRe.FindStringSubmatch(m[2]); s != nil {
			src = htmlAttrs(s[1])["src"]
		}
	}
	attrs, ok := videoSource(src)
	if !ok {
		return nil
	}
	if name := strings.TrimSpace(tag["title"]); name != "" {
		attrs = attrs.set("name", rawStr(name))
	}
	w, errW := strconv.Atoi(tag["width"])
	h, errH := strconv.Atoi(tag["height"])
	if errW == nil && errH == nil && w > 0 && h > 0 {
		attrs = attrs.set("width", raw(strconv.Itoa(w))).set("height", raw(strconv.Itoa(h)))
	}
	return &jnode{Type: "video", Attrs: attrs}
}

// htmlAttrs are a tag's attributes, lowercased, their values unescaped.
func htmlAttrs(s string) map[string]string {
	out := map[string]string{}
	for _, m := range htmlAttrRe.FindAllStringSubmatch(s, -1) {
		k := strings.ToLower(m[1])
		if _, seen := out[k]; !seen {
			out[k] = decodeHTMLEntities(m[2] + m[3] + m[4])
		}
	}
	return out
}

// videoSource is the attributes of a video playing src: a file of this
// notebook's (media:file, as docToMarkdown writes one), a YouTube or
// Bilibili page or player (the page's parseVideoUrl), or any other web
// address, played as it is.
func videoSource(src string) (attrList, bool) {
	src = strings.TrimSpace(src)
	if file, ok := strings.CutPrefix(src, "media:"); ok {
		if file == "" || strings.ContainsAny(file, `/\`) {
			return nil, false
		}
		return attrList{{"file", rawStr(file)}}, true
	}
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, false
	}
	embed := func(kind, id string) (attrList, bool) {
		return attrList{{"embed", rawStr(kind)}, {"embedId", rawStr(id)}}, true
	}
	host := strings.ToLower(u.Hostname())
	host = strings.TrimPrefix(strings.TrimPrefix(host, "www."), "m.")
	switch host {
	case "youtu.be":
		if id := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0]; id != "" {
			return embed("youtube", id)
		}
	case "youtube.com", "youtube-nocookie.com":
		id := u.Query().Get("v")
		if id == "" {
			if m := youtubePath.FindStringSubmatch(u.Path); m != nil {
				id = m[1]
			}
		}
		if id != "" {
			return embed("youtube", id)
		}
	case "bilibili.com":
		if m := bilibiliRe.FindStringSubmatch(u.Path); m != nil {
			return embed("bilibili", m[1])
		}
	case "player.bilibili.com":
		q := u.Query()
		if id := q.Get("bvid"); id != "" {
			return embed("bilibili", id)
		}
		if id := q.Get("aid"); id != "" {
			return embed("bilibili", "av"+id)
		}
	}
	return attrList{{"src", rawStr(src)}}, true
}

package main

// Web reads what a link points to, so a note can show it as a card: the
// page's title, description, site name, icon and preview image. The page
// cannot do this itself (other sites do not allow cross-origin reads), so the
// request goes from here. It only runs when the user asks for a card, a title
// or an embed; nothing is fetched just by opening a note.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Web fetches link previews, and web images an agent asks to keep in a note.
type Web struct{}

// LinkPreview describes a web page. Image and Icon are absolute URLs or "".
type LinkPreview struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Site        string `json:"site"`
	Image       string `json:"image"`
	Icon        string `json:"icon"`
	// Embeddable is false when the site forbids being shown in a frame
	// (X-Frame-Options or a CSP frame-ancestors that does not allow us).
	Embeddable bool `json:"embeddable"`
}

// maxPreviewBytes caps how much of a page is read: the head is near the top.
const maxPreviewBytes = 1 << 20

var previewClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("redirect to a non-web address")
		}
		return nil
	},
}

// Preview fetches a web page and reads its title, description and images.
func (Web) Preview(ctx context.Context, rawURL string) (LinkPreview, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return LinkPreview{}, fmt.Errorf("not a web address: %q", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return LinkPreview{}, err
	}
	// Some sites only send their real page (and its meta tags) to browsers.
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept", "text/html,application/xhtml+xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	res, err := previewClient.Do(req)
	if err != nil {
		return LinkPreview{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return LinkPreview{}, fmt.Errorf("the site answered %s", res.Status)
	}
	return readPreview(res.Request.URL, res.Header, io.LimitReader(res.Body, maxPreviewBytes))
}

// WebImage is a downloaded image: its type and bytes.
type WebImage struct {
	Mime string `json:"mime"`
	Data []byte `json:"data"`
}

// maxImageBytes caps a downloaded image; the page scales large ones down.
const maxImageBytes = 20 << 20

var imageClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: previewClient.CheckRedirect}

// Image downloads a web image so a note can keep its own copy. Only images
// are accepted, up to 20 MB.
func (Web) Image(ctx context.Context, rawURL string) (WebImage, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return WebImage{}, fmt.Errorf("不是网络地址：%q", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return WebImage{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5")
	res, err := imageClient.Do(req)
	if err != nil {
		return WebImage{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return WebImage{}, fmt.Errorf("网站返回 %s", res.Status)
	}
	return readImage(res.Header, res.Body)
}

// readImage reads an image response, checking its size and that it is one.
func readImage(header http.Header, body io.Reader) (WebImage, error) {
	if cl := header.Get("Content-Length"); cl != "" {
		if n, err := strconv.ParseInt(cl, 10, 64); err == nil && n > maxImageBytes {
			return WebImage{}, errors.New("图片超过 20 MB")
		}
	}
	data, err := io.ReadAll(io.LimitReader(body, maxImageBytes+1))
	if err != nil {
		return WebImage{}, err
	}
	if len(data) > maxImageBytes {
		return WebImage{}, errors.New("图片超过 20 MB")
	}
	// Trust what the bytes say over the header: CDNs often send octet-stream.
	typ, _, _ := mime.ParseMediaType(header.Get("Content-Type"))
	if sniffed := http.DetectContentType(data); strings.HasPrefix(sniffed, "image/") {
		typ = sniffed
	}
	if !strings.HasPrefix(typ, "image/") {
		return WebImage{}, fmt.Errorf("不是图片（%s）", first(typ, "未知类型"))
	}
	return WebImage{Mime: typ, Data: data}, nil
}

// readPreview parses a response that came from final (after redirects).
func readPreview(final *url.URL, header http.Header, body io.Reader) (LinkPreview, error) {
	p := LinkPreview{
		URL:        final.String(),
		Site:       strings.TrimPrefix(final.Hostname(), "www."),
		Icon:       final.ResolveReference(&url.URL{Path: "/favicon.ico"}).String(),
		Embeddable: frameable(header),
	}
	ctype := header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ctype)
	if media != "" && media != "text/html" && media != "application/xhtml+xml" {
		// A file rather than a page: name it after the file.
		if name, err := url.PathUnescape(path.Base(final.Path)); err == nil && name != "/" && name != "." {
			p.Title = name
		}
		if strings.HasPrefix(media, "image/") {
			p.Image = final.String()
		}
		return p, nil
	}
	// GBK and Big5 pages are still common: decode to UTF-8 first.
	r, err := charset.NewReader(body, ctype)
	if err != nil {
		r = body
	}
	m := scanHead(r)
	resolve := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return ""
		}
		v, err := final.Parse(ref)
		if err != nil || (v.Scheme != "http" && v.Scheme != "https") {
			return ""
		}
		return v.String()
	}
	p.Title = first(m["og:title"], m["twitter:title"], m["title"])
	p.Description = first(m["og:description"], m["twitter:description"], m["description"])
	if s := m["og:site_name"]; s != "" {
		p.Site = s
	}
	p.Image = resolve(first(m["og:image:secure_url"], m["og:image"], m["og:image:url"], m["twitter:image"], m["twitter:image:src"]))
	if icon := resolve(first(m["icon:apple-touch-icon"], m["icon:icon"], m["icon:shortcut icon"])); icon != "" {
		p.Icon = icon
	}
	p.Title = clip(p.Title, 300)
	p.Description = clip(p.Description, 600)
	return p, nil
}

// scanHead collects <title>, <meta> and icon <link> values from the head.
// Keys are lower-case meta names / properties, "title", and "icon:<rel>".
func scanHead(r io.Reader) map[string]string {
	m := map[string]string{}
	set := func(k, v string) {
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k != "" && v != "" && m[k] == "" {
			m[k] = v
		}
	}
	z := html.NewTokenizer(r)
	inTitle := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			return m
		case html.TextToken:
			if inTitle {
				set("title", html.UnescapeString(string(z.Text())))
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			switch string(name) {
			case "title":
				inTitle = false
			case "head":
				return m
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			attrs := map[string]string{}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				attrs[strings.ToLower(string(k))] = string(v)
			}
			switch string(name) {
			case "title":
				inTitle = true
			case "meta":
				key := attrs["property"]
				if key == "" {
					key = attrs["name"]
				}
				if key == "" {
					key = attrs["itemprop"]
				}
				set(key, attrs["content"])
			case "link":
				if rel := strings.ToLower(strings.TrimSpace(attrs["rel"])); strings.Contains(rel, "icon") {
					set("icon:"+rel, attrs["href"])
				}
			case "body":
				// Pages without </head>: the head is over once the body starts.
				if len(m) > 0 {
					return m
				}
			}
		}
	}
}

// frameable reports whether the response headers let another site frame it.
func frameable(h http.Header) bool {
	if xfo := strings.ToLower(strings.TrimSpace(h.Get("X-Frame-Options"))); xfo == "deny" || xfo == "sameorigin" {
		return false
	}
	for _, csp := range h.Values("Content-Security-Policy") {
		for _, dir := range strings.Split(csp, ";") {
			f := strings.Fields(strings.ToLower(dir))
			if len(f) == 0 || f[0] != "frame-ancestors" {
				continue
			}
			for _, src := range f[1:] {
				if src == "*" || src == "https:" {
					return true
				}
			}
			return false
		}
	}
	return true
}

func first(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

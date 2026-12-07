package sharerender

import "strings"

// FrameDoc is the document an HTML block's sandboxed iframe renders: the
// block's code plus a height reporter that posts {__dnHtml: key, h} to the
// parent (the share server's /_/share.js sizes the frame from it). Ported
// from frameDoc in src/components/editor/html.tsx.
func FrameDoc(code, key string) string {
	reporter := `<script>(function(){var k=` + jsonString(key) + `;function post(){parent.postMessage({__dnHtml:k,h:Math.ceil(document.documentElement.getBoundingClientRect().height)},"*")}new ResizeObserver(post).observe(document.documentElement);addEventListener("load",post);post()})()</script>`
	const base = `<meta charset="utf-8"><base target="_blank"><meta name="color-scheme" content="light dark"><style>html,body{margin:0}body{padding:12px;font:14px/1.5 -apple-system,BlinkMacSystemFont,"PingFang SC",sans-serif}</style>`
	if hasHTMLTag(code) {
		// A whole document: keep it, add the reporter before </body> (the
		// first one, any case), or at the end when there is none.
		if i := indexFold(code, "</body>"); i >= 0 {
			return code[:i] + reporter + "</body>" + code[i+len("</body>"):]
		}
		return code + reporter
	}
	return `<!doctype html><html><head>` + base + `</head><body>` + code + reporter + `</body></html>`
}

// hasHTMLTag is /<html[\s>]/i.
func hasHTMLTag(s string) bool {
	for off := 0; ; {
		i := indexFold(s[off:], "<html")
		if i < 0 {
			return false
		}
		rest := s[off+i+len("<html"):]
		if rest != "" {
			if rest[0] == '>' {
				return true
			}
			for _, r := range rest {
				if isJSSpace(r) {
					return true
				}
				break
			}
		}
		off += i + 1
	}
}

// indexFold finds an ASCII needle case-insensitively.
func indexFold(s, needle string) int {
	n := len(needle)
	for i := 0; i+n <= len(s); i++ {
		if strings.EqualFold(s[i:i+n], needle) {
			return i
		}
	}
	return -1
}

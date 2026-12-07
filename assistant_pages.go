package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// readPage is the assistant's PageReader: it loads an address in a web view
// of the main window that is never placed in the view, so nobody sees it,
// and reads the text of the page a browser would show, scripts run. The
// page is someone else's: it gets no way into the app, no popups, no
// downloads, no camera, and a session of its own kept in memory, so it
// neither sees nor leaves cookies in the app's other web views.

// pageSession is the web views' cookies and storage, gone with its last page.
var pageSession = mygo.NewEphemeralSession()

// pageTimeout is how long one page may take from address to text.
const pageTimeout = 30 * time.Second

// pageScript reads the page's text by walking its nodes. innerText needs a
// layout, and a web view that is not placed has none: it leaves out most of
// a script-built page. The text is the article's or the main part's when
// the page marks one, else the body's; n is the whole body's length, what
// readPage watches to tell that the page has settled.
const pageScript = `
const SKIP = new Set(['SCRIPT','STYLE','NOSCRIPT','TEMPLATE','SVG','CANVAS','IFRAME','OBJECT','EMBED','VIDEO','AUDIO','SELECT','BUTTON','INPUT','TEXTAREA']);
const BLOCK = /^(ADDRESS|ARTICLE|ASIDE|BLOCKQUOTE|DD|DETAILS|DIALOG|DIV|DL|DT|FIELDSET|FIGCAPTION|FIGURE|FOOTER|FORM|H[1-6]|HEADER|HR|LI|MAIN|NAV|OL|P|PRE|SECTION|SUMMARY|TABLE|TR|UL|BR)$/;
const walk = root => { const out = []; const go = n => {
  if (n.nodeType === 3) { out.push(n.data); return; }
  if (n.nodeType !== 1 || SKIP.has(n.tagName.toUpperCase()) || n.hidden) return;
  if (n.getAttribute('aria-hidden') === 'true' || getComputedStyle(n).display === 'none') return;
  const block = BLOCK.test(n.tagName.toUpperCase());
  if (block) out.push('\n');
  for (const c of n.childNodes) go(c);
  if (block) out.push('\n');
}; if (root) go(root); return out.join('').replace(/[ \t\u00a0]+/g, ' ').replace(/ *\n */g, '\n').replace(/\n{3,}/g, '\n\n').trim(); };
const body = walk(document.body);
const main = walk(document.querySelector('main, [role=main]'));
const arts = document.querySelectorAll('article');
const article = arts.length === 1 ? walk(arts[0]) : '';
const text = article.length >= 500 ? article : main.length >= 500 ? main : body;
return {title: document.title, url: location.href, text: text.slice(0, 200000), n: body.length};
`

func readPage(ctx context.Context, address string) (WebPage, error) {
	winMu.Lock()
	w := mainWin
	winMu.Unlock()
	if w == nil {
		return WebPage{}, errors.New("应用的窗口已经关闭")
	}
	ctx, cancel := context.WithTimeout(ctx, pageTimeout)
	defer cancel()
	wv, err := w.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{
		Session:   pageSession,
		Untrusted: true,
		// Sites send WebKit without a version their "unsupported browser" page.
		UserAgentSuffix: "Version/18.0 Safari/605.1.15",
	}})
	if err != nil {
		return WebPage{}, err
	}
	defer wv.Destroy()
	p := wv.Page()

	failed := make(chan error, 1)
	finished := make(chan struct{}, 1)
	fail := func(err error) {
		select {
		case failed <- err:
		default:
		}
	}
	// An untrusted page may not leave its origin unless a handler says so,
	// and a redirect is leaving: web addresses go through, nothing else.
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if u, err := url.Parse(e.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			e.PreventDefault()
		}
	})
	p.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	p.SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	p.OnWillDownload(func(e *mygo.DownloadEvent) {
		e.PreventDefault()
		fail(errors.New("这个地址是要下载的文件，不是网页"))
	})
	p.OnDidFailLoad(func(e *mygo.LoadError) { fail(errors.New(e.Description)) })
	p.OnDidFinishLoad(func() {
		// What WebKit shows for an address it refuses, with no failure.
		if strings.HasPrefix(p.URL(), "about:") {
			fail(errors.New("浏览器内核拒绝打开这个地址"))
			return
		}
		select {
		case finished <- struct{}{}:
		default:
		}
	})
	late := fmt.Errorf("等了 %d 秒网页还没有打开", int(pageTimeout.Seconds()))
	if err := p.LoadURL(address); err != nil {
		return WebPage{}, err
	}
	select {
	case <-ctx.Done():
		p.Stop()
		return WebPage{}, late
	case err := <-failed:
		return WebPage{}, err
	case <-finished:
	}

	// The load ends before a script-built page has its text, which shows a
	// short shell first. Settled is the same length for a second and a
	// half, or for three while there is little of it. Out of time, what
	// there is by then is the page.
	var read struct {
		Title, URL, Text string
		N                int
	}
	last, since := -1, time.Now()
	for {
		v, err := p.EvalContext(ctx, pageScript)
		if err != nil {
			if ctx.Err() != nil && read.N > 0 {
				break
			}
			if ctx.Err() != nil {
				return WebPage{}, late
			}
			return WebPage{}, err
		}
		data, _ := json.Marshal(v)
		_ = json.Unmarshal(data, &read)
		if read.N != last {
			last, since = read.N, time.Now()
		}
		quiet := 1500 * time.Millisecond
		if read.N < 300 {
			quiet = 3 * time.Second
		}
		if time.Since(since) >= quiet {
			break
		}
		select {
		case <-ctx.Done():
			if read.N == 0 {
				return WebPage{}, late
			}
		case err := <-failed:
			return WebPage{}, err
		case <-time.After(300 * time.Millisecond):
			continue
		}
		break
	}
	return WebPage{URL: read.URL, Title: read.Title, Text: read.Text}, nil
}

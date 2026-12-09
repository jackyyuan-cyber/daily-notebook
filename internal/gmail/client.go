package gmail

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	xhtml "golang.org/x/net/html"
	"golang.org/x/text/encoding/htmlindex"
)

// Client reads one account's mail.
type Client struct {
	app *App

	mu    sync.Mutex
	token Token
}

// Client is a reader for the account a refresh token belongs to.
func (a *App) Client(refresh string) *Client {
	return &Client{app: a, token: Token{Refresh: refresh}}
}

// ClientFor is a reader holding the token a sign-in just gave.
func (a *App) ClientFor(t Token) *Client { return &Client{app: a, token: t} }

// APIError is the Gmail API's refusal of a request.
type APIError struct {
	Status  int
	Message string
	// Reason is the API's own word for it, as accessNotConfigured.
	Reason string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("gmail: %s (HTTP %d)", e.Message, e.Status)
}

// NotEnabled says the person's Google Cloud project has the Gmail API off.
func (e *APIError) NotEnabled() bool {
	return e.Status == http.StatusForbidden &&
		(e.Reason == "accessNotConfigured" || e.Reason == "SERVICE_DISABLED" || strings.Contains(e.Message, "has not been used in project"))
}

// access is a token good for a minute or more, bought when needed.
func (c *Client) access(ctx context.Context, renew bool) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !renew && c.token.Access != "" && time.Until(c.token.Expires) > time.Minute {
		return c.token.Access, nil
	}
	t, err := c.app.Refresh(ctx, c.token.Refresh)
	if err != nil {
		return "", err
	}
	c.token = t
	return t.Access, nil
}

// get reads a resource under users/me into out.
func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	for attempt := 0; ; attempt++ {
		tok, err := c.access(ctx, attempt > 0)
		if err != nil {
			return err
		}
		u := c.app.endpoints().API + "/users/me/" + path
		if len(q) > 0 {
			u += "?" + q.Encode()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := c.app.http().Do(req)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
		res.Body.Close()
		if err != nil {
			return err
		}
		// A token Google no longer takes is bought again, once.
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		if res.StatusCode != http.StatusOK {
			return apiError(res.StatusCode, body)
		}
		return json.Unmarshal(body, out)
	}
}

func apiError(status int, body []byte) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
			Status  string `json:"status"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
			Details []struct {
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	out := &APIError{Status: status, Message: e.Error.Message}
	if out.Message == "" {
		out.Message = http.StatusText(status)
	}
	for _, x := range e.Error.Errors {
		if x.Reason != "" {
			out.Reason = x.Reason
		}
	}
	for _, x := range e.Error.Details {
		if x.Reason != "" {
			out.Reason = x.Reason
		}
	}
	return out
}

// Email is the account's address.
func (c *Client) Email(ctx context.Context) (string, error) {
	var p struct {
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.get(ctx, "profile", nil, &p); err != nil {
		return "", err
	}
	if p.EmailAddress == "" {
		return "", errors.New("gmail: the profile has no address")
	}
	return p.EmailAddress, nil
}

// Inbox lists the ids of the inbox's messages that arrived after a time,
// newest first, max at the most.
func (c *Client) Inbox(ctx context.Context, after time.Time, max int) ([]string, error) {
	var ids []string
	page := ""
	for len(ids) < max {
		q := url.Values{
			"labelIds":   {"INBOX"},
			"q":          {"after:" + strconv.FormatInt(after.Unix(), 10)},
			"maxResults": {strconv.Itoa(min(max-len(ids), 100))},
		}
		if page != "" {
			q.Set("pageToken", page)
		}
		var out struct {
			Messages []struct {
				ID string `json:"id"`
			} `json:"messages"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.get(ctx, "messages", q, &out); err != nil {
			return nil, err
		}
		for _, m := range out.Messages {
			ids = append(ids, m.ID)
		}
		if page = out.NextPageToken; page == "" || len(out.Messages) == 0 {
			break
		}
	}
	return ids[:min(len(ids), max)], nil
}

// Message is a message as the lists show it and the sort reads it.
type Message struct {
	ID, ThreadID string
	// From is the sender's name, their address when they give none.
	From, FromAddr string
	Subject        string
	// Snippet is Gmail's first words of the body.
	Snippet  string
	Received time.Time
	// Category is Gmail's own tab for it: "personal", "social",
	// "promotions", "updates" or "forums", "" when it names none.
	Category string
	// List says it came from a mailing list (it carries a way to unsubscribe).
	List bool
}

type part struct {
	MimeType string `json:"mimeType"`
	Filename string `json:"filename"`
	Headers  []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"headers"`
	Body struct {
		Data string `json:"data"`
	} `json:"body"`
	Parts []part `json:"parts"`
}

func (p part) header(name string) string {
	for _, h := range p.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value
		}
	}
	return ""
}

type message struct {
	ID           string   `json:"id"`
	ThreadID     string   `json:"threadId"`
	LabelIDs     []string `json:"labelIds"`
	Snippet      string   `json:"snippet"`
	InternalDate string   `json:"internalDate"`
	Payload      part     `json:"payload"`
}

var words = mime.WordDecoder{CharsetReader: func(charset string, in io.Reader) (io.Reader, error) {
	enc, err := htmlindex.Get(charset)
	if err != nil {
		return nil, err
	}
	return enc.NewDecoder().Reader(in), nil
}}

// header reads a header's text, decoded where the API left it encoded.
func header(v string) string {
	if d, err := words.DecodeHeader(v); err == nil {
		v = d
	}
	return clean(v)
}

// clean makes text one line of what a person sees: no control or invisible
// characters (marketing mail pads its preview with them), spaces single.
func clean(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
		case unicode.Is(unicode.Cf, r) || unicode.IsControl(r) || r == '\u034f' || r == '\u2800':
		default:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Meta reads a message's headers and snippet, not its body.
func (c *Client) Meta(ctx context.Context, id string) (Message, error) {
	var m message
	q := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "Subject", "List-Unsubscribe", "List-Id"}}
	if err := c.get(ctx, "messages/"+url.PathEscape(id), q, &m); err != nil {
		return Message{}, err
	}
	out := Message{ID: m.ID, ThreadID: m.ThreadID, Subject: header(m.Payload.header("Subject")), Snippet: clean(html.UnescapeString(m.Snippet))}
	if ms, err := strconv.ParseInt(m.InternalDate, 10, 64); err == nil {
		out.Received = time.UnixMilli(ms)
	}
	from := m.Payload.header("From")
	if addr, err := (&mail.AddressParser{WordDecoder: &words}).Parse(from); err == nil {
		out.From, out.FromAddr = clean(addr.Name), strings.ToLower(addr.Address)
	} else {
		out.From = header(from)
	}
	if out.From == "" {
		out.From = out.FromAddr
	}
	for _, l := range m.LabelIDs {
		if cat, ok := strings.CutPrefix(l, "CATEGORY_"); ok {
			out.Category = strings.ToLower(cat)
		}
	}
	out.List = m.Payload.header("List-Unsubscribe") != "" || m.Payload.header("List-Id") != ""
	return out, nil
}

// Text reads a message's body as plain text: its text/plain part, else its
// HTML without the markup, at most max characters of it.
func (c *Client) Text(ctx context.Context, id string, max int) (string, error) {
	var m message
	if err := c.get(ctx, "messages/"+url.PathEscape(id), url.Values{"format": {"full"}}, &m); err != nil {
		return "", err
	}
	text := bodyText(m.Payload)
	if r := []rune(text); len(r) > max {
		text = string(r[:max])
	}
	return text, nil
}

// bodyText is the first text/plain part with words in it, else the first
// text/html part's text. Attachments are not read.
func bodyText(root part) string {
	var plain, rich string
	var walk func(p part)
	walk = func(p part) {
		if p.Filename == "" && p.Body.Data != "" {
			switch {
			case plain == "" && strings.HasPrefix(p.MimeType, "text/plain"):
				plain = lines(decodePart(p))
			case rich == "" && strings.HasPrefix(p.MimeType, "text/html"):
				rich = lines(htmlText(decodePart(p)))
			}
		}
		for _, sub := range p.Parts {
			walk(sub)
		}
	}
	walk(root)
	// A plain part that only says "open this in a browser that shows HTML"
	// is shorter than what the HTML says.
	if len(plain) < 200 && len(rich) > len(plain) {
		return rich
	}
	if plain != "" {
		return plain
	}
	return rich
}

// decodePart is a part's body in UTF-8: the API gives its bytes in
// base64url, in the charset the part names.
func decodePart(p part) string {
	raw, err := base64.URLEncoding.DecodeString(p.Body.Data)
	if err != nil {
		if raw, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "=")); err != nil {
			return ""
		}
	}
	_, params, _ := mime.ParseMediaType(p.header("Content-Type"))
	if cs := strings.ToLower(params["charset"]); cs != "" && cs != "utf-8" && cs != "us-ascii" {
		if enc, err := htmlindex.Get(cs); err == nil {
			if out, err := enc.NewDecoder().Bytes(raw); err == nil {
				raw = out
			}
		}
	}
	return strings.ToValidUTF8(string(raw), "")
}

// htmlText is the text a page shows, a line break where a block ends.
func htmlText(src string) string {
	z := xhtml.NewTokenizer(strings.NewReader(src))
	var b bytes.Buffer
	skip := 0
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return b.String()
		case xhtml.TextToken:
			if skip == 0 {
				b.Write(z.Text())
			}
		case xhtml.StartTagToken, xhtml.EndTagToken, xhtml.SelfClosingTagToken:
			tt := z.Token()
			switch tt.Data {
			case "script", "style", "head", "title":
				if tt.Type == xhtml.StartTagToken {
					skip++
				} else if tt.Type == xhtml.EndTagToken && skip > 0 {
					skip--
				}
			case "br", "p", "div", "tr", "li", "h1", "h2", "h3", "h4", "table":
				b.WriteByte('\n')
			case "td", "th":
				b.WriteByte(' ')
			}
		}
	}
}

// lines cleans each line of a text and drops the empty ones.
func lines(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = clean(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

package gmail

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// google stands in for Google: its sign-in page, its token endpoint and
// the Gmail API, each as much of it as the package uses.
type google struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex
	// challenge is the PKCE challenge the sign-in page was shown with.
	challenge string
	// scope is what the person granted; refreshes counts token refreshes;
	// revoked refuses them.
	scope     string
	refreshes int
	revoked   bool
	// access is the one token the API takes.
	access string
	// api answers a path under /gmail/v1/users/me/.
	api func(path string, q url.Values) (int, any)
	// seen are the API requests, as path?query.
	seen []string
}

func newGoogle(t *testing.T) *google {
	g := &google{t: t, scope: Scope, access: "access-1"}
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		g.mu.Lock()
		defer g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("client_id") != "id" || r.Form.Get("client_secret") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client"})
			return
		}
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if r.Form.Get("code") != "the-code" || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": g.access, "expires_in": 3600, "refresh_token": "refresh-1", "scope": g.scope})
		case "refresh_token":
			if g.revoked || r.Form.Get("refresh_token") != "refresh-1" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant", "error_description": "Token has been expired or revoked."})
				return
			}
			g.refreshes++
			g.access = fmt.Sprintf("access-%d", g.refreshes+1)
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": g.access, "expires_in": 3600})
		}
	})
	mux.HandleFunc("/gmail/v1/users/me/", func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		ok := r.Header.Get("Authorization") == "Bearer "+g.access
		path := strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/")
		g.seen = append(g.seen, path+"?"+r.URL.RawQuery)
		api := g.api
		g.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "Invalid Credentials"}})
			return
		}
		status, body := api(path, r.URL.Query())
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	})
	g.srv = httptest.NewServer(mux)
	t.Cleanup(g.srv.Close)
	return g
}

func (g *google) app() *App {
	return &App{ClientID: "id", ClientSecret: "secret", Endpoints: Endpoints{
		Auth: g.srv.URL + "/auth", Token: g.srv.URL + "/token", API: g.srv.URL + "/gmail/v1",
	}}
}

// browser is the person's browser shown Google's page: it notes what the
// page was asked for and goes where Google would send it, with query.
func (g *google) browser(query func(state string) url.Values) func(string) error {
	return func(page string) error {
		u, err := url.Parse(page)
		if err != nil {
			return err
		}
		q := u.Query()
		if q.Get("scope") != Scope || q.Get("code_challenge_method") != "S256" || q.Get("access_type") != "offline" || q.Get("client_id") != "id" {
			g.t.Errorf("sign-in page asked with %v", q)
		}
		g.mu.Lock()
		g.challenge = q.Get("code_challenge")
		g.mu.Unlock()
		go func() {
			// A page that guesses the port gets nothing without the state.
			if res, err := http.Get(q.Get("redirect_uri") + "/?code=stolen&state=guess"); err == nil {
				if res.StatusCode != http.StatusNotFound {
					g.t.Errorf("a redirect with the wrong state got %d", res.StatusCode)
				}
				res.Body.Close()
			}
			res, err := http.Get(q.Get("redirect_uri") + "/?" + query(q.Get("state")).Encode())
			if err == nil {
				res.Body.Close()
			}
		}()
		return nil
	}
}

func TestAuthorize(t *testing.T) {
	g := newGoogle(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	agree := func(state string) url.Values { return url.Values{"code": {"the-code"}, "state": {state}} }

	tok, err := g.app().Authorize(ctx, g.browser(agree))
	if err != nil {
		t.Fatal(err)
	}
	if tok.Access != "access-1" || tok.Refresh != "refresh-1" || time.Until(tok.Expires) < 50*time.Minute {
		t.Fatalf("token %+v", tok)
	}

	// The person refused.
	_, err = g.app().Authorize(ctx, g.browser(func(state string) url.Values {
		return url.Values{"error": {"access_denied"}, "state": {state}}
	}))
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("refused: %v", err)
	}

	// The person signed in but unticked the permission to read mail.
	g.scope = "openid"
	if _, err = g.app().Authorize(ctx, g.browser(agree)); !errors.Is(err, ErrNoMailScope) {
		t.Fatalf("no scope: %v", err)
	}

	// Nobody came back: the wait ends with ctx.
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err = g.app().Authorize(short, func(string) error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timeout: %v", err)
	}
}

func b64(s string) string { return base64.URLEncoding.EncodeToString([]byte(s)) }

func TestReadMail(t *testing.T) {
	g := newGoogle(t)
	gbk, err := simplifiedchinese.GBK.NewEncoder().String(`<html><head><style>p{color:red}</style></head><body><p>尊敬的客户：</p><table><tr><td>本期应还</td><td>￥1,234.56</td></tr></table><div>到期还款日 2026年12月20日</div><script>track()</script></body></html>`)
	if err != nil {
		t.Fatal(err)
	}
	g.api = func(path string, q url.Values) (int, any) {
		switch {
		case path == "profile":
			return 200, map[string]any{"emailAddress": "me@gmail.com"}
		case path == "messages" && q.Get("pageToken") == "":
			return 200, map[string]any{"messages": []map[string]string{{"id": "m3"}, {"id": "m2"}}, "nextPageToken": "p2"}
		case path == "messages":
			return 200, map[string]any{"messages": []map[string]string{{"id": "m1"}}}
		case path == "messages/m3" && q.Get("format") == "metadata":
			return 200, map[string]any{
				"id": "m3", "threadId": "t3", "labelIds": []string{"INBOX", "UNREAD", "CATEGORY_UPDATES"},
				"snippet": "尊敬的客户：您 12 月的账单已出&#39;&nbsp;‌ ‌ ‌", "internalDate": "1796700000000",
				"payload": map[string]any{"headers": []map[string]string{
					{"name": "From", "value": "=?UTF-8?B?5oub5ZWG6ZO26KGM?= <ccsvc@Message.CMBChina.com>"},
					{"name": "Subject", "value": "=?GBK?B?" + base64.StdEncoding.EncodeToString(mustGBK(t, "信用卡电子账单")) + "?="},
					{"name": "List-Unsubscribe", "value": "<mailto:x@y>"},
				}},
			}
		case path == "messages/m3" && q.Get("format") == "full":
			return 200, map[string]any{"id": "m3", "payload": map[string]any{
				"mimeType": "multipart/alternative",
				"parts": []map[string]any{
					{"mimeType": "text/plain", "body": map[string]string{"data": b64("Please view this email in HTML.")}},
					{"mimeType": "text/html", "headers": []map[string]string{{"name": "Content-Type", "value": `text/html; charset="GBK"`}},
						"body": map[string]string{"data": strings.TrimRight(b64(gbk), "=")}},
					{"mimeType": "text/plain", "filename": "notes.txt", "body": map[string]string{"data": b64("an attachment")}},
				},
			}}
		case path == "messages/m2":
			return 200, map[string]any{"id": "m2", "threadId": "t2", "labelIds": []string{"INBOX"}, "snippet": "周五见", "internalDate": "1796600000000",
				"payload": map[string]any{"headers": []map[string]string{{"name": "From", "value": "zhangsan@example.com"}, {"name": "Subject", "value": "周五的会"}}}}
		}
		return 404, map[string]any{"error": map[string]any{"message": "Not Found"}}
	}
	ctx := context.Background()
	c := g.app().Client("refresh-1")

	email, err := c.Email(ctx)
	if err != nil || email != "me@gmail.com" {
		t.Fatalf("email %q, %v", email, err)
	}
	// One refresh bought the token, and the calls after it use it.
	after := time.Unix(1796500000, 0)
	ids, err := c.Inbox(ctx, after, 50)
	if err != nil || strings.Join(ids, ",") != "m3,m2,m1" {
		t.Fatalf("inbox %v, %v", ids, err)
	}
	if g.refreshes != 1 {
		t.Fatalf("%d refreshes", g.refreshes)
	}
	list := g.seen[1]
	if !strings.Contains(list, "labelIds=INBOX") || !strings.Contains(list, "q=after%3A1796500000") {
		t.Fatalf("list request %q", list)
	}
	if ids, _ = c.Inbox(ctx, after, 2); len(ids) != 2 {
		t.Fatalf("capped inbox %v", ids)
	}

	m, err := c.Meta(ctx, "m3")
	if err != nil {
		t.Fatal(err)
	}
	want := Message{ID: "m3", ThreadID: "t3", From: "招商银行", FromAddr: "ccsvc@message.cmbchina.com", Subject: "信用卡电子账单",
		Snippet: "尊敬的客户：您 12 月的账单已出'", Received: time.UnixMilli(1796700000000), Category: "updates", List: true}
	if m != want {
		t.Fatalf("meta\n got %+v\nwant %+v", m, want)
	}
	m, err = c.Meta(ctx, "m2")
	if err != nil || m.From != "zhangsan@example.com" || m.FromAddr != "zhangsan@example.com" || m.Category != "" || m.List {
		t.Fatalf("meta of a bare address %+v, %v", m, err)
	}

	text, err := c.Text(ctx, "m3", 4000)
	if err != nil {
		t.Fatal(err)
	}
	if text != "尊敬的客户：\n本期应还 ￥1,234.56\n到期还款日 2026年12月20日" {
		t.Fatalf("text %q", text)
	}
	if short, _ := c.Text(ctx, "m3", 5); short != "尊敬的客户" {
		t.Fatalf("cut text %q", short)
	}

	// A token Google stopped taking is bought again and the read goes on.
	g.mu.Lock()
	g.access = "rotated"
	g.mu.Unlock()
	if _, err := c.Email(ctx); err != nil {
		t.Fatalf("after the token changed: %v", err)
	}
	if g.refreshes != 2 {
		t.Fatalf("%d refreshes after the token changed", g.refreshes)
	}

	// Access taken away at Google: the account must be connected again.
	g.mu.Lock()
	g.revoked, g.access = true, "gone"
	g.mu.Unlock()
	if _, err := c.Email(ctx); !errors.Is(err, ErrRevoked) {
		t.Fatalf("revoked: %v", err)
	}
}

func mustGBK(t *testing.T, s string) []byte {
	t.Helper()
	b, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAPINotEnabled(t *testing.T) {
	g := newGoogle(t)
	g.api = func(string, url.Values) (int, any) {
		return 403, map[string]any{"error": map[string]any{
			"code": 403, "status": "PERMISSION_DENIED",
			"message": "Gmail API has not been used in project 123 before or it is disabled.",
			"errors":  []map[string]string{{"reason": "accessNotConfigured"}},
		}}
	}
	_, err := g.app().Client("refresh-1").Email(context.Background())
	var ae *APIError
	if !errors.As(err, &ae) || !ae.NotEnabled() {
		t.Fatalf("got %v", err)
	}
}

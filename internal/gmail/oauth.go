// Package gmail reads a person's Gmail for the mail module: it signs them
// in with Google in their browser (OAuth for an installed app, with PKCE
// and a redirect to this machine), keeps the access token fresh, and reads
// the inbox through the Gmail API.
//
// It asks for one scope, gmail.readonly: nothing here can change, send or
// delete mail, and neither can anyone holding the tokens it gets.
//
// The OAuth client is the person's own (a "Desktop app" client of their
// Google Cloud project): App holds its id and secret. Google does not
// treat an installed app's secret as one, but the token endpoint wants it.
package gmail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Scope is the one permission asked for: read mail and settings, change nothing.
const Scope = "https://www.googleapis.com/auth/gmail.readonly"

// Endpoints are Google's addresses; tests point them at their own server.
type Endpoints struct {
	Auth, Token, API string
}

// Google is where Google answers.
var Google = Endpoints{
	Auth:  "https://accounts.google.com/o/oauth2/v2/auth",
	Token: "https://oauth2.googleapis.com/token",
	API:   "https://gmail.googleapis.com/gmail/v1",
}

// App is the OAuth client the person made.
type App struct {
	ClientID, ClientSecret string
	// Endpoints are Google's when zero.
	Endpoints Endpoints
	// HTTP is http.DefaultClient when nil.
	HTTP *http.Client
}

func (a *App) endpoints() Endpoints {
	if a.Endpoints == (Endpoints{}) {
		return Google
	}
	return a.Endpoints
}

func (a *App) http() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return http.DefaultClient
}

// Token is what a sign-in gives: Refresh is kept (in the Keychain) and
// buys access tokens for as long as the person leaves the app connected.
type Token struct {
	Access  string
	Expires time.Time
	Refresh string
}

// ErrRevoked says the refresh token no longer works: the person removed
// the app's access, changed their password, or the token lapsed. The
// account has to be connected again.
var ErrRevoked = errors.New("gmail: access was revoked")

// ErrNoMailScope says the person signed in but left the permission to read
// mail unticked.
var ErrNoMailScope = errors.New("gmail: the permission to read mail was not granted")

// ErrDenied says the person said no on Google's page.
var ErrDenied = errors.New("gmail: sign-in was cancelled")

// OAuthError is Google's refusal of a token request.
type OAuthError struct {
	Code, Description string
	Status            int
}

func (e *OAuthError) Error() string {
	if e.Description != "" {
		return "gmail: " + e.Code + ": " + e.Description
	}
	return fmt.Sprintf("gmail: %s (HTTP %d)", e.Code, e.Status)
}

func randomURLSafe(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// Authorize signs a person in: it listens on a port of this machine, has
// open show Google's page in their browser, and waits for Google to send
// the browser back with a code, which it trades for a Token. It returns
// when that happened, the person refused, or ctx ended.
func (a *App) Authorize(ctx context.Context, open func(url string) error) (Token, error) {
	if a.ClientID == "" || a.ClientSecret == "" {
		return Token{}, errors.New("gmail: no OAuth client")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return Token{}, err
	}
	defer ln.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port)
	state, verifier := randomURLSafe(24), randomURLSafe(48)
	sum := sha256.Sum256([]byte(verifier))

	type result struct {
		code string
		err  error
	}
	got := make(chan result, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		// Only the redirect itself answers: a favicon, or a page guessing
		// the port without the state, gets nothing.
		if r.URL.Path != "/" || q.Get("state") != state {
			http.NotFound(w, r)
			return
		}
		res := result{code: q.Get("code")}
		switch {
		case q.Get("error") == "access_denied":
			res.err = ErrDenied
		case q.Get("error") != "":
			res.err = &OAuthError{Code: q.Get("error"), Description: q.Get("error_description")}
		case res.code == "":
			res.err = errors.New("gmail: the redirect carried no code")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		msg := "已连接，可以关闭这个页面，回到 Daily Notebook"
		if res.err != nil {
			msg = "没有连接成功，请回到 Daily Notebook 查看原因"
		}
		fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Daily Notebook</title><body style="font:15px -apple-system,sans-serif;display:grid;place-items:center;height:90vh;color:#444">%s</body>`, msg)
		select {
		case got <- res:
		default:
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	q := url.Values{
		"client_id":             {a.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {Scope},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		// offline and consent: a refresh token comes every time, also for
		// an account that agreed before; select_account: the person picks
		// which of their accounts to connect.
		"access_type": {"offline"},
		"prompt":      {"select_account consent"},
	}
	if err := open(a.endpoints().Auth + "?" + q.Encode()); err != nil {
		return Token{}, err
	}
	var res result
	select {
	case <-ctx.Done():
		return Token{}, ctx.Err()
	case res = <-got:
	}
	if res.err != nil {
		return Token{}, res.err
	}
	return a.token(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {res.code},
		"code_verifier": {verifier},
		"redirect_uri":  {redirect},
	}, true)
}

// Refresh buys a new access token with a refresh token.
func (a *App) Refresh(ctx context.Context, refresh string) (Token, error) {
	t, err := a.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}}, false)
	if err != nil {
		var oe *OAuthError
		if errors.As(err, &oe) && oe.Code == "invalid_grant" {
			return Token{}, ErrRevoked
		}
		return Token{}, err
	}
	if t.Refresh == "" {
		t.Refresh = refresh
	}
	return t, nil
}

// token asks the token endpoint. first is a sign-in, whose answer must
// carry a refresh token and the scope.
func (a *App) token(ctx context.Context, form url.Values, first bool) (Token, error) {
	form.Set("client_id", a.ClientID)
	form.Set("client_secret", a.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.endpoints().Token, strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := a.http().Do(req)
	if err != nil {
		return Token{}, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return Token{}, err
	}
	var out struct {
		AccessToken  string `json:"access_token"`
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
		Error        string `json:"error"`
		Description  string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &out)
	if res.StatusCode != http.StatusOK || out.Error != "" || out.AccessToken == "" {
		code := out.Error
		if code == "" {
			code = "token request failed"
		}
		return Token{}, &OAuthError{Code: code, Description: out.Description, Status: res.StatusCode}
	}
	if first {
		// Google lets a person untick a permission on its page.
		if !strings.Contains(" "+out.Scope+" ", " "+Scope+" ") {
			return Token{}, ErrNoMailScope
		}
		if out.RefreshToken == "" {
			return Token{}, errors.New("gmail: the sign-in gave no refresh token")
		}
	}
	return Token{
		Access:  out.AccessToken,
		Expires: time.Now().Add(time.Duration(out.ExpiresIn) * time.Second),
		Refresh: out.RefreshToken,
	}, nil
}

package main

import (
	"crypto/sha256"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const token = "test-token-0123456789"

func newTestServer(t *testing.T) *httptest.Server {
	sum := sha256.Sum256([]byte(token))
	s := &server{dir: t.TempDir(), tokenHash: sum[:]}
	ts := httptest.NewServer(s.routes())
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, ts *httptest.Server, method, path, body string, auth bool) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if auth {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

const id = "abcdefghijklmnop1234"

func TestPublishAndUnpublish(t *testing.T) {
	ts := newTestServer(t)

	if res, _ := do(t, ts, "PUT", "/api/shares/"+id+"/files/a.png", "png", false); res.StatusCode != 401 {
		t.Fatalf("upload without token: %d", res.StatusCode)
	}
	if res, _ := do(t, ts, "PUT", "/api/shares/"+id+"/files/a.png", "png", true); res.StatusCode != 200 {
		t.Fatalf("upload: %d", res.StatusCode)
	}
	// Uploaded but not published: nothing is served.
	if res, _ := do(t, ts, "GET", "/s/"+id+"/f/a.png", "", false); res.StatusCode != 404 {
		t.Fatalf("file before publish: %d", res.StatusCode)
	}
	_, body := do(t, ts, "POST", "/api/shares/"+id+"/missing", `{"files":[{"name":"a.png","size":3},{"name":"b.mp4","size":9}]}`, true)
	if !strings.Contains(body, `["b.mp4"]`) {
		t.Fatalf("missing: %s", body)
	}
	if res, _ := do(t, ts, "PUT", "/api/shares/"+id, `{"html":"<p>hi</p>","files":["a.png","b.mp4"]}`, true); res.StatusCode != 409 {
		t.Fatalf("publish with a missing file: %d", res.StatusCode)
	}
	if res, _ := do(t, ts, "PUT", "/api/shares/"+id, `{"html":"<p>hi</p>","files":["a.png"]}`, true); res.StatusCode != 200 {
		t.Fatalf("publish: %d", res.StatusCode)
	}
	res, body := do(t, ts, "GET", "/s/"+id, "", false)
	if res.StatusCode != 200 || body != "<p>hi</p>" {
		t.Fatalf("page: %d %q", res.StatusCode, body)
	}
	if !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") || res.Header.Get("X-Robots-Tag") == "" {
		t.Fatalf("page headers: %v", res.Header)
	}
	if res, _ := do(t, ts, "GET", "/s/"+id+"/f/a.png", "", false); res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("file: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}

	// An update drops files the page no longer uses.
	do(t, ts, "PUT", "/api/shares/"+id, `{"html":"<p>v2</p>","files":[]}`, true)
	if res, _ := do(t, ts, "GET", "/s/"+id+"/f/a.png", "", false); res.StatusCode != 404 {
		t.Fatalf("dropped file: %d", res.StatusCode)
	}

	if res, _ := do(t, ts, "DELETE", "/api/shares/"+id, "", true); res.StatusCode != 200 {
		t.Fatalf("unpublish: %d", res.StatusCode)
	}
	if res, _ := do(t, ts, "GET", "/s/"+id, "", false); res.StatusCode != 404 {
		t.Fatalf("page after unpublish: %d", res.StatusCode)
	}
}

func TestFileKinds(t *testing.T) {
	ts := newTestServer(t)
	for _, n := range []string{"x.js", "y.html", "z.svg"} {
		do(t, ts, "PUT", "/api/shares/"+id+"/files/"+n, "<script>alert(1)</script>", true)
	}
	do(t, ts, "PUT", "/api/shares/"+id, `{"html":"p","files":["x.js","y.html","z.svg"]}`, true)

	res, _ := do(t, ts, "GET", "/s/"+id+"/f/x.js", "", false)
	if res.Header.Get("Content-Type") != "application/octet-stream" || res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("a .js file must not be a script: %v", res.Header)
	}
	res, _ = do(t, ts, "GET", "/s/"+id+"/f/y.html", "", false)
	if !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox allow-scripts") {
		t.Fatalf("an HTML block must be sandboxed: %v", res.Header)
	}
	res, _ = do(t, ts, "GET", "/s/"+id+"/f/z.svg", "", false)
	if !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("an SVG must be sandboxed: %v", res.Header)
	}
}

func TestBadNames(t *testing.T) {
	ts := newTestServer(t)
	for _, p := range []string{
		"/api/shares/short/files/a.png",
		"/api/shares/" + id + "/files/.hidden",
		"/api/shares/" + id + "/files/index.html",
		"/api/shares/" + id + "/files/a%2F..%2Fb",
	} {
		if res, _ := do(t, ts, "PUT", p, "x", true); res.StatusCode != 400 && res.StatusCode != 404 {
			t.Fatalf("%s: %d", p, res.StatusCode)
		}
	}
}

func TestIcons(t *testing.T) {
	ts := newTestServer(t)
	for path, typ := range map[string]string{"/favicon.ico": "image/x-icon", "/apple-touch-icon.png": "image/png"} {
		res, body := do(t, ts, "GET", path, "", false)
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != typ || len(body) < 100 {
			t.Fatalf("%s: %d %s %d bytes", path, res.StatusCode, res.Header.Get("Content-Type"), len(body))
		}
	}
}

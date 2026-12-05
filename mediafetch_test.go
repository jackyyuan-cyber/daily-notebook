package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveDownload(t *testing.T) {
	dir := t.TempDir()
	u, _ := url.Parse("https://cdn.example.com/clips/%E7%8C%AB.mp4?x=1")

	h := http.Header{"Content-Type": {"application/octet-stream"}}
	got, err := saveDownload(dir, u, h, strings.NewReader("fake video"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "猫.mp4" || got.Mime != "video/mp4" || got.Size != 10 || !mediaFileRE.MatchString(got.File) {
		t.Fatalf("unexpected result: %+v", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, got.File)); err != nil || string(b) != "fake video" {
		t.Fatalf("file not in place: %v %q", err, b)
	}

	// A page, not a video: refused, and nothing left behind.
	page, _ := url.Parse("https://example.com/watch")
	if _, err := saveDownload(dir, page, http.Header{"Content-Type": {"text/html"}}, strings.NewReader("<html>")); err == nil {
		t.Fatal("accepted an HTML page")
	}
	// Declared too large: refused before reading.
	big := http.Header{"Content-Type": {"video/webm"}, "Content-Length": {"999999999999"}}
	if _, err := saveDownload(dir, u, big, strings.NewReader("")); err == nil {
		t.Fatal("accepted an oversized video")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want only the first download in dir, got %d entries", len(entries))
	}

	// A video type without an extension gets one from its type.
	bare, _ := url.Parse("https://example.com/stream")
	got, err = saveDownload(dir, bare, http.Header{"Content-Type": {"video/webm"}}, strings.NewReader("w"))
	if err != nil || !strings.HasSuffix(got.File, ".webm") {
		t.Fatalf("want .webm, got %+v %v", got, err)
	}
}

func TestDownloadTo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/short":
			http.Redirect(w, r, "/files/clip.mp4", http.StatusFound)
		case "/files/clip.mp4":
			w.Header().Set("Content-Type", "binary/octet-stream") // as COS / S3 often send
			_, _ = w.Write([]byte("mp4 bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()

	got, err := downloadTo(context.Background(), dir, srv.URL+"/short")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "clip.mp4" || got.Mime != "video/mp4" || got.Size != 9 {
		t.Fatalf("unexpected result: %+v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, got.File)); string(b) != "mp4 bytes" {
		t.Fatalf("wrong bytes %q", b)
	}
	if _, err := downloadTo(context.Background(), dir, srv.URL+"/missing.mp4"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("want a 404 error, got %v", err)
	}
	if _, err := downloadTo(context.Background(), dir, "file:///etc/passwd"); err == nil {
		t.Fatal("accepted a non-web address")
	}
}

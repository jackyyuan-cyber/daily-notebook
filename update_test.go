package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"runtime"
	"strings"
	"testing"

	cos "github.com/tencentyun/cos-go-sdk-v5"
)

// The release source reads releases/<base name> of whatever URL the
// manifest gives, with signed requests.
func TestCOSReleases(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Authorization"), "q-sign-algorithm") {
			http.Error(w, "unsigned", http.StatusForbidden)
			return
		}
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/releases/update-" + runtime.GOOS + "-" + runtime.GOARCH + ".json":
			io.WriteString(w, `{"version":"9.9.9"}`)
		case "/releases/app-9.9.9.tar.gz":
			io.WriteString(w, "archive")
		default:
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>not found</Message></Error>`)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	src := cosReleases{client: func() (*cos.Client, error) {
		return cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{
			Transport: &cos.AuthorizationTransport{SecretID: "id", SecretKey: "key"},
		}), nil
	}}
	ctx := context.Background()

	read := func(rc io.ReadCloser, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		b, _ := io.ReadAll(rc)
		return string(b)
	}
	if got := read(src.Manifest(ctx, false)); got != `{"version":"9.9.9"}` {
		t.Errorf("manifest = %q", got)
	}
	if got := read(src.Open(ctx, "https://bucket-1.cos.ap-nanjing.myqcloud.com/releases/app-9.9.9.tar.gz")); got != "archive" {
		t.Errorf("archive = %q", got)
	}
	// A missing file is errNotPublished, also through mygo's wrapping, which
	// check reads as "up to date" for the manifest.
	_, err := src.Open(ctx, "https://x/releases/missing.tar.gz")
	if !errors.Is(fmt.Errorf("mygo: checking for updates: %w", err), errNotPublished) {
		t.Errorf("missing file: %v", err)
	}
	if len(paths) != 3 {
		t.Errorf("requests = %v", paths)
	}
}

func TestReleaseSourceNeedsSync(t *testing.T) {
	src := cosReleases{client: func() (*cos.Client, error) { return nil, errSyncOff }}
	if _, err := src.Manifest(context.Background(), false); !errors.Is(err, errSyncOff) {
		t.Fatalf("err = %v", err)
	}
	if got := friendlyError(errSyncOff); !strings.Contains(got, "同步") {
		t.Errorf("friendlyError = %q", got)
	}
}

func TestFriendlyErrorDropsMygoPrefix(t *testing.T) {
	got := friendlyError(errors.New("mygo: checking for updates: something odd"))
	if got != "something odd" {
		t.Errorf("friendlyError = %q", got)
	}
}

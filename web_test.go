package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestReadPreview(t *testing.T) {
	page := `<!doctype html><html><head>
<meta charset="utf-8">
<title>  Plain   title </title>
<meta property="og:title" content="OG &amp; title">
<meta name="description" content="A page.">
<meta property="og:image" content="/img/cover.png">
<link rel="apple-touch-icon" href="https://cdn.example.com/icon.png">
<link rel="icon" href="/favicon.svg">
</head><body><meta property="og:description" content="ignored, in the body"></body></html>`
	final, _ := url.Parse("https://www.example.com/a/b?x=1")
	h := http.Header{"Content-Type": {"text/html; charset=utf-8"}}
	p, err := readPreview(final, h, strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "OG & title" {
		t.Errorf("title = %q", p.Title)
	}
	if p.Description != "A page." {
		t.Errorf("description = %q", p.Description)
	}
	if p.Image != "https://www.example.com/img/cover.png" {
		t.Errorf("image = %q", p.Image)
	}
	if p.Icon != "https://cdn.example.com/icon.png" {
		t.Errorf("icon = %q", p.Icon)
	}
	if p.Site != "example.com" || !p.Embeddable {
		t.Errorf("site = %q embeddable = %v", p.Site, p.Embeddable)
	}
}

func TestReadPreviewGBK(t *testing.T) {
	// "中文标题" in GBK.
	title := []byte{0xd6, 0xd0, 0xce, 0xc4, 0xb1, 0xea, 0xcc, 0xe2}
	page := append(append([]byte(`<html><head><meta charset="gbk"><title>`), title...), []byte(`</title></head></html>`)...)
	final, _ := url.Parse("https://example.cn/")
	p, err := readPreview(final, http.Header{"Content-Type": {"text/html"}}, bytes.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "中文标题" {
		t.Errorf("title = %q", p.Title)
	}
	if p.Icon != "https://example.cn/favicon.ico" {
		t.Errorf("icon = %q", p.Icon)
	}
}

func TestReadPreviewFile(t *testing.T) {
	final, _ := url.Parse("https://example.com/files/%E6%8A%A5%E5%91%8A.pdf")
	p, _ := readPreview(final, http.Header{"Content-Type": {"application/pdf"}}, strings.NewReader("%PDF"))
	if p.Title != "报告.pdf" {
		t.Errorf("title = %q", p.Title)
	}
}

func TestFrameable(t *testing.T) {
	cases := []struct {
		h    http.Header
		want bool
	}{
		{http.Header{}, true},
		{http.Header{"X-Frame-Options": {"SAMEORIGIN"}}, false},
		{http.Header{"X-Frame-Options": {"deny"}}, false},
		{http.Header{"Content-Security-Policy": {"default-src 'self'; frame-ancestors 'self'"}}, false},
		{http.Header{"Content-Security-Policy": {"frame-ancestors *"}}, true},
		{http.Header{"Content-Security-Policy": {"default-src 'self'"}}, true},
	}
	for i, c := range cases {
		if got := frameable(c.h); got != c.want {
			t.Errorf("%d: frameable = %v, want %v", i, got, c.want)
		}
	}
}

func TestReadImage(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	// CDNs often send image bytes as octet-stream: the bytes decide.
	img, err := readImage(http.Header{"Content-Type": {"application/octet-stream"}}, bytes.NewReader(png))
	if err != nil || img.Mime != "image/png" || !bytes.Equal(img.Data, png) {
		t.Fatalf("png: %+v, %v", img, err)
	}
	// SVG sniffs as text: the header's image type is kept.
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)
	if img, err := readImage(http.Header{"Content-Type": {"image/svg+xml"}}, bytes.NewReader(svg)); err != nil || img.Mime != "image/svg+xml" {
		t.Fatalf("svg: %+v, %v", img, err)
	}
	if _, err := readImage(http.Header{"Content-Type": {"text/html; charset=utf-8"}}, strings.NewReader("<html></html>")); err == nil {
		t.Error("a web page was accepted as an image")
	}
	if _, err := readImage(http.Header{"Content-Length": {"30000000"}}, bytes.NewReader(png)); err == nil {
		t.Error("an oversized Content-Length was accepted")
	}
	big := io.MultiReader(bytes.NewReader(png), bytes.NewReader(make([]byte, maxImageBytes)))
	if _, err := readImage(http.Header{}, big); err == nil {
		t.Error("an oversized body was accepted")
	}
}

func TestWebImage(t *testing.T) {
	gif := []byte("GIF89a\x01\x00\x01\x00")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a.gif":
			_, _ = w.Write(gif)
		case "/moved":
			http.Redirect(w, r, "/a.gif", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	img, err := Web{}.Image(context.Background(), srv.URL+"/moved")
	if err != nil || img.Mime != "image/gif" || !bytes.Equal(img.Data, gif) {
		t.Fatalf("got %+v, %v", img, err)
	}
	if _, err := (Web{}).Image(context.Background(), srv.URL+"/missing.png"); err == nil {
		t.Error("a 404 was accepted")
	}
	if _, err := (Web{}).Image(context.Background(), "file:///etc/passwd"); err == nil {
		t.Error("a file address was accepted")
	}
}

package main

// Download keeps a note's own copy of a video it links to (an mp4 address):
// the file is streamed from the web into the media folder, like a video
// dropped into the note, so it plays offline and syncs with the note instead
// of depending on the other site.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DownloadedFile is a web file now kept in the media folder.
type DownloadedFile struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Size int64  `json:"size"`
	Mime string `json:"mime"`
	// Name is the file name from the address, such as "clip.mp4".
	Name string `json:"name"`
}

var videoExtRE = regexp.MustCompile(`(?i)\.(mp4|webm|mov|m4v|ogv)$`)

// No overall timeout: a large video may take minutes. The page's context
// and the header / idle limits below still stop a dead download.
var downloadClient = &http.Client{
	CheckRedirect: previewClient.CheckRedirect,
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
	},
}

// Download streams a web video into the media folder, up to the media size
// limit. Only videos are accepted.
func (m *Media) Download(ctx context.Context, rawURL string) (DownloadedFile, error) {
	dir, err := mediaDir()
	if err != nil {
		return DownloadedFile{}, err
	}
	return downloadTo(ctx, dir, rawURL)
}

func downloadTo(ctx context.Context, dir, rawURL string) (DownloadedFile, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return DownloadedFile{}, fmt.Errorf("不是网络地址：%q", rawURL)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return DownloadedFile{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/605.1.15")
	req.Header.Set("Accept", "video/*,*/*;q=0.5")
	res, err := downloadClient.Do(req)
	if err != nil {
		return DownloadedFile{}, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return DownloadedFile{}, fmt.Errorf("网站返回 %s", res.Status)
	}
	return saveDownload(dir, res.Request.URL, res.Header, res.Body)
}

// saveDownload checks a response is a video within the size limit and moves
// it into dir under a new id.
func saveDownload(dir string, final *url.URL, header http.Header, body io.Reader) (DownloadedFile, error) {
	name := fileNameOf(final)
	typ, _, _ := mime.ParseMediaType(header.Get("Content-Type"))
	switch {
	case strings.HasPrefix(typ, "video/"):
	case (typ == "" || typ == "application/octet-stream" || typ == "binary/octet-stream") && videoExtRE.MatchString(name):
		typ = videoMime(name)
	default:
		return DownloadedFile{}, fmt.Errorf("不是视频（%s）", first(typ, "未知类型"))
	}
	if cl := header.Get("Content-Length"); cl != "" {
		if n, err := strconv.ParseInt(cl, 10, 64); err == nil && n > MaxMediaSize {
			return DownloadedFile{}, fmt.Errorf("视频超过 %d MB 上限", MaxMediaSize>>20)
		}
	}
	tmp, err := os.CreateTemp(dir, ".download-*")
	if err != nil {
		return DownloadedFile{}, err
	}
	n, err := io.Copy(tmp, io.LimitReader(body, MaxMediaSize+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > MaxMediaSize {
		err = fmt.Errorf("视频超过 %d MB 上限", MaxMediaSize>>20)
	}
	if err == nil && n == 0 {
		err = errors.New("文件为空")
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return DownloadedFile{}, err
	}
	id := randomID()
	ext := extOf(name)
	if ext == "bin" {
		if exts, _ := mime.ExtensionsByType(typ); len(exts) > 0 {
			ext = extOf(exts[0])
		} else {
			ext = "mp4"
		}
	}
	file := id + "." + ext
	if err := os.Rename(tmp.Name(), filepath.Join(dir, file)); err != nil {
		_ = os.Remove(tmp.Name())
		return DownloadedFile{}, err
	}
	return DownloadedFile{ID: id, File: file, Size: n, Mime: typ, Name: name}, nil
}

// fileNameOf is the last path segment of an address, or "video".
func fileNameOf(u *url.URL) string {
	if name, err := url.PathUnescape(path.Base(u.Path)); err == nil && name != "/" && name != "." && name != "" {
		return name
	}
	return "video"
}

func videoMime(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".webm":
		return "video/webm"
	case ".mov":
		return "video/quicktime"
	case ".ogv":
		return "video/ogg"
	default:
		return "video/mp4"
	}
}

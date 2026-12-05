package main

// Share publishes notes as static pages on the user's own server
// (cmd/share-server). The page renders the note to HTML; this uploads it
// with its files and the token from the Keychain. Large files (videos) go
// straight from the media folder, and only when the server lacks them.
// A shared note is plaintext on that server: sync encryption does not apply.

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

const secretShareToken = "share-token"

// ShareSettings is the share server this Mac publishes to.
type ShareSettings struct {
	// URL is the server's address, such as https://share.example.com.
	URL string `json:"url"`
	// Connected is true when a token for it is in the Keychain.
	Connected bool `json:"connected"`
}

// ShareFile is one file a shared page uses: Media names a file in the media
// folder; otherwise Data holds its bytes (base64).
type ShareFile struct {
	Name  string `json:"name"`
	Media string `json:"media,omitempty"`
	Data  string `json:"data,omitempty"`
}

// Share publishes notes to the user's share server.
type Share struct {
	mu     sync.Mutex
	loaded bool
	url    string
	token  string // read from the Keychain once (each read may ask)
}

var shareClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	},
}

func shareSettingsPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "share-settings.json"), nil
}

func (s *Share) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	p, err := shareSettingsPath()
	if err != nil {
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var saved struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(data, &saved) != nil || saved.URL == "" {
		return
	}
	s.url = saved.URL
	if b, err := secrets.Get(secretShareToken); err == nil {
		s.token = string(b)
	}
}

func (s *Share) current() ShareSettings {
	return ShareSettings{URL: s.url, Connected: s.url != "" && s.token != ""}
}

// Settings returns the share server, without the token.
func (s *Share) Settings() ShareSettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.current()
}

// normalizeShareURL accepts https, and http only for this machine (tests).
func normalizeShareURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("不是有效的网址：%s", raw)
	}
	host := u.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("分享服务器要用 https:// 地址")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// Connect checks the token against the server and saves both: the address
// in the data folder, the token in the Keychain.
func (s *Share) Connect(rawURL, token string) (ShareSettings, error) {
	base, err := normalizeShareURL(rawURL)
	if err != nil {
		return ShareSettings{}, err
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return ShareSettings{}, errors.New("请填写上传令牌")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := shareCall(ctx, base, token, http.MethodGet, "/api/ping", nil, ""); err != nil {
		return ShareSettings{}, err
	}
	if err := secrets.Set(secretShareToken, []byte(token)); err != nil {
		return ShareSettings{}, fmt.Errorf("保存令牌到钥匙串失败：%w", err)
	}
	p, err := shareSettingsPath()
	if err != nil {
		return ShareSettings{}, err
	}
	data, _ := json.Marshal(map[string]string{"url": base})
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return ShareSettings{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded, s.url, s.token = true, base, token
	return s.current(), nil
}

// Disconnect forgets the server and its token. Published pages stay up.
func (s *Share) Disconnect() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loaded, s.url, s.token = true, "", ""
	_ = secrets.Delete(secretShareToken)
	p, err := shareSettingsPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Share) server() (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if s.url == "" || s.token == "" {
		return "", "", errors.New("还没有连接分享服务器（设置 → 分享）")
	}
	return s.url, s.token, nil
}

// Publish uploads a page and the files it uses, and returns its address.
// Files the server already has at the same size are not sent again. The
// page goes last, so it never points at a file that is not there yet.
func (s *Share) Publish(id, html string, files []ShareFile) (string, error) {
	base, token, err := s.server()
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	type item struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
	}
	list := make([]item, len(files))
	names := make([]string, len(files))
	data := make([][]byte, len(files))
	for i, f := range files {
		names[i] = f.Name
		if f.Media != "" {
			p, err := mediaPath(f.Media)
			if err != nil {
				return "", err
			}
			st, err := os.Stat(p)
			if err != nil {
				return "", fmt.Errorf("文件不在这台 Mac 上：%s", f.Media)
			}
			list[i] = item{f.Name, st.Size()}
		} else {
			b, err := base64.StdEncoding.DecodeString(f.Data)
			if err != nil {
				return "", fmt.Errorf("%s：%w", f.Name, err)
			}
			data[i] = b
			list[i] = item{f.Name, int64(len(b))}
		}
	}
	body, _ := json.Marshal(map[string]any{"files": list})
	res, err := shareCall(ctx, base, token, http.MethodPost, "/api/shares/"+url.PathEscape(id)+"/missing", bytes.NewReader(body), "application/json")
	if err != nil {
		return "", err
	}
	var missing struct {
		Missing []string `json:"missing"`
	}
	if err := json.Unmarshal(res, &missing); err != nil {
		return "", fmt.Errorf("分享服务器的回答看不懂：%w", err)
	}
	need := map[string]bool{}
	for _, n := range missing.Missing {
		need[n] = true
	}
	for i, f := range files {
		if !need[f.Name] {
			continue
		}
		if err := shareUpload(ctx, base, token, id, f, data[i]); err != nil {
			return "", err
		}
	}
	body, _ = json.Marshal(map[string]any{"html": html, "files": names})
	if _, err := shareCall(ctx, base, token, http.MethodPut, "/api/shares/"+url.PathEscape(id), bytes.NewReader(body), "application/json"); err != nil {
		return "", err
	}
	return base + "/s/" + id, nil
}

// Unpublish deletes a page and its files from the server.
func (s *Share) Unpublish(id string) error {
	base, token, err := s.server()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err = shareCall(ctx, base, token, http.MethodDelete, "/api/shares/"+url.PathEscape(id), nil, "")
	return err
}

func shareUpload(ctx context.Context, base, token, id string, f ShareFile, data []byte) error {
	path := "/api/shares/" + url.PathEscape(id) + "/files/" + url.PathEscape(f.Name)
	if f.Media == "" {
		_, err := shareCall(ctx, base, token, http.MethodPut, path, bytes.NewReader(data), "application/octet-stream")
		return err
	}
	p, err := mediaPath(f.Media)
	if err != nil {
		return err
	}
	file, err := os.Open(p)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = shareCall(ctx, base, token, http.MethodPut, path, file, "application/octet-stream")
	return err
}

func shareCall(ctx context.Context, base, token, method, path string, body io.Reader, typ string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return nil, err
	}
	if f, ok := body.(*os.File); ok {
		if st, err := f.Stat(); err == nil {
			req.ContentLength = st.Size()
		}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	res, err := shareClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上分享服务器：%w", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return nil, errors.New("分享服务器拒绝了令牌，请在「设置 → 分享」重新连接")
	case res.StatusCode >= 300:
		return nil, fmt.Errorf("分享服务器出错（%s）：%s", res.Status, strings.TrimSpace(string(data)))
	}
	return data, nil
}

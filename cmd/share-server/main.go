// share-server publishes notes shared from Daily Notebook as static pages.
//
// The app renders a note to HTML on the Mac and uploads it here with the
// token; visitors read it at /s/<id>. Making a note private again deletes
// everything of it from this server, so a private note is not here at all.
//
//	GET    /s/<id>                         the page (404 unless published)
//	GET    /s/<id>/f/<name>                a file of the page
//	GET    /_/share.js                     the one script pages may run
//	GET    /api/ping                       token check
//	POST   /api/shares/<id>/missing        which of these files to upload
//	PUT    /api/shares/<id>/files/<name>   upload one file (raw body)
//	PUT    /api/shares/<id>                publish: the page, and the files to keep
//	DELETE /api/shares/<id>                unpublish: delete it all
//
// Only the SHA-256 of the token is configured here (DN_SHARE_TOKEN_SHA256),
// so the server's own files never hold a working token. It listens on
// localhost; Caddy in front of it does TLS.
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	idRE   = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
	nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

const (
	indexFile   = "index.html"
	maxFile     = 1 << 30 // one upload
	maxPage     = 32 << 20
	maxFileList = 10000
)

//go:embed share.js
var shareJS []byte

// The app icon, made by icons/gen.go from resources/icon.png.
var (
	//go:embed icons/favicon.ico
	faviconICO []byte
	//go:embed icons/apple-touch-icon.png
	appleTouchIcon []byte
)

// pageCSP lets a page show its own files, web images and embeds, and run
// /_/share.js and nothing else: files of the page are served as non-scripts
// with nosniff, so even an uploaded .js cannot run.
const pageCSP = "default-src 'none'; img-src 'self' https: data:; media-src 'self' https:; " +
	"style-src 'unsafe-inline'; script-src 'self'; frame-src 'self' https:; font-src 'self' data:; " +
	"base-uri 'self'; form-action 'none'; frame-ancestors 'none'"

type server struct {
	dir       string
	tokenHash []byte
	mu        sync.Mutex // publishing and deleting
}

func main() {
	addr := flag.String("addr", "127.0.0.1:18790", "listen address")
	dir := flag.String("dir", "/var/lib/dn-share", "where shares are kept")
	flag.Parse()
	h, err := hex.DecodeString(strings.TrimSpace(os.Getenv("DN_SHARE_TOKEN_SHA256")))
	if err != nil || len(h) != sha256.Size {
		log.Fatal("DN_SHARE_TOKEN_SHA256 must be the hex SHA-256 of the upload token")
	}
	if err := os.MkdirAll(*dir, 0o755); err != nil {
		log.Fatal(err)
	}
	s := &server{dir: *dir, tokenHash: h}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           s.routes(),
		ReadHeaderTimeout: 20 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	log.Printf("share-server on %s, files in %s", *addr, *dir)
	log.Fatal(srv.ListenAndServe())
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		common(w)
		http.Error(w, "Daily Notebook", http.StatusNotFound)
	})
	mux.HandleFunc("GET /_/share.js", func(w http.ResponseWriter, r *http.Request) {
		common(w)
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_, _ = w.Write(shareJS)
	})
	icon := func(typ string, data []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			common(w)
			w.Header().Set("Content-Type", typ)
			w.Header().Set("Cache-Control", "public, max-age=604800")
			_, _ = w.Write(data)
		}
	}
	mux.HandleFunc("GET /favicon.ico", icon("image/x-icon", faviconICO))
	// iOS asks for these at the root when a page is added to the home screen.
	mux.HandleFunc("GET /apple-touch-icon.png", icon("image/png", appleTouchIcon))
	mux.HandleFunc("GET /apple-touch-icon-precomposed.png", icon("image/png", appleTouchIcon))
	mux.HandleFunc("GET /s/{id}", s.page)
	mux.HandleFunc("GET /s/{id}/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/s/"+r.PathValue("id"), http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /s/{id}/f/{name}", s.file)
	mux.HandleFunc("GET /api/ping", s.auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("POST /api/shares/{id}/missing", s.auth(s.missing))
	mux.HandleFunc("PUT /api/shares/{id}/files/{name}", s.auth(s.upload))
	mux.HandleFunc("PUT /api/shares/{id}", s.auth(s.publish))
	mux.HandleFunc("DELETE /api/shares/{id}", s.auth(s.unpublish))
	return mux
}

// common goes on every response: nothing here is for search engines, and
// links out never tell where they came from.
func common(w http.ResponseWriter) {
	h := w.Header()
	h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
}

func (s *server) shareDir(id string) (string, bool) {
	if !idRE.MatchString(id) {
		return "", false
	}
	return filepath.Join(s.dir, id), true
}

func (s *server) published(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, indexFile))
	return err == nil
}

func (s *server) page(w http.ResponseWriter, r *http.Request) {
	common(w)
	dir, ok := s.shareDir(r.PathValue("id"))
	if !ok {
		notFound(w)
		return
	}
	f, err := os.Open(filepath.Join(dir, indexFile))
	if err != nil {
		notFound(w)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		notFound(w)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pageCSP)
	// Revalidate every time: an update or unpublish shows at once.
	h.Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, indexFile, st.ModTime(), f)
}

// inlineTypes are shown in the page; anything else downloads. HTML files are
// HTML blocks: they run in a sandbox (an opaque origin) even when opened
// directly. PDFs cannot be sandboxed (the viewer refuses), and are not active.
func fileHeaders(h http.Header, name string) {
	ext := strings.ToLower(filepath.Ext(name))
	typ := mime.TypeByExtension(ext)
	switch {
	case ext == ".html":
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "sandbox allow-scripts allow-popups allow-forms allow-modals")
	case ext == ".pdf":
		h.Set("Content-Type", "application/pdf")
	case strings.HasPrefix(typ, "image/") || strings.HasPrefix(typ, "video/") || strings.HasPrefix(typ, "audio/"):
		h.Set("Content-Type", typ)
		h.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; media-src 'self'")
	default:
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", "attachment")
		h.Set("Content-Security-Policy", "sandbox")
	}
}

func (s *server) file(w http.ResponseWriter, r *http.Request) {
	common(w)
	dir, ok := s.shareDir(r.PathValue("id"))
	name := r.PathValue("name")
	if !ok || !nameRE.MatchString(name) || name == indexFile || !s.published(dir) {
		notFound(w)
		return
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		notFound(w)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		notFound(w)
		return
	}
	fileHeaders(w.Header(), name)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, name, st.ModTime(), f)
}

func notFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><meta name="viewport" content="width=device-width">`+
		`<title>不存在或未公开</title><body style="font:15px/1.6 -apple-system,'PingFang SC',sans-serif;color:#666;display:grid;place-items:center;min-height:90vh;margin:0">`+
		`<p>这个分享不存在，或已设为私有。</p>`)
}

func (s *server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		common(w)
		w.Header().Set("Cache-Control", "no-store")
		tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		sum := sha256.Sum256([]byte(tok))
		if !ok || subtle.ConstantTimeCompare(sum[:], s.tokenHash) != 1 {
			time.Sleep(300 * time.Millisecond)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

type fileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// missing answers which of the listed files are not here at that size, so
// an update does not send a large video again.
func (s *server) missing(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.shareDir(r.PathValue("id"))
	if !ok {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	var in struct {
		Files []fileInfo `json:"files"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil || len(in.Files) > maxFileList {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	out := []string{}
	for _, f := range in.Files {
		if !nameRE.MatchString(f.Name) || f.Name == indexFile {
			http.Error(w, "bad file name: "+f.Name, http.StatusBadRequest)
			return
		}
		st, err := os.Stat(filepath.Join(dir, f.Name))
		if err != nil || st.Size() != f.Size {
			out = append(out, f.Name)
		}
	}
	writeJSON(w, map[string]any{"missing": out})
}

func (s *server) upload(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.shareDir(r.PathValue("id"))
	name := r.PathValue("name")
	if !ok || !nameRE.MatchString(name) || name == indexFile {
		http.Error(w, "bad name", http.StatusBadRequest)
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	n, err := writeAtomic(filepath.Join(dir, name), http.MaxBytesReader(w, r.Body, maxFile))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"size": n})
}

// publish writes the page and deletes files the page no longer uses. Every
// listed file must be here first, so a page never points at a missing one.
func (s *server) publish(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.shareDir(r.PathValue("id"))
	if !ok {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	var in struct {
		HTML  string   `json:"html"`
		Files []string `json:"files"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPage)).Decode(&in); err != nil || in.HTML == "" || len(in.Files) > maxFileList {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	keep := map[string]bool{indexFile: true}
	for _, f := range in.Files {
		if !nameRE.MatchString(f) || f == indexFile {
			http.Error(w, "bad file name: "+f, http.StatusBadRequest)
			return
		}
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			http.Error(w, "file not uploaded: "+f, http.StatusConflict)
			return
		}
		keep[f] = true
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if _, err := writeAtomic(filepath.Join(dir, indexFile), strings.NewReader(in.HTML)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !keep[e.Name()] {
			_ = os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) unpublish(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.shareDir(r.PathValue("id"))
	if !ok {
		http.Error(w, "bad id", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The page first: from here on nothing of it is served.
	if err := os.Remove(filepath.Join(dir, indexFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := os.RemoveAll(dir); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

// writeAtomic writes through a temporary file, so a reader never sees half
// a file and a failed upload leaves the old one.
func writeAtomic(path string, body io.Reader) (int64, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".up-*")
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(tmp, body)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return 0, err
	}
	return n, nil
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("write: %v", err)
	}
}

func init() {
	// Not every server has /etc/mime.types.
	for ext, typ := range map[string]string{
		".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
		".ogv": "video/ogg", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
		".gif": "image/gif", ".webp": "image/webp", ".svg": "image/svg+xml", ".avif": "image/avif",
		".heic": "image/heic", ".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav",
	} {
		_ = mime.AddExtensionType(ext, typ)
	}
}

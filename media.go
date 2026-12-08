package main

// Media keeps large files (videos) as files under PathUserData/media and
// serves them to the page as media://localhost/<file>, with range requests
// so a <video> seeks without loading the whole file. The page imports a file
// in chunks (it may be hundreds of MB) and the sync engine moves the bytes
// with Cloud.PushFile / PullFile.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"daily-notebook/gui"

	"github.com/egoist/mygo"
)

// MaxMediaSize is the largest file the page may import.
const MaxMediaSize = 500 << 20

var mediaFileRE = regexp.MustCompile(`^[a-z0-9]{8,40}\.[a-z0-9]{1,8}$`)

// Media stores and serves large attachments.
type Media struct {
	cloud *Cloud
	mu    sync.Mutex
	open  map[string]*upload
}

type upload struct {
	f       *os.File
	written int64
	size    int64
	ext     string
}

// MediaFile describes an imported file.
type MediaFile struct {
	ID   string `json:"id"`
	File string `json:"file"`
	Size int64  `json:"size"`
}

func mediaDir() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "media")
	return dir, os.MkdirAll(dir, 0o755)
}

func mediaPath(file string) (string, error) {
	if !mediaFileRE.MatchString(file) {
		return "", fmt.Errorf("非法文件名：%s", file)
	}
	dir, err := mediaDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, file), nil
}

func randomID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func extOf(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "" || len(ext) > 8 || !regexp.MustCompile(`^[a-z0-9]+$`).MatchString(ext) {
		return "bin"
	}
	return ext
}

// Begin starts importing a file of size bytes and returns an upload id.
func (m *Media) Begin(name string, size int64) (string, error) {
	if size <= 0 {
		return "", errors.New("文件为空")
	}
	if size > MaxMediaSize {
		return "", fmt.Errorf("文件超过 %d MB 上限", MaxMediaSize>>20)
	}
	dir, err := mediaDir()
	if err != nil {
		return "", err
	}
	id := randomID()
	f, err := os.CreateTemp(dir, ".import-*")
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.open == nil {
		m.open = map[string]*upload{}
	}
	m.open[id] = &upload{f: f, size: size, ext: extOf(name)}
	return id, nil
}

// Append writes the next chunk of an import.
func (m *Media) Append(id string, chunk []byte) error {
	m.mu.Lock()
	u := m.open[id]
	m.mu.Unlock()
	if u == nil {
		return errors.New("导入已取消")
	}
	if u.written+int64(len(chunk)) > u.size {
		return errors.New("数据超出声明的大小")
	}
	n, err := u.f.Write(chunk)
	u.written += int64(n)
	return err
}

// Finish completes an import, moving the file into place.
func (m *Media) Finish(id string) (MediaFile, error) {
	m.mu.Lock()
	u := m.open[id]
	delete(m.open, id)
	m.mu.Unlock()
	if u == nil {
		return MediaFile{}, errors.New("导入已取消")
	}
	tmp := u.f.Name()
	if err := u.f.Close(); err != nil {
		_ = os.Remove(tmp)
		return MediaFile{}, err
	}
	if u.written != u.size {
		_ = os.Remove(tmp)
		return MediaFile{}, fmt.Errorf("文件不完整：%d / %d 字节", u.written, u.size)
	}
	file := id + "." + u.ext
	dst, err := mediaPath(file)
	if err != nil {
		_ = os.Remove(tmp)
		return MediaFile{}, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return MediaFile{}, err
	}
	return MediaFile{ID: id, File: file, Size: u.size}, nil
}

// importFile copies the file at path into dir under a new ID, keeping its
// extension, with the limits of an import by the page.
func importFile(dir, path string) (gui.StoredFile, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return gui.StoredFile{}, err
	case info.IsDir():
		return gui.StoredFile{}, errors.New("这是一个文件夹")
	case info.Size() <= 0:
		return gui.StoredFile{}, errors.New("文件为空")
	case info.Size() > MaxMediaSize:
		return gui.StoredFile{}, fmt.Errorf("文件超过 %d MB 上限", MaxMediaSize>>20)
	}
	tmp, err := os.CreateTemp(dir, ".import-*")
	if err != nil {
		return gui.StoredFile{}, err
	}
	tmp.Close()
	id := randomID()
	file := id + "." + extOf(path)
	if err = copyFile(path, tmp.Name()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, file))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return gui.StoredFile{}, err
	}
	// What was copied, should the file have changed meanwhile.
	size := info.Size()
	if st, err := os.Stat(filepath.Join(dir, file)); err == nil {
		size = st.Size()
	}
	return gui.StoredFile{ID: id, File: file, Size: size}, nil
}

// Abort drops an unfinished import.
func (m *Media) Abort(id string) {
	m.mu.Lock()
	u := m.open[id]
	delete(m.open, id)
	m.mu.Unlock()
	if u != nil {
		_ = u.f.Close()
		_ = os.Remove(u.f.Name())
	}
}

// Ensure makes sure a file is on this device, downloading it from the
// synced storage when another device added it. It reports whether it is.
func (m *Media) Ensure(ctx context.Context, file string) (bool, error) {
	p, err := mediaPath(file)
	if err != nil {
		return false, err
	}
	if _, err := os.Stat(p); err == nil {
		return true, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if m.cloud == nil {
		return false, nil
	}
	if err := m.cloud.PullFile(ctx, file); err != nil {
		return false, err
	}
	return true, nil
}

// Exists reports whether a file is on this device.
func (m *Media) Exists(file string) bool {
	p, err := mediaPath(file)
	if err != nil {
		return false
	}
	_, err = os.Stat(p)
	return err == nil
}

// Delete removes a file from this device; a missing one is not an error.
func (m *Media) Delete(file string) error {
	p, err := mediaPath(file)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// serveMedia registers media://localhost/<file> for the page's <video>.
func serveMedia() error {
	dir, err := mediaDir()
	if err != nil {
		return err
	}
	mygo.Protocol.Handle("media", mygo.FileServer(os.DirFS(dir)))
	return nil
}

// copyFile copies src to dst, replacing dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// safeName keeps a user-visible file name usable on disk.
func safeName(name, fallback string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < 32 {
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return fallback
	}
	return name
}

// tempCopy copies a media file to a temporary file named as the user knows
// it, so other apps show the real name and edits never touch the stored one.
func tempCopy(file, name string) (string, error) {
	src, err := mediaPath(file)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(tempRoot(), randomID())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	dst := filepath.Join(dir, safeName(name, file))
	if err := copyFile(src, dst); err != nil {
		return "", err
	}
	return dst, os.Chmod(dst, 0o600) // only you can read it
}

// OpenCopy opens a copy of a stored file in its default app (Excel, Numbers…).
func (m *Media) OpenCopy(ctx context.Context, file, name string) error {
	if ok, err := m.Ensure(ctx, file); err != nil || !ok {
		return errors.Join(errors.New("文件不在这台设备上"), err)
	}
	p, err := tempCopy(file, name)
	if err != nil {
		return err
	}
	return mygo.Shell.OpenPath(p)
}

// QuickLook shows a stored file in Quick Look.
func (m *Media) QuickLook(ctx context.Context, file, name string) error {
	if ok, err := m.Ensure(ctx, file); err != nil || !ok {
		return errors.Join(errors.New("文件不在这台设备上"), err)
	}
	p, err := tempCopy(file, name)
	if err != nil {
		return err
	}
	return mygo.Shell.PreviewItem(p)
}

// SaveAs asks where to save a copy of a stored file. It returns the chosen
// path, or "" when cancelled.
func (m *Media) SaveAs(ctx context.Context, file, name string) (string, error) {
	if ok, err := m.Ensure(ctx, file); err != nil || !ok {
		return "", errors.Join(errors.New("文件不在这台设备上"), err)
	}
	src, err := mediaPath(file)
	if err != nil {
		return "", err
	}
	dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mygo.CallerWindow(ctx),
		Title:       "另存为",
		DefaultPath: safeName(name, file),
	})
	if err != nil || dst == "" {
		return "", err
	}
	return dst, copyFile(src, dst)
}

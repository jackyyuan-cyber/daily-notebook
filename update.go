package main

// Software updates. Releases are built and signed by `mygo build` (Ed25519,
// the public key is baked into the app) and published to the releases/
// folder of the sync bucket on Tencent Cloud COS, through its S3-compatible
// API — see `updates` in mygo.config.ts and scripts/release.ts.
//
// The bucket stays private: the app reads releases/ with the COS key that
// sync already keeps in the Keychain (cosReleases), so a Mac without sync
// set up cannot check. Whatever is downloaded must still be signed with our
// key, or it is refused.
//
// This file adds the app's own flow on top of mygo.Updater: a check shortly
// after launch and every few hours, a manual check, a download with progress,
// and a restart that applies it. On macOS a downloaded update replaces the
// bundle once the app exits, so quitting normally also installs it.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	cos "github.com/tencentyun/cos-go-sdk-v5"
)

// releasePrefix is the folder of the sync bucket that holds the releases;
// mygo.config.ts publishes there (updates.s3.prefix).
const releasePrefix = "releases/"

// errSyncOff is why a Mac without sync cannot check for updates.
var errSyncOff = errors.New("还没有开启同步：更新包存放在同步用的 COS 存储桶里，需要先在「设置 → 同步」连接存储桶")

// errNotPublished is a file missing from releases/. A missing manifest means
// no version was published yet: the app is as new as it gets.
var errNotPublished = errors.New("not published")

// updateSourceOverride replaces COS, for end-to-end tests (update_e2e.go).
var updateSourceOverride mygo.UpdateSource

// cosReleases serves the releases/ folder of the sync bucket with signed
// requests. The URLs in the manifest only name the files: each is read
// from releases/ by its base name.
type cosReleases struct {
	client func() (*cos.Client, error)
}

func (s cosReleases) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	return s.get(ctx, "update-"+runtime.GOOS+"-"+runtime.GOARCH+".json")
}

func (s cosReleases) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	return s.get(ctx, path.Base(url))
}

func (s cosReleases) get(ctx context.Context, name string) (io.ReadCloser, error) {
	c, err := s.client()
	if err != nil {
		return nil, err
	}
	resp, err := c.Object.Get(ctx, releasePrefix+name, nil)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return nil, fmt.Errorf("存储桶的 %s 目录里缺少 %s：%w", releasePrefix, name, errNotPublished)
		}
		return nil, err
	}
	return resp.Body, nil
}

// releaseClient is a COS client of the sync bucket for reading releases:
// without the sync client's 60-second limit, which a slow download of the
// whole app would hit; the update's context bounds it instead.
func (c *Cloud) releaseClient() (*cos.Client, error) {
	c.mu.Lock()
	err := c.load()
	s, key := c.settings, c.secretKey
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if s.Provider != ProviderCOS {
		return nil, errSyncOff
	}
	// The SecretKey load read: reading the Keychain again would ask again.
	// Settings waiting for a reconnect (moved, or no sync key here) have
	// none in memory; the Keychain may still hold it.
	if key == "" {
		b, err := secrets.Get(secretCOSKey)
		if err != nil {
			return nil, fmt.Errorf("读取钥匙串中的 SecretKey 失败：%w", err)
		}
		key = string(b)
	}
	u, err := cos.NewBucketURL(s.Bucket, s.Region, true)
	if err != nil {
		return nil, err
	}
	return cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{
		Transport: &cos.AuthorizationTransport{SecretID: s.SecretID, SecretKey: key},
	}), nil
}

// UpdateState is everything the settings page and the status bar show.
type UpdateState struct {
	// Current is the running version.
	Current string `json:"current"`
	// Enabled is false when this copy cannot update itself; Reason says why.
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"`
	// Status is idle, checking, latest, available, downloading, ready or error.
	Status string `json:"status"`
	// Version, Notes (Markdown) and Date describe the newer version, when one
	// was found.
	Version string `json:"version,omitempty"`
	Notes   string `json:"notes,omitempty"`
	Date    string `json:"date,omitempty"`
	// Downloaded and Total are bytes of the running download.
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Error      string `json:"error,omitempty"`
	// CheckedAt is when the last check finished (RFC 3339), "" before one.
	CheckedAt string `json:"checkedAt,omitempty"`
	// AutoCheck turns the background checks on.
	AutoCheck bool `json:"autoCheck"`
}

// UpdateChanged tells the main window that the update state changed.
var UpdateChanged = mygo.NewEvent[UpdateState]("updateState")

const (
	autoCheckDelay    = 20 * time.Second
	autoCheckInterval = 6 * time.Hour
	checkTimeout      = 30 * time.Second
	autoCheckOffFile  = "update-autocheck-off"
)

// Updates checks for and installs new versions of the app.
type Updates struct{}

var upd = &updater{}

type updater struct {
	mu       sync.Mutex
	state    UpdateState
	pending  *mygo.Update
	busy     bool // a check or download is running
	lastEmit time.Time
}

// State returns the current update state.
func (Updates) State() UpdateState { return upd.snapshot() }

// Check asks the update server for a newer version now.
func (Updates) Check() (UpdateState, error) {
	err := upd.check(false)
	return upd.snapshot(), err
}

// Install downloads the newer version, verifies its signature and stages it.
// It returns at once; progress and the result arrive as UpdateChanged.
func (Updates) Install() error { return upd.install() }

// Restart quits and starts the new version. Call it once Status is ready.
func (Updates) Restart() {
	upd.mu.Lock()
	ready := upd.state.Status == "ready"
	upd.mu.Unlock()
	if ready {
		mygo.App.Relaunch()
	}
}

// SetAutoCheck turns the background checks on or off and remembers it.
func (Updates) SetAutoCheck(on bool) error {
	p, err := dataFile(autoCheckOffFile)
	if err != nil {
		return err
	}
	if on {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if err := os.WriteFile(p, nil, 0o600); err != nil {
		return err
	}
	upd.mu.Lock()
	upd.state.AutoCheck = on
	upd.mu.Unlock()
	upd.emit(true)
	return nil
}

func dataFile(name string) (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, name), nil
}

// setupUpdates fills in the state, points the updater at COS and starts the
// background checks.
func setupUpdates(cloud *Cloud) {
	if updateSourceOverride != nil {
		mygo.Updater.SetSource(updateSourceOverride)
	} else {
		mygo.Updater.SetSource(cosReleases{client: cloud.releaseClient})
	}
	s := UpdateState{Current: mygo.App.Version(), Status: "idle", AutoCheck: true}
	if p, err := dataFile(autoCheckOffFile); err == nil {
		if _, err := os.Stat(p); err == nil {
			s.AutoCheck = false
		}
	}
	s.Enabled = mygo.Updater.Enabled()
	if !s.Enabled {
		s.Reason = disabledReason()
	}
	upd.mu.Lock()
	upd.state = s
	upd.mu.Unlock()
	if !s.Enabled {
		return
	}
	go func() {
		time.Sleep(autoCheckDelay)
		for {
			upd.mu.Lock()
			auto := upd.state.AutoCheck
			upd.mu.Unlock()
			if auto {
				if err := upd.check(true); err != nil {
					log.Printf("update check: %v", err)
				}
			}
			time.Sleep(autoCheckInterval)
		}
	}()
}

// disabledReason explains why mygo.Updater cannot update this copy.
func disabledReason() string {
	if mygo.IsDev() {
		return "开发版不检查更新，打包后的应用才会检查"
	}
	exe, _ := os.Executable()
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	switch {
	case strings.Contains(exe, "/AppTranslocation/"), strings.HasPrefix(exe, "/Volumes/"):
		return "请先把应用拖到「应用程序」文件夹再打开，在磁盘映像或下载目录里运行时无法替换自身"
	case !strings.Contains(exe, ".app/"):
		return "只有 .app 应用包可以自动更新"
	}
	return "此版本没有配置更新源，或没有写入应用所在文件夹的权限"
}

func (u *updater) snapshot() UpdateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

// emit sends the state to the main window. Progress updates are throttled;
// force sends regardless.
func (u *updater) emit(force bool) {
	u.mu.Lock()
	if !force && time.Since(u.lastEmit) < 150*time.Millisecond {
		u.mu.Unlock()
		return
	}
	u.lastEmit = time.Now()
	s := u.state
	u.mu.Unlock()
	winMu.Lock()
	w := mainWin
	winMu.Unlock()
	if w != nil {
		_ = UpdateChanged.Emit(w, s)
	}
}

// check looks for a newer version. A background check that fails keeps
// quiet (offline is normal) unless the user asked.
func (u *updater) check(background bool) error {
	u.mu.Lock()
	if !u.state.Enabled {
		u.mu.Unlock()
		return errors.New(u.state.Reason)
	}
	// Nothing to check while downloading, or once a newer version is staged.
	if u.busy || u.state.Status == "ready" {
		u.mu.Unlock()
		return nil
	}
	u.busy = true
	prev := u.state.Status
	if !background {
		u.state.Status, u.state.Error = "checking", ""
	}
	u.mu.Unlock()
	u.emit(true)

	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	up, err := mygo.Updater.Check(ctx)
	cancel()
	if errors.Is(err, errNotPublished) {
		up, err = nil, nil // nothing published yet: up to date
	}

	u.mu.Lock()
	u.busy = false
	switch {
	case err != nil && background:
		u.state.Status = prev
	case err != nil:
		u.state.Status, u.state.Error = "error", friendlyError(err)
	case up == nil:
		u.state.Status, u.state.Version, u.state.Notes, u.state.Date = "latest", "", "", ""
		u.pending = nil
	default:
		u.pending = up
		u.state.Status, u.state.Error = "available", ""
		u.state.Version, u.state.Notes = up.Version, up.Notes
		u.state.Date = ""
		if !up.Date.IsZero() {
			u.state.Date = up.Date.Format(time.RFC3339)
		}
	}
	if err == nil {
		u.state.CheckedAt = time.Now().Format(time.RFC3339)
	}
	u.mu.Unlock()
	u.emit(true)
	if err != nil && !background {
		return errors.New(friendlyError(err))
	}
	return err
}

func (u *updater) install() error {
	u.mu.Lock()
	if u.pending == nil || u.state.Status != "available" && u.state.Status != "error" {
		u.mu.Unlock()
		return errors.New("没有可安装的新版本，请先检查更新")
	}
	if u.busy {
		u.mu.Unlock()
		return nil
	}
	up := u.pending
	u.busy = true
	u.state.Status, u.state.Error, u.state.Downloaded, u.state.Total = "downloading", "", 0, 0
	u.mu.Unlock()
	u.emit(true)

	go func() {
		err := up.Install(context.Background(), func(downloaded, total int64) {
			u.mu.Lock()
			u.state.Downloaded, u.state.Total = downloaded, total
			u.mu.Unlock()
			u.emit(false)
		})
		u.mu.Lock()
		u.busy = false
		if err != nil {
			log.Printf("update install: %v", err)
			u.state.Status, u.state.Error = "error", friendlyError(err)
		} else {
			u.state.Status = "ready"
		}
		u.mu.Unlock()
		u.emit(true)
	}()
	return nil
}

// friendlyError puts the usual failures in words; the detail stays after it.
func friendlyError(err error) string {
	msg := err.Error()
	// mygo's own context ("mygo: checking for updates: …") is not for users.
	for _, p := range []string{"mygo: checking for updates: ", "mygo: installing the update: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	low := strings.ToLower(msg)
	switch {
	case errors.Is(err, errSyncOff):
		return errSyncOff.Error()
	case errors.Is(err, context.DeadlineExceeded), strings.Contains(low, "timeout"):
		return "连接更新服务器超时，请检查网络后重试"
	case strings.Contains(low, "no such host"), strings.Contains(low, "connection refused"), strings.Contains(low, "network is unreachable"):
		return "连不上更新服务器，请检查网络后重试"
	case strings.Contains(low, "signature"):
		return "更新包签名校验失败，已拒绝安装（" + msg + "）"
	case strings.Contains(low, "403"), strings.Contains(low, "accessdenied"):
		return "同步密钥没有读取 " + releasePrefix + " 目录的权限，请在 COS 控制台给这个子用户加上该目录的 GetObject 权限（" + msg + "）"
	case strings.Contains(low, "404"):
		return "存储桶里找不到更新信息（" + msg + "）"
	}
	return msg
}

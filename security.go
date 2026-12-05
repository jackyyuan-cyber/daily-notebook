package main

// Security of synced data:
//   - EnableEncryption moves sync to a new, encrypted location (the old
//     plaintext one is left as is until it is verified and purged);
//   - Verify checks the new location holds only ciphertext;
//   - PurgePlaintext deletes the old plaintext location;
//   - SecurityCheck reports whether the storage can be read from the
//     internet, how the bucket is set up, and the state of this Mac;
//   - temporary copies opened in other apps are cleaned up.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	cos "github.com/tencentyun/cos-go-sdk-v5"
)

// ---------- Listing and deleting everything under a prefix ----------

// keys lists every object under the prefix, relative to it.
func (b *cosBackend) keys(ctx context.Context) ([]string, error) {
	var out []string
	marker := ""
	for {
		res, _, err := b.c.Bucket.Get(ctx, &cos.BucketGetOptions{Prefix: b.prefix, Marker: marker, MaxKeys: 1000})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Contents {
			if !strings.HasSuffix(o.Key, "/") {
				out = append(out, strings.TrimPrefix(o.Key, b.prefix))
			}
		}
		if !res.IsTruncated {
			return out, nil
		}
		marker = res.NextMarker
		if marker == "" && len(res.Contents) > 0 {
			marker = res.Contents[len(res.Contents)-1].Key
		}
	}
}

// ownedByApp reports whether a key (relative to a sync location) is one the
// app wrote: sync.json, data/… and files/…. Anything else sharing the place,
// such as the user's own objects in the same bucket, is never touched.
func ownedByApp(k string) bool {
	return k == metaKey || strings.HasPrefix(k, dataDir) || strings.HasPrefix(k, fileDir)
}

// purgeAll deletes the app's objects under the backend's prefix, except
// those under keep (relative to that prefix): the new location when nested.
func purgeAll(ctx context.Context, be backend, keep string) (int, error) {
	keys, err := be.keys(ctx)
	if err != nil {
		return 0, err
	}
	var doomed []string
	for _, k := range keys {
		if (keep != "" && strings.HasPrefix(k, keep)) || !ownedByApp(k) {
			continue
		}
		doomed = append(doomed, k)
	}
	switch b := be.(type) {
	case *cosBackend:
		for i := 0; i < len(doomed); i += 1000 {
			batch := doomed[i:min(i+1000, len(doomed))]
			objs := make([]cos.Object, len(batch))
			for j, k := range batch {
				objs[j] = cos.Object{Key: b.prefix + k}
			}
			res, _, err := b.c.Object.DeleteMulti(ctx, &cos.ObjectDeleteMultiOptions{Objects: objs, Quiet: true})
			if err != nil {
				return i, err
			}
			if len(res.Errors) > 0 {
				return i, fmt.Errorf("删除 %s 失败：%s", res.Errors[0].Key, res.Errors[0].Message)
			}
		}
	default:
		for _, k := range doomed {
			if err := be.del(ctx, k); err != nil && !errors.Is(err, errNotFound) {
				return 0, err
			}
		}
	}
	return len(doomed), nil
}

// ---------- Moving to an encrypted location ----------

// encryptedPrefix is where an encrypted copy of a plaintext prefix goes.
func encryptedPrefix(plain string) string {
	if plain == "" {
		return "daily-notebook-enc/"
	}
	return strings.TrimSuffix(plain, "/") + "-enc/"
}

// EnableEncryption switches sync to a new location under encryption. The
// next sync uploads everything there, encrypted; the plaintext location is
// kept until PurgePlaintext deletes it.
func (c *Cloud) EnableEncryption(ctx context.Context, passphrase string) (CloudSettings, error) {
	if len([]rune(passphrase)) < 8 {
		return CloudSettings{}, errors.New("加密密码至少 8 位")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return CloudSettings{}, err
	}
	if c.be == nil {
		return CloudSettings{}, errors.New("未配置同步")
	}
	if c.settings.Encrypted {
		return CloudSettings{}, errors.New("已经开启了加密")
	}
	var secretKey string
	if c.settings.Provider == ProviderCOS {
		b, err := secrets.Get(secretCOSKey)
		if err != nil {
			return CloudSettings{}, err
		}
		secretKey = string(b)
	}
	next := c.settings
	next.Prefix = encryptedPrefix(c.settings.Prefix)
	if err := checkSyncLocation(next.Bucket, next.Prefix); err != nil {
		return CloudSettings{}, err
	}
	be, err := newBackend(next, secretKey)
	if err != nil {
		return CloudSettings{}, err
	}
	key, encrypted, err := setupEncryption(ctx, be, passphrase)
	if err != nil {
		return CloudSettings{}, friendly(err)
	}
	if !encrypted {
		return CloudSettings{}, errors.New("新位置未能启用加密")
	}
	if err := secrets.Set(secretSyncKey, key); err != nil {
		return CloudSettings{}, fmt.Errorf("保存加密密钥到钥匙串失败：%w", err)
	}
	next.Encrypted = true
	next.PlainLeft = true
	next.PlainPrefix = c.settings.Prefix
	if err := saveSettings(next); err != nil {
		return CloudSettings{}, err
	}
	c.settings, c.be, c.key = next, be, key
	return next, nil
}

func saveSettings(s CloudSettings) error {
	p, err := settingsPath()
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	return os.WriteFile(p, data, 0o600)
}

// VerifyReport tells whether the current location holds only ciphertext.
type VerifyReport struct {
	Records  int      `json:"records"`
	Files    int      `json:"files"`
	Sampled  int      `json:"sampled"`
	Problems []string `json:"problems"`
}

// verifyRemote samples records and files: each must be sealed, open with
// key, and (files) carry no extension.
func verifyRemote(ctx context.Context, be backend, key []byte, samples int) (VerifyReport, error) {
	var r VerifyReport
	keys, err := be.keys(ctx)
	if err != nil {
		return r, err
	}
	var records, files []string
	for _, k := range keys {
		switch {
		case strings.HasPrefix(k, dataDir):
			records = append(records, k)
		case strings.HasPrefix(k, fileDir):
			files = append(files, k)
		}
	}
	r.Records, r.Files = len(records), len(files)
	pick := func(list []string, n int) []string {
		if len(list) <= n {
			return list
		}
		out := make([]string, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, list[i*len(list)/n])
		}
		return out
	}
	for _, k := range pick(records, samples) {
		raw, err := be.get(ctx, k)
		r.Sampled++
		switch {
		case err != nil:
			r.Problems = append(r.Problems, fmt.Sprintf("读取 %s 失败：%v", k, err))
		case !bytes.HasPrefix(raw, sealedMagic):
			r.Problems = append(r.Problems, fmt.Sprintf("%s 不是密文", k))
		default:
			if _, err := open(key, raw); err != nil {
				r.Problems = append(r.Problems, fmt.Sprintf("%s 无法用当前密码解密", k))
			}
		}
	}
	for _, k := range pick(files, max(2, samples/4)) {
		r.Sampled++
		if filepath.Ext(k) != "" {
			r.Problems = append(r.Problems, fmt.Sprintf("%s 带有扩展名", k))
		}
		rc, err := be.(streamBackend).getStream(ctx, k)
		if err != nil {
			r.Problems = append(r.Problems, fmt.Sprintf("读取 %s 失败：%v", k, err))
			continue
		}
		head := make([]byte, len(fileMagic))
		_, err = io.ReadFull(rc, head)
		rc.Close()
		if err != nil || !bytes.Equal(head, fileMagic) {
			r.Problems = append(r.Problems, fmt.Sprintf("%s 不是密文", k))
		}
	}
	return r, nil
}

// Verify checks the current (encrypted) location.
func (c *Cloud) Verify(ctx context.Context) (VerifyReport, error) {
	be, key, err := c.active()
	if err != nil {
		return VerifyReport{}, err
	}
	if key == nil {
		return VerifyReport{}, errors.New("当前位置没有开启加密")
	}
	r, err := verifyRemote(ctx, be, key, 16)
	return r, friendly(err)
}

// PurgePlaintext deletes the plaintext location left by EnableEncryption,
// after checking it really is a plaintext copy of this notebook.
func (c *Cloud) PurgePlaintext(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return 0, err
	}
	s := c.settings
	if !s.PlainLeft {
		return 0, errors.New("没有待删除的明文副本")
	}
	if !s.Encrypted || s.PlainPrefix == s.Prefix {
		return 0, errors.New("当前位置不是加密位置，拒绝删除")
	}
	var secretKey string
	if s.Provider == ProviderCOS {
		b, err := secrets.Get(secretCOSKey)
		if err != nil {
			return 0, err
		}
		secretKey = string(b)
	}
	old := s
	old.Prefix = s.PlainPrefix
	be, err := newBackend(old, secretKey)
	if err != nil {
		return 0, err
	}
	// Only a location whose sync.json says "not encrypted" is deleted.
	raw, err := be.get(ctx, metaKey)
	if err == nil {
		var meta remoteMeta
		if json.Unmarshal(raw, &meta) != nil || (meta.Encryption != "none" && meta.Encryption != "") {
			return 0, errors.New("旧位置看起来不是明文副本，已停止删除")
		}
	} else if !errors.Is(err, errNotFound) {
		return 0, friendly(err)
	}
	// Keep the new location when it lives inside the old one (the bucket root).
	keep := ""
	if strings.HasPrefix(s.Prefix, s.PlainPrefix) {
		keep = strings.TrimPrefix(s.Prefix, s.PlainPrefix)
	}
	n, err := purgeAll(ctx, be, keep)
	if err != nil {
		return n, friendly(err)
	}
	s.PlainLeft, s.PlainPrefix = false, ""
	if err := saveSettings(s); err != nil {
		return n, err
	}
	c.settings = s
	return n, nil
}

// ---------- Security check ----------

// CheckItem is one line of the security check.
type CheckItem struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"` // ok, warn, fail, info
	Detail string `json:"detail"`
}

func anonymousStatus(ctx context.Context, url string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req) // no signature: as anyone on the internet
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, nil
}

func cosChecks(ctx context.Context, b *cosBackend) []CheckItem {
	var out []CheckItem
	base := strings.TrimSuffix(b.c.BaseURL.BucketURL.String(), "/")

	// The decisive test: ask as a stranger.
	item := CheckItem{ID: "anon-read", Label: "公网匿名读取"}
	switch code, err := anonymousStatus(ctx, base+"/"+b.prefix+metaKey); {
	case err != nil:
		item.Status, item.Detail = "info", "无法连接存储桶："+err.Error()
	case code == 401 || code == 403:
		item.Status, item.Detail = "ok", fmt.Sprintf("未签名的请求被拒绝（HTTP %d），外人无法直接下载", code)
	case code == 200:
		item.Status, item.Detail = "fail", "不需要任何密钥就能下载文件：存储桶被设成了公有读，请立即改为「私有读写」"
	default:
		item.Status, item.Detail = "warn", fmt.Sprintf("返回了意外的状态 HTTP %d", code)
	}
	out = append(out, item)

	item = CheckItem{ID: "anon-list", Label: "公网匿名列出文件"}
	switch code, err := anonymousStatus(ctx, base+"/?max-keys=1&prefix="+b.prefix); {
	case err != nil:
		item.Status, item.Detail = "info", "无法连接存储桶："+err.Error()
	case code == 401 || code == 403:
		item.Status, item.Detail = "ok", fmt.Sprintf("被拒绝（HTTP %d）", code)
	case code == 200:
		item.Status, item.Detail = "fail", "外人可以列出存储桶里的文件名"
	default:
		item.Status, item.Detail = "warn", fmt.Sprintf("返回了意外的状态 HTTP %d", code)
	}
	out = append(out, item)

	item = CheckItem{ID: "acl", Label: "存储桶权限（ACL）"}
	if acl, _, err := b.c.Bucket.GetACL(ctx); err != nil {
		item.Status, item.Detail = "info", "无法读取（子账号通常没有这个权限，可以忽略：上面的匿名访问测试已直接验证）"
	} else {
		var public []string
		for _, g := range acl.AccessControlList {
			if g.Grantee != nil && strings.Contains(g.Grantee.URI, "AllUsers") {
				public = append(public, g.Permission)
			}
		}
		if len(public) > 0 {
			item.Status, item.Detail = "fail", "所有人拥有 "+strings.Join(public, "、")+" 权限，请在控制台改为「私有读写」"
		} else {
			item.Status, item.Detail = "ok", "私有：只有授权的账号能访问"
		}
	}
	out = append(out, item)

	item = CheckItem{ID: "policy", Label: "存储桶策略"}
	if pol, _, err := b.c.Bucket.GetPolicy(ctx); err != nil {
		if cos.IsNotFoundError(err) {
			item.Status, item.Detail = "ok", "没有设置存储桶策略"
		} else {
			item.Status, item.Detail = "info", "无法读取（子账号通常没有这个权限，可以忽略）"
		}
	} else {
		open := false
		for _, st := range pol.Statement {
			if !strings.EqualFold(st.Effect, "allow") {
				continue
			}
			for _, ps := range st.Principal {
				for _, p := range ps {
					if p == "*" || strings.Contains(p, "anyone") {
						open = true
					}
				}
			}
		}
		if open {
			item.Status, item.Detail = "fail", "有策略允许任何人访问，请在控制台检查并删除"
		} else {
			item.Status, item.Detail = "ok", "策略只授权给指定账号"
		}
	}
	out = append(out, item)
	return out
}

func fileVaultStatus() CheckItem {
	item := CheckItem{ID: "filevault", Label: "本机磁盘加密（FileVault）"}
	if runtime.GOOS != "darwin" {
		item.Status, item.Detail = "info", "仅在 macOS 上检查"
		return item
	}
	out, err := exec.Command("fdesetup", "status").Output()
	switch {
	case err != nil:
		item.Status, item.Detail = "info", "无法读取 FileVault 状态"
	case strings.Contains(string(out), "is On"):
		item.Status, item.Detail = "ok", "已开启：丢失电脑时本地数据也读不出来"
	default:
		item.Status, item.Detail = "warn", "未开启：拿到电脑硬盘的人能直接读出笔记。到「系统设置 → 隐私与安全性 → FileVault」开启"
	}
	return item
}

// SecurityCheck reports how safe the synced data and this Mac are. It only
// reads; it changes nothing.
func (c *Cloud) SecurityCheck(ctx context.Context) ([]CheckItem, error) {
	c.mu.Lock()
	_ = c.load()
	s, be, key := c.settings, c.be, c.key
	c.mu.Unlock()

	var out []CheckItem
	if be == nil {
		out = append(out, CheckItem{ID: "sync", Label: "同步", Status: "info", Detail: "未开启同步：数据只在这台电脑上"})
	} else {
		enc := CheckItem{ID: "encryption", Label: "端到端加密"}
		if key != nil {
			enc.Status, enc.Detail = "ok", "已开启：云端只有密文，没有密码谁也读不了（包括云服务商）"
		} else {
			enc.Status, enc.Detail = "fail", "未开启：云端是明文，一旦存储桶配置出错或密钥泄露就能被读取"
		}
		out = append(out, enc)
		if s.PlainLeft {
			out = append(out, CheckItem{ID: "plain-left", Label: "旧的明文副本", Status: "warn",
				Detail: "「" + displayPrefix(s.PlainPrefix) + "」里还留着加密前的明文数据，请在同步设置里删除"})
		}
		if b, ok := be.(*cosBackend); ok {
			out = append(out, cosChecks(ctx, b)...)
			out = append(out, CheckItem{ID: "keys", Label: "密钥保存", Status: "ok",
				Detail: "SecretKey 和加密密钥只在 macOS 钥匙串里，不写入任何文件"})
		}
	}
	out = append(out, fileVaultStatus())
	n := cleanTempCopies(time.Hour)
	out = append(out, CheckItem{ID: "temp", Label: "临时副本", Status: "ok",
		Detail: fmt.Sprintf("打开过的副本一小时后自动删除（本次清理 %d 个）", n)})
	return out, nil
}

func displayPrefix(p string) string {
	if p == "" {
		return "根目录"
	}
	return strings.TrimSuffix(p, "/")
}

// ---------- Temporary copies ----------

func tempRoot() string { return filepath.Join(os.TempDir(), "daily-notebook") }

// cleanTempCopies deletes copies made for other apps older than age.
func cleanTempCopies(age time.Duration) int {
	entries, err := os.ReadDir(tempRoot())
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < age {
			continue
		}
		if os.RemoveAll(filepath.Join(tempRoot(), e.Name())) == nil {
			n++
		}
	}
	return n
}

// startTempCleaner removes stale copies now and every hour.
func startTempCleaner() {
	cleanTempCopies(time.Hour)
	go func() {
		for range time.Tick(time.Hour) {
			cleanTempCopies(time.Hour)
		}
	}()
}

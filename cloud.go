package main

// Cloud is the sync transport: it stores opaque objects in Tencent Cloud COS,
// optionally encrypting them.
// The sync algorithm itself lives in the frontend (src/sync/engine.ts); Go
// only signs requests, encrypts, and keeps the credentials in the Keychain.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	cos "github.com/tencentyun/cos-go-sdk-v5"
)

// CloudProvider selects where synced data lives.
type CloudProvider string

const (
	ProviderNone CloudProvider = ""
	ProviderCOS  CloudProvider = "cos"
)

// CloudSettings is the sync configuration without secrets.
type CloudSettings struct {
	Provider  CloudProvider `json:"provider"`
	Bucket    string        `json:"bucket,omitempty"`
	Region    string        `json:"region,omitempty"`
	Prefix    string        `json:"prefix,omitempty"`
	SecretID  string        `json:"secretId,omitempty"`
	Encrypted bool          `json:"encrypted"`
	// PlainLeft marks a plaintext copy left at PlainPrefix after switching to
	// encryption, until PurgePlaintext deletes it.
	PlainLeft   bool   `json:"plainLeft,omitempty"`
	PlainPrefix string `json:"plainPrefix,omitempty"`
	// NeedsKey marks settings saved here whose secrets this copy's Keychain
	// lacks, as the release app has after taking over data the dev app
	// connected: Provider is then "" (not syncing), and the other fields fill
	// in the form to connect again.
	NeedsKey bool `json:"needsKey,omitempty"`
	// OldLeft marks the location sealed with the old password, left at
	// OldPrefix by ChangePassphrase until PurgeOldLocation deletes it; OldID
	// is its sync.json id, checked before deleting.
	OldLeft   bool   `json:"oldLeft,omitempty"`
	OldPrefix string `json:"oldPrefix,omitempty"`
	OldID     string `json:"oldId,omitempty"`
	// Moved marks settings whose location moved after the password was
	// changed on another device: Prefix is the new location, and the form
	// asks for the new password (NeedsKey).
	Moved bool `json:"moved,omitempty"`
}

// keyless is s as the settings form shows it when this copy cannot sync:
// not connected, with the location filled in.
func (s CloudSettings) keyless() CloudSettings {
	return CloudSettings{Bucket: s.Bucket, Region: s.Region, Prefix: s.Prefix, SecretID: s.SecretID, Encrypted: s.Encrypted, NeedsKey: true, Moved: s.Moved}
}

// CloudSetup is what the settings form submits to connect.
type CloudSetup struct {
	Provider   CloudProvider `json:"provider"`
	Bucket     string        `json:"bucket"`
	Region     string        `json:"region"`
	Prefix     string        `json:"prefix"`
	SecretID   string        `json:"secretId"`
	SecretKey  string        `json:"secretKey"`
	Passphrase string        `json:"passphrase"`
}

// RemoteObject is one stored object, its key relative to the data folder.
type RemoteObject struct {
	Key  string `json:"key"`
	ETag string `json:"etag"`
}

// RemoteListing is every synced object, with the id of the remote's
// sync.json: a wiped and re-created remote has a new id, which tells devices
// to upload again rather than treat every missing object as deleted.
type RemoteListing struct {
	ID      string         `json:"id"`
	Objects []RemoteObject `json:"objects"`
}

// remoteMeta is stored as sync.json next to the data folder. It tells other
// devices whether the data is encrypted, and lets them check the password.
type remoteMeta struct {
	ID         string `json:"id"`
	Version    int    `json:"version"`
	Encryption string `json:"encryption"` // "none" or "aes-256-gcm"
	Salt       string `json:"salt,omitempty"`
	Check      string `json:"check,omitempty"`
	CreatedAt  string `json:"createdAt"`
}

const (
	secretCOSKey   = "cos-secret-key"
	secretSyncKey  = "sync-encryption-key"
	metaKey        = "sync.json"
	dataDir        = "data/"
	checkPlaintext = "daily-notebook"
	pbkdfRounds    = 600_000
)

var errNotFound = errors.New("not found")

// secrets is where credentials live: the app's Keychain items, or a separate
// namespace for a test profile (DN_PROFILE) so tests never touch real ones.
var secrets = mygo.Secrets

type backend interface {
	list(ctx context.Context, prefix string) ([]RemoteObject, error)
	get(ctx context.Context, key string) ([]byte, error)
	// getTagged is get with the ETag of the object it returned.
	getTagged(ctx context.Context, key string) ([]byte, string, error)
	put(ctx context.Context, key string, data []byte) (string, error)
	del(ctx context.Context, key string) error
	// keys lists every object under the prefix, relative to it.
	keys(ctx context.Context) ([]string, error)
}

// Cloud syncs the notebook to remote storage.
type Cloud struct {
	mu       sync.Mutex
	loaded   bool
	settings CloudSettings
	be       backend
	key      []byte // AES key when encrypted
	// secretKey is the COS SecretKey of be, read from the Keychain once.
	// Every read of a Keychain item macOS has not been told to always allow
	// this app shows the password dialog again, so the update check reuses it.
	secretKey string
}

func settingsPath() (string, error) {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "sync-settings.json"), nil
}

// load reads the saved settings and secrets once, on first use.
func (c *Cloud) load() error {
	if c.loaded {
		return nil
	}
	c.loaded = true
	p, err := settingsPath()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var s CloudSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	// Settings saved for a storage this version no longer supports (the old
	// local-folder sync) read as "not configured", so the user can reconnect.
	if s.Provider != ProviderCOS {
		return nil
	}
	// Secrets the Keychain does not have (another copy of the app saved these
	// settings), or a location that moved, read as "connect again", with the
	// form filled in.
	keyless := s.keyless()
	if s.Moved {
		c.settings = keyless
		return nil
	}
	b, err := secrets.Get(secretCOSKey)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		c.settings = keyless
		return nil
	} else if err != nil {
		return fmt.Errorf("读取钥匙串中的 SecretKey 失败：%w", err)
	}
	secretKey := string(b)
	be, err := newBackend(s, secretKey)
	if err != nil {
		return err
	}
	if s.Encrypted {
		k, err := secrets.Get(secretSyncKey)
		if errors.Is(err, mygo.ErrSecretNotFound) {
			c.settings = keyless
			return nil
		} else if err != nil {
			return fmt.Errorf("读取钥匙串中的加密密钥失败：%w", err)
		}
		c.key = k
	}
	c.settings, c.be, c.secretKey = s, be, secretKey
	return nil
}

// newBackend opens the storage of s; tests put a memory bucket in its place.
var newBackend = cosBackendFor

func cosBackendFor(s CloudSettings, secretKey string) (backend, error) {
	switch s.Provider {
	case ProviderCOS:
		u, err := cos.NewBucketURL(s.Bucket, s.Region, true)
		if err != nil {
			return nil, fmt.Errorf("存储桶或地域格式不正确：%w", err)
		}
		client := cos.NewClient(&cos.BaseURL{BucketURL: u}, &http.Client{
			Timeout:   60 * time.Second,
			Transport: &cos.AuthorizationTransport{SecretID: s.SecretID, SecretKey: secretKey},
		})
		return &cosBackend{c: client, prefix: normPrefix(s.Prefix)}, nil
	}
	return nil, errors.New("未配置同步")
}

func normPrefix(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return ""
	}
	return p + "/"
}

// Settings returns the current sync configuration, without secrets.
func (c *Cloud) Settings() (CloudSettings, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	err := c.load()
	return c.settings, err
}

// Connect checks the storage, sets up or verifies encryption, and saves the
// configuration. Credentials go to the Keychain, never to a file.
func (c *Cloud) Connect(ctx context.Context, in CloudSetup) (CloudSettings, error) {
	s := CloudSettings{
		Provider: in.Provider,
		Bucket:   strings.TrimSpace(in.Bucket),
		Region:   strings.TrimSpace(in.Region),
		Prefix:   normPrefix(in.Prefix),
		SecretID: strings.TrimSpace(in.SecretID),
	}
	secretKey := strings.TrimSpace(in.SecretKey)
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = c.load()
	if s.Provider != ProviderCOS {
		return CloudSettings{}, errors.New("不支持的存储")
	}
	if s.Bucket == "" || s.Region == "" || s.SecretID == "" {
		return CloudSettings{}, errors.New("请填写存储桶、地域和 SecretId")
	}
	// Keep the saved key when the form leaves it blank: editing other fields,
	// or entering the new password after the location moved.
	if secretKey == "" && (c.settings.Provider == ProviderCOS || c.settings.Moved) {
		if b, err := secrets.Get(secretCOSKey); err == nil {
			secretKey = string(b)
		}
	}
	if secretKey == "" {
		return CloudSettings{}, errors.New("请填写 SecretKey")
	}
	be, err := newBackend(s, secretKey)
	if err != nil {
		return CloudSettings{}, err
	}
	// A location whose data moved is followed rather than started afresh:
	// after a password change its moved.json names the new place, and after
	// "enable encryption" the data lives at <prefix>-enc/.
	at := func(prefix string) (backend, error) {
		alt := s
		alt.Prefix = prefix
		return newBackend(alt, secretKey)
	}
	if _, err := be.get(ctx, metaKey); errors.Is(err, errNotFound) {
		if to, ok, _ := followMoves(ctx, at, s.Prefix); ok {
			s.Prefix = to
			if be, err = at(to); err != nil {
				return CloudSettings{}, err
			}
		} else if altBe, err := at(encryptedPrefix(s.Prefix)); err == nil {
			if _, err := altBe.get(ctx, metaKey); err == nil {
				s.Prefix, be = encryptedPrefix(s.Prefix), altBe
			}
		}
	}
	if err := checkSyncLocation(s.Bucket, normPrefix(in.Prefix), s.Prefix); err != nil {
		return CloudSettings{}, err
	}

	key, encrypted, err := setupEncryption(ctx, be, in.Passphrase)
	if err != nil {
		return CloudSettings{}, friendly(err)
	}
	s.Encrypted = encrypted

	if err := secrets.Set(secretCOSKey, []byte(secretKey)); err != nil {
		return CloudSettings{}, fmt.Errorf("保存 SecretKey 到钥匙串失败：%w", err)
	}
	if encrypted {
		if err := secrets.Set(secretSyncKey, key); err != nil {
			return CloudSettings{}, fmt.Errorf("保存加密密钥到钥匙串失败：%w", err)
		}
	} else {
		_ = secrets.Delete(secretSyncKey)
	}
	p, err := settingsPath()
	if err != nil {
		return CloudSettings{}, err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return CloudSettings{}, err
	}
	c.settings, c.be, c.key, c.secretKey = s, be, key, secretKey
	return s, nil
}

// setupEncryption reads sync.json, creating it on first connect. When it
// exists the remote's choice wins: an encrypted remote needs the password,
// and a plain one cannot gain a password without re-uploading everything.
func setupEncryption(ctx context.Context, be backend, passphrase string) ([]byte, bool, error) {
	raw, err := be.get(ctx, metaKey)
	if errors.Is(err, errNotFound) {
		id := make([]byte, 12)
		_, _ = rand.Read(id)
		meta := remoteMeta{ID: hex.EncodeToString(id), Version: 1, Encryption: "none", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
		var key []byte
		if passphrase != "" {
			salt := make([]byte, 16)
			_, _ = rand.Read(salt)
			key, err = deriveKey(passphrase, salt)
			if err != nil {
				return nil, false, err
			}
			check, err := seal(key, []byte(checkPlaintext))
			if err != nil {
				return nil, false, err
			}
			meta.Encryption = "aes-256-gcm"
			meta.Salt = base64.StdEncoding.EncodeToString(salt)
			meta.Check = base64.StdEncoding.EncodeToString(check)
		}
		data, _ := json.MarshalIndent(meta, "", "  ")
		if _, err := be.put(ctx, metaKey, data); err != nil {
			return nil, false, err
		}
		return key, key != nil, nil
	}
	if err != nil {
		return nil, false, err
	}
	var meta remoteMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, false, fmt.Errorf("云端 sync.json 无法解析：%w", err)
	}
	switch meta.Encryption {
	case "none", "":
		if passphrase != "" {
			return nil, false, errors.New("云端已有未加密的数据，不能再设置加密密码。请留空密码，或换一个路径前缀 / 文件夹")
		}
		return nil, false, nil
	case "aes-256-gcm":
		if passphrase == "" {
			return nil, false, errors.New("云端数据已加密，请输入加密密码")
		}
		salt, _ := base64.StdEncoding.DecodeString(meta.Salt)
		check, _ := base64.StdEncoding.DecodeString(meta.Check)
		key, err := deriveKey(passphrase, salt)
		if err != nil {
			return nil, false, err
		}
		if pt, err := open(key, check); err != nil || string(pt) != checkPlaintext {
			return nil, false, errors.New("加密密码不正确")
		}
		return key, true, nil
	}
	return nil, false, fmt.Errorf("不支持的加密方式：%s", meta.Encryption)
}

// Disconnect stops syncing and forgets the credentials. Remote data stays.
func (c *Cloud) Disconnect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_ = secrets.Delete(secretCOSKey)
	_ = secrets.Delete(secretSyncKey)
	p, err := settingsPath()
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	c.settings, c.be, c.key, c.secretKey = CloudSettings{}, nil, nil, ""
	return nil
}

func (c *Cloud) active() (backend, []byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return nil, nil, err
	}
	if c.be == nil {
		return nil, nil, errors.New("未配置同步")
	}
	return c.be, c.key, nil
}

// List returns every synced object and the remote's id. It fails when
// sync.json is gone, so a wiped bucket never reads as "everything deleted".
func (c *Cloud) List(ctx context.Context) (RemoteListing, error) {
	be, _, err := c.active()
	if err != nil {
		return RemoteListing{}, err
	}
	raw, err := be.get(ctx, metaKey)
	if errors.Is(err, errNotFound) {
		if err := c.checkMoved(ctx, be); err != nil {
			return RemoteListing{}, err
		}
		return RemoteListing{}, errors.New("云端的 sync.json 不见了（存储被清空或路径变了），请在同步设置里重新连接")
	} else if err != nil {
		return RemoteListing{}, friendly(err)
	}
	var meta remoteMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return RemoteListing{}, fmt.Errorf("云端 sync.json 无法解析：%w", err)
	}
	objs, err := be.list(ctx, dataDir)
	if err != nil {
		return RemoteListing{}, friendly(err)
	}
	id := meta.ID
	if id == "" {
		id = meta.CreatedAt
	}
	return RemoteListing{ID: id, Objects: objs}, nil
}

// checkMoved reports a location whose moved.json says its data moved (the
// password was changed on another device), and switches this device to
// "enter the new password" for the new location.
func (c *Cloud) checkMoved(ctx context.Context, be backend) error {
	raw, err := be.get(ctx, movedKey)
	if err != nil {
		return nil
	}
	var note movedNote
	if json.Unmarshal(raw, &note) != nil || note.MovedTo == "" {
		return nil
	}
	to := normPrefix(note.MovedTo)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.markMoved(to); err != nil {
		return err
	}
	return movedError{to: to}
}

// RemoteBody is an object as Get returns it. One value, because Cloud is
// bound to the editor page (bindEditorPage), and a bound method returns at
// most a value and an error.
type RemoteBody struct {
	Body string `json:"body"`
	ETag string `json:"etag"`
}

// Get downloads and decrypts an object, and returns its ETag with it.
func (c *Cloud) Get(ctx context.Context, key string) (RemoteBody, error) {
	be, k, err := c.active()
	if err != nil {
		return RemoteBody{}, err
	}
	data, etag, err := be.getTagged(ctx, dataDir+key)
	if err != nil {
		return RemoteBody{}, friendly(err)
	}
	if k != nil {
		if data, err = open(k, data); err != nil {
			return RemoteBody{}, fmt.Errorf("解密 %s 失败：%w", key, err)
		}
	}
	return RemoteBody{Body: string(data), ETag: etag}, nil
}

// Put encrypts and uploads an object, returning its new ETag.
func (c *Cloud) Put(ctx context.Context, key string, body string) (string, error) {
	be, k, err := c.active()
	if err != nil {
		return "", err
	}
	data := []byte(body)
	if k != nil {
		if data, err = seal(k, data); err != nil {
			return "", err
		}
	}
	etag, err := be.put(ctx, dataDir+key, data)
	return etag, friendly(err)
}

// Delete removes an object; a missing one is not an error.
func (c *Cloud) Delete(ctx context.Context, key string) error {
	be, _, err := c.active()
	if err != nil {
		return err
	}
	if err := be.del(ctx, dataDir+key); err != nil && !errors.Is(err, errNotFound) {
		return friendly(err)
	}
	return nil
}

// ---------- Encryption ----------

var sealedMagic = []byte("DNE1")

func deriveKey(passphrase string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, passphrase, salt, pbkdfRounds, 32)
}

func seal(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	out := append(bytes.Clone(sealedMagic), nonce...)
	return gcm.Seal(out, nonce, plaintext, nil), nil
}

func open(key, data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, sealedMagic) {
		return nil, errors.New("数据未加密或格式不正确")
	}
	data = data[len(sealedMagic):]
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, errors.New("数据过短")
	}
	return gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
}

// ---------- Errors ----------

func friendly(err error) error {
	if err == nil {
		return nil
	}
	var cerr *cos.ErrorResponse
	if errors.As(err, &cerr) {
		switch {
		case cerr.Code == "NoSuchBucket":
			return errors.New("存储桶不存在：检查存储桶名称（含 APPID）和地域")
		case cerr.Code == "SignatureDoesNotMatch" || cerr.Code == "InvalidAccessKeyId":
			return errors.New("SecretId 或 SecretKey 不正确")
		case cerr.Response != nil && cerr.Response.StatusCode == http.StatusForbidden:
			return errors.New("没有访问权限：检查密钥对这个存储桶的读写权限")
		}
		return fmt.Errorf("COS 错误 %s：%s", cerr.Code, cerr.Message)
	}
	return err
}

// ---------- Tencent Cloud COS ----------

type cosBackend struct {
	c      *cos.Client
	prefix string
}

func (b *cosBackend) list(ctx context.Context, sub string) ([]RemoteObject, error) {
	var out []RemoteObject
	marker := ""
	full := b.prefix + sub
	for {
		res, _, err := b.c.Bucket.Get(ctx, &cos.BucketGetOptions{Prefix: full, Marker: marker, MaxKeys: 1000})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Contents {
			if strings.HasSuffix(o.Key, "/") {
				continue
			}
			out = append(out, RemoteObject{Key: strings.TrimPrefix(o.Key, full), ETag: strings.Trim(o.ETag, `"`)})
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

func (b *cosBackend) get(ctx context.Context, key string) ([]byte, error) {
	data, _, err := b.getTagged(ctx, key)
	return data, err
}

func (b *cosBackend) getTagged(ctx context.Context, key string) ([]byte, string, error) {
	resp, err := b.c.Object.Get(ctx, b.prefix+key, nil)
	if err != nil {
		if cos.IsNotFoundError(err) {
			return nil, "", errNotFound
		}
		return nil, "", err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return data, strings.Trim(resp.Header.Get("ETag"), `"`), err
}

func (b *cosBackend) put(ctx context.Context, key string, data []byte) (string, error) {
	resp, err := b.c.Object.Put(ctx, b.prefix+key, bytes.NewReader(data), &cos.ObjectPutOptions{
		ObjectPutHeaderOptions: &cos.ObjectPutHeaderOptions{ContentType: "application/octet-stream"},
	})
	if err != nil {
		return "", err
	}
	return strings.Trim(resp.Header.Get("ETag"), `"`), nil
}

func (b *cosBackend) del(ctx context.Context, key string) error {
	_, err := b.c.Object.Delete(ctx, b.prefix+key)
	if err != nil && cos.IsNotFoundError(err) {
		return errNotFound
	}
	return err
}

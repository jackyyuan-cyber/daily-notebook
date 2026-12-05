package main

// Changing the encryption password. Data is sealed with a key derived from
// the password itself (no separate data key), so a new password means a new
// key and everything sealed again. As with EnableEncryption, that goes to a
// new location beside the current one (daily-notebook-enc → -enc2): the next
// sync uploads everything there, sealed with the new key, the user checks
// it, and only then is the old location deleted (PurgeOldLocation).
//
// Other devices still syncing to the old location keep working until it is
// deleted; then they find moved.json there, which names the new location,
// and ask for the new password. Their edits from the meantime are merged
// when they connect again (a new location is uploaded to, never deleted
// from). Versions before this one find no sync.json and ask to reconnect,
// which is safe too.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const movedKey = "moved.json"

// movedNote is left at a location whose data moved elsewhere.
type movedNote struct {
	MovedTo string `json:"movedTo"`
	MovedAt string `json:"movedAt"`
	Reason  string `json:"reason"`
}

// errMoved is a location whose data moved, after the password was changed
// on another device; movedError says where to, in words for the user.
var errMoved = errors.New("moved")

type movedError struct{ to string }

func (e movedError) Error() string {
	return fmt.Sprintf("加密密码已在另一台设备上修改，数据迁到了「%s」，请在同步设置里输入新密码", displayPrefix(e.to))
}

func (e movedError) Is(target error) bool { return target == errMoved }

var encSuffix = regexp.MustCompile(`-enc(\d*)$`)

// nextEncPrefix names the location a re-encrypted copy of p goes to:
// daily-notebook-enc/ → daily-notebook-enc2/ → daily-notebook-enc3/.
func nextEncPrefix(p string) string {
	base := strings.TrimSuffix(p, "/")
	if base == "" {
		return "daily-notebook-enc2/"
	}
	if m := encSuffix.FindStringSubmatch(base); m != nil {
		n := 1
		if m[1] != "" {
			n, _ = strconv.Atoi(m[1])
		}
		return strings.TrimSuffix(base, m[0]) + "-enc" + strconv.Itoa(n+1) + "/"
	}
	return base + "-enc2/"
}

func readMeta(ctx context.Context, be backend) (remoteMeta, error) {
	raw, err := be.get(ctx, metaKey)
	if err != nil {
		return remoteMeta{}, err
	}
	var meta remoteMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return remoteMeta{}, fmt.Errorf("云端 sync.json 无法解析：%w", err)
	}
	return meta, nil
}

// prepareRekey checks the current password at cur and sets up a new
// location, sealed with a key from the new password. at opens a location of
// the same bucket. It returns the new location, its key, and the id of the
// current one, which PurgeOldLocation checks before deleting it.
func prepareRekey(ctx context.Context, cur backend, curPrefix string, at func(prefix string) (backend, error), bucket, oldPass, newPass string) (string, []byte, string, error) {
	meta, err := readMeta(ctx, cur)
	if err != nil {
		return "", nil, "", friendly(err)
	}
	if meta.Encryption != "aes-256-gcm" {
		return "", nil, "", errors.New("当前位置没有加密")
	}
	if _, _, err := setupEncryption(ctx, cur, oldPass); err != nil {
		return "", nil, "", errors.New("当前加密密码不正确")
	}
	p := curPrefix
	for range 20 {
		p = nextEncPrefix(p)
		if err := checkSyncLocation(bucket, p); err != nil {
			continue
		}
		be, err := at(p)
		if err != nil {
			return "", nil, "", err
		}
		// A location already in use (a copy from an earlier change, or data
		// of another notebook) is skipped, never written into.
		if _, err := be.get(ctx, metaKey); err == nil {
			continue
		} else if !errors.Is(err, errNotFound) {
			return "", nil, "", friendly(err)
		}
		if _, err := be.get(ctx, movedKey); err == nil {
			continue
		}
		key, encrypted, err := setupEncryption(ctx, be, newPass)
		if err != nil {
			return "", nil, "", friendly(err)
		}
		if !encrypted {
			return "", nil, "", errors.New("新位置未能启用加密")
		}
		return p, key, meta.ID, nil
	}
	return "", nil, "", errors.New("找不到可用的新位置")
}

// purgeOld deletes the app's objects at the old location after leaving
// moved.json there, which points other devices to newPrefix. It refuses a
// location whose sync.json is not the one the password change left (oldID).
func purgeOld(ctx context.Context, old backend, oldID, oldPrefix, newPrefix string) (int, error) {
	meta, err := readMeta(ctx, old)
	switch {
	case errors.Is(err, errNotFound):
		// Deleted already (an earlier attempt stopped half-way): finish it.
	case err != nil:
		return 0, friendly(err)
	case meta.ID != oldID || meta.Encryption != "aes-256-gcm":
		return 0, errors.New("旧位置看起来不是修改密码前的那份数据，已停止删除")
	}
	note, _ := json.MarshalIndent(movedNote{MovedTo: newPrefix, MovedAt: time.Now().UTC().Format(time.RFC3339), Reason: "passphrase-changed"}, "", "  ")
	if _, err := old.put(ctx, movedKey, note); err != nil {
		return 0, friendly(err)
	}
	keep := ""
	if strings.HasPrefix(newPrefix, oldPrefix) {
		keep = strings.TrimPrefix(newPrefix, oldPrefix)
	}
	n, err := purgeAll(ctx, old, keep)
	if err != nil {
		return n, friendly(err)
	}
	return n, nil
}

// followMoves returns where the data of prefix lives now: prefix itself when
// it has sync.json, else the location its moved.json names, hop by hop. ok
// is false when prefix has neither.
func followMoves(ctx context.Context, at func(prefix string) (backend, error), prefix string) (string, bool, error) {
	for range 8 {
		be, err := at(prefix)
		if err != nil {
			return "", false, err
		}
		if _, err := be.get(ctx, metaKey); err == nil {
			return prefix, true, nil
		} else if !errors.Is(err, errNotFound) {
			return "", false, err
		}
		raw, err := be.get(ctx, movedKey)
		if errors.Is(err, errNotFound) {
			return "", false, nil
		} else if err != nil {
			return "", false, err
		}
		var note movedNote
		if json.Unmarshal(raw, &note) != nil || note.MovedTo == "" {
			return "", false, nil
		}
		prefix = normPrefix(note.MovedTo)
	}
	return "", false, errors.New("迁移记录形成了循环")
}

// locations opens locations of the bucket of s with the saved SecretKey.
func locations(s CloudSettings) (func(prefix string) (backend, error), error) {
	b, err := secrets.Get(secretCOSKey)
	if err != nil {
		return nil, fmt.Errorf("读取钥匙串中的 SecretKey 失败：%w", err)
	}
	return func(prefix string) (backend, error) {
		at := s
		at.Prefix = prefix
		return newBackend(at, string(b))
	}, nil
}

// ChangePassphrase moves sync to a new location sealed with a key from the
// new password. The next sync uploads everything there; the old location is
// kept until PurgeOldLocation.
func (c *Cloud) ChangePassphrase(ctx context.Context, oldPass, newPass string) (CloudSettings, error) {
	if len([]rune(newPass)) < 8 {
		return CloudSettings{}, errors.New("新密码至少 8 位")
	}
	if newPass == oldPass {
		return CloudSettings{}, errors.New("新密码和当前密码相同")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return CloudSettings{}, err
	}
	s := c.settings
	switch {
	case c.be == nil:
		return CloudSettings{}, errors.New("未配置同步")
	case !s.Encrypted:
		return CloudSettings{}, errors.New("还没有开启加密")
	case s.PlainLeft:
		return CloudSettings{}, errors.New("请先删除加密前留下的明文副本，再修改密码")
	case s.OldLeft:
		return CloudSettings{}, errors.New("上一次修改密码留下的旧位置还没删除，请先完成那一步")
	}
	at, err := locations(s)
	if err != nil {
		return CloudSettings{}, err
	}
	newPrefix, key, oldID, err := prepareRekey(ctx, c.be, s.Prefix, at, s.Bucket, oldPass, newPass)
	if err != nil {
		return CloudSettings{}, err
	}
	be, err := at(newPrefix)
	if err != nil {
		return CloudSettings{}, err
	}
	next := s
	next.Prefix = newPrefix
	next.OldLeft, next.OldPrefix, next.OldID = true, s.Prefix, oldID
	// The key and the settings go together: put the old key back if the
	// settings cannot be saved, so this device keeps syncing where it was.
	if err := secrets.Set(secretSyncKey, key); err != nil {
		return CloudSettings{}, fmt.Errorf("保存加密密钥到钥匙串失败：%w", err)
	}
	if err := saveSettings(next); err != nil {
		_ = secrets.Set(secretSyncKey, c.key)
		return CloudSettings{}, err
	}
	c.settings, c.be, c.key = next, be, key
	return next, nil
}

// PurgeOldLocation deletes the location sealed with the old password, after
// ChangePassphrase, and leaves a note there pointing to the new one.
func (c *Cloud) PurgeOldLocation(ctx context.Context) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.load(); err != nil {
		return 0, err
	}
	s := c.settings
	if !s.OldLeft {
		return 0, errors.New("没有待删除的旧位置")
	}
	if s.OldPrefix == s.Prefix {
		return 0, errors.New("旧位置就是当前位置，拒绝删除")
	}
	at, err := locations(s)
	if err != nil {
		return 0, err
	}
	old, err := at(s.OldPrefix)
	if err != nil {
		return 0, err
	}
	n, err := purgeOld(ctx, old, s.OldID, s.OldPrefix, s.Prefix)
	if err != nil {
		return n, err
	}
	s.OldLeft, s.OldPrefix, s.OldID = false, "", ""
	if err := saveSettings(s); err != nil {
		return n, err
	}
	c.settings = s
	return n, nil
}

// markMoved records that the data of this device's location moved: sync
// stops, and the settings form asks for the new password at the new place.
// c.mu is held.
func (c *Cloud) markMoved(to string) error {
	s := c.settings
	s.Prefix, s.Moved = to, true
	if err := saveSettings(s); err != nil {
		return err
	}
	c.settings, c.be, c.key, c.secretKey = s.keyless(), nil, nil, ""
	return nil
}

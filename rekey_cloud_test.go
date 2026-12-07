package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// Two devices share a bucket. A changes the password; B keeps syncing to the
// old location until A deletes it, then finds the note, and connects to the
// new location with the new password, keeping its SecretKey.
func TestChangePassphraseTwoDevices(t *testing.T) {
	ctx := context.Background()
	store := newMemBackend("")
	defer func(f func(CloudSettings, string) (backend, error)) { newBackend = f }(newBackend)
	newBackend = func(s CloudSettings, _ string) (backend, error) { return store.at(s.Prefix), nil }
	defer func(f func() (string, error)) { releaseDataDir = f }(releaseDataDir)
	releaseDir := t.TempDir()
	releaseDataDir = func() (string, error) { return releaseDir, nil }

	// Each device has its own data folder and Keychain namespace (test items,
	// deleted afterwards).
	type device struct {
		dir     string
		secrets mygo.SecretsModule
		cloud   *Cloud
	}
	newDevice := func() *device {
		id := make([]byte, 6)
		_, _ = rand.Read(id)
		d := &device{dir: t.TempDir(), secrets: mygo.Secrets.Service("app.dailynotebook.test." + hex.EncodeToString(id)), cloud: &Cloud{}}
		t.Cleanup(func() {
			_ = d.secrets.Delete(secretCOSKey)
			_ = d.secrets.Delete(secretSyncKey)
		})
		return d
	}
	defer func(s mygo.SecretsModule) { secrets = s }(secrets)
	use := func(d *device) *Cloud {
		mygo.App.SetPath(mygo.PathUserData, d.dir)
		secrets = d.secrets
		return d.cloud
	}
	setup := CloudSetup{Provider: ProviderCOS, Bucket: "b-1", Region: "ap-nanjing", Prefix: "daily-notebook", SecretID: "id", SecretKey: "key", Passphrase: "old password 1"}

	a, b := newDevice(), newDevice()
	if _, err := use(a).Connect(ctx, setup); err != nil {
		t.Fatal(err)
	}
	if _, err := a.cloud.Put(ctx, "data/notes/n1.json", `{"title":"plan"}`); err != nil {
		t.Fatal(err)
	}
	if _, err := use(b).Connect(ctx, setup); err != nil {
		t.Fatal(err)
	}

	// A changes the password.
	use(a)
	if _, err := a.cloud.ChangePassphrase(ctx, "wrong password", "new password 2"); err == nil {
		t.Fatal("changed with a wrong current password")
	}
	s, err := a.cloud.ChangePassphrase(ctx, "old password 1", "new password 2")
	if err != nil {
		t.Fatal(err)
	}
	if s.Prefix != "daily-notebook-enc2/" || !s.OldLeft || s.OldPrefix != "daily-notebook/" {
		t.Fatalf("after the change: %+v", s)
	}
	if _, err := a.cloud.ChangePassphrase(ctx, "new password 2", "third password 3"); err == nil {
		t.Fatal("changed again before deleting the old location")
	}
	// The next sync uploads everything to the new location.
	if _, err := a.cloud.Put(ctx, "data/notes/n1.json", `{"title":"plan"}`); err != nil {
		t.Fatal(err)
	}
	if r, err := a.cloud.Verify(ctx); err != nil || len(r.Problems) > 0 || r.Records != 1 {
		t.Fatalf("verify: %+v %v", r, err)
	}

	// B still syncs to the old location meanwhile.
	if l, err := use(b).List(ctx); err != nil || len(l.Objects) != 1 {
		t.Fatalf("B before the purge: %+v %v", l, err)
	}

	if n, err := use(a).PurgeOldLocation(ctx); err != nil || n != 2 { // sync.json and the record
		t.Fatalf("purge: %d %v", n, err)
	}
	if s, _ := a.cloud.Settings(); s.OldLeft || s.Prefix != "daily-notebook-enc2/" {
		t.Fatalf("A after the purge: %+v", s)
	}

	// B finds the note and stops, asking for the new password, also after a
	// restart.
	use(b)
	if _, err := b.cloud.List(ctx); !errors.Is(err, errMoved) {
		t.Fatalf("B after the purge: %v", err)
	}
	b.cloud = &Cloud{}
	s, err = b.cloud.Settings()
	if err != nil || !s.Moved || !s.NeedsKey || s.Provider != "" || s.Prefix != "daily-notebook-enc2/" {
		t.Fatalf("B's settings after the move: %+v %v", s, err)
	}
	again := setup
	again.Prefix, again.SecretKey = s.Prefix, "" // the form: location filled in, SecretKey kept
	if _, err := b.cloud.Connect(ctx, again); err == nil || !strings.Contains(err.Error(), "不正确") {
		t.Fatalf("B with the old password: %v", err)
	}
	again.Passphrase = "new password 2"
	if s, err := b.cloud.Connect(ctx, again); err != nil || s.Prefix != "daily-notebook-enc2/" || s.Moved {
		t.Fatalf("B with the new password: %+v %v", s, err)
	}
	if got, _, err := b.cloud.getTagged(ctx, "data/notes/n1.json"); err != nil || got != `{"title":"plan"}` {
		t.Fatalf("B reads %q %v", got, err)
	}

	// A device that connects to the old location by hand is sent on too.
	c := newDevice()
	fresh := setup
	fresh.Passphrase = "new password 2"
	if s, err := use(c).Connect(ctx, fresh); err != nil || s.Prefix != "daily-notebook-enc2/" {
		t.Fatalf("C at the old location: %+v %v", s, err)
	}
}

package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNextEncPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"daily-notebook-enc/":  "daily-notebook-enc2/",
		"daily-notebook-enc2/": "daily-notebook-enc3/",
		"notes-enc9/":          "notes-enc10/",
		"notes/":               "notes-enc2/",
		"":                     "daily-notebook-enc2/",
	} {
		if got := nextEncPrefix(in); got != want {
			t.Errorf("nextEncPrefix(%q) = %q, want %q", in, got, want)
		}
	}
}

// The whole change: encrypted location → new location under a new key →
// old one deleted with a note → other devices follow the note.
func TestChangePassphraseFlow(t *testing.T) {
	ctx := context.Background()
	defer func(f func() (string, error)) { releaseDataDir = f }(releaseDataDir)
	dir := t.TempDir()
	releaseDataDir = func() (string, error) { return dir, nil }

	root := newMemBackend("")
	at := func(p string) (backend, error) { return root.at(p), nil }
	const oldPrefix = "daily-notebook-enc/"
	cur := root.at(oldPrefix)
	oldKey, _, err := setupEncryption(ctx, cur, "old password 1")
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := seal(oldKey, []byte(`{"title":"secret"}`))
	_, _ = cur.put(ctx, "data/notes/n1.json", sealed)
	putSealedFile(t, cur, oldKey, "v1.mp4", []byte("video"))
	_, _ = root.put(ctx, "MyDoc.txt", []byte("the user's own"))
	// A location already in use is skipped, never written into.
	_, _ = root.at("daily-notebook-enc2/").put(ctx, metaKey, []byte(`{"id":"someone-else","encryption":"none"}`))

	if _, _, _, err := prepareRekey(ctx, cur, oldPrefix, at, "b", "wrong password", "new password 2"); err == nil || !strings.Contains(err.Error(), "不正确") {
		t.Fatalf("wrong current password: %v", err)
	}
	newPrefix, newKey, oldID, err := prepareRekey(ctx, cur, oldPrefix, at, "b", "old password 1", "new password 2")
	if err != nil {
		t.Fatal(err)
	}
	if newPrefix != "daily-notebook-enc3/" {
		t.Fatalf("new location %q", newPrefix)
	}
	if bytes.Equal(newKey, oldKey) {
		t.Fatal("the key did not change")
	}
	oldMeta, _ := readMeta(ctx, cur)
	if oldID != oldMeta.ID {
		t.Fatalf("old id %q, want %q", oldID, oldMeta.ID)
	}
	next := root.at(newPrefix)
	if _, _, err := setupEncryption(ctx, next, "old password 1"); err == nil {
		t.Fatal("the new location opens with the old password")
	}
	if k, _, err := setupEncryption(ctx, next, "new password 2"); err != nil || !bytes.Equal(k, newKey) {
		t.Fatalf("new password at the new location: %v", err)
	}
	newMeta, _ := readMeta(ctx, next)
	if newMeta.Salt == oldMeta.Salt || newMeta.ID == oldMeta.ID {
		t.Fatal("the new location reuses the old salt or id")
	}

	// Sync re-uploads everything sealed with the new key (the engine's job).
	resealed, _ := seal(newKey, []byte(`{"title":"secret"}`))
	_, _ = next.put(ctx, "data/notes/n1.json", resealed)
	putSealedFile(t, next, newKey, "v1.mp4", []byte("video"))
	if r, err := verifyRemote(ctx, next, newKey, 16); err != nil || len(r.Problems) > 0 || r.Records != 1 || r.Files != 1 {
		t.Fatalf("verify new location: %+v %v", r, err)
	}

	// Purging refuses a location that is not the one the change left.
	if _, err := purgeOld(ctx, cur, "another-id", oldPrefix, newPrefix); err == nil {
		t.Fatal("purged a location with another id")
	}
	n, err := purgeOld(ctx, cur, oldID, oldPrefix, newPrefix)
	if err != nil || n != 3 { // sync.json, the record, the file
		t.Fatalf("purge: %d %v", n, err)
	}
	for _, gone := range []string{metaKey, "data/notes/n1.json", "files/v1"} {
		if _, err := cur.get(ctx, gone); !errors.Is(err, errNotFound) {
			t.Errorf("%s survived", gone)
		}
	}
	for _, kept := range []string{"MyDoc.txt", newPrefix + metaKey, newPrefix + "data/notes/n1.json", "daily-notebook-enc2/" + metaKey} {
		if _, err := root.get(ctx, kept); err != nil {
			t.Errorf("%s was deleted: %v", kept, err)
		}
	}
	// Again, as after an interrupted attempt: nothing left to delete, fine.
	if _, err := purgeOld(ctx, cur, oldID, oldPrefix, newPrefix); err != nil {
		t.Fatalf("second purge: %v", err)
	}

	// Another device at the old location follows the note, over two moves.
	if to, ok, err := followMoves(ctx, at, oldPrefix); err != nil || !ok || to != newPrefix {
		t.Fatalf("follow: %q %v %v", to, ok, err)
	}
	third := "daily-notebook-enc4/"
	_, _, _ = setupEncryption(ctx, root.at(third), "third password 3")
	if _, err := purgeOld(ctx, next, newMeta.ID, newPrefix, third); err != nil {
		t.Fatal(err)
	}
	if to, ok, err := followMoves(ctx, at, oldPrefix); err != nil || !ok || to != third {
		t.Fatalf("follow two moves: %q %v %v", to, ok, err)
	}
	if _, ok, _ := followMoves(ctx, at, "nowhere/"); ok {
		t.Fatal("followed from an empty location")
	}
}

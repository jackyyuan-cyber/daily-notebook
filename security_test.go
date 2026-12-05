package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileObject(t *testing.T) {
	if got := fileObject("abc.mp4", false); got != "files/abc.mp4" {
		t.Fatal(got)
	}
	if got := fileObject("abc.mp4", true); got != "files/abc" {
		t.Fatal(got)
	}
}

// putSealedFile stores a media file the way PushFile does on an encrypted remote.
func putSealedFile(t *testing.T, be *memBackend, key []byte, file string, data []byte) {
	t.Helper()
	r, err := sealStream(key, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	if err := be.putStream(context.Background(), fileObject(file, true), r, sealedSize(int64(len(data)))); err != nil {
		t.Fatal(err)
	}
}

// The whole move: plaintext at the root of a bucket that also holds the
// user's own objects → encrypted copy beside it → verified → plaintext purged.
func TestMigrateVerifyPurge(t *testing.T) {
	ctx := context.Background()
	plain := newMemBackend("")
	if _, _, err := setupEncryption(ctx, plain, ""); err != nil {
		t.Fatal(err)
	}
	_, _ = plain.put(ctx, "data/notes/n1.json", []byte(`{"title":"secret plan"}`))
	_ = plain.putStream(ctx, "files/v1.mp4", bytes.NewReader([]byte("plain video")), 11)
	// The user's own things in the same bucket must survive.
	_, _ = plain.put(ctx, "MyDoc.txt", []byte("mine"))
	_, _ = plain.put(ctx, "Photos/cat.jpg", []byte("cat"))

	enc := plain.at(encryptedPrefix(""))
	key, ok, err := setupEncryption(ctx, enc, "correct horse battery")
	if err != nil || !ok {
		t.Fatal("setup:", err)
	}
	sealed, _ := seal(key, []byte(`{"title":"secret plan"}`))
	_, _ = enc.put(ctx, "data/notes/n1.json", sealed)
	putSealedFile(t, enc, key, "v1.mp4", []byte("plain video"))

	report, err := verifyRemote(ctx, enc, key, 16)
	if err != nil || len(report.Problems) != 0 || report.Records != 1 || report.Files != 1 {
		t.Fatalf("verify: %+v %v", report, err)
	}

	// A plaintext record in the encrypted location is caught.
	_, _ = enc.put(ctx, "data/notes/leak.json", []byte(`{"title":"oops"}`))
	if r, _ := verifyRemote(ctx, enc, key, 16); len(r.Problems) == 0 {
		t.Fatal("plaintext record not reported")
	}
	_ = enc.del(ctx, "data/notes/leak.json")

	n, err := purgeAll(ctx, plain, encryptedPrefix(""))
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 { // sync.json, data/notes/n1.json, files/v1.mp4
		t.Fatalf("purged %d objects", n)
	}
	for _, gone := range []string{"sync.json", "data/notes/n1.json", "files/v1.mp4"} {
		if _, err := plain.get(ctx, gone); !errors.Is(err, errNotFound) {
			t.Fatalf("%s survived the purge", gone)
		}
	}
	for _, kept := range []string{"MyDoc.txt", "Photos/cat.jpg", "daily-notebook-enc/sync.json", "daily-notebook-enc/data/notes/n1.json"} {
		if _, err := plain.get(ctx, kept); err != nil {
			t.Fatalf("%s was deleted: %v", kept, err)
		}
	}
	// And the encrypted copy still opens.
	rc, err := enc.getStream(ctx, "files/v1")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := openStream(key, rc, &out); err != nil || out.String() != "plain video" {
		t.Fatalf("encrypted file: %q %v", out.String(), err)
	}
	rc.Close()
}

func TestCleanTempCopies(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	old := filepath.Join(tempRoot(), "old")
	fresh := filepath.Join(tempRoot(), "fresh")
	for _, d := range []string{old, fresh} {
		os.MkdirAll(d, 0o700)
		os.WriteFile(filepath.Join(d, "a.pdf"), []byte("x"), 0o600)
	}
	past := time.Now().Add(-2 * time.Hour)
	os.Chtimes(old, past, past)
	if n := cleanTempCopies(time.Hour); n != 1 {
		t.Fatalf("cleaned %d", n)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("old copy kept")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("fresh copy deleted")
	}
}

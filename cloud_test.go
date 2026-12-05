package main

import (
	"context"
	"testing"
)

func TestSealOpen(t *testing.T) {
	key, err := deriveKey("correct horse", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := seal(key, []byte(`{"id":"1"}`))
	if err != nil {
		t.Fatal(err)
	}
	got, err := open(key, sealed)
	if err != nil || string(got) != `{"id":"1"}` {
		t.Fatalf("open = %q, %v", got, err)
	}
	other, _ := deriveKey("wrong", []byte("0123456789abcdef"))
	if _, err := open(other, sealed); err == nil {
		t.Fatal("opened with the wrong key")
	}
}

func TestSetupEncryption(t *testing.T) {
	ctx := context.Background()
	b := newMemBackend("")
	key, enc, err := setupEncryption(ctx, b, "secret")
	if err != nil || !enc || key == nil {
		t.Fatalf("first device: %v %v %v", key, enc, err)
	}
	// A second device must give the same password.
	if _, _, err := setupEncryption(ctx, b, ""); err == nil {
		t.Fatal("encrypted remote accepted without a password")
	}
	if _, _, err := setupEncryption(ctx, b, "nope"); err == nil {
		t.Fatal("wrong password accepted")
	}
	key2, _, err := setupEncryption(ctx, b, "secret")
	if err != nil || string(key2) != string(key) {
		t.Fatalf("second device key mismatch: %v", err)
	}

	plain := newMemBackend("")
	if _, enc, err := setupEncryption(ctx, plain, ""); err != nil || enc {
		t.Fatalf("plain setup: %v %v", enc, err)
	}
	if _, _, err := setupEncryption(ctx, plain, "late"); err == nil {
		t.Fatal("password added to a plain remote")
	}
}

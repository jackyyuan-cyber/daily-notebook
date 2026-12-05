package main

import (
	"bytes"
	"crypto/rand"
	"io"
	"testing"
)

func roundTrip(t *testing.T, key []byte, plain []byte) []byte {
	t.Helper()
	r, err := sealStream(key, bytes.NewReader(plain), int64(len(plain)))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(sealed)) != sealedSize(int64(len(plain))) {
		t.Fatalf("sealed size %d, predicted %d", len(sealed), sealedSize(int64(len(plain))))
	}
	return sealed
}

func TestStreamRoundTrip(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	for _, size := range []int{0, 1, fileChunk - 1, fileChunk, fileChunk + 1, 3*fileChunk + 17} {
		plain := make([]byte, size)
		_, _ = rand.Read(plain)
		sealed := roundTrip(t, key, plain)
		var out bytes.Buffer
		if err := openStream(key, bytes.NewReader(sealed), &out); err != nil {
			t.Fatalf("size %d: %v", size, err)
		}
		if !bytes.Equal(out.Bytes(), plain) {
			t.Fatalf("size %d: plaintext differs", size)
		}
	}
}

func TestStreamTamper(t *testing.T) {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	plain := make([]byte, 2*fileChunk+100)
	_, _ = rand.Read(plain)
	sealed := roundTrip(t, key, plain)
	chunk := fileChunk + chunkOverhead

	// Cut after the first full chunk: the remaining one claims it is not last.
	cut := sealed[:len(fileMagic)+chunk]
	if err := openStream(key, bytes.NewReader(cut), io.Discard); err == nil {
		t.Fatal("truncated stream accepted")
	}
	// Flip a byte in the middle.
	bad := bytes.Clone(sealed)
	bad[len(fileMagic)+chunk+50] ^= 1
	if err := openStream(key, bytes.NewReader(bad), io.Discard); err == nil {
		t.Fatal("tampered stream accepted")
	}
	// Swap the first two chunks.
	swapped := append(append(append([]byte{}, fileMagic...), sealed[len(fileMagic)+chunk:len(fileMagic)+2*chunk]...),
		sealed[len(fileMagic):len(fileMagic)+chunk]...)
	swapped = append(swapped, sealed[len(fileMagic)+2*chunk:]...)
	if err := openStream(key, bytes.NewReader(swapped), io.Discard); err == nil {
		t.Fatal("reordered stream accepted")
	}
	// Wrong key.
	other := make([]byte, 32)
	if err := openStream(other, bytes.NewReader(sealed), io.Discard); err == nil {
		t.Fatal("wrong key accepted")
	}
}

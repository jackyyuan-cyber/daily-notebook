package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"sort"
	"strings"
	"sync"
)

// memStore is an in-memory bucket. Several memBackends can share one, each
// under its own prefix, like locations in one COS bucket.
type memStore struct {
	mu   sync.Mutex
	objs map[string][]byte
}

func newMemStore() *memStore { return &memStore{objs: map[string][]byte{}} }

// memBackend is the storage used by tests.
type memBackend struct {
	s      *memStore
	prefix string
}

func newMemBackend(prefix string) *memBackend {
	return &memBackend{s: newMemStore(), prefix: prefix}
}

// at returns a backend on the same store under another prefix.
func (b *memBackend) at(prefix string) *memBackend { return &memBackend{s: b.s, prefix: prefix} }

func memETag(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:16])
}

func (b *memBackend) list(_ context.Context, sub string) ([]RemoteObject, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	full := b.prefix + sub
	var out []RemoteObject
	for k, v := range b.s.objs {
		if strings.HasPrefix(k, full) {
			out = append(out, RemoteObject{Key: strings.TrimPrefix(k, full), ETag: memETag(v)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (b *memBackend) keys(_ context.Context) ([]string, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	var out []string
	for k := range b.s.objs {
		if strings.HasPrefix(k, b.prefix) {
			out = append(out, strings.TrimPrefix(k, b.prefix))
		}
	}
	sort.Strings(out)
	return out, nil
}

func (b *memBackend) get(_ context.Context, key string) ([]byte, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	v, ok := b.s.objs[b.prefix+key]
	if !ok {
		return nil, errNotFound
	}
	return bytes.Clone(v), nil
}

func (b *memBackend) getTagged(ctx context.Context, key string) ([]byte, string, error) {
	data, err := b.get(ctx, key)
	if err != nil {
		return nil, "", err
	}
	return data, memETag(data), nil
}

func (b *memBackend) put(_ context.Context, key string, data []byte) (string, error) {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	b.s.objs[b.prefix+key] = bytes.Clone(data)
	return memETag(data), nil
}

func (b *memBackend) del(_ context.Context, key string) error {
	b.s.mu.Lock()
	defer b.s.mu.Unlock()
	if _, ok := b.s.objs[b.prefix+key]; !ok {
		return errNotFound
	}
	delete(b.s.objs, b.prefix+key)
	return nil
}

func (b *memBackend) putStream(ctx context.Context, key string, r io.Reader, _ int64) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	_, err = b.put(ctx, key, data)
	return err
}

func (b *memBackend) getStream(ctx context.Context, key string) (io.ReadCloser, error) {
	data, err := b.get(ctx, key)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

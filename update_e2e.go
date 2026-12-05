//go:build e2e

package main

// End-to-end builds can take updates from a local folder instead of COS
// (DN_UPDATE_DIR): the files `mygo build` writes, served by name. They are
// still checked against the built-in public key.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
)

type dirUpdates string

func (d dirUpdates) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	f, err := os.Open(filepath.Join(string(d), "update-"+runtime.GOOS+"-"+runtime.GOARCH+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %v", errNotPublished, err)
	}
	return f, err
}

func (d dirUpdates) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(string(d), path.Base(url)))
}

func init() {
	if dir := os.Getenv("DN_UPDATE_DIR"); dir != "" {
		updateSourceOverride = dirUpdates(dir)
	}
}

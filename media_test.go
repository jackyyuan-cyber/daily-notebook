package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestImportFile: a file is copied into the media folder under a new ID
// with its extension, the original left as it was; an empty file, a folder
// and a missing file are refused, and leave nothing behind.
func TestImportFile(t *testing.T) {
	dir, src := t.TempDir(), t.TempDir()
	md := filepath.Join(src, "说明.MD")
	if err := os.WriteFile(md, []byte("# 标题\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := importFile(dir, md)
	if err != nil {
		t.Fatal(err)
	}
	if got.File != got.ID+".md" || got.Size != 9 || !mediaFileRE.MatchString(got.File) {
		t.Fatalf("unexpected result: %+v", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, got.File)); err != nil || string(b) != "# 标题\n" {
		t.Fatalf("file not in place: %v %q", err, b)
	}
	if b, err := os.ReadFile(md); err != nil || string(b) != "# 标题\n" {
		t.Fatalf("the original changed: %v %q", err, b)
	}

	empty := filepath.Join(src, "空.md")
	_ = os.WriteFile(empty, nil, 0o644)
	for _, path := range []string{empty, src, filepath.Join(src, "没有.md")} {
		if _, err := importFile(dir, path); err == nil {
			t.Errorf("accepted %s", path)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("want only the first import in dir, got %d entries", len(entries))
	}
}

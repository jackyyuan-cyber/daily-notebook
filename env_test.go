package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckSyncLocation(t *testing.T) {
	dir := t.TempDir()
	defer func(f func() (string, error), env Environment) { releaseDataDir, currentEnv = f, env }(releaseDataDir, currentEnv)
	releaseDataDir = func() (string, error) { return dir, nil }
	os.WriteFile(filepath.Join(dir, "sync-settings.json"), []byte(`{"provider":"cos","bucket":"b-1","region":"ap-nanjing","prefix":"daily-notebook-enc/","encrypted":true,"plainLeft":true,"plainPrefix":"daily-notebook/"}`), 0o600)

	for _, tc := range []struct {
		kind, bucket, prefix string
		refused              string
	}{
		{"dev", "b-1", "daily-notebook-enc/", "正式版"},
		{"dev", "b-1", "daily-notebook/", "正式版"}, // the plaintext copy left behind
		{"dev", "b-1", "daily-notebook-dev/", ""},
		{"dev", "other-1", "daily-notebook-enc/", ""}, // another bucket
		{"profile", "b-1", "daily-notebook-enc/", "正式版"},
		{"release", "b-1", "daily-notebook-enc/", ""}, // its own location
		{"release", "b-1", "releases/", "发布目录"},
		{"dev", "b-1", "releases/", "发布目录"},
	} {
		currentEnv = Environment{Kind: tc.kind}
		err := checkSyncLocation(tc.bucket, tc.prefix)
		switch {
		case tc.refused == "" && err != nil:
			t.Errorf("%s %s/%s: refused: %v", tc.kind, tc.bucket, tc.prefix, err)
		case tc.refused != "" && (err == nil || !strings.Contains(err.Error(), tc.refused)):
			t.Errorf("%s %s/%s: err = %v, want %q", tc.kind, tc.bucket, tc.prefix, err, tc.refused)
		}
	}

	// Without release settings there is nothing to protect but releases/.
	os.Remove(filepath.Join(dir, "sync-settings.json"))
	currentEnv = Environment{Kind: "dev"}
	if err := checkSyncLocation("b-1", "daily-notebook-enc/"); err != nil {
		t.Errorf("no release settings: %v", err)
	}
}

func TestDefaultQuickShortcut(t *testing.T) {
	defer func(env Environment) { currentEnv = env }(currentEnv)
	currentEnv = Environment{Kind: "release"}
	if got := defaultQuickShortcut(); got != "Alt+Space" {
		t.Errorf("release: %q", got)
	}
	currentEnv = Environment{Kind: "dev"}
	if got := defaultQuickShortcut(); got == "Alt+Space" {
		t.Errorf("dev takes the release app's keys")
	}
}

package main

// Environments. The app runs as one of:
//
//   - release: a packaged build (`mygo build`, what `bun run release`
//     publishes). Its data is the real notebook, in
//     ~/Library/Application Support/Daily Notebook, its secrets are the
//     Keychain items of app.dailynotebook.mac.
//   - dev: `bun run dev`. Its own data folder (Daily Notebook Dev) and the
//     Keychain items of the dev bundle (app.dailynotebook.mac.dev), so trying
//     out a migration or a sync change never touches the real notebook.
//     `bun run dev:copy-data` copies a snapshot of the release data in.
//   - a test profile (DN_PROFILE=<name>, any build): its own folder and
//     Keychain namespace, for end-to-end tests and for trying a packaged build
//     before publishing it (`bun run package:try`).
//
// Both apps may run at once: dev's quick capture defaults to other keys, and
// dev refuses to sync to the location the release app syncs to.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
)

const (
	releaseAppName = "Daily Notebook"
	devAppName     = "Daily Notebook Dev"
)

// Environment is which copy of the app this is.
type Environment struct {
	// Kind is release, dev or profile.
	Kind string `json:"kind"`
	// Profile is the DN_PROFILE name of a test profile.
	Profile string `json:"profile,omitempty"`
	// DataDir is where this copy keeps its data.
	DataDir string `json:"dataDir"`
}

var currentEnv Environment

// releaseDataDir is the release app's data folder, whichever copy runs.
var releaseDataDir = func() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, releaseAppName), err
}

func setupEnvironment(app *mygo.Application) {
	// The name decides the user data directory, where notebook.db lives.
	switch p := os.Getenv("DN_PROFILE"); {
	case p != "":
		app.SetName(releaseAppName + " " + p)
		secrets = mygo.Secrets.Service("app.dailynotebook.profile." + p)
		currentEnv = Environment{Kind: "profile", Profile: p}
	case mygo.IsDev():
		// Secrets stay the app's: the dev bundle has its own identifier.
		app.SetName(devAppName)
		currentEnv = Environment{Kind: "dev"}
	default:
		app.SetName(releaseAppName)
		currentEnv = Environment{Kind: "release"}
	}
	currentEnv.DataDir, _ = app.Path(mygo.PathUserData)
}

// defaultQuickShortcut is the quick capture keys until the user picks others:
// dev takes other keys, so it can run next to the release app.
func defaultQuickShortcut() string {
	if currentEnv.Kind == "release" {
		return DefaultQuickShortcut
	}
	return "Ctrl+Alt+Space"
}

// checkSyncLocation refuses sync locations another copy of the app owns:
// releases/, where updates are published, and — outside the release app —
// any location the release app syncs to, so dev never writes into the real
// notebook's sync data. Prefixes are normalized (normPrefix).
func checkSyncLocation(bucket string, prefixes ...string) error {
	for _, p := range prefixes {
		if p == releasePrefix {
			return fmt.Errorf("「%s」是软件更新的发布目录，请换一个路径前缀", releasePrefix)
		}
	}
	if currentEnv.Kind == "release" {
		return nil
	}
	taken, err := releaseSyncPrefixes(bucket)
	if err != nil {
		return nil // no release settings to protect
	}
	for _, p := range prefixes {
		if taken[p] {
			return fmt.Errorf("「%s」是正式版正在同步的位置。开发版和测试请用另一个路径前缀，例如 daily-notebook-dev", displayPrefix(p))
		}
	}
	return nil
}

// releaseSyncPrefixes returns the locations of bucket that the release app
// syncs to or keeps: its prefix, the encrypted one it would move to, and a
// plaintext copy left behind.
func releaseSyncPrefixes(bucket string) (map[string]bool, error) {
	dir, err := releaseDataDir()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "sync-settings.json"))
	if err != nil {
		return nil, err
	}
	var s CloudSettings
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	if s.Provider != ProviderCOS || s.Bucket != bucket {
		return nil, errors.New("another bucket")
	}
	taken := map[string]bool{s.Prefix: true}
	if !s.Encrypted {
		taken[encryptedPrefix(s.Prefix)] = true
	}
	if s.PlainLeft {
		taken[s.PlainPrefix] = true
	}
	if s.OldLeft {
		taken[s.OldPrefix] = true
	}
	taken[nextEncPrefix(s.Prefix)] = true // where its next password change goes
	return taken, nil
}

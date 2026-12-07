package main

// Adapters handing package main's services to the window (package gui),
// which cannot import them: each converts main's types to the mirror types
// in gui/settings_services.go. Services.Get looks them up by these names.

import (
	"context"

	"daily-notebook/gui"
	"daily-notebook/internal/sharer"
)

// guiServices are the services the views ask Services.Get for.
func guiServices(cloud *Cloud, media *Media, shares func() sharer.ShareService, assistant *Assistant) map[string]any {
	return map[string]any{
		"cloud":     cloudAPI{cloud},
		"files":     media,
		"images":    Images{},
		"updates":   updatesAPI{},
		"mcp":       mcpAPI{},
		"quick":     quickAPI{},
		"shares":    shareAPI{shares},
		"assistant": assistant,
	}
}

var _ gui.FilesAPI = (*Media)(nil)

type cloudAPI struct{ c *Cloud }

var _ gui.CloudAPI = cloudAPI{}

func guiCloudSettings(s CloudSettings) gui.CloudSettings {
	return gui.CloudSettings{
		Provider: string(s.Provider), Bucket: s.Bucket, Region: s.Region, Prefix: s.Prefix,
		SecretID: s.SecretID, Encrypted: s.Encrypted,
		PlainLeft: s.PlainLeft, PlainPrefix: s.PlainPrefix, NeedsKey: s.NeedsKey,
		OldLeft: s.OldLeft, OldPrefix: s.OldPrefix, Moved: s.Moved,
	}
}

func (v cloudAPI) Settings() (gui.CloudSettings, error) {
	s, err := v.c.Settings()
	return guiCloudSettings(s), err
}

func (v cloudAPI) Connect(ctx context.Context, in gui.CloudSetup) (gui.CloudSettings, error) {
	s, err := v.c.Connect(ctx, CloudSetup{
		Provider: CloudProvider(in.Provider), Bucket: in.Bucket, Region: in.Region, Prefix: in.Prefix,
		SecretID: in.SecretID, SecretKey: in.SecretKey, Passphrase: in.Passphrase,
	})
	return guiCloudSettings(s), err
}

func (v cloudAPI) Disconnect() error { return v.c.Disconnect() }

func (v cloudAPI) EnableEncryption(ctx context.Context, passphrase string) (gui.CloudSettings, error) {
	s, err := v.c.EnableEncryption(ctx, passphrase)
	return guiCloudSettings(s), err
}

func (v cloudAPI) Verify(ctx context.Context) (gui.CloudVerifyReport, error) {
	r, err := v.c.Verify(ctx)
	return gui.CloudVerifyReport{Records: r.Records, Files: r.Files, Sampled: r.Sampled, Problems: r.Problems}, err
}

func (v cloudAPI) PurgePlaintext(ctx context.Context) (int, error) { return v.c.PurgePlaintext(ctx) }

func (v cloudAPI) ChangePassphrase(ctx context.Context, oldPass, newPass string) (gui.CloudSettings, error) {
	s, err := v.c.ChangePassphrase(ctx, oldPass, newPass)
	return guiCloudSettings(s), err
}

func (v cloudAPI) PurgeOldLocation(ctx context.Context) (int, error) {
	return v.c.PurgeOldLocation(ctx)
}

func (v cloudAPI) SecurityCheck(ctx context.Context) ([]gui.CloudCheckItem, error) {
	items, err := v.c.SecurityCheck(ctx)
	out := make([]gui.CloudCheckItem, len(items))
	for i, it := range items {
		out[i] = gui.CloudCheckItem{ID: it.ID, Label: it.Label, Status: it.Status, Detail: it.Detail}
	}
	return out, err
}

func (cloudAPI) EnvKind() string { return currentEnv.Kind }

type updatesAPI struct{}

var _ gui.UpdatesAPI = updatesAPI{}

func guiUpdate(s UpdateState) gui.UpdateInfo {
	return gui.UpdateInfo{
		Current: s.Current, Enabled: s.Enabled, Reason: s.Reason, Status: s.Status,
		Version: s.Version, Notes: s.Notes, Date: s.Date, Downloaded: s.Downloaded, Total: s.Total,
		Error: s.Error, CheckedAt: s.CheckedAt, AutoCheck: s.AutoCheck,
	}
}

func (updatesAPI) State() gui.UpdateInfo { return guiUpdate(Updates{}.State()) }
func (updatesAPI) Check() (gui.UpdateInfo, error) {
	s, err := Updates{}.Check()
	return guiUpdate(s), err
}
func (updatesAPI) Install() error             { return Updates{}.Install() }
func (updatesAPI) Restart()                   { Updates{}.Restart() }
func (updatesAPI) SetAutoCheck(on bool) error { return Updates{}.SetAutoCheck(on) }

type mcpAPI struct{}

var _ gui.MCPAPI = mcpAPI{}

func (mcpAPI) Status() gui.MCPStatus {
	s := MCP{}.Status()
	return gui.MCPStatus{Enabled: s.Enabled, Listening: s.Listening, Error: s.Error, Clients: s.Clients,
		Command: s.Command, Args: s.Args, Env: s.Env, Name: s.Name}
}
func (mcpAPI) SetEnabled(on bool) error { return MCP{}.SetEnabled(on) }

type quickAPI struct{}

var _ gui.QuickAPI = quickAPI{}

func (quickAPI) Shortcut() gui.QuickShortcut {
	s := Quick{}.Shortcut()
	return gui.QuickShortcut{Keys: s.Keys, Active: s.Active}
}
func (quickAPI) SetShortcut(keys string) error { return Quick{}.SetShortcut(keys) }

// shareAPI is the share service, made after the window's App, as the views
// see it.
type shareAPI struct{ s func() sharer.ShareService }

var _ gui.ShareService = shareAPI{}

func (v shareAPI) Settings() gui.ShareSettings {
	s := v.s().Settings()
	return gui.ShareSettings{URL: s.URL, Connected: s.Connected}
}
func (v shareAPI) Connect(url, token string) (gui.ShareSettings, error) {
	s, err := v.s().Connect(url, token)
	return gui.ShareSettings{URL: s.URL, Connected: s.Connected}, err
}
func (v shareAPI) Disconnect() error { return v.s().Disconnect() }
func (v shareAPI) Publish(noteID string) (string, []string, error) {
	return v.s().Publish(noteID)
}
func (v shareAPI) Unpublish(noteID string) error        { return v.s().Unpublish(noteID) }
func (v shareAPI) Rotate(noteID string) (string, error) { return v.s().Rotate(noteID) }
func (v shareAPI) SetAutoUpdate(noteID string, on bool) error {
	return v.s().SetAutoUpdate(noteID, on)
}
func (v shareAPI) Busy(noteID string) bool { return v.s().Busy(noteID) }

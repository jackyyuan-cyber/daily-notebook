package gui

import (
	"context"
	"time"

	"daily-notebook/internal/assistant"
)

// The services the settings dialog and the share dialog call in package
// main, which this package cannot import. Package main hands each one out
// through Services.Get under the name given here, as a small adapter over
// its own type that converts to the mirror types below; a nil or missing
// one shows its page as unavailable.

// CloudSettings mirrors main.CloudSettings: the sync storage, without secrets.
type CloudSettings struct {
	Provider  string // "" when not connected, "cos"
	Bucket    string
	Region    string
	Prefix    string
	SecretID  string
	Encrypted bool
	// PlainLeft: the plaintext copy from before encryption is still at PlainPrefix.
	PlainLeft   bool
	PlainPrefix string
	// NeedsKey: this build's Keychain has no SecretKey yet.
	NeedsKey bool
	// OldLeft: the copy sealed with the old passphrase is still at OldPrefix.
	OldLeft   bool
	OldPrefix string
	// Moved: another device changed the passphrase and moved the data.
	Moved bool
}

// CloudSetup mirrors main.CloudSetup, what the connect form sends.
type CloudSetup struct {
	Provider, Bucket, Region, Prefix, SecretID, SecretKey, Passphrase string
}

// CloudVerifyReport mirrors main.VerifyReport.
type CloudVerifyReport struct {
	Records, Files, Sampled int
	Problems                []string
}

// CloudCheckItem mirrors main.CheckItem, one line of the security check.
type CloudCheckItem struct {
	ID, Label string
	Status    string // ok, warn, fail, info
	Detail    string
}

// CloudAPI is main.Cloud (cloud.go, security.go, rekey.go), Services.Get("cloud").
type CloudAPI interface {
	Settings() (CloudSettings, error)
	Connect(ctx context.Context, in CloudSetup) (CloudSettings, error)
	Disconnect() error
	EnableEncryption(ctx context.Context, passphrase string) (CloudSettings, error)
	Verify(ctx context.Context) (CloudVerifyReport, error)
	PurgePlaintext(ctx context.Context) (int, error)
	ChangePassphrase(ctx context.Context, oldPass, newPass string) (CloudSettings, error)
	PurgeOldLocation(ctx context.Context) (int, error)
	SecurityCheck(ctx context.Context) ([]CloudCheckItem, error)
	// EnvKind is which copy of the app this is: "release", "dev" or "profile".
	EnvKind() string
}

// UpdateInfo mirrors main.UpdateState.
type UpdateInfo struct {
	Current string
	Enabled bool
	Reason  string
	// Status is idle, checking, latest, available, downloading, ready or error.
	Status     string
	Version    string
	Notes      string // Markdown
	Date       string
	Downloaded int64
	Total      int64
	Error      string
	CheckedAt  string // RFC 3339, "" before a check
	AutoCheck  bool
}

// UpdatesAPI is main.Updates (update.go), Services.Get("updates").
type UpdatesAPI interface {
	State() UpdateInfo
	Check() (UpdateInfo, error)
	Install() error
	Restart()
	SetAutoCheck(on bool) error
}

// MCPStatus mirrors main.MCPStatus.
type MCPStatus struct {
	Enabled, Listening bool
	Error              string
	Clients            int
	Command            string
	Args               []string
	Env                map[string]string
	Name               string
}

// MCPAPI is main.MCP (mcp.go), Services.Get("mcp").
type MCPAPI interface {
	Status() MCPStatus
	SetEnabled(on bool) error
}

// QuickShortcut mirrors main.ShortcutState.
type QuickShortcut struct {
	Keys   string // "Alt+Space"; "" when off
	Active bool
}

// QuickAPI is main.Quick's shortcut (quick.go), Services.Get("quick").
type QuickAPI interface {
	Shortcut() QuickShortcut
	SetShortcut(keys string) error
}

// ShareSettings is the share server this Mac publishes to.
type ShareSettings struct {
	URL       string
	Connected bool
}

// ShareService publishes notes as web pages (src/share/service.ts in Go),
// Services.Get("shares"). It records each share in the store (SaveShare),
// so the views follow it through Load.
type ShareService interface {
	Settings() ShareSettings
	Connect(url, token string) (ShareSettings, error)
	Disconnect() error
	// Publish uploads the note (or updates its page) and returns its link,
	// with warnings about what the page left out.
	Publish(noteID string) (url string, warnings []string, err error)
	// Unpublish takes the page down.
	Unpublish(noteID string) error
	// Rotate gives the note a new link, the old one gone for good; url is
	// "" when the note is private (the new link applies once published).
	Rotate(noteID string) (url string, err error)
	SetAutoUpdate(noteID string, on bool) error
	// Busy reports an upload or take-down of the note running now.
	Busy(noteID string) bool
}

// AssistantStatus is the note assistant's settings, without the keys.
type AssistantStatus struct {
	// Ready is false until the settings were read: the Keychain may ask first.
	Ready bool
	// Configured: the provider in use has what a question needs.
	Configured bool
	// Provider is the service in use, an id of assistant.Providers.
	Provider string
	// Effort is "" for the service's own, or one of assistant.Efforts.
	Effort string
	// Instructions are the person's own for the answers.
	Instructions string
	// Saved is what each provider has saved, by id.
	Saved map[string]AssistantSaved
}

// AssistantSaved is one provider's saved settings. Model and BaseURL are ""
// for the provider's own.
type AssistantSaved struct {
	HasKey         bool
	Model, BaseURL string
}

// AssistantSetup is the settings form. An empty APIKey is the saved one of
// its provider.
type AssistantSetup struct {
	Provider               string
	APIKey, Model, BaseURL string
	Effort, Instructions   string
}

// AssistantDoc is the document a question is about.
type AssistantDoc struct {
	Kind string `json:"kind"` // "note" or "journal"
	ID   string `json:"id,omitempty"`
	Date string `json:"date,omitempty"`
}

// AssistantSession is a conversation as kept on this Mac: what the panel
// showed of it, which is also what a model is told of it when it goes on.
type AssistantSession struct {
	ID  string       `json:"id"`
	Doc AssistantDoc `json:"doc"`
	// Title is the document's when the conversation was last saved, for a
	// document that has since gone.
	Title string `json:"title"`
	// Updated is when its last turn ended, in milliseconds.
	Updated int64           `json:"updated"`
	Turns   []AssistantTurn `json:"turns"`
}

// AssistantTurn is a question and the reply to it.
type AssistantTurn struct {
	Ask   string          `json:"ask"`
	Parts []AssistantPart `json:"parts,omitempty"`
	// State is "done", "stopped" or "failed"; Note says why it failed.
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
}

// AssistantPart is a stretch of a reply's text, or the line of a tool call
// between two: Tool is the tool's name, Line what the panel showed for it.
type AssistantPart struct {
	Text     string `json:"text,omitempty"`
	Tool     string `json:"tool,omitempty"`
	Line     string `json:"line,omitempty"`
	Failed   bool   `json:"failed,omitempty"`
	Declined bool   `json:"declined,omitempty"`
}

// AssistantAPI is main.Assistant (assistant.go), Services.Get("assistant"):
// the note assistant's settings and its turns (internal/assistant).
type AssistantAPI interface {
	// Status never waits: views call it every frame.
	Status() AssistantStatus
	// Configure saves the form and makes its provider the one in use.
	Configure(AssistantSetup) (AssistantStatus, error)
	// RemoveKey deletes a provider's key from the Keychain.
	RemoveKey(provider string) (AssistantStatus, error)
	// Check asks the form's model for one word, saved or not, and Models
	// lists what its service offers. Both wait for the service.
	Check(ctx context.Context, in AssistantSetup) (assistant.Checked, error)
	Models(ctx context.Context, in AssistantSetup) ([]string, error)
	// Ask runs one turn about doc and returns the thread for the next one;
	// it blocks until the reply ends or ctx is cancelled, calling emit from
	// its own goroutine. A tool call that needs the person's yes waits in
	// confirm for it, under the call's id.
	Ask(ctx context.Context, doc AssistantDoc, thread assistant.Thread, ask string, emit func(assistant.Event), confirm func(ctx context.Context, id string, ask assistant.Ask) assistant.Answer) (assistant.Thread, assistant.Outcome, error)
	// Sessions reads the conversations kept on this Mac, in no order.
	// SaveSession keeps one under its id, and DeleteSessions removes some.
	// They read and write files: not for the window's thread to wait on,
	// but for the first read.
	Sessions() ([]AssistantSession, error)
	SaveSession(AssistantSession) error
	DeleteSessions(ids []string) error
}

func svcOf[T any](a *App, name string) T {
	var zero T
	if a.Svc.Get == nil {
		return zero
	}
	v, _ := a.Svc.Get(name).(T)
	return v
}

func (a *App) cloudAPI() CloudAPI         { return svcOf[CloudAPI](a, "cloud") }
func (a *App) updatesAPI() UpdatesAPI     { return svcOf[UpdatesAPI](a, "updates") }
func (a *App) mcpAPI() MCPAPI             { return svcOf[MCPAPI](a, "mcp") }
func (a *App) quickAPI() QuickAPI         { return svcOf[QuickAPI](a, "quick") }
func (a *App) shareSvc() ShareService     { return svcOf[ShareService](a, "shares") }
func (a *App) assistantAPI() AssistantAPI { return svcOf[AssistantAPI](a, "assistant") }

// waitSync starts a sync and waits until it ran: the cloud settings
// changed (connect, encryption, a new passphrase), so the engine restarts
// first. It returns the state the run ended in.
func (a *App) waitSync(restart bool) SyncState {
	s := a.Sync
	if s == nil {
		return SyncState{Status: "unavailable"}
	}
	before := s.State().LastSyncAt
	if restart {
		s.Restart()
	}
	s.SyncNow()
	// Wait for the run to start (or to have finished already), then to end.
	started := false
	for i := 0; ; i++ {
		st := s.State()
		if st.Status == "syncing" {
			started = true
		}
		if st.Status != "syncing" && (started || st.LastSyncAt != before || st.Status == "error" || i > 40) {
			return st
		}
		time.Sleep(100 * time.Millisecond)
	}
}

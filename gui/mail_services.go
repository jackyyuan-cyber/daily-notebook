package gui

import "context"

// The mail module's service, as the window sees it (mail.go in package
// main): the Gmail accounts connected on this Mac, and the daily sort of
// their inboxes. The accounts and the messages themselves are in the
// store; this is what is not: the sign-in, the schedule and the run.

// MailStatus is the mail service's settings and what it is doing.
type MailStatus struct {
	// Ready says the settings were read (the Keychain may ask first).
	Ready bool
	// ClientID is the person's OAuth client; HasSecret says its secret is
	// in the Keychain.
	ClientID  string
	HasSecret bool
	// Daily sorts once a day, at At ("08:00"), or when the app is next
	// opened after it.
	Daily bool
	At    string
	// Model sorts the mail; "" is the assistant's.
	Model string
	// ModelReady says a model service is set up in Settings → AI 助手.
	ModelReady bool
	// Connecting says a sign-in waits in the browser.
	Connecting bool
	// Running says a sort is under way, and Step what it is doing.
	Running bool
	Step    string
	// Error is why the last sort failed or was not whole, "" when it was.
	Error string
	// LastRunAt is when the last sort ended, in ms, 0 for never.
	LastRunAt int64
}

// MailSetup is the mail settings as the form has them. An empty
// ClientSecret keeps the saved one.
type MailSetup struct {
	ClientID, ClientSecret string
	Daily                  bool
	At                     string
	Model                  string
}

// MailAPI is main.Mail, Services.Get("mail").
type MailAPI interface {
	// Status never waits: views call it every frame.
	Status() MailStatus
	// Configure saves the form.
	Configure(MailSetup) (MailStatus, error)
	// Connect signs a Gmail account in through the browser and returns its
	// address; it waits for the person, until ctx ends or five minutes.
	Connect(ctx context.Context) (string, error)
	// Remove forgets an account: its token and its messages here.
	Remove(accountID string) error
	// Run sorts now, in the background; it does nothing while a sort runs.
	Run()
	// Open shows a message in Gmail, in the browser.
	Open(messageID string) error
}

func (a *App) mailAPI() MailAPI { return svcOf[MailAPI](a, "mail") }

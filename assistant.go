package main

// Assistant is the note assistant in the window's chat panel: it asks
// Claude about the open note (internal/assistant), with the notebook's
// read-only tools (internal/mcptools) as the model's way to the other
// notes. This file holds its settings and runs its turns.
//
// The API key lives in the Keychain; the model and the API address in
// assistant.json in the data folder. What a question sends (the open note,
// and what the tools read) goes to the address in the settings and nowhere
// else.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/store"
)

const secretAssistantKey = "assistant-api-key"

// assistantSettings is assistant.json.
type assistantSettings struct {
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
}

// Assistant is the service behind gui.AssistantAPI.
type Assistant struct {
	// store is the notebook the tools read, asked for as a question comes.
	store func() *store.Store

	// load reads the settings once; the Keychain may ask the person first.
	load    sync.Once
	mu      sync.Mutex
	started bool
	loaded  bool
	set     assistantSettings
	key     string
	// srv runs the tools, made on the first question.
	srv *mcptools.Server
}

var _ gui.AssistantAPI = (*Assistant)(nil)

func assistantSettingsPath() string {
	return filepath.Join(currentEnv.DataDir, "assistant.json")
}

func (s *Assistant) read() {
	var set assistantSettings
	if data, err := os.ReadFile(assistantSettingsPath()); err == nil {
		_ = json.Unmarshal(data, &set)
	}
	key, _ := secrets.Get(secretAssistantKey)
	s.mu.Lock()
	s.set, s.key, s.loaded = set, string(key), true
	s.mu.Unlock()
	if app != nil {
		app.Invalidate()
	}
}

func (s *Assistant) status() gui.AssistantStatus {
	model := s.set.Model
	if model == "" {
		model = assistant.DefaultModel
	}
	return gui.AssistantStatus{Ready: s.loaded, Configured: s.key != "", Model: model, BaseURL: s.set.BaseURL}
}

// Status returns the settings as read so far; the first call starts
// reading them.
func (s *Assistant) Status() gui.AssistantStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded && !s.started {
		s.started = true
		go s.load.Do(s.read)
	}
	return s.status()
}

// normalizeAssistantURL accepts https, and http only for this machine, as
// a gateway running here: the notes travel to this address.
func normalizeAssistantURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("不是有效的网址：%s", raw)
	}
	host := u.Hostname()
	local := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return "", errors.New("API 地址要用 https://")
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.Path, "/"), nil
}

// Configure saves the settings: the key, when one is given, in the
// Keychain, the model and the address in the data folder.
func (s *Assistant) Configure(in gui.AssistantSetup) (gui.AssistantStatus, error) {
	s.load.Do(s.read)
	base, err := normalizeAssistantURL(in.BaseURL)
	if err != nil {
		return gui.AssistantStatus{}, err
	}
	set := assistantSettings{Model: strings.TrimSpace(in.Model), BaseURL: base}
	if set.Model == assistant.DefaultModel {
		set.Model = ""
	}
	key := strings.TrimSpace(in.APIKey)
	s.mu.Lock()
	defer s.mu.Unlock()
	if key == "" && s.key == "" {
		return gui.AssistantStatus{}, errors.New("请填写 API 密钥")
	}
	if key != "" {
		if err := secrets.Set(secretAssistantKey, []byte(key)); err != nil {
			return gui.AssistantStatus{}, fmt.Errorf("保存密钥到钥匙串失败：%w", err)
		}
		s.key = key
	}
	data, _ := json.Marshal(set)
	if err := os.WriteFile(assistantSettingsPath(), data, 0o600); err != nil {
		return gui.AssistantStatus{}, err
	}
	s.set = set
	return s.status(), nil
}

// RemoveKey deletes the key from the Keychain; the model and the address stay.
func (s *Assistant) RemoveKey() (gui.AssistantStatus, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := secrets.Delete(secretAssistantKey); err != nil && s.key != "" {
		return gui.AssistantStatus{}, fmt.Errorf("从钥匙串删除密钥失败：%w", err)
	}
	s.key = ""
	return s.status(), nil
}

// notebookTools are the notebook's read-only tools as the loop calls them.
type notebookTools struct{ srv *mcptools.Server }

func (n notebookTools) List() []assistant.Tool {
	infos := n.srv.ReadOnlyTools()
	out := make([]assistant.Tool, len(infos))
	for i, t := range infos {
		out[i] = assistant.Tool{Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: t.InputSchema}
	}
	return out
}

func (n notebookTools) Call(_ context.Context, name string, input json.RawMessage) (string, bool) {
	return n.srv.CallReadOnly(name, input)
}

// open is the document as the model reads it, what get_note or get_journal
// answers; "" when it cannot be read.
func (n notebookTools) open(doc gui.AssistantDoc) string {
	name, args := "get_note", map[string]string{"id": doc.ID}
	if doc.Kind == "journal" {
		name, args = "get_journal", map[string]string{"date": doc.Date}
	}
	input, _ := json.Marshal(args)
	text, isError := n.srv.CallReadOnly(name, input)
	if isError {
		return ""
	}
	return text
}

// Ask runs one turn about doc with the settings as they are now.
func (s *Assistant) Ask(ctx context.Context, doc gui.AssistantDoc, thread assistant.Thread, ask string, emit func(assistant.Event)) (assistant.Thread, assistant.Outcome, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	if s.srv == nil {
		s.srv = mcptools.New(s.store(), mcptools.Options{})
	}
	cfg := assistant.Config{APIKey: s.key, BaseURL: s.set.BaseURL, Model: s.set.Model}
	tools := notebookTools{s.srv}
	s.mu.Unlock()
	return assistant.New(cfg, tools).Run(ctx, assistant.Turn{
		Thread: thread,
		Note:   tools.open(doc),
		Today:  store.Today(),
		Ask:    ask,
	}, emit)
}

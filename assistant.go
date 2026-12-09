package main

// Assistant is the note assistant in the window's chat panel: it asks a
// model about the open note (internal/assistant), with the notebook's
// tools (internal/mcptools) as the model's way to the other notes, and to
// change the notebook when the person allows it. This file holds its
// settings and runs its turns.
//
// The settings name a provider (assistant.Providers), and each provider
// keeps its own: the API key in the Keychain, the model and the address in
// assistant.json in the data folder. What a question sends (the open note,
// and what the tools read) goes to the address of the provider in use and
// nowhere else.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"daily-notebook/gui"
	"daily-notebook/internal/assistant"
	"daily-notebook/internal/mailsort"
	"daily-notebook/internal/mcptools"
	"daily-notebook/internal/store"
)

// secretAssistantKey is the Keychain item of Anthropic's key; another
// provider's is this, a dot and its id.
const secretAssistantKey = "assistant-api-key"

func assistantKeyName(provider string) string {
	if provider == assistant.DefaultProvider {
		return secretAssistantKey
	}
	return secretAssistantKey + "." + provider
}

// maxAssistantInstructions bounds the person's instructions, which go with
// every question.
const maxAssistantInstructions = 2000

// assistantSettings is assistant.json.
type assistantSettings struct {
	// Provider is the service in use, "" for Anthropic.
	Provider     string `json:"provider,omitempty"`
	Effort       string `json:"effort,omitempty"`
	Instructions string `json:"instructions,omitempty"`
	// Providers is what each service was last saved with, by id.
	Providers map[string]assistantProvider `json:"providers,omitempty"`
}

// assistantProvider is a service's model and address, "" for its own.
type assistantProvider struct {
	Model   string `json:"model,omitempty"`
	BaseURL string `json:"baseUrl,omitempty"`
}

// Assistant is the service behind gui.AssistantAPI.
type Assistant struct {
	// store is the notebook the tools read.
	store *store.Store

	// load reads the settings once; the Keychain may ask the person first.
	load    sync.Once
	mu      sync.Mutex
	started bool
	loaded  bool
	set     assistantSettings
	// keys are the saved keys by provider.
	keys map[string]string
	// srv runs the tools, made on the first question.
	srv *mcptools.Server
	// Pages reads a web page for the model; nil where the app cannot.
	Pages PageReader

	// sessions guards the conversations' files (assistant_sessions.go);
	// sessionAt is when each was last saved, by id.
	sessions  sync.Mutex
	sessionAt map[string]int64
}

// notebook is the notebook's tools. The caller holds mu.
func (s *Assistant) notebook() notebookTools {
	if s.srv == nil {
		// The options an MCP client's calls run with: a change shows in
		// the window as theirs do.
		s.srv = mcptools.New(s.store, mcpOptions())
	}
	return notebookTools{srv: s.srv, st: s.store}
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
	// A provider has a key only once it was saved, and then it is in the file.
	keys := map[string]string{}
	for _, p := range assistant.Providers {
		if _, saved := set.Providers[p.ID]; saved {
			if key, _ := secrets.Get(assistantKeyName(p.ID)); len(key) > 0 {
				keys[p.ID] = string(key)
			}
		}
	}
	s.mu.Lock()
	s.set, s.keys, s.loaded = set, keys, true
	s.mu.Unlock()
	if app != nil {
		app.Invalidate()
	}
}

// config is how to ask in's provider with what the form says, the saved key
// when it gives none. complete says a question can be asked with it.
func (s *Assistant) config(in gui.AssistantSetup) (cfg assistant.Config, complete bool, err error) {
	p, ok := assistant.ProviderByID(in.Provider)
	if !ok {
		return cfg, false, fmt.Errorf("没有这个服务商：%s", in.Provider)
	}
	base, err := normalizeAssistantURL(in.BaseURL)
	if err != nil {
		return cfg, false, err
	}
	if base == "" {
		base = p.BaseURL
	}
	effort := strings.TrimSpace(in.Effort)
	if effort != "" && !slices.Contains(assistant.Efforts, effort) {
		return cfg, false, fmt.Errorf("没有这个思考深度：%s", effort)
	}
	instructions := strings.TrimSpace(in.Instructions)
	if utf8.RuneCountInString(instructions) > maxAssistantInstructions {
		return cfg, false, fmt.Errorf("自定义指令最多 %d 字", maxAssistantInstructions)
	}
	key := strings.TrimSpace(in.APIKey)
	if key == "" {
		key = s.keys[p.ID]
	}
	cfg = assistant.Config{
		Protocol: p.Protocol, APIKey: key, BaseURL: base, Model: strings.TrimSpace(in.Model),
		Effort: effort, Instructions: instructions,
	}
	complete = (key != "" || p.KeyOptional) &&
		(p.Protocol == assistant.Claude || (cfg.BaseURL != "" && cfg.Model != ""))
	return cfg, complete, nil
}

// missing says what the form lacks to reach its service, and for a
// question, a model too.
func missing(p assistant.Provider, cfg assistant.Config, question bool) error {
	switch {
	case cfg.APIKey == "" && !p.KeyOptional:
		return errors.New("请填写 API 密钥")
	case p.Protocol == assistant.Chat && cfg.BaseURL == "":
		return errors.New("请填写 API 地址")
	case question && p.Protocol == assistant.Chat && cfg.Model == "":
		return errors.New("请填写模型")
	}
	return nil
}

// saved is the form of the provider in use as it was saved.
func (s *Assistant) saved() gui.AssistantSetup {
	p, _ := assistant.ProviderByID(s.set.Provider)
	at := s.set.Providers[p.ID]
	return gui.AssistantSetup{
		Provider: p.ID, Model: at.Model, BaseURL: at.BaseURL,
		Effort: s.set.Effort, Instructions: s.set.Instructions,
	}
}

func (s *Assistant) status() gui.AssistantStatus {
	in := s.saved()
	_, complete, _ := s.config(in)
	st := gui.AssistantStatus{
		Ready: s.loaded, Configured: complete, Provider: in.Provider,
		Effort: in.Effort, Instructions: in.Instructions,
		Saved: map[string]gui.AssistantSaved{},
	}
	for _, p := range assistant.Providers {
		at := s.set.Providers[p.ID]
		if s.keys[p.ID] != "" || at != (assistantProvider{}) {
			st.Saved[p.ID] = gui.AssistantSaved{HasKey: s.keys[p.ID] != "", Model: at.Model, BaseURL: at.BaseURL}
		}
	}
	return st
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

// Configure saves the form and makes its provider the one in use: the key,
// when one is given, in the Keychain, the rest in the data folder.
func (s *Assistant) Configure(in gui.AssistantSetup) (gui.AssistantStatus, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, _, err := s.config(in)
	if err != nil {
		return gui.AssistantStatus{}, err
	}
	p, _ := assistant.ProviderByID(in.Provider)
	if err := missing(p, cfg, true); err != nil {
		return gui.AssistantStatus{}, err
	}
	at := assistantProvider{Model: cfg.Model, BaseURL: cfg.BaseURL}
	if at.BaseURL == p.BaseURL {
		at.BaseURL = ""
	}
	if p.Protocol == assistant.Claude && at.Model == assistant.DefaultModel {
		at.Model = ""
	}
	set := assistantSettings{Provider: p.ID, Effort: cfg.Effort, Instructions: cfg.Instructions, Providers: map[string]assistantProvider{}}
	for id, was := range s.set.Providers {
		set.Providers[id] = was
	}
	set.Providers[p.ID] = at
	if key := strings.TrimSpace(in.APIKey); key != "" {
		if err := secrets.Set(assistantKeyName(p.ID), []byte(key)); err != nil {
			return gui.AssistantStatus{}, fmt.Errorf("保存密钥到钥匙串失败：%w", err)
		}
		s.keys[p.ID] = key
	}
	data, _ := json.Marshal(set)
	if err := os.WriteFile(assistantSettingsPath(), data, 0o600); err != nil {
		return gui.AssistantStatus{}, err
	}
	s.set = set
	return s.status(), nil
}

// RemoveKey deletes a provider's key from the Keychain; its model and
// address stay.
func (s *Assistant) RemoveKey(provider string) (gui.AssistantStatus, error) {
	s.load.Do(s.read)
	p, ok := assistant.ProviderByID(provider)
	if !ok {
		return gui.AssistantStatus{}, fmt.Errorf("没有这个服务商：%s", provider)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := secrets.Delete(assistantKeyName(p.ID)); err != nil && s.keys[p.ID] != "" {
		return gui.AssistantStatus{}, fmt.Errorf("从钥匙串删除密钥失败：%w", err)
	}
	delete(s.keys, p.ID)
	return s.status(), nil
}

// client is the loop for the form in, saved or not, with the assistant's
// tools; question says it is to ask the model and not only its service,
// and given is what the person wrote for it (see assistantTools).
func (s *Assistant) client(in gui.AssistantSetup, question bool, given string) (*assistant.Client, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, _, err := s.config(in)
	if err != nil {
		return nil, err
	}
	p, _ := assistant.ProviderByID(in.Provider)
	if err := missing(p, cfg, question); err != nil {
		return nil, err
	}
	return assistant.New(cfg, assistantTools{notebookTools: s.notebook(), pages: s.Pages, given: given}), nil
}

// asker is the saved model service as work that is no conversation asks
// it (the mail's sort, internal/mailsort): one question a request, under
// the caller's system prompt, with no tools and without the person's
// instructions for the assistant's answers. model, when not "", is asked
// in place of the saved one. It is an *assistant.Error (Unset) until a
// service is set up.
func (s *Assistant) asker(model string) (mailsort.Asker, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	defer s.mu.Unlock()
	in := s.saved()
	if model = strings.TrimSpace(model); model != "" {
		in.Model = model
	}
	cfg, complete, err := s.config(in)
	if err != nil {
		return nil, err
	}
	if !complete {
		return nil, &assistant.Error{Reason: assistant.Unset}
	}
	cfg.Instructions = ""
	// Sorting takes little thought; a Chat service keeps the effort the
	// settings name, which it may not take another for.
	if cfg.Protocol == assistant.Claude {
		cfg.Effort = "low"
	}
	return func(ctx context.Context, system, ask string) (string, error) {
		c := cfg
		c.System = system
		return assistant.New(c, assistant.NoTools{}).Complete(ctx, ask)
	}, nil
}

// Check asks the form's model for one word, with the request a question
// sends.
func (s *Assistant) Check(ctx context.Context, in gui.AssistantSetup) (assistant.Checked, error) {
	c, err := s.client(in, true, "")
	if err != nil {
		return assistant.Checked{}, err
	}
	return c.Check(ctx)
}

// Models lists what the form's service offers. A model need not be chosen
// yet: the list is what one is chosen from.
func (s *Assistant) Models(ctx context.Context, in gui.AssistantSetup) ([]string, error) {
	c, err := s.client(in, false, "")
	if err != nil {
		return nil, err
	}
	return c.Models(ctx)
}

// notebookTools are the notebook's tools (internal/mcptools) as the loop
// calls them: the ones MCP clients get. One that writes asks the person
// first, each time.
type notebookTools struct {
	srv *mcptools.Server
	// st is where a new note's folders come from.
	st *store.Store
}

func (n notebookTools) List() []assistant.Tool {
	infos := n.srv.Tools()
	out := make([]assistant.Tool, len(infos))
	for i, t := range infos {
		out[i] = assistant.Tool{Name: t.Name, Title: t.Title, Description: t.Description, InputSchema: t.InputSchema}
	}
	return out
}

func (n notebookTools) Call(_ context.Context, name string, input json.RawMessage, confirm func(assistant.Ask) assistant.Answer) (string, bool) {
	for _, t := range n.srv.Tools() {
		if t.Name != name || !t.Writes {
			continue
		}
		ask := assistant.Ask{Kind: assistant.Change, Detail: toolDetail(t.InputSchema, input)}
		if t.Removes {
			ask.Kind = assistant.Remove
		}
		if name == "create_note" {
			ask.Choice = n.folderChoice(input)
		}
		answer := confirm(ask)
		if !answer.Yes {
			return "用户没有允许这次修改，笔记本没有变化。不要重试，告诉用户没有改动。", true
		}
		if ask.Choice != nil {
			input = inFolder(input, answer.Picked)
		}
	}
	return n.srv.Call(name, input)
}

// noFolder is what the app calls a note in no folder.
const noFolder = "未归档"

// folderChoice is where a new note may go: no folder, or one of the
// notebook's. The person picks with their yes, starting from the folder the
// call names; nil in a notebook without folders.
func (n notebookTools) folderChoice(input json.RawMessage) *assistant.Choice {
	if n.st == nil {
		return nil
	}
	tree, err := n.st.ListFolders()
	if err != nil || len(tree.Flat) == 0 {
		return nil
	}
	var in struct {
		FolderID string `json:"folder_id"`
	}
	_ = json.Unmarshal(input, &in)
	choice := &assistant.Choice{Label: "文件夹", Options: []assistant.Option{{Value: "", Label: noFolder}}}
	for _, f := range tree.Flat {
		choice.Options = append(choice.Options, assistant.Option{Value: f.ID, Label: f.Name, Depth: f.Depth})
		if f.ID == in.FolderID {
			choice.Picked, choice.Named = f.ID, true
		}
	}
	return choice
}

// inFolder is a create_note call's input with the folder the person picked,
// "" for none.
func inFolder(input json.RawMessage, folder string) json.RawMessage {
	args := map[string]json.RawMessage{}
	if json.Unmarshal(input, &args) != nil {
		return input
	}
	delete(args, "folder_id")
	if folder != "" {
		args["folder_id"], _ = json.Marshal(folder)
	}
	out, err := json.Marshal(args)
	if err != nil {
		return input
	}
	return out
}

// toolDetail is what a call would write, for the person to read before
// they allow it: a line for each argument, named as the tool's schema
// describes it (标题：…). An id says nothing to a person and is left out:
// the panel names what the call is about.
func toolDetail(schema, input json.RawMessage) string {
	var described struct {
		Properties map[string]struct {
			Description string `json:"description"`
		} `json:"properties"`
	}
	_ = json.Unmarshal(schema, &described)
	// The arguments in the order the model gave them.
	dec := json.NewDecoder(bytes.NewReader(input))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	var lines []string
	for dec.More() {
		tok, err := dec.Token()
		key, _ := tok.(string)
		var raw json.RawMessage
		if err != nil || dec.Decode(&raw) != nil {
			break
		}
		if key == "id" || strings.HasSuffix(key, "_id") || string(raw) == "null" {
			continue
		}
		label := described.Properties[key].Description
		if i := strings.IndexAny(label, "（，；：,(;:"); i > 0 {
			label = label[:i]
		}
		if label == "" {
			label = key
		}
		value := string(raw)
		var text string
		if json.Unmarshal(raw, &text) == nil {
			value = text
		}
		lines = append(lines, label+"："+value)
	}
	return strings.Join(lines, "\n")
}

// open is the document as the model reads it, what get_note or get_journal
// answers; "" when it cannot be read.
func (n notebookTools) open(doc gui.AssistantDoc) string {
	name, args := "get_note", map[string]string{"id": doc.ID}
	if doc.Kind == "journal" {
		name, args = "get_journal", map[string]string{"date": doc.Date}
	}
	input, _ := json.Marshal(args)
	text, isError := n.srv.Call(name, input)
	if isError {
		return ""
	}
	return text
}

// Ask runs one turn about doc with the settings as they are now.
func (s *Assistant) Ask(ctx context.Context, doc gui.AssistantDoc, thread assistant.Thread, ask string, emit func(assistant.Event), confirm func(ctx context.Context, id string, ask assistant.Ask) assistant.Answer) (assistant.Thread, assistant.Outcome, error) {
	s.load.Do(s.read)
	s.mu.Lock()
	in := s.saved()
	s.mu.Unlock()
	s.mu.Lock()
	tools := s.notebook()
	s.mu.Unlock()
	note := tools.open(doc)
	c, err := s.client(in, true, ask+"\n"+note)
	if err != nil {
		return thread, 0, &assistant.Error{Reason: assistant.Unset}
	}
	return c.Run(ctx, assistant.Turn{
		Thread:  thread,
		Note:    note,
		Today:   store.Today(),
		Ask:     ask,
		Confirm: confirm,
	}, emit)
}

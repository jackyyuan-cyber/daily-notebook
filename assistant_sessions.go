package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"daily-notebook/gui"
)

// The assistant's conversations, kept on this Mac: a file each in the data
// folder's assistant-sessions, named by the conversation's id. They are not
// in the database, so they never sync: a conversation holds what the model
// read of the notebook and of the web, and stays where it was had.

func sessionsDir() string { return filepath.Join(currentEnv.DataDir, "assistant-sessions") }

// sessionID is what an id may be: it names a file.
var sessionID = regexp.MustCompile(`^[0-9a-z][0-9a-z-]{7,63}$`)

// Sessions reads every conversation kept, in no order. A file that does
// not read as one is skipped.
func (s *Assistant) Sessions() ([]gui.AssistantSession, error) {
	s.sessions.Lock()
	defer s.sessions.Unlock()
	entries, err := os.ReadDir(sessionsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []gui.AssistantSession
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !sessionID.MatchString(id) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(sessionsDir(), e.Name()))
		if err != nil {
			continue
		}
		var one gui.AssistantSession
		if json.Unmarshal(data, &one) != nil || one.ID != id {
			continue
		}
		out = append(out, one)
	}
	return out, nil
}

// SaveSession writes a conversation, in place of what was kept under its
// id. Saves of one conversation may arrive out of order: an older one than
// what is kept is dropped.
func (s *Assistant) SaveSession(in gui.AssistantSession) error {
	if !sessionID.MatchString(in.ID) {
		return fmt.Errorf("not a conversation's id: %q", in.ID)
	}
	s.sessions.Lock()
	defer s.sessions.Unlock()
	if s.sessionAt == nil {
		s.sessionAt = map[string]int64{}
	}
	if in.Updated < s.sessionAt[in.ID] {
		return nil
	}
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(sessionsDir(), 0o700); err != nil {
		return err
	}
	path := filepath.Join(sessionsDir(), in.ID+".json")
	if err := os.WriteFile(path+".tmp", data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	s.sessionAt[in.ID] = in.Updated
	return nil
}

// DeleteSessions removes conversations; one that is not there is removed.
func (s *Assistant) DeleteSessions(ids []string) error {
	s.sessions.Lock()
	defer s.sessions.Unlock()
	var failed error
	for _, id := range ids {
		if !sessionID.MatchString(id) {
			continue
		}
		if err := os.Remove(filepath.Join(sessionsDir(), id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
			failed = err
		}
		// A save still on its way must not bring it back.
		if s.sessionAt == nil {
			s.sessionAt = map[string]int64{}
		}
		s.sessionAt[id] = 1<<63 - 1
	}
	return failed
}

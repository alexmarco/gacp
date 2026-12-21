package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// State is what the client last saw of the hub. gacp status shows it when
// the hub cannot be reached.
type State struct {
	// LastSync is when a sync last completed against the hub.
	LastSync string `json:"last_sync,omitempty"`
	// ObservedAt is when Heads was read from the hub.
	ObservedAt string `json:"observed_at,omitempty"`
	// Heads is the hub's refs/heads/gacp/* listing at ObservedAt.
	Heads map[string]string `json:"heads,omitempty"`
}

// State returns the saved state, empty if there is none.
func (s *Store) State() (State, error) {
	var state State
	data, err := os.ReadFile(s.path("state.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, fmt.Errorf("reading state.json: %w", err)
	}
	return state, nil
}

// SaveState persists the state atomically.
func (s *Store) SaveState(state State) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path("state.json"), append(data, '\n'))
}

// ScanInbox reads the inbox without stopping at damaged entries. Valid
// entries are ordered by id; damaged ones are listed by file name without
// the extension: unreadable files, files that are not JSON, entries whose id
// does not match their file name and entries whose message cannot be decoded.
func (s *Store) ScanInbox() (valid []InboxEntry, damaged []string, err error) {
	files, err := filepath.Glob(s.path("inbox", "*.json"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		data, err := os.ReadFile(file)
		if err != nil {
			damaged = append(damaged, name)
			continue
		}
		var entry InboxEntry
		if json.Unmarshal(data, &entry) != nil || entry.ID != name {
			damaged = append(damaged, name)
			continue
		}
		if _, err := entry.Decoded(); err != nil {
			damaged = append(damaged, name)
			continue
		}
		valid = append(valid, entry)
	}
	return valid, damaged, nil
}

// RemoveInboxEntry deletes an inbox file by name, without the extension.
func (s *Store) RemoveInboxEntry(name string) error {
	if strings.ContainsAny(name, `/\`) || name == "" {
		return fmt.Errorf("invalid inbox entry name %q", name)
	}
	if err := os.Remove(s.path("inbox", name+".json")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ForgetSeen removes ids from the seen registry so a sync delivers them
// again. The registry is rewritten atomically.
func (s *Store) ForgetSeen(ids ...string) error {
	if s.seen == nil {
		if err := s.loadSeen(); err != nil {
			return err
		}
	}
	forget := map[string]bool{}
	for _, id := range ids {
		forget[id] = true
	}
	var kept []string
	for id := range s.seen {
		if !forget[id] {
			kept = append(kept, id)
		}
	}
	sort.Strings(kept)
	content := ""
	if len(kept) > 0 {
		content = strings.Join(kept, "\n") + "\n"
	}
	if err := writeFileAtomic(s.path("seen.log"), []byte(content)); err != nil {
		return err
	}
	for id := range forget {
		delete(s.seen, id)
	}
	return nil
}

// SeenIDs returns every id in the seen registry.
func (s *Store) SeenIDs() (map[string]bool, error) {
	if s.seen == nil {
		if err := s.loadSeen(); err != nil {
			return nil, err
		}
	}
	ids := make(map[string]bool, len(s.seen))
	for id := range s.seen {
		ids[id] = true
	}
	return ids, nil
}

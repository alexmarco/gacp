// Package store keeps the client's local state (spec section 7.1) in one
// directory: configuration, the bare copy of the hub, read cursors, the
// registry of seen message ids and the inbox.
package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// Config is the client configuration in config.json.
type Config struct {
	Hub    string `json:"hub"`
	Member string `json:"member"`
	// Epoch rotation thresholds (spec 6.5). Zero means the default.
	RotateAfterCommits int `json:"rotate_after_commits,omitempty"`
	RotateAfterDays    int `json:"rotate_after_days,omitempty"`
}

// Rotation thresholds, with the defaults of spec section 6.5.
func (c Config) Rotation() (commits int, age time.Duration) {
	commits, days := c.RotateAfterCommits, c.RotateAfterDays
	if commits <= 0 {
		commits = 1000
	}
	if days <= 0 {
		days = 30
	}
	return commits, time.Duration(days) * 24 * time.Hour
}

// Store is an open state directory.
type Store struct {
	Home   string
	Config Config
	Repo   *gitx.Repo
	seen   map[string]bool
}

// DefaultHome returns $GACP_HOME, or the platform state directory.
func DefaultHome() (string, error) {
	if home := os.Getenv("GACP_HOME"); home != "" {
		return home, nil
	}
	if state := os.Getenv("XDG_STATE_HOME"); state != "" {
		return filepath.Join(state, "gacp"), nil
	}
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, "gacp"), nil
		}
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "darwin" {
		return filepath.Join(userHome, "Library", "Application Support", "gacp"), nil
	}
	return filepath.Join(userHome, ".local", "state", "gacp"), nil
}

func (s *Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.Home}, parts...)...)
}

// Init creates a state directory for config. It fails if one already exists.
func Init(home string, config Config) (*Store, error) {
	if !protocol.ValidMember(config.Member) {
		return nil, protocol.Errorf(protocol.ErrInvalidMessage, "%q is not a valid member id", config.Member)
	}
	if _, err := os.Stat(filepath.Join(home, "config.json")); err == nil {
		return nil, protocol.Errorf(protocol.ErrInvalidMessage, "%s is already configured", home)
	}
	if err := os.MkdirAll(filepath.Join(home, "inbox"), 0o700); err != nil {
		return nil, err
	}
	if _, err := gitx.InitBare(filepath.Join(home, "hub.git"), config.Hub); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(home, "config.json"), append(data, '\n')); err != nil {
		return nil, err
	}
	return Open(home)
}

// Open loads an existing state directory.
func Open(home string) (*Store, error) {
	data, err := os.ReadFile(filepath.Join(home, "config.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, &protocol.Error{
			Code:    protocol.ErrNotConfigured,
			Message: fmt.Sprintf("no gacp client is configured in %s", home),
			Run:     "gacp join <hub-url>",
		}
	}
	if err != nil {
		return nil, err
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("reading %s: %w", filepath.Join(home, "config.json"), err)
	}
	return &Store{Home: home, Config: config, Repo: &gitx.Repo{Dir: filepath.Join(home, "hub.git")}}, nil
}

// Lock takes the state lock, waiting up to timeout. A lock older than
// staleAfter is considered left behind by a crashed process and broken.
func (s *Store) Lock(timeout, staleAfter time.Duration) (func(), error) {
	path := s.path("lock")
	deadline := time.Now().Add(timeout)
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(file, "pid %d at %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			file.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			_ = os.Remove(path)
			continue
		}
		if time.Now().After(deadline) {
			return nil, &protocol.Error{
				Code:      protocol.ErrLocked,
				Message:   fmt.Sprintf("another gacp process is using %s", s.Home),
				Run:       fmt.Sprintf("retry later, or delete %s if no gacp process is running", path),
				Retryable: true,
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Cursors returns the last processed commit of each stream (spec 8.2).
func (s *Store) Cursors() (map[string]string, error) {
	cursors := map[string]string{}
	data, err := os.ReadFile(s.path("cursors.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return cursors, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &cursors); err != nil {
		return nil, fmt.Errorf("reading cursors: %w", err)
	}
	return cursors, nil
}

// SaveCursors persists the cursors atomically.
func (s *Store) SaveCursors(cursors map[string]string) error {
	data, err := json.MarshalIndent(cursors, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path("cursors.json"), append(data, '\n'))
}

// Seen reports whether a message id was already delivered or published by
// this client.
func (s *Store) Seen(id string) (bool, error) {
	if s.seen == nil {
		if err := s.loadSeen(); err != nil {
			return false, err
		}
	}
	return s.seen[id], nil
}

func (s *Store) loadSeen() error {
	s.seen = map[string]bool{}
	file, err := os.Open(s.path("seen.log"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		// A line cut short by a crash is not a valid id and is ignored.
		if id := strings.TrimSpace(scanner.Text()); protocol.ValidMessageID(id) {
			s.seen[id] = true
		}
	}
	return scanner.Err()
}

// MarkSeen appends ids to the seen registry and flushes it to disk.
func (s *Store) MarkSeen(ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	if s.seen == nil {
		if err := s.loadSeen(); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(s.path("seen.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	// Start on a fresh line in case a previous write was cut short.
	if _, err := file.WriteString("\n" + strings.Join(ids, "\n") + "\n"); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	for _, id := range ids {
		s.seen[id] = true
	}
	return nil
}

// writeFileAtomic replaces path with data through a temporary file in the
// same directory, so readers never see a partial file.
func writeFileAtomic(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempPath := temp.Name()
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		os.Remove(tempPath)
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		os.Remove(tempPath)
		return err
	}
	if err := temp.Close(); err != nil {
		os.Remove(tempPath)
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		os.Remove(tempPath)
		return err
	}
	return nil
}

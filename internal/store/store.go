// Package store manages SQLite state and the path to the local Git hub copy.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	_ "modernc.org/sqlite"
)

const (
	databaseName      = "state.db"
	legacyConfig      = "config.json"
	legacyBackup      = "config.json.legacy"
	migrationDatabase = "state.db.migrating"
	schemaVersion     = 1
	lockTimeout       = 60 * time.Second
	staleLock         = 10 * time.Minute
)

type Config struct {
	Hub                string `json:"hub"`
	Member             string `json:"member"`
	RotateAfterCommits int    `json:"rotate_after_commits,omitempty"`
	RotateAfterDays    int    `json:"rotate_after_days,omitempty"`
}

// Rotation returns the configured thresholds or the defaults in spec 6.5.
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

type Store struct {
	Home   string
	Config Config
	Repo   *gitx.Repo
	db     *sql.DB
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

func notConfigured(home string) error {
	return &protocol.Error{
		Code:    protocol.ErrNotConfigured,
		Message: fmt.Sprintf("no gacp client is configured in %s", home),
		Run:     "gacp join <hub-url>",
	}
}

func migrationRequired(home string) error {
	return &protocol.Error{
		Code:    protocol.ErrMigrationRequired,
		Message: fmt.Sprintf("the legacy state in %s needs to be migrated to SQLite", home),
		Run:     "gacp migrate",
	}
}

func exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Init creates a new SQLite home and configures its Git repository.
func Init(home string, config Config) error {
	if !protocol.ValidMember(config.Member) {
		return protocol.Errorf(protocol.ErrInvalidMessage, "%q is not a valid member id", config.Member)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	unlock, err := Lock(home)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := Open(home)
	if err == nil {
		s.Close()
		return protocol.Errorf(protocol.ErrAlreadyConfigured, "%s is already configured", home)
	}
	var stateError *protocol.Error
	if !errors.As(err, &stateError) || stateError.Code != protocol.ErrNotConfigured {
		return err
	}
	if _, err := gitx.InitBare(filepath.Join(home, "hub.git"), config.Hub); err != nil {
		return err
	}
	return newDatabase(filepath.Join(home, databaseName), config, nil)
}

// Open opens an existing SQLite home. The caller must close the store.
func Open(home string) (*Store, error) {
	if old, err := exists(filepath.Join(home, legacyConfig)); err != nil {
		return nil, err
	} else if old {
		return nil, migrationRequired(home)
	}
	path := filepath.Join(home, databaseName)
	if found, err := exists(path); err != nil {
		return nil, err
	} else if !found {
		if legacy, err := exists(filepath.Join(home, legacyBackup)); err != nil {
			return nil, err
		} else if legacy {
			return nil, migrationRequired(home)
		}
		return nil, notConfigured(home)
	}
	s, err := openDatabase(path)
	if err != nil {
		return nil, err
	}
	s.Repo = &gitx.Repo{Dir: filepath.Join(home, "hub.git")}
	return s, nil
}

func openDatabase(path string) (*Store, error) {
	db, err := connect(path)
	if err != nil {
		return nil, err
	}
	var version int
	var data []byte
	var config Config
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err == nil {
		if version != schemaVersion {
			err = fmt.Errorf("unsupported SQLite state schema %d", version)
		} else if err = db.QueryRow("SELECT value FROM settings WHERE key = 'config'").Scan(&data); err == nil {
			err = json.Unmarshal(data, &config)
		}
	}
	if err == nil && (!protocol.ValidMember(config.Member) || config.Hub == "") {
		err = fmt.Errorf("invalid client configuration")
	}
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return &Store{Home: filepath.Dir(path), Config: config, db: db}, nil
}

func connect(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	slash := filepath.ToSlash(absolute)
	if runtime.GOOS == "windows" && !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	uri := url.URL{Scheme: "file", Path: slash, RawQuery: "mode=rw&_pragma=busy_timeout(5000)&_pragma=synchronous(FULL)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func (s *Store) Close() { _ = s.db.Close() }

func (s *Store) transact(run func(*sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Lock serializes operations across SQLite and Git using the legacy lock path.
func Lock(home string) (func(), error) {
	path := filepath.Join(home, "lock")
	deadline := time.Now().Add(lockTimeout)
	for {
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			fmt.Fprintf(file, "pid %d at %s\n", os.Getpid(), time.Now().UTC().Format(time.RFC3339))
			file.Close()
			return func() { _ = os.Remove(path) }, nil
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, notConfigured(home)
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if info, statErr := os.Stat(path); statErr == nil && time.Since(info.ModTime()) > staleLock {
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
			continue
		}
		if time.Now().After(deadline) {
			return nil, &protocol.Error{
				Code:      protocol.ErrLocked,
				Message:   fmt.Sprintf("another gacp process is using %s", home),
				Run:       fmt.Sprintf("retry later, or delete %s if no gacp process is running", path),
				Retryable: true,
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

const schema = `
CREATE TABLE settings (key TEXT PRIMARY KEY, value BLOB NOT NULL) STRICT;
CREATE TABLE cursors (ref TEXT PRIMARY KEY, commit_id TEXT NOT NULL) STRICT;
CREATE TABLE seen (id TEXT PRIMARY KEY) STRICT;
CREATE TABLE inbox (
	id TEXT PRIMARY KEY,
	status TEXT NOT NULL CHECK (status IN ('received', 'accepted', 'processed')),
	pending TEXT NOT NULL CHECK (pending IN ('', 'received', 'accepted', 'processed')),
	message BLOB NOT NULL,
	stream TEXT NOT NULL,
	commit_id TEXT NOT NULL,
	delivered_at TEXT NOT NULL,
	acks BLOB,
	prepared BLOB,
	legacy_pending INTEGER NOT NULL CHECK (legacy_pending IN (0, 1))
) STRICT;
CREATE INDEX inbox_pending ON inbox(id) WHERE pending != '';
CREATE INDEX inbox_unprocessed ON inbox(id) WHERE status != 'processed';
CREATE INDEX inbox_received ON inbox(id) WHERE status = 'received';
`

// newDatabase publishes a fully committed database under its final name.
func newDatabase(path string, config Config, importLegacy func(*sql.Tx) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".state-*.db")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	if err := file.Close(); err != nil {
		return err
	}
	db, err := connect(temp)
	if err != nil {
		return err
	}
	s := &Store{db: db}
	defer s.Close()
	data, err := json.Marshal(config)
	if err != nil {
		return err
	}
	if err := s.transact(func(tx *sql.Tx) error {
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO settings (key, value) VALUES ('config', ?)", data); err != nil {
			return err
		}
		if importLegacy != nil {
			if err := importLegacy(tx); err != nil {
				return err
			}
		}
		_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion))
		return err
	}); err != nil {
		return err
	}
	var check string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&check); err != nil {
		return err
	}
	if check != "ok" {
		return fmt.Errorf("checking new SQLite state: %s", check)
	}
	if err := db.Close(); err != nil {
		return err
	}
	return os.Rename(temp, path)
}

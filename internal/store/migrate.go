package store

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexmarco/gacp/internal/protocol"
)

// Migrate imports a legacy home while preserving the original files and Git repository.
func Migrate(home string) (bool, error) {
	return migrate(home, nil)
}

func migrate(home string, beforeActivation func() error) (bool, error) {
	unlock, err := Lock(home)
	if err != nil {
		return false, err
	}
	defer unlock()
	configPath := filepath.Join(home, legacyConfig)
	backupPath := filepath.Join(home, legacyBackup)
	stagedPath := filepath.Join(home, migrationDatabase)
	databasePath := filepath.Join(home, databaseName)
	data, err := os.ReadFile(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		s, err := Open(home)
		if err == nil {
			s.Close()
			return false, nil
		}
		var stateError *protocol.Error
		if !errors.As(err, &stateError) || stateError.Code != protocol.ErrMigrationRequired {
			return false, err
		}
		return activateMigration(stagedPath, databasePath)
	}
	if err != nil {
		return false, err
	}
	if found, err := exists(databasePath); err != nil {
		return false, err
	} else if found {
		return false, fmt.Errorf("both %s and %s exist; cannot replace an existing database", configPath, databasePath)
	}
	if found, err := exists(backupPath); err != nil {
		return false, err
	} else if found {
		return false, fmt.Errorf("both %s and %s exist; cannot determine which state to migrate", configPath, backupPath)
	}
	var config Config
	if err := json.Unmarshal(data, &config); err != nil {
		return false, fmt.Errorf("reading %s: %w", configPath, err)
	}
	if !protocol.ValidMember(config.Member) || config.Hub == "" {
		return false, fmt.Errorf("invalid client configuration in %s", configPath)
	}
	if _, err := os.Stat(filepath.Join(home, "hub.git", "HEAD")); err != nil {
		return false, fmt.Errorf("checking the local Git repository: %w", err)
	}
	if err := newDatabase(stagedPath, config, func(tx *sql.Tx) error { return importLegacy(tx, home) }); err != nil {
		return false, err
	}
	// Stage and validate the database before retiring the legacy config.
	if beforeActivation != nil {
		if err := beforeActivation(); err != nil {
			return false, err
		}
	}
	if err := os.Rename(configPath, backupPath); err != nil {
		return false, fmt.Errorf("preserving the legacy config: %w", err)
	}
	return activateMigration(stagedPath, databasePath)
}

// A retry after retiring config.json promotes the already validated stage.
func activateMigration(stagedPath, databasePath string) (bool, error) {
	s, err := openDatabase(stagedPath)
	if err != nil {
		return false, err
	}
	s.Close()
	if err := os.Rename(stagedPath, databasePath); err != nil {
		return false, fmt.Errorf("activating SQLite state: %w", err)
	}
	return true, nil
}

func importLegacy(tx *sql.Tx, home string) error {
	var cursors map[string]string
	if err := readLegacyJSON(filepath.Join(home, "cursors.json"), &cursors); err != nil {
		return err
	}
	if err := insertCursors(tx, cursors); err != nil {
		return err
	}
	var observation json.RawMessage
	if err := readLegacyJSON(filepath.Join(home, "state.json"), &observation); err != nil {
		return err
	}
	if observation != nil {
		data := []byte(observation)
		var state State
		if err := json.Unmarshal(data, &state); err != nil {
			return fmt.Errorf("reading state.json: %w", err)
		}
		if _, err := tx.Exec("INSERT INTO settings (key, value) VALUES ('observation', ?)", data); err != nil {
			return err
		}
	}
	if err := importSeen(tx, filepath.Join(home, "seen.log")); err != nil {
		return err
	}
	inbox := filepath.Join(home, "inbox")
	files, err := os.ReadDir(inbox)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	const batchSize = 100
	entries := make([]InboxEntry, 0, batchSize)
	ids := make([]string, 0, batchSize)
	flush := func() error {
		if err := saveInboxEntries(tx, entries); err != nil {
			return err
		}
		if err := markSeen(tx, ids); err != nil {
			return err
		}
		entries, ids = entries[:0], ids[:0]
		return nil
	}
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok {
			continue
		}
		path := filepath.Join(inbox, file.Name())
		var entry InboxEntry
		if err := readLegacyJSON(path, &entry); err != nil {
			return err
		}
		message, err := entry.Decoded()
		if err != nil || entry.ID != id || !protocol.ValidMessageID(id) || message.ID != id {
			return fmt.Errorf("invalid legacy inbox entry in %s", path)
		}
		entry.LegacyPending = entry.PendingAck != ""
		entries = append(entries, entry)
		ids = append(ids, id) // The legacy writer could stop before appending to seen.log.
		if len(entries) == batchSize {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

func importSeen(tx *sql.Tx, path string) error {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer file.Close()
	stmt, err := tx.Prepare("INSERT INTO seen (id) VALUES (?) ON CONFLICT(id) DO NOTHING")
	if err != nil {
		return err
	}
	defer stmt.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		// The legacy seen log could end in a truncated line.
		if id := strings.TrimSpace(scanner.Text()); protocol.ValidMessageID(id) {
			if _, err := stmt.Exec(id); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func readLegacyJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	return nil
}

package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// State is what the client last saw of the hub.
type State struct {
	LastSync   string            `json:"last_sync,omitempty"`
	ObservedAt string            `json:"observed_at,omitempty"`
	Heads      map[string]string `json:"heads,omitempty"`
}

func (s *Store) State() (State, error) {
	var state State
	var data []byte
	err := s.db.QueryRow("SELECT value FROM settings WHERE key = 'observation'").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	err = json.Unmarshal(data, &state)
	return state, err
}

func (s *Store) SaveState(state State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`
INSERT INTO settings (key, value) VALUES ('observation', ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value
`, data)
	return err
}

func (s *Store) Cursors() (map[string]string, error) {
	rows, err := s.db.Query("SELECT ref, commit_id FROM cursors")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cursors := map[string]string{}
	for rows.Next() {
		var ref, commit string
		if err := rows.Scan(&ref, &commit); err != nil {
			return nil, err
		}
		cursors[ref] = commit
	}
	return cursors, rows.Err()
}

func (s *Store) SaveCursors(cursors map[string]string) error {
	return s.transact(func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM cursors"); err != nil {
			return err
		}
		return insertCursors(tx, cursors)
	})
}

func insertCursors(tx *sql.Tx, cursors map[string]string) error {
	stmt, err := tx.Prepare("INSERT INTO cursors (ref, commit_id) VALUES (?, ?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for ref, commit := range cursors {
		if _, err := stmt.Exec(ref, commit); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Seen(id string) (bool, error) {
	var seen bool
	err := s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM seen WHERE id = ?)", id).Scan(&seen)
	return seen, err
}

func (s *Store) MarkSeen(ids ...string) error {
	if len(ids) == 0 {
		return nil
	}
	return s.transact(func(tx *sql.Tx) error { return markSeen(tx, ids) })
}

func markSeen(tx *sql.Tx, ids []string) error {
	stmt, err := tx.Prepare("INSERT INTO seen (id) VALUES (?) ON CONFLICT(id) DO NOTHING")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.Exec(id); err != nil {
			return err
		}
	}
	return nil
}

// InboxProblems detects missing deduplication records and unreadable payloads.
func (s *Store) InboxProblems() (unseen, damaged []string, err error) {
	rows, err := s.db.Query(`
SELECT inbox.id, seen.id IS NULL,
       CASE WHEN json_valid(CAST(message AS TEXT)) THEN
            json_extract(CAST(message AS TEXT),'$.id') IS NOT inbox.id
       ELSE 1 END AS damaged
FROM inbox LEFT JOIN seen ON seen.id = inbox.id
WHERE seen.id IS NULL OR damaged
ORDER BY inbox.id
`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var missing, invalid bool
		if err := rows.Scan(&id, &missing, &invalid); err != nil {
			return nil, nil, err
		}
		if invalid {
			damaged = append(damaged, id)
		} else if missing {
			unseen = append(unseen, id)
		}
	}
	return unseen, damaged, rows.Err()
}

// RepairInbox marks intact entries as seen and resets cursors to recover damaged
// entries. A damaged entry with a durable acknowledgement needs manual recovery.
func (s *Store) RepairInbox(unseen, damaged []string) error {
	return s.transact(func(tx *sql.Tx) error {
		if err := markSeen(tx, unseen); err != nil {
			return err
		}
		for _, id := range damaged {
			result, err := tx.Exec("DELETE FROM inbox WHERE id = ? AND pending = ''", id)
			if err != nil {
				return err
			}
			count, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if count == 0 {
				return fmt.Errorf("cannot rebuild inbox entry %s with a pending acknowledgement; restore a backup of state.db", id)
			}
			if _, err := tx.Exec("DELETE FROM seen WHERE id = ?", id); err != nil {
				return err
			}
		}
		if len(damaged) > 0 {
			_, err := tx.Exec("DELETE FROM cursors")
			return err
		}
		return nil
	})
}

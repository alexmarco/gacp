package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/alexmarco/gacp/internal/protocol"
)

// InboxEntry is a delivered message and its local processing state.
type InboxEntry struct {
	ID          string            `json:"id"`
	Message     json.RawMessage   `json:"message"`
	Stream      string            `json:"stream"`
	Commit      string            `json:"commit"`
	DeliveredAt time.Time         `json:"delivered_at"`
	Status      string            `json:"status"`
	PendingAck  string            `json:"pending_ack,omitempty"`
	Acks        map[string]string `json:"acks,omitempty"`

	// PreparedAck retains the exact protocol bytes for retries across the Git boundary.
	PreparedAck   []byte `json:"-"`
	LegacyPending bool   `json:"-"`
}

func (e InboxEntry) Decoded() (protocol.Message, error) {
	var message protocol.Message
	err := json.Unmarshal(e.Message, &message)
	return message, err
}

func (s *Store) HasInboxEntry(id string) bool {
	var found bool
	return s.db.QueryRow("SELECT EXISTS (SELECT 1 FROM inbox WHERE id = ?)", id).Scan(&found) == nil && found
}

func scanInboxEntry(scan func(...any) error) (InboxEntry, error) {
	var entry InboxEntry
	var message, acks []byte
	var deliveredAt string
	if err := scan(&entry.ID, &message, &entry.Stream, &entry.Commit, &deliveredAt,
		&entry.Status, &entry.PendingAck, &acks, &entry.PreparedAck, &entry.LegacyPending); err != nil {
		return entry, err
	}
	if err := entry.DeliveredAt.UnmarshalText([]byte(deliveredAt)); err != nil {
		return entry, err
	}
	if acks != nil {
		if err := json.Unmarshal(acks, &entry.Acks); err != nil {
			return entry, err
		}
	}
	entry.Message = message
	return entry, nil
}

const selectInbox = "SELECT id, message, stream, commit_id, delivered_at, status, pending, acks, prepared, legacy_pending FROM inbox"

func (s *Store) InboxEntry(id string) (InboxEntry, error) {
	if !protocol.ValidMessageID(id) {
		return InboxEntry{}, protocol.Errorf(protocol.ErrInvalidMessage, "%q is not a message id", id)
	}
	entry, err := scanInboxEntry(s.db.QueryRow(selectInbox+" WHERE id = ?", id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return entry, &protocol.Error{
			Code:    protocol.ErrNotFound,
			Message: fmt.Sprintf("message %s is not in the inbox", id),
			Run:     "gacp inbox list --all",
		}
	}
	return entry, err
}

func (s *Store) Inbox() ([]InboxEntry, error) { return s.inboxEntries("") }

func (s *Store) UnprocessedInbox() ([]InboxEntry, error) {
	return s.inboxEntries(" WHERE status != 'processed'")
}

func (s *Store) PendingAcks() ([]InboxEntry, error) {
	return s.inboxEntries(" WHERE pending != ''")
}

func (s *Store) inboxEntries(filter string) ([]InboxEntry, error) {
	rows, err := s.db.Query(selectInbox + filter + " ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []InboxEntry
	for rows.Next() {
		entry, err := scanInboxEntry(rows.Scan)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

func (s *Store) InboxCounts() (unread, pending int, err error) {
	err = s.db.QueryRow(`
SELECT (SELECT count(*) FROM inbox WHERE status = 'received'),
       (SELECT count(*) FROM inbox WHERE pending != '')
`).Scan(&unread, &pending)
	return
}

func (s *Store) SaveInboxEntry(entry InboxEntry) error {
	return s.SaveInboxEntries([]InboxEntry{entry})
}

func (s *Store) SaveInboxEntries(entries []InboxEntry) error {
	if len(entries) == 0 {
		return nil
	}
	return s.transact(func(tx *sql.Tx) error { return saveInboxEntries(tx, entries) })
}

func saveInboxEntries(tx *sql.Tx, entries []InboxEntry) error {
	stmt, err := tx.Prepare(`
INSERT INTO inbox (id, message, stream, commit_id, delivered_at, status, pending, acks, prepared, legacy_pending)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET message = excluded.message, stream = excluded.stream,
commit_id = excluded.commit_id, delivered_at = excluded.delivered_at, status = excluded.status,
pending = excluded.pending, acks = excluded.acks, prepared = excluded.prepared,
legacy_pending = excluded.legacy_pending
`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, entry := range entries {
		if !protocol.ValidMessageID(entry.ID) {
			return fmt.Errorf("invalid inbox id %q", entry.ID)
		}
		var acks []byte
		if len(entry.Acks) > 0 {
			acks, err = json.Marshal(entry.Acks)
			if err != nil {
				return err
			}
		}
		deliveredAt, err := entry.DeliveredAt.MarshalText()
		if err != nil {
			return err
		}
		if _, err := stmt.Exec(entry.ID, []byte(entry.Message), entry.Stream, entry.Commit, string(deliveredAt),
			entry.Status, entry.PendingAck, acks, entry.PreparedAck, entry.LegacyPending); err != nil {
			return err
		}
	}
	return nil
}

// ReceiveBatch commits all delivered entries, deduplication and the cursor together.
func (s *Store) ReceiveBatch(ref, commit string, entries []InboxEntry) error {
	return s.transact(func(tx *sql.Tx) error {
		if len(entries) > 0 {
			if err := saveInboxEntries(tx, entries); err != nil {
				return err
			}
			ids := make([]string, 0, len(entries))
			for _, entry := range entries {
				ids = append(ids, entry.ID)
			}
			if err := markSeen(tx, ids); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`
INSERT INTO cursors (ref, commit_id) VALUES (?, ?)
ON CONFLICT(ref) DO UPDATE SET commit_id = excluded.commit_id
`, ref, commit)
		return err
	})
}

// StatusRank orders processing states; unknown states rank lowest.
func StatusRank(status string) int {
	for index, candidate := range protocol.AckStatuses {
		if status == candidate {
			return index
		}
	}
	return -1
}

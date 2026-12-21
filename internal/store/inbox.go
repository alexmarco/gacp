package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/alexmarco/gacp/internal/protocol"
)

// InboxEntry is a delivered message and its local processing state.
type InboxEntry struct {
	ID          string          `json:"id"`
	Message     json.RawMessage `json:"message"`
	Stream      string          `json:"stream"`
	Commit      string          `json:"commit"`
	DeliveredAt time.Time       `json:"delivered_at"`
	// Status is the local processing state: received, accepted or processed.
	Status string `json:"status"`
	// PendingAck is an ack status recorded but not yet published (spec 9.2).
	PendingAck string `json:"pending_ack,omitempty"`
	// Acks maps each published ack status to the id of its ack message.
	Acks map[string]string `json:"acks,omitempty"`
}

// Decoded parses the stored message.
func (e InboxEntry) Decoded() (protocol.Message, error) {
	var message protocol.Message
	err := json.Unmarshal(e.Message, &message)
	return message, err
}

func (s *Store) inboxPath(id string) string {
	return s.path("inbox", id+".json")
}

// HasInboxEntry reports whether a message is already in the inbox.
func (s *Store) HasInboxEntry(id string) bool {
	_, err := os.Stat(s.inboxPath(id))
	return err == nil
}

// SaveInboxEntry writes an inbox entry atomically.
func (s *Store) SaveInboxEntry(entry InboxEntry) error {
	if !protocol.ValidMessageID(entry.ID) {
		return fmt.Errorf("invalid inbox id %q", entry.ID)
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.inboxPath(entry.ID), append(data, '\n'))
}

// InboxEntry loads one entry.
func (s *Store) InboxEntry(id string) (InboxEntry, error) {
	if !protocol.ValidMessageID(id) {
		return InboxEntry{}, protocol.Errorf(protocol.ErrInvalidMessage, "%q is not a message id", id)
	}
	data, err := os.ReadFile(s.inboxPath(id))
	if errors.Is(err, fs.ErrNotExist) {
		return InboxEntry{}, &protocol.Error{
			Code:    protocol.ErrNotFound,
			Message: fmt.Sprintf("message %s is not in the inbox", id),
			Run:     "gacp inbox list --all",
		}
	}
	if err != nil {
		return InboxEntry{}, err
	}
	var entry InboxEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return InboxEntry{}, fmt.Errorf("reading inbox entry %s: %w", id, err)
	}
	return entry, nil
}

// Inbox lists all entries ordered by message id, which is time-ordered.
func (s *Store) Inbox() ([]InboxEntry, error) {
	files, err := filepath.Glob(s.path("inbox", "*.json"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	entries := make([]InboxEntry, 0, len(files))
	for _, file := range files {
		entry, err := s.InboxEntry(strings.TrimSuffix(filepath.Base(file), ".json"))
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// StatusRank orders processing states; unknown states rank lowest.
func StatusRank(status string) int {
	return slices.Index(protocol.AckStatuses, status)
}

package hub

import (
	"errors"
	"fmt"

	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// SendResult reports a published message.
type SendResult struct {
	ID string `json:"id"`
	// Published is false when the message is durable in the outbox but the
	// hub could not be reached; the next sync publishes it.
	Published bool `json:"published"`
	Pending   int  `json:"pending_batches"`
}

// Send publishes one message. Fields set by the client (id, from, dates) are
// filled in. A reply to a message in the inbox inherits its conversation and,
// if no recipient is given, is addressed to its sender.
func (c *Client) Send(message protocol.Message) (SendResult, error) {
	if message.ReplyTo != "" && c.Store.HasInboxEntry(message.ReplyTo) {
		entry, err := c.Store.InboxEntry(message.ReplyTo)
		if err != nil {
			return SendResult{}, err
		}
		original, err := entry.Decoded()
		if err != nil {
			return SendResult{}, err
		}
		if message.ConversationID == "" {
			message.ConversationID = original.Conversation()
		}
		if len(message.To) == 0 {
			message.To = []string{original.From}
		}
	}
	message = c.newMessage(message)
	pending, err := c.publish([]protocol.Message{message})
	if err != nil {
		var protocolError *protocol.Error
		if errors.As(err, &protocolError) && protocolError.Code == protocol.ErrPublishDenied {
			protocolError.Message = fmt.Sprintf("message %s is saved locally but %s", message.ID, protocolError.Message)
		}
		return SendResult{ID: message.ID, Pending: pending}, err
	}
	return SendResult{ID: message.ID, Published: pending == 0, Pending: pending}, nil
}

// SyncResult summarizes a synchronization.
type SyncResult struct {
	Delivered int       `json:"delivered"`
	Pending   int       `json:"pending_batches"`
	Warnings  []Warning `json:"warnings"`
}

// Sync publishes the outbox, including pending acks, then receives new
// messages and acknowledges those that ask for it. One ls-remote serves both
// publication and detection, so a sync without changes is a single network
// round trip. If the hub cannot be reached, messages already fetched are still
// delivered and the error is returned with the result.
func (c *Client) Sync() (SyncResult, error) {
	result := SyncResult{Warnings: []Warning{}}
	warn := func(code protocol.Code, format string, args ...any) {
		result.Warnings = append(result.Warnings, Warning{Code: code, Message: fmt.Sprintf(format, args...)})
	}

	if _, err := c.emitPendingAcks(); err != nil {
		return result, err
	}
	var offline error
	remote, err := c.repo.LsRemote(protocol.HeadsPrefix + "*")
	if err != nil {
		if !isRemoteError(err) {
			return result, err
		}
		offline = err
	}
	if offline == nil {
		if _, err := c.pushPending(remote); err != nil {
			if !isRemoteError(err) {
				return result, err
			}
			offline = err
		}
	}
	if offline == nil {
		if err := c.fetchUpdates(remote); err != nil {
			if !isRemoteError(err) {
				return result, err
			}
			offline = err
		}
	}

	delivered, err := c.receive(warn)
	result.Delivered = delivered
	if err != nil {
		return result, err
	}

	acks, err := c.emitPendingAcks()
	if err != nil {
		return result, err
	}
	if acks > 0 && offline == nil {
		if _, err := c.pushPending(remote); err != nil {
			if !isRemoteError(err) {
				return result, err
			}
			offline = err
		}
	}
	if result.Pending, err = c.countPending(); err != nil {
		return result, err
	}
	if message := c.hookWarning(); message != "" {
		warn(warningHook, "%s", message)
	}
	if remote != nil {
		if err := c.recordObservation(remote, offline == nil); err != nil {
			return result, err
		}
	}
	if offline != nil {
		return result, remoteUnavailable(offline)
	}
	return result, nil
}

// emitPendingAcks commits the acks recorded in the inbox but not yet
// published (spec 9.2) to the outbox. It returns how many it committed.
func (c *Client) emitPendingAcks() (int, error) {
	entries, err := c.Store.Inbox()
	if err != nil {
		return 0, err
	}
	var pending []store.InboxEntry
	var acks []protocol.Message
	for _, entry := range entries {
		if entry.PendingAck == "" {
			continue
		}
		original, err := entry.Decoded()
		if err != nil {
			return 0, err
		}
		acks = append(acks, c.newMessage(protocol.Message{
			To:             []string{original.From},
			Type:           protocol.TypeAck,
			ReplyTo:        original.ID,
			ConversationID: original.Conversation(),
			Status:         entry.PendingAck,
		}))
		pending = append(pending, entry)
	}
	for start := 0; start < len(acks); start += protocol.MaxBatchMessages {
		end := min(start+protocol.MaxBatchMessages, len(acks))
		if err := c.commitLocal(acks[start:end]); err != nil {
			return start, err
		}
		for index := start; index < end; index++ {
			entry := pending[index]
			if entry.Acks == nil {
				entry.Acks = map[string]string{}
			}
			entry.Acks[entry.PendingAck] = acks[index].ID
			entry.PendingAck = ""
			if err := c.Store.SaveInboxEntry(entry); err != nil {
				return index, err
			}
		}
	}
	return len(acks), nil
}

// AckResult reports the new state of an inbox message.
type AckResult struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	// AckID is the published ack message, if the sender asked for acks.
	AckID   string `json:"ack_id,omitempty"`
	Pending int    `json:"pending_batches"`
}

// Ack records the processing state of an inbox message. States only move
// forward. An ack message is published only if the sender asked for it with
// requires_ack (spec 9.2).
func (c *Client) Ack(id, status string) (AckResult, error) {
	if store.StatusRank(status) < 0 {
		return AckResult{}, protocol.Errorf(protocol.ErrInvalidMessage, "unknown status %q; use received, accepted or processed", status)
	}
	entry, err := c.Store.InboxEntry(id)
	if err != nil {
		return AckResult{}, err
	}
	original, err := entry.Decoded()
	if err != nil {
		return AckResult{}, err
	}
	if store.StatusRank(status) > store.StatusRank(entry.Status) {
		entry.Status = status
		if original.RequiresAck && entry.Acks[status] == "" {
			entry.PendingAck = status
		}
		if err := c.Store.SaveInboxEntry(entry); err != nil {
			return AckResult{}, err
		}
	}
	result := AckResult{ID: id, Status: entry.Status}
	if _, err := c.emitPendingAcks(); err != nil {
		return result, err
	}
	if entry, err = c.Store.InboxEntry(id); err != nil {
		return result, err
	}
	result.AckID = entry.Acks[status]
	result.Pending, err = c.pushPending(nil)
	if err != nil && isRemoteError(err) {
		err = nil
	}
	return result, err
}

// recordObservation saves the hub listing for gacp status, which shows it
// when the hub cannot be reached. synced marks a sync that completed.
func (c *Client) recordObservation(heads map[string]string, synced bool) error {
	state, err := c.Store.State()
	if err != nil {
		return err
	}
	now := protocol.Timestamp(c.now())
	state.Heads, state.ObservedAt = heads, now
	if synced {
		state.LastSync = now
	}
	return c.Store.SaveState(state)
}

package hub

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

type ackKey struct {
	replyTo, status, to, conversation string
}

type pendingAck struct {
	entry   store.InboxEntry
	key     ackKey
	message protocol.Message
}

// emitPendingAcks persists the exact acknowledgement before updating Git.
// On a retry, an acknowledgement already reachable in Git needs only finalization.
func (c *Client) emitPendingAcks() (int, error) {
	entries, err := c.Store.PendingAcks()
	if err != nil || len(entries) == 0 {
		return 0, err
	}
	pending := make([]pendingAck, 0, len(entries))
	prepared := map[string]int{}
	legacy := map[ackKey]int{}
	for i, entry := range entries {
		original, err := entry.Decoded()
		if err != nil {
			return 0, err
		}
		key := ackKey{entry.ID, entry.PendingAck, original.From, original.Conversation()}
		ack := pendingAck{entry: entry, key: key}
		switch {
		case len(entry.PreparedAck) != 0:
			ack.message, err = protocol.DecodeMessage(entry.PreparedAck)
			if err != nil {
				return 0, err
			}
			if !matchesAck(ack.message, c.member, key) {
				return 0, fmt.Errorf("prepared acknowledgement does not match inbox entry %s", entry.ID)
			}
			prepared[ack.message.ID] = i
		case entry.LegacyPending:
			legacy[key] = i
		}
		pending = append(pending, ack)
	}

	committed, err := c.findCommittedAcks(pending, prepared, legacy)
	if err != nil {
		return 0, err
	}
	var updates []store.InboxEntry
	var seen []string
	var toCommit []pendingAck
	for i, ack := range pending {
		if id := committed[i]; id != "" {
			ack.finish(id)
			seen = append(seen, id)
			updates = append(updates, ack.entry)
			continue
		}
		if len(ack.entry.PreparedAck) == 0 {
			ack.message = c.newMessage(protocol.Message{
				To:             []string{ack.key.to},
				Type:           protocol.TypeAck,
				ReplyTo:        ack.key.replyTo,
				ConversationID: ack.key.conversation,
				Status:         ack.key.status,
			})
			ack.entry.PreparedAck, err = ack.message.Encode()
			if err != nil {
				return 0, err
			}
			ack.entry.LegacyPending = false
			updates = append(updates, ack.entry)
		}
		toCommit = append(toCommit, ack)
	}
	if err := c.Store.MarkSeen(seen...); err != nil {
		return 0, err
	}
	if err := c.Store.SaveInboxEntries(updates); err != nil {
		return 0, err
	}

	count := len(committed)
	for start := 0; start < len(toCommit); start += protocol.MaxBatchMessages {
		batch := toCommit[start:min(start+protocol.MaxBatchMessages, len(toCommit))]
		messages := make(map[string][]byte, len(batch))
		for _, ack := range batch {
			messages[ack.message.ID] = ack.entry.PreparedAck
		}
		if testHookBeforeAckCommit != nil {
			if err := testHookBeforeAckCommit(); err != nil {
				return count, err
			}
		}
		if err := c.commitLocalBatch(messages); err != nil {
			return count, err
		}
		if testHookAfterLocalCommit != nil {
			if err := testHookAfterLocalCommit(); err != nil {
				return count, err
			}
		}
		finished := make([]store.InboxEntry, 0, len(batch))
		for _, ack := range batch {
			ack.finish(ack.message.ID)
			finished = append(finished, ack.entry)
		}
		if err := c.Store.SaveInboxEntries(finished); err != nil {
			return count, err
		}
		count += len(batch)
	}
	return count, nil
}

func (ack *pendingAck) finish(id string) {
	if ack.entry.Acks == nil {
		ack.entry.Acks = map[string]string{}
	}
	ack.entry.Acks[ack.entry.PendingAck] = id
	ack.entry.PendingAck = ""
	ack.entry.PreparedAck = nil
	ack.entry.LegacyPending = false
}

func matchesAck(message protocol.Message, member string, key ackKey) bool {
	return message.Type == protocol.TypeAck && message.From == member &&
		message.ReplyTo == key.replyTo && message.Status == key.status &&
		message.ConversationID == key.conversation && len(message.To) == 1 && message.To[0] == key.to
}

// findCommittedAcks checks the member's local and remote-tracking epochs only
// when recovering an interrupted publication or an imported pending acknowledgement.
func (c *Client) findCommittedAcks(pending []pendingAck, prepared map[string]int, legacy map[ackKey]int) (map[int]string, error) {
	found := map[int]string{}
	if len(prepared)+len(legacy) == 0 {
		return found, nil
	}
	epochs, err := c.ownEpochs()
	if err != nil {
		return nil, err
	}
	objects, err := c.objects()
	if err != nil {
		return nil, err
	}
	visited := map[string]bool{}
	for i := len(epochs) - 1; i >= 0; i-- {
		for _, head := range []string{epochs[i].local, epochs[i].tracking} {
			if head == "" || visited[head] {
				continue
			}
			commits, err := c.repo.FirstParentCommits("", head)
			if err != nil {
				return nil, err
			}
			for j := len(commits) - 1; j >= 0 && !visited[commits[j]]; j-- {
				visited[commits[j]] = true
				files, err := objects.ReadTree(commits[j] + ":messages")
				if err != nil {
					return nil, err
				}
				for _, file := range files {
					match := messageFile.FindStringSubmatch(file.Name)
					if match == nil || file.Mode != "100644" {
						continue
					}
					index, isPrepared := prepared[match[1]]
					if !isPrepared && len(legacy) == 0 {
						continue
					}
					data, err := objects.ReadBlob(file.ID, protocol.MaxMessageBytes)
					if errors.Is(err, gitx.ErrTooLarge) && !isPrepared {
						continue
					}
					if err != nil {
						return nil, err
					}
					if isPrepared {
						if !bytes.Equal(data, pending[index].entry.PreparedAck) {
							return nil, fmt.Errorf("outbox contains different bytes for acknowledgement %s", match[1])
						}
						found[index] = match[1]
						delete(prepared, match[1])
					} else if message, err := protocol.DecodeMessage(data); err == nil && message.ID == match[1] && len(message.To) == 1 {
						key := ackKey{message.ReplyTo, message.Status, message.To[0], message.ConversationID}
						if index, ok := legacy[key]; ok && matchesAck(message, c.member, key) {
							found[index] = message.ID
							delete(legacy, key)
						}
					}
					if len(prepared)+len(legacy) == 0 {
						return found, nil
					}
				}
			}
		}
	}
	return found, nil
}

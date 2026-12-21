package hub

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

var messageFile = regexp.MustCompile(`^([0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12})\.json$`)

// maxRegistryEntryBytes bounds registry files read from the hub.
const maxRegistryEntryBytes = 64 * 1024

// fetchUpdates completes detection (spec 8.1): given the ls-remote of
// refs/heads/gacp/*, it fetches with explicit refspecs only if a stream or the
// registry changed.
func (c *Client) fetchUpdates(remote map[string]string) error {
	tracking, err := c.refsUnder(trackingRoot)
	if err != nil {
		return err
	}
	changed := false
	registryExists := false
	for ref, id := range remote {
		if ref == protocol.RegistryRef {
			registryExists = true
		} else if !strings.HasPrefix(ref, protocol.MembersPrefix) {
			continue
		}
		if tracking[trackingRef(ref)] != id {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	refspecs := []string{"+" + protocol.MembersPrefix + "*:" + trackingMembers + "*"}
	if registryExists {
		refspecs = append(refspecs, "+"+protocol.RegistryRef+":"+trackingRegistry)
	}
	return c.fetch(refspecs...)
}

// readRegistry loads the registered members from the last fetched registry.
func (c *Client) readRegistry(warn func(protocol.Code, string, ...any)) (map[string]protocol.RegistryEntry, error) {
	members := map[string]protocol.RegistryEntry{}
	refs, err := c.refs()
	if err != nil || refs[trackingRegistry] == "" {
		return members, err
	}
	head := refs[trackingRegistry]
	objects, err := c.objects()
	if err != nil {
		return nil, err
	}
	entries, err := objects.ReadTree(head + ":members")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		member, isJSON := strings.CutSuffix(entry.Name, ".json")
		if !isJSON {
			continue
		}
		data, err := objects.ReadBlob(entry.ID, maxRegistryEntryBytes)
		if err != nil {
			warn(protocol.ErrInvalidMessage, "registry entry %s: %v", entry.Name, err)
			continue
		}
		registered, err := protocol.DecodeRegistryEntry(data)
		if err != nil {
			warn(protocol.ErrInvalidMessage, "registry entry %s: %v", entry.Name, err)
			continue
		}
		if registered.Member != member {
			warn(protocol.ErrInvalidMessage, "registry entry %s declares member %q", entry.Name, registered.Member)
			continue
		}
		members[member] = registered
	}
	return members, nil
}

// accepts applies the registry rules of spec 6.6 to a commit of a stream.
func (c *Client) accepts(entry protocol.RegistryEntry, epoch, commit string) (bool, error) {
	if entry.Status == "active" {
		return true, nil
	}
	if entry.RevokedAfter == nil {
		return false, nil
	}
	member, lastEpoch, ok := protocol.ParseStreamRef(protocol.MembersPrefix, entry.RevokedAfter.Ref)
	if !ok || member != entry.Member {
		return false, nil
	}
	switch current, last := protocol.EpochNumber(epoch), protocol.EpochNumber(lastEpoch); {
	case current < last:
		return true, nil
	case current > last:
		return false, nil
	}
	return c.repo.IsAncestor(commit, entry.RevokedAfter.Tip)
}

type stream struct {
	member string
	epoch  string
	ref    string // tracking ref
	head   string
}

// receive reads every fetched stream and delivers new messages (spec 8.2
// and 8.3). It returns the number of messages delivered.
func (c *Client) receive(warn func(protocol.Code, string, ...any)) (int, error) {
	refs, err := c.refsUnder(trackingMembers)
	if err != nil {
		return 0, err
	}
	cursors, err := c.Store.Cursors()
	if err != nil {
		return 0, err
	}
	var streams []stream
	for ref, head := range refs {
		if cursors[ref] == head {
			continue // nothing new; streams without a cursor are always read
		}
		member, epoch, ok := protocol.ParseStreamRef(trackingMembers, ref)
		if !ok {
			warn(protocol.ErrInvalidMessage, "ignoring unexpected branch %s", strings.TrimPrefix(ref, "refs/remotes/"))
			continue
		}
		streams = append(streams, stream{member: member, epoch: epoch, ref: ref, head: head})
	}
	// Members in order, and each member's epochs oldest first: every epoch is
	// read to its real head before moving on to the next one.
	sort.Slice(streams, func(i, j int) bool {
		if streams[i].member != streams[j].member {
			return streams[i].member < streams[j].member
		}
		return streams[i].epoch < streams[j].epoch
	})
	if len(streams) == 0 {
		return 0, nil
	}
	registry, err := c.readRegistry(warn)
	if err != nil {
		return 0, err
	}

	delivered := 0
	unregistered := map[string]bool{}
	for _, s := range streams {
		entry, registered := registry[s.member]
		if !registered {
			// Ignored without a cursor, so its messages are read from the
			// start if the member is registered later.
			if !unregistered[s.member] {
				unregistered[s.member] = true
				warn(protocol.ErrUnregisteredMember, "ignoring the streams of %s, who is not in the registry", s.member)
			}
			continue
		}
		cursor := cursors[s.ref]
		base := cursor
		if cursor != "" {
			ancestor, err := c.repo.IsAncestor(cursor, s.head)
			if err != nil {
				return delivered, err
			}
			if !ancestor {
				warn(protocol.ErrDiscontinuity, "%s was rewritten or restored; reading the whole epoch again", s.member+"/"+s.epoch)
				base = ""
			}
		}
		commits, err := c.repo.FirstParentCommits(base, s.head)
		if err != nil {
			return delivered, err
		}
		for _, commit := range commits {
			accepted, err := c.accepts(entry, s.epoch, commit)
			if err != nil {
				return delivered, err
			}
			if accepted {
				count, err := c.deliverCommit(s, commit, warn)
				delivered += count
				if err != nil {
					return delivered, err
				}
			}
			// The cursor only moves once the commit's messages are in the inbox.
			cursors[s.ref] = commit
			if err := c.Store.SaveCursors(cursors); err != nil {
				return delivered, err
			}
		}
	}
	return delivered, nil
}

// deliverCommit validates the messages of one commit and stores the ones
// addressed to this member in the inbox. Invalid messages are quarantined:
// reported and skipped without stopping the stream.
func (c *Client) deliverCommit(s stream, commit string, warn func(protocol.Code, string, ...any)) (int, error) {
	objects, err := c.objects()
	if err != nil {
		return 0, err
	}
	entries, err := objects.ReadTree(commit + ":messages")
	if err != nil {
		return 0, err
	}
	location := fmt.Sprintf("%s/%s@%s", s.member, s.epoch, shortID(commit))
	delivered := 0
	var seen []string
	for _, entry := range entries {
		match := messageFile.FindStringSubmatch(entry.Name)
		if match == nil || entry.Mode != "100644" {
			warn(protocol.ErrInvalidMessage, "%s: unexpected entry messages/%s", location, entry.Name)
			continue
		}
		id := match[1]
		if already, err := c.Store.Seen(id); err != nil {
			return delivered, err
		} else if already || c.Store.HasInboxEntry(id) {
			continue
		}
		data, err := objects.ReadBlob(entry.ID, protocol.MaxMessageBytes)
		if errors.Is(err, gitx.ErrTooLarge) {
			warn(protocol.ErrTooLarge, "%s: message %s exceeds %d bytes", location, id, protocol.MaxMessageBytes)
			continue
		}
		if err != nil {
			return delivered, err
		}
		message, err := protocol.DecodeMessage(data)
		if err != nil {
			code := protocol.ErrInvalidMessage
			var protocolError *protocol.Error
			if errors.As(err, &protocolError) {
				code = protocolError.Code
			}
			warn(code, "%s: message %s: %v", location, id, err)
			continue
		}
		switch {
		case message.ID != id:
			warn(protocol.ErrInvalidMessage, "%s: file %s holds message %s", location, entry.Name, message.ID)
			continue
		case message.From != s.member:
			// The sender is the owner of the stream, not the from field (D16).
			warn(protocol.ErrInvalidMessage, "%s: message %s claims to be from %s", location, id, message.From)
			continue
		case message.Type == protocol.TypeEvent && message.Event == protocol.EventEpochOpened:
			// Epoch headers are protocol metadata for clients, not for agents.
			continue
		case !message.AddressedTo(c.member):
			continue
		}
		if testHookBeforeDeliver != nil {
			if err := testHookBeforeDeliver(id); err != nil {
				return delivered, err
			}
		}
		inboxEntry := store.InboxEntry{
			ID:          id,
			Message:     data,
			Stream:      s.member + "/" + s.epoch,
			Commit:      commit,
			DeliveredAt: c.now().UTC(),
			Status:      protocol.AckStatuses[0],
		}
		if message.Type == protocol.TypeAck {
			// A receipt asks for nothing, so it is stored as handled: it stays
			// readable but is neither listed nor counted as unread.
			inboxEntry.Status = protocol.AckStatuses[len(protocol.AckStatuses)-1]
		}
		if message.RequiresAck {
			// Persisted before the ack is published (spec 9.2).
			inboxEntry.PendingAck = protocol.AckStatuses[0]
		}
		if err := c.Store.SaveInboxEntry(inboxEntry); err != nil {
			return delivered, err
		}
		seen = append(seen, id)
		delivered++
	}
	return delivered, c.Store.MarkSeen(seen...)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

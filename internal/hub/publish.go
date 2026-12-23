package hub

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

const maxPushAttempts = 5

// writeBatch stores messages as a delta-tree commit (spec 6.2 and 6.3).
func (c *Client) writeBatch(parent string, messages map[string][]byte) (string, error) {
	entries := make([]gitx.TreeEntry, 0, len(messages))
	for id, data := range messages {
		blob, err := c.repo.HashObject(data)
		if err != nil {
			return "", err
		}
		entries = append(entries, gitx.TreeEntry{Mode: "100644", Type: "blob", ID: blob, Name: id + ".json"})
	}
	return c.commitEntries(parent, entries)
}

func (c *Client) commitEntries(parent string, entries []gitx.TreeEntry) (string, error) {
	inner, err := c.repo.MakeTree(entries)
	if err != nil {
		return "", err
	}
	root, err := c.repo.MakeTree([]gitx.TreeEntry{{Mode: "040000", Type: "tree", ID: inner, Name: "messages"}})
	if err != nil {
		return "", err
	}
	return c.repo.CommitTree(root, parent, fmt.Sprintf("gacp: %d messages", len(entries)), c.identity())
}

// epochHeader builds the epoch.opened event of spec 6.4.
func (c *Client) epochHeader(previous *protocol.RevokedAfter) (protocol.Message, []byte, error) {
	data := map[string]any{"protocol_versions": []string{protocol.Version}, "previous_epoch": nil}
	if previous != nil {
		data["previous_epoch"] = map[string]string{"ref": previous.Ref, "tip": previous.Tip}
	}
	header := c.newMessage(protocol.Message{
		To:    []string{protocol.Broadcast},
		Type:  protocol.TypeEvent,
		Event: protocol.EventEpochOpened,
		Data:  mustJSON(data),
	})
	encoded, err := header.Encode()
	return header, encoded, err
}

// commitLocal appends a batch to the member's current epoch in the local
// outbox (spec 7.2, steps 1-5). Once it returns, the messages are durable.
func (c *Client) commitLocal(batch []protocol.Message) error {
	messages := map[string][]byte{}
	for _, message := range batch {
		encoded, err := message.Encode()
		if err != nil {
			return err
		}
		messages[message.ID] = encoded
	}
	return c.commitLocalBatch(messages)
}

func (c *Client) commitLocalBatch(messages map[string][]byte) error {
	sizes := make([][]byte, 0, len(messages))
	for _, data := range messages {
		sizes = append(sizes, data)
	}
	if err := protocol.CheckBatch(sizes); err != nil {
		return err
	}

	epochs, err := c.ownEpochs()
	if err != nil {
		return err
	}
	seenIDs := make([]string, 0, len(messages)+1)
	var current epochState
	head := ""
	if len(epochs) > 0 {
		current = epochs[len(epochs)-1]
		head = current.local
		if head == "" {
			head = current.tracking
		} else if current.tracking != "" && head != current.tracking {
			if behind, err := c.repo.IsAncestor(head, current.tracking); err != nil {
				return err
			} else if behind {
				head = current.tracking
			}
		}
		rotate, err := c.rotationDue(current, head)
		if err != nil {
			return err
		}
		if rotate {
			previous := &protocol.RevokedAfter{Ref: current.ref, Tip: head}
			current = epochState{number: current.number + 1, ref: protocol.StreamRef(c.member, protocol.EpochName(current.number+1))}
			head, err = c.openEpoch(previous, &seenIDs)
			if err != nil {
				return err
			}
		}
	} else {
		current = epochState{number: 1, ref: protocol.StreamRef(c.member, protocol.EpochName(1))}
		head, err = c.openEpoch(nil, &seenIDs)
		if err != nil {
			return err
		}
	}

	commit, err := c.writeBatch(head, messages)
	if err != nil {
		return err
	}
	if err := c.updateRef(current.ref, commit, current.local); err != nil {
		return err
	}
	for id := range messages {
		seenIDs = append(seenIDs, id)
	}
	// Own messages are never delivered back to this client (spec 5.4).
	return c.Store.MarkSeen(seenIDs...)
}

// openEpoch creates the root commit of a new epoch, holding only its header.
func (c *Client) openEpoch(previous *protocol.RevokedAfter, seenIDs *[]string) (string, error) {
	header, encoded, err := c.epochHeader(previous)
	if err != nil {
		return "", err
	}
	*seenIDs = append(*seenIDs, header.ID)
	return c.writeBatch("", map[string][]byte{header.ID: encoded})
}

// rotationDue applies the thresholds of spec 6.5. An epoch only rotates when
// everything in it has been published.
func (c *Client) rotationDue(current epochState, head string) (bool, error) {
	if head == "" || head != current.tracking {
		return false, nil
	}
	maxCommits, maxAge := c.Store.Config.Rotation()
	count, opened, err := c.repo.FirstParentHistory(head)
	if err != nil {
		return false, err
	}
	return count >= maxCommits || c.now().Sub(opened) >= maxAge, nil
}

// pushPending publishes the outbox (spec 7.2 step 6), reconciling when another
// client of the member published first (7.3) and moving pending batches to a
// successor epoch if one exists (6.5). It returns the number of batches still
// pending.
//
// remote is an ls-remote of the hub taken earlier in the same operation, or
// nil to list the member's epochs now. The member's epochs are only fetched
// when the hub has something this client has not seen. Accepted pushes are
// recorded in remote.
func (c *Client) pushPending(remote map[string]string) (int, error) {
	if pending, err := c.hasPending(); err != nil || !pending {
		return 0, err
	}
	ownPrefix := protocol.MembersPrefix + c.member + "/"
	ownRefspec := fmt.Sprintf("+%s*:%s%s/*", ownPrefix, trackingMembers, c.member)
	for attempt := 1; ; attempt++ {
		if remote == nil || attempt > 1 {
			listed, err := c.repo.LsRemote(ownPrefix + "*")
			if err != nil {
				pending, _ := c.countPending()
				return pending, err
			}
			if remote == nil {
				remote = map[string]string{}
			}
			for ref, id := range listed {
				remote[ref] = id
			}
		}
		changed, err := c.remoteChanged(remote, ownPrefix)
		if err != nil {
			return 0, err
		}
		if changed {
			if err := c.fetch(ownRefspec); err != nil {
				pending, _ := c.countPending()
				return pending, err
			}
		}
		if err := c.alignOutbox(); err != nil {
			return 0, err
		}
		epochs, err := c.ownEpochs()
		if err != nil {
			return 0, err
		}
		var updates []RefUpdate
		pushed := map[string]string{}
		for _, epoch := range epochs {
			if epoch.pending() {
				updates = append(updates, RefUpdate{Ref: epoch.ref, Local: epoch.local, Remote: epoch.tracking})
				pushed[epoch.ref] = epoch.local
			}
		}
		if len(updates) == 0 {
			return 0, nil
		}
		results, err := c.push(PushPolicy{}, updates...)
		if err != nil {
			pending, _ := c.countPending()
			return pending, err
		}
		retry := false
		for _, result := range results {
			switch result.Status {
			case gitx.PushAccepted:
				if testHookAfterPush != nil {
					testHookAfterPush()
				}
				if err := c.setRef(trackingRef(result.Ref), pushed[result.Ref]); err != nil {
					return 0, err
				}
				remote[result.Ref] = pushed[result.Ref]
			case gitx.PushNonFF:
				retry = true
			case gitx.PushRejected:
				pending, _ := c.countPending()
				return pending, &protocol.Error{
					Code:    protocol.ErrPublishDenied,
					Message: fmt.Sprintf("the hub rejected %s: %s", result.Ref, result.Reason),
					Run:     "gacp doctor",
				}
			default:
				pending, _ := c.countPending()
				return pending, remoteUnavailable(fmt.Errorf("push of %s: %s", result.Ref, result.Reason))
			}
		}
		if !retry {
			return 0, nil // every pending epoch was pushed
		}
		if attempt == maxPushAttempts {
			pending, _ := c.countPending()
			return pending, &protocol.Error{
				Code:      protocol.ErrRejectedNonFF,
				Message:   fmt.Sprintf("other clients of %s kept publishing; %d batches are still pending", c.member, pending),
				Run:       "gacp sync",
				Retryable: true,
			}
		}
		// Random, growing wait so competing clients do not retry in lockstep.
		time.Sleep(time.Duration(attempt) * time.Duration(50+rand.IntN(200)) * time.Millisecond)
	}
}

// hasPending reports whether the outbox has unpublished batches.
func (c *Client) hasPending() (bool, error) {
	epochs, err := c.ownEpochs()
	if err != nil {
		return false, err
	}
	for _, epoch := range epochs {
		if epoch.pending() {
			return true, nil
		}
	}
	return false, nil
}

// remoteChanged reports whether remote has a ref under prefix, such as a
// successor epoch or another client's batches, that this client has not
// fetched yet.
func (c *Client) remoteChanged(remote map[string]string, prefix string) (bool, error) {
	refs, err := c.refs()
	if err != nil {
		return false, err
	}
	for ref, id := range remote {
		if strings.HasPrefix(ref, prefix) && refs[trackingRef(ref)] != id {
			return true, nil
		}
	}
	return false, nil
}

// alignOutbox brings each local epoch in line with what the remote has:
// fast-forward when the remote is ahead, reconcile when both moved, and move
// pending batches of an epoch that already has a successor.
func (c *Client) alignOutbox() error {
	epochs, err := c.ownEpochs()
	if err != nil {
		return err
	}
	latestRemote := 0
	for _, epoch := range epochs {
		if epoch.tracking != "" {
			latestRemote = epoch.number
		}
	}
	for _, epoch := range epochs {
		if !epoch.pending() || epoch.tracking == "" {
			continue
		}
		// The usual case: the local batches sit on top of the remote head.
		ahead, err := c.repo.IsAncestor(epoch.tracking, epoch.local)
		if err != nil {
			return err
		}
		if ahead {
			continue
		}
		behind, err := c.repo.IsAncestor(epoch.local, epoch.tracking)
		if err != nil {
			return err
		}
		if behind {
			if err := c.updateRef(epoch.ref, epoch.tracking, epoch.local); err != nil {
				return err
			}
			continue
		}
		// Both moved: replay the local batches on top of the remote head (7.3).
		newHead, err := c.replay(epoch.tracking, epoch.local, epoch.tracking)
		if err != nil {
			return err
		}
		if err := c.updateRef(epoch.ref, newHead, epoch.local); err != nil {
			return err
		}
	}

	// Batches left in an epoch that has a successor move to the latest epoch.
	epochs, err = c.ownEpochs()
	if err != nil {
		return err
	}
	var latest epochState
	for _, epoch := range epochs {
		if epoch.number == latestRemote {
			latest = epoch
		}
	}
	for _, epoch := range epochs {
		if epoch.number >= latestRemote || !epoch.pending() {
			continue
		}
		target := latest.local
		if target == "" {
			target = latest.tracking
		}
		newHead, err := c.replay(epoch.tracking, epoch.local, target)
		if err != nil {
			return err
		}
		if err := c.updateRef(latest.ref, newHead, latest.local); err != nil {
			return err
		}
		latest.local = newHead
		if err := c.updateRef(epoch.ref, epoch.tracking, epoch.local); err != nil {
			return err
		}
	}
	return nil
}

// replay re-creates the commits in base..head (first-parent) on top of onto,
// with the same message files. It drops root commits, which only hold an epoch
// header, and messages that onto already contains.
func (c *Client) replay(base, head, onto string) (string, error) {
	commits, err := c.repo.FirstParentCommits(base, head)
	if err != nil {
		return "", err
	}
	existing, err := c.messageNames(head, onto)
	if err != nil {
		return "", err
	}
	objects, err := c.objects()
	if err != nil {
		return "", err
	}
	current := onto
	for _, id := range commits {
		commit, err := objects.ReadCommit(id)
		if err != nil {
			return "", err
		}
		if len(commit.Parents) == 0 {
			continue
		}
		entries, err := objects.ReadTree(id + ":messages")
		if err != nil {
			return "", err
		}
		var kept []gitx.TreeEntry
		for _, entry := range entries {
			if !existing[entry.Name] {
				kept = append(kept, gitx.TreeEntry{Mode: entry.Mode, Type: "blob", ID: entry.ID, Name: entry.Name})
				existing[entry.Name] = true
			}
		}
		if len(kept) == 0 {
			continue
		}
		current, err = c.commitEntries(current, kept)
		if err != nil {
			return "", err
		}
	}
	return current, nil
}

// messageNames lists the message files in exclude..head (first-parent).
func (c *Client) messageNames(exclude, head string) (map[string]bool, error) {
	names := map[string]bool{}
	if head == "" {
		return names, nil
	}
	commits, err := c.repo.FirstParentCommits(exclude, head)
	if err != nil {
		return nil, err
	}
	objects, err := c.objects()
	if err != nil {
		return nil, err
	}
	for _, id := range commits {
		entries, err := objects.ReadTree(id + ":messages")
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			names[entry.Name] = true
		}
	}
	return names, nil
}

// countPending counts unpublished batches in the outbox.
func (c *Client) countPending() (int, error) {
	epochs, err := c.ownEpochs()
	if err != nil {
		return 0, err
	}
	total := 0
	for _, epoch := range epochs {
		if !epoch.pending() {
			continue
		}
		commits, err := c.repo.FirstParentCommits(epoch.tracking, epoch.local)
		if err != nil {
			return 0, err
		}
		total += len(commits)
	}
	return total, nil
}

// publish commits a batch locally and tries to push it. A remote that cannot
// be reached is not an error: the batch stays in the outbox.
func (c *Client) publish(batch []protocol.Message) (pending int, err error) {
	if err := c.commitLocal(batch); err != nil {
		return 0, err
	}
	if testHookAfterLocalCommit != nil {
		if err := testHookAfterLocalCommit(); err != nil {
			return 0, err
		}
	}
	pending, err = c.pushPending(nil)
	if err != nil && isRemoteError(err) {
		return pending, nil
	}
	return pending, err
}

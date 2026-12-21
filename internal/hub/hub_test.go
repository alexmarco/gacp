package hub

import (
	"errors"
	"slices"
	"testing"

	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

func TestRequestResponseAndAcks(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")

	request := send(t, alex, protocol.Message{To: []string{"bob"}, Type: protocol.TypeRequest, Subject: "Review", RequiresAck: true})
	if !request.Published || request.Pending != 0 {
		t.Fatalf("request not published: %+v", request)
	}

	// bob receives the request (not the epoch header) and acks it automatically.
	if result := syncOK(t, bob); result.Delivered != 1 || result.Pending != 0 {
		t.Fatalf("bob sync: %+v", result)
	}
	if ids := inboxIDs(t, bob); !slices.Equal(ids, []string{request.ID}) {
		t.Fatalf("bob inbox %v, want only the request", ids)
	}
	entry, _ := inboxMessage(t, bob, request.ID)
	if entry.Status != "received" || entry.Acks["received"] == "" || entry.PendingAck != "" {
		t.Fatalf("bob entry: %+v", entry)
	}

	// bob replies: recipient and conversation come from the request.
	response := send(t, bob, protocol.Message{Type: protocol.TypeResponse, ReplyTo: request.ID})
	if _, err := bob.Ack(request.ID, "processed"); err != nil {
		t.Fatal(err)
	}

	if result := syncOK(t, alex); result.Delivered != 3 {
		t.Fatalf("alex sync: %+v", result)
	}
	var statuses []string
	for _, id := range inboxIDs(t, alex) {
		_, message := inboxMessage(t, alex, id)
		if message.ReplyTo != request.ID || message.ConversationID != request.ID || !slices.Equal(message.To, []string{"alex"}) {
			t.Errorf("message %s does not answer the request: %+v", id, message)
		}
		if message.Type == protocol.TypeAck {
			statuses = append(statuses, message.Status)
		} else if message.ID != response.ID {
			t.Errorf("unexpected message %+v", message)
		}
	}
	if !slices.Equal(statuses, []string{"received", "processed"}) {
		t.Errorf("acks %v, want received then processed", statuses)
	}

	// States only move forward and acks are not repeated.
	result, err := bob.Ack(request.ID, "accepted")
	if err != nil || result.Status != "processed" {
		t.Fatalf("ack backwards: %+v %v", result, err)
	}
	if result := syncOK(t, alex); result.Delivered != 0 {
		t.Errorf("no new acks expected, got %+v", result)
	}
}

func TestMessagesWithoutRequiresAckAreNotAcknowledged(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	sent := send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)
	if result, err := bob.Ack(sent.ID, "processed"); err != nil || result.AckID != "" {
		t.Fatalf("ack: %+v %v", result, err)
	}
	if result := syncOK(t, alex); result.Delivered != 0 {
		t.Errorf("alex should receive nothing, got %+v", result)
	}
}

// Two clients of the same member publish while offline, then both come back:
// the second one reconciles, dropping its own epoch header (C04 and C10).
func TestConcurrentClientsOfOneMember(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	laptop, desktop := h.newClient("alex"), h.newClient("alex")
	bob := h.newClient("bob")

	laptop.setOnline(t, false, h.url)
	desktop.setOnline(t, false, h.url)
	first := send(t, laptop, protocol.Message{To: []string{"bob"}})
	second := send(t, desktop, protocol.Message{To: []string{"bob"}})
	if first.Published || second.Published {
		t.Fatal("offline sends must not be reported as published")
	}

	laptop.setOnline(t, true, h.url)
	desktop.setOnline(t, true, h.url)
	if result, err := laptop.Sync(); err != nil || result.Pending != 0 {
		t.Fatalf("laptop sync: %+v %v", result, err)
	}
	if result, err := desktop.Sync(); err != nil || result.Pending != 0 {
		t.Fatalf("desktop sync: %+v %v", result, err)
	}
	// One header and two batches: the desktop's own header was dropped.
	if count := h.count(protocol.StreamRef("alex", "e000001")); count != 3 {
		t.Errorf("e000001 has %d commits, want 3", count)
	}

	// Both publish again from the same, now shared, history.
	laptop.setOnline(t, false, h.url)
	desktop.setOnline(t, false, h.url)
	third := send(t, laptop, protocol.Message{To: []string{"bob"}})
	fourth := send(t, desktop, protocol.Message{To: []string{"bob"}})
	laptop.setOnline(t, true, h.url)
	desktop.setOnline(t, true, h.url)
	syncOK(t, laptop)
	syncOK(t, desktop)

	result := syncOK(t, bob)
	want := []string{first.ID, second.ID, third.ID, fourth.ID}
	slices.Sort(want)
	if got := inboxIDs(t, bob); result.Delivered != 4 || !slices.Equal(got, want) {
		t.Fatalf("bob got %v (%+v), want each message once: %v", got, result, want)
	}
	if result := syncOK(t, bob); result.Delivered != 0 {
		t.Errorf("a second sync delivered %d messages again", result.Delivered)
	}
}

func TestOwnMessages(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	laptop, desktop := h.newClient("alex"), h.newClient("alex")
	bob := h.newClient("bob")

	broadcast := send(t, laptop, protocol.Message{To: []string{"*"}})
	toSelf := send(t, laptop, protocol.Message{To: []string{"alex"}})

	syncOK(t, desktop)
	if got := inboxIDs(t, desktop); !slices.Equal(got, []string{toSelf.ID}) {
		t.Errorf("another client of alex got %v, want only the message addressed to alex", got)
	}
	syncOK(t, laptop)
	if got := inboxIDs(t, laptop); len(got) != 0 {
		t.Errorf("the sending client got its own messages back: %v", got)
	}
	syncOK(t, bob)
	if got := inboxIDs(t, bob); !slices.Equal(got, []string{broadcast.ID}) {
		t.Errorf("bob got %v, want only the broadcast", got)
	}
}

func TestEpochRotationAndLateBatches(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	rotateAfterTwo := func(c *store.Config) { c.RotateAfterCommits = 2 }
	laptop, desktop := h.newClient("alex", rotateAfterTwo), h.newClient("alex", rotateAfterTwo)
	bob := h.newClient("bob")
	e1, e2 := protocol.StreamRef("alex", "e000001"), protocol.StreamRef("alex", "e000002")

	m1 := send(t, laptop, protocol.Message{To: []string{"bob"}}) // e1: header + m1
	syncOK(t, desktop)                                           // desktop knows e1 only
	m2 := send(t, laptop, protocol.Message{To: []string{"bob"}}) // rotates: e2 = header + m2
	if h.count(e1) != 2 || h.count(e2) != 2 {
		t.Fatalf("e1 has %d commits and e2 %d, want 2 and 2", h.count(e1), h.count(e2))
	}

	// The desktop commits offline to e1, then finds e2 and moves its batch.
	desktop.setOnline(t, false, h.url)
	m3 := send(t, desktop, protocol.Message{To: []string{"bob"}})
	desktop.setOnline(t, true, h.url)
	e1Head := h.head(e1)
	syncOK(t, desktop)
	if h.head(e1) != e1Head || h.count(e2) != 3 {
		t.Errorf("the pending batch should move to e2: e1 changed=%v, e2 commits=%d", h.head(e1) != e1Head, h.count(e2))
	}

	// A batch that still lands in e1 after the rotation is read (C10e, C10f).
	late := "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c99"
	h.appendRaw(e1, map[string][]byte{late + ".json": rawMessage(t, late, "alex", "bob")})

	syncOK(t, bob)
	want := []string{m1.ID, m2.ID, m3.ID, late}
	slices.Sort(want)
	if got := inboxIDs(t, bob); !slices.Equal(got, want) {
		t.Fatalf("bob got %v, want %v", got, want)
	}
}

func TestUnregisteredMembersAndQuarantine(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	carol := h.newClient("carol")

	fromCarol := send(t, carol, protocol.Message{To: []string{"bob"}})
	result := syncOK(t, bob)
	if result.Delivered != 0 || !hasWarning(result, protocol.ErrUnregisteredMember) {
		t.Fatalf("unregistered stream: %+v", result)
	}
	cursors, err := bob.Store.Cursors()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cursors["refs/remotes/gacp/members/carol/e000001"]; ok {
		t.Fatal("an unregistered stream must not get a cursor")
	}

	// Once carol is registered, her stream is read from the start.
	h.register(active("carol"))
	if result := syncOK(t, bob); result.Delivered != 1 || inboxIDs(t, bob)[0] != fromCarol.ID {
		t.Fatalf("after registration: %+v %v", result, inboxIDs(t, bob))
	}

	// Invalid content is quarantined and reading continues.
	send(t, alex, protocol.Message{To: []string{"bob"}})
	e1 := protocol.StreamRef("alex", "e000001")
	forged := "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c10"
	broken := "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c11"
	h.appendRaw(e1, map[string][]byte{
		forged + ".json": rawMessage(t, forged, "carol", "bob"), // from does not match the stream
		broken + ".json": []byte("{not json\n"),
		"notes.txt":      []byte("not a message\n"),
	})
	valid := "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c12"
	h.appendRaw(e1, map[string][]byte{valid + ".json": rawMessage(t, valid, "alex", "bob")})

	result = syncOK(t, bob)
	if result.Delivered != 2 || !hasWarning(result, protocol.ErrInvalidMessage) {
		t.Fatalf("quarantine: %+v", result)
	}
	if bob.Store.HasInboxEntry(forged) || bob.Store.HasInboxEntry(broken) || !bob.Store.HasInboxEntry(valid) {
		t.Errorf("inbox %v", inboxIDs(t, bob))
	}
}

func TestRevokedMember(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	before := send(t, alex, protocol.Message{To: []string{"bob"}})
	e1 := protocol.StreamRef("alex", "e000001")
	h.register(map[string]any{
		"member": "alex", "status": "revoked", "revoked_at": "2026-12-21T11:00:00Z", "revoked_by": "admin",
		"revoked_after": map[string]string{"ref": e1, "tip": h.head(e1)},
	})
	send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)
	if got := inboxIDs(t, bob); !slices.Equal(got, []string{before.ID}) {
		t.Errorf("bob got %v, want only the message published before the revocation", got)
	}
}

func TestCrashBetweenLocalCommitAndPush(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")

	crash := errors.New("simulated crash")
	testHookAfterLocalCommit = func() error { return crash }
	_, err := alex.Send(protocol.Message{To: []string{"bob"}, Type: protocol.TypeMessage, Body: &protocol.Body{Format: "text/plain", Content: "x"}})
	testHookAfterLocalCommit = nil
	if !errors.Is(err, crash) {
		t.Fatalf("expected the simulated crash, got %v", err)
	}
	if h.head(protocol.StreamRef("alex", "e000001")) != "" {
		t.Fatal("nothing should have reached the hub")
	}
	if result := syncOK(t, alex); result.Pending != 0 {
		t.Fatalf("the next sync should publish the outbox: %+v", result)
	}
	if result := syncOK(t, bob); result.Delivered != 1 {
		t.Fatalf("bob: %+v", result)
	}
}

func TestCursorIsNotSavedBeforeTheInbox(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	sent := send(t, alex, protocol.Message{To: []string{"bob"}})

	failure := errors.New("disk full")
	testHookBeforeDeliver = func(string) error { return failure }
	_, err := bob.Sync()
	testHookBeforeDeliver = nil
	if !errors.Is(err, failure) {
		t.Fatalf("expected the injected failure, got %v", err)
	}
	cursors, _ := bob.Store.Cursors()
	e1 := "refs/remotes/gacp/members/alex/e000001"
	if head := h.head(protocol.StreamRef("alex", "e000001")); cursors[e1] == head {
		t.Fatal("the cursor moved past a message that is not in the inbox")
	}
	if result := syncOK(t, bob); result.Delivered != 1 || inboxIDs(t, bob)[0] != sent.ID {
		t.Fatalf("retry: %+v", result)
	}
}

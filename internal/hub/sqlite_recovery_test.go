package hub

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

const crashExit = 82

func TestSQLiteAckRecoversAfterProcessExit(t *testing.T) {
	for _, cut := range []string{"before-commit", "after-commit", "after-push"} {
		t.Run(cut, func(t *testing.T) {
			h := newTestHub(t)
			h.register(active("alex"), active("bob"))
			alex, bob := h.newClient("alex"), h.newClient("bob")
			sent := send(t, alex, protocol.Message{To: []string{"bob"}, RequiresAck: true})
			home := bob.Store.Home
			bob.Close()

			child := exec.Command(os.Args[0], "-test.run=^TestSQLiteAckCrashProcess$")
			child.Env = append(os.Environ(), "GACP_TEST_CRASH_HOME="+home, "GACP_TEST_CRASH_CUT="+cut)
			output, err := child.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != crashExit {
				t.Fatalf("child did not exit at %s: %v\n%s", cut, err, output)
			}
			// Accelerate stale-lock recovery after confirming the process exited.
			old := time.Now().Add(-time.Hour)
			if err := os.Chtimes(filepath.Join(home, "lock"), old, old); err != nil {
				t.Fatal(err)
			}

			bob, err = Open(home, "another-agent")
			if err != nil {
				t.Fatal(err)
			}
			defer bob.Close()
			entry, _ := inboxMessage(t, bob, sent.ID)
			ackID := entry.Acks["received"]
			if cut != "after-push" {
				prepared, err := protocol.DecodeMessage(entry.PreparedAck)
				if err != nil || entry.PendingAck != "received" {
					t.Fatalf("no durable acknowledgement intent: %+v, %v", entry, err)
				}
				ackID = prepared.ID
			}
			ref := protocol.StreamRef("bob", "e000001")
			if published := h.head(ref) != ""; published != (cut == "after-push") {
				t.Fatalf("unexpected publication state at %s", cut)
			}
			if ackID == "" {
				t.Fatal("expected a stable acknowledgement ID")
			}
			if result := syncOK(t, bob); result.Delivered != 0 || result.Pending != 0 {
				t.Fatalf("restart redelivered a message or left a pending batch: %+v", result)
			}
			if result := syncOK(t, alex); result.Delivered != 1 {
				t.Fatalf("expected one acknowledgement: %+v", result)
			}
			_, reply := inboxMessage(t, alex, ackID)
			if reply.ReplyTo != sent.ID || reply.Status != "received" || reply.Agent != "test-agent" {
				t.Fatalf("incorrect acknowledgement: %+v", reply)
			}
			entry, _ = inboxMessage(t, bob, sent.ID)
			if entry.Acks["received"] != ackID || entry.PendingAck != "" || len(entry.PreparedAck) != 0 {
				t.Fatalf("acknowledgement was not finalized: %+v", entry)
			}
			if result := syncOK(t, bob); result.Delivered != 0 || result.Pending != 0 {
				t.Fatalf("repeated sync: %+v", result)
			}
			if got := h.count(ref); got != 2 {
				t.Fatalf("expected an epoch header and a single acknowledgement, got %d commits", got)
			}
		})
	}
}

func TestSQLiteAckCrashProcess(t *testing.T) {
	home := os.Getenv("GACP_TEST_CRASH_HOME")
	if home == "" {
		return
	}
	client, err := Open(home, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	crash := func() error {
		os.Exit(crashExit)
		return nil
	}
	switch cut := os.Getenv("GACP_TEST_CRASH_CUT"); cut {
	case "before-commit":
		testHookBeforeAckCommit = crash
	case "after-commit":
		testHookAfterLocalCommit = crash
	case "after-push":
		testHookAfterPush = func() { os.Exit(crashExit) }
	default:
		t.Fatalf("unknown interruption point %s", cut)
	}
	result, err := client.Sync()
	t.Fatalf("sync returned before interruption: %+v, %v", result, err)
}

func TestMigratePendingAckAlreadyCommitted(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")

	first := send(t, alex, protocol.Message{To: []string{"bob"}, RequiresAck: true})
	second := send(t, alex, protocol.Message{To: []string{"bob"}, RequiresAck: true})
	stop := errors.New("stop before writing acknowledgements")
	testHookBeforeAckCommit = func() error { return stop }
	_, err := bob.Sync()
	testHookBeforeAckCommit = nil
	if !errors.Is(err, stop) {
		t.Fatalf("expected the prepared acknowledgement interruption, got %v", err)
	}

	pending, firstOriginal := inboxMessage(t, bob, first.ID)
	legacyAck := bob.newMessage(protocol.Message{
		To: []string{"alex"}, Type: protocol.TypeAck, ReplyTo: first.ID,
		Status: "received", ConversationID: firstOriginal.Conversation(),
	})
	if err := bob.commitLocal([]protocol.Message{legacyAck}); err != nil {
		t.Fatal(err)
	}
	waiting, _ := inboxMessage(t, bob, second.ID)
	cursors, err := bob.Store.Cursors()
	if err != nil {
		t.Fatal(err)
	}
	// Recreate the legacy layout at the failure point between update-ref and
	// clearing the pending JSON field. hub.git already contains the first ack.
	home := bob.Store.Home
	config := bob.Store.Config
	bob.Close()
	if err := os.Remove(filepath.Join(home, "state.db")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, "inbox"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]any{
		"config.json": config, "cursors.json": cursors,
		"inbox/" + first.ID + ".json": pending, "inbox/" + second.ID + ".json": waiting,
	} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if migrated, err := store.Migrate(home); err != nil || !migrated {
		t.Fatalf("migration: %v, %v", migrated, err)
	}
	bob, err = Open(home, "test-agent")
	if err != nil {
		t.Fatal(err)
	}
	defer bob.Close()
	if result := syncOK(t, bob); result.Delivered != 0 || result.Pending != 0 {
		t.Fatalf("sync after migration: %+v", result)
	}
	recovered, _ := inboxMessage(t, bob, first.ID)
	if recovered.Acks["received"] != legacyAck.ID || recovered.PendingAck != "" {
		t.Fatalf("existing acknowledgement was not recovered: %+v", recovered)
	}
	delivered, _ := inboxMessage(t, bob, second.ID)
	if delivered.Acks["received"] == "" || delivered.PendingAck != "" {
		t.Fatalf("waiting acknowledgement was not sent: %+v", delivered)
	}
	if result := syncOK(t, alex); result.Delivered != 2 {
		t.Fatalf("expected two distinct acknowledgements: %+v", result)
	}
	for ack, original := range map[string]string{legacyAck.ID: first.ID, delivered.Acks["received"]: second.ID} {
		_, reply := inboxMessage(t, alex, ack)
		if reply.ReplyTo != original || reply.Status != "received" {
			t.Fatalf("incorrect acknowledgement: %+v", reply)
		}
	}
}

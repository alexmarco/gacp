package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

func TestMigrationPreservesLegacyStateAndCanResume(t *testing.T) {
	home := filepath.Join(t.TempDir(), "state with spaces # &")
	inbox := filepath.Join(home, "inbox")
	if err := os.MkdirAll(inbox, 0o700); err != nil {
		t.Fatal(err)
	}
	config := Config{Hub: filepath.Join(home, "remote.git"), Member: "bob", RotateAfterCommits: 42, RotateAfterDays: 11}
	repo, err := gitx.InitBare(filepath.Join(home, "hub.git"), config.Hub)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := repo.MakeTree(nil)
	if err != nil {
		t.Fatal(err)
	}
	outbox, err := repo.CommitTree(tree, "", "test batch", gitx.Identity{Name: "bob", Email: "bob@gacp.invalid", When: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	ref := protocol.StreamRef("bob", "e000001")
	if err := repo.SetRef(ref, outbox); err != nil {
		t.Fatal(err)
	}

	ids := protocol.NewIDGenerator()
	id, seenOnly, existingAck := ids.New(), ids.New(), ids.New()
	message := json.RawMessage(`{"id":"` + id + `","body":{"content":"preserve me"}}`)
	entry := InboxEntry{
		ID: id, Message: message, Stream: "alex/e000001", Commit: "old-head",
		DeliveredAt: time.Now().UTC(), Status: "accepted", PendingAck: "accepted",
		Acks: map[string]string{"received": existingAck},
	}
	cursors := map[string]string{"refs/remotes/gacp/members/alex/e000001": "old-head"}
	observation := State{LastSync: "last sync", ObservedAt: "observed at", Heads: map[string]string{ref: outbox}}
	for file, value := range map[string]any{
		legacyConfig: config, "cursors.json": cursors, "state.json": observation,
		filepath.Join("inbox", id+".json"): entry,
	} {
		writeLegacyFixture(t, filepath.Join(home, file), value)
	}
	seenLog := filepath.Join(home, "seen.log")
	if err := os.WriteFile(seenLog, []byte(seenOnly+"\n019a-truncated"), 0o600); err != nil {
		t.Fatal(err)
	}

	bad := filepath.Join(inbox, ids.New()+".json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if migrated, err := Migrate(home); err == nil || migrated {
		t.Fatalf("migration with damaged input: %v, %v", migrated, err)
	}
	if _, err := os.Stat(filepath.Join(home, databaseName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("damaged legacy state must not create an active database: %v", err)
	}
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	interrupted := errors.New("stop before switching configuration")
	if migrated, err := migrate(home, func() error { return interrupted }); !errors.Is(err, interrupted) || migrated {
		t.Fatalf("interrupted migration: %v, %v", migrated, err)
	}
	var migrationError *protocol.Error
	if _, err := Open(home); !errors.As(err, &migrationError) || migrationError.Code != protocol.ErrMigrationRequired {
		t.Fatalf("legacy state must remain authoritative: %v", err)
	}
	// A legacy client could have written more data before the migration retry.
	cursors["refs/remotes/gacp/members/alex/e000001"] = "new-head"
	writeLegacyFixture(t, filepath.Join(home, "cursors.json"), cursors)
	if migrated, err := Migrate(home); err != nil || !migrated {
		t.Fatalf("migration retry: %v, %v", migrated, err)
	}

	for _, file := range []string{legacyBackup, "state.json", "seen.log", "cursors.json", filepath.Join("inbox", id+".json")} {
		if _, err := os.Stat(filepath.Join(home, file)); err != nil {
			t.Fatalf("legacy copy of %s is missing: %v", file, err)
		}
	}
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Config != config {
		t.Fatalf("config after migration: %+v", s.Config)
	}
	if got, err := s.Cursors(); err != nil || !reflect.DeepEqual(got, cursors) {
		t.Fatalf("cursors after migration: %v, %v", got, err)
	}
	if got, err := s.State(); err != nil || !reflect.DeepEqual(got, observation) {
		t.Fatalf("hub observation after migration: %+v, %v", got, err)
	}
	got, err := s.InboxEntry(id)
	if err != nil || !bytes.Equal(got.Message, entry.Message) || got.ID != id || got.Stream != entry.Stream ||
		got.Commit != entry.Commit || !got.DeliveredAt.Equal(entry.DeliveredAt) || got.PendingAck != "accepted" ||
		got.Status != "accepted" || got.Acks["received"] != existingAck || !got.LegacyPending {
		t.Fatalf("inbox after migration: %+v, %v", got, err)
	}
	for messageID, want := range map[string]bool{id: true, seenOnly: true, "019a-truncated": false} {
		if found, err := s.Seen(messageID); err != nil || found != want {
			t.Fatalf("seen %s = %v, %v; want %v", messageID, found, err, want)
		}
	}
	if refs, err := s.Repo.Refs(ref); err != nil || refs[ref] != outbox {
		t.Fatalf("outbox after migration: %v, %v", refs, err)
	}
	if migrated, err := Migrate(home); err != nil || migrated {
		t.Fatalf("migration must be idempotent: %v, %v", migrated, err)
	}
}

func TestMigrationResumesAfterArchivingConfig(t *testing.T) {
	home := t.TempDir()
	config := Config{Hub: "unused", Member: "bob"}
	if _, err := gitx.InitBare(filepath.Join(home, "hub.git"), config.Hub); err != nil {
		t.Fatal(err)
	}
	configPath, backupPath := filepath.Join(home, legacyConfig), filepath.Join(home, legacyBackup)
	writeLegacyFixture(t, configPath, config)
	interrupted := errors.New("stop after archiving config")
	if _, err := migrate(home, func() error {
		if err := os.Rename(configPath, backupPath); err != nil {
			return err
		}
		return interrupted
	}); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	if migrated, err := Migrate(home); err != nil || !migrated {
		t.Fatalf("migration retry: %v, %v", migrated, err)
	}
	if err := os.Rename(backupPath, configPath); err != nil {
		t.Fatal(err)
	}
	// Restoring the old config must not replace a database that has been activated.
	if migrated, err := Migrate(home); err == nil || migrated {
		t.Fatalf("migration must refuse to overwrite the active database: %v, %v", migrated, err)
	}
}

func TestReceiveBatchRollsBackOnCursorFailure(t *testing.T) {
	home := t.TempDir()
	if err := Init(home, Config{Hub: "unused", Member: "bob"}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if s != nil {
			s.Close()
		}
	}()
	id := protocol.NewIDGenerator().New()
	ref := "refs/remotes/gacp/members/alex/e000001"
	entry := InboxEntry{
		ID: id, Message: json.RawMessage(`{"id":"` + id + `"}`),
		Status: "received", PendingAck: "received",
	}
	if _, err := s.db.Exec(`
CREATE TRIGGER stop_before_cursor BEFORE INSERT ON cursors
BEGIN SELECT RAISE(FAIL, 'injected cursor failure'); END
`); err != nil {
		t.Fatal(err)
	}
	if err := s.ReceiveBatch(ref, "new-head", []InboxEntry{entry}); err == nil {
		t.Fatal("expected the injected failure after the inbox and seen writes")
	}
	s.Close()
	s, err = Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if cursors, err := s.Cursors(); err != nil || len(cursors) != 0 {
		t.Fatalf("cursor advanced despite rollback: %v, %v", cursors, err)
	}
	if seen, err := s.Seen(id); err != nil || seen || s.HasInboxEntry(id) {
		t.Fatalf("inbox or seen record survived rollback: %v, %v", seen, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER stop_before_cursor"); err != nil {
		t.Fatal(err)
	}
	if err := s.ReceiveBatch(ref, "new-head", []InboxEntry{entry}); err != nil {
		t.Fatal(err)
	}
	received, err := s.InboxEntry(id)
	if err != nil || received.PendingAck != "received" {
		t.Fatalf("retry lost the message or its pending ack: %+v, %v", received, err)
	}
	if seen, err := s.Seen(id); err != nil || !seen {
		t.Fatalf("retry lost the seen record: %v, %v", seen, err)
	}
	if cursors, err := s.Cursors(); err != nil || cursors[ref] != "new-head" {
		t.Fatalf("retry did not advance the cursor: %v, %v", cursors, err)
	}
}

func writeLegacyFixture(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

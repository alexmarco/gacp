package hub

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

const (
	idOne   = "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c01"
	idTwo   = "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c02"
	idThree = "01934f2e-7a10-7c3b-8d21-5e4f9a6b1c03"
)

// checkEnv builds commits of any shape in a client's repository so the
// checks of spec 14.1 can be tried on them.
type checkEnv struct {
	t       *testing.T
	client  *Client
	checker PushChecker
	own     string // alex's mailbox branch
	head    string // alex's local head, a valid commit
}

func newCheckEnv(t *testing.T) *checkEnv {
	t.Helper()
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex := h.newClient("alex")
	send(t, alex, protocol.Message{To: []string{"bob"}})
	objects, err := alex.objects()
	if err != nil {
		t.Fatal(err)
	}
	own := protocol.StreamRef("alex", "e000001")
	head, err := alex.repo.ResolveRef(own)
	if err != nil || head == "" {
		t.Fatalf("alex has no mailbox: %v", err)
	}
	return &checkEnv{
		t: t, client: alex, own: own, head: head,
		checker: PushChecker{Repo: alex.repo, Objects: objects, Member: "alex"},
	}
}

// commit creates a commit whose root holds entries.
func (e *checkEnv) commit(parent string, entries ...gitx.TreeEntry) string {
	e.t.Helper()
	tree, err := e.client.repo.MakeTree(entries)
	if err != nil {
		e.t.Fatal(err)
	}
	commit, err := e.client.repo.CommitTree(tree, parent, "test", e.client.identity())
	if err != nil {
		e.t.Fatal(err)
	}
	return commit
}

func (e *checkEnv) blob(data []byte) gitx.TreeEntry {
	e.t.Helper()
	id, err := e.client.repo.HashObject(data)
	if err != nil {
		e.t.Fatal(err)
	}
	return gitx.TreeEntry{Mode: "100644", Type: "blob", ID: id}
}

// batch creates a delta-tree commit with the given files under messages/.
func (e *checkEnv) batch(parent string, files map[string][]byte) string {
	e.t.Helper()
	var entries []gitx.TreeEntry
	for name, data := range files {
		entry := e.blob(data)
		entry.Name = name
		entries = append(entries, entry)
	}
	tree, err := e.client.repo.MakeTree(entries)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.commit(parent, gitx.TreeEntry{Mode: "040000", Type: "tree", ID: tree, Name: "messages"})
}

// expect runs the checks and compares the result to want: "" for accepted, or
// a text the reason must contain.
func (e *checkEnv) expect(update RefUpdate, policy PushPolicy, want string) {
	e.t.Helper()
	violations, err := e.checker.Check([]RefUpdate{update}, policy)
	if err != nil {
		e.t.Fatal(err)
	}
	switch {
	case want == "" && len(violations) > 0:
		e.t.Errorf("%s was refused: %s", update.Ref, violations[0].Reason)
	case want != "" && len(violations) == 0:
		e.t.Errorf("%s was accepted; want a refusal mentioning %q", update.Ref, want)
	case want != "" && !strings.Contains(violations[0].Reason, want):
		e.t.Errorf("%s: reason %q does not mention %q", update.Ref, violations[0].Reason, want)
	}
}

func TestPrePushRejectionCases(t *testing.T) {
	e := newCheckEnv(t)
	valid := rawMessage(t, idOne, "alex", "bob")
	next := e.batch(e.head, map[string][]byte{idOne + ".json": valid})

	t.Run("a valid publication is accepted", func(t *testing.T) {
		e.expect(RefUpdate{Ref: e.own, Local: next, Remote: e.head}, PushPolicy{}, "")
		e.expect(RefUpdate{Ref: e.own, Local: e.head}, PushPolicy{}, "") // the whole mailbox, as a new branch
	})
	t.Run("deletion", func(t *testing.T) {
		e.expect(RefUpdate{Ref: e.own, Remote: e.head}, PushPolicy{}, "never deleted")
		e.expect(RefUpdate{Ref: e.own, Remote: e.head}, PushPolicy{RegistryWrite: true, RequestDelete: true}, "never deleted")
	})
	t.Run("non fast-forward", func(t *testing.T) {
		unrelated := e.batch("", map[string][]byte{idTwo + ".json": rawMessage(t, idTwo, "alex", "bob")})
		e.expect(RefUpdate{Ref: e.own, Local: unrelated, Remote: e.head}, PushPolicy{}, "not a fast-forward")
		e.expect(RefUpdate{Ref: e.own, Local: next, Remote: strings.Repeat("1", 40)}, PushPolicy{}, "run gacp sync")
	})
	t.Run("branch of another member", func(t *testing.T) {
		e.expect(RefUpdate{Ref: protocol.StreamRef("bob", "e000001"), Local: next}, PushPolicy{}, "belong to")
	})
	t.Run("foreign paths", func(t *testing.T) {
		tree, err := e.client.repo.MakeTree([]gitx.TreeEntry{{Mode: "100644", Type: "blob", ID: e.blob(valid).ID, Name: idOne + ".json"}})
		if err != nil {
			t.Fatal(err)
		}
		extra := e.blob([]byte("x\n"))
		extra.Name = "extra.txt"
		outside := e.commit(e.head, extra, gitx.TreeEntry{Mode: "040000", Type: "tree", ID: tree, Name: "messages"})
		e.expect(RefUpdate{Ref: e.own, Local: outside, Remote: e.head}, PushPolicy{}, "outside messages/")
		notAMessage := e.batch(e.head, map[string][]byte{"notes.txt": []byte("x\n")})
		e.expect(RefUpdate{Ref: e.own, Local: notAMessage, Remote: e.head}, PushPolicy{}, "not a message file")
		onlyExtra := e.commit(e.head, extra)
		e.expect(RefUpdate{Ref: e.own, Local: onlyExtra, Remote: e.head}, PushPolicy{}, "outside messages/")
	})
	t.Run("invalid message", func(t *testing.T) {
		broken := e.batch(e.head, map[string][]byte{idOne + ".json": []byte("{not json\n")})
		e.expect(RefUpdate{Ref: e.own, Local: broken, Remote: e.head}, PushPolicy{}, "is invalid")
		tooBig := e.batch(e.head, map[string][]byte{idOne + ".json": bytes.Repeat([]byte("x"), protocol.MaxMessageBytes+1)})
		e.expect(RefUpdate{Ref: e.own, Local: tooBig, Remote: e.head}, PushPolicy{}, "exceeds")
		renamed := e.batch(e.head, map[string][]byte{idTwo + ".json": valid})
		e.expect(RefUpdate{Ref: e.own, Local: renamed, Remote: e.head}, PushPolicy{}, "holds message")
		many := map[string][]byte{}
		generator := protocol.NewIDGenerator()
		for i := 0; i <= protocol.MaxBatchMessages; i++ {
			id := generator.New()
			many[id+".json"] = rawMessage(t, id, "alex", "bob")
		}
		e.expect(RefUpdate{Ref: e.own, Local: e.batch(e.head, many), Remote: e.head}, PushPolicy{}, "batch has")
		e.expect(RefUpdate{Ref: e.own, Local: e.batch(e.head, map[string][]byte{}), Remote: e.head}, PushPolicy{}, "at least one message")
	})
	t.Run("wrong from", func(t *testing.T) {
		forged := e.batch(e.head, map[string][]byte{idThree + ".json": rawMessage(t, idThree, "bob", "alex")})
		e.expect(RefUpdate{Ref: e.own, Local: forged, Remote: e.head}, PushPolicy{}, "says it is from bob")
	})
	t.Run("registry write outside gacp admin", func(t *testing.T) {
		e.expect(RefUpdate{Ref: protocol.RegistryRef, Local: next}, PushPolicy{}, "gacp admin")
		e.expect(RefUpdate{Ref: protocol.RegistryRef, Local: next}, PushPolicy{RegistryWrite: true}, "")
		e.expect(RefUpdate{Ref: protocol.RegistryRef, Remote: next}, PushPolicy{RegistryWrite: true}, "cannot be deleted")
	})
	t.Run("unexpected namespace", func(t *testing.T) {
		for _, ref := range []string{
			"refs/heads/gacp/other",
			"refs/heads/gacp/members/alex",
			"refs/heads/gacp/members/alex/latest",
			"refs/heads/gacp/members/Bad Id/e000001",
			"refs/heads/gacp/agents/alex",
		} {
			violations, _ := e.checker.Check([]RefUpdate{{Ref: ref, Local: next}}, PushPolicy{})
			if len(violations) != 1 {
				t.Errorf("%s: want one violation, got %v", ref, violations)
			}
		}
	})
	t.Run("references outside gacp are not touched", func(t *testing.T) {
		for _, ref := range []string{"refs/heads/main", "refs/heads/gacp-docs", "refs/tags/gacp/v1"} {
			e.expect(RefUpdate{Ref: ref, Local: next}, PushPolicy{}, "")
			e.expect(RefUpdate{Ref: ref, Remote: next}, PushPolicy{}, "")
		}
	})
}

func TestPrePushJoinRequests(t *testing.T) {
	e := newCheckEnv(t)
	request := func(member string) []byte {
		data, err := protocol.JoinRequest{Member: member, Account: member, CreatedAt: "2026-12-21T10:00:00.000Z"}.Encode()
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	asFile := func(data []byte) gitx.TreeEntry {
		entry := e.blob(data)
		entry.Name = "request.json"
		return entry
	}
	ref := protocol.RequestsPrefix + "alex"
	valid := e.commit("", asFile(request("alex")))

	e.expect(RefUpdate{Ref: ref, Local: valid}, PushPolicy{}, "")
	e.expect(RefUpdate{Ref: ref, Local: valid, Remote: strings.Repeat("1", 40)}, PushPolicy{}, "cannot be updated")
	e.expect(RefUpdate{Ref: ref, Remote: valid}, PushPolicy{}, "only be deleted with gacp admin")
	e.expect(RefUpdate{Ref: ref, Remote: valid}, PushPolicy{RequestDelete: true}, "")
	e.expect(RefUpdate{Ref: protocol.RequestsPrefix + "carla", Local: valid}, PushPolicy{}, "is for alex")
	e.expect(RefUpdate{Ref: ref, Local: e.commit("", asFile([]byte("{}\n")))}, PushPolicy{}, "invalid")
	e.expect(RefUpdate{Ref: ref, Local: e.commit(e.head, asFile(request("alex")))}, PushPolicy{}, "single root commit")
	e.expect(RefUpdate{Ref: ref, Local: e.batch("", map[string][]byte{"request.json": request("alex")})}, PushPolicy{}, "only request.json")
	e.expect(RefUpdate{Ref: protocol.RequestsPrefix + "Bad Id", Local: valid}, PushPolicy{}, "not a valid join request")
}

// The client applies the same checks before every publication: with the hook
// skipped, a forbidden update never reaches git push.
func TestClientRefusesWhatTheHookRefuses(t *testing.T) {
	e := newCheckEnv(t)
	forged := e.batch(e.head, map[string][]byte{idThree + ".json": rawMessage(t, idThree, "bob", "alex")})
	_, err := e.client.push(PushPolicy{}, RefUpdate{Ref: e.own, Local: forged, Remote: e.head})
	if errorCode(err) != protocol.ErrPublishDenied || !strings.Contains(fmt.Sprint(err), "says it is from bob") {
		t.Fatalf("push of a forged message: %v", err)
	}
	if _, err := e.client.push(PushPolicy{}, RefUpdate{Ref: protocol.RegistryRef, Local: forged}); errorCode(err) != protocol.ErrPublishDenied {
		t.Fatalf("push to the registry without gacp admin: %v", err)
	}
}

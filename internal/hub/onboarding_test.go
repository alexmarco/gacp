package hub

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

func errorCode(err error) protocol.Code {
	var protocolError *protocol.Error
	if errors.As(err, &protocolError) {
		return protocolError.Code
	}
	return ""
}

func join(t *testing.T, h *testHub, home, member, account string) JoinResult {
	t.Helper()
	result, err := Join(home, JoinOptions{URL: h.url, Member: member, Account: account})
	if err != nil {
		t.Fatalf("join %s: %v", member, err)
	}
	return result
}

func openHome(t *testing.T, home string) *Client {
	t.Helper()
	client, err := Open(home, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestJoinApprovalAndFirstMessage(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"), active("bob"))
	admin, bob := h.newClient("admin"), h.newClient("bob")
	home := filepath.Join(t.TempDir(), "carla")

	result, err := Join(home, JoinOptions{URL: h.url, Member: "carla", Account: "Carla", Note: "Backend team."})
	if err != nil || result.Status != JoinRequested {
		t.Fatalf("first join: %+v %v", result, err)
	}
	if result := join(t, h, home, "carla", "Carla"); result.Status != JoinPending {
		t.Fatalf("second join: %+v", result)
	}

	requests, err := admin.Requests()
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].Member != "carla" || requests[0].Account != "Carla" || requests[0].Note != "Backend team." || requests[0].Registered {
		t.Fatalf("requests: %+v", requests)
	}

	approved, err := admin.Approve("carla")
	if err != nil {
		t.Fatal(err)
	}
	entry := approved.Entry
	if !approved.RequestDeleted || entry.Status != protocol.StatusActive || entry.Account != "Carla" || entry.ApprovedBy != "admin" {
		t.Fatalf("approve: %+v", approved)
	}
	if h.head(protocol.RequestsPrefix+"carla") != "" {
		t.Fatal("the request branch should be deleted")
	}
	// Approving again is a no-op for a member already registered.
	if _, err := admin.Approve("carla"); errorCode(err) != protocol.ErrNotFound {
		t.Fatalf("approve without request: %v", err)
	}

	// The member checks again and is registered; a new machine joins too.
	if result := join(t, h, home, "carla", ""); result.Status != JoinRegistered || result.Account != "Carla" {
		t.Fatalf("join after approval: %+v", result)
	}
	laptop := filepath.Join(t.TempDir(), "carla-laptop")
	if result := join(t, h, laptop, "carla", ""); result.Status != JoinRegistered {
		t.Fatalf("join from a second machine: %+v", result)
	}

	carla := openHome(t, home)
	sent := send(t, carla, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)
	if got := inboxIDs(t, bob); !slices.Equal(got, []string{sent.ID}) {
		t.Fatalf("bob got %v, want carla's first message", got)
	}
}

func TestRejectDeletesTheRequest(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"))
	admin := h.newClient("admin")
	join(t, h, filepath.Join(t.TempDir(), "gina"), "gina", "Gina")
	if err := admin.Reject("gina"); err != nil {
		t.Fatal(err)
	}
	if requests, err := admin.Requests(); err != nil || len(requests) != 0 {
		t.Fatalf("requests after reject: %+v %v", requests, err)
	}
	if err := admin.Reject("gina"); errorCode(err) != protocol.ErrNotFound {
		t.Fatalf("second reject: %v", err)
	}
}

func TestRevokeKeepsWhatWasPublishedBefore(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"), active("alex"), active("bob"))
	rotateAfterTwo := func(c *store.Config) { c.RotateAfterCommits = 2 }
	admin, alex, bob := h.newClient("admin"), h.newClient("alex", rotateAfterTwo), h.newClient("bob")

	m1 := send(t, alex, protocol.Message{To: []string{"bob"}}) // e000001
	m2 := send(t, alex, protocol.Message{To: []string{"bob"}}) // rotates to e000002
	e2 := protocol.StreamRef("alex", "e000002")
	revoked, err := admin.Revoke("alex")
	if err != nil {
		t.Fatal(err)
	}
	after := revoked.RevokedAfter
	if revoked.Status != protocol.StatusRevoked || revoked.RevokedBy != "admin" || after == nil || after.Ref != e2 || after.Tip != h.head(e2) {
		t.Fatalf("revoke: %+v %+v", revoked, after)
	}
	registryCommits := h.count(protocol.RegistryRef)
	if _, err := admin.Revoke("alex"); err != nil || h.count(protocol.RegistryRef) != registryCommits {
		t.Fatalf("revoking twice should change nothing: %v", err)
	}

	send(t, alex, protocol.Message{To: []string{"bob"}}) // rotates to e000003, after the revocation
	syncOK(t, bob)
	want := []string{m1.ID, m2.ID}
	if got := inboxIDs(t, bob); !slices.Equal(got, want) {
		t.Fatalf("bob got %v, want only the messages before the revocation %v", got, want)
	}

	// A member who never published is revoked with revoked_after null.
	if _, err := admin.AddMember("dave", "Dave", ""); err != nil {
		t.Fatal(err)
	}
	revoked, err = admin.Revoke("dave")
	if err != nil || revoked.RevokedAfter != nil {
		t.Fatalf("revoke dave: %+v %v", revoked, err)
	}
	dave := h.newClient("dave")
	send(t, dave, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)
	if got := inboxIDs(t, bob); !slices.Equal(got, want) {
		t.Fatalf("bob got %v after dave published", got)
	}
}

func TestConcurrentAdministrators(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"), active("admin2"))
	first, second := h.newClient("admin"), h.newClient("admin2")
	before := h.count(protocol.RegistryRef)

	interleaved := false
	testHookBeforeRegistryPush = func() error {
		testHookBeforeRegistryPush = nil
		interleaved = true
		_, err := second.AddMember("erin", "Erin", "")
		return err
	}
	t.Cleanup(func() { testHookBeforeRegistryPush = nil })
	if _, err := first.AddMember("frank", "Frank", ""); err != nil {
		t.Fatal(err)
	}
	if !interleaved || h.count(protocol.RegistryRef) != before+2 {
		t.Fatalf("both changes should land: interleaved=%v, %d new commits", interleaved, h.count(protocol.RegistryRef)-before)
	}
	snapshot, err := first.readHub()
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"admin", "admin2", "erin", "frank"} {
		if snapshot.members[member].Status != protocol.StatusActive {
			t.Errorf("%s is missing from the registry", member)
		}
	}
}

func TestOnboardingRejections(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"), active("alex"))
	admin := h.newClient("admin")
	if _, err := admin.AddMember("ruth", "Ruth", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Revoke("ruth"); err != nil {
		t.Fatal(err)
	}
	carla := filepath.Join(t.TempDir(), "carla")
	join(t, h, carla, "carla", "Carla")

	cases := []struct {
		name   string
		member string
		home   string
		acct   string
		want   protocol.Code
	}{
		{"registered for another account", "alex", "", "Mallory", protocol.ErrMemberTaken},
		{"revoked id", "ruth", "", "Ruth", protocol.ErrMemberTaken},
		{"requested by another account", "carla", "", "Mallory", protocol.ErrMemberTaken},
		{"home of another member", "dan", carla, "Dan", protocol.ErrAlreadyConfigured},
		{"invalid id", "Bad Id", "", "Bad", protocol.ErrInvalidMessage},
	}
	for _, c := range cases {
		home := c.home
		if home == "" {
			home = filepath.Join(t.TempDir(), "home")
		}
		_, err := Join(home, JoinOptions{URL: h.url, Member: c.member, Account: c.acct})
		if errorCode(err) != c.want {
			t.Errorf("%s: got %v, want %s", c.name, err, c.want)
		}
	}
	if _, err := Join(filepath.Join(t.TempDir(), "home"), JoinOptions{URL: h.url, Member: "nina"}); !errors.Is(err, ErrAccountRequired) {
		t.Errorf("join without account: %v", err)
	}

	for _, member := range []string{"alex", "ruth"} {
		if _, err := admin.AddMember(member, "Someone", ""); errorCode(err) != protocol.ErrMemberTaken {
			t.Errorf("add %s: %v", member, err)
		}
	}
	if _, err := admin.Approve("nobody"); errorCode(err) != protocol.ErrNotFound {
		t.Errorf("approve without request: %v", err)
	}
	if _, err := admin.Revoke("nobody"); errorCode(err) != protocol.ErrNotFound {
		t.Errorf("revoke unknown member: %v", err)
	}
}

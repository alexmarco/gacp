package hub

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

func statusOf(t *testing.T, c *Client) Status {
	t.Helper()
	status, err := c.Status()
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return status
}

func keysOf(t *testing.T, value any) []string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func TestStatus(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	join(t, h, filepath.Join(t.TempDir(), "dave"), "dave", "Dave")

	// Before the first sync the registry is unknown.
	if status := statusOf(t, bob); status.RegistryStatus != "unknown" || status.LastSync != nil || !status.Online {
		t.Fatalf("status before the first sync: %+v", status)
	}

	request := send(t, alex, protocol.Message{To: []string{"bob"}, Type: protocol.TypeRequest, RequiresAck: true})
	syncOK(t, bob)
	entry, _ := inboxMessage(t, bob, request.ID)
	entry.PendingAck = "processed" // an ack recorded but not yet published
	if err := bob.Store.SaveInboxEntry(entry); err != nil {
		t.Fatal(err)
	}

	status := statusOf(t, bob)
	if status.Member != "bob" || status.RegistryStatus != protocol.StatusActive || !status.Online {
		t.Fatalf("identity: %+v", status)
	}
	if status.Unread != 1 || status.PendingAcks != 1 || status.PendingBatches != 0 || status.UnsyncedChanges {
		t.Fatalf("local state: %+v", status)
	}
	if status.LastSync == nil || status.HubDataAsOf == nil {
		t.Fatalf("times: %+v", status)
	}
	if !slices.Equal(status.Requests, []string{"dave"}) {
		t.Fatalf("requests: %v", status.Requests)
	}
	if len(status.Members) != 2 || status.Members[0].Member != "alex" || status.Members[0].LastActivity == nil ||
		!slices.Equal(status.Members[0].Agents, []string{"test-agent"}) {
		t.Fatalf("members: %+v", status.Members)
	}
	if status.Problems != 0 {
		t.Fatalf("problems: %d", status.Problems)
	}

	// The hub moves: status notices without syncing.
	send(t, alex, protocol.Message{To: []string{"bob"}})
	if status := statusOf(t, bob); !status.UnsyncedChanges {
		t.Error("status should report changes on the hub that were not synced")
	}
	// Status changes nothing: the inbox and the cursors are as they were.
	if got := inboxIDs(t, bob); !slices.Equal(got, []string{request.ID}) {
		t.Errorf("status changed the inbox: %v", got)
	}
}

func TestStatusOfflineShowsTheLastKnownState(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	join(t, h, filepath.Join(t.TempDir(), "dave"), "dave", "Dave")
	send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)
	online := statusOf(t, bob)

	bob.setOnline(t, false, h.url)
	offline := statusOf(t, bob)
	state, err := bob.Store.State()
	if err != nil {
		t.Fatal(err)
	}
	if offline.Online || offline.HubDataAsOf == nil || *offline.HubDataAsOf != state.ObservedAt {
		t.Fatalf("offline times: %+v", offline)
	}
	if !slices.Equal(offline.Requests, online.Requests) || len(offline.Members) != len(online.Members) {
		t.Errorf("offline status lost the hub data: %+v", offline)
	}
	if offline.Problems != online.Problems+1 {
		t.Errorf("an unreachable hub is one problem: online %d, offline %d", online.Problems, offline.Problems)
	}
}

// The JSON of gacp status is documented in the README; keys are only added.
func TestStatusJSONIsStable(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	syncOK(t, alex)
	status := statusOf(t, alex)

	wantKeys := []string{"hub_data_as_of", "last_sync", "member", "members", "online", "pending_acks", "pending_batches",
		"problems", "registry_status", "requests", "unread", "unsynced_changes"}
	if got := keysOf(t, status); !slices.Equal(got, wantKeys) {
		t.Errorf("status keys %v, want %v", got, wantKeys)
	}
	wantMember := []string{"agents", "last_activity", "member", "status"}
	if got := keysOf(t, status.Members[0]); !slices.Equal(got, wantMember) {
		t.Errorf("member keys %v, want %v", got, wantMember)
	}
	// Lists are arrays and absent times are null, never missing.
	data, _ := json.Marshal(status)
	for _, want := range []string{`"requests":[]`, `"last_activity":null`, `"agents":[]`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("status JSON lacks %s: %s", want, data)
		}
	}
}

// With a server that refuses rewrites and deletions, no command forces a push
// or deletes a remote reference, except the join requests that gacp admin
// resolves.
func TestNoForcedPushesAndNoDeletesOutsideTheAdminFlow(t *testing.T) {
	h := newTestHub(t)
	h.git("config", "receive.denyNonFastForwards", "true")
	h.git("config", "receive.denyDeletes", "true")
	h.register(active("admin"), active("alex"), active("bob"))
	admin, laptop, desktop, bob := h.newClient("admin"), h.newClient("alex"), h.newClient("alex"), h.newClient("bob")
	withHook(t, bob)

	var pushes [][]string
	gitx.CommandHook = func(args []string) {
		if args[0] == "push" {
			pushes = append(pushes, slices.Clone(args))
		}
	}
	t.Cleanup(func() { gitx.CommandHook = nil })

	// Concurrent clients of one member reconcile instead of forcing.
	laptop.setOnline(t, false, h.url)
	desktop.setOnline(t, false, h.url)
	first := send(t, laptop, protocol.Message{To: []string{"bob"}})
	second := send(t, desktop, protocol.Message{To: []string{"bob"}, Type: protocol.TypeRequest, RequiresAck: true})
	laptop.setOnline(t, true, h.url)
	desktop.setOnline(t, true, h.url)
	syncOK(t, laptop)
	syncOK(t, desktop)
	syncOK(t, bob)
	if got := inboxIDs(t, bob); len(got) != 2 {
		t.Fatalf("bob got %v, want both messages", got)
	}
	if _, err := bob.Ack(second.ID, "processed"); err != nil {
		t.Fatal(err)
	}
	_ = first

	// The member's own repair commands.
	runDoctor(t, bob, true)
	statusOf(t, bob)

	// Administration: the server refuses to delete the request branch, and
	// the approval still stands.
	join(t, h, filepath.Join(t.TempDir(), "carla"), "carla", "Carla")
	approved, err := admin.Approve("carla")
	if err != nil || approved.RequestDeleted {
		t.Fatalf("approve against a server that refuses deletions: %+v %v", approved, err)
	}
	join(t, h, filepath.Join(t.TempDir(), "erin"), "erin", "Erin")
	if err := admin.Reject("erin"); errorCode(err) != protocol.ErrPublishDenied {
		t.Fatalf("reject against a server that refuses deletions: %v", err)
	}
	if _, err := admin.AddMember("frank", "Frank", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Revoke("frank"); err != nil {
		t.Fatal(err)
	}

	deletions := 0
	for _, args := range pushes {
		for _, arg := range args {
			switch {
			case arg == "--force" || arg == "-f" || arg == "--mirror" || arg == "--delete" || arg == "--prune" ||
				strings.HasPrefix(arg, "--force-with-lease"):
				t.Errorf("a push used %s: %v", arg, args)
			case strings.HasPrefix(arg, "+"):
				t.Errorf("a push forced a refspec: %v", args)
			case strings.HasPrefix(arg, ":"):
				deletions++
				if !strings.HasPrefix(arg, ":"+protocol.RequestsPrefix) {
					t.Errorf("a push deleted %s: %v", arg, args)
				}
			}
		}
		if !slices.Contains(args, "--no-verify") {
			t.Errorf("the client pushes with its own checks, so it skips the hook: %v", args)
		}
	}
	if deletions != 2 {
		t.Errorf("expected the two request deletions of approve and reject, got %d", deletions)
	}
	if len(pushes) < 8 {
		t.Errorf("only %d pushes were observed; the scenario did not run as intended", len(pushes))
	}
}

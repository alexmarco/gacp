package hub

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/protocol"
)

func ids(list []Finding) []string {
	var found []string
	for _, finding := range list {
		found = append(found, finding.ID)
	}
	return found
}

func TestHealthyClientHasNoFindings(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex := h.newClient("alex")
	withHook(t, alex)
	send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, alex)
	if result := runDoctor(t, alex, false); result.Problems != 0 || len(result.Findings) != 0 {
		t.Fatalf("doctor on a healthy client: %+v", result)
	}
}

func TestDR01HubUnreachable(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex := h.newClient("alex")
	syncOK(t, alex)
	alex.setOnline(t, false, h.url)

	result := runDoctor(t, alex, false)
	if len(findings(result, "DR01")) != 1 || result.Problems == 0 {
		t.Fatalf("doctor offline: %+v", result)
	}
	if len(result.Skipped) == 0 {
		t.Error("checks that need the hub listing should be reported as skipped")
	}
}

func TestDR02Hook(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	alex.Exe = "/usr/local/bin/gacp"
	repo := filepath.Join(alex.Store.Home, "hub.git")

	result := runDoctor(t, alex, false)
	if got := findings(result, "DR02"); len(got) != 1 || !got[0].Fixable || got[0].Fixed || result.Problems != 1 {
		t.Fatalf("missing hook: %+v", result)
	}
	// --fix installs it.
	if result := runDoctor(t, alex, true); result.Problems != 0 || !findings(result, "DR02")[0].Fixed {
		t.Fatalf("fix of a missing hook: %+v", result)
	}
	if _, state, _ := InspectHook(repo, alex.Exe, alex.Store.Home); state != HookCurrent {
		t.Fatalf("hook state after fix: %s", state)
	}
	// A hook for another binary is stale, and --fix updates it.
	alex.Exe = "/opt/gacp/gacp"
	if got := findings(runDoctor(t, alex, false), "DR02"); len(got) != 1 {
		t.Fatalf("stale hook not reported")
	}
	if result := runDoctor(t, alex, true); result.Problems != 0 {
		t.Fatalf("fix of a stale hook: %+v", result)
	}
	// A hook that gacp did not install is never replaced.
	path, _, _ := InspectHook(repo, alex.Exe, alex.Store.Home)
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	result = runDoctor(t, alex, true)
	got := findings(result, "DR02")
	if len(got) != 1 || got[0].Fixed || result.Problems != 1 {
		t.Fatalf("foreign hook: %+v", result)
	}
	if data, _ := os.ReadFile(path); string(data) != "#!/bin/sh\necho mine\n" {
		t.Error("a foreign hook was overwritten")
	}
}

func TestDR03RegistrationAndDR13Requests(t *testing.T) {
	h := newTestHub(t)
	h.register(active("admin"), active("ruth"))
	admin := h.newClient("admin")
	if _, err := admin.Revoke("ruth"); err != nil {
		t.Fatal(err)
	}
	carla := h.newClient("carla")
	ruth := h.newClient("ruth")

	// Not registered and not requested.
	if got := findings(runDoctor(t, carla, false), "DR03"); len(got) != 1 {
		t.Fatalf("unregistered member: %+v", got)
	}
	// Requested: the finding says it is waiting, and the admin sees it as information.
	join(t, h, filepath.Join(t.TempDir(), "carla"), "carla", "Carla")
	got := findings(runDoctor(t, carla, false), "DR03")
	if len(got) != 1 || !strings.Contains(got[0].Detail, "waiting for approval") {
		t.Fatalf("member with a pending request: %+v", got)
	}
	adminResult := runDoctor(t, admin, false)
	pending := findings(adminResult, "DR13")
	if len(pending) != 1 || pending[0].Severity != SeverityInfo || adminResult.Problems != 0 {
		t.Fatalf("pending request seen by the admin: %+v", adminResult)
	}
	// Revoked.
	if got := findings(runDoctor(t, ruth, false), "DR03"); len(got) != 1 || !strings.Contains(got[0].Detail, "revoked") {
		t.Fatalf("revoked member: %+v", got)
	}
}

func TestDR04DR05Mailbox(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	e1 := protocol.StreamRef("alex", "e000001")

	// DR04: a batch committed while offline is not published.
	alex.setOnline(t, false, h.url)
	sent := send(t, alex, protocol.Message{To: []string{"bob"}})
	alex.setOnline(t, true, h.url)
	result := runDoctor(t, alex, false)
	if got := findings(result, "DR04"); len(got) != 1 || !got[0].Fixable || result.Problems != 1 {
		t.Fatalf("unpublished batch: %+v", result)
	}
	if result := runDoctor(t, alex, true); result.Problems != 0 || !findings(result, "DR04")[0].Fixed {
		t.Fatalf("fix of DR04: %+v", result)
	}
	if h.head(e1) == "" {
		t.Fatal("--fix should have published the mailbox")
	}
	if result := syncOK(t, bob); result.Delivered != 1 || inboxIDs(t, bob)[0] != sent.ID {
		t.Fatalf("bob after the fix: %+v", result)
	}

	// DR05: the hub loses the mailbox.
	published := h.head(e1)
	h.git("update-ref", "-d", e1)
	result = runDoctor(t, alex, false)
	if got := findings(result, "DR05"); len(got) != 1 || !got[0].Fixable {
		t.Fatalf("mailbox missing from the hub: %+v", result)
	}
	if result := runDoctor(t, alex, true); result.Problems != 0 || !findings(result, "DR05")[0].Fixed {
		t.Fatalf("fix of DR05: %+v", result)
	}
	if h.head(e1) != published {
		t.Errorf("the republished mailbox is at %s, want %s", h.head(e1), published)
	}
}

func TestDR06DR11RewrittenStream(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	first := send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)

	// The hub's branch is restored from an unrelated history.
	e1 := protocol.StreamRef("alex", "e000001")
	h.rewrite(e1, map[string][]byte{idTwo + ".json": rawMessage(t, idTwo, "alex", "bob")})

	result := runDoctor(t, bob, false)
	if len(findings(result, "DR06")) != 1 || len(findings(result, "DR11")) == 0 {
		t.Fatalf("rewritten stream: %v", ids(result.Findings))
	}
	if cursors, _ := bob.Store.Cursors(); len(cursors) == 0 {
		t.Fatal("doctor without --fix must not touch the cursors")
	}

	result = runDoctor(t, bob, true)
	if !findings(result, "DR06")[0].Fixed {
		t.Fatalf("DR06 not fixed: %+v", result)
	}
	for _, finding := range findings(result, "DR11") {
		if finding.Fixed || finding.Fixable {
			t.Errorf("DR11 needs an administrator: %+v", finding)
		}
	}
	// The next sync reads the stream again without repeating delivered messages.
	syncOK(t, bob)
	want := []string{first.ID, idTwo}
	slices.Sort(want)
	if got := inboxIDs(t, bob); !slices.Equal(got, want) {
		t.Fatalf("inbox after rereading: %v, want %v", got, want)
	}
}

func TestDR07Inbox(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob := h.newClient("alex"), h.newClient("bob")
	first := send(t, alex, protocol.Message{To: []string{"bob"}})
	second := send(t, alex, protocol.Message{To: []string{"bob"}})
	syncOK(t, bob)

	db, err := sql.Open("sqlite", filepath.Join(bob.Store.Home, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// An inbox entry that the seen registry does not know.
	if _, err := db.Exec("DELETE FROM seen WHERE id = ?", first.ID); err != nil {
		t.Fatal(err)
	}
	result := runDoctor(t, bob, false)
	if got := findings(result, "DR07"); len(got) != 1 || !got[0].Fixable {
		t.Fatalf("unseen inbox entry: %+v", result)
	}
	if result := runDoctor(t, bob, true); result.Problems != 0 {
		t.Fatalf("fix of the seen registry: %+v", result)
	}
	if seen, _ := bob.Store.Seen(first.ID); !seen {
		t.Fatal("the message should be in the seen registry again")
	}

	// A damaged entry is rebuilt from the hub.
	if _, err := db.Exec("UPDATE inbox SET message = ? WHERE id = ?", []byte("garbage"), second.ID); err != nil {
		t.Fatal(err)
	}
	if got := findings(runDoctor(t, bob, false), "DR07"); len(got) != 1 {
		t.Fatalf("damaged inbox entry not reported: %+v", got)
	}
	if result := runDoctor(t, bob, true); result.Problems != 0 || !findings(result, "DR07")[0].Fixed {
		t.Fatalf("fix of a damaged entry: %+v", result)
	}
	if result := syncOK(t, bob); result.Delivered != 1 {
		t.Fatalf("the damaged message should be delivered again: %+v", result)
	}
	if entry, message := inboxMessage(t, bob, second.ID); entry.Status != "received" || message.ID != second.ID {
		t.Fatalf("rebuilt entry: %+v", entry)
	}
	want := []string{first.ID, second.ID}
	if got := inboxIDs(t, bob); !slices.Equal(got, want) {
		t.Fatalf("inbox %v, want each message once: %v", got, want)
	}
	if result := runDoctor(t, bob, false); result.Problems != 0 {
		t.Fatalf("doctor after the repair: %+v", result)
	}
}

// Problems on the hub are reported with what an administrator must do, and
// --fix never touches them, nor any reference on the hub.
func TestHubProblemsAreOnlyReported(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"), active("bob"))
	alex, bob, carla := h.newClient("alex"), h.newClient("bob"), h.newClient("carla")
	send(t, alex, protocol.Message{To: []string{"bob"}})
	send(t, carla, protocol.Message{To: []string{"bob"}}) // DR08: carla is not registered
	e1 := protocol.StreamRef("alex", "e000001")

	h.appendRaw(e1, map[string][]byte{idThree + ".json": rawMessage(t, idThree, "carla", "bob")}) // DR10: wrong from
	h.appendRaw(protocol.StreamRef("alex", "e000002"), map[string][]byte{
		idOne + ".json": rawHeader(t, idOne, "alex", map[string]string{"ref": protocol.StreamRef("alex", "e000009"), "tip": h.head(e1)}),
	}) // DR11: the epoch does not link to the previous one
	h.git("update-ref", "refs/heads/gacp/zz", h.head(e1))          // DR09: not a branch of the specification
	h.registerFile("zed.json", []byte("{}\n"))                     // DR12: invalid registry entry
	join(t, h, filepath.Join(t.TempDir(), "dave"), "dave", "Dave") // DR13: pending request

	before := h.refs()
	result := runDoctor(t, bob, false)
	want := []string{"DR08", "DR09", "DR10", "DR11", "DR12", "DR13"}
	got := ids(result.Findings)
	for _, id := range want {
		if !slices.Contains(got, id) {
			t.Errorf("%s was not reported; got %v", id, got)
		}
	}
	for _, finding := range result.Findings {
		if finding.Fixable {
			t.Errorf("%s must not be fixable", finding.ID)
		}
		if finding.Action == "" || finding.Detail == "" {
			t.Errorf("%s should explain its cause and the action: %+v", finding.ID, finding)
		}
	}
	if result.Problems == 0 {
		t.Fatal("doctor must report problems so that the command exits non-zero")
	}

	fixed := runDoctor(t, bob, true)
	for _, finding := range fixed.Findings {
		if finding.Fixed {
			t.Errorf("--fix repaired %s, which is outside its scope", finding.ID)
		}
	}
	if fixed.Problems != result.Problems {
		t.Errorf("problems changed from %d to %d", result.Problems, fixed.Problems)
	}
	if after := h.refs(); !reflect.DeepEqual(before, after) {
		t.Errorf("--fix changed the hub:\nbefore %v\nafter  %v", before, after)
	}
}

func TestFixableChecks(t *testing.T) {
	var fixable []string
	for id, info := range checkInfo {
		if info.fixable {
			fixable = append(fixable, id)
		}
	}
	sort.Strings(fixable)
	if want := []string{"DR02", "DR04", "DR05", "DR06", "DR07"}; !slices.Equal(fixable, want) {
		t.Errorf("--fix covers %v, want %v", fixable, want)
	}
	if len(checkInfo) != 13 {
		t.Errorf("%d checks defined, want DR01 to DR13", len(checkInfo))
	}
}

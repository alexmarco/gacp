package hub

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// Member ids of the end-to-end test. The prefix is what the branch restrictions
// and the cleanup match on, so the test cannot touch anything else.
const (
	e2eAdmin = "zz-e2e-admin"
	e2eAlice = "zz-e2e-alice"
	e2eBob   = "zz-e2e-bob"
	e2eFree  = protocol.HeadsPrefix + "zz-e2e-free"
)

// e2eInbox tracks what an inbox must end up holding.
type e2eInbox struct {
	client    *Client
	home      string
	delivered int
	want      map[string]bool
}

// TestE2EHost runs the client against a real Git host (spec section 18,
// question 1): two members, one of them with two clients, concurrent
// publication, epoch rotation, disconnection and restart, and the force and
// delete restrictions of spec section 16.
//
// It needs a dedicated, empty hub and a token that can manage its branch
// restrictions, and it leaves both as it found them:
//
//	GACP_E2E_HUB=git@bitbucket-personal:cave/gacp-hub-test.git
//	GACP_E2E_BITBUCKET_REPO=cave/gacp-hub-test
//	GACP_E2E_BITBUCKET_TOKEN_FILE=~/.config/.secrets/bitbucket-personal-admin
//	go test ./internal/hub -run TestE2EHost -v -timeout 30m
func TestE2EHost(t *testing.T) {
	hubURL := os.Getenv("GACP_E2E_HUB")
	repoName := os.Getenv("GACP_E2E_BITBUCKET_REPO")
	tokenFile := os.Getenv("GACP_E2E_BITBUCKET_TOKEN_FILE")
	if hubURL == "" || repoName == "" || tokenFile == "" {
		t.Skip("set GACP_E2E_HUB, GACP_E2E_BITBUCKET_REPO and GACP_E2E_BITBUCKET_TOKEN_FILE to run against a real host")
	}
	started := time.Now()
	phase := func(name string) { t.Logf("[%5.0fs] %s", time.Since(started).Seconds(), name) }

	host := newBitbucketRepository(t, repoName, tokenFile)
	scratch, err := gitx.InitBare(filepath.Join(t.TempDir(), "scratch.git"), hubURL)
	if err != nil {
		t.Fatal(err)
	}

	// The hub must be empty of GACP data: the cleanup deletes what it finds.
	phase("initial state")
	initialRefs := listRefs(t, scratch, "refs/heads/*")
	for ref := range initialRefs {
		if strings.HasPrefix(ref, protocol.HeadsPrefix) {
			t.Fatalf("the hub already has %s; run this test against an empty hub", ref)
		}
	}
	initialRules := describe(host.restrictions(t))
	t.Logf("hub refs: %v; branch restrictions: %v", slices.Sorted(maps.Keys(initialRefs)), initialRules)

	// Cleanup steps run in reverse order: lift the rules, delete the refs, then
	// check that the hub is as it was.
	var created []restriction
	t.Cleanup(func() {
		phase("cleanup: checking the final state")
		if after := listRefs(t, scratch, "refs/heads/*"); !maps.Equal(after, initialRefs) {
			t.Errorf("the hub's branches are not as they were:\nbefore %v\nafter  %v", initialRefs, after)
		}
		if after := describe(host.restrictions(t)); !slices.Equal(after, initialRules) {
			t.Errorf("the branch restrictions are not as they were:\nbefore %v\nafter  %v", initialRules, after)
		}
	})
	t.Cleanup(func() {
		phase("cleanup: deleting test branches")
		var deletions []string
		for ref := range listRefs(t, scratch, protocol.HeadsPrefix+"*") {
			if ref == protocol.RegistryRef || strings.Contains(ref, "/zz-e2e-") {
				deletions = append(deletions, ":"+ref)
			} else {
				t.Errorf("unexpected branch %s was left on the hub and is not deleted", ref)
			}
		}
		if len(deletions) == 0 {
			return
		}
		slices.Sort(deletions)
		var results []gitx.PushResult
		retryRemote(t, "deleting test branches", func() (err error) {
			results, err = scratch.Push(deletions...)
			return err
		})
		for _, result := range results {
			if result.Status != gitx.PushAccepted {
				t.Errorf("could not delete %s: %+v", result.Ref, result)
			}
		}
	})
	t.Cleanup(func() {
		phase("cleanup: lifting branch restrictions")
		for _, rule := range created {
			host.lift(t, rule.ID)
		}
	})

	phase("branch restrictions (H4, H5)")
	for _, pattern := range []string{"gacp/members/zz-e2e-*", protocol.RegistryRef[len("refs/heads/"):]} {
		for _, kind := range []string{"force", "delete"} {
			created = append(created, host.restrict(t, kind, pattern))
		}
	}

	// Onboarding: alice joins from two machines, bob is added by the administrator.
	phase("onboarding")
	newHome := func(name string) string { return filepath.Join(t.TempDir(), name) }
	adminHome := newHome("admin")
	if _, err := store.Init(adminHome, store.Config{Hub: hubURL, Member: e2eAdmin}); err != nil {
		t.Fatal(err)
	}
	admin := openHome(t, adminHome)

	laptopHome, desktopHome, bobHome := newHome("laptop"), newHome("desktop"), newHome("bob")
	joinOptions := JoinOptions{URL: hubURL, Member: e2eAlice, Account: e2eAlice}
	var joined JoinResult
	retryRemote(t, "join of the laptop", func() (err error) { joined, err = Join(laptopHome, joinOptions); return err })
	if joined.Status != JoinRequested {
		t.Fatalf("join of the laptop: %+v", joined)
	}
	var approved ApproveResult
	retryRemote(t, "approval of alice", func() (err error) { approved, err = admin.Approve(e2eAlice); return err })
	if !approved.RequestDeleted {
		t.Errorf("the host kept the join request after the approval: %+v", approved)
	}
	retryRemote(t, "join of the desktop", func() (err error) { joined, err = Join(desktopHome, joinOptions); return err })
	if joined.Status != JoinRegistered {
		t.Fatalf("join of the desktop after the approval: %+v", joined)
	}
	retryRemote(t, "adding bob", func() error { _, err := admin.AddMember(e2eBob, e2eBob, ""); return err })
	if _, err := store.Init(bobHome, store.Config{Hub: hubURL, Member: e2eBob}); err != nil {
		t.Fatal(err)
	}

	open := func(home, agent string) *Client {
		client, err := Open(home, agent)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(client.Close)
		return client
	}
	laptop := &e2eInbox{client: open(laptopHome, "laptop"), home: laptopHome, want: map[string]bool{}}
	desktop := &e2eInbox{client: open(desktopHome, "desktop"), home: desktopHome, want: map[string]bool{}}
	bob := &e2eInbox{client: open(bobHome, "bob"), home: bobHome, want: map[string]bool{}}
	// A low threshold makes the laptop rotate its epoch within a few messages.
	laptop.client.Store.Config.RotateAfterCommits = 3

	alice := []*e2eInbox{laptop, desktop}
	// publish sends a message from c and records who must receive it.
	publish := func(c *e2eInbox, message protocol.Message, to ...*e2eInbox) string {
		t.Helper()
		message.To = []string{e2eAlice}
		if len(to) > 0 && to[0] == bob {
			message.To = []string{e2eBob}
		}
		id := send(t, c.client, message).ID
		for _, inbox := range to {
			inbox.want[id] = true
		}
		return id
	}
	toBob := []*e2eInbox{bob}
	synced := func(c *e2eInbox) SyncResult {
		t.Helper()
		result := syncRetry(t, c.client)
		if len(result.Warnings) > 0 {
			t.Errorf("sync of %s reported warnings: %+v", c.client.member, result.Warnings)
		}
		c.delivered += result.Delivered
		return result
	}

	// 1. Both clients of alice write while disconnected and then publish at once.
	phase("concurrent publication of two clients of one member")
	laptop.client.setOnline(t, false, hubURL)
	desktop.client.setOnline(t, false, hubURL)
	for range 3 {
		publish(laptop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
		publish(desktop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	}
	request := publish(laptop, protocol.Message{Type: protocol.TypeRequest, RequiresAck: true}, toBob...)
	laptop.client.setOnline(t, true, hubURL)
	desktop.client.setOnline(t, true, hubURL)

	var wg sync.WaitGroup
	outcomes := make([]struct {
		result SyncResult
		err    error
	}, len(alice))
	for i, inbox := range alice {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcomes[i].err = retryOperation(func() (err error) { outcomes[i].result, err = inbox.client.Sync(); return err }, nil)
		}()
	}
	wg.Wait()
	for i, inbox := range alice {
		if outcomes[i].err != nil || outcomes[i].result.Pending != 0 || len(outcomes[i].result.Warnings) > 0 {
			t.Fatalf("concurrent sync of %s: %+v, %v", inbox.client.agentName(), outcomes[i].result, outcomes[i].err)
		}
		inbox.delivered += outcomes[i].result.Delivered
	}
	// A second round settles anything the first one could only see after the other published.
	for _, inbox := range alice {
		if result := synced(inbox); result.Pending != 0 {
			t.Fatalf("%s still has pending batches: %+v", inbox.client.agentName(), result)
		}
	}

	// 2. bob receives all of it, acknowledges the request and answers.
	phase("delivery, acknowledgement and reply")
	if result := synced(bob); result.Delivered != 7 {
		t.Fatalf("bob received %d messages, want 7", result.Delivered)
	}
	retryRemote(t, "ack of the request", func() error { _, err := bob.client.Ack(request, "processed"); return err })
	reply := publish(bob, protocol.Message{Type: protocol.TypeResponse, ReplyTo: request}, alice...)
	for _, inbox := range alice {
		synced(inbox)
	}

	// 3. alice's laptop fills an epoch while the desktop is disconnected.
	phase("epoch rotation with a stale second client")
	desktop.client.setOnline(t, false, hubURL)
	late := publish(desktop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	for range 4 {
		publish(laptop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	}
	if epochs := listRefs(t, scratch, protocol.MembersPrefix+e2eAlice+"/*"); len(epochs) < 2 {
		t.Fatalf("alice's laptop did not rotate its epoch: %v", epochs)
	}
	desktop.client.setOnline(t, true, hubURL)
	if result := synced(desktop); result.Pending != 0 {
		t.Fatalf("the desktop could not publish its late batch %s: %+v", late, result)
	}
	if result := synced(bob); result.Delivered != 5 {
		t.Fatalf("bob received %d messages across the epoch change, want 5", result.Delivered)
	}

	// 4. bob loses the connection and restarts; the laptop restarts with unpublished work.
	phase("disconnection and restart")
	bob.client.setOnline(t, false, hubURL)
	publish(laptop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	publish(laptop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	if result, err := bob.client.Sync(); errorCode(err) != protocol.ErrRemoteUnavailable || result.Delivered != 0 {
		t.Fatalf("bob's sync without a connection: %+v, %v", result, err)
	}
	bob.client.Close()
	bob.client = open(bobHome, "bob")
	bob.client.setOnline(t, true, hubURL)

	laptop.client.setOnline(t, false, hubURL)
	publish(laptop, protocol.Message{Type: protocol.TypeMessage}, toBob...)
	laptop.client.Close()
	laptop.client = open(laptopHome, "laptop")
	laptop.client.Store.Config.RotateAfterCommits = 3
	laptop.client.setOnline(t, true, hubURL)
	if result := synced(laptop); result.Pending != 0 {
		t.Fatalf("the restarted laptop did not publish its pending message: %+v", result)
	}
	if result := synced(bob); result.Delivered != 3 {
		t.Fatalf("restarted bob received %d messages, want 3", result.Delivered)
	}
	for _, inbox := range alice {
		synced(inbox)
	}

	// 5. The host refuses what section 16 asks it to refuse.
	phase("host rules: force push and deletion are refused")
	aliceRef := protocol.StreamRef(e2eAlice, "e000001")
	foreign := e2eCommit(t, scratch)
	refused := func(what string, ref string, args ...string) {
		t.Helper()
		before := listRefs(t, scratch, ref)
		out, err := rawGit(scratch.Dir, append([]string{"push", "--porcelain", "--no-verify", "origin"}, args...)...)
		if err == nil || !strings.Contains(out, "rejected") {
			t.Errorf("the host did not refuse %s on %s (err %v):\n%s", what, ref, err, out)
		} else {
			t.Logf("%s on %s refused by the host: %s", what, ref, firstLine(out, "rejected"))
		}
		if after := listRefs(t, scratch, ref); !maps.Equal(before, after) {
			t.Errorf("%s changed %s: %v -> %v", what, ref, before, after)
		}
	}
	refused("a force push", aliceRef, "+"+foreign+":"+aliceRef)
	refused("a deletion", aliceRef, ":"+aliceRef)
	refused("a force push", protocol.RegistryRef, "+"+foreign+":"+protocol.RegistryRef)
	refused("a deletion", protocol.RegistryRef, ":"+protocol.RegistryRef)

	// Control: outside the restricted patterns the same operations are allowed,
	// so the refusals above come from the rules and not from something else.
	other := e2eCommit(t, scratch, "control")
	for _, args := range [][]string{{foreign + ":" + e2eFree}, {"+" + other + ":" + e2eFree}, {":" + e2eFree}} {
		if out, err := rawGit(scratch.Dir, append([]string{"push", "--porcelain", "--no-verify", "origin"}, args...)...); err != nil {
			t.Fatalf("control push %v was refused: %v\n%s", args, err, out)
		}
	}

	// 6. Nothing lost, nothing twice, nothing wrong.
	phase("final checks")
	for _, inbox := range []*e2eInbox{laptop, desktop, bob} {
		if result := synced(inbox); result.Delivered != 0 {
			t.Errorf("%s: a sync with nothing new delivered %d messages", inbox.client.agentName(), result.Delivered)
		}
	}
	// The acknowledgements bob published are addressed to alice as well.
	entries, err := bob.client.Store.Inbox()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		for _, ackID := range entry.Acks {
			laptop.want[ackID], desktop.want[ackID] = true, true
		}
	}
	laptop.want[reply], desktop.want[reply] = true, true
	for name, inbox := range map[string]*e2eInbox{"laptop": laptop, "desktop": desktop, "bob": bob} {
		got := inboxIDs(t, inbox.client)
		slices.Sort(got)
		want := slices.Sorted(maps.Keys(inbox.want))
		if !slices.Equal(got, want) {
			t.Errorf("%s inbox differs from what was sent:\n got %d: %v\nwant %d: %v", name, len(got), got, len(want), want)
		}
		if inbox.delivered != len(got) {
			t.Errorf("%s: %d deliveries were counted for %d messages", name, inbox.delivered, len(got))
		}
		var result DoctorResult
		retryRemote(t, "doctor of "+name, func() (err error) { result, err = inbox.client.Doctor(false); return err })
		if result.Problems != 0 {
			t.Errorf("doctor found problems for %s: %+v", name, result.Findings)
		}
	}
	t.Logf("messages in the inboxes: laptop %d, desktop %d, bob %d", len(laptop.want), len(desktop.want), len(bob.want))
}

// agentName names a client in failure messages.
func (c *Client) agentName() string { return c.member + "/" + c.Agent }

// e2eCommit makes a commit with an empty tree and no parent in the scratch
// repository. Different notes give unrelated commits.
func e2eCommit(t *testing.T, repo *gitx.Repo, note ...string) string {
	t.Helper()
	tree, err := repo.MakeTree(nil)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitTree(tree, "", "e2e "+strings.Join(note, " "), gitx.Identity{Name: "e2e", Email: "e2e@gacp.invalid", When: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

// firstLine returns the first line of out that contains marker.
func firstLine(out, marker string) string {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, marker) {
			return strings.TrimSpace(line)
		}
	}
	return strings.TrimSpace(out)
}

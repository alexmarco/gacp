package hub

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// testHub is a bare repository playing the role of the remote hub.
type testHub struct {
	t   *testing.T
	url string
	// scratch is a repository used to write to the hub directly, as an
	// administrator or a misbehaving client would.
	scratch *gitx.Repo
}

func newTestHub(t *testing.T) *testHub {
	t.Helper()
	url := filepath.Join(t.TempDir(), "hub.git")
	if out, err := exec.Command("git", "init", "--bare", "--quiet", url).CombinedOutput(); err != nil {
		t.Fatalf("git init: %s", out)
	}
	scratch, err := gitx.InitBare(filepath.Join(t.TempDir(), "scratch.git"), url)
	if err != nil {
		t.Fatal(err)
	}
	return &testHub{t: t, url: url, scratch: scratch}
}

var adminIdentity = gitx.Identity{Name: "admin", Email: "admin@gacp.invalid", When: time.Unix(1766300000, 0)}

// register writes registry entries (a full snapshot) to gacp/registry.
func (h *testHub) register(entries ...map[string]any) {
	h.t.Helper()
	repo := h.scratch
	parent := h.fetch(protocol.RegistryRef)
	files := map[string]gitx.TreeEntry{}
	if parent != "" {
		objects, err := repo.Objects()
		if err != nil {
			h.t.Fatal(err)
		}
		existing, err := objects.ReadTree(parent + ":members")
		objects.Close()
		if err != nil {
			h.t.Fatal(err)
		}
		for _, entry := range existing {
			files[entry.Name] = gitx.TreeEntry{Mode: entry.Mode, Type: "blob", ID: entry.ID, Name: entry.Name}
		}
	}
	for _, entry := range entries {
		document := map[string]any{
			"protocol": "gacp", "version": "0.1", "kind": "member",
			"account": entry["member"], "status": "active",
			"approved_at": "2026-12-21T10:00:00Z", "approved_by": "admin",
		}
		for key, value := range entry {
			document[key] = value
		}
		data, err := json.MarshalIndent(document, "", "  ")
		if err != nil {
			h.t.Fatal(err)
		}
		data = append(data, '\n')
		if _, err := protocol.DecodeRegistryEntry(data); err != nil {
			h.t.Fatalf("test registry entry is invalid: %v", err)
		}
		blob, err := repo.HashObject(data)
		if err != nil {
			h.t.Fatal(err)
		}
		name := entry["member"].(string) + ".json"
		files[name] = gitx.TreeEntry{Mode: "100644", Type: "blob", ID: blob, Name: name}
	}
	var list []gitx.TreeEntry
	for _, entry := range files {
		list = append(list, entry)
	}
	h.commitAndPush(protocol.RegistryRef, parent, "members", list)
}

func active(member string) map[string]any { return map[string]any{"member": member} }

// fetch downloads ref into the scratch repository and returns its head.
func (h *testHub) fetch(ref string) string {
	h.t.Helper()
	remote, err := h.scratch.LsRemote(ref)
	if err != nil {
		h.t.Fatal(err)
	}
	if remote[ref] == "" {
		return ""
	}
	if err := h.scratch.Fetch("+" + ref + ":" + ref); err != nil {
		h.t.Fatal(err)
	}
	return remote[ref]
}

func (h *testHub) commitAndPush(ref, parent, dir string, entries []gitx.TreeEntry) string {
	h.t.Helper()
	inner, err := h.scratch.MakeTree(entries)
	if err != nil {
		h.t.Fatal(err)
	}
	root, err := h.scratch.MakeTree([]gitx.TreeEntry{{Mode: "040000", Type: "tree", ID: inner, Name: dir}})
	if err != nil {
		h.t.Fatal(err)
	}
	commit, err := h.scratch.CommitTree(root, parent, "test", adminIdentity)
	if err != nil {
		h.t.Fatal(err)
	}
	if err := h.scratch.SetRef(ref, commit); err != nil {
		h.t.Fatal(err)
	}
	results, err := h.scratch.Push(ref + ":" + ref)
	if err != nil || results[0].Status != gitx.PushAccepted {
		h.t.Fatalf("push %s: %+v %v", ref, results, err)
	}
	return commit
}

// appendRaw publishes message files on top of a stream, bypassing the client.
func (h *testHub) appendRaw(ref string, files map[string][]byte) string {
	h.t.Helper()
	parent := h.fetch(ref)
	var entries []gitx.TreeEntry
	for name, data := range files {
		blob, err := h.scratch.HashObject(data)
		if err != nil {
			h.t.Fatal(err)
		}
		entries = append(entries, gitx.TreeEntry{Mode: "100644", Type: "blob", ID: blob, Name: name})
	}
	return h.commitAndPush(ref, parent, "messages", entries)
}

func (h *testHub) head(ref string) string {
	h.t.Helper()
	remote, err := h.scratch.LsRemote(ref)
	if err != nil {
		h.t.Fatal(err)
	}
	return remote[ref]
}

func (h *testHub) count(ref string) int {
	h.t.Helper()
	head := h.fetch(ref)
	if head == "" {
		return 0
	}
	count, err := h.scratch.CountCommits(head)
	if err != nil {
		h.t.Fatal(err)
	}
	return count
}

// newClient configures a client of member against the hub.
func (h *testHub) newClient(member string, config ...func(*store.Config)) *Client {
	h.t.Helper()
	cfg := store.Config{Hub: h.url, Member: member}
	for _, apply := range config {
		apply(&cfg)
	}
	home := filepath.Join(h.t.TempDir(), member)
	if _, err := store.Init(home, cfg); err != nil {
		h.t.Fatal(err)
	}
	client, err := Open(home, "test-agent")
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(client.Close)
	return client
}

// setOnline points the client at the hub, or at a path that does not exist.
func (c *Client) setOnline(t *testing.T, online bool, hubURL string) {
	t.Helper()
	url := hubURL
	if !online {
		url = filepath.Join(t.TempDir(), "unreachable.git")
	}
	if out, err := exec.Command("git", "--git-dir="+c.repo.Dir, "config", "remote.origin.url", url).CombinedOutput(); err != nil {
		t.Fatalf("git config: %s", out)
	}
}

func send(t *testing.T, c *Client, message protocol.Message) SendResult {
	t.Helper()
	if message.Type == "" {
		message.Type = protocol.TypeMessage
	}
	if message.Body == nil && message.Type != protocol.TypeEvent {
		message.Body = &protocol.Body{Format: "text/plain", Content: "hello"}
	}
	result, err := c.Send(message)
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	return result
}

func syncOK(t *testing.T, c *Client) SyncResult {
	t.Helper()
	result, err := c.Sync()
	if err != nil {
		t.Fatalf("sync of %s: %v (warnings %+v)", c.member, err, result.Warnings)
	}
	return result
}

func inboxIDs(t *testing.T, c *Client) []string {
	t.Helper()
	entries, err := c.Store.Inbox()
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	return ids
}

func inboxMessage(t *testing.T, c *Client, id string) (store.InboxEntry, protocol.Message) {
	t.Helper()
	entry, err := c.Store.InboxEntry(id)
	if err != nil {
		t.Fatal(err)
	}
	message, err := entry.Decoded()
	if err != nil {
		t.Fatal(err)
	}
	return entry, message
}

func hasWarning(result SyncResult, code protocol.Code) bool {
	for _, warning := range result.Warnings {
		if warning.Code == code {
			return true
		}
	}
	return false
}

// rawMessage builds a valid serialized message from member.
func rawMessage(t *testing.T, id, from string, to ...string) []byte {
	t.Helper()
	data, err := protocol.Message{
		Protocol: "gacp", Version: "0.1", ID: id, From: from, To: to, Type: protocol.TypeMessage,
		CreatedAt: "2026-12-21T10:00:00.000Z", Body: &protocol.Body{Format: "text/plain", Content: "raw"},
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// git runs a git command directly in the hub repository, as an administrator
// of the server would.
func (h *testHub) git(args ...string) string {
	h.t.Helper()
	out, err := exec.Command("git", append([]string{"--git-dir=" + h.url}, args...)...).CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

// rewrite points ref at a new, unrelated history made of files: what restoring
// a branch from an old copy, or a forced push, would do.
func (h *testHub) rewrite(ref string, files map[string][]byte) {
	h.t.Helper()
	var entries []gitx.TreeEntry
	for name, data := range files {
		blob, err := h.scratch.HashObject(data)
		if err != nil {
			h.t.Fatal(err)
		}
		entries = append(entries, gitx.TreeEntry{Mode: "100644", Type: "blob", ID: blob, Name: name})
	}
	commit := h.commitAndPush("refs/heads/zz-rewrite", "", "messages", entries)
	h.git("update-ref", ref, commit)
	h.git("update-ref", "-d", "refs/heads/zz-rewrite")
}

// registerFile writes one raw file under members/ in the registry, valid or not.
func (h *testHub) registerFile(name string, data []byte) {
	h.t.Helper()
	parent := h.fetch(protocol.RegistryRef)
	files := map[string]gitx.TreeEntry{}
	if parent != "" {
		objects, err := h.scratch.Objects()
		if err != nil {
			h.t.Fatal(err)
		}
		existing, err := objects.ReadTree(parent + ":members")
		objects.Close()
		if err != nil {
			h.t.Fatal(err)
		}
		for _, entry := range existing {
			files[entry.Name] = gitx.TreeEntry{Mode: entry.Mode, Type: "blob", ID: entry.ID, Name: entry.Name}
		}
	}
	blob, err := h.scratch.HashObject(data)
	if err != nil {
		h.t.Fatal(err)
	}
	files[name] = gitx.TreeEntry{Mode: "100644", Type: "blob", ID: blob, Name: name}
	var list []gitx.TreeEntry
	for _, entry := range files {
		list = append(list, entry)
	}
	h.commitAndPush(protocol.RegistryRef, parent, "members", list)
}

// refs lists everything under refs/heads/gacp/ on the hub.
func (h *testHub) refs() map[string]string {
	h.t.Helper()
	refs, err := h.scratch.LsRemote(protocol.HeadsPrefix + "*")
	if err != nil {
		h.t.Fatal(err)
	}
	return refs
}

// rawHeader builds an epoch.opened header; previous is the previous_epoch
// value, or nil for none.
func rawHeader(t *testing.T, id, from string, previous any) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"protocol_versions": []string{"0.1"}, "previous_epoch": previous})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := protocol.Message{
		Protocol: "gacp", Version: "0.1", ID: id, From: from, To: []string{"*"}, Type: protocol.TypeEvent,
		Event: protocol.EventEpochOpened, CreatedAt: "2026-12-21T10:00:00.000Z", Data: data,
	}.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// withHook gives the client a binary path and installs its hook.
func withHook(t *testing.T, c *Client) {
	t.Helper()
	c.Exe = "/usr/local/bin/gacp"
	if _, _, err := InstallHook(filepath.Join(c.Store.Home, "hub.git"), c.Exe, c.Store.Home); err != nil {
		t.Fatal(err)
	}
}

func findings(result DoctorResult, id string) []Finding {
	var matching []Finding
	for _, finding := range result.Findings {
		if finding.ID == id {
			matching = append(matching, finding)
		}
	}
	return matching
}

func runDoctor(t *testing.T, c *Client, fix bool) DoctorResult {
	t.Helper()
	result, err := c.Doctor(fix)
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	return result
}

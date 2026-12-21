package gitx

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %s", out)
	}
	return dir
}

func newClient(t *testing.T, remote string) *Repo {
	t.Helper()
	repo, err := InitBare(filepath.Join(t.TempDir(), "hub.git"), remote)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func commitFile(t *testing.T, repo *Repo, parent, name, content string) string {
	t.Helper()
	blob, err := repo.HashObject([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	inner, err := repo.MakeTree([]TreeEntry{{Mode: "100644", Type: "blob", ID: blob, Name: name}})
	if err != nil {
		t.Fatal(err)
	}
	root, err := repo.MakeTree([]TreeEntry{{Mode: "040000", Type: "tree", ID: inner, Name: "messages"}})
	if err != nil {
		t.Fatal(err)
	}
	commit, err := repo.CommitTree(root, parent, "gacp: 1 messages", Identity{Name: "alex", Email: "alex@gacp.invalid", When: time.Unix(1766300000, 0)})
	if err != nil {
		t.Fatal(err)
	}
	return commit
}

func TestObjectsCommitsRefsAndPush(t *testing.T) {
	remote := newRemote(t)
	a := newClient(t, remote)
	const ref = "refs/heads/gacp/members/alex/e000001"

	first := commitFile(t, a, "", "one.json", "{}\n")
	second := commitFile(t, a, first, "two.json", "{\"n\":2}\n")
	if err := a.UpdateRef(ref, second, ""); err != nil {
		t.Fatal(err)
	}
	if err := a.UpdateRef(ref, first, first); err == nil {
		t.Fatal("compare-and-swap with a stale old value must fail")
	}

	objects, err := a.Objects()
	if err != nil {
		t.Fatal(err)
	}
	defer objects.Close()
	commit, err := objects.ReadCommit(second)
	if err != nil {
		t.Fatal(err)
	}
	if len(commit.Parents) != 1 || commit.Parents[0] != first || commit.Committed.Unix() != 1766300000 {
		t.Errorf("unexpected commit: %+v", commit)
	}
	entries, err := objects.ReadTree(second + ":messages")
	if err != nil || len(entries) != 1 || entries[0].Name != "two.json" {
		t.Fatalf("entries=%+v err=%v", entries, err)
	}
	if _, blob, err := objects.Read(entries[0].ID); err != nil || string(blob) != "{\"n\":2}\n" {
		t.Errorf("blob=%q err=%v", blob, err)
	}
	if entries, err := objects.ReadTree(second + ":missing"); err != nil || entries != nil {
		t.Errorf("missing tree: entries=%v err=%v", entries, err)
	}
	if _, err := objects.ReadBlob(entries[0].ID, 3); !errors.Is(err, ErrTooLarge) {
		t.Errorf("expected ErrTooLarge, got %v", err)
	}
	if blob, err := objects.ReadBlob(entries[0].ID, 100); err != nil || len(blob) != 8 {
		t.Errorf("the reader must stay usable after skipping a large blob: %q %v", blob, err)
	}

	commits, err := a.FirstParentCommits("", second)
	if err != nil || len(commits) != 2 || commits[0] != first {
		t.Errorf("commits=%v err=%v", commits, err)
	}
	if ok, _ := a.IsAncestor(first, second); !ok {
		t.Error("first must be an ancestor of second")
	}

	results, err := a.Push(ref + ":" + ref)
	if err != nil || results[0].Status != PushAccepted {
		t.Fatalf("push: %+v %v", results, err)
	}
	results, err = a.Push(ref + ":" + ref)
	if err != nil || results[0].Status != PushAccepted {
		t.Fatalf("repeated push must be harmless: %+v %v", results, err)
	}

	// A second client with unrelated history is rejected as non-fast-forward.
	b := newClient(t, remote)
	other := commitFile(t, b, "", "three.json", "{}\n")
	if err := b.UpdateRef(ref, other, ""); err != nil {
		t.Fatal(err)
	}
	results, err = b.Push(ref + ":" + ref)
	if err != nil || results[0].Status != PushNonFF {
		t.Fatalf("expected non-fast-forward: %+v %v", results, err)
	}

	heads, err := b.LsRemote("refs/heads/gacp/*")
	if err != nil || heads[ref] != second {
		t.Fatalf("ls-remote: %v %v", heads, err)
	}
	if err := b.Fetch("+refs/heads/gacp/*:refs/remotes/gacp/*"); err != nil {
		t.Fatal(err)
	}
	if id, _ := b.ResolveRef("refs/remotes/gacp/members/alex/e000001"); id != second {
		t.Errorf("fetched ref points at %q", id)
	}
}

func TestRemoteErrors(t *testing.T) {
	repo := newClient(t, filepath.Join(t.TempDir(), "does-not-exist.git"))
	_, err := repo.LsRemote("refs/heads/*")
	var remoteErr *RemoteError
	if err == nil || !strings.Contains(err.Error(), "ls-remote") {
		t.Fatalf("expected a remote error, got %v", err)
	}
	if _, ok := err.(*RemoteError); !ok {
		t.Errorf("error type %T, want %T", err, remoteErr)
	}
}

func TestParsePorcelain(t *testing.T) {
	out := "To origin\n" +
		"=\trefs/heads/a:refs/heads/a\t[up to date]\n" +
		"!\trefs/heads/b:refs/heads/b\t[rejected] (fetch first)\n" +
		"!\trefs/heads/c:refs/heads/c\t[remote rejected] (pre-receive hook declined)\n" +
		"*\trefs/heads/d:refs/heads/d\t[new branch]\n" +
		"-\t:refs/heads/e\t[deleted]\n" +
		"!\trefs/heads/f:refs/heads/f\t[remote rejected] (reference already exists)\n" +
		"Done\n"
	results := parsePorcelain(out)
	want := map[string]PushStatus{"refs/heads/a": PushAccepted, "refs/heads/b": PushNonFF, "refs/heads/c": PushRejected, "refs/heads/d": PushAccepted, "refs/heads/e": PushAccepted, "refs/heads/f": PushNonFF}
	for ref, status := range want {
		if results[ref].Status != status {
			t.Errorf("%s: status %v, want %v", ref, results[ref].Status, status)
		}
	}
}

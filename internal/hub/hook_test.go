package hub

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/protocol"
)

func TestInstallHook(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	repo := filepath.Join(alex.Store.Home, "hub.git")
	exe, home := "/opt/my tools/gacp", alex.Store.Home

	path, result, err := InstallHook(repo, exe, home)
	if err != nil || result != HookInstalled {
		t.Fatalf("install: %q %v", result, err)
	}
	script, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(script), "#!/bin/sh\n") || !strings.Contains(string(script), "'/opt/my tools/gacp' hook pre-push \"$@\"") {
		t.Errorf("script:\n%s", script)
	}
	if _, result, _ := InstallHook(repo, exe, home); result != HookCurrent {
		t.Errorf("reinstall: %s", result)
	}

	// A hook that gacp did not install is left alone and the error says what to add.
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err = InstallHook(repo, exe, home)
	var protocolError *protocol.Error
	if !errors.As(err, &protocolError) || protocolError.Code != protocol.ErrHookExists || !strings.Contains(protocolError.Run, "hook pre-push") {
		t.Fatalf("foreign hook: %v", err)
	}
	if data, _ := os.ReadFile(path); string(data) != "#!/bin/sh\necho mine\n" {
		t.Error("a foreign hook was overwritten")
	}
}

// core.hooksPath moves the hooks directory; the hook goes where git looks.
func TestInstallHookHonorsCoreHooksPath(t *testing.T) {
	repo := t.TempDir()
	shared := filepath.Join(t.TempDir(), "shared-hooks")
	for _, args := range [][]string{{"init", "-q", repo}, {"-C", repo, "config", "core.hooksPath", shared}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	path, _, err := InstallHook(repo, "/bin/gacp", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Compare the directories themselves: Windows may name one temp directory
	// with its short and its long path.
	installed, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(shared)
	if err != nil || !os.SameFile(installed, want) {
		t.Errorf("hook installed in %s, want %s", filepath.Dir(path), shared)
	}
}

// The entry point git calls: references outside gacp/ never open the state
// directory, and the rest go through the same checks as the client.
func TestCheckPrePush(t *testing.T) {
	e := newCheckEnv(t)
	home, repoDir := e.client.Store.Home, e.client.repo.Dir
	zero := strings.Repeat("0", 40)
	forged := e.batch(e.head, map[string][]byte{idThree + ".json": rawMessage(t, idThree, "bob", "alex")})
	line := func(ref, local, remote string) string {
		return "refs/heads/work " + local + " " + ref + " " + remote + "\n"
	}

	violations, err := CheckPrePush(strings.NewReader(line("refs/heads/main", forged, zero)), repoDir, filepath.Join(t.TempDir(), "no-state"))
	if err != nil || len(violations) != 0 {
		t.Fatalf("a push outside gacp/ must be ignored without needing a state directory: %v %v", violations, err)
	}
	violations, err = CheckPrePush(strings.NewReader(line(e.own, forged, e.head)), repoDir, home)
	if err != nil || len(violations) != 1 || !strings.Contains(violations[0].Reason, "says it is from bob") {
		t.Fatalf("forged message: %v %v", violations, err)
	}
	violations, err = CheckPrePush(strings.NewReader(line(protocol.RegistryRef, zero, e.head)), repoDir, home)
	if err != nil || len(violations) != 1 {
		t.Fatalf("deleting the registry: %v %v", violations, err)
	}
	violations, err = CheckPrePush(strings.NewReader(line(e.own, e.head, e.head)), repoDir, home)
	if err != nil || len(violations) != 0 {
		t.Fatalf("a push with nothing new: %v %v", violations, err)
	}
}

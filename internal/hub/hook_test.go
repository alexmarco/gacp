package hub

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

func hookWarnings(result SyncResult) []Warning {
	var found []Warning
	for _, warning := range result.Warnings {
		if warning.Code == warningHook {
			found = append(found, warning)
		}
	}
	return found
}

// Every sync checks the hook (DR02, spec 14.3) and warns without failing.
func TestSyncChecksTheHook(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	repo := filepath.Join(alex.Store.Home, "hub.git")

	expectWarning := func(want string) {
		t.Helper()
		got := hookWarnings(syncOK(t, alex))
		if len(got) != 1 || !strings.Contains(got[0].Message, want) {
			t.Fatalf("hook warnings %+v, want one mentioning %q", got, want)
		}
	}

	// A client without a binary path, such as a library caller, is not checked.
	if got := hookWarnings(syncOK(t, alex)); len(got) != 0 {
		t.Fatalf("warning without a binary path: %+v", got)
	}

	alex.Exe = "/opt/gacp/gacp"
	expectWarning("not installed")

	path, _, err := InstallHook(repo, alex.Exe, alex.Store.Home)
	if err != nil {
		t.Fatal(err)
	}
	// With the hook where git puts it, the check is a file read: no git process.
	count := countProcesses(t, func() {
		if got := hookWarnings(syncOK(t, alex)); len(got) != 0 {
			t.Errorf("warning with a current hook: %+v", got)
		}
	})
	if slices.Contains(count.commands, "-C") {
		t.Errorf("the hook check started a git process: %v", count.commands)
	}

	alex.Exe = "/opt/other/gacp"
	expectWarning("out of date")
	alex.Exe = "/opt/gacp/gacp"

	if err := os.WriteFile(path, []byte("#!/bin/sh\necho mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	expectWarning("did not install")

	// A hook kept in a shared core.hooksPath is current, so there is no warning.
	shared := filepath.Join(t.TempDir(), "shared-hooks")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "--git-dir="+repo, "config", "core.hooksPath", shared).CombinedOutput(); err != nil {
		t.Fatalf("git config: %s", out)
	}
	if _, result, err := InstallHook(repo, alex.Exe, alex.Store.Home); err != nil || result != HookInstalled {
		t.Fatalf("install in the shared directory: %q %v", result, err)
	}
	if got := hookWarnings(syncOK(t, alex)); len(got) != 0 {
		t.Fatalf("warning for a hook in core.hooksPath: %+v", got)
	}
}

// writeFile creates a file, and the directories above it, for the hook tests.
func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// A hook that runs the same binary on the same state directory is current
// whatever way its paths are spelled; one that runs another file is stale.
func TestHookIsCurrentForAnotherSpellingOfTheSamePaths(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	repo := filepath.Join(alex.Store.Home, "hub.git")
	home := alex.Store.Home
	sep := string(filepath.Separator)

	// The directory name holds a quote, which the script has to escape.
	work := t.TempDir()
	exe := filepath.Join(work, "it's here", "gacp")
	writeFile(t, exe)
	other := filepath.Join(work, "it's here", "other")
	writeFile(t, other)
	roundAbout := work + sep + "it's here" + sep + ".." + sep + "it's here" + sep + "gacp"

	path, result, err := InstallHook(repo, exe, home)
	if err != nil || result != HookInstalled {
		t.Fatalf("install: %q %v", result, err)
	}
	script, _ := os.ReadFile(path)

	for name, spelled := range map[string][2]string{
		"parent segment":  {roundAbout, home},
		"current segment": {exe, home + sep + "."},
	} {
		if _, state, err := InspectHook(repo, spelled[0], spelled[1]); err != nil || state != HookCurrent {
			t.Errorf("%s: state %q, error %v", name, state, err)
		}
	}
	if _, result, err := InstallHook(repo, roundAbout, home); err != nil || result != HookCurrent {
		t.Errorf("install over the same paths: %q %v", result, err)
	}
	if again, _ := os.ReadFile(path); string(again) != string(script) {
		t.Errorf("the hook was rewritten:\n%s", again)
	}

	alex.Exe = roundAbout
	if got := hookWarnings(syncOK(t, alex)); len(got) != 0 {
		t.Errorf("warning for the same binary spelled another way: %+v", got)
	}

	if _, state, _ := InspectHook(repo, other, home); state != HookStale {
		t.Errorf("another binary: state %q, want stale", state)
	}
	if _, state, _ := InspectHook(repo, exe, t.TempDir()); state != HookStale {
		t.Errorf("another state directory: state %q, want stale", state)
	}
	if _, state, _ := InspectHook(repo, filepath.Join(work, "missing"), home); state != HookStale {
		t.Errorf("a binary that does not exist: state %q, want stale", state)
	}

	// Text that gacp did not write, even with the same paths, is not trusted.
	if err := os.WriteFile(path, append(script, "echo extra\n"...), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, state, _ := InspectHook(repo, roundAbout, home); state != HookStale {
		t.Errorf("a script with an extra line: state %q, want stale", state)
	}
}

func TestHookIsCurrentThroughASymbolicLink(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	repo := filepath.Join(alex.Store.Home, "hub.git")

	work := t.TempDir()
	exe := filepath.Join(work, "real", "gacp")
	writeFile(t, exe)
	link := filepath.Join(work, "link")
	if err := os.Symlink(filepath.Join(work, "real"), link); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}

	if _, _, err := InstallHook(repo, exe, alex.Store.Home); err != nil {
		t.Fatal(err)
	}
	if _, state, err := InspectHook(repo, filepath.Join(link, "gacp"), alex.Store.Home); err != nil || state != HookCurrent {
		t.Errorf("through a link: state %q, error %v", state, err)
	}
}

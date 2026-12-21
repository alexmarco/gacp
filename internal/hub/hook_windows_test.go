package hub

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// shortPath returns the 8.3 short name of an existing path.
func shortPath(t *testing.T, path string) string {
	t.Helper()
	long, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buffer := make([]uint16, 1024)
	n, err := syscall.GetShortPathName(long, &buffer[0], uint32(len(buffer)))
	if err != nil {
		t.Fatal(err)
	}
	return syscall.UTF16ToString(buffer[:n])
}

// The hook that gacp join wrote with the short name of the state directory
// must stay current when a later run spells it with the long name, and the
// other way round (issue 26).
func TestHookIsCurrentForWindowsShortNames(t *testing.T) {
	h := newTestHub(t)
	h.register(active("alex"))
	alex := h.newClient("alex")
	repo := filepath.Join(alex.Store.Home, "hub.git")

	exe := filepath.Join(t.TempDir(), "a long directory name", "gacp-with-a-long-name.exe")
	writeFile(t, exe)
	shortExe, shortHome := shortPath(t, exe), shortPath(t, alex.Store.Home)
	if strings.EqualFold(shortExe, exe) || strings.EqualFold(shortHome, alex.Store.Home) {
		t.Skip("8.3 short names are not enabled on this volume")
	}

	if _, _, err := InstallHook(repo, shortExe, shortHome); err != nil {
		t.Fatal(err)
	}
	if _, state, err := InspectHook(repo, exe, alex.Store.Home); err != nil || state != HookCurrent {
		t.Errorf("long names over a hook with short names: state %q, error %v", state, err)
	}
	if _, result, err := InstallHook(repo, exe, alex.Store.Home); err != nil || result != HookCurrent {
		t.Errorf("install over the same paths: %q %v", result, err)
	}
	if _, state, _ := InspectHook(repo, shortExe, shortHome); state != HookCurrent {
		t.Errorf("short names over a hook with short names: state %q", state)
	}
}

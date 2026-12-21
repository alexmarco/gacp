package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/alexmarco/gacp/internal/protocol"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = Execute(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestBareCommandPrintsHelp(t *testing.T) {
	code, stdout, stderr := run()
	if code != ExitOK || !strings.Contains(stdout, "Usage:") || stderr != "" {
		t.Errorf("code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}
}

func TestVersionJSON(t *testing.T) {
	code, stdout, stderr := run("version", "--json")
	if code != ExitOK || stderr != "" {
		t.Fatalf("code=%d stderr=%q", code, stderr)
	}
	var info versionInfo
	if err := json.Unmarshal([]byte(stdout), &info); err != nil {
		t.Fatalf("stdout is not JSON: %v", err)
	}
	if info.Protocol != protocol.Version || info.Version == "" || info.OS == "" {
		t.Errorf("unexpected version info: %+v", info)
	}
}

func TestVersionText(t *testing.T) {
	code, stdout, _ := run("version")
	if code != ExitOK || !strings.HasPrefix(stdout, "gacp ") || !strings.Contains(stdout, "protocol "+protocol.Version) {
		t.Errorf("code=%d stdout=%q", code, stdout)
	}
}

func TestUsageErrors(t *testing.T) {
	// None of these may reach the state directory or the network.
	t.Setenv("GACP_HOME", t.TempDir())
	cases := [][]string{
		{"no-such-command"},
		{"version", "--no-such-flag"},
		{"version", "extra-argument"},
		{"join", "git@bitbucket.org:team/hub.git"},
		{"join", "git@bitbucket.org:team/hub.git", "--member", "Bad Id"},
		{"join", "https://Bad%20User@bitbucket.org/team/hub.git"},
		{"admin", "revoke", "carla"},
		{"admin", "add", "carla"},
		{"admin", "add", "Bad Id", "--account", "Bad"},
	}
	for _, args := range cases {
		code, stdout, stderr := run(args...)
		if code != ExitUsage || stdout != "" || !strings.HasPrefix(stderr, "Error: ") {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
}

func TestJSONErrorEnvelope(t *testing.T) {
	code, stdout, stderr := run("version", "extra-argument", "--json")
	if code != ExitUsage || stdout != "" {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
	var envelope struct {
		Error errorBody `json:"error"`
	}
	if err := json.Unmarshal([]byte(stderr), &envelope); err != nil {
		t.Fatalf("stderr is not JSON: %v (%q)", err, stderr)
	}
	if envelope.Error.Code != codeUsage || envelope.Error.ExitCode != ExitUsage || envelope.Error.Message == "" {
		t.Errorf("unexpected envelope: %+v", envelope.Error)
	}
}

func TestProtocolErrorsMapToExitCodes(t *testing.T) {
	cases := map[protocol.Code]int{
		protocol.ErrInvalidMessage:     ExitUsage,
		protocol.ErrTooLarge:           ExitUsage,
		protocol.ErrPublishDenied:      ExitPermission,
		protocol.ErrRejectedNonFF:      ExitConflict,
		protocol.ErrUnregisteredMember: ExitConflict,
		protocol.ErrRemoteUnavailable:  ExitFailure,
		protocol.ErrNotConfigured:      ExitConflict,
		protocol.ErrLocked:             ExitConflict,
		protocol.ErrNotFound:           ExitNotFound,
		protocol.ErrMemberTaken:        ExitConflict,
		protocol.ErrAlreadyConfigured:  ExitConflict,
		"E_FUTURE_CODE":                ExitFailure,
	}
	for code, want := range cases {
		var stderr bytes.Buffer
		got := report(&stderr, &protocol.Error{Code: code, Message: "test", Run: "gacp doctor"}, false)
		if got != want {
			t.Errorf("%s: exit %d, want %d", code, got, want)
		}
		if !strings.Contains(stderr.String(), "Run: gacp doctor") {
			t.Errorf("%s: missing next step in %q", code, stderr.String())
		}
	}
}

func TestAccountFromURL(t *testing.T) {
	cases := map[string]string{
		"https://Alex@bitbucket.org/team/hub.git": "Alex",
		"https://bitbucket.org/team/hub.git":      "",
		"git@bitbucket.org:team/hub.git":          "",
		"ssh://git@bitbucket.org/team/hub.git":    "",
	}
	for raw, want := range cases {
		if got := accountFromURL(raw); got != want {
			t.Errorf("%s: got %q, want %q", raw, got, want)
		}
	}
}

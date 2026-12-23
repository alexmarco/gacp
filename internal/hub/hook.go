package hub

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// hookMarker identifies a pre-push hook installed by gacp.
const hookMarker = "# gacp pre-push hook, managed by 'gacp hook install'"

// Hook states.
const (
	HookMissing = "missing"
	HookCurrent = "current"
	HookStale   = "stale"   // installed by gacp, but for another binary or state directory
	HookForeign = "foreign" // a pre-push hook that gacp did not install
)

// Hook results of InstallHook.
const (
	HookInstalled = "installed"
	HookUpdated   = "updated"
)

// hookCommand is the line that runs the check; a foreign hook can add it.
func hookCommand(exe, home string) string {
	return fmt.Sprintf("GACP_HOME=%s exec %s hook pre-push \"$@\"", shellQuote(filepath.ToSlash(home)), shellQuote(filepath.ToSlash(exe)))
}

func hookScript(exe, home string) string {
	return "#!/bin/sh\n" + hookMarker + "\n" + hookCommand(exe, home) + "\n"
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// InspectHook reports the state of the pre-push hook of the repository at
// repoPath for the given binary and state directory.
func InspectHook(repoPath, exe, home string) (path, state string, err error) {
	dir, err := gitx.HooksDir(repoPath)
	if err != nil {
		return "", "", err
	}
	path = filepath.Join(dir, "pre-push")
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return path, HookMissing, nil
	case err != nil:
		return path, "", err
	case !strings.Contains(string(data), hookMarker):
		return path, HookForeign, nil
	case string(data) != hookScript(exe, home) && !sameHookTarget(string(data), exe, home):
		return path, HookStale, nil
	}
	return path, HookCurrent, nil
}

// hookLine matches the command line gacp writes into its hook: the state
// directory and the binary, each in single quotes.
var hookLine = regexp.MustCompile(`^GACP_HOME='((?:[^']|'\\'')*)' exec '((?:[^']|'\\'')*)' hook pre-push "\$@"\n$`)

// sameHookTarget reports whether a hook script written by gacp runs the given
// binary on the given state directory, even when its paths are spelled
// differently from exe and home: a Windows short name against the long one, or
// a path through a link. It compares them by file identity, because the text
// of the script cannot tell two spellings of one file apart.
func sameHookTarget(script, exe, home string) bool {
	body, ok := strings.CutPrefix(script, "#!/bin/sh\n"+hookMarker+"\n")
	if !ok {
		return false
	}
	match := hookLine.FindStringSubmatch(body)
	if match == nil {
		return false
	}
	unquote := func(value string) string { return strings.ReplaceAll(value, `'\''`, "'") }
	return samePath(unquote(match[1]), home) && samePath(unquote(match[2]), exe)
}

// samePath reports whether two paths name the same existing file or directory.
func samePath(a, b string) bool {
	if filepath.ToSlash(a) == filepath.ToSlash(b) {
		return true
	}
	infoA, err := os.Stat(a)
	if err != nil {
		return false
	}
	infoB, err := os.Stat(b)
	return err == nil && os.SameFile(infoA, infoB)
}

// warningHook is the Warning code of the DR02 check that every sync runs.
const warningHook protocol.Code = "DR02"

// hookWarning checks, on every sync, that the pre-push hook of the local hub
// copy is installed and current (spec 14.3, DR02). It returns the text of a
// warning, or "" when there is nothing to say.
//
// The usual case is one file read: the hook is where git puts it by default.
// Only when it is not there does it ask git where core.hooksPath points, so a
// hook kept in a shared directory does not trigger a warning. Clients without
// a binary path, such as library callers, are not checked; gacp doctor reports
// what it cannot decide here.
func (c *Client) hookWarning() string {
	if c.Exe == "" {
		return ""
	}
	home := c.Store.Home
	repo := filepath.Join(home, "hub.git")
	if data, err := os.ReadFile(filepath.Join(repo, "hooks", "pre-push")); err == nil && string(data) == hookScript(c.Exe, home) {
		return ""
	}
	path, state, err := InspectHook(repo, c.Exe, home)
	switch {
	case err != nil || state == HookCurrent:
		return ""
	case state == HookMissing:
		return fmt.Sprintf("the pre-push hook is not installed in %s, so plain git pushes are not checked; run: gacp hook install", path)
	case state == HookStale:
		return fmt.Sprintf("the pre-push hook at %s is out of date: it runs another gacp binary or state directory; run: gacp hook install", path)
	}
	return fmt.Sprintf("%s is a pre-push hook that gacp did not install, so it may not run the protocol checks; run: gacp doctor", path)
}

// InstallHook installs or updates the pre-push hook of the repository at
// repoPath. It never replaces a hook that gacp did not install: the caller
// gets E_HOOK_EXISTS and the line to add to it. The result is "installed",
// "updated" or "current".
func InstallHook(repoPath, exe, home string) (path, result string, err error) {
	path, state, err := InspectHook(repoPath, exe, home)
	switch {
	case err != nil:
		return path, "", err
	case state == HookCurrent:
		return path, HookCurrent, nil
	case state == HookForeign:
		return path, "", &protocol.Error{
			Code:    protocol.ErrHookExists,
			Message: fmt.Sprintf("%s already has a pre-push hook that gacp did not install", path),
			Run:     "add this line to it: " + hookCommand(exe, home),
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return path, "", err
	}
	if err := os.WriteFile(path, []byte(hookScript(exe, home)), 0o755); err != nil {
		return path, "", err
	}
	if state == HookStale {
		return path, HookUpdated, nil
	}
	return path, HookInstalled, nil
}

// CheckPrePush runs the checks of spec 14.1 for the references git passes to
// a pre-push hook on input ("<local ref> <local id> <remote ref> <remote id>"
// per line). It reads the commits from the repository at repoDir and takes
// the member from the state directory home. Pushes that do not touch
// refs/heads/gacp/ never open the state directory.
func CheckPrePush(input io.Reader, repoDir, home string) ([]Violation, error) {
	var updates []RefUpdate
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 4 || !strings.HasPrefix(fields[2], protocol.HeadsPrefix) {
			continue
		}
		updates = append(updates, RefUpdate{Ref: fields[2], Local: nonZero(fields[1]), Remote: nonZero(fields[3])})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(updates) == 0 {
		return nil, nil
	}

	st, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	defer st.Close()
	repo := &gitx.Repo{Dir: repoDir}
	objects, err := repo.Objects()
	if err != nil {
		return nil, err
	}
	defer objects.Close()
	return PushChecker{Repo: repo, Objects: objects, Member: st.Config.Member}.Check(updates, PushPolicy{})
}

// nonZero turns git's all-zero object id, used for "no such ref", into "".
func nonZero(id string) string {
	if strings.Trim(id, "0") == "" {
		return ""
	}
	return id
}

// ViolationError is the error a hook returns for a rejected push.
func ViolationError(violations []Violation) error {
	err := violationError(violations, "").(*protocol.Error)
	err.Message += "; publish with gacp send, gacp sync or gacp admin (git push --no-verify skips this check)"
	return err
}

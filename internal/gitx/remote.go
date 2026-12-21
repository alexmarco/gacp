package gitx

import (
	"errors"
	"fmt"
	"strings"
)

// RemoteError is a failure to talk to the remote at all: network, DNS,
// authentication or a missing repository. The message keeps git's own words.
type RemoteError struct {
	Operation string
	Detail    string
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("git %s failed: %s", e.Operation, e.Detail)
}

func remoteError(operation string, err error) error {
	var commandError *CommandError
	if errors.As(err, &commandError) {
		return &RemoteError{Operation: operation, Detail: summarizeStderr(commandError.Stderr)}
	}
	return err
}

// summarizeStderr keeps the meaningful lines of git's error output.
func summarizeStderr(stderr string) string {
	var lines []string
	for _, line := range strings.Split(stderr, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "hint:") {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "no output from git"
	}
	return strings.Join(lines, "; ")
}

// LsRemote lists the remote references matching pattern.
func (r *Repo) LsRemote(pattern string) (map[string]string, error) {
	out, err := r.run(nil, nil, "ls-remote", "origin", pattern)
	if err != nil {
		return nil, remoteError("ls-remote", err)
	}
	refs := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if id, name, ok := strings.Cut(line, "\t"); ok {
			refs[name] = id
		}
	}
	return refs, nil
}

// Fetch downloads with explicit refspecs. It never prunes (spec 8.1).
func (r *Repo) Fetch(refspecs ...string) error {
	args := append([]string{"fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "origin"}, refspecs...)
	if _, err := r.run(nil, nil, args...); err != nil {
		return remoteError("fetch", err)
	}
	return nil
}

// PushStatus is the outcome of pushing one reference.
type PushStatus int

const (
	PushAccepted PushStatus = iota // updated or already up to date
	PushNonFF                      // rejected because the remote moved: reconcile
	PushRejected                   // rejected by permissions or a hook
	PushUnknown                    // the remote reported nothing for this ref
)

// PushResult is the outcome for one destination reference.
type PushResult struct {
	Ref    string
	Status PushStatus
	Reason string
}

// Push updates remote references without forcing. Each refspec is
// "<local>:<remote>". A transport failure returns a *RemoteError; otherwise
// there is one result per refspec, in order.
//
// The pre-push hook is not run: the client applies the same checks itself
// before calling Push (spec 7.4), so running it again would only add a process.
func (r *Repo) Push(refspecs ...string) ([]PushResult, error) {
	args := append([]string{"push", "--porcelain", "--no-verify", "origin"}, refspecs...)
	out, err := r.run(nil, nil, args...)
	results := parsePorcelain(string(out))
	if err != nil && len(results) == 0 {
		return nil, remoteError("push", err)
	}
	ordered := make([]PushResult, 0, len(refspecs))
	for _, refspec := range refspecs {
		_, destination, _ := strings.Cut(refspec, ":")
		result, ok := results[destination]
		if !ok {
			result = PushResult{Ref: destination, Status: PushUnknown, Reason: "no status reported by the remote"}
			if err != nil {
				result.Reason = err.Error()
			}
		}
		ordered = append(ordered, result)
	}
	return ordered, nil
}

// parsePorcelain reads `git push --porcelain` lines of the form
// "<flag>\t<from>:<to>\t<summary> (<reason>)".
func parsePorcelain(out string) map[string]PushResult {
	results := map[string]PushResult{}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) < 3 || len(fields[0]) != 1 {
			continue
		}
		_, destination, _ := strings.Cut(fields[1], ":")
		summary := fields[2]
		result := PushResult{Ref: destination, Reason: summary}
		switch fields[0] {
		case " ", "*", "=", "-":
			// "-" is a deleted ref, such as a resolved join request.
			result.Status = PushAccepted
		case "!":
			switch {
			case strings.HasPrefix(summary, "[rejected]") &&
				(strings.Contains(summary, "fetch first") || strings.Contains(summary, "non-fast-forward")):
				result.Status = PushNonFF
			case strings.HasPrefix(summary, "[remote rejected]") && strings.Contains(summary, "reference already exists"):
				// Two clients creating the same branch at once: the host, such as
				// Bitbucket Cloud, answers the loser this way instead of "fetch first".
				// The remote moved, so the caller reconciles like for a non-fast-forward.
				result.Status = PushNonFF
			default:
				result.Status = PushRejected
			}
		default:
			// "+" (forced) never comes from a client push.
			result.Status = PushRejected
		}
		results[destination] = result
	}
	return results
}

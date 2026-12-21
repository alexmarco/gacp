package hub

import (
	"errors"
	"fmt"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// RefUpdate is one remote reference a push would change. Local is the commit
// that becomes the new value, or "" to delete the reference. Remote is the
// commit the hub is known to have, or "" if the reference does not exist.
type RefUpdate struct {
	Ref    string
	Local  string
	Remote string
}

// PushPolicy lists what a push may do beyond a member publishing in their
// own mailbox. Only the client's own commands set it; the pre-push hook never
// does, so a plain git push cannot change the registry or delete anything.
type PushPolicy struct {
	// RegistryWrite allows updating gacp/registry (gacp admin).
	RegistryWrite bool
	// RequestDelete allows deleting join requests (gacp admin approve|reject).
	RequestDelete bool
}

// Violation is a reference a push must not touch, and why.
type Violation struct {
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// PushChecker applies the rules of spec section 14.1 to the commits a push
// would send. The pre-push hook and the client's own publication share it.
type PushChecker struct {
	Repo    *gitx.Repo
	Objects *gitx.ObjectReader
	Member  string
}

// Check returns the violations of updates under refs/heads/gacp/. References
// outside it are not GACP's concern and are never reported. The error is for
// failures to run the checks, not for rule violations.
func (k PushChecker) Check(updates []RefUpdate, policy PushPolicy) ([]Violation, error) {
	var violations []Violation
	for _, update := range updates {
		if !strings.HasPrefix(update.Ref, protocol.HeadsPrefix) {
			continue
		}
		reason, err := k.checkUpdate(update, policy)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			violations = append(violations, Violation{Ref: update.Ref, Reason: reason})
		}
	}
	return violations, nil
}

func (k PushChecker) checkUpdate(update RefUpdate, policy PushPolicy) (string, error) {
	deleting := update.Local == ""
	switch {
	case update.Ref == protocol.RegistryRef:
		if deleting {
			return "the registry cannot be deleted", nil
		}
		if !policy.RegistryWrite {
			return "gacp/registry can only be changed with gacp admin commands", nil
		}
		return "", nil

	case strings.HasPrefix(update.Ref, protocol.RequestsPrefix):
		member := strings.TrimPrefix(update.Ref, protocol.RequestsPrefix)
		switch {
		case !protocol.ValidMember(member):
			return "not a valid join request branch; it must be gacp/requests/<member>", nil
		case deleting && !policy.RequestDelete:
			return "join requests can only be deleted with gacp admin approve or reject", nil
		case deleting:
			return "", nil
		case update.Remote != "":
			return "a join request cannot be updated", nil
		}
		return k.checkRequest(update.Local, member)

	case strings.HasPrefix(update.Ref, protocol.MembersPrefix):
		member, _, ok := protocol.ParseStreamRef(protocol.MembersPrefix, update.Ref)
		switch {
		case !ok:
			return "not a valid stream branch; it must be gacp/members/<member>/e<number>", nil
		case member != k.Member:
			return fmt.Sprintf("this client publishes as %s; the branches of %s belong to them", k.Member, member), nil
		case deleting:
			return "mailbox branches are never deleted", nil
		}
		return k.checkStream(update, member)
	}
	return "branch outside the namespace of the specification (gacp/members, gacp/registry, gacp/requests)", nil
}

// checkStream checks every commit the push adds to a mailbox branch.
func (k PushChecker) checkStream(update RefUpdate, member string) (string, error) {
	if update.Remote != "" {
		if _, err := k.Objects.ReadCommit(update.Remote); errors.Is(err, gitx.ErrMissingObject) {
			return "the hub has commits that are not in your local copy; run gacp sync first", nil
		} else if err != nil {
			return "", err
		}
	}
	commits, err := k.Repo.FirstParentCommits(update.Remote, update.Local)
	if err != nil {
		return "", err
	}
	if len(commits) == 0 {
		return "", nil
	}
	first, err := k.Objects.ReadCommit(commits[0])
	if err != nil {
		return "", err
	}
	if update.Remote != "" && (len(first.Parents) == 0 || first.Parents[0] != update.Remote) {
		return "not a fast-forward: the new commits do not continue the hub's branch; run gacp sync", nil
	}
	for _, id := range commits {
		commit, err := k.Objects.ReadCommit(id)
		if err != nil {
			return "", err
		}
		if len(commit.Parents) > 1 {
			return fmt.Sprintf("commit %s is a merge; mailbox commits have a single parent", shortID(id)), nil
		}
		if reason, err := k.checkBatch(id, member); reason != "" || err != nil {
			return reason, err
		}
	}
	return "", nil
}

// checkBatch checks one delta-tree commit: only messages/<uuidv7>.json files,
// within the limits, each a valid message from the owner of the stream.
func (k PushChecker) checkBatch(commit, member string) (string, error) {
	where := "commit " + shortID(commit)
	root, err := k.Objects.ReadTree(commit + "^{tree}")
	if err != nil {
		return "", err
	}
	if len(root) != 1 || root[0].Name != "messages" || !isTree(root[0].Mode) {
		return where + " has files outside messages/", nil
	}
	files, err := k.Objects.ReadTree(commit + ":messages")
	if err != nil {
		return "", err
	}
	var contents [][]byte
	for _, file := range files {
		match := messageFile.FindStringSubmatch(file.Name)
		if match == nil || file.Mode != "100644" {
			return fmt.Sprintf("%s has messages/%s, which is not a message file", where, file.Name), nil
		}
		data, err := k.Objects.ReadBlob(file.ID, protocol.MaxMessageBytes)
		if errors.Is(err, gitx.ErrTooLarge) {
			return fmt.Sprintf("%s: message %s exceeds %d bytes", where, match[1], protocol.MaxMessageBytes), nil
		} else if err != nil {
			return "", err
		}
		message, err := protocol.DecodeMessage(data)
		switch {
		case err != nil:
			return fmt.Sprintf("%s: message %s is invalid: %v", where, match[1], err), nil
		case message.ID != match[1]:
			return fmt.Sprintf("%s: file %s holds message %s", where, file.Name, message.ID), nil
		case message.From != member:
			return fmt.Sprintf("%s: message %s says it is from %s, but this mailbox is %s's", where, match[1], message.From, member), nil
		}
		contents = append(contents, data)
	}
	if err := protocol.CheckBatch(contents); err != nil {
		return fmt.Sprintf("%s: %v", where, err), nil
	}
	return "", nil
}

// checkRequest checks a new join request branch: one root commit holding only
// a valid request.json for the member in the branch name.
func (k PushChecker) checkRequest(commit, member string) (string, error) {
	info, err := k.Objects.ReadCommit(commit)
	if err != nil {
		return "", err
	}
	if len(info.Parents) != 0 {
		return "a join request is a single root commit", nil
	}
	root, err := k.Objects.ReadTree(commit + "^{tree}")
	if err != nil {
		return "", err
	}
	if len(root) != 1 || root[0].Name != "request.json" || root[0].Mode != "100644" {
		return "a join request commit holds only request.json", nil
	}
	data, err := k.Objects.ReadBlob(root[0].ID, maxRequestBytes)
	if err != nil {
		return fmt.Sprintf("request.json cannot be read: %v", err), nil
	}
	request, err := protocol.DecodeJoinRequest(data)
	switch {
	case err != nil:
		return fmt.Sprintf("request.json is invalid: %v", err), nil
	case request.Member != member:
		return fmt.Sprintf("request.json is for %s, not %s", request.Member, member), nil
	}
	return "", nil
}

func isTree(mode string) bool { return mode == "40000" || mode == "040000" }

// violationError turns violations into the error a client command returns.
func violationError(violations []Violation, run string) error {
	reasons := make([]string, len(violations))
	for i, violation := range violations {
		reasons[i] = violation.Ref + ": " + violation.Reason
	}
	return &protocol.Error{
		Code:    protocol.ErrPublishDenied,
		Message: "refusing to push: " + strings.Join(reasons, "; "),
		Run:     run,
	}
}

// push checks updates with the rules of the pre-push hook and sends them
// without running the hook, so a client publication pays for the checks once.
func (c *Client) push(policy PushPolicy, updates ...RefUpdate) ([]gitx.PushResult, error) {
	objects, err := c.objects()
	if err != nil {
		return nil, err
	}
	violations, err := PushChecker{Repo: c.repo, Objects: objects, Member: c.member}.Check(updates, policy)
	if err != nil {
		return nil, err
	}
	if len(violations) > 0 {
		return nil, violationError(violations, "gacp doctor")
	}
	refspecs := make([]string, len(updates))
	for i, update := range updates {
		refspecs[i] = update.Local + ":" + update.Ref
	}
	return c.repo.Push(refspecs...)
}

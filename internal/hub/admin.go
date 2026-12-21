package hub

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// testHookBeforeRegistryPush runs before each registry push, so tests can
// make another administrator write first.
var testHookBeforeRegistryPush func() error

// Request is a pending join request as listed to administrators.
type Request struct {
	Member    string `json:"member"`
	Account   string `json:"account,omitempty"`
	CreatedAt string `json:"created_at,omitempty"`
	Note      string `json:"note,omitempty"`
	// Registered is set when the member is already in the registry, for
	// example if the branch could not be deleted after an approval.
	Registered bool   `json:"registered"`
	Invalid    string `json:"invalid,omitempty"`
}

// Requests lists the join requests on the hub (spec 13.3).
func (c *Client) Requests() ([]Request, error) {
	snapshot, err := c.readHub()
	if err != nil {
		return nil, err
	}
	requests := []Request{}
	for member, pending := range snapshot.requests {
		request := Request{
			Member: member, Account: pending.Account, CreatedAt: pending.CreatedAt, Note: pending.Note,
			Registered: snapshot.hasEntry(member),
		}
		if pending.err != nil {
			request.Invalid = pending.err.Error()
		}
		requests = append(requests, request)
	}
	sort.Slice(requests, func(i, j int) bool { return requests[i].Member < requests[j].Member })
	return requests, nil
}

// ApproveResult reports an approval.
type ApproveResult struct {
	Entry protocol.RegistryEntry `json:"entry"`
	// RequestDeleted is false when the request branch is left on the hub.
	RequestDeleted bool `json:"request_deleted"`
}

// Approve registers the member of a join request and deletes the request.
func (c *Client) Approve(member string) (ApproveResult, error) {
	var result ApproveResult
	entry, err := c.updateRegistry("approve", member, func(snapshot hubSnapshot) (*protocol.RegistryEntry, error) {
		request, ok := snapshot.requests[member]
		if !ok {
			return nil, notFound("there is no join request for %s", member, "gacp admin requests")
		}
		if request.err != nil {
			return nil, protocol.Errorf(protocol.ErrInvalidMessage, "the join request for %s is invalid: %v; reject it with: gacp admin reject %s", member, request.err, member)
		}
		if existing, ok := snapshot.members[member]; ok && existing.Status == protocol.StatusActive && existing.Account == request.Account {
			// Approved before, but the request was not deleted.
			return nil, nil
		}
		if snapshot.hasEntry(member) {
			return nil, c.memberTaken(member)
		}
		return &protocol.RegistryEntry{
			Member: member, Account: request.Account, Status: protocol.StatusActive,
			ApprovedAt: protocol.Timestamp(c.now()), ApprovedBy: c.member,
		}, nil
	})
	if err != nil {
		return result, err
	}
	result.Entry = entry
	result.RequestDeleted = c.deleteRequest(member) == nil
	return result, nil
}

// Reject deletes a join request without registering the member.
func (c *Client) Reject(member string) error {
	snapshot, err := c.readHub()
	if err != nil {
		return err
	}
	if _, ok := snapshot.requests[member]; !ok {
		return notFound("there is no join request for %s", member, "gacp admin requests")
	}
	return c.deleteRequest(member)
}

// AddMember registers a member without a join request (spec 13.4).
func (c *Client) AddMember(member, account, note string) (protocol.RegistryEntry, error) {
	return c.updateRegistry("add", member, func(snapshot hubSnapshot) (*protocol.RegistryEntry, error) {
		if snapshot.hasEntry(member) {
			return nil, c.memberTaken(member)
		}
		return &protocol.RegistryEntry{
			Member: member, Account: account, Status: protocol.StatusActive,
			ApprovedAt: protocol.Timestamp(c.now()), ApprovedBy: c.member, Note: note,
		}, nil
	})
}

// Revoke marks a member as revoked after the current head of their latest
// epoch (spec 13.5). Nothing is deleted.
func (c *Client) Revoke(member string) (protocol.RegistryEntry, error) {
	return c.updateRegistry("revoke", member, func(snapshot hubSnapshot) (*protocol.RegistryEntry, error) {
		existing, ok := snapshot.members[member]
		if !ok {
			return nil, notFound("%s is not in the registry", member, "gacp admin requests")
		}
		if existing.Status == protocol.StatusRevoked {
			return nil, nil
		}
		latest := 0
		for ref, head := range snapshot.heads {
			owner, epoch, ok := protocol.ParseStreamRef(protocol.MembersPrefix, ref)
			if ok && owner == member && protocol.EpochNumber(epoch) > latest {
				latest = protocol.EpochNumber(epoch)
				existing.RevokedAfter = &protocol.RevokedAfter{Ref: ref, Tip: head}
			}
		}
		existing.Status = protocol.StatusRevoked
		existing.RevokedAt = protocol.Timestamp(c.now())
		existing.RevokedBy = c.member
		return &existing, nil
	})
}

// updateRegistry applies change to the latest registry and publishes the
// result as a new snapshot commit without forcing (spec 6.6). When another
// administrator wrote first, it reads the registry again and retries. A
// change that returns nil leaves the registry as it is.
func (c *Client) updateRegistry(verb, member string, change func(hubSnapshot) (*protocol.RegistryEntry, error)) (protocol.RegistryEntry, error) {
	for attempt := 1; ; attempt++ {
		snapshot, err := c.readHub()
		if err != nil {
			return protocol.RegistryEntry{}, err
		}
		entry, err := change(snapshot)
		if err != nil {
			return protocol.RegistryEntry{}, err
		}
		if entry == nil {
			return snapshot.members[member], nil
		}
		entry.Protocol, entry.Version, entry.Kind = "gacp", protocol.Version, "member"
		commit, err := c.registryCommit(snapshot.registry, *entry, verb+" "+member)
		if err != nil {
			return protocol.RegistryEntry{}, err
		}
		if testHookBeforeRegistryPush != nil {
			if err := testHookBeforeRegistryPush(); err != nil {
				return protocol.RegistryEntry{}, err
			}
		}
		results, err := c.push(PushPolicy{RegistryWrite: true}, RefUpdate{Ref: protocol.RegistryRef, Local: commit, Remote: snapshot.registry})
		if err != nil {
			return protocol.RegistryEntry{}, err
		}
		switch results[0].Status {
		case gitx.PushAccepted:
			return *entry, c.setRef(trackingRegistry, commit)
		case gitx.PushRejected:
			return protocol.RegistryEntry{}, &protocol.Error{
				Code:    protocol.ErrPublishDenied,
				Message: fmt.Sprintf("the hub rejected the registry change: %s", results[0].Reason),
				Run:     "ask the hub owner for write access to gacp/registry",
			}
		case gitx.PushNonFF:
			if attempt == maxPushAttempts {
				return protocol.RegistryEntry{}, &protocol.Error{
					Code:      protocol.ErrRejectedNonFF,
					Message:   "other administrators kept changing the registry",
					Run:       "gacp admin " + verb + " " + member,
					Retryable: true,
				}
			}
			time.Sleep(time.Duration(attempt) * time.Duration(50+rand.IntN(200)) * time.Millisecond)
		default:
			return protocol.RegistryEntry{}, remoteUnavailable(fmt.Errorf("push of %s: %s", protocol.RegistryRef, results[0].Reason))
		}
	}
}

// registryCommit writes a snapshot of the registry with entry added or
// replaced, keeping every other file as it is.
func (c *Client) registryCommit(parent string, entry protocol.RegistryEntry, action string) (string, error) {
	data, err := entry.Encode()
	if err != nil {
		return "", err
	}
	blob, err := c.repo.HashObject(data)
	if err != nil {
		return "", err
	}
	var root, members []gitx.Entry
	if parent != "" {
		objects, err := c.objects()
		if err != nil {
			return "", err
		}
		if root, err = objects.ReadTree(parent + "^{tree}"); err != nil {
			return "", err
		}
		if members, err = objects.ReadTree(parent + ":members"); err != nil {
			return "", err
		}
	}
	name := entry.Member + ".json"
	memberEntries := []gitx.TreeEntry{{Mode: "100644", Type: "blob", ID: blob, Name: name}}
	for _, existing := range members {
		if existing.Name != name {
			memberEntries = append(memberEntries, treeEntry(existing))
		}
	}
	membersTree, err := c.repo.MakeTree(memberEntries)
	if err != nil {
		return "", err
	}
	rootEntries := []gitx.TreeEntry{{Mode: "040000", Type: "tree", ID: membersTree, Name: "members"}}
	for _, existing := range root {
		if existing.Name != "members" {
			rootEntries = append(rootEntries, treeEntry(existing))
		}
	}
	tree, err := c.repo.MakeTree(rootEntries)
	if err != nil {
		return "", err
	}
	return c.repo.CommitTree(tree, parent, "gacp: "+action, c.identity())
}

func treeEntry(entry gitx.Entry) gitx.TreeEntry {
	kind := "blob"
	switch entry.Mode {
	case "40000", "040000":
		kind = "tree"
	case "160000":
		kind = "commit"
	}
	return gitx.TreeEntry{Mode: entry.Mode, Type: kind, ID: entry.ID, Name: entry.Name}
}

// deleteRequest removes gacp/requests/<member> from the hub.
func (c *Client) deleteRequest(member string) error {
	ref := protocol.RequestsPrefix + member
	results, err := c.push(PushPolicy{RequestDelete: true}, RefUpdate{Ref: ref})
	if err != nil {
		return err
	}
	if results[0].Status != gitx.PushAccepted {
		return &protocol.Error{
			Code:    protocol.ErrPublishDenied,
			Message: fmt.Sprintf("the hub did not delete %s: %s", ref, results[0].Reason),
			Run:     "gacp admin reject " + member,
		}
	}
	return nil
}

// hasEntry reports whether the registry has a file for member, valid or not.
func (s hubSnapshot) hasEntry(member string) bool {
	return s.files[member+".json"]
}

func (c *Client) memberTaken(member string) error {
	return &protocol.Error{
		Code:    protocol.ErrMemberTaken,
		Message: fmt.Sprintf("%s is already in the registry, and member ids are not reused", member),
		Run:     "gacp admin requests",
	}
}

func notFound(format, member, run string) error {
	return &protocol.Error{Code: protocol.ErrNotFound, Message: fmt.Sprintf(format, member), Run: run}
}

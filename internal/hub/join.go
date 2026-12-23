package hub

import (
	"errors"
	"fmt"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// maxRequestBytes bounds request.json files read from the hub.
const maxRequestBytes = 64 * 1024

// ErrAccountRequired means a join request is needed but no provider account
// was given.
var ErrAccountRequired = errors.New("a join request needs the provider account")

// Join states.
const (
	JoinRegistered = "registered" // the member is in the registry
	JoinRequested  = "requested"  // a join request was published now
	JoinPending    = "pending"    // the member's request was already published
)

// JoinOptions are the inputs of Join. Member must be a valid member id.
type JoinOptions struct {
	URL     string
	Member  string
	Account string
	Note    string
}

// JoinResult reports where onboarding stands (spec 13.3).
type JoinResult struct {
	Member  string `json:"member"`
	Account string `json:"account,omitempty"`
	Status  string `json:"status"`
	Hub     string `json:"hub"`
}

// Join configures the client in home for a member of the hub and, if the
// member is not registered yet, publishes a join request. It can be run again
// to finish an interrupted join or to check its state.
func Join(home string, options JoinOptions) (JoinResult, error) {
	result := JoinResult{Member: options.Member, Account: options.Account, Hub: options.URL}
	existing, err := store.Open(home)
	var protocolError *protocol.Error
	switch {
	case err == nil:
		existing.Close()
		if existing.Config.Hub != options.URL || existing.Config.Member != options.Member {
			return result, &protocol.Error{
				Code: protocol.ErrAlreadyConfigured,
				Message: fmt.Sprintf("%s is already configured for member %s of %s",
					home, existing.Config.Member, existing.Config.Hub),
				Run: "set GACP_HOME to another directory and run gacp join again",
			}
		}
	case errors.As(err, &protocolError) && protocolError.Code == protocol.ErrNotConfigured:
		if err := store.Init(home, store.Config{Hub: options.URL, Member: options.Member}); err != nil {
			return result, err
		}
	default:
		return result, err
	}

	client, err := Open(home, "")
	if err != nil {
		return result, err
	}
	defer client.Close()
	return client.join(options)
}

func (c *Client) join(options JoinOptions) (JoinResult, error) {
	result := JoinResult{Member: c.member, Account: options.Account, Hub: c.Store.Config.Hub}
	retry := func() string {
		command := fmt.Sprintf("gacp join %s --member %s", c.Store.Config.Hub, c.member)
		if options.Account != "" {
			command += " --account " + options.Account
		}
		return command
	}
	taken := func(format string, args ...any) error {
		return &protocol.Error{
			Code:    protocol.ErrMemberTaken,
			Message: fmt.Sprintf(format, args...),
			Run:     fmt.Sprintf("delete %s, then run: gacp join %s --member <another-id>", c.Store.Home, c.Store.Config.Hub),
		}
	}

	for attempt := 1; ; attempt++ {
		snapshot, err := c.readHub()
		if err != nil {
			if isRemoteError(err) {
				return result, &protocol.Error{Code: protocol.ErrRemoteUnavailable, Message: err.Error(), Run: retry(), Retryable: true}
			}
			return result, err
		}
		if entry, ok := snapshot.members[c.member]; ok {
			result.Account = entry.Account
			switch {
			case entry.Status == protocol.StatusRevoked:
				return result, taken("member %s was revoked, and member ids are not reused", c.member)
			case options.Account != "" && options.Account != entry.Account:
				return result, taken("member %s is registered for account %s", c.member, entry.Account)
			}
			result.Status = JoinRegistered
			return result, nil
		}
		if snapshot.hasEntry(c.member) {
			return result, taken("the registry entry of %s is invalid; an administrator must fix it", c.member)
		}
		if request, ok := snapshot.requests[c.member]; ok {
			if request.err != nil {
				return result, taken("member %s already has a join request, which is invalid: %v", c.member, request.err)
			}
			if options.Account != "" && request.Account != options.Account {
				return result, taken("member %s was already requested for account %s", c.member, request.Account)
			}
			result.Account = request.Account
			result.Status = JoinPending
			return result, nil
		}
		if options.Account == "" {
			return result, ErrAccountRequired
		}

		pushed, err := c.publishRequest(options)
		if err != nil {
			if isRemoteError(err) {
				return result, &protocol.Error{Code: protocol.ErrRemoteUnavailable, Message: err.Error(), Run: retry(), Retryable: true}
			}
			return result, err
		}
		if pushed {
			result.Status = JoinRequested
			return result, nil
		}
		// Someone created the request first: read it and decide again.
		if attempt == 2 {
			return result, taken("member %s was requested by someone else at the same time", c.member)
		}
	}
}

// publishRequest creates gacp/requests/<member>. It returns false if the
// branch was created by someone else first.
func (c *Client) publishRequest(options JoinOptions) (bool, error) {
	data, err := protocol.JoinRequest{
		Member:    c.member,
		Account:   options.Account,
		CreatedAt: protocol.Timestamp(c.now()),
		Note:      options.Note,
	}.Encode()
	if err != nil {
		return false, err
	}
	blob, err := c.repo.HashObject(data)
	if err != nil {
		return false, err
	}
	tree, err := c.repo.MakeTree([]gitx.TreeEntry{{Mode: "100644", Type: "blob", ID: blob, Name: "request.json"}})
	if err != nil {
		return false, err
	}
	commit, err := c.repo.CommitTree(tree, "", "gacp: join request for "+c.member, c.identity())
	if err != nil {
		return false, err
	}
	ref := protocol.RequestsPrefix + c.member
	results, err := c.push(PushPolicy{}, RefUpdate{Ref: ref, Local: commit})
	if err != nil {
		return false, err
	}
	switch results[0].Status {
	case gitx.PushAccepted:
		return true, nil
	case gitx.PushNonFF:
		return false, nil
	case gitx.PushRejected:
		return false, &protocol.Error{
			Code:    protocol.ErrPublishDenied,
			Message: fmt.Sprintf("the hub rejected the join request: %s", results[0].Reason),
			Run:     "check that your account can push to the hub repository",
		}
	default:
		return false, remoteUnavailable(fmt.Errorf("push of %s: %s", ref, results[0].Reason))
	}
}

// pendingRequest is a join request read from the hub.
type pendingRequest struct {
	protocol.JoinRequest
	err error // set when request.json is missing or invalid
}

// hubSnapshot is what onboarding and administration need from the hub.
type hubSnapshot struct {
	heads    map[string]string // ls-remote of refs/heads/gacp/*
	registry string            // registry head, empty if there is none
	files    map[string]bool   // file names under members/, valid or not
	members  map[string]protocol.RegistryEntry
	requests map[string]pendingRequest
}

// readHub lists the hub, fetches the registry and the join requests and
// decodes them. Invalid registry entries are left out of members.
func (c *Client) readHub() (hubSnapshot, error) {
	snapshot := hubSnapshot{files: map[string]bool{}, requests: map[string]pendingRequest{}}
	heads, err := c.repo.LsRemote(protocol.HeadsPrefix + "*")
	if err != nil {
		return snapshot, err
	}
	snapshot.heads = heads
	var refspecs []string
	if heads[protocol.RegistryRef] != "" {
		refspecs = append(refspecs, "+"+protocol.RegistryRef+":"+trackingRegistry)
	}
	requestNames := map[string]string{}
	for ref, id := range heads {
		if member, ok := cutRequest(ref); ok {
			requestNames[member] = id
		}
	}
	if len(requestNames) > 0 {
		refspecs = append(refspecs, "+"+protocol.RequestsPrefix+"*:"+trackingRoot+"requests/*")
	}
	if len(refspecs) > 0 {
		if err := c.fetch(refspecs...); err != nil {
			return snapshot, err
		}
	}

	snapshot.registry = heads[protocol.RegistryRef]
	members, err := c.readRegistry(func(protocol.Code, string, ...any) {})
	if err != nil {
		return snapshot, err
	}
	snapshot.members = members
	objects, err := c.objects()
	if err != nil {
		return snapshot, err
	}
	if snapshot.registry != "" {
		files, err := objects.ReadTree(snapshot.registry + ":members")
		if err != nil {
			return snapshot, err
		}
		for _, file := range files {
			snapshot.files[file.Name] = true
		}
	}
	for member, commit := range requestNames {
		request := pendingRequest{}
		data, err := objects.ReadBlob(commit+":request.json", maxRequestBytes)
		switch {
		case errors.Is(err, gitx.ErrMissingObject), errors.Is(err, gitx.ErrTooLarge):
			request.err = errors.New("request.json is missing or too large")
		case err != nil:
			return snapshot, err
		default:
			request.JoinRequest, request.err = protocol.DecodeJoinRequest(data)
			if request.err == nil && request.Member != member {
				request.err = fmt.Errorf("request.json is for member %s", request.Member)
			}
		}
		request.Member = member
		snapshot.requests[member] = request
	}
	return snapshot, nil
}

func cutRequest(ref string) (string, bool) {
	member, found := strings.CutPrefix(ref, protocol.RequestsPrefix)
	return member, found && protocol.ValidMember(member)
}

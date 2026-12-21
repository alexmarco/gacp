// Package hub implements publication (spec section 7) and synchronization
// (section 8) for one member's client.
package hub

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// Lock timings: operations take seconds, so a lock older than staleLock was
// left behind by a crashed process.
const (
	lockTimeout = 60 * time.Second
	staleLock   = 10 * time.Minute
)

const (
	trackingRoot     = "refs/remotes/gacp/"
	trackingMembers  = "refs/remotes/gacp/members/"
	trackingRegistry = "refs/remotes/gacp/registry"
)

// Test hooks for fault injection.
var (
	testHookAfterLocalCommit func() error
	testHookBeforeDeliver    func(id string) error
)

// Client is an open, locked client state directory.
type Client struct {
	Store *store.Store
	Agent string
	// Exe is the path of the running binary; gacp doctor and status use it to
	// tell whether the pre-push hook is up to date.
	Exe    string
	repo   *gitx.Repo
	member string
	ids    *protocol.IDGenerator
	now    func() time.Time
	unlock func()
	reader *gitx.ObjectReader
	// refCache holds refs/heads/gacp/ and refs/remotes/gacp/, read once and
	// kept current by the client's own ref updates. A fetch clears it.
	refCache map[string]string
}

// Open opens and locks the state directory at home. agent is the optional
// signature added to published messages.
func Open(home, agent string) (*Client, error) {
	st, err := store.Open(home)
	if err != nil {
		return nil, err
	}
	unlock, err := st.Lock(lockTimeout, staleLock)
	if err != nil {
		return nil, err
	}
	return &Client{
		Store:  st,
		Agent:  agent,
		repo:   st.Repo,
		member: st.Config.Member,
		ids:    protocol.NewIDGenerator(),
		now:    time.Now,
		unlock: unlock,
	}, nil
}

// Close releases the lock and stops helper processes.
func (c *Client) Close() {
	if c.reader != nil {
		_ = c.reader.Close()
		c.reader = nil
	}
	c.unlock()
}

// Member is the member this client publishes for.
func (c *Client) Member() string { return c.member }

func (c *Client) objects() (*gitx.ObjectReader, error) {
	if c.reader == nil {
		reader, err := c.repo.Objects()
		if err != nil {
			return nil, err
		}
		c.reader = reader
	}
	return c.reader, nil
}

// refs returns the client's local and remote-tracking GACP references.
func (c *Client) refs() (map[string]string, error) {
	if c.refCache == nil {
		refs, err := c.repo.Refs(protocol.HeadsPrefix, trackingRoot)
		if err != nil {
			return nil, err
		}
		c.refCache = refs
	}
	return c.refCache, nil
}

// refsUnder returns the cached references under prefix.
func (c *Client) refsUnder(prefix string) (map[string]string, error) {
	refs, err := c.refs()
	if err != nil {
		return nil, err
	}
	matching := map[string]string{}
	for ref, id := range refs {
		if strings.HasPrefix(ref, prefix) {
			matching[ref] = id
		}
	}
	return matching, nil
}

// updateRef moves ref from oldID to newID (see gitx.Repo.UpdateRef) and keeps
// the cache current.
func (c *Client) updateRef(ref, newID, oldID string) error {
	if err := c.repo.UpdateRef(ref, newID, oldID); err != nil {
		c.refCache = nil
		return err
	}
	c.cacheRef(ref, newID)
	return nil
}

// setRef points a remote-tracking ref at id and keeps the cache current.
func (c *Client) setRef(ref, id string) error {
	if err := c.repo.SetRef(ref, id); err != nil {
		c.refCache = nil
		return err
	}
	c.cacheRef(ref, id)
	return nil
}

func (c *Client) cacheRef(ref, id string) {
	if c.refCache == nil {
		return
	}
	if id == "" {
		delete(c.refCache, ref)
	} else {
		c.refCache[ref] = id
	}
}

// fetch downloads refspecs from the hub. It clears the ref cache.
func (c *Client) fetch(refspecs ...string) error {
	c.refCache = nil
	return c.repo.Fetch(refspecs...)
}

func (c *Client) identity() gitx.Identity {
	return gitx.Identity{Name: c.member, Email: c.member + "@gacp.invalid", When: c.now()}
}

// newMessage fills the fields every published message carries.
func (c *Client) newMessage(message protocol.Message) protocol.Message {
	message.Protocol = "gacp"
	message.Version = protocol.Version
	message.ID = c.ids.New()
	message.From = c.member
	if message.Agent == "" {
		message.Agent = c.Agent
	}
	message.CreatedAt = protocol.Timestamp(c.now())
	return message
}

// trackingRef maps refs/heads/gacp/<x> to refs/remotes/gacp/<x>.
func trackingRef(ref string) string {
	return trackingRoot + strings.TrimPrefix(ref, protocol.HeadsPrefix)
}

// epochState is one of the client's own epochs: the local branch (outbox)
// and the last known remote head.
type epochState struct {
	number   int
	ref      string
	local    string
	tracking string
}

func (e epochState) pending() bool { return e.local != "" && e.local != e.tracking }

// ownEpochs returns the member's epochs known locally or remotely, oldest first.
func (c *Client) ownEpochs() ([]epochState, error) {
	local, err := c.refsUnder(protocol.MembersPrefix + c.member + "/")
	if err != nil {
		return nil, err
	}
	tracking, err := c.refsUnder(trackingMembers + c.member + "/")
	if err != nil {
		return nil, err
	}
	states := map[int]*epochState{}
	get := func(epoch string) *epochState {
		number := protocol.EpochNumber(epoch)
		if states[number] == nil {
			ref := protocol.StreamRef(c.member, epoch)
			states[number] = &epochState{number: number, ref: ref}
		}
		return states[number]
	}
	for ref, id := range local {
		if member, epoch, ok := protocol.ParseStreamRef(protocol.MembersPrefix, ref); ok && member == c.member {
			get(epoch).local = id
		}
	}
	for ref, id := range tracking {
		if member, epoch, ok := protocol.ParseStreamRef(trackingMembers, ref); ok && member == c.member {
			get(epoch).tracking = id
		}
	}
	result := make([]epochState, 0, len(states))
	for _, state := range states {
		result = append(result, *state)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].number < result[j].number })
	return result, nil
}

// Warning is a non-fatal problem found while synchronizing.
type Warning struct {
	Code    protocol.Code `json:"code"`
	Message string        `json:"message"`
}

func remoteUnavailable(err error) *protocol.Error {
	return &protocol.Error{
		Code:      protocol.ErrRemoteUnavailable,
		Message:   err.Error(),
		Run:       "gacp sync",
		Retryable: true,
	}
}

func isRemoteError(err error) bool {
	var remoteErr *gitx.RemoteError
	return errors.As(err, &remoteErr)
}

func mustJSON(value any) json.RawMessage {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}

package hub

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// recentCommits is how many commits of a member's latest epoch gacp status
// reads to find the agents seen in their messages.
const recentCommits = 20

// MemberActivity is a registered member and what they last did on the hub,
// as of the last sync.
type MemberActivity struct {
	Member string `json:"member"`
	Status string `json:"status"`
	// LastActivity is when the member last published, or null.
	LastActivity *string `json:"last_activity"`
	// Agents are the agent names in their latest messages, most recent first.
	Agents []string `json:"agents"`
}

// Status is the output of gacp status (spec 14.2). Its JSON form is stable:
// keys are only ever added.
type Status struct {
	Member string `json:"member"`
	// RegistryStatus is "active", "revoked", "unregistered" or "unknown" when
	// the registry has not been fetched yet.
	RegistryStatus string `json:"registry_status"`
	// Online is false when the hub could not be reached; the hub data then
	// comes from the last time it was.
	Online bool `json:"online"`
	// LastSync is when a sync last completed, or null.
	LastSync *string `json:"last_sync"`
	// HubDataAsOf is when the hub listing was read: now when online.
	HubDataAsOf     *string `json:"hub_data_as_of"`
	PendingBatches  int     `json:"pending_batches"`
	Unread          int     `json:"unread"`
	PendingAcks     int     `json:"pending_acks"`
	UnsyncedChanges bool    `json:"unsynced_changes"`
	// Members are the registered members with their last activity.
	Members []MemberActivity `json:"members"`
	// Requests are the members waiting for approval.
	Requests []string `json:"requests"`
	// Problems counts what gacp doctor's quick checks (DR01 to DR07) find.
	Problems int `json:"problems"`
}

// Status reports the state of the client and, as far as the last sync and a
// single ls-remote tell, of the hub. It changes nothing.
func (c *Client) Status() (Status, error) {
	status := Status{Member: c.member, RegistryStatus: "unknown", Members: []MemberActivity{}, Requests: []string{}}

	state, err := c.Store.State()
	if err != nil {
		return status, err
	}
	if state.LastSync != "" {
		status.LastSync = &state.LastSync
	}
	heads, err := c.repo.LsRemote(protocol.HeadsPrefix + "*")
	switch {
	case err == nil:
		status.Online = true
		now := protocol.Timestamp(c.now())
		status.HubDataAsOf = &now
	case isRemoteError(err):
		heads = state.Heads
		if state.ObservedAt != "" {
			status.HubDataAsOf = &state.ObservedAt
		}
	default:
		return status, err
	}

	registry, err := c.readRegistry(func(protocol.Code, string, ...any) {})
	if err != nil {
		return status, err
	}
	if entry, ok := registry[c.member]; ok {
		status.RegistryStatus = entry.Status
	} else if len(registry) > 0 {
		status.RegistryStatus = "unregistered"
	}

	if status.PendingBatches, err = c.countPending(); err != nil {
		return status, err
	}
	entries, _, err := c.Store.ScanInbox()
	if err != nil {
		return status, err
	}
	for _, entry := range entries {
		if entry.Status == protocol.AckStatuses[0] {
			status.Unread++
		}
		if entry.PendingAck != "" {
			status.PendingAcks++
		}
	}

	refs, err := c.refs()
	if err != nil {
		return status, err
	}
	for ref, id := range heads {
		if (ref == protocol.RegistryRef || strings.HasPrefix(ref, protocol.MembersPrefix)) && refs[trackingRef(ref)] != id {
			status.UnsyncedChanges = true
		}
	}
	if status.Members, err = c.memberActivity(registry, refs); err != nil {
		return status, err
	}

	d := &doctor{c: c, exe: c.Exe, heads: heads, online: status.Online, registry: registry}
	status.Requests = d.pendingRequests()
	if status.Requests == nil {
		status.Requests = []string{}
	}
	if err := d.localChecks(); err != nil {
		return status, err
	}
	if !status.Online {
		status.Problems++ // DR01
	}
	for _, finding := range d.findings {
		if finding.Severity == SeverityProblem {
			status.Problems++
		}
	}
	return status, nil
}

// memberActivity reads, from the local copy of the hub, when each registered
// member last published and the agents in their latest messages.
func (c *Client) memberActivity(registry map[string]protocol.RegistryEntry, refs map[string]string) ([]MemberActivity, error) {
	latest := map[string]string{} // member -> head of their latest epoch
	latestEpoch := map[string]int{}
	for ref, head := range refs {
		member, epoch, ok := protocol.ParseStreamRef(trackingMembers, ref)
		if ok && protocol.EpochNumber(epoch) > latestEpoch[member] {
			latestEpoch[member], latest[member] = protocol.EpochNumber(epoch), head
		}
	}
	objects, err := c.objects()
	if err != nil {
		return nil, err
	}
	activity := make([]MemberActivity, 0, len(registry))
	for _, member := range sortedKeys(registry) {
		entry := MemberActivity{Member: member, Status: registry[member].Status, Agents: []string{}}
		if head := latest[member]; head != "" {
			commit, err := objects.ReadCommit(head)
			if err != nil {
				return nil, err
			}
			when := protocol.Timestamp(commit.Committed)
			entry.LastActivity = &when
			if entry.Agents, err = recentAgents(objects, head); err != nil {
				return nil, err
			}
		}
		activity = append(activity, entry)
	}
	return activity, nil
}

// recentAgents lists the distinct agent names in the messages of the last
// commits before head, most recent first.
func recentAgents(objects *gitx.ObjectReader, head string) ([]string, error) {
	agents := []string{}
	seen := map[string]bool{}
	for id, depth := head, 0; id != "" && depth < recentCommits; depth++ {
		commit, err := objects.ReadCommit(id)
		if err != nil {
			return nil, err
		}
		files, err := objects.ReadTree(id + ":messages")
		if err != nil {
			return nil, err
		}
		// Within a commit, the highest id (the latest message) comes first.
		sort.Slice(files, func(i, j int) bool { return files[i].Name > files[j].Name })
		for _, file := range files {
			data, err := objects.ReadBlob(file.ID, protocol.MaxMessageBytes)
			if errors.Is(err, gitx.ErrTooLarge) {
				continue
			} else if err != nil {
				return nil, err
			}
			var message struct {
				Agent string `json:"agent"`
			}
			if json.Unmarshal(data, &message) == nil && message.Agent != "" && !seen[message.Agent] {
				seen[message.Agent] = true
				agents = append(agents, message.Agent)
			}
		}
		id = ""
		if len(commit.Parents) > 0 {
			id = commit.Parents[0]
		}
	}
	return agents, nil
}

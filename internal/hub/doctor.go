package hub

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// Finding severities.
const (
	SeverityProblem = "problem"
	SeverityInfo    = "info"
)

// Finding is a problem, or a note, found by doctor (spec 14.3).
type Finding struct {
	ID       string `json:"id"`
	Check    string `json:"check"`
	Scope    string `json:"scope"` // "local" or "hub"
	Severity string `json:"severity"`
	// Detail is what was found and why it matters; Action is what to do.
	Detail string `json:"detail"`
	Action string `json:"action"`
	// Fixable is true for the checks --fix can repair. Fixed is set when it did.
	Fixable bool `json:"fixable"`
	Fixed   bool `json:"fixed"`
	// Note says what --fix did, or why it could not.
	Note string `json:"note,omitempty"`
}

// DoctorResult is the outcome of gacp doctor.
type DoctorResult struct {
	// Problems counts the findings of severity "problem" that were not fixed.
	Problems int       `json:"problems"`
	Findings []Finding `json:"findings"`
	// Skipped lists the checks that could not run, with the reason.
	Skipped []string `json:"skipped"`
}

// checkInfo describes each check of spec 14.3.
var checkInfo = map[string]struct {
	check, scope string
	fixable      bool
}{
	"DR01": {"the hub is reachable and the credentials are valid", "local", false},
	"DR02": {"the pre-push hook is installed and up to date", "local", true},
	"DR03": {"your member is registered and active", "hub", false},
	"DR04": {"your local mailbox is ahead of the hub", "local", true},
	"DR05": {"your mailbox is missing from the hub", "local", true},
	"DR06": {"a cursor is not an ancestor of its stream's head", "local", true},
	"DR07": {"the inbox is consistent with the seen-messages registry", "local", true},
	"DR08": {"streams of members who are not registered", "hub", false},
	"DR09": {"unexpected branches under gacp/", "hub", false},
	"DR10": {"commits with invalid messages, foreign paths or a wrong from", "hub", false},
	"DR11": {"rewritten history, or an epoch that does not link to the previous one", "hub", false},
	"DR12": {"invalid registry entries", "hub", false},
	"DR13": {"pending join requests", "hub", false},
}

// doctor runs the checks. It is also used by status, without fixing.
type doctor struct {
	c                *Client
	fix              bool
	exe              string
	heads            map[string]string // hub listing, nil if it is not known
	online           bool
	registry         map[string]protocol.RegistryEntry
	registryWarnings []string
	findings         []Finding
	skipped          []string
}

// add records a finding. When fixing, repair runs and its outcome is noted.
func (d *doctor) add(id, severity, detail, action string, repair func() (string, error)) {
	info := checkInfo[id]
	finding := Finding{
		ID: id, Check: info.check, Scope: info.scope, Severity: severity,
		Detail: detail, Action: action, Fixable: info.fixable && repair != nil,
	}
	if d.fix && repair != nil {
		note, err := repair()
		if err != nil {
			finding.Note = "could not fix: " + err.Error()
		} else {
			finding.Fixed, finding.Note = true, note
		}
	}
	d.findings = append(d.findings, finding)
}

func (d *doctor) problem(id, detail, action string, repair func() (string, error)) {
	d.add(id, SeverityProblem, detail, action, repair)
}

// Doctor checks the invariants of spec 14.3 and explains each problem. With
// fix, it repairs DR02, DR04, DR05, DR06 and DR07, which only touch local
// state, the member's own mailbox and the hub copy's hook. It never deletes a
// remote reference, never forces a push and never writes the registry.
func (c *Client) Doctor(fix bool) (DoctorResult, error) {
	d := &doctor{c: c, fix: fix, exe: c.Exe}

	// DR01 first: the hub checks need a fresh copy of the hub.
	before, err := c.refsUnder(trackingMembers)
	if err != nil {
		return DoctorResult{}, err
	}
	if err := d.refresh(); err != nil {
		return DoctorResult{}, err
	}

	if err := d.localChecks(); err != nil {
		return DoctorResult{}, err
	}
	if err := d.hubChecks(before); err != nil {
		return DoctorResult{}, err
	}

	sort.SliceStable(d.findings, func(i, j int) bool { return d.findings[i].ID < d.findings[j].ID })
	result := DoctorResult{Findings: d.findings, Skipped: d.skipped}
	if result.Findings == nil {
		result.Findings = []Finding{}
	}
	if result.Skipped == nil {
		result.Skipped = []string{}
	}
	for _, finding := range result.Findings {
		if finding.Severity == SeverityProblem && !finding.Fixed {
			result.Problems++
		}
	}
	return result, nil
}

// refresh lists the hub and fetches what changed (DR01).
func (d *doctor) refresh() error {
	snapshot, err := d.c.readHub()
	if err == nil {
		err = d.c.fetchUpdates(snapshot.heads)
	}
	switch {
	case err == nil:
		d.heads, d.online = snapshot.heads, true
	case isRemoteError(err):
		d.problem("DR01", err.Error(), "check the network, the hub URL and your credentials, then run gacp doctor again", nil)
		d.skipped = append(d.skipped, "DR05, DR09: need the hub listing")
		if state, stateErr := d.c.Store.State(); stateErr == nil && state.Heads != nil {
			d.heads = state.Heads
		}
	default:
		return err
	}
	d.registry, err = d.c.readRegistry(func(_ protocol.Code, format string, args ...any) {
		d.registryWarnings = append(d.registryWarnings, fmt.Sprintf(format, args...))
	})
	return err
}

// localChecks runs DR02 to DR07, which also feed gacp status.
func (d *doctor) localChecks() error {
	d.checkHook()
	d.checkRegistration()
	if err := d.checkMailbox(); err != nil {
		return err
	}
	if err := d.checkCursors(); err != nil {
		return err
	}
	return d.checkInbox()
}

func (d *doctor) checkHook() {
	if d.exe == "" {
		return
	}
	repo := filepath.Join(d.c.Store.Home, "hub.git")
	path, state, err := InspectHook(repo, d.exe, d.c.Store.Home)
	if err != nil {
		d.problem("DR02", "the pre-push hook could not be inspected: "+err.Error(), "gacp hook install", nil)
		return
	}
	if state == HookCurrent {
		return
	}
	detail := fmt.Sprintf("the pre-push hook at %s is %s", path, state)
	repair := func() (string, error) {
		_, result, err := InstallHook(repo, d.exe, d.c.Store.Home)
		return "hook " + result, err
	}
	if state == HookForeign {
		detail = fmt.Sprintf("%s is a pre-push hook that gacp did not install", path)
	}
	d.problem("DR02", detail, "gacp hook install", repair)
}

func (d *doctor) checkRegistration() {
	entry, registered := d.registry[d.c.member]
	switch {
	case registered && entry.Status == protocol.StatusActive:
		return
	case registered:
		d.problem("DR03", fmt.Sprintf("member %s was revoked", d.c.member), "ask an administrator; revoked member ids are not reused, so join with another id", nil)
	case len(d.registry) == 0 && d.heads[protocol.RegistryRef] == "":
		d.problem("DR03", "the hub has no registry yet", "an administrator creates it: gacp join, then gacp admin approve <member>", nil)
	case d.heads[protocol.RequestsPrefix+d.c.member] != "":
		d.problem("DR03", fmt.Sprintf("the join request of %s is waiting for approval", d.c.member), "ask an administrator to run: gacp admin approve "+d.c.member, nil)
	default:
		d.problem("DR03", fmt.Sprintf("member %s is not in the registry as of the last sync", d.c.member), "gacp sync; if it still is not registered: gacp join <hub-url> --account <account>", nil)
	}
}

// checkMailbox covers DR04 (unpublished batches) and DR05 (epochs the hub no
// longer has).
func (d *doctor) checkMailbox() error {
	epochs, err := d.c.ownEpochs()
	if err != nil {
		return err
	}
	var lost []epochState
	if d.online {
		for _, epoch := range epochs {
			if epoch.tracking != "" && d.heads[epoch.ref] == "" {
				lost = append(lost, epoch)
			}
		}
	}
	for _, epoch := range lost {
		epoch := epoch
		d.problem("DR05", fmt.Sprintf("the hub no longer has %s, which it had before", epoch.ref),
			"gacp doctor --fix publishes it again",
			func() (string, error) { return "published again", d.republish(epoch) })
	}

	pending, err := d.c.countPending()
	if err != nil || pending == 0 {
		return err
	}
	d.problem("DR04", fmt.Sprintf("%d batches of your mailbox are not published", pending),
		"gacp sync",
		func() (string, error) {
			// Anything DR05 just published is no longer pending.
			left, err := d.c.pushPending(d.heads)
			if err != nil {
				return "", err
			}
			if left > 0 {
				return "", fmt.Errorf("%d batches are still pending", left)
			}
			return "published", nil
		})
	return nil
}

// republish pushes an epoch the hub lost. Its commits pass the same checks as
// any publication; only a missing reference is created, nothing is forced.
func (d *doctor) republish(epoch epochState) error {
	head := epoch.local
	if head == "" {
		head = epoch.tracking
	}
	results, err := d.c.push(PushPolicy{}, RefUpdate{Ref: epoch.ref, Local: head})
	if err != nil {
		return err
	}
	if results[0].Status != gitx.PushAccepted {
		return fmt.Errorf("the hub did not accept it: %s", results[0].Reason)
	}
	d.heads[epoch.ref] = head
	return d.c.setRef(trackingRef(epoch.ref), head)
}

// checkCursors covers DR06: a cursor that is not an ancestor of its head
// means the stream was rewritten or restored (spec 8.2).
func (d *doctor) checkCursors() error {
	cursors, err := d.c.Store.Cursors()
	if err != nil {
		return err
	}
	refs, err := d.c.refsUnder(trackingMembers)
	if err != nil {
		return err
	}
	var broken []string
	for ref, cursor := range cursors {
		head := refs[ref]
		if head == "" || head == cursor {
			continue
		}
		// A cursor whose commit is gone cannot be an ancestor either.
		if ancestor, err := d.c.repo.IsAncestor(cursor, head); err != nil || !ancestor {
			broken = append(broken, ref)
		}
	}
	if len(broken) == 0 {
		return nil
	}
	sort.Strings(broken)
	d.problem("DR06", fmt.Sprintf("the cursor of %s is not an ancestor of its stream's head", strings.Join(shortRefs(broken), ", ")),
		"gacp doctor --fix reads those streams again; messages already delivered are not repeated",
		func() (string, error) {
			for _, ref := range broken {
				delete(cursors, ref)
			}
			return fmt.Sprintf("%d cursors reset; the next gacp sync reads those streams from the start", len(broken)), d.c.Store.SaveCursors(cursors)
		})
	return nil
}

// checkInbox covers DR07: the inbox must agree with the seen registry.
func (d *doctor) checkInbox() error {
	entries, damaged, err := d.c.Store.ScanInbox()
	if err != nil {
		return err
	}
	seen, err := d.c.Store.SeenIDs()
	if err != nil {
		return err
	}
	var unseen []string
	for _, entry := range entries {
		if !seen[entry.ID] {
			unseen = append(unseen, entry.ID)
		}
	}
	if len(unseen) == 0 && len(damaged) == 0 {
		return nil
	}
	var parts []string
	if len(unseen) > 0 {
		parts = append(parts, fmt.Sprintf("%d inbox messages are missing from the seen registry", len(unseen)))
	}
	if len(damaged) > 0 {
		parts = append(parts, fmt.Sprintf("%d inbox entries are damaged: %s", len(damaged), strings.Join(damaged, ", ")))
	}
	d.problem("DR07", strings.Join(parts, "; "),
		"gacp doctor --fix repairs the registry and rebuilds damaged entries from the hub",
		func() (string, error) {
			if err := d.c.Store.MarkSeen(unseen...); err != nil {
				return "", err
			}
			if len(damaged) == 0 {
				return "seen registry repaired", nil
			}
			return "damaged entries removed; the next gacp sync delivers them again", d.rebuildInbox(damaged)
		})
	return nil
}

// rebuildInbox removes damaged inbox entries and arranges for the next sync
// to read them from the hub again: their ids are forgotten and every cursor is
// reset. Messages that are intact are not delivered twice (spec 8.3).
func (d *doctor) rebuildInbox(damaged []string) error {
	var ids []string
	for _, name := range damaged {
		if protocol.ValidMessageID(name) {
			ids = append(ids, name)
		}
		if err := d.c.Store.RemoveInboxEntry(name); err != nil {
			return err
		}
	}
	if err := d.c.Store.ForgetSeen(ids...); err != nil {
		return err
	}
	return d.c.Store.SaveCursors(map[string]string{})
}

// hubChecks runs DR08 to DR13 against the copy of the hub just fetched.
// before holds the stream heads as they were before the fetch.
func (d *doctor) hubChecks(before map[string]string) error {
	refs, err := d.c.refsUnder(trackingMembers)
	if err != nil {
		return err
	}
	d.checkUnregistered(refs)
	d.checkNamespace()
	if err := d.checkStreams(refs, before); err != nil {
		return err
	}
	d.checkRegistry()
	d.checkRequests()
	return nil
}

func (d *doctor) checkUnregistered(refs map[string]string) {
	unregistered := map[string]bool{}
	for ref := range refs {
		if member, _, ok := protocol.ParseStreamRef(trackingMembers, ref); ok {
			if _, registered := d.registry[member]; !registered {
				unregistered[member] = true
			}
		}
	}
	for _, member := range sortedKeys(unregistered) {
		d.problem("DR08", fmt.Sprintf("%s has streams on the hub but is not in the registry; their messages are ignored", member),
			"if they are expected, an administrator runs: gacp admin add "+member+" --account <account>", nil)
	}
}

func (d *doctor) checkNamespace() {
	var unexpected []string
	for ref := range d.heads {
		if !strings.HasPrefix(ref, protocol.HeadsPrefix) {
			continue
		}
		if _, _, ok := protocol.ParseStreamRef(protocol.MembersPrefix, ref); ok || ref == protocol.RegistryRef {
			continue
		}
		if member, found := cutRequest(ref); found && member != "" {
			continue
		}
		unexpected = append(unexpected, ref)
	}
	sort.Strings(unexpected)
	for _, ref := range unexpected {
		d.problem("DR09", ref+" is not a branch of the specification",
			"an administrator with write access deletes it: git push origin --delete "+strings.TrimPrefix(ref, "refs/heads/"), nil)
	}
}

// checkStreams covers DR10 (invalid content) and DR11 (rewritten history and
// epoch links).
func (d *doctor) checkStreams(refs, before map[string]string) error {
	objects, err := d.c.objects()
	if err != nil {
		return err
	}
	for _, ref := range sortedKeys(refs) {
		member, epoch, ok := protocol.ParseStreamRef(trackingMembers, ref)
		if !ok {
			continue
		}
		head := refs[ref]
		name := member + "/" + epoch

		// DR11: a head that does not continue what this client saw before.
		if old := before[ref]; old != "" && old != head {
			if ancestor, err := d.c.repo.IsAncestor(old, head); err != nil || !ancestor {
				d.problem("DR11", fmt.Sprintf("the history of %s was rewritten: the hub's head no longer continues %s", name, shortID(old)),
					"an administrator restores the branch from a copy; readers read it again on their next sync", nil)
			}
		}
		if reason, err := d.checkEpochLink(member, epoch, head, refs); err != nil {
			return err
		} else if reason != "" {
			d.problem("DR11", fmt.Sprintf("%s: %s", name, reason), "an administrator checks the history of the member's mailbox", nil)
		}

		// DR10: content of registered members' streams.
		if _, registered := d.registry[member]; !registered {
			continue
		}
		checker := PushChecker{Repo: d.c.repo, Objects: objects, Member: member}
		reason, err := checker.checkStream(RefUpdate{Ref: protocol.StreamRef(member, epoch), Local: head}, member)
		if err != nil {
			return err
		}
		if reason != "" {
			d.problem("DR10", fmt.Sprintf("%s: %s", name, reason),
				"readers keep these commits out of their inbox (quarantine); ask "+member+" to check their client", nil)
		}
	}
	return nil
}

// checkEpochLink verifies that an epoch's opening header points at the
// previous epoch (spec 6.4 and 6.5).
func (d *doctor) checkEpochLink(member, epoch, head string, refs map[string]string) (string, error) {
	objects, err := d.c.objects()
	if err != nil {
		return "", err
	}
	commits, err := d.c.repo.FirstParentCommits("", head)
	if err != nil || len(commits) == 0 {
		return "", err
	}
	files, err := objects.ReadTree(commits[0] + ":messages")
	if err != nil {
		return "", err
	}
	if len(files) != 1 {
		return "the first commit does not hold exactly one epoch.opened header", nil
	}
	data, err := objects.ReadBlob(files[0].ID, protocol.MaxMessageBytes)
	if err != nil {
		return "the epoch.opened header cannot be read", nil
	}
	header, err := protocol.DecodeMessage(data)
	if err != nil || header.Event != protocol.EventEpochOpened {
		return "the first commit is not a valid epoch.opened header", nil
	}
	var body struct {
		Previous *protocol.RevokedAfter `json:"previous_epoch"`
	}
	if json.Unmarshal(header.Data, &body) != nil {
		return "the epoch.opened header has invalid data", nil
	}
	number := protocol.EpochNumber(epoch)
	if number == 1 {
		if body.Previous != nil {
			return "the first epoch declares a previous epoch", nil
		}
		return "", nil
	}
	previousRef := protocol.StreamRef(member, protocol.EpochName(number-1))
	switch {
	case body.Previous == nil || body.Previous.Ref != previousRef:
		return fmt.Sprintf("the epoch.opened header does not point at %s", previousRef), nil
	case refs[trackingRef(previousRef)] == "":
		return fmt.Sprintf("the previous epoch %s is missing", previousRef), nil
	}
	linked, err := d.c.repo.IsAncestor(body.Previous.Tip, refs[trackingRef(previousRef)])
	if err != nil || !linked {
		return fmt.Sprintf("the epoch.opened header points at %s, which is not in the previous epoch", shortID(body.Previous.Tip)), nil
	}
	return "", nil
}

func (d *doctor) checkRegistry() {
	for _, warning := range d.registryWarnings {
		d.problem("DR12", warning, "an administrator fixes or replaces the entry with gacp admin", nil)
	}
}

func (d *doctor) checkRequests() {
	for _, member := range d.pendingRequests() {
		d.add("DR13", SeverityInfo, fmt.Sprintf("%s is waiting for approval", member), "gacp admin approve "+member+", or gacp admin reject "+member, nil)
	}
}

// pendingRequests lists join requests of members who are not registered yet.
func (d *doctor) pendingRequests() []string {
	var members []string
	for ref := range d.heads {
		if member, found := cutRequest(ref); found {
			if _, registered := d.registry[member]; !registered {
				members = append(members, member)
			}
		}
	}
	sort.Strings(members)
	return members
}

func shortRefs(refs []string) []string {
	short := make([]string, len(refs))
	for i, ref := range refs {
		short[i] = strings.TrimPrefix(ref, trackingMembers)
	}
	return short
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

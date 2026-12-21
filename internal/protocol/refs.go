package protocol

import (
	"encoding/json"
	"strings"
)

// Reference layout of spec section 6.1.
const (
	HeadsPrefix   = "refs/heads/gacp/"
	MembersPrefix = "refs/heads/gacp/members/"
	RegistryRef   = "refs/heads/gacp/registry"
)

// StreamRef is the branch of a member's epoch.
func StreamRef(member, epoch string) string {
	return MembersPrefix + member + "/" + epoch
}

// ParseStreamRef splits a stream branch name, with or without a different
// prefix such as "refs/remotes/gacp/members/", into member and epoch.
func ParseStreamRef(prefix, ref string) (member, epoch string, ok bool) {
	rest, found := strings.CutPrefix(ref, prefix)
	if !found {
		return "", "", false
	}
	member, epoch, found = strings.Cut(rest, "/")
	if !found || !ValidMember(member) || EpochNumber(epoch) == 0 {
		return "", "", false
	}
	return member, epoch, true
}

// RegistryEntry is a members/<member>.json file on gacp/registry (spec 6.6).
type RegistryEntry struct {
	Kind         string        `json:"kind"`
	Member       string        `json:"member"`
	Account      string        `json:"account"`
	Status       string        `json:"status"`
	RevokedAfter *RevokedAfter `json:"revoked_after"`
}

// RevokedAfter is the last accepted point of a revoked member.
type RevokedAfter struct {
	Ref string `json:"ref"`
	Tip string `json:"tip"`
}

// DecodeRegistryEntry validates and parses a registry entry.
func DecodeRegistryEntry(data []byte) (RegistryEntry, error) {
	if err := ValidateRegistryDocument(data); err != nil {
		return RegistryEntry{}, err
	}
	var entry RegistryEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return RegistryEntry{}, Errorf(ErrInvalidMessage, "cannot decode registry entry: %v", err)
	}
	if entry.Kind != "member" {
		return RegistryEntry{}, Errorf(ErrInvalidMessage, "registry entries must have kind \"member\", got %q", entry.Kind)
	}
	return entry, nil
}

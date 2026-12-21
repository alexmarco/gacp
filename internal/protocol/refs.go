package protocol

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Reference layout of spec section 6.1.
const (
	HeadsPrefix    = "refs/heads/gacp/"
	MembersPrefix  = "refs/heads/gacp/members/"
	RegistryRef    = "refs/heads/gacp/registry"
	RequestsPrefix = "refs/heads/gacp/requests/"
)

// Registry entry states (spec 6.6).
const (
	StatusActive  = "active"
	StatusRevoked = "revoked"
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
	Protocol   string `json:"protocol"`
	Version    string `json:"version"`
	Kind       string `json:"kind"`
	Member     string `json:"member"`
	Account    string `json:"account"`
	Status     string `json:"status"`
	ApprovedAt string `json:"approved_at"`
	ApprovedBy string `json:"approved_by"`
	RevokedAt  string `json:"revoked_at,omitempty"`
	RevokedBy  string `json:"revoked_by,omitempty"`
	// RevokedAfter is nil for a revoked member who never published.
	RevokedAfter *RevokedAfter `json:"revoked_after"`
	Note         string        `json:"note,omitempty"`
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

// Encode serializes and validates the entry. revoked_after is written only
// for revoked members, as null when they never published.
func (e RegistryEntry) Encode() ([]byte, error) {
	type document struct {
		Protocol     string          `json:"protocol"`
		Version      string          `json:"version"`
		Kind         string          `json:"kind"`
		Member       string          `json:"member"`
		Account      string          `json:"account"`
		Status       string          `json:"status"`
		ApprovedAt   string          `json:"approved_at"`
		ApprovedBy   string          `json:"approved_by"`
		RevokedAt    string          `json:"revoked_at,omitempty"`
		RevokedBy    string          `json:"revoked_by,omitempty"`
		RevokedAfter json.RawMessage `json:"revoked_after,omitempty"`
		Note         string          `json:"note,omitempty"`
	}
	doc := document{
		Protocol: "gacp", Version: Version, Kind: "member", Member: e.Member, Account: e.Account,
		Status: e.Status, ApprovedAt: e.ApprovedAt, ApprovedBy: e.ApprovedBy,
		RevokedAt: e.RevokedAt, RevokedBy: e.RevokedBy, Note: e.Note,
	}
	if e.Status == StatusRevoked {
		doc.RevokedAfter = json.RawMessage("null")
		if e.RevokedAfter != nil {
			after, err := json.Marshal(e.RevokedAfter)
			if err != nil {
				return nil, err
			}
			doc.RevokedAfter = after
		}
	}
	return encodeDocument(doc)
}

// MarshalJSON writes the entry exactly as it is stored in the registry.
func (e RegistryEntry) MarshalJSON() ([]byte, error) {
	return e.Encode()
}

// JoinRequest is the request.json file of a gacp/requests/<member> branch
// (spec 6.7).
type JoinRequest struct {
	Protocol  string `json:"protocol"`
	Version   string `json:"version"`
	Kind      string `json:"kind"`
	Member    string `json:"member"`
	Account   string `json:"account"`
	CreatedAt string `json:"created_at"`
	Note      string `json:"note,omitempty"`
}

// DecodeJoinRequest validates and parses a join request.
func DecodeJoinRequest(data []byte) (JoinRequest, error) {
	if err := ValidateRegistryDocument(data); err != nil {
		return JoinRequest{}, err
	}
	var request JoinRequest
	if err := json.Unmarshal(data, &request); err != nil {
		return JoinRequest{}, Errorf(ErrInvalidMessage, "cannot decode join request: %v", err)
	}
	if request.Kind != "join-request" {
		return JoinRequest{}, Errorf(ErrInvalidMessage, "join requests must have kind \"join-request\", got %q", request.Kind)
	}
	return request, nil
}

// Encode serializes and validates the request.
func (r JoinRequest) Encode() ([]byte, error) {
	r.Protocol, r.Version, r.Kind = "gacp", Version, "join-request"
	return encodeDocument(r)
}

func encodeDocument(document any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(document); err != nil {
		return nil, err
	}
	data := buffer.Bytes()
	if err := ValidateRegistryDocument(data); err != nil {
		return nil, err
	}
	return data, nil
}

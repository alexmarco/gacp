package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Message types (spec section 5.3).
const (
	TypeMessage  = "message"
	TypeRequest  = "request"
	TypeResponse = "response"
	TypeEvent    = "event"
	TypeAck      = "ack"
	TypeError    = "error"
)

// Ack statuses in order (spec section 9.2).
var AckStatuses = []string{"received", "accepted", "processed"}

// EventEpochOpened is the header event of every epoch (spec section 6.4).
const EventEpochOpened = "epoch.opened"

// Broadcast is the reserved recipient for every member.
const Broadcast = "*"

// Message is the wire format of spec section 5.2. Unknown x- extensions are
// not kept: readers store the original bytes when they need them.
type Message struct {
	Protocol       string          `json:"protocol"`
	Version        string          `json:"version"`
	ID             string          `json:"id"`
	From           string          `json:"from"`
	Agent          string          `json:"agent,omitempty"`
	To             []string        `json:"to"`
	Type           string          `json:"type"`
	CreatedAt      string          `json:"created_at"`
	Subject        string          `json:"subject,omitempty"`
	Body           *Body           `json:"body,omitempty"`
	ConversationID string          `json:"conversation_id,omitempty"`
	ReplyTo        string          `json:"reply_to,omitempty"`
	RequiresAck    bool            `json:"requires_ack,omitempty"`
	Context        json.RawMessage `json:"context,omitempty"`
	Event          string          `json:"event,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
	Status         string          `json:"status,omitempty"`
	Error          *ErrorInfo      `json:"error,omitempty"`
}

// Body is the content of a message.
type Body struct {
	Format  string `json:"format"`
	Content string `json:"content"`
}

// ErrorInfo is the payload of an error message.
type ErrorInfo struct {
	Code      string `json:"code"`
	Retryable bool   `json:"retryable"`
	Message   string `json:"message,omitempty"`
}

// Encode serializes the message as spec section 5.1 requires and validates it.
func (m Message) Encode() ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(m); err != nil {
		return nil, Errorf(ErrInvalidMessage, "cannot encode message: %v", err)
	}
	data := buffer.Bytes()
	if err := ValidateMessage(data); err != nil {
		return nil, err
	}
	return data, nil
}

// DecodeMessage validates and parses a serialized message.
func DecodeMessage(data []byte) (Message, error) {
	if err := ValidateMessage(data); err != nil {
		return Message{}, err
	}
	var message Message
	if err := json.Unmarshal(data, &message); err != nil {
		return Message{}, Errorf(ErrInvalidMessage, "cannot decode message: %v", err)
	}
	return message, nil
}

// Timestamp formats t as the created_at value of spec section 5.2.
func Timestamp(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// AddressedTo applies the addressing rule of spec section 5.4 for a client of
// member.
func (m Message) AddressedTo(member string) bool {
	toMember := slices.Contains(m.To, member)
	if m.From == member {
		return toMember
	}
	return toMember || slices.Contains(m.To, Broadcast)
}

// Conversation returns the conversation a reply to m belongs to (spec 5.5).
func (m Message) Conversation() string {
	if m.ConversationID != "" {
		return m.ConversationID
	}
	return m.ID
}

var (
	memberPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	epochPattern  = regexp.MustCompile(`^e[0-9]{6}$`)
	uuidv7Pattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
)

// ValidMember reports whether id is a valid member identifier (spec 4.1).
func ValidMember(id string) bool {
	if !memberPattern.MatchString(id) {
		return false
	}
	return !strings.Contains(id, "..") && !strings.HasSuffix(id, ".") && !strings.HasSuffix(id, ".lock")
}

// ValidMessageID reports whether id is a lowercase UUIDv7.
func ValidMessageID(id string) bool {
	return uuidv7Pattern.MatchString(id)
}

// EpochName formats an epoch number: 1 becomes "e000001".
func EpochName(number int) string {
	return fmt.Sprintf("e%06d", number)
}

// EpochNumber parses an epoch name, returning 0 if it is not valid.
func EpochNumber(name string) int {
	if !epochPattern.MatchString(name) {
		return 0
	}
	number, _ := strconv.Atoi(name[1:])
	return number
}

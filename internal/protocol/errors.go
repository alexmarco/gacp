package protocol

import "fmt"

// Code is a client error code from spec section 12.
type Code string

const (
	ErrInvalidMessage     Code = "E_INVALID_MESSAGE"
	ErrTooLarge           Code = "E_TOO_LARGE"
	ErrUnsupportedVersion Code = "E_UNSUPPORTED_VERSION"
	ErrPublishDenied      Code = "E_PUBLISH_DENIED"
	ErrRemoteUnavailable  Code = "E_REMOTE_UNAVAILABLE"
	ErrRejectedNonFF      Code = "E_REJECTED_NON_FF"
	ErrDiscontinuity      Code = "E_DISCONTINUITY"
	ErrUnregisteredMember Code = "E_UNREGISTERED_MEMBER"
)

// Client-side codes that are not part of the protocol.
const (
	ErrNotConfigured     Code = "E_NOT_CONFIGURED"
	ErrMigrationRequired Code = "E_MIGRATION_REQUIRED"
	ErrLocked            Code = "E_LOCKED"
	ErrNotFound          Code = "E_NOT_FOUND"
	// ErrMemberTaken: the member id is registered, revoked or requested by
	// another account.
	ErrMemberTaken Code = "E_MEMBER_TAKEN"
	// ErrAlreadyConfigured: the state directory belongs to another hub or member.
	ErrAlreadyConfigured Code = "E_ALREADY_CONFIGURED"
	// ErrHookExists: a pre-push hook that gacp did not install is in the way.
	ErrHookExists Code = "E_HOOK_EXISTS"
	// ErrProblemsFound: gacp doctor found problems.
	ErrProblemsFound Code = "E_PROBLEMS_FOUND"
)

// Error is a protocol error with a code, a human message and, when the caller
// can recover, the command that fixes it.
type Error struct {
	Code      Code
	Message   string
	Run       string
	Retryable bool
}

func (e *Error) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// Errorf builds an Error with a formatted message.
func Errorf(code Code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

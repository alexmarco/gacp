package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/alexmarco/gacp/internal/protocol"
)

// Exit codes. They are part of the command-line contract.
const (
	ExitOK          = 0
	ExitFailure     = 1
	ExitUsage       = 2
	ExitPermission  = 3
	ExitNotFound    = 4
	ExitConflict    = 5
	codeUsage       = "E_USAGE"
	codeInternal    = "E_INTERNAL"
	documentationAt = "https://github.com/alexmarco/gacp/blob/main/spec/gacp-0.1.md"
)

// exitCodes maps each protocol error code to its exit code.
var exitCodes = map[protocol.Code]int{
	protocol.ErrInvalidMessage:     ExitUsage,
	protocol.ErrTooLarge:           ExitUsage,
	protocol.ErrUnsupportedVersion: ExitFailure,
	protocol.ErrPublishDenied:      ExitPermission,
	protocol.ErrRemoteUnavailable:  ExitFailure,
	protocol.ErrRejectedNonFF:      ExitConflict,
	protocol.ErrDiscontinuity:      ExitFailure,
	protocol.ErrUnregisteredMember: ExitConflict,
	protocol.ErrNotConfigured:      ExitConflict,
	protocol.ErrMigrationRequired:  ExitConflict,
	protocol.ErrLocked:             ExitConflict,
	protocol.ErrNotFound:           ExitNotFound,
	protocol.ErrMemberTaken:        ExitConflict,
	protocol.ErrAlreadyConfigured:  ExitConflict,
	protocol.ErrHookExists:         ExitConflict,
	protocol.ErrProblemsFound:      ExitFailure,
}

// usageError marks invalid invocations: unknown commands, flags or arguments.
type usageError struct{ err error }

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

type errorBody struct {
	Code      string `json:"code"`
	ExitCode  int    `json:"exit_code"`
	Message   string `json:"message"`
	Run       string `json:"run,omitempty"`
	Retryable bool   `json:"retryable"`
}

// describe turns any error returned by a command into its reported form.
func describe(err error) errorBody {
	var protocolError *protocol.Error
	var invocation *usageError
	switch {
	case errors.As(err, &protocolError):
		exitCode, known := exitCodes[protocolError.Code]
		if !known {
			exitCode = ExitFailure
		}
		return errorBody{
			Code:      string(protocolError.Code),
			ExitCode:  exitCode,
			Message:   protocolError.Message,
			Run:       protocolError.Run,
			Retryable: protocolError.Retryable,
		}
	case errors.As(err, &invocation):
		return errorBody{Code: codeUsage, ExitCode: ExitUsage, Message: invocation.Error(), Run: "gacp --help"}
	default:
		return errorBody{Code: codeInternal, ExitCode: ExitFailure, Message: err.Error()}
	}
}

// report writes the error to stderr, as JSON when requested, and returns the
// exit code.
func report(stderr io.Writer, err error, asJSON bool) int {
	body := describe(err)
	if asJSON {
		encoder := json.NewEncoder(stderr)
		_ = encoder.Encode(map[string]errorBody{"error": body})
		return body.ExitCode
	}
	fmt.Fprintf(stderr, "Error: %s\n", body.Message)
	if body.Run != "" {
		fmt.Fprintf(stderr, "Run: %s\n", body.Run)
	}
	return body.ExitCode
}

package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/hub"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

// openClient opens the state directory ($GACP_HOME or the platform default).
func openClient(opts *options) (*hub.Client, error) {
	home, err := store.DefaultHome()
	if err != nil {
		return nil, err
	}
	agent := opts.agent
	if agent == "" {
		agent = os.Getenv("GACP_AGENT")
	}
	client, err := hub.Open(home, agent)
	if err != nil {
		return nil, err
	}
	// Without the path, status and doctor cannot tell whether the hook is current.
	client.Exe, _ = os.Executable()
	return client, nil
}

func writeJSON(out io.Writer, value any) error {
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	return encoder.Encode(value)
}

func newSendCommand(opts *options) *cobra.Command {
	var (
		message                 protocol.Message
		body, bodyFile, format  string
		data, context           string
		errorCode, errorMessage string
		retryable               bool
	)
	cmd := &cobra.Command{
		Use:   "send",
		Short: "Publish a message to other members",
		Long: "Publish a message in your mailbox. The message is saved locally first; if the hub\n" +
			"cannot be reached it stays in the outbox and the next 'gacp sync' publishes it.\n" +
			"Prints the message id.",
		Example: "  gacp send --to bob --type request --subject \"Review PR 12\" --body \"Can you review it?\"\n" +
			"  git diff | gacp send --to bob --body-file - --format text/plain\n" +
			"  gacp send --type response --reply-to 0193... --body \"Done\" --json",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			content, hasBody, err := readBody(cmd.InOrStdin(), body, bodyFile)
			if err != nil {
				return err
			}
			if hasBody {
				message.Body = &protocol.Body{Format: format, Content: content}
			}
			switch message.Type {
			case protocol.TypeMessage, protocol.TypeRequest, protocol.TypeResponse:
				if !hasBody {
					return &usageError{err: fmt.Errorf("a %s needs a body: use --body or --body-file", message.Type)}
				}
			case protocol.TypeAck:
				return &usageError{err: fmt.Errorf("acks are published with 'gacp ack'")}
			case protocol.TypeError:
				message.Error = &protocol.ErrorInfo{Code: errorCode, Retryable: retryable, Message: errorMessage}
			}
			if message.Type == protocol.TypeResponse && message.ReplyTo == "" {
				return &usageError{err: fmt.Errorf("a response needs --reply-to <message-id>")}
			}
			if data != "" {
				message.Data = json.RawMessage(data)
			}
			if context != "" {
				message.Context = json.RawMessage(context)
			}
			if len(message.To) == 0 && message.ReplyTo == "" {
				return &usageError{err: fmt.Errorf("give at least one recipient with --to (a member id, or * for everyone)")}
			}

			client, err := openClient(opts)
			if err != nil {
				return err
			}
			defer client.Close()
			result, err := client.Send(message)
			if err != nil {
				return err
			}
			if !result.Published {
				fmt.Fprintf(cmd.ErrOrStderr(), "Warning: the hub could not be reached; %s is saved and 'gacp sync' will publish it\n", result.ID)
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), result.ID)
			return err
		},
	}
	flags := cmd.Flags()
	flags.StringSliceVar(&message.To, "to", nil, "recipient member ids, or * for everyone (repeatable)")
	flags.StringVar(&message.Type, "type", protocol.TypeMessage, "message, request, response, event or error")
	flags.StringVar(&message.Subject, "subject", "", "short subject (up to 200 characters)")
	flags.StringVar(&body, "body", "", "message body")
	flags.StringVar(&bodyFile, "body-file", "", "read the body from a file, or - for stdin")
	flags.StringVar(&format, "format", "text/plain", "body format: text/plain, text/markdown or application/json")
	flags.StringVar(&message.ReplyTo, "reply-to", "", "id of the message this one answers")
	flags.StringVar(&message.ConversationID, "conversation", "", "conversation id (defaults to the replied message's)")
	flags.BoolVar(&message.RequiresAck, "requires-ack", false, "ask recipients to acknowledge")
	flags.StringVar(&message.Event, "event", "", "event name for --type event, such as build.finished")
	flags.StringVar(&data, "data", "", "JSON object with event data")
	flags.StringVar(&context, "context", "", "JSON object with context, such as {\"repository\":\"api\"}")
	flags.StringVar(&errorCode, "error-code", "", "error code for --type error, such as build_failed")
	flags.StringVar(&errorMessage, "error-message", "", "error description for --type error")
	flags.BoolVar(&retryable, "retryable", false, "the error of --type error can be retried")
	return cmd
}

func readBody(stdin io.Reader, body, bodyFile string) (string, bool, error) {
	switch {
	case body != "" && bodyFile != "":
		return "", false, &usageError{err: fmt.Errorf("use either --body or --body-file, not both")}
	case bodyFile == "-":
		data, err := io.ReadAll(stdin)
		return string(data), true, err
	case bodyFile != "":
		data, err := os.ReadFile(bodyFile)
		if err != nil {
			return "", false, &usageError{err: err}
		}
		return string(data), true, nil
	default:
		return body, body != "", nil
	}
}

func newSyncCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "sync",
		Short: "Publish pending messages and receive new ones",
		Long: "Publish the outbox, receive new messages into the inbox and acknowledge those\n" +
			"that ask for it. Problems with received content are reported as warnings.",
		Example: "  gacp sync\n  gacp sync --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := openClient(opts)
			if err != nil {
				return err
			}
			defer client.Close()
			result, syncErr := client.Sync()
			if opts.json {
				if err := writeJSON(cmd.OutOrStdout(), result); err != nil {
					return err
				}
			} else {
				for _, warning := range result.Warnings {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s: %s\n", warning.Code, warning.Message)
				}
				fmt.Fprintf(cmd.OutOrStdout(), "delivered %d, pending %d\n", result.Delivered, result.Pending)
			}
			return syncErr
		},
	}
}

type inboxSummary struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	From           string `json:"from"`
	Agent          string `json:"agent,omitempty"`
	Type           string `json:"type"`
	Subject        string `json:"subject,omitempty"`
	CreatedAt      string `json:"created_at"`
	ConversationID string `json:"conversation_id,omitempty"`
	ReplyTo        string `json:"reply_to,omitempty"`
	RequiresAck    bool   `json:"requires_ack,omitempty"`
}

func newInboxCommand(opts *options) *cobra.Command {
	inbox := &cobra.Command{
		Use:     "inbox",
		Short:   "Read received messages",
		Example: "  gacp inbox list\n  gacp inbox show 0193...",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	var all bool
	list := &cobra.Command{
		Use:   "list",
		Short: "List received messages that are not processed yet",
		Example: "  gacp inbox list\n" +
			"  gacp inbox list --all --json\n" +
			"  gacp inbox list | cut -f1",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := openClient(opts)
			if err != nil {
				return err
			}
			defer client.Close()
			readInbox := client.Store.UnprocessedInbox
			if all {
				readInbox = client.Store.Inbox
			}
			entries, err := readInbox()
			if err != nil {
				return err
			}
			summaries := []inboxSummary{}
			for _, entry := range entries {
				message, err := entry.Decoded()
				if err != nil {
					return err
				}
				summaries = append(summaries, inboxSummary{
					ID: entry.ID, Status: entry.Status, From: message.From, Agent: message.Agent,
					Type: message.Type, Subject: message.Subject, CreatedAt: message.CreatedAt,
					ConversationID: message.ConversationID, ReplyTo: message.ReplyTo, RequiresAck: message.RequiresAck,
				})
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), summaries)
			}
			for _, summary := range summaries {
				title := summary.Subject
				if title == "" {
					title = summary.Type
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\t%s\n", summary.ID, summary.Status, summary.From, summary.Type, title)
			}
			return nil
		},
	}
	list.Flags().BoolVar(&all, "all", false, "include processed messages")

	show := &cobra.Command{
		Use:     "show <message-id>",
		Short:   "Show a received message",
		Example: "  gacp inbox show 0193...\n  gacp inbox show 0193... --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := openClient(opts)
			if err != nil {
				return err
			}
			defer client.Close()
			entry, err := client.Store.InboxEntry(args[0])
			if err != nil {
				return err
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), entry)
			}
			message, err := entry.Decoded()
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "id: %s\nfrom: %s\n", message.ID, message.From)
			if message.Agent != "" {
				fmt.Fprintf(out, "agent: %s\n", message.Agent)
			}
			fmt.Fprintf(out, "to: %s\ntype: %s\ncreated: %s\nstatus: %s\n", strings.Join(message.To, ", "), message.Type, message.CreatedAt, entry.Status)
			for label, value := range map[string]string{"subject": message.Subject, "reply-to": message.ReplyTo, "conversation": message.ConversationID, "event": message.Event} {
				if value != "" {
					fmt.Fprintf(out, "%s: %s\n", label, value)
				}
			}
			if message.Body != nil {
				fmt.Fprintf(out, "\n%s\n", strings.TrimRight(message.Body.Content, "\n"))
			}
			return nil
		},
	}
	inbox.AddCommand(list, show)
	return inbox
}

func newAckCommand(opts *options) *cobra.Command {
	var status string
	cmd := &cobra.Command{
		Use:   "ack <message-id>",
		Short: "Record how far a received message has been handled",
		Long: "Record the processing state of a received message: received, accepted or\n" +
			"processed. States only move forward. If the sender asked for acknowledgements,\n" +
			"an ack message is published too.",
		Example: "  gacp ack 0193...\n  gacp ack 0193... --status accepted\n  gacp ack 0193... --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := openClient(opts)
			if err != nil {
				return err
			}
			defer client.Close()
			result, err := client.Ack(args[0], status)
			if err != nil {
				return err
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", result.ID, result.Status)
			return err
		},
	}
	cmd.Flags().StringVar(&status, "status", "processed", "received, accepted or processed")
	return cmd
}

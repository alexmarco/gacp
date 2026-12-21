package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/hub"
	"github.com/alexmarco/gacp/internal/protocol"
)

func newStatusCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show your identity, local state and the hub",
		Long: "Show who you are, what is pending locally and what the hub has: members with their\n" +
			"last activity and agents, and join requests. It changes nothing and makes a single\n" +
			"network call; without a connection it shows the last known state and its age.",
		Example: "  gacp status\n  gacp status --json\n  gacp status --json | jq .unread",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withClient(opts, func(client *hub.Client) error {
				status, err := client.Status()
				if err != nil {
					return err
				}
				if opts.json {
					return writeJSON(cmd.OutOrStdout(), status)
				}
				printStatus(cmd, status)
				return nil
			})
		},
	}
}

func printStatus(cmd *cobra.Command, status hub.Status) {
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "member: %s (%s)\n", status.Member, status.RegistryStatus)
	if status.Online {
		fmt.Fprintln(out, "hub: online")
	} else {
		fmt.Fprintf(out, "hub: offline, data as of %s\n", orNever(status.HubDataAsOf))
	}
	fmt.Fprintf(out, "last sync: %s\n", orNever(status.LastSync))
	fmt.Fprintf(out, "pending: %d batches, %d acks\n", status.PendingBatches, status.PendingAcks)
	fmt.Fprintf(out, "unread: %d\n", status.Unread)
	if status.UnsyncedChanges {
		fmt.Fprintln(out, "hub has changes not synced yet: gacp sync")
	}
	for _, member := range status.Members {
		fmt.Fprintf(out, "member\t%s\t%s\t%s\t%s\n", member.Member, member.Status, orNever(member.LastActivity), strings.Join(member.Agents, ","))
	}
	for _, request := range status.Requests {
		fmt.Fprintf(out, "request\t%s\n", request)
	}
	if status.Problems > 0 {
		fmt.Fprintf(out, "problems: %d, run gacp doctor\n", status.Problems)
	} else {
		fmt.Fprintln(out, "problems: 0")
	}
}

func orNever(timestamp *string) string {
	if timestamp == nil {
		return "never"
	}
	return *timestamp
}

func newDoctorCommand(opts *options) *cobra.Command {
	var fix bool
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Check the invariants of the system and explain each problem",
		Long: "Check the protocol invariants (DR01 to DR13) and print each problem with its cause\n" +
			"and the action to take. Exits with 1 if problems remain, so it can run in scripts.\n\n" +
			"With --fix it repairs only what lives on this machine or in your own mailbox: the\n" +
			"hook (DR02), unpublished or lost batches of your mailbox (DR04, DR05), cursors (DR06)\n" +
			"and the inbox (DR07). It never deletes a remote branch, never forces a push and never\n" +
			"writes the registry.",
		Example: "  gacp doctor\n  gacp doctor --fix\n  gacp doctor --json | jq '.findings[] | select(.severity==\"problem\")'",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withClient(opts, func(client *hub.Client) error {
				result, err := client.Doctor(fix)
				if err != nil {
					return err
				}
				if opts.json {
					if err := writeJSON(cmd.OutOrStdout(), result); err != nil {
						return err
					}
				} else {
					for _, finding := range result.Findings {
						state := finding.Severity
						if finding.Fixed {
							state = "fixed"
						}
						detail := finding.Detail
						if finding.Note != "" {
							detail += " (" + finding.Note + ")"
						}
						fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\n", finding.ID, state, detail, finding.Action)
					}
					for _, skipped := range result.Skipped {
						fmt.Fprintf(cmd.ErrOrStderr(), "Skipped: %s\n", skipped)
					}
				}
				if result.Problems == 0 {
					return nil
				}
				problems := &protocol.Error{
					Code:    protocol.ErrProblemsFound,
					Message: fmt.Sprintf("%d problems found", result.Problems),
				}
				if !fix {
					for _, finding := range result.Findings {
						if finding.Fixable && finding.Severity == hub.SeverityProblem {
							problems.Run = "gacp doctor --fix"
							break
						}
					}
				}
				return problems
			})
		},
	}
	cmd.Flags().BoolVar(&fix, "fix", false, "repair local state and your own mailbox (DR02, DR04, DR05, DR06, DR07)")
	return cmd
}

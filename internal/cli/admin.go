package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/hub"
	"github.com/alexmarco/gacp/internal/protocol"
)

func newAdminCommand(opts *options) *cobra.Command {
	admin := &cobra.Command{
		Use:   "admin",
		Short: "Manage members: join requests, approvals and revocations",
		Long: "Manage the member registry. Only accounts that the Git provider lets write to\n" +
			"gacp/registry can run these commands.",
		Example: "  gacp admin requests\n  gacp admin approve carla\n  gacp admin revoke carla --yes",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	requests := &cobra.Command{
		Use:     "requests",
		Short:   "List pending join requests",
		Example: "  gacp admin requests\n  gacp admin requests --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withClient(opts, func(client *hub.Client) error {
				list, err := client.Requests()
				if err != nil {
					return err
				}
				if opts.json {
					return writeJSON(cmd.OutOrStdout(), list)
				}
				for _, request := range list {
					state := "pending"
					switch {
					case request.Invalid != "":
						state = "invalid: " + request.Invalid
					case request.Registered:
						state = "registered"
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%s\t%s\n", request.Member, request.Account, request.CreatedAt, state, request.Note)
				}
				return nil
			})
		},
	}

	approve := &cobra.Command{
		Use:     "approve <member>",
		Short:   "Register the member of a join request",
		Long:    "Register the member of a join request and delete the request. Check first that\nthe account belongs to the person who asked.",
		Example: "  gacp admin approve carla\n  gacp admin approve carla --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(opts, func(client *hub.Client) error {
				result, err := client.Approve(args[0])
				if err != nil {
					return err
				}
				if !result.RequestDeleted {
					fmt.Fprintf(cmd.ErrOrStderr(), "Warning: %s is registered but its request was not deleted; run: gacp admin reject %s\n", args[0], args[0])
				}
				if opts.json {
					return writeJSON(cmd.OutOrStdout(), result)
				}
				return printEntry(cmd, opts, result.Entry, "approved")
			})
		},
	}

	reject := &cobra.Command{
		Use:     "reject <member>",
		Short:   "Delete a join request without registering the member",
		Example: "  gacp admin reject carla",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withClient(opts, func(client *hub.Client) error {
				if err := client.Reject(args[0]); err != nil {
					return err
				}
				if opts.json {
					return writeJSON(cmd.OutOrStdout(), map[string]string{"member": args[0], "request": "deleted"})
				}
				_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\trejected\n", args[0])
				return err
			})
		},
	}

	var account, note string
	add := &cobra.Command{
		Use:     "add <member> --account <account>",
		Short:   "Register a member without a join request",
		Example: "  gacp admin add carla --account Carla\n  gacp admin add carla --account Carla --note \"Asked by email\"",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !protocol.ValidMember(args[0]) {
				return &usageError{err: fmt.Errorf("%q is not a valid member id: use lowercase letters, digits, '.', '_' and '-' (up to 64)", args[0])}
			}
			if account == "" {
				return &usageError{err: fmt.Errorf("give the member's provider account with --account")}
			}
			return withClient(opts, func(client *hub.Client) error {
				result, err := client.AddMember(args[0], account, note)
				if err != nil {
					return err
				}
				return printEntry(cmd, opts, result, "added")
			})
		},
	}
	add.Flags().StringVar(&account, "account", "", "the member's account name in the Git provider")
	add.Flags().StringVar(&note, "note", "", "note kept in the registry, up to 500 characters")

	var confirmed bool
	revoke := &cobra.Command{
		Use:   "revoke <member> --yes",
		Short: "Stop accepting new messages from a member",
		Long: "Mark a member as revoked. Messages published so far are still read; later ones\n" +
			"are ignored. The member id cannot be used again. Revoking does not remove the\n" +
			"account's access to the repository; do that in the Git provider.",
		Example: "  gacp admin revoke carla --yes\n  gacp admin revoke carla --yes --json",
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !confirmed {
				return &usageError{err: fmt.Errorf("revoking %s cannot be undone; run again with --yes", args[0])}
			}
			return withClient(opts, func(client *hub.Client) error {
				result, err := client.Revoke(args[0])
				if err != nil {
					return err
				}
				return printEntry(cmd, opts, result, "revoked")
			})
		},
	}
	revoke.Flags().BoolVar(&confirmed, "yes", false, "confirm the revocation")

	admin.AddCommand(requests, approve, reject, add, revoke)
	return admin
}

func withClient(opts *options, run func(*hub.Client) error) error {
	client, err := openClient(opts)
	if err != nil {
		return err
	}
	defer client.Close()
	return run(client)
}

// printEntry writes a registry entry: the whole entry as JSON, or the member
// and what was done to it as text.
func printEntry(cmd *cobra.Command, opts *options, entry protocol.RegistryEntry, verb string) error {
	if opts.json {
		return writeJSON(cmd.OutOrStdout(), entry)
	}
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", entry.Member, verb)
	return err
}

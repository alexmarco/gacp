package cli

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/hub"
	"github.com/alexmarco/gacp/internal/protocol"
	"github.com/alexmarco/gacp/internal/store"
)

func newJoinCommand(opts *options) *cobra.Command {
	var member, account, note string
	cmd := &cobra.Command{
		Use:   "join <hub-url>",
		Short: "Configure this client for a hub and request membership",
		Long: "Configure this client for a hub. If your member id is not registered yet, publish\n" +
			"a join request for an administrator to approve. The member id defaults to your\n" +
			"provider account in lowercase. Run it again to check whether you were approved.",
		Example: "  gacp join git@bitbucket.org:team/hub.git --account Alex\n" +
			"  gacp join https://alex@bitbucket.org/team/hub.git --note \"Backend team\"\n" +
			"  gacp join git@bitbucket.org:team/hub.git --member alex --json",
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			hubURL := args[0]
			home, err := store.DefaultHome()
			if err != nil {
				return err
			}
			if account == "" {
				account = accountFromURL(hubURL)
			}
			if member == "" && account == "" {
				// Running join again on a configured client checks its state.
				if existing, err := store.Open(home); err == nil {
					existing.Close()
					member = existing.Config.Member
				} else {
					var stateError *protocol.Error
					if !errors.As(err, &stateError) || stateError.Code != protocol.ErrNotConfigured {
						return err
					}
				}
			}
			if member == "" {
				member = strings.ToLower(account)
			}
			if member == "" {
				return &usageError{err: fmt.Errorf("give your provider account with --account, or your member id with --member")}
			}
			if !protocol.ValidMember(member) {
				return &usageError{err: fmt.Errorf("%q is not a valid member id: use lowercase letters, digits, '.', '_' and '-' (up to 64); choose one with --member", member)}
			}
			result, err := hub.Join(home, hub.JoinOptions{URL: hubURL, Member: member, Account: account, Note: note})
			if errors.Is(err, hub.ErrAccountRequired) {
				return &usageError{err: fmt.Errorf("%s is not registered; give your provider account with --account to request membership", member)}
			}
			if err != nil {
				return err
			}
			// The hub copy is protected from now on (spec 13.3). A hook that is in
			// the way, such as a shared core.hooksPath, does not undo the join.
			if _, _, err := installHook(""); err != nil {
				fmt.Fprintf(cmd.ErrOrStderr(), "Warning: the pre-push hook was not installed: %v\n", err)
			}
			switch result.Status {
			case hub.JoinRequested, hub.JoinPending:
				fmt.Fprintf(cmd.ErrOrStderr(), "An administrator must approve the request: gacp admin approve %s\n", result.Member)
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), result)
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", result.Member, result.Status)
			return err
		},
	}
	cmd.Flags().StringVar(&account, "account", "", "your account name in the Git provider (default: the user in an https URL)")
	cmd.Flags().StringVar(&member, "member", "", "member id (default: the account in lowercase)")
	cmd.Flags().StringVar(&note, "note", "", "note for the administrator, up to 500 characters")
	return cmd
}

// accountFromURL returns the user name of an http(s) URL such as
// https://alex@bitbucket.org/team/hub.git. SSH URLs carry the transport user
// (git), not the provider account.
func accountFromURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User == nil {
		return ""
	}
	return parsed.User.Username()
}

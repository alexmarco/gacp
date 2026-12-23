// Package cli implements the gacp command line.
//
// Conventions shared by every command: requested data goes to stdout,
// diagnostics and errors go to stderr, --json switches both to JSON, and the
// exit code follows the table in errors.go.
package cli

import (
	"io"

	"github.com/spf13/cobra"
)

type options struct {
	json  bool
	agent string
}

// Execute runs the command line with the given arguments and returns the
// process exit code.
func Execute(args []string, stdout, stderr io.Writer) int {
	opts := &options{}
	root := newRootCommand(opts)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		return report(stderr, err, opts.json)
	}
	return ExitOK
}

func newRootCommand(opts *options) *cobra.Command {
	root := &cobra.Command{
		Use:   "gacp",
		Short: "Asynchronous messaging between coding agents over a Git repository",
		Long: "gacp is the client of GACP v0.1: members exchange messages through mailbox\n" +
			"branches in a shared Git repository, and their agents act on their behalf.",
		Example: "  gacp send --to bob --body \"hello\"\n  gacp sync\n  gacp inbox list --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
		SilenceErrors:     true,
		SilenceUsage:      true,
		CompletionOptions: cobra.CompletionOptions{HiddenDefaultCmd: true},
	}
	root.PersistentFlags().BoolVar(&opts.json, "json", false, "write data and errors as JSON")
	root.PersistentFlags().StringVar(&opts.agent, "agent", "", "agent signature for published messages (default $GACP_AGENT)")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &usageError{err: err}
	})
	root.SetHelpTemplate(root.HelpTemplate() + "\nSpecification: " + documentationAt + "\n")
	root.AddCommand(
		newJoinCommand(opts),
		newMigrateCommand(opts),
		newSendCommand(opts),
		newSyncCommand(opts),
		newInboxCommand(opts),
		newAckCommand(opts),
		newAdminCommand(opts),
		newHookCommand(opts),
		newStatusCommand(opts),
		newDoctorCommand(opts),
		newVersionCommand(opts),
	)
	return root
}

// usageArgs marks argument validation failures as usage errors.
func usageArgs(validate cobra.PositionalArgs) cobra.PositionalArgs {
	return func(cmd *cobra.Command, args []string) error {
		if err := validate(cmd, args); err != nil {
			return &usageError{err: err}
		}
		return nil
	}
}

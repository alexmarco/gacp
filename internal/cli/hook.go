package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/hub"
	"github.com/alexmarco/gacp/internal/store"
)

// installHook installs the pre-push hook of repo (the local hub copy when
// empty) for this binary and the state directory.
func installHook(repo string) (path, result string, err error) {
	home, err := store.DefaultHome()
	if err != nil {
		return "", "", err
	}
	st, err := store.Open(home)
	if err != nil {
		return "", "", err
	}
	st.Close()
	exe, err := os.Executable()
	if err != nil {
		return "", "", err
	}
	if repo == "" {
		repo = filepath.Join(home, "hub.git")
	}
	return hub.InstallHook(repo, exe, home)
}

func newHookCommand(opts *options) *cobra.Command {
	hook := &cobra.Command{
		Use:   "hook",
		Short: "Install the pre-push hook that protects the hub",
		Long: "The pre-push hook refuses pushes under gacp/ that break the rules of the protocol:\n" +
			"deletions, non-fast-forward updates, other members' mailboxes, invalid messages and\n" +
			"registry changes made outside 'gacp admin'. It does not touch other references.\n" +
			"'git push --no-verify' skips it: it is a safeguard against mistakes, not a guarantee.",
		Example: "  gacp hook install\n  gacp hook install --repo ~/work/project\n  gacp hook install --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}

	var repo string
	install := &cobra.Command{
		Use:   "install",
		Short: "Install or update the pre-push hook",
		Long: "Install the pre-push hook in the local copy of the hub, or in a working clone with\n" +
			"--repo when the hub is also a project repository. An existing hook that gacp did\n" +
			"not install is left alone; the error says which line to add to it.",
		Example: "  gacp hook install\n  gacp hook install --repo ~/work/project",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			path, result, err := installHook(repo)
			if err != nil {
				return err
			}
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), map[string]string{"hook": path, "result": result})
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", path, result)
			return err
		},
	}
	install.Flags().StringVar(&repo, "repo", "", "install in this working clone instead of the local hub copy")

	// git runs this one; people do not.
	prePush := &cobra.Command{
		Use:    "pre-push <remote> <url>",
		Short:  "Check a push (called by git)",
		Args:   usageArgs(cobra.ExactArgs(2)),
		Hidden: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := store.DefaultHome()
			if err != nil {
				return err
			}
			gitDir, err := filepath.Abs(os.Getenv("GIT_DIR"))
			if err != nil || os.Getenv("GIT_DIR") == "" {
				return fmt.Errorf("GIT_DIR is not set: this command is run by git as a pre-push hook")
			}
			violations, err := hub.CheckPrePush(cmd.InOrStdin(), gitDir, home)
			if err != nil {
				return err
			}
			if len(violations) > 0 {
				return hub.ViolationError(violations)
			}
			return nil
		},
	}

	hook.AddCommand(install, prePush)
	return hook
}

package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/store"
)

func newMigrateCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Migrate the local client state from files to SQLite",
		Args:  usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, err := store.DefaultHome()
			if err != nil {
				return err
			}
			migrated, err := store.Migrate(home)
			if err != nil {
				return err
			}
			path := filepath.Join(home, "state.db")
			if opts.json {
				return writeJSON(cmd.OutOrStdout(), map[string]any{"migrated": migrated, "state_db": path})
			}
			if migrated {
				fmt.Fprintf(cmd.OutOrStdout(), "Migrated local state to %s; legacy files are retained\n", path)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "Local state is already in %s\n", path)
			}
			return nil
		},
	}
}

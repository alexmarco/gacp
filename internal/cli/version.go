package cli

import (
	"encoding/json"
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/spf13/cobra"

	"github.com/alexmarco/gacp/internal/protocol"
)

// Version is the client version, set at build time with
// -ldflags "-X github.com/alexmarco/gacp/internal/cli.Version=<version>".
var Version = "dev"

type versionInfo struct {
	Version  string `json:"version"`
	Protocol string `json:"protocol"`
	Commit   string `json:"commit,omitempty"`
	Modified bool   `json:"modified,omitempty"`
	Go       string `json:"go"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
}

func currentVersion() versionInfo {
	info := versionInfo{
		Version:  Version,
		Protocol: protocol.Version,
		Go:       runtime.Version(),
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
	}
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range build.Settings {
			switch setting.Key {
			case "vcs.revision":
				info.Commit = setting.Value
			case "vcs.modified":
				info.Modified = setting.Value == "true"
			}
		}
	}
	return info
}

func newVersionCommand(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:     "version",
		Short:   "Print the client and protocol versions",
		Example: "  gacp version\n  gacp version --json",
		Args:    usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := currentVersion()
			out := cmd.OutOrStdout()
			if opts.json {
				return json.NewEncoder(out).Encode(info)
			}
			commit := info.Commit
			if len(commit) > 12 {
				commit = commit[:12]
			}
			if commit == "" {
				commit = "unknown"
			} else if info.Modified {
				commit += "+modified"
			}
			_, err := fmt.Fprintf(out, "gacp %s (protocol %s, commit %s, %s, %s/%s)\n",
				info.Version, info.Protocol, commit, info.Go, info.OS, info.Arch)
			return err
		},
	}
}

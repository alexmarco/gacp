// Package gitx runs the git command line against the client's bare hub
// repository. Every protocol operation of spec section 7.4 maps to a small,
// batch-friendly set of git invocations.
package gitx

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Repo is a bare repository used as the local copy of the hub.
type Repo struct {
	Dir string
}

// CommandError is a failed git invocation.
type CommandError struct {
	Args     []string
	ExitCode int
	Stderr   string
}

func (e *CommandError) Error() string {
	message := strings.TrimSpace(e.Stderr)
	if message == "" {
		message = fmt.Sprintf("exit status %d", e.ExitCode)
	}
	return fmt.Sprintf("git %s: %s", strings.Join(e.Args, " "), message)
}

// Identity is the author and committer of commits created by the client.
type Identity struct {
	Name  string
	Email string
	When  time.Time
}

// CommandHook, when set, is called with the arguments of every git process
// the package starts. Tests use it to count processes and network operations.
var CommandHook func(args []string)

func (r *Repo) command(args ...string) *exec.Cmd {
	if CommandHook != nil {
		CommandHook(args)
	}
	cmd := exec.Command("git", append([]string{"--git-dir=" + r.Dir}, args...)...)
	cmd.Env = append(os.Environ(),
		// Never block an agent on an interactive credential prompt.
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	return cmd
}

func (r *Repo) run(stdin []byte, env []string, args ...string) ([]byte, error) {
	cmd := r.command(args...)
	cmd.Env = append(cmd.Env, env...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			return stdout.Bytes(), &CommandError{Args: args, ExitCode: exitError.ExitCode(), Stderr: stderr.String()}
		}
		return nil, fmt.Errorf("running git: %w", err)
	}
	return stdout.Bytes(), nil
}

func (r *Repo) output(args ...string) (string, error) {
	out, err := r.run(nil, nil, args...)
	return strings.TrimSpace(string(out)), err
}

// HooksDir returns the absolute hooks directory of the repository at path (a
// bare repository or a working tree), honoring core.hooksPath.
func HooksDir(path string) (string, error) {
	cmd := exec.Command("git", "-C", path, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if CommandHook != nil {
		CommandHook(cmd.Args[1:])
	}
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s is not a git repository", path)
	}
	return strings.TrimSpace(string(out)), nil
}

// InitBare creates the bare repository and points origin at url. No fetch
// refspec is configured: the client always fetches with explicit refspecs.
func InitBare(dir, url string) (*Repo, error) {
	repo := &Repo{Dir: dir}
	if out, err := exec.Command("git", "init", "--bare", "--quiet", dir).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git init %s: %s", dir, strings.TrimSpace(string(out)))
	}
	if _, err := repo.output("config", "remote.origin.url", url); err != nil {
		return nil, err
	}
	return repo, nil
}

// HashObject stores data as a blob and returns its id.
func (r *Repo) HashObject(data []byte) (string, error) {
	out, err := r.run(data, nil, "hash-object", "-w", "--stdin")
	return strings.TrimSpace(string(out)), err
}

// TreeEntry is a file or directory entry for MakeTree.
type TreeEntry struct {
	Mode string // "100644" for files, "040000" for trees
	Type string // "blob" or "tree"
	ID   string
	Name string
}

// MakeTree writes a tree object from its entries.
func (r *Repo) MakeTree(entries []TreeEntry) (string, error) {
	var input bytes.Buffer
	for _, entry := range entries {
		fmt.Fprintf(&input, "%s %s %s\t%s\n", entry.Mode, entry.Type, entry.ID, entry.Name)
	}
	out, err := r.run(input.Bytes(), nil, "mktree")
	return strings.TrimSpace(string(out)), err
}

// CommitTree creates a commit with the given tree and optional parent.
func (r *Repo) CommitTree(tree, parent, message string, identity Identity) (string, error) {
	args := []string{"commit-tree", "--no-gpg-sign", tree, "-m", message}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	date := identity.When.Format(time.RFC3339)
	env := []string{
		"GIT_AUTHOR_NAME=" + identity.Name, "GIT_AUTHOR_EMAIL=" + identity.Email, "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=" + identity.Name, "GIT_COMMITTER_EMAIL=" + identity.Email, "GIT_COMMITTER_DATE=" + date,
	}
	out, err := r.run(nil, env, args...)
	return strings.TrimSpace(string(out)), err
}

// ErrRefChanged means a compare-and-swap reference update lost a race.
var ErrRefChanged = errors.New("reference changed concurrently")

// UpdateRef sets ref to newID only if it currently points at oldID; an empty
// oldID requires the reference not to exist and an empty newID deletes it.
func (r *Repo) UpdateRef(ref, newID, oldID string) error {
	var err error
	if newID == "" {
		_, err = r.run(nil, nil, "update-ref", "-d", ref, oldID)
	} else {
		_, err = r.run(nil, nil, "update-ref", ref, newID, oldID)
	}
	var commandError *CommandError
	if errors.As(err, &commandError) {
		return fmt.Errorf("%w: %s", ErrRefChanged, strings.TrimSpace(commandError.Stderr))
	}
	return err
}

// SetRef points ref at id unconditionally. Only for remote-tracking refs,
// which mirror what the remote reported.
func (r *Repo) SetRef(ref, id string) error {
	_, err := r.run(nil, nil, "update-ref", ref, id)
	return err
}

// ResolveRef returns the commit a reference points at, or "" if it does not exist.
func (r *Repo) ResolveRef(ref string) (string, error) {
	out, err := r.run(nil, nil, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	var commandError *CommandError
	if errors.As(err, &commandError) && commandError.ExitCode == 1 {
		return "", nil
	}
	return strings.TrimSpace(string(out)), err
}

// Refs lists references under the given prefixes (for example
// "refs/heads/gacp/") with a single git process.
func (r *Repo) Refs(prefixes ...string) (map[string]string, error) {
	out, err := r.output(append([]string{"for-each-ref", "--format=%(objectname) %(refname)"}, prefixes...)...)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if id, name, ok := strings.Cut(line, " "); ok {
			refs[name] = id
		}
	}
	return refs, nil
}

// FirstParentCommits lists commits reachable from head (excluding those
// reachable from base, if given) along the first-parent chain, oldest first.
func (r *Repo) FirstParentCommits(base, head string) ([]string, error) {
	rangeSpec := head
	if base != "" {
		rangeSpec = base + ".." + head
	}
	out, err := r.output("rev-list", "--reverse", "--first-parent", rangeSpec)
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}

// FirstParentHistory counts the commits of head's first-parent chain and
// returns the commit time of the first one, with a single git process.
func (r *Repo) FirstParentHistory(head string) (count int, first time.Time, err error) {
	out, err := r.output("rev-list", "--first-parent", "--timestamp", head)
	if err != nil {
		return 0, time.Time{}, err
	}
	lines := strings.Split(out, "\n")
	seconds, _, _ := strings.Cut(lines[len(lines)-1], " ")
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("unexpected git rev-list output %q", lines[len(lines)-1])
	}
	return len(lines), time.Unix(unix, 0), nil
}

// CountCommits counts the commits reachable from head.
func (r *Repo) CountCommits(head string) (int, error) {
	out, err := r.output("rev-list", "--count", head)
	if err != nil {
		return 0, err
	}
	var count int
	_, err = fmt.Sscan(out, &count)
	return count, err
}

// IsAncestor reports whether ancestor is reachable from descendant (or equal).
func (r *Repo) IsAncestor(ancestor, descendant string) (bool, error) {
	_, err := r.run(nil, nil, "merge-base", "--is-ancestor", ancestor, descendant)
	var commandError *CommandError
	if errors.As(err, &commandError) && commandError.ExitCode == 1 {
		return false, nil
	}
	return err == nil, err
}

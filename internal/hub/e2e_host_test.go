package hub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexmarco/gacp/internal/gitx"
	"github.com/alexmarco/gacp/internal/protocol"
)

// This file holds what the end-to-end test needs to drive a real Bitbucket
// Cloud repository: its branch restrictions (spec 16) and plain git pushes that
// skip the client, as any other git user would make them.

// bitbucketRepository manages the branch restrictions of one repository
// through the REST API. The token is read from a file and never printed.
type bitbucketRepository struct {
	repo  string // "workspace/slug"
	token string
}

// restriction is a branch restriction as the API describes it.
type restriction struct {
	ID              int    `json:"id,omitempty"`
	Kind            string `json:"kind"`
	BranchMatchKind string `json:"branch_match_kind"`
	Pattern         string `json:"pattern"`
}

func newBitbucketRepository(t *testing.T, repo, tokenFile string) *bitbucketRepository {
	t.Helper()
	raw, err := os.ReadFile(tokenFile)
	if err != nil {
		t.Fatalf("reading the token file: %v", err)
	}
	// Files written by PowerShell may be UTF-16 with a byte order mark.
	if len(raw) >= 2 && (raw[0] == 0xff && raw[1] == 0xfe) {
		var decoded []byte
		for i := 2; i+1 < len(raw); i += 2 {
			decoded = append(decoded, raw[i])
		}
		raw = decoded
	}
	token := strings.TrimSpace(strings.TrimPrefix(string(raw), "\ufeff"))
	if token == "" {
		t.Fatal("the token file is empty")
	}
	return &bitbucketRepository{repo: repo, token: token}
}

func (b *bitbucketRepository) call(t *testing.T, method, path string, body any, want ...int) []byte {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, "https://api.bitbucket.org/2.0/repositories/"+b.repo+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+b.token)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	if !slices.Contains(want, response.StatusCode) {
		// The body names the problem; the token is never part of it.
		t.Fatalf("%s %s: HTTP %d: %.300s", method, path, response.StatusCode, data)
	}
	return data
}

func (b *bitbucketRepository) restrictions(t *testing.T) []restriction {
	t.Helper()
	var page struct {
		Values []restriction `json:"values"`
		Next   string        `json:"next"`
	}
	if err := json.Unmarshal(b.call(t, http.MethodGet, "/branch-restrictions?pagelen=100", nil, 200), &page); err != nil {
		t.Fatal(err)
	}
	if page.Next != "" {
		t.Fatal("the repository has more than 100 branch restrictions; the test does not handle that")
	}
	return page.Values
}

func (b *bitbucketRepository) restrict(t *testing.T, kind, pattern string) restriction {
	t.Helper()
	var created restriction
	data := b.call(t, http.MethodPost, "/branch-restrictions", restriction{Kind: kind, BranchMatchKind: "glob", Pattern: pattern}, 200, 201)
	if err := json.Unmarshal(data, &created); err != nil || created.ID == 0 {
		t.Fatalf("creating a %s restriction on %s: %v %s", kind, pattern, err, data)
	}
	return created
}

func (b *bitbucketRepository) lift(t *testing.T, id int) {
	t.Helper()
	b.call(t, http.MethodDelete, fmt.Sprintf("/branch-restrictions/%d", id), nil, 200, 204)
}

// describe lists restrictions without their ids, in a stable order, to compare
// the state before and after the test.
func describe(restrictions []restriction) []string {
	lines := make([]string, len(restrictions))
	for i, r := range restrictions {
		lines[i] = r.Kind + " " + r.BranchMatchKind + " " + r.Pattern
	}
	slices.Sort(lines)
	return lines
}

// rawGit runs git against a repository as a plain git user would: no client,
// no hook. It returns the combined output and the exit error.
func rawGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// retryOperation repeats an operation while the hub is unreachable. Bitbucket
// resets SSH connections that are opened in bursts, which the client reports
// as a retryable E_REMOTE_UNAVAILABLE. logf may be nil.
func retryOperation(operation func() error, logf func(string, ...any)) error {
	var err error
	for attempt := 1; attempt <= 5; attempt++ {
		if err = operation(); errorCode(err) != protocol.ErrRemoteUnavailable && !isRemoteError(err) {
			return err
		}
		if logf != nil {
			logf("the hub is unreachable (attempt %d), waiting: %v", attempt, err)
		}
		time.Sleep(time.Duration(attempt) * 5 * time.Second)
	}
	return err
}

func retryRemote(t *testing.T, what string, operation func() error) {
	t.Helper()
	if err := retryOperation(operation, func(format string, args ...any) { t.Logf(what+": "+format, args...) }); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
}

func syncRetry(t *testing.T, c *Client) SyncResult {
	t.Helper()
	var result SyncResult
	retryRemote(t, "sync of "+c.member, func() (err error) {
		result, err = c.Sync()
		return err
	})
	return result
}

// listRefs lists the remote's references matching pattern.
func listRefs(t *testing.T, scratch *gitx.Repo, pattern string) map[string]string {
	t.Helper()
	var refs map[string]string
	retryRemote(t, "ls-remote "+pattern, func() (err error) {
		refs, err = scratch.LsRemote(pattern)
		return err
	})
	return refs
}

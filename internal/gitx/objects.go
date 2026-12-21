package gitx

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// ObjectReader reads objects through a single long-running
// `git cat-file --batch` process, so reading many commits does not start one
// process per object.
type ObjectReader struct {
	stdin    io.WriteCloser
	stdout   *bufio.Reader
	wait     func() error
	idLength int // binary object id length: 20 for SHA-1, 32 for SHA-256
}

// Objects starts an object reader. Close it when done.
func (r *Repo) Objects() (*ObjectReader, error) {
	format, err := r.output("rev-parse", "--show-object-format")
	if err != nil {
		return nil, err
	}
	idLength := 20
	if format == "sha256" {
		idLength = 32
	}
	cmd := r.command("cat-file", "--batch")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting git cat-file: %w", err)
	}
	return &ObjectReader{stdin: stdin, stdout: bufio.NewReader(stdout), wait: cmd.Wait, idLength: idLength}, nil
}

// Close stops the reader process.
func (o *ObjectReader) Close() error {
	_ = o.stdin.Close()
	return o.wait()
}

// ErrMissingObject means the requested object does not exist.
var ErrMissingObject = errors.New("object not found")

// ErrTooLarge means an object exceeds the size the caller accepts.
var ErrTooLarge = errors.New("object too large")

// Read returns the type and content of the object named by spec, which can be
// an id or an expression such as "<commit>:messages".
func (o *ObjectReader) Read(spec string) (string, []byte, error) {
	return o.read(spec, -1)
}

// ReadBlob returns the content of a blob, refusing blobs larger than maxSize
// without loading them into memory.
func (o *ObjectReader) ReadBlob(id string, maxSize int) ([]byte, error) {
	kind, content, err := o.read(id, maxSize)
	if err != nil {
		return nil, err
	}
	if kind != "blob" {
		return nil, fmt.Errorf("%s is a %s, not a blob", id, kind)
	}
	return content, nil
}

func (o *ObjectReader) read(spec string, maxSize int) (string, []byte, error) {
	if _, err := fmt.Fprintln(o.stdin, spec); err != nil {
		return "", nil, err
	}
	header, err := o.stdout.ReadString('\n')
	if err != nil {
		return "", nil, fmt.Errorf("reading git cat-file output: %w", err)
	}
	fields := strings.Fields(header)
	if len(fields) == 2 && fields[1] == "missing" {
		return "", nil, fmt.Errorf("%w: %s", ErrMissingObject, spec)
	}
	if len(fields) != 3 {
		return "", nil, fmt.Errorf("unexpected git cat-file header %q", strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return "", nil, fmt.Errorf("unexpected git cat-file header %q", strings.TrimSpace(header))
	}
	if maxSize >= 0 && size > maxSize {
		// Skip the object and its trailing newline to keep the stream in sync.
		if _, err := io.CopyN(io.Discard, o.stdout, int64(size)+1); err != nil {
			return "", nil, fmt.Errorf("reading object %s: %w", spec, err)
		}
		return "", nil, fmt.Errorf("%w: %s is %d bytes", ErrTooLarge, spec, size)
	}
	content := make([]byte, size+1) // object followed by a newline
	if _, err := io.ReadFull(o.stdout, content); err != nil {
		return "", nil, fmt.Errorf("reading object %s: %w", spec, err)
	}
	return fields[1], content[:size], nil
}

// Commit is the part of a commit object the client needs.
type Commit struct {
	Tree      string
	Parents   []string
	Committed time.Time
}

// ReadCommit parses a commit object.
func (o *ObjectReader) ReadCommit(id string) (Commit, error) {
	kind, content, err := o.Read(id)
	if err != nil {
		return Commit{}, err
	}
	if kind != "commit" {
		return Commit{}, fmt.Errorf("%s is a %s, not a commit", id, kind)
	}
	var commit Commit
	headers, _, _ := bytes.Cut(content, []byte("\n\n"))
	for _, line := range strings.Split(string(headers), "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "tree":
			commit.Tree = value
		case "parent":
			commit.Parents = append(commit.Parents, value)
		case "committer":
			// "<name> <email> <unix seconds> <timezone>"
			fields := strings.Fields(value)
			if len(fields) >= 2 {
				if seconds, err := strconv.ParseInt(fields[len(fields)-2], 10, 64); err == nil {
					commit.Committed = time.Unix(seconds, 0).UTC()
				}
			}
		}
	}
	return commit, nil
}

// Entry is an entry of a tree object.
type Entry struct {
	Mode string
	Name string
	ID   string
}

// ReadTree lists the entries of the tree named by spec. A missing tree
// returns no entries and no error.
func (o *ObjectReader) ReadTree(spec string) ([]Entry, error) {
	kind, content, err := o.Read(spec)
	if err != nil {
		if errors.Is(err, ErrMissingObject) {
			return nil, nil
		}
		return nil, err
	}
	if kind != "tree" {
		return nil, fmt.Errorf("%s is a %s, not a tree", spec, kind)
	}
	idLength := o.idLength
	var entries []Entry
	for len(content) > 0 {
		space := bytes.IndexByte(content, ' ')
		nul := bytes.IndexByte(content, 0)
		if space < 0 || nul < space {
			return nil, fmt.Errorf("malformed tree %s", spec)
		}
		if len(content) < nul+1+idLength {
			return nil, fmt.Errorf("malformed tree %s", spec)
		}
		entries = append(entries, Entry{
			Mode: string(content[:space]),
			Name: string(content[space+1 : nul]),
			ID:   hex.EncodeToString(content[nul+1 : nul+1+idLength]),
		})
		content = content[nul+1+idLength:]
	}
	return entries, nil
}

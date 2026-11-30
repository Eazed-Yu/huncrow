package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// Show reads a blob by repository-relative path at rev, or from index stage
// zero when rev is empty.
func (r *Repo) Show(ctx context.Context, rev, name string) ([]byte, error) {
	if name == "" || name == "." || name == ".." || path.IsAbs(name) || path.Clean(name) != name ||
		strings.HasPrefix(name, "../") || strings.IndexByte(name, 0) != -1 {
		return nil, fmt.Errorf("gitx: invalid repository path %q", name)
	}
	if strings.HasPrefix(rev, "-") {
		return nil, fmt.Errorf("gitx: invalid revision %q", rev)
	}
	args := []string{"--literal-pathspecs", "ls-tree", "-z", "--full-tree", rev, "--", name}
	if rev == "" {
		args = []string{"--literal-pathspecs", "ls-files", "--stage", "-z", "--", name}
	}
	out, err := r.run(ctx, args...)
	if err != nil {
		if rev == "HEAD" {
			if _, headErr := r.head(ctx); errors.Is(headErr, ErrNoCommits) {
				return nil, missingBlob(name)
			}
		}
		return nil, err
	}
	oid, err := showObject(out, name, rev == "")
	if err != nil {
		return nil, err
	}
	return r.run(ctx, "cat-file", "blob", oid)
}

func showObject(output []byte, name string, index bool) (string, error) {
	unmerged := false
	for len(output) > 0 {
		record, rest, terminated := bytes.Cut(output, []byte{0})
		metadata, file, separated := bytes.Cut(record, []byte{'\t'})
		fields := strings.Fields(string(metadata))
		if !terminated || !separated || len(fields) != 3 {
			return "", fmt.Errorf("gitx: invalid file record %q", record)
		}
		output = rest
		if string(file) != name {
			continue
		}
		oid := fields[2]
		if index {
			switch fields[2] {
			case "0":
				oid = fields[1]
			case "1", "2", "3":
				unmerged = true
				continue
			default:
				return "", fmt.Errorf("gitx: invalid stage in index record %q", record)
			}
		} else if fields[1] != "blob" {
			return "", fmt.Errorf("gitx: %q is a %s, expected a blob", name, fields[1])
		}
		if !validObjectID(oid) {
			return "", fmt.Errorf("gitx: invalid object ID in file record %q", record)
		}
		return oid, nil
	}
	if unmerged {
		return "", fmt.Errorf("gitx: index path %q is unmerged: %w", name, fs.ErrNotExist)
	}
	return "", missingBlob(name)
}

func missingBlob(name string) error {
	return fmt.Errorf("gitx: %q: %w", name, fs.ErrNotExist)
}

func validObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, char := range value {
		if (char < '0' || char > '9') && (char < 'a' || char > 'f') {
			return false
		}
	}
	return true
}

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
	entry, err := findFileObject(output, name, index)
	if errors.Is(err, errUnmergedFile) {
		return "", fmt.Errorf("%w: %w", err, fs.ErrNotExist)
	}
	if err == nil && entry.oid == "" {
		err = missingBlob(name)
	}
	return entry.oid, err
}

type fileObject struct {
	mode, oid string
	directory bool
}

func findFileObject(output []byte, name string, index bool) (fileObject, error) {
	var entry fileObject
	for len(output) > 0 {
		record, rest, terminated := bytes.Cut(output, []byte{0})
		metadata, file, separated := bytes.Cut(record, []byte{'\t'})
		fields := strings.Fields(string(metadata))
		if !terminated || !separated || len(fields) != 3 {
			return fileObject{}, fmt.Errorf("gitx: invalid file record %q", record)
		}
		output = rest
		if string(file) != name {
			if fields[0] == "160000" && strings.HasPrefix(name, string(file)+"/") {
				return fileObject{}, fmt.Errorf("gitx: %q is inside a submodule: %w", name, errNonLineFile)
			}
			entry.directory = entry.directory || strings.HasPrefix(string(file), name+"/")
			continue
		}
		oid := fields[2]
		if index {
			switch fields[2] {
			case "0":
				oid = fields[1]
			case "1", "2", "3":
				return fileObject{}, fmt.Errorf("%w: %q", errUnmergedFile, name)
			default:
				return fileObject{}, fmt.Errorf("gitx: invalid stage in index record %q", record)
			}
		} else if fields[1] != "blob" {
			return fileObject{}, fmt.Errorf("gitx: %q is a %s, expected a blob: %w", name, fields[1], errNonLineFile)
		}
		if !validObjectID(oid) {
			return fileObject{}, fmt.Errorf("gitx: invalid object ID in file record %q", record)
		}
		entry.mode, entry.oid = fields[0], oid
	}
	return entry, nil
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

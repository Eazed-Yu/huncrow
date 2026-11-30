package gitx

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FileStatus is a working-tree entry reported by Git porcelain v2. Index and
// Worktree retain Git's status codes, including '.' for an unchanged side.
type FileStatus struct {
	Path, OrigPath      string
	Index, Worktree     byte
	Conflict, Submodule bool
}

// Status is a working-tree snapshot. Treat Files as immutable while sharing it.
type Status struct {
	Branch, Upstream  string
	Head              string
	Ahead, Behind     int
	Detached          bool
	Files             []FileStatus
	Merging, Rebasing bool
}

// Status reports branch state and working-tree changes without updating the index.
func (r *Repo) Status(ctx context.Context) (Status, error) {
	options := commandOptions{env: []string{"GIT_OPTIONAL_LOCKS=0"}}
	out, err := r.runWith(ctx, options, "status", "--porcelain=v2", "-z", "--branch", "--ahead-behind", "--untracked-files=all")
	if err != nil {
		return Status{}, err
	}
	status, err := parseStatus(out)
	if err != nil {
		return Status{}, err
	}
	if status.Detached {
		short, err := r.run(ctx, "rev-parse", "--short", status.Head)
		if err != nil {
			return Status{}, err
		}
		status.Branch = strings.TrimSuffix(string(short), "\n")
	}
	status.Merging, err = r.hasMarker("MERGE_HEAD")
	if err != nil {
		return Status{}, err
	}
	status.Rebasing, err = r.hasMarker("rebase-merge")
	if err != nil {
		return Status{}, err
	}
	if !status.Rebasing {
		status.Rebasing, err = r.hasMarker("rebase-apply")
	}
	return status, err
}

func (r *Repo) hasMarker(name string) (bool, error) {
	_, err := os.Stat(filepath.Join(r.gitDir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func parseStatus(out []byte) (Status, error) {
	var status Status
	rest := string(out)
	for rest != "" {
		entry, next, ok := strings.Cut(rest, "\x00")
		if !ok || entry == "" {
			return Status{}, fmt.Errorf("gitx: invalid porcelain v2 record %q", rest)
		}
		rest = next
		if entry[0] == '#' {
			if err := parseBranch(&status, entry); err != nil {
				return Status{}, err
			}
			continue
		}
		file, err := parseFileStatus(entry)
		if err != nil {
			return Status{}, err
		}
		if entry[0] == '2' {
			file.OrigPath, rest, ok = strings.Cut(rest, "\x00")
			if !ok || file.OrigPath == "" {
				return Status{}, fmt.Errorf("gitx: missing original path for %q", file.Path)
			}
		}
		status.Files = append(status.Files, file)
	}
	if status.Detached {
		status.Branch = status.Head[:min(len(status.Head), 7)]
	}
	return status, nil
}

func parseBranch(status *Status, entry string) error {
	key, value, _ := strings.Cut(entry, " ")
	label, value, _ := strings.Cut(value, " ")
	if key != "#" {
		return fmt.Errorf("gitx: invalid porcelain v2 header %q", entry)
	}
	switch label {
	case "branch.oid":
		if value != "(initial)" {
			status.Head = value
		}
	case "branch.head":
		status.Branch = value
		status.Detached = value == "(detached)"
	case "branch.upstream":
		status.Upstream = value
	case "branch.ab":
		ahead, behind, err := parseBranchCounts(value)
		if err != nil {
			return err
		}
		status.Ahead, status.Behind = ahead, behind
	}
	return nil
}

func parseBranchCounts(value string) (int, int, error) {
	aheadText, behindText, ok := strings.Cut(value, " ")
	if !ok || !strings.HasPrefix(aheadText, "+") || !strings.HasPrefix(behindText, "-") {
		return 0, 0, fmt.Errorf("gitx: invalid branch counts %q", value)
	}
	ahead, aheadErr := strconv.Atoi(aheadText[1:])
	behind, behindErr := strconv.Atoi(behindText[1:])
	if aheadErr != nil || behindErr != nil || ahead < 0 || behind < 0 {
		return 0, 0, fmt.Errorf("gitx: invalid branch counts %q", value)
	}
	return ahead, behind, nil
}

func parseFileStatus(entry string) (FileStatus, error) {
	if len(entry) < 3 || entry[1] != ' ' {
		return FileStatus{}, fmt.Errorf("gitx: invalid porcelain v2 entry %q", entry)
	}
	var fieldCount int
	switch entry[0] {
	case '?', '!':
		return FileStatus{Path: entry[2:], Index: entry[0], Worktree: entry[0]}, nil
	case '1':
		fieldCount = 9
	case '2':
		fieldCount = 10
	case 'u':
		fieldCount = 11
	default:
		return FileStatus{}, fmt.Errorf("gitx: unknown porcelain v2 entry %q", entry)
	}
	fields := strings.SplitN(entry, " ", fieldCount)
	if len(fields) != fieldCount || len(fields[1]) != 2 || len(fields[2]) != 4 || fields[fieldCount-1] == "" {
		return FileStatus{}, fmt.Errorf("gitx: invalid porcelain v2 entry %q", entry)
	}
	return FileStatus{
		Path: fields[fieldCount-1], Index: fields[1][0], Worktree: fields[1][1],
		Conflict: entry[0] == 'u', Submodule: fields[2][0] == 'S',
	}, nil
}

// Stage adds all working-tree changes to the given paths to the index.
func (r *Repo) Stage(ctx context.Context, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	return r.write(ctx, func() error {
		_, err := r.run(ctx, append([]string{"--literal-pathspecs", "add", "-A", "--"}, paths...)...)
		return err
	})
}

// Unstage removes the given paths' staged changes, preserving the working tree.
func (r *Repo) Unstage(ctx context.Context, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	return r.write(ctx, func() error {
		_, err := r.head(ctx)
		args := []string{"--literal-pathspecs", "restore", "--staged", "--"}
		if errors.Is(err, ErrNoCommits) {
			args = []string{"--literal-pathspecs", "rm", "--cached", "-rf", "--"}
		} else if err != nil {
			return err
		}
		_, err = r.run(ctx, append(args, paths...)...)
		return err
	})
}

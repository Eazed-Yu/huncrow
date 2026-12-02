package gitx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// LineHistory lists commits changing the zero-based range [start, end) of rel
// at HEAD, newest first. A nonpositive limit returns all matching commits.
func (r *Repo) LineHistory(ctx context.Context, rel string, start, end, limit int) ([]LogCommit, error) {
	if err := validateHistoryPath(rel, true); err != nil {
		return nil, err
	}
	if start < 0 || end <= start {
		return nil, fmt.Errorf("gitx: invalid line range [%d, %d)", start, end)
	}
	head, err := r.head(ctx)
	if errors.Is(err, ErrNoCommits) {
		return nil, errors.Join(missingBlob(rel), err)
	}
	if err != nil {
		return nil, err
	}
	file, err := r.readFileObject(ctx, rel, head)
	if err != nil {
		return nil, err
	}
	if file.oid == "" {
		return nil, missingBlob(rel)
	}
	args := append(gitLogArgs(), "--no-patch", "--find-renames",
		fmt.Sprintf("-L%d,%d:%s", start+1, end, rel))
	if limit > 0 {
		args = append(args, "-n", strconv.Itoa(min(limit, math.MaxInt32)))
	}
	out, err := r.run(ctx, append(args, head, "--")...)
	if err != nil {
		return nil, err
	}
	commits, err := parseHistoryLog(out, head)
	if err != nil {
		return nil, err
	}
	return r.attachLineHistoryPaths(ctx, rel, head, commits)
}

func (r *Repo) attachLineHistoryPaths(ctx context.Context, rel, head string, commits []LogCommit) ([]LogCommit, error) {
	if len(commits) == 0 {
		return commits, nil
	}
	// -L with --no-patch emits only commit IDs and metadata. Read historical
	// names from the file log, including merge diffs against each parent.
	query := logQuery{head: head, tips: []string{head}, paths: []string{rel}}
	fileLog, err := r.followLog(ctx, query, 0, true)
	if err != nil {
		return nil, err
	}
	changes := make(map[string]CommitFile, len(fileLog))
	names := map[string]bool{rel: true}
	for _, entry := range fileLog {
		if entry.Path == "" {
			continue
		}
		names[entry.Path] = true
		if entry.change.OrigPath != "" {
			names[entry.change.OrigPath] = true
		}
		if prior := changes[entry.Hash]; prior.Path == "" || prior.Status == 'D' {
			changes[entry.Hash] = entry.change
		}
	}
	for i := range commits {
		change := changes[commits[i].Hash]
		if change.Path == "" || change.Status == 'D' {
			// --follow tracks one name across the walk. Across a merge it
			// can miss a change or report only the old side of a rename.
			change.Path, err = r.lineHistoryPath(ctx, commits[i].Hash, change.Path, names)
			if err != nil {
				return nil, err
			}
		}
		commits[i].Path = change.Path
	}
	return commits, nil
}

func (r *Repo) lineHistoryPath(ctx context.Context, hash, deleted string, names map[string]bool) (string, error) {
	out, err := r.run(ctx, "diff-tree", "--no-commit-id", "-m", "-r", "--name-status", "-z",
		"--find-renames", "--root", hash, "--")
	if err != nil {
		return "", err
	}
	changes, err := parseDiffTreeNameStatus(out)
	if err != nil {
		return "", err
	}
	paths, renames := make(map[string]bool), make(map[string]bool)
	for _, change := range changes {
		switch {
		case change.Status == 'R' && change.OrigPath == deleted:
			renames[change.Path] = true
		case change.Status != 'D' && names[change.Path]:
			paths[change.Path] = true
		}
	}
	if len(renames) > 0 {
		paths = renames
	}
	if len(paths) == 1 {
		for name := range paths {
			return name, nil
		}
	}
	return "", fmt.Errorf("gitx: cannot identify file path for line history commit %s (%d candidates)", hash, len(paths))
}

// DiffFiles compares two commits, or a commit and the working tree when b is
// empty. The working-tree comparison includes staged and unstaged tracked edits.
func (r *Repo) DiffFiles(ctx context.Context, a, b string) ([]CommitFile, error) {
	left, err := r.ResolveRev(ctx, a)
	if err != nil {
		return nil, err
	}
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--name-status", "-z", "--find-renames", left}
	if b != "" {
		right, err := r.ResolveRev(ctx, b)
		if err != nil {
			return nil, err
		}
		args = append(args, right)
	}
	out, err := r.runWith(ctx, commandOptions{env: []string{"GIT_OPTIONAL_LOCKS=0"}}, append(args, "--")...)
	if err != nil {
		return nil, err
	}
	return parseDiffTreeNameStatus(out)
}

func validateHistoryPath(rel string, file bool) error {
	name := rel
	if !file {
		name = strings.TrimSuffix(name, "/")
	}
	if !filepath.IsLocal(name) || path.Clean(name) != name || strings.HasPrefix(name, "../") ||
		name == ".." || strings.IndexByte(name, 0) != -1 || file && name == "." {
		return outsideRepo(rel)
	}
	if filepath.Separator != '/' && strings.ContainsRune(name, '\\') {
		return outsideRepo(rel)
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") || filepath.Separator != '/' && windowsRepoAlias(part) {
			return outsideRepo(rel)
		}
	}
	return nil
}

package gitx

import (
	"context"
	"errors"
	"strconv"
)

// BranchComparison describes commits unique to each ref and changes since
// their merge base. Treat the slices as immutable when sharing the result.
type BranchComparison struct {
	OnlyA []LogCommit  // Commits reachable only from a (b..a).
	OnlyB []LogCommit  // Commits reachable only from b (a..b).
	Files []CommitFile // Files changed between the merge base and b.
}

// CompareRefs compares two commits and diffs b against the merge base.
// Each commit list is in topological order. A nonpositive limit returns
// only the file differences.
func (r *Repo) CompareRefs(ctx context.Context, a, b string, limit int) (BranchComparison, error) {
	left, err := r.resolveRevision(ctx, a, "^{commit}")
	if err != nil {
		return BranchComparison{}, err
	}
	right, err := r.resolveRevision(ctx, b, "^{commit}")
	if err != nil {
		return BranchComparison{}, err
	}
	head, err := r.head(ctx)
	if err != nil && !errors.Is(err, ErrNoCommits) {
		return BranchComparison{}, err
	}
	limit = max(0, limit)
	log := func(revs string) ([]LogCommit, error) {
		out, err := r.run(ctx, "log", "--no-show-signature", "--topo-order", "--decorate=full", "-z",
			"-n", strconv.Itoa(limit), "--format=format:%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%D%x1f%s", revs, "--")
		if err != nil {
			return nil, err
		}
		return parseLogOutput(out, head)
	}
	onlyA, err := log(right + ".." + left)
	if err != nil {
		return BranchComparison{}, err
	}
	onlyB, err := log(left + ".." + right)
	if err != nil {
		return BranchComparison{}, err
	}
	out, err := r.run(ctx, "diff", "--no-ext-diff", "--name-status", "-z", "--find-renames", left+"..."+right, "--")
	if err != nil {
		return BranchComparison{}, err
	}
	files, err := parseDiffTreeNameStatus(out)
	if err != nil {
		return BranchComparison{}, err
	}
	return BranchComparison{OnlyA: onlyA, OnlyB: onlyB, Files: files}, nil
}

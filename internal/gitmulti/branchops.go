package gitmulti

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
)

// RepoOutcome is one target's branch batch outcome. Share by value, with
// errors kept read-only.
type RepoOutcome struct {
	Result
	RolledBack  bool   // The target was restored after another target failed.
	RollbackErr error  // Restoration failed. Final is the observed state.
	Final       string // Branch name or short detached commit after the batch.
}

// BatchResult lists outcomes in target order. Treat Repos and Precheck as
// read-only when sharing it between goroutines.
type BatchResult struct {
	Repos    []RepoOutcome
	Precheck *PrecheckError // Set when nothing ran because a check failed.
}

// Err returns the precheck error or the execution errors in target order.
func (b BatchResult) Err() error {
	if b.Precheck != nil {
		return b.Precheck
	}
	var results Results
	for _, outcome := range b.Repos {
		result := outcome.Result
		result.Err = combineErrors(result.Err, outcome.RollbackErr)
		results = append(results, result)
	}
	return results.Err()
}

// PrecheckError lists the targets blocking a branch batch. Treat Problems
// and its entries as read-only when sharing it between goroutines.
type PrecheckError struct{ Problems []Problem }

// Problem is one target's reason for blocking a branch batch. Share by value
// with Paths and Err kept read-only.
type Problem struct {
	Target Target
	Kind   ProblemKind
	Paths  []string // Up to twenty paths for ProblemDirty.
	Err    error    // The original error for ProblemError.
}

// ProblemKind classifies a precheck problem and can be shared by value.
type ProblemKind int

const (
	ProblemDirty ProblemKind = iota
	ProblemOperation
	ProblemMissingBranch
	ProblemBranchExists
	ProblemError
)

func (e *PrecheckError) Error() string {
	lines := make([]string, 0, len(e.Problems))
	oneLine := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")
	for _, p := range e.Problems {
		lines = append(lines, oneLine.Replace(p.Target.Name+": "+p.description()))
	}
	return strings.Join(lines, "\n")
}

// Unwrap returns the underlying repository errors in target order.
func (e *PrecheckError) Unwrap() []error {
	var errs []error
	for _, p := range e.Problems {
		if p.Err != nil {
			errs = append(errs, p.Err)
		}
	}
	return errs
}

func (p Problem) description() string {
	switch p.Kind {
	case ProblemDirty:
		return fmt.Sprintf("tracked changes in %q", p.Paths)
	case ProblemOperation:
		return "a Git operation is already in progress"
	case ProblemMissingBranch:
		return "no matching branch or revision"
	case ProblemBranchExists:
		return "the local branch already exists"
	case ProblemError:
		if p.Err != nil {
			return p.Err.Error()
		}
	}
	return "branch precheck failed"
}

// CheckoutAll checks out name in target order, restoring successful
// checkouts if another target fails. It can run from any goroutine. Keep
// targets unchanged and avoid overlapping writes to these repositories.
func CheckoutAll(ctx context.Context, targets []Target, name string) BatchResult {
	return branchBatch{kind: branchCheckout, name: name, checkout: true}.run(ctx, targets)
}

// CreateBranchAll creates name from each repository's HEAD, optionally
// switching to it. It can run from any goroutine. Keep targets unchanged
// and avoid overlapping writes to these repositories.
func CreateBranchAll(ctx context.Context, targets []Target, name string, checkout bool) BatchResult {
	return branchBatch{kind: branchCreate, name: name, checkout: checkout}.run(ctx, targets)
}

// MergeAll merges rev in target order. Failed merges are left in place, and
// merging continues in the other repositories unless canceled. It can run
// from any goroutine. Keep targets unchanged and avoid overlapping writes
// to these repositories.
func MergeAll(ctx context.Context, targets []Target, rev string, o gitx.MergeOptions) BatchResult {
	return branchBatch{kind: branchMerge, name: rev, checkout: true, merge: o}.run(ctx, targets)
}

type branchAction int

const (
	branchCheckout branchAction = iota
	branchCreate
	branchMerge
)

type branchBatch struct {
	kind     branchAction
	name     string
	checkout bool // The action needs a clean working tree.
	merge    gitx.MergeOptions
}

type branchPlan struct {
	branch, head string
	detached     bool
	remote       string
}

const branchCleanupTimeout = 30 * time.Second

func (b branchBatch) run(ctx context.Context, targets []Target) BatchResult {
	plans, result := b.precheck(ctx, targets)
	if result.Precheck != nil {
		return result
	}
	var failed bool
	for i := range result.Repos {
		outcome := &result.Repos[i]
		if err := ctx.Err(); err != nil {
			outcome.Err, outcome.Skipped, failed = err, true, true
		} else if failed && b.kind != branchMerge {
			outcome.Skipped = true
		} else if err := b.execute(ctx, outcome.Target.Repo, plans[i]); err != nil {
			outcome.Err, failed = err, true
		}
	}
	if failed && b.kind != branchMerge {
		b.rollbackAll(ctx, result.Repos, plans)
	}
	readFinalBranches(ctx, result.Repos, plans, b.checkout)
	return result
}

func (b branchBatch) execute(ctx context.Context, repo *gitx.Repo, p branchPlan) error {
	switch b.kind {
	case branchCheckout:
		if p.remote != "" {
			return repo.CheckoutRemote(ctx, "refs/remotes/"+p.remote, b.name)
		}
		return repo.Checkout(ctx, "refs/heads/"+b.name)
	case branchCreate:
		return repo.CreateBranch(ctx, b.name, p.head, b.checkout)
	default:
		return repo.Merge(ctx, b.name, b.merge)
	}
}

func (b branchBatch) rollbackAll(ctx context.Context, outcomes []RepoOutcome, plans []branchPlan) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), branchCleanupTimeout)
	defer cancel()
	for i := len(outcomes) - 1; i >= 0; i-- {
		outcome := &outcomes[i]
		if !outcome.Skipped && outcome.Err == nil {
			outcome.RollbackErr = b.rollback(ctx, outcome.Target.Repo, plans[i])
			outcome.RolledBack = outcome.RollbackErr == nil
		}
	}
}

func (b branchBatch) rollback(ctx context.Context, repo *gitx.Repo, p branchPlan) error {
	if b.checkout {
		if err := restoreBranchHead(ctx, repo, p); err != nil {
			return err
		}
	}
	if b.kind != branchCreate {
		return nil
	}
	commit, err := repo.ResolveRev(ctx, "refs/heads/"+b.name)
	if err != nil {
		return err
	}
	if commit != p.head {
		return fmt.Errorf("gitmulti: branch %q moved from %s to %s during the batch", b.name, p.head, commit)
	}
	// Non-forced deletion protects unmerged commits if another Git process
	// moves the branch between the tip check and the deletion.
	return repo.DeleteBranch(ctx, b.name, false)
}

func restoreBranchHead(ctx context.Context, repo *gitx.Repo, p branchPlan) error {
	if p.detached {
		return repo.CheckoutRevision(ctx, p.head)
	}
	if p.head == "" {
		return fmt.Errorf("gitmulti: cannot restore unborn branch %q: %w", p.branch, gitx.ErrNoCommits)
	}
	return repo.Checkout(ctx, "refs/heads/"+p.branch)
}

func readFinalBranches(ctx context.Context, outcomes []RepoOutcome, plans []branchPlan, checkout bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), branchCleanupTimeout)
	defer cancel()
	for i := range outcomes {
		outcome := &outcomes[i]
		status, err := outcome.Target.Repo.Status(ctx)
		outcome.Final = status.Branch
		if err != nil {
			outcome.Err = combineErrors(outcome.Err, fmt.Errorf("gitmulti: read final HEAD: %w", err))
		} else if outcome.RolledBack && checkout && !plans[i].matches(status) {
			outcome.RolledBack = false
			outcome.RollbackErr = fmt.Errorf("gitmulti: HEAD differs from the original checkout after rollback")
		}
	}
}

func (p branchPlan) matches(status gitx.Status) bool {
	if p.detached != status.Detached {
		return false
	}
	if p.detached {
		return p.head == status.Head
	}
	return p.branch == status.Branch
}

func combineErrors(operation, extra error) error {
	if operation == nil {
		return extra
	}
	if extra == nil {
		return operation
	}
	return errors.Join(operation, extra)
}

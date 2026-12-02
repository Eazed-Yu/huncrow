package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

// OperationKind identifies an ongoing Git operation. It can be shared by value.
type OperationKind int

const (
	OpNone OperationKind = iota
	OpMerge
	OpRebase
	OpCherryPick
	OpRevert
)

// Operation is a Git operation snapshot. It can be shared by value between
// goroutines. Step and Total are zero when Git does not record that information.
type Operation struct {
	Kind        OperationKind
	Step, Total int
	Head        string // The rebased or merged branch, when known.
	Onto        string // The abbreviated target of a rebase or merge.
	Subject     string // The subject of the commit being replayed.
	Message     string // The current merge, cherry-pick, or revert commit message.
	Interactive bool   // The rebase uses Git's interactive sequencer.
	Stopped     bool   // The rebase paused at an edit command without conflicts.
}

type operationState struct {
	kind              OperationKind
	merging, rebasing bool
	rebaseDir         string
	pickHead, todoOID string
}

type operationDetails struct {
	Operation
	merging, rebasing  bool
	commit, mergeLabel string
}

// Operation reports the ongoing operation in this worktree. If Git's details
// cannot be read, it returns the detected kind alongside the error.
func (r *Repo) Operation(ctx context.Context) (Operation, error) {
	details, err := r.readOperation(ctx)
	return details.Operation, err
}

func (r *Repo) openOperationRoot(ctx context.Context) (*os.Root, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.trust != nil {
		if err := r.trust.Validate(); err != nil {
			return nil, err
		}
	}
	return os.OpenRoot(r.gitDir)
}

func readOperationState(root *os.Root) (operationState, error) {
	merging, mergeErr := operationMarker(root, "MERGE_HEAD")
	mergeRebase, mergeRebaseErr := operationMarker(root, "rebase-merge")
	applyRebase, applyRebaseErr := operationMarker(root, "rebase-apply")
	state := operationState{merging: merging, rebasing: mergeRebase || applyRebase}
	var operationErr error
	if mergeRebase {
		state.kind, state.rebaseDir = OpRebase, "rebase-merge"
	} else if applyRebase {
		var applying bool
		applying, operationErr = operationMarker(root, "rebase-apply/applying")
		if !applying {
			state.kind, state.rebaseDir = OpRebase, "rebase-apply"
		}
	}
	if state.kind == OpNone {
		if merging {
			state.kind = OpMerge
		} else {
			operationErr = errors.Join(operationErr, readPickState(root, &state))
		}
	}
	return state, errors.Join(mergeErr, mergeRebaseErr, applyRebaseErr, operationErr)
}

func readPickState(root *os.Root, state *operationState) error {
	for _, pick := range []struct {
		kind   OperationKind
		marker string
	}{{OpCherryPick, "CHERRY_PICK_HEAD"}, {OpRevert, "REVERT_HEAD"}} {
		present, err := operationMarker(root, pick.marker)
		if err != nil {
			return err
		}
		if present {
			state.kind, state.pickHead = pick.kind, pick.marker
			return nil
		}
	}
	// The todo remains after a manual commit until the sequencer continues.
	todo, err := readOperationFile(root, "sequencer/todo")
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(todo, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		if len(fields) < 2 || (fields[0] != "pick" && fields[0] != "revert") {
			return fmt.Errorf("gitx: invalid sequencer entry %q", line)
		}
		state.kind, state.todoOID = OpCherryPick, fields[1]
		if fields[0] == "revert" {
			state.kind = OpRevert
		}
		break
	}
	return nil
}

func operationMarker(root *os.Root, name string) (bool, error) {
	_, err := root.Stat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func readOperationFile(root *os.Root, name string) (string, error) {
	file, _, err := fsutil.OpenRegular(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(file)
	return string(data), errors.Join(err, file.Close())
}

func (r *Repo) readOperation(ctx context.Context) (details operationDetails, err error) {
	root, err := r.openOperationRoot(ctx)
	if err != nil {
		return details, err
	}
	defer func() {
		err = errors.Join(err, root.Close())
		if err != nil {
			details.Operation = Operation{Kind: details.Kind}
			details.commit, details.mergeLabel = "", ""
		}
	}()
	state, err := readOperationState(root)
	details.Kind, details.merging, details.rebasing = state.kind, state.merging, state.rebasing
	if err != nil || state.kind == OpNone {
		return details, err
	}
	if state.kind == OpRebase {
		details.Operation, details.commit, err = readRebaseDetails(root, state.rebaseDir)
		if err != nil {
			return details, err
		}
		if details.Stopped {
			var unmerged bool
			unmerged, err = r.hasUnmerged(ctx)
			details.Stopped = !unmerged
			if err != nil {
				return details, err
			}
		}
	} else if err := readMergeOrPick(root, state, &details); err != nil {
		return details, err
	}
	details.Onto, err = r.shortOperationTarget(ctx, details.Onto)
	if err != nil {
		return details, err
	}
	if details.Kind == OpMerge {
		details.mergeLabel = details.Head
		if details.mergeLabel == "" {
			details.mergeLabel = details.Onto
		}
	}
	if details.commit != "" {
		details.commit, details.Subject, err = r.operationCommit(ctx, details.commit)
	}
	return details, err
}

func readMergeOrPick(root *os.Root, state operationState, d *operationDetails) error {
	var err error
	d.Message, err = readOperationFile(root, "MERGE_MSG")
	if err != nil {
		return err
	}
	if state.kind != OpMerge {
		d.commit = state.todoOID
		if state.pickHead != "" {
			d.commit, err = readOperationFile(root, state.pickHead)
		}
		return err
	}
	mergeHead, err := readOperationFile(root, "MERGE_HEAD")
	if err != nil {
		return err
	}
	first, _, _ := strings.Cut(mergeHead, "\n")
	d.Onto = strings.TrimSpace(first)
	d.Head = mergedBranch(d.Message)
	return nil
}

func mergedBranch(message string) string {
	line, _, _ := strings.Cut(message, "\n")
	for _, prefix := range []string{"Merge branch '", "Merge remote-tracking branch '", "Merge remote branch '"} {
		if name, ok := strings.CutPrefix(line, prefix); ok {
			name, _, _ = strings.Cut(name, " ")
			if name, ok := strings.CutSuffix(name, "'"); ok {
				return name
			}
		}
	}
	return ""
}

func (r *Repo) shortOperationTarget(ctx context.Context, oid string) (string, error) {
	if oid == "" {
		return "", nil
	}
	if !validObjectID(oid) {
		return "", fmt.Errorf("gitx: invalid operation object ID %q", oid)
	}
	out, err := r.run(ctx, "rev-parse", "--short", oid)
	return strings.TrimSpace(string(out)), err
}

func (r *Repo) operationCommit(ctx context.Context, oid string) (string, string, error) {
	oid = strings.TrimSpace(oid)
	if len(oid) < 4 || len(oid) > 64 || strings.Trim(oid, "0123456789abcdef") != "" {
		return "", "", fmt.Errorf("gitx: invalid operation object ID %q", oid)
	}
	out, err := r.run(ctx, "log", "-1", "--no-show-signature", "--format=format:%H%x00%s", oid, "--")
	if err != nil {
		return "", "", err
	}
	commit, subject, ok := strings.Cut(string(out), "\x00")
	if !ok || !validObjectID(commit) {
		return "", "", fmt.Errorf("gitx: invalid commit details for %q", oid)
	}
	return commit, subject, nil
}

func operationCount(text string) (int, error) {
	value := strings.TrimSpace(text)
	if value == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("gitx: invalid operation step count %q", value)
	}
	return n, nil
}

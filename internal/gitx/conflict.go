package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
)

// ErrMarkers indicates that an attempted resolution still contains conflict markers.
var ErrMarkers = errors.New("gitx: conflict markers remain")

// ConflictVersions holds the index stages and raw working-tree content for a
// conflicted file. Missing versions have false presence flags and nil content.
// Treat the byte slices as immutable while sharing the snapshot.
type ConflictVersions struct {
	Base, Ours, Theirs, Worktree         []byte
	InBase, InOurs, InTheirs, InWorktree bool
	// During a rebase, the labels describe the onto commit and the commit being replayed.
	OursLabel, TheirsLabel string
}

type conflictPath struct {
	rel      string
	stages   [4]fileObject // Indexed by Git's stage number.
	worktree fs.FileInfo
}

// ConflictVersions reads rel's unmerged index stages and working-tree content.
func (r *Repo) ConflictVersions(ctx context.Context, rel string) (ConflictVersions, error) {
	var versions ConflictVersions
	err := r.withConflicts(ctx, []string{rel}, func(root *os.Root, targets []conflictPath) error {
		target := targets[0]
		var blobs [4][]byte
		for stage := 1; stage <= 3; stage++ {
			var err error
			blobs[stage], err = r.readFileBlob(ctx, target.stages[stage])
			if err != nil {
				return err
			}
		}
		worktree, err := readWorktreeFile(root, rel, target.worktree)
		if err != nil {
			return err
		}
		ours, theirs, err := r.conflictLabels(ctx)
		if err != nil {
			return err
		}
		if err := r.verifyLineWorktree(root, rel, target.worktree); err != nil {
			return err
		}
		versions = ConflictVersions{
			Base: blobs[1], Ours: blobs[2], Theirs: blobs[3], Worktree: worktree,
			InBase: blobs[1] != nil, InOurs: blobs[2] != nil, InTheirs: blobs[3] != nil, InWorktree: target.worktree != nil,
			OursLabel: ours, TheirsLabel: theirs,
		}
		return nil
	})
	return versions, err
}

func (r *Repo) conflictLabels(ctx context.Context) (ours, theirs string, err error) {
	op, err := r.readOperation(ctx)
	if err != nil {
		return "", "", err
	}
	ours = "HEAD"
	switch op.Kind {
	case OpMerge:
		return ours, op.mergeLabel, nil
	case OpRebase:
		ours = op.Onto
	}
	theirs, err = r.shortOperationTarget(ctx, op.commit)
	if theirs != "" && op.Subject != "" {
		theirs += " " + op.Subject
	}
	return ours, theirs, err
}

func (r *Repo) withConflicts(ctx context.Context, paths []string, apply func(*os.Root, []conflictPath) error) error {
	if len(paths) == 0 {
		return nil
	}
	return r.write(ctx, func() (err error) {
		root, err := r.openLineRoot(paths[0])
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, root.Close()) }()
		targets := make([]conflictPath, 0, len(paths))
		seen := make(map[string]bool, len(paths))
		for _, rel := range paths {
			if seen[rel] {
				continue
			}
			target, err := r.readConflictPath(ctx, root, rel)
			if err != nil {
				return err
			}
			seen[rel] = true
			targets = append(targets, target)
		}
		return apply(root, targets)
	})
}

func (r *Repo) readConflictPath(ctx context.Context, root *os.Root, rel string) (target conflictPath, err error) {
	if _, err := r.Abs(rel); err != nil {
		return target, err
	}
	if _, err := discardPath(rel); err != nil {
		return target, outsideRepo(rel)
	}
	output, err := r.listFileObjects(ctx, rel, "")
	if err != nil {
		return target, err
	}
	target.rel = rel
	target.stages, err = parseConflictStages(output, rel)
	if err != nil {
		return target, err
	}
	target.worktree, err = r.lineWorktreeInfo(root, rel)
	return target, err
}

func parseConflictStages(output []byte, rel string) (stages [4]fileObject, err error) {
	found := false
	for len(output) > 0 {
		record, rest, terminated := bytes.Cut(output, []byte{0})
		metadata, name, separated := bytes.Cut(record, []byte{'\t'})
		fields := strings.Fields(string(metadata))
		if !terminated || !separated || len(fields) != 3 {
			return stages, fmt.Errorf("gitx: invalid index record %q", record)
		}
		output = rest
		file := string(name)
		if file != rel {
			if strings.HasPrefix(file, rel+"/") || fields[0] == "160000" && strings.HasPrefix(rel, file+"/") {
				return stages, fmt.Errorf("gitx: %q is a directory or inside a submodule: %w", rel, errNonLineFile)
			}
			continue
		}
		stage, err := strconv.Atoi(fields[2])
		if err != nil || stage < 0 || stage >= len(stages) || !validObjectID(fields[1]) {
			return stages, fmt.Errorf("gitx: invalid index record %q", record)
		}
		if stage == 0 {
			continue
		}
		switch fields[0] {
		case "100644", "100755", "120000":
			stages[stage] = fileObject{mode: fields[0], oid: fields[1]}
			found = true
		default:
			return stages, fmt.Errorf("gitx: cannot resolve %q with Git mode %s: %w", rel, fields[0], errNonLineFile)
		}
	}
	if !found {
		return stages, fmt.Errorf("gitx: %q has no unmerged index entries", rel)
	}
	return stages, nil
}

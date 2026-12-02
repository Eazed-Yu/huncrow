package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
)

func (r *Repo) selectedStagedPaths(ctx context.Context, paths []string) ([]byte, error) {
	args := []string{"--literal-pathspecs", "diff", "--cached", "--no-renames", "--name-only", "-z", "--"}
	return r.run(ctx, append(args, paths...)...)
}

func (r *Repo) restoreKeptStashIndex(ctx context.Context, staged []byte) (string, error) {
	// Push already changed the working tree. Finish restoring the selected
	// staged files even if the caller stops waiting after the push.
	restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	hash, err := r.stashHash(restoreCtx, 0, "")
	if err != nil {
		return "", errors.Join(ctx.Err(), fmt.Errorf("gitx: reading saved stash for index restore: %w", err))
	}
	options := commandOptions{stdin: bytes.NewReader(staged)}
	_, err = r.runWith(restoreCtx, options, "--literal-pathspecs", "restore", "--staged", "--worktree",
		"--source="+hash+"^2", "--pathspec-from-file=-", "--pathspec-file-nul")
	if err != nil {
		return hash, errors.Join(ctx.Err(), fmt.Errorf("gitx: stash %s saved, restoring its index: %w", hash, err))
	}
	return hash, ctx.Err()
}

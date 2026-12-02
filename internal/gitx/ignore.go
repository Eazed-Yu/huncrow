package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

const gitIgnoreName = ".gitignore"

// Ignore appends missing patterns as whole lines of the root .gitignore,
// creating it when absent and preserving its existing CRLF style.
func (r *Repo) Ignore(ctx context.Context, patterns ...string) error {
	for _, pattern := range patterns {
		if strings.ContainsAny(pattern, "\r\n\x00") {
			return fmt.Errorf("gitx: invalid .gitignore pattern %q", pattern)
		}
	}
	if len(patterns) == 0 {
		return nil
	}
	return r.write(ctx, func() (err error) {
		root, err := r.openLineRoot(gitIgnoreName)
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, root.Close()) }()
		return r.writeIgnore(ctx, root, patterns)
	})
}

func (r *Repo) writeIgnore(ctx context.Context, root *os.Root, patterns []string) error {
	info, err := r.lineWorktreeInfo(root, gitIgnoreName)
	if err != nil {
		return err
	}
	if info != nil && info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("gitx: cannot edit symbolic link %q", gitIgnoreName)
	}
	original, err := readWorktreeFile(root, gitIgnoreName, info)
	if err != nil {
		return err
	}
	updated := appendIgnorePatterns(original, patterns)
	if len(updated) == len(original) {
		return nil
	}
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r.trust != nil {
			if err := r.trust.Validate(); err != nil {
				return err
			}
		}
		if err := r.verifyLineWorktree(root, gitIgnoreName, info); err != nil {
			return err
		}
		current, err := readWorktreeFile(root, gitIgnoreName, info)
		if err == nil && !bytes.Equal(current, original) {
			return ErrChanged
		}
		return err
	}
	_, err = fsutil.WriteRootAtomic(root, gitIgnoreName, updated, fsutil.AtomicWriteOptions{
		Perm: 0o644, NoReplace: info == nil, BeforeCommit: check,
	})
	if errors.Is(err, fsutil.ErrDestinationChanged) || info == nil && errors.Is(err, fs.ErrExist) {
		return errors.Join(ErrChanged, err)
	}
	return err
}

func appendIgnorePatterns(original []byte, patterns []string) []byte {
	known := make(map[string]bool)
	ending := "\n"
	for line := range strings.SplitAfterSeq(string(original), "\n") {
		if line == "" {
			continue
		}
		if body, ok := strings.CutSuffix(line, "\r\n"); ok {
			known[body] = true
			ending = "\r\n"
		} else {
			known[strings.TrimSuffix(line, "\n")] = true
		}
	}
	var additions []byte
	for _, pattern := range patterns {
		if known[pattern] {
			continue
		}
		known[pattern] = true
		additions = append(additions, pattern...)
		additions = append(additions, ending...)
	}
	if len(additions) == 0 {
		return original
	}
	updated := make([]byte, 0, len(original)+len(ending)+len(additions))
	updated = append(updated, original...)
	if len(original) > 0 && original[len(original)-1] != '\n' {
		updated = append(updated, ending...)
	}
	return append(updated, additions...)
}

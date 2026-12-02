package gitx

import (
	"bytes"
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
)

type followedCommit struct {
	LogCommit
	change CommitFile
}

func (r *Repo) followLogPage(ctx context.Context, q logQuery) ([]LogCommit, error) {
	var count int
	if len(q.filters) == 0 && q.limit < math.MaxInt32 && q.skip < math.MaxInt32-q.limit {
		count = q.skip + q.limit + 1
	}
	commits, err := r.followLog(ctx, q, count, false)
	if err != nil {
		return nil, err
	}
	if len(q.filters) > 0 && len(commits) > 0 {
		commits, err = r.filterFollowLog(ctx, commits, q.filters)
		if err != nil {
			return nil, err
		}
	}
	start := min(len(commits), q.skip)
	stop := start + min(len(commits)-start, q.limit)
	stop += min(len(commits)-stop, 1)
	page := make([]LogCommit, 0, stop-start)
	for _, commit := range commits[start:stop] {
		page = append(page, commit.LogCommit)
	}
	return page, nil
}

func (r *Repo) followLog(ctx context.Context, q logQuery, count int, splitMerges bool) ([]followedCommit, error) {
	args := append(gitLogArgs(), "--follow", "--parents", "--no-ext-diff", "--name-status",
		"--find-renames", "--format=format:"+logRecordFormat+"%x00")
	if splitMerges {
		args = append(args, "-m")
	}
	if count > 0 {
		args = append(args, "-n", strconv.Itoa(count))
	}
	args = append(args, q.tips...)
	out, err := r.run(ctx, append(args, "--", q.paths[0])...)
	if err != nil {
		return nil, err
	}
	return parseFollowLog(out, q.head, q.paths[0])
}

func parseFollowLog(out []byte, head, rel string) ([]followedCommit, error) {
	var commits []followedCommit
	for len(out) > 0 {
		commit, rest, err := readHistoryLogRecord(out, head)
		if err != nil {
			return nil, err
		}
		var files []CommitFile
		out = rest
		if len(out) > 0 && out[0] == '\n' {
			status, remaining, _ := bytes.Cut(out[1:], []byte{0, 0})
			files, err = parseDiffTreeNameStatus(status)
			if err != nil {
				return nil, err
			}
			out = remaining
		} else if len(out) > 0 && out[0] == 0 {
			out = out[1:]
		}
		entry := followedCommit{LogCommit: commit}
		for _, file := range files {
			if file.Path == rel {
				entry.Path, entry.change = file.Path, file
				if file.Status == 'R' {
					rel = file.OrigPath
				}
				break
			}
		}
		commits = append(commits, entry)
	}
	return commits, nil
}

func (r *Repo) filterFollowLog(ctx context.Context, commits []followedCommit, filters []string) ([]followedCommit, error) {
	// Apply Git's message, identity, and date filters only after following
	// renames. Limiting the walk itself can hide the commit that renames a file.
	var hashes strings.Builder
	for _, commit := range commits {
		hashes.WriteString(commit.Hash)
		hashes.WriteByte('\n')
	}
	args := append([]string{"log", "--no-show-signature", "--no-follow", "--no-notes", "--no-walk=unsorted",
		"--stdin", "--format=%H"}, filters...)
	out, err := r.runWith(ctx, commandOptions{stdin: strings.NewReader(hashes.String())}, args...)
	if err != nil {
		return nil, err
	}
	keep := make(map[string]bool, len(commits))
	for _, hash := range strings.Fields(string(out)) {
		keep[hash] = true
	}
	return slices.DeleteFunc(commits, func(commit followedCommit) bool { return !keep[commit.Hash] }), nil
}

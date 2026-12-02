package gitx

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// LogScope selects which references Repo.Log traverses.
type LogScope int

const (
	// LogAll traverses commits reachable from HEAD and all refs except refs/stash.
	LogAll LogScope = iota
	// LogHead traverses only commits reachable from HEAD.
	LogHead
)

// LogOptions configures Repo.Log. Keep the slices immutable while Log runs.
type LogOptions struct {
	Scope     LogScope
	Skip      int
	Limit     int
	Refs      []string
	Authors   []string
	Since     time.Time
	Until     time.Time
	Paths     []string
	Text      string
	Regex     bool
	MatchCase bool
	Follow    bool
}

// CommitRefKind classifies a branch, remote, tag, or HEAD ref on a commit.
type CommitRefKind uint8

const (
	RefHead CommitRefKind = iota
	RefLocal
	RefRemote
	RefTag
)

// CommitRef is a branch, tag, or HEAD decoration pointing at a commit.
type CommitRef struct {
	Name string
	Kind CommitRefKind
}

// LogCommit is one history entry. Keep its slices immutable when sharing it.
type LogCommit struct {
	Hash    string
	Short   string
	Parents []string
	Subject string
	Author  string
	Email   string
	When    time.Time
	Refs    []CommitRef
	IsHead  bool
	Path    string // The file path at this commit when following renames or lines.
}

// LogResult is a page of commits returned by Repo.Log. Keep its commits
// immutable when sharing it.
type LogResult struct {
	Commits []LogCommit
	HasMore bool
	// Exact is the commit resolved from a hexadecimal Text prefix, if any.
	// It is independent of path, scope, other filters, and pagination.
	Exact *LogCommit
}

// CommitFile describes a file changed by a commit.
type CommitFile struct {
	Path     string
	OrigPath string
	Status   byte
}

// CommitDetail holds the full message and changed files of one commit.
type CommitDetail struct {
	Hash    string
	Short   string
	Parents []string
	Subject string
	Body    string
	Author  string
	Email   string
	When    time.Time
	Files   []CommitFile
}

const defaultLogLimit = 100
const logRecordFormat = "%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%D%x00%s"

// Log reads a page of commit history in topological order.
func (r *Repo) Log(ctx context.Context, opts LogOptions) (LogResult, error) {
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultLogLimit
	}
	skip := max(opts.Skip, 0)

	for _, rel := range opts.Paths {
		if err := validateHistoryPath(rel, false); err != nil {
			return LogResult{}, err
		}
	}
	filters, err := logFilters(opts)
	if err != nil {
		return LogResult{}, err
	}
	head, tips, err := r.logTips(ctx, opts)
	if err != nil {
		return LogResult{}, err
	}
	exact, err := r.logExact(ctx, opts.Text, head)
	if err != nil || len(tips) == 0 {
		return LogResult{Exact: exact}, err
	}

	var commits []LogCommit
	query := logQuery{head: head, tips: tips, paths: opts.Paths, filters: filters, skip: skip, limit: limit}
	if opts.Follow && len(opts.Paths) == 1 && opts.Paths[0] != "." && !strings.HasSuffix(opts.Paths[0], "/") {
		commits, err = r.followLogPage(ctx, query)
	} else {
		commits, err = r.logPage(ctx, query)
	}
	if err != nil {
		return LogResult{}, err
	}
	hasMore := len(commits) > limit
	if hasMore {
		commits = commits[:limit]
	}
	return LogResult{Commits: commits, HasMore: hasMore, Exact: exact}, nil
}

func parseLogOutput(out []byte, head string) ([]LogCommit, error) {
	var commits []LogCommit
	for record := range bytes.SplitSeq(out, []byte{0}) {
		if len(record) > 0 {
			fields := strings.SplitN(string(record), "\x1f", 8)
			if len(fields) != 8 {
				return nil, fmt.Errorf("gitx: unexpected git log record %q", record)
			}
			commit, err := parseLogFields(fields, head)
			if err != nil {
				return nil, err
			}
			commits = append(commits, commit)
		}
	}
	return commits, nil
}

func parseLogFields(fields []string, head string) (LogCommit, error) {
	when, err := time.Parse(time.RFC3339, fields[5])
	if err != nil {
		return LogCommit{}, fmt.Errorf("gitx: parse commit author date: %w", err)
	}
	refs, hasHeadRef := parseDecorations(fields[6])
	return LogCommit{
		Hash:    fields[0],
		Short:   fields[1],
		Parents: strings.Fields(fields[2]),
		Author:  fields[3],
		Email:   fields[4],
		When:    when,
		Refs:    refs,
		Subject: fields[7],
		IsHead:  hasHeadRef || (head != "" && fields[0] == head),
	}, nil
}

func parseDecorations(raw string) ([]CommitRef, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	var refs []CommitRef
	isHead := false
	for part := range strings.SplitSeq(raw, ", ") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch {
		case part == "HEAD":
			isHead = true
			refs = append(refs, CommitRef{Name: "HEAD", Kind: RefHead})
		case strings.HasPrefix(part, "HEAD -> "):
			isHead = true
			target := strings.TrimPrefix(part, "HEAD -> ")
			name := strings.TrimPrefix(target, "refs/heads/")
			refs = append(refs, CommitRef{Name: name, Kind: RefHead})
		case strings.HasPrefix(part, "tag: "):
			target := strings.TrimPrefix(part, "tag: ")
			name := strings.TrimPrefix(target, "refs/tags/")
			refs = append(refs, CommitRef{Name: name, Kind: RefTag})
		case strings.HasPrefix(part, "refs/heads/"):
			refs = append(refs, CommitRef{Name: strings.TrimPrefix(part, "refs/heads/"), Kind: RefLocal})
		case strings.HasPrefix(part, "refs/remotes/"):
			target := strings.TrimPrefix(part, "refs/remotes/")
			// Skip symbolic remote HEAD pointers such as origin/HEAD or origin/HEAD -> origin/main.
			if strings.Contains(target, " -> ") || strings.HasSuffix(target, "/HEAD") {
				continue
			}
			refs = append(refs, CommitRef{Name: target, Kind: RefRemote})
		}
	}
	return refs, isHead
}

// CommitDetails reads the full metadata and changed file list of rev.
// For merge commits, files reflect the diff against the first parent.
func (r *Repo) CommitDetails(ctx context.Context, rev string) (CommitDetail, error) {
	if rev == "" || strings.HasPrefix(rev, "-") || strings.IndexByte(rev, 0) != -1 {
		return CommitDetail{}, fmt.Errorf("gitx: invalid revision %q", rev)
	}
	metaOut, err := r.run(ctx, "log", "-1", "--no-show-signature",
		"--format=format:%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%s%x1f%b", rev, "--")
	if err != nil {
		return CommitDetail{}, err
	}
	fields := strings.SplitN(string(metaOut), "\x1f", 8)
	if len(fields) != 8 {
		return CommitDetail{}, fmt.Errorf("gitx: unexpected commit detail output %q", metaOut)
	}
	when, err := time.Parse(time.RFC3339, fields[5])
	if err != nil {
		return CommitDetail{}, fmt.Errorf("gitx: parse commit author date: %w", err)
	}
	var parents []string
	if fields[2] != "" {
		parents = strings.Fields(fields[2])
	}

	var diffArgs []string
	if len(parents) > 1 {
		diffArgs = []string{"diff-tree", "--no-commit-id", "--name-status", "-r", "-M", "-z", parents[0], fields[0]}
	} else {
		diffArgs = []string{"diff-tree", "--no-commit-id", "--name-status", "-r", "-M", "-z", "--root", fields[0]}
	}
	diffOut, err := r.run(ctx, diffArgs...)
	if err != nil {
		return CommitDetail{}, err
	}
	files, err := parseDiffTreeNameStatus(diffOut)
	if err != nil {
		return CommitDetail{}, err
	}
	slices.SortFunc(files, func(a, b CommitFile) int { return strings.Compare(a.Path, b.Path) })

	return CommitDetail{
		Hash:    fields[0],
		Short:   fields[1],
		Parents: parents,
		Author:  fields[3],
		Email:   fields[4],
		When:    when,
		Subject: fields[6],
		Body:    strings.TrimSpace(fields[7]),
		Files:   files,
	}, nil
}

func parseDiffTreeNameStatus(out []byte) ([]CommitFile, error) {
	if len(out) == 0 {
		return nil, nil
	}
	tokens := bytes.Split(out, []byte{0})
	// Trim trailing empty element produced by the terminating NUL.
	if len(tokens) > 0 && len(tokens[len(tokens)-1]) == 0 {
		tokens = tokens[:len(tokens)-1]
	}
	var files []CommitFile
	for i := 0; i < len(tokens); {
		status := string(tokens[i])
		if status == "" {
			i++
			continue
		}
		code := status[0]
		if code == 'R' || code == 'C' {
			if i+2 >= len(tokens) {
				return nil, fmt.Errorf("gitx: truncated rename entry in diff-tree %q", status)
			}
			origPath := string(tokens[i+1])
			newPath := string(tokens[i+2])
			files = append(files, CommitFile{
				Path:     newPath,
				OrigPath: origPath,
				Status:   code,
			})
			i += 3
			continue
		}
		if i+1 >= len(tokens) {
			return nil, fmt.Errorf("gitx: truncated entry in diff-tree %q", status)
		}
		files = append(files, CommitFile{
			Path:   string(tokens[i+1]),
			Status: code,
		})
		i += 2
	}
	return files, nil
}

package gitx

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrUnknownRev reports a revision that does not name a commit.
var ErrUnknownRev = errors.New("gitx: unknown revision")

// ResolveRev resolves a hash prefix, branch, tag, or other revision to a full commit hash.
func (r *Repo) ResolveRev(ctx context.Context, rev string) (string, error) {
	if err := validateRefArgument(rev); err != nil {
		return "", fmt.Errorf("%w: %w", ErrUnknownRev, err)
	}
	if strings.HasPrefix(rev, ":/") {
		return r.resolveLogObject(ctx, rev, rev) // This syntax searches commits only.
	}
	target := rev
	if strings.ContainsRune(rev, ':') {
		// A tree-path revision would consume the peel suffix as part of the path.
		var err error
		target, err = r.resolveLogObject(ctx, rev, rev)
		if err != nil {
			return "", err
		}
	}
	return r.resolveLogObject(ctx, target+"^{commit}", rev)
}

func (r *Repo) resolveLogObject(ctx context.Context, target, rev string) (string, error) {
	out, err := r.run(ctx, "rev-parse", "--verify", "--quiet", target, "--")
	if err != nil {
		if ctx.Err() == nil && hasExitCode(err, 1) {
			return "", fmt.Errorf("%w: %q", ErrUnknownRev, rev)
		}
		return "", err
	}
	hash := strings.TrimSuffix(string(out), "\n")
	if !validObjectID(hash) {
		return "", fmt.Errorf("gitx: invalid object ID for %q: %q", rev, hash)
	}
	return hash, nil
}

func logFilters(opts LogOptions) ([]string, error) {
	var args []string
	for _, author := range opts.Authors {
		if strings.IndexByte(author, 0) != -1 {
			return nil, fmt.Errorf("gitx: invalid author filter %q", author)
		}
		if opts.Regex {
			author = regexp.QuoteMeta(author)
		}
		args = append(args, "--author="+author)
	}
	if !opts.Since.IsZero() {
		args = append(args, "--since="+opts.Since.Format(time.RFC3339))
	}
	if !opts.Until.IsZero() {
		args = append(args, "--until="+opts.Until.Format(time.RFC3339))
	}
	if strings.IndexByte(opts.Text, 0) != -1 {
		return nil, fmt.Errorf("gitx: invalid message filter %q", opts.Text)
	}
	if opts.Text != "" {
		args = append(args, "--grep="+opts.Text)
	}
	if len(opts.Authors) > 0 || opts.Text != "" {
		pattern := "-F"
		if opts.Regex {
			pattern = "-E"
		}
		args = append(args, pattern)
		if !opts.MatchCase {
			args = append(args, "--regexp-ignore-case")
		}
	}
	return args, nil
}

func (r *Repo) logExact(ctx context.Context, text, head string) (*LogCommit, error) {
	if len(text) < 4 || len(text) > 64 || strings.Trim(text, "0123456789abcdefABCDEF") != "" {
		return nil, nil
	}
	hash, err := r.ResolveRev(ctx, strings.ToLower(text))
	if errors.Is(err, ErrUnknownRev) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(hash, strings.ToLower(text)) {
		return nil, nil
	}
	out, err := r.run(ctx, append(gitLogArgs(), "-n", "1", hash, "--")...)
	if err != nil {
		return nil, err
	}
	commit, _, err := readHistoryLogRecord(out, head)
	if err != nil {
		return nil, err
	}
	return &commit, nil
}

type logQuery struct {
	head                 string
	tips, paths, filters []string
	skip, limit          int
}

func (r *Repo) logPage(ctx context.Context, q logQuery) ([]LogCommit, error) {
	args := gitLogArgs()
	if len(q.paths) > 0 || len(q.filters) > 0 {
		args = append(args, "--parents")
	}
	args = append(args, "-n", strconv.Itoa(min(q.limit, math.MaxInt32-1)+1))
	if q.skip > 0 {
		args = append(args, "--skip="+strconv.Itoa(q.skip))
	}
	args = append(args, q.filters...)
	args = append(args, q.tips...)
	args = append(args, "--")
	args = append(args, q.paths...)
	out, err := r.run(ctx, args...)
	if err != nil {
		return nil, err
	}
	return parseHistoryLog(out, q.head)
}

func gitLogArgs() []string {
	return []string{
		"--literal-pathspecs", "log", "--no-show-signature", "--topo-order",
		"--decorate=full", "--no-follow", "--no-notes", "-z", "--format=tformat:" + logRecordFormat,
	}
}

func parseHistoryLog(out []byte, head string) ([]LogCommit, error) {
	var commits []LogCommit
	for len(out) > 0 {
		commit, rest, err := readHistoryLogRecord(out, head)
		if err != nil {
			return nil, err
		}
		commits = append(commits, commit)
		out = rest
	}
	return commits, nil
}

func readHistoryLogRecord(out []byte, head string) (LogCommit, []byte, error) {
	var fields [8]string
	for i := range fields {
		value, rest, terminated := bytes.Cut(out, []byte{0})
		if !terminated {
			return LogCommit{}, nil, fmt.Errorf("gitx: incomplete git log record")
		}
		fields[i] = string(value)
		out = rest
	}
	commit, err := parseLogFields(fields[:], head)
	return commit, out, err
}

func (r *Repo) logTips(ctx context.Context, opts LogOptions) (string, []string, error) {
	head, err := r.head(ctx)
	if err != nil && !errors.Is(err, ErrNoCommits) {
		return "", nil, err
	}
	if len(opts.Refs) > 0 {
		tips := make([]string, 0, len(opts.Refs))
		for _, ref := range opts.Refs {
			tip, err := r.ResolveRev(ctx, ref)
			if err != nil {
				return "", nil, err
			}
			tips = append(tips, tip)
		}
		return head, tips, nil
	}
	if opts.Scope == LogHead {
		if head == "" {
			return "", nil, nil
		}
		return head, []string{head}, nil
	}
	if head == "" {
		refs, err := r.run(ctx, "for-each-ref", "--count=1", "--format=%(objectname)")
		if err != nil {
			return "", nil, err
		}
		if len(bytes.TrimSpace(refs)) == 0 {
			return "", nil, nil
		}
	}
	return head, []string{"--exclude=refs/stash", "--all"}, nil
}

// Author is an author identity and its commit count. It is safe to share by value.
type Author struct {
	Name, Email string
	Commits     int
}

// Authors lists authors of commits reachable from refs other than refs/stash,
// most frequent first.
// A nonpositive limit returns all authors.
func (r *Repo) Authors(ctx context.Context, limit int) ([]Author, error) {
	out, err := r.run(ctx, "log", "--no-show-signature", "--no-follow", "-z",
		"--format=tformat:%an%x00%ae", "--exclude=refs/stash", "--all", "--")
	if err != nil {
		return nil, err
	}
	counts, err := authorCounts(out)
	if err != nil {
		return nil, err
	}
	authors := make([]Author, 0, len(counts))
	for author, count := range counts {
		author.Commits = count
		authors = append(authors, author)
	}
	slices.SortFunc(authors, func(a, b Author) int {
		return cmp.Or(cmp.Compare(b.Commits, a.Commits), strings.Compare(a.Name, b.Name), strings.Compare(a.Email, b.Email))
	})
	if limit > 0 && limit < len(authors) {
		authors = authors[:limit]
	}
	return authors, nil
}

func authorCounts(out []byte) (map[Author]int, error) {
	counts := make(map[Author]int)
	for len(out) > 0 {
		name, rest, hasName := bytes.Cut(out, []byte{0})
		email, rest, hasEmail := bytes.Cut(rest, []byte{0})
		if !hasName || !hasEmail {
			return nil, fmt.Errorf("gitx: incomplete author record")
		}
		counts[Author{Name: string(name), Email: string(email)}]++
		out = rest
	}
	return counts, nil
}

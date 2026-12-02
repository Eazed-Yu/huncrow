package gitx

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// BlameOptions configures Repo.Blame. Keep Contents immutable while Blame runs.
type BlameOptions struct {
	Rev              string // Empty uses the worktree.
	Contents         []byte // Non-nil uses these bytes as the file contents.
	IgnoreWhitespace bool
	DetectMoves      bool
}

// BlameLine gives the origin of a line. It is safe to share by value.
type BlameLine struct {
	Line        int // Zero-based line in the blamed text.
	Commit      string
	Uncommitted bool // Commit is all zeros for an uncommitted line.
	OrigLine    int
	OrigPath    string
}

// BlameCommit describes a commit referenced by blame. It is safe to share by value.
type BlameCommit struct {
	Hash, Short, Subject, Author, Email string
	When                                time.Time
	Previous, PreviousPath              string
}

// Blame is the annotation of a file. Keep Lines and Commits immutable when sharing it.
type Blame struct {
	Lines   []BlameLine
	Commits map[string]BlameCommit
}

// Blame describes the origin of each line in the requested file.
func (r *Repo) Blame(ctx context.Context, rel string, opts BlameOptions) (Blame, error) {
	if err := validateHistoryPath(rel, true); err != nil {
		return Blame{}, err
	}
	// Quoting high bytes lets the parser preserve even non-UTF-8 filenames.
	args := []string{"-c", "core.quotepath=true", "blame", "--line-porcelain", "--no-textconv"}
	if opts.IgnoreWhitespace {
		args = append(args, "-w")
	}
	if opts.DetectMoves {
		args = append(args, "-M", "-C")
	}
	var runOpts commandOptions
	if opts.Contents != nil {
		args = append(args, "--contents", "-")
		runOpts.stdin = bytes.NewReader(opts.Contents)
	}
	if opts.Rev != "" {
		rev, err := r.ResolveRev(ctx, opts.Rev)
		if err != nil {
			return Blame{}, err
		}
		args = append(args, rev)
	}
	out, err := r.runWith(ctx, runOpts, append(args, "--", rel)...)
	if err != nil {
		return Blame{}, err
	}
	return parseBlame(out)
}

type blameRecord struct {
	line             BlameLine
	commit           BlameCommit
	authorTime, zone string
}

func parseBlame(out []byte) (Blame, error) {
	blame := Blame{Commits: make(map[string]BlameCommit)}
	var record blameRecord
	for line := range bytes.SplitSeq(out, []byte{'\n'}) {
		switch {
		case record.line.Commit == "":
			if len(line) == 0 {
				continue
			}
			var err error
			record, err = blameHeader(string(line))
			if err != nil {
				return Blame{}, err
			}
		case len(line) > 0 && line[0] == '\t':
			if err := record.appendTo(&blame); err != nil {
				return Blame{}, err
			}
			record = blameRecord{}
		default:
			if err := record.readField(string(line)); err != nil {
				return Blame{}, err
			}
		}
	}
	if record.line.Commit != "" {
		return Blame{}, fmt.Errorf("gitx: incomplete blame record for %s", record.line.Commit)
	}
	return blame, nil
}

func blameHeader(line string) (blameRecord, error) {
	fields := strings.Fields(line)
	if len(fields) < 3 || len(fields) > 4 || !validObjectID(fields[0]) {
		return blameRecord{}, fmt.Errorf("gitx: invalid blame header %q", line)
	}
	original, origErr := strconv.Atoi(fields[1])
	result, lineErr := strconv.Atoi(fields[2])
	if origErr != nil || lineErr != nil || original < 1 || result < 1 {
		return blameRecord{}, fmt.Errorf("gitx: invalid blame line numbers in %q", line)
	}
	hash := fields[0]
	return blameRecord{
		line:   BlameLine{Commit: hash, OrigLine: original - 1, Line: result - 1, Uncommitted: strings.Trim(hash, "0") == ""},
		commit: BlameCommit{Hash: hash, Short: hash[:7]},
	}, nil
}

func (r *blameRecord) readField(field string) error {
	key, value, _ := strings.Cut(field, " ")
	switch key {
	case "author":
		r.commit.Author = value
	case "author-mail":
		r.commit.Email = strings.TrimSuffix(strings.TrimPrefix(value, "<"), ">")
	case "author-time":
		r.authorTime = value
	case "author-tz":
		r.zone = value
	case "summary":
		r.commit.Subject = value
	case "filename":
		name, err := unquoteGitPath(value)
		r.line.OrigPath = name
		return err
	case "previous":
		hash, name, found := strings.Cut(value, " ")
		if !found || !validObjectID(hash) {
			return fmt.Errorf("gitx: invalid blame previous field %q", value)
		}
		previousPath, err := unquoteGitPath(name)
		r.commit.Previous, r.commit.PreviousPath = hash, previousPath
		return err
	}
	// Git can append optional fields, including the boundary marker.
	return nil
}

func (r blameRecord) appendTo(blame *Blame) error {
	if r.line.OrigPath == "" || r.line.Line != len(blame.Lines) {
		return fmt.Errorf("gitx: incomplete or out-of-order blame line %d", r.line.Line)
	}
	if previous, seen := blame.Commits[r.commit.Hash]; seen {
		if previous.Previous == "" && r.commit.Previous != "" {
			previous.Previous, previous.PreviousPath = r.commit.Previous, r.commit.PreviousPath
			blame.Commits[r.commit.Hash] = previous
		}
	} else {
		secs, timeErr := strconv.ParseInt(r.authorTime, 10, 64)
		zone, zoneErr := time.Parse("-0700", r.zone)
		if timeErr != nil || zoneErr != nil {
			return fmt.Errorf("gitx: invalid author time %q %q in blame for %s", r.authorTime, r.zone, r.commit.Hash)
		}
		r.commit.When = time.Unix(secs, 0).In(zone.Location())
		blame.Commits[r.commit.Hash] = r.commit
	}
	blame.Lines = append(blame.Lines, r.line)
	return nil
}

func unquoteGitPath(path string) (string, error) {
	if !strings.HasPrefix(path, "\"") {
		return path, nil
	}
	name, err := strconv.Unquote(path)
	if err != nil {
		return "", fmt.Errorf("gitx: decode quoted path %q: %w", path, err)
	}
	return name, nil
}

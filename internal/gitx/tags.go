package gitx

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const tagPrefix = "refs/tags/"

// Tag describes a lightweight or annotated tag. Commit is empty for a
// tag that does not point to a commit. It is safe to share Tag values.
type Tag struct {
	Name, Commit, Subject string
	Annotated             bool
	When                  time.Time
}

// Tags lists tags by name in descending version order.
func (r *Repo) Tags(ctx context.Context) ([]Tag, error) {
	const format = "--format=%(refname)%00%(objecttype)%00%(objectname)%00%(*objecttype)%00%(*objectname)%00%(subject)%00%(creatordate:iso8601-strict)"
	out, err := r.run(ctx, "for-each-ref", "--sort=-v:refname", format, "--", "refs/tags")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	var tags []Tag
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\n"), "\n") {
		tag, err := r.parseTagRecord(ctx, line)
		if err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	return tags, nil
}

func (r *Repo) parseTagRecord(ctx context.Context, line string) (Tag, error) {
	fields := strings.Split(line, "\x00")
	if len(fields) != 7 || !validObjectID(fields[2]) {
		return Tag{}, fmt.Errorf("gitx: invalid tag record %q", line)
	}
	name, ok := strings.CutPrefix(fields[0], tagPrefix)
	if !ok || name == "" {
		return Tag{}, fmt.Errorf("gitx: invalid tag ref %q", fields[0])
	}
	tag := Tag{Name: name, Annotated: fields[1] == "tag"}
	if fields[6] != "" {
		when, err := time.Parse(time.RFC3339, fields[6])
		if err != nil {
			return Tag{}, fmt.Errorf("gitx: parse tag date: %w", err)
		}
		tag.When = when
	}
	switch {
	case fields[1] == "commit":
		tag.Commit = fields[2]
	case tag.Annotated:
		tag.Subject = fields[5]
		// for-each-ref dereferences a tag only one level.
		switch fields[3] {
		case "commit":
			if !validObjectID(fields[4]) {
				return Tag{}, fmt.Errorf("gitx: invalid peeled tag commit %q", fields[4])
			}
			tag.Commit = fields[4]
		case "tag":
			out, err := r.run(ctx, "rev-parse", "--verify", "--quiet", fields[0]+"^{commit}", "--")
			if hasExitCode(err, 1) {
				break // Tag chains can end at trees and blobs.
			}
			if err != nil {
				return Tag{}, err
			}
			hash := strings.TrimSuffix(string(out), "\n")
			if !validObjectID(hash) {
				return Tag{}, fmt.Errorf("gitx: invalid peeled tag commit %q", hash)
			}
			tag.Commit = hash
		}
	}
	return tag, nil
}

// CreateTag creates a tag on the given revision or HEAD. A nonempty message
// creates an annotated tag.
func (r *Repo) CreateTag(ctx context.Context, name, rev, message string) error {
	if err := validateRefArgument(name); err != nil {
		return err
	}
	if rev == "" {
		rev = "HEAD"
	}
	return r.write(ctx, func() error {
		object, err := r.resolveRevision(ctx, rev, "")
		if err != nil {
			return err
		}
		args := []string{"tag"}
		if message == "" {
			args = append(args, "--no-sign")
		} else {
			args = append(args, "-a", "-m", message)
		}
		_, err = r.run(ctx, append(args, "--", name, object+"^{}")...)
		return err
	})
}

// DeleteTag deletes the local tag with the given name.
func (r *Repo) DeleteTag(ctx context.Context, name string) error {
	if err := validateRefArgument(name); err != nil {
		return err
	}
	return r.write(ctx, func() error {
		_, err := r.run(ctx, "tag", "-d", "--", name)
		return err
	})
}

// ValidRefName reports whether Git accepts name as a literal new branch name.
func (r *Repo) ValidRefName(ctx context.Context, name string) bool {
	if validateBranchArgument(name) != nil {
		return false
	}
	out, err := r.run(ctx, "check-ref-format", "--branch", name)
	return err == nil && string(out) == name+"\n"
}

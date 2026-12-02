package gitx

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// TagsMode selects tags to send with a push. Values are safe to share.
type TagsMode int

const (
	TagsNone TagsMode = iota
	TagsFollow
	TagsAll
)

// ErrSubmoduleNotPushed reports that required submodule commits are missing
// from their remotes.
var ErrSubmoduleNotPushed = errors.New("gitx: required submodule commits have not been pushed")

// SubmoduleNotPushedError lists paths whose required commits still need to be
// pushed. Treat Paths as immutable when sharing the error.
type SubmoduleNotPushedError struct {
	Paths []string
}

func (e *SubmoduleNotPushedError) Error() string        { return ErrSubmoduleNotPushed.Error() }
func (e *SubmoduleNotPushedError) Is(target error) bool { return target == ErrSubmoduleNotPushed }

var submodulePushHeading = regexp.MustCompile(`(?m)^The following submodule paths contain changes that can[ \t\r\n]+not be found on any remote:?(?:\r?\n|$)`)

func submodulePushError(stderr string) *SubmoduleNotPushedError {
	heading := submodulePushHeading.FindStringIndex(stderr)
	if heading == nil {
		return nil
	}
	newline := "\n"
	if strings.HasSuffix(stderr[:heading[1]], "\r\n") {
		newline = "\r\n"
	}
	// Git prints verbatim paths with two leading spaces, then a blank line.
	block, _, _ := strings.Cut(stderr[heading[1]:], newline+newline)
	err := &SubmoduleNotPushedError{}
	if paths, found := strings.CutPrefix(strings.TrimSuffix(block, newline), "  "); found && paths != "" {
		err.Paths = strings.Split(paths, newline+"  ")
	}
	return err
}

func (r *Repo) runPushLocal(ctx context.Context, args ...string) ([]byte, error) {
	// Missing objects in a partial clone must not cause a lazy fetch.
	return r.runWith(ctx, commandOptions{env: []string{"GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1"}}, args...)
}

type pushTarget struct {
	source, dest, remote, tracking string
	branch                         pushBranch
}

type pushBranch struct {
	ref, upstream, remote, remoteRef, defaultRemote string
}

func (r *Repo) resolvePushTarget(ctx context.Context, o RemoteOptions) (pushTarget, error) {
	current, err := r.currentBranchRef(ctx)
	if err != nil {
		return pushTarget{}, err
	}
	target, upstream, err := r.resolvePushSource(ctx, o.Source, current)
	if err != nil {
		return pushTarget{}, err
	}
	target.remote = o.Remote
	upstreamBranch := upstream.remote != "." && strings.HasPrefix(upstream.remoteRef, localBranchPrefix)
	if target.remote == "" {
		switch {
		case upstreamBranch:
			target.remote = upstream.remote
		case upstream.defaultRemote != "" && upstream.defaultRemote != ".":
			target.remote = upstream.defaultRemote
		default:
			target.remote, err = r.defaultPushRemote(ctx)
			if err != nil {
				return pushTarget{}, err
			}
		}
	}
	if err := validateRefArgument(target.remote); err != nil {
		return pushTarget{}, err
	}
	target.dest = target.branch.ref
	if upstreamBranch && target.remote == upstream.remote {
		target.dest = upstream.remoteRef
	}
	if o.Branch != "" {
		if strings.HasPrefix(o.Branch, "refs/") && !strings.HasPrefix(o.Branch, localBranchPrefix) {
			return pushTarget{}, fmt.Errorf("gitx: push destination must be a branch: %q", o.Branch)
		}
		target.dest = localBranchPrefix + strings.TrimPrefix(o.Branch, localBranchPrefix)
	}
	if target.dest == "" {
		return pushTarget{}, errors.New("gitx: pushing a commit without an upstream requires a target branch")
	}
	if _, err := r.run(ctx, "check-ref-format", target.dest); err != nil {
		return pushTarget{}, fmt.Errorf("gitx: invalid push target %q: %w", target.dest, err)
	}
	target.tracking = remoteBranchPrefix + target.remote + "/" + strings.TrimPrefix(target.dest, localBranchPrefix)
	if target.remote == upstream.remote && target.dest == upstream.remoteRef && strings.HasPrefix(upstream.upstream, remoteBranchPrefix) {
		target.tracking = upstream.upstream
	}
	return target, nil
}

func (r *Repo) defaultPushRemote(ctx context.Context) (string, error) {
	out, err := r.run(ctx, "remote")
	if err != nil {
		return "", err
	}
	if only := strings.TrimSuffix(string(out), "\n"); only != "" && !strings.Contains(only, "\n") {
		return only, nil
	}
	return "origin", nil
}

func (r *Repo) resolvePushSource(ctx context.Context, source, current string) (pushTarget, pushBranch, error) {
	ref := localBranchPrefix + strings.TrimPrefix(source, localBranchPrefix)
	if source == "" || source == "HEAD" {
		source, ref = "HEAD", current
	}
	if err := validateRefArgument(source); err != nil || strings.HasPrefix(source, "+") {
		return pushTarget{}, pushBranch{}, fmt.Errorf("gitx: invalid push source %q", source)
	}
	branch, err := r.readPushBranch(ctx, ref)
	if err != nil {
		return pushTarget{}, pushBranch{}, err
	}
	if branch.ref != "" {
		return pushTarget{source: branch.ref, branch: branch}, branch, nil
	}
	if source == "HEAD" && ref != "" {
		return pushTarget{}, pushBranch{}, ErrNoCommits
	}
	hash, err := r.resolvePushCommit(ctx, source)
	if err != nil {
		return pushTarget{}, pushBranch{}, err
	}
	upstream, err := r.readPushBranch(ctx, current)
	return pushTarget{source: hash}, upstream, err
}

func (r *Repo) resolvePushCommit(ctx context.Context, source string) (string, error) {
	out, err := r.runPushLocal(ctx, "rev-parse", "--verify", source+"^{commit}", "--")
	if err != nil {
		return "", err
	}
	hash := strings.TrimSuffix(string(out), "\n")
	if !validObjectID(hash) {
		return "", fmt.Errorf("gitx: invalid object ID for push source %q: %q", source, hash)
	}
	return hash, nil
}

func (r *Repo) readPushBranch(ctx context.Context, ref string) (pushBranch, error) {
	if ref == "" {
		return pushBranch{}, nil
	}
	const format = "--format=%(refname)%00%(upstream)%00%(upstream:remotename)%00%(upstream:remoteref)%00%(push:remotename)"
	out, err := r.runPushLocal(ctx, "for-each-ref", format, "--", ref)
	if err != nil {
		return pushBranch{}, err
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\x00")
		if len(fields) != 5 {
			return pushBranch{}, fmt.Errorf("gitx: invalid push upstream record %q", line)
		}
		if fields[0] == ref {
			return pushBranch{ref: fields[0], upstream: fields[1], remote: fields[2], remoteRef: fields[3], defaultRemote: fields[4]}, nil
		}
	}
	return pushBranch{}, nil
}

func (r *Repo) pushArgs(ctx context.Context, o RemoteOptions) ([]string, error) {
	if strings.HasPrefix(o.Branch, "+") {
		return nil, errors.New("gitx: unconditional force push is not supported")
	}
	args := []string{"push"}
	if o.Force {
		args = append(args, "--force-with-lease")
	}
	if o.CheckSubmodules {
		args = append(args, "--recurse-submodules=check")
	}
	if o.Tags {
		o.TagsMode = TagsAll
	}
	switch o.TagsMode {
	case TagsNone:
	case TagsFollow:
		args = append(args, "--follow-tags")
	case TagsAll:
		args = append(args, "--tags")
	default:
		return nil, fmt.Errorf("gitx: unknown push tags mode %d", o.TagsMode)
	}
	if o.Source == "" && legacyPushRefspec(o.Branch) {
		return r.legacyPushArgs(ctx, args, o)
	}
	target, err := r.resolvePushTarget(ctx, o)
	if err != nil {
		return nil, err
	}
	return r.targetPushArgs(ctx, args, o, target)
}

func (r *Repo) targetPushArgs(ctx context.Context, args []string, o RemoteOptions, target pushTarget) ([]string, error) {
	config, err := r.readPushConfig(ctx, target.remote)
	if err != nil {
		return nil, err
	}
	if o.TagsMode == TagsNone && config.followTags {
		args = append(args, "--no-follow-tags")
	}
	untracked := target.branch.ref != "" && target.branch.upstream == ""
	if o.SetUpstream || untracked {
		args = append(args, "--set-upstream")
	}
	if o.Source == "" && o.Branch == "" && target.source == target.dest && !config.explicitRefspec {
		if untracked {
			source, err := r.implicitPushSource(ctx, target.source)
			if err != nil {
				return nil, err
			}
			return append(args, target.remote, source), nil
		}
		if o.Remote == "" && target.branch.defaultRemote == target.remote && o.TagsMode != TagsAll {
			return args, nil
		}
	}
	return append(args, target.remote, target.source+":"+target.dest), nil
}

func (r *Repo) implicitPushSource(ctx context.Context, ref string) (string, error) {
	short := strings.TrimPrefix(ref, localBranchPrefix)
	if strings.HasPrefix(short, "-") || strings.HasPrefix(short, "+") || short == "tag" {
		return ref, nil
	}
	hasTag, err := r.branchExists(ctx, tagPrefix+short)
	if err != nil || hasTag {
		return ref, err
	}
	return short, nil
}

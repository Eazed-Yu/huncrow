package gitx

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// PushPreview describes outgoing commits and the destination as seen in
// local remote-tracking refs. Treat Commits and its nested slices as immutable
// when sharing the result across goroutines.
type PushPreview struct {
	Remote, RemoteBranch string
	NewBranch, Diverged  bool
	Commits              []LogCommit
	HasMore              bool
}

// PushPreview lists commits newest first. The preview reads only local refs
// and objects, and can differ from the server until the next fetch.
func (r *Repo) PushPreview(ctx context.Context, o RemoteOptions, limit int) (PushPreview, error) {
	if err := validateRemoteOptions(o); err != nil {
		return PushPreview{}, err
	}
	if strings.HasPrefix(o.Branch, "+") {
		return PushPreview{}, errors.New("gitx: unconditional force push is not supported")
	}
	if o.Source == "" && legacyPushRefspec(o.Branch) {
		source, dest, hasDest := strings.Cut(o.Branch, ":")
		if !hasDest {
			dest = source
		}
		if source == "" || dest == "" {
			return PushPreview{}, errors.New("gitx: a push preview requires one source and target branch")
		}
		o.Source, o.Branch = source, dest
		if o.Remote == "" {
			o.Remote = "origin"
		}
	}
	target, err := r.resolvePushTarget(ctx, o)
	if err != nil {
		return PushPreview{}, err
	}
	if _, err := r.run(ctx, "check-ref-format", remoteBranchPrefix+target.remote+"/probe"); err != nil {
		return PushPreview{}, fmt.Errorf("gitx: invalid remote name for preview %q: %w", target.remote, err)
	}
	return r.readPushPreview(ctx, target, limit)
}

func (r *Repo) readPushPreview(ctx context.Context, target pushTarget, limit int) (PushPreview, error) {
	preview := PushPreview{Remote: target.remote, RemoteBranch: strings.TrimPrefix(target.dest, localBranchPrefix)}
	sourceTip, err := r.resolvePushCommit(ctx, target.source)
	if err != nil {
		return PushPreview{}, err
	}
	remoteTip, err := r.pushTrackingTip(ctx, target.tracking)
	if err != nil {
		return PushPreview{}, err
	}
	preview.NewBranch = remoteTip == ""
	revs := []string{sourceTip}
	if preview.NewBranch {
		revs = append(revs, "--not", "--remotes="+target.remote+"/*")
	} else {
		preview.Diverged, err = r.pushDiverged(ctx, remoteTip+"..."+sourceTip)
		if err != nil {
			return PushPreview{}, err
		}
		revs = append(revs, "^"+remoteTip)
	}
	if limit <= 0 {
		limit = defaultLogLimit
	}
	limit = min(limit, math.MaxInt32-1)
	args := []string{"log", "--no-show-signature", "--date-order", "--decorate=full", "-z", "-n", strconv.Itoa(limit + 1),
		"--format=format:%H%x1f%h%x1f%P%x1f%an%x1f%ae%x1f%aI%x1f%D%x1f%s"}
	out, err := r.runPushLocal(ctx, append(append(args, revs...), "--")...)
	if err != nil {
		return PushPreview{}, err
	}
	commits, err := parseLogOutput(out, "")
	if err != nil {
		return PushPreview{}, err
	}
	preview.HasMore = len(commits) > limit
	preview.Commits = commits[:min(len(commits), limit)]
	return preview, nil
}

func (r *Repo) pushTrackingTip(ctx context.Context, ref string) (string, error) {
	out, err := r.runPushLocal(ctx, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(symref)", "--", ref)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(out)) {
		fields := strings.Split(strings.TrimSuffix(line, "\n"), "\x00")
		if len(fields) != 3 || !validObjectID(fields[1]) {
			return "", fmt.Errorf("gitx: invalid remote tracking record %q", line)
		}
		if fields[0] == ref && fields[2] == "" {
			return fields[1], nil
		}
	}
	return "", nil
}

func (r *Repo) pushDiverged(ctx context.Context, revs string) (bool, error) {
	out, err := r.runPushLocal(ctx, "rev-list", "--left-right", "--count", revs, "--")
	if err != nil {
		return false, err
	}
	counts := strings.Fields(string(out))
	if len(counts) != 2 {
		return false, fmt.Errorf("gitx: invalid push ahead/behind counts %q", out)
	}
	behind, err := strconv.Atoi(counts[0])
	return behind > 0, err
}

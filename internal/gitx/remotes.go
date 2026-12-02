package gitx

import (
	"context"
	"fmt"
	"strings"
)

// Remote describes a configured remote's first effective fetch and push URLs.
// Remote values are safe to share.
type Remote struct{ Name, FetchURL, PushURL string }

// Remotes lists configured remotes without contacting them.
func (r *Repo) Remotes(ctx context.Context) ([]Remote, error) {
	out, err := r.run(ctx, "remote")
	if err != nil {
		return nil, err
	}
	var remotes []Remote
	for line := range strings.Lines(string(out)) {
		name := strings.TrimSuffix(line, "\n")
		fetch, err := r.run(ctx, "remote", "get-url", "--", name)
		if err != nil {
			return nil, err
		}
		push, err := r.run(ctx, "remote", "get-url", "--push", "--", name)
		if err != nil {
			return nil, err
		}
		remotes = append(remotes, Remote{name, strings.TrimSuffix(string(fetch), "\n"), strings.TrimSuffix(string(push), "\n")})
	}
	return remotes, nil
}

// AddRemote configures a remote without fetching it.
func (r *Repo) AddRemote(ctx context.Context, name, url string) error {
	return r.changeRemote(ctx, "add", name, url)
}

// RemoveRemote removes a remote and its remote-tracking references.
func (r *Repo) RemoveRemote(ctx context.Context, name string) error {
	return r.changeRemote(ctx, "remove", name)
}

// RenameRemote renames a remote and its remote-tracking references.
func (r *Repo) RenameRemote(ctx context.Context, old, new string) error {
	return r.changeRemote(ctx, "rename", old, new)
}

// SetRemoteURL changes a remote's first fetch URL.
func (r *Repo) SetRemoteURL(ctx context.Context, name, url string) error {
	return r.changeRemote(ctx, "set-url", name, url)
}

func (r *Repo) changeRemote(ctx context.Context, op string, values ...string) error {
	for _, value := range values {
		if value == "" || strings.IndexByte(value, 0) >= 0 {
			return fmt.Errorf("gitx: empty or invalid remote %s argument %q", op, value)
		}
	}
	args := []string{"remote", op}
	switch op {
	case "add", "set-url":
		args = append(args, "--")
	default:
		// Older Git versions parse rename and remove positionals without --.
		for _, name := range values {
			if err := validateRefArgument(name); err != nil {
				return err
			}
		}
	}
	return r.write(ctx, func() error {
		_, err := r.run(ctx, append(args, values...)...)
		return err
	})
}

// DeleteRemoteBranch deletes the named branch on a configured remote.
// Progress runs under the write lock and must not write to the same repository.
func (r *Repo) DeleteRemoteBranch(ctx context.Context, remote, branch string, progress func(string)) error {
	ref, err := remotePushRef(branch, localBranchPrefix)
	if err != nil {
		return err
	}
	return r.pushSingleRef(ctx, remote, ref, true, progress)
}

// PushTag pushes one tag to a configured remote.
// Progress runs under the write lock and must not write to the same repository.
func (r *Repo) PushTag(ctx context.Context, remote, tag string, progress func(string)) error {
	ref, err := remotePushRef(tag, tagPrefix)
	if err != nil {
		return err
	}
	return r.pushSingleRef(ctx, remote, ref, false, progress)
}

func remotePushRef(name, prefix string) (string, error) {
	if strings.HasPrefix(name, "refs/") && !strings.HasPrefix(name, prefix) {
		return "", fmt.Errorf("gitx: expected a ref under %s, got %q", prefix, name)
	}
	short := strings.TrimPrefix(name, prefix)
	if err := validateRefArgument(short); err != nil {
		return "", err
	}
	return prefix + short, nil
}

func (r *Repo) pushSingleRef(ctx context.Context, remote, ref string, deleteRef bool, progress func(string)) error {
	if err := validateRefArgument(remote); err != nil {
		return err
	}
	return r.write(ctx, func() error {
		if _, err := r.run(ctx, "check-ref-format", ref); err != nil {
			return err
		}
		if _, err := r.run(ctx, "remote", "get-url", "--push", "--", remote); err != nil {
			return err
		}
		args := []string{"push", "--no-follow-tags", "--", remote, ref + ":" + ref}
		if deleteRef {
			args = []string{"push", "--no-follow-tags", "--delete", "--", remote, ref}
		}
		return r.runRemoteCommand(ctx, progress, args...)
	})
}

package gitx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNoIdentity reports that Git could not determine a commit identity.
var ErrNoIdentity = errors.New("gitx: user.name and user.email are not configured")

// Identity is the configured user. Fields are empty when unset.
// Identity values are safe to copy and share.
type Identity struct{ Name, Email string }

// Identity reads the effective Git user.name and user.email settings.
func (r *Repo) Identity(ctx context.Context) (Identity, error) {
	out, err := r.run(ctx, "config", "--null", "--get-regexp", `^user\.(name|email)$`)
	if err != nil && !hasExitCode(err, 1) {
		return Identity{}, err
	}
	var identity Identity
	for entry := range strings.SplitSeq(string(out), "\x00") {
		key, value, _ := strings.Cut(entry, "\n")
		switch key {
		case "user.name":
			identity.Name = value
		case "user.email":
			identity.Email = value
		}
	}
	return identity, nil
}

var globalIdentityWriter = make(chan struct{}, 1)

// SetIdentity writes user.name and user.email to local or global Git config.
// If writing user.email fails, it attempts to restore the previous user.name.
func (r *Repo) SetIdentity(ctx context.Context, id Identity, global bool) error {
	if strings.ContainsAny(id.Name, "\x00\r\n") || strings.ContainsAny(id.Email, "\x00\r\n") {
		return errors.New("gitx: Git identity cannot contain NUL or line breaks")
	}
	return r.write(ctx, func() error {
		scope := "--local"
		if global {
			select {
			case globalIdentityWriter <- struct{}{}:
				defer func() { <-globalIdentityWriter }()
			case <-ctx.Done():
				return ctx.Err()
			}
			scope = "--global"
		}
		previous, err := r.run(ctx, "config", scope, "--no-includes", "--null", "--get-all", "user.name")
		if err != nil && !hasExitCode(err, 1) {
			return fmt.Errorf("read user.name: %w", err)
		}
		if _, err := r.run(ctx, "config", scope, "--replace-all", "--", "user.name", id.Name); err != nil {
			return fmt.Errorf("set user.name: %w", err)
		}
		if _, err := r.run(ctx, "config", scope, "--replace-all", "--", "user.email", id.Email); err != nil {
			emailErr := fmt.Errorf("set user.email: %w", err)
			if restoreErr := r.restoreIdentityName(ctx, scope, string(previous)); restoreErr != nil {
				return errors.Join(emailErr, fmt.Errorf("restore user.name: %w", restoreErr))
			}
			return emailErr
		}
		return nil
	})
}

func (r *Repo) restoreIdentityName(ctx context.Context, scope, previous string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if previous == "" {
		_, err := r.run(ctx, "config", scope, "--unset-all", "user.name")
		return err
	}
	mode := "--replace-all"
	for name := range strings.SplitSeq(strings.TrimSuffix(previous, "\x00"), "\x00") {
		if _, err := r.run(ctx, "config", scope, mode, "--", "user.name", name); err != nil {
			return err
		}
		mode = "--add"
	}
	return nil
}

// SigningConfigured reports the default signing preference and whether a key
// or signing format is explicitly configured. It does not access any key.
func (r *Repo) SigningConfigured(ctx context.Context) (byDefault, available bool, err error) {
	sign, err := r.configValue(ctx, "commit.gpgsign", "--bool")
	if err != nil {
		return false, false, err
	}
	key, err := r.configValue(ctx, "user.signingkey")
	if err != nil {
		return false, false, err
	}
	format, err := r.configValue(ctx, "gpg.format")
	if err != nil {
		return false, false, err
	}
	available = strings.TrimSpace(key) != "" || format == "openpgp" || format == "x509" || format == "ssh"
	return sign == "true", available, nil
}

func (r *Repo) configValue(ctx context.Context, key string, options ...string) (string, error) {
	args := append([]string{"config", "--null"}, options...)
	out, err := r.run(ctx, append(args, "--get", key)...)
	if hasExitCode(err, 1) {
		return "", nil
	}
	return strings.TrimSuffix(string(out), "\x00"), err
}

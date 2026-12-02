//go:build !android

package fileassoc

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const defaultConfirm = ConfirmNone

type linuxDefaultBackend struct {
	xdgMime      string
	desktopID    string
	associations []Association
}

// xdg-mime can use a shared temporary file for writing user defaults.
var linuxDefaultWrite = make(chan struct{}, 1)

func openDefaultBackend(ctx context.Context, cfg Config) (defaultBackend, error) {
	desktopID := linuxDesktopID(cfg.Name)
	found, err := linuxDesktopEntryExists(ctx, desktopID)
	if err != nil || !found {
		return nil, err
	}
	xdgMime, err := exec.LookPath("xdg-mime")
	if errors.Is(err, exec.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("fileassoc: locate xdg-mime: %w", err)
	}
	for _, a := range cfg.Associations {
		mediaType, params, err := mime.ParseMediaType(a.MimeType)
		if err != nil || len(params) != 0 || !strings.EqualFold(mediaType, a.MimeType) ||
			!strings.Contains(mediaType, "/") || strings.HasPrefix(mediaType, "-") {
			return nil, fmt.Errorf("fileassoc: invalid MIME type %q", a.MimeType)
		}
	}
	return linuxDefaultBackend{xdgMime: xdgMime, desktopID: desktopID, associations: cfg.Associations}, nil
}

// linuxDesktopID follows the ASCII name rules in MyGo's slugify.
func linuxDesktopID(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	if len(words) == 0 {
		return "app.desktop"
	}
	return strings.Join(words, "-") + ".desktop"
}

func linuxDesktopEntryExists(ctx context.Context, desktopID string) (bool, error) {
	for _, dir := range linuxDataDirs() {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		entry, err := os.Stat(filepath.Join(dir, "applications", desktopID))
		switch {
		case err == nil:
			if entry.Mode().IsRegular() {
				return true, nil
			}
		case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOTDIR):
			continue
		default:
			return false, fmt.Errorf("fileassoc: find desktop entry: %w", err)
		}
	}
	return false, nil
}

func linuxDataDirs() []string {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if home := os.Getenv("HOME"); !filepath.IsAbs(dataHome) && filepath.IsAbs(home) {
		dataHome = filepath.Join(home, ".local", "share")
	}
	system := os.Getenv("XDG_DATA_DIRS")
	if system == "" {
		system = "/usr/local/share:/usr/share"
	}
	dirs := append([]string{dataHome}, filepath.SplitList(system)...)
	return slices.DeleteFunc(dirs, func(dir string) bool { return !filepath.IsAbs(dir) })
}

func (b linuxDefaultBackend) groupStatuses(ctx context.Context) ([]GroupStatus, error) {
	defaults, err := b.readDefaults(ctx)
	if err != nil {
		return nil, err
	}
	var groups []GroupStatus
	for _, a := range b.associations {
		if len(a.Ext) == 0 {
			continue
		}
		group := GroupStatus{Name: a.Name, Ext: a.Ext, Total: len(a.Ext)}
		if defaults[strings.ToLower(a.MimeType)] {
			group.Default = group.Total
		} else {
			group.Pending = 1
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func (b linuxDefaultBackend) readDefaults(ctx context.Context) (map[string]bool, error) {
	defaults := make(map[string]bool)
	for _, a := range b.associations {
		mediaType := strings.ToLower(a.MimeType)
		if _, found := defaults[mediaType]; found || len(a.Ext) == 0 {
			continue
		}
		isDefault, err := b.isDefault(ctx, mediaType)
		if err != nil {
			return nil, err
		}
		defaults[mediaType] = isDefault
	}
	return defaults, nil
}

func (b linuxDefaultBackend) isDefault(ctx context.Context, mediaType string) (bool, error) {
	current, err := b.run(ctx, "query", "default", mediaType)
	return current == b.desktopID, err
}

func (b linuxDefaultBackend) makeDefault(ctx context.Context, progress Progress) (Outcome, error) {
	count, err := b.applyDefaults(ctx)
	if err != nil {
		return 0, err
	}
	if count > 0 && progress != nil {
		progress(count, count)
	}
	return OutcomeApplied, nil
}

func (b linuxDefaultBackend) applyDefaults(ctx context.Context) (int, error) {
	if len(b.associations) == 0 {
		return 0, ctx.Err()
	}
	select {
	case linuxDefaultWrite <- struct{}{}:
		defer func() { <-linuxDefaultWrite }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	defaults, err := b.readDefaults(ctx)
	if err != nil {
		return 0, err
	}
	args := []string{"default", b.desktopID}
	for _, a := range b.associations {
		mediaType := strings.ToLower(a.MimeType)
		if isDefault, found := defaults[mediaType]; found && !isDefault && len(a.Ext) > 0 {
			args = append(args, mediaType)
			delete(defaults, mediaType)
		}
	}
	pending := args[2:]
	if len(pending) == 0 {
		return 0, ctx.Err()
	}
	if _, err := b.run(ctx, args...); err != nil {
		return 0, err
	}
	// xdg-mime can exit successfully even if the new default was not saved.
	var rejected []string
	for _, mediaType := range pending {
		isDefault, err := b.isDefault(ctx, mediaType)
		if err != nil {
			return 0, err
		}
		if !isDefault {
			rejected = append(rejected, mediaType)
		}
	}
	if len(rejected) > 0 {
		return 0, fmt.Errorf("fileassoc: xdg-mime did not set %s as default for %s", b.desktopID, strings.Join(rejected, ", "))
	}
	return len(pending), ctx.Err()
}

func (b linuxDefaultBackend) run(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, b.xdgMime, args...)
	// Helpers started by xdg-mime can retain its output pipes after cancellation.
	cmd.WaitDelay = time.Second
	output, err := cmd.Output()
	if err != nil {
		err = errors.Join(ctx.Err(), err)
		if exit, ok := errors.AsType[*exec.ExitError](err); ok {
			if stderr := strings.TrimSpace(string(exit.Stderr)); stderr != "" {
				return "", fmt.Errorf("fileassoc: xdg-mime %s: %w: %s", strings.Join(args, " "), err, stderr)
			}
		}
		return "", fmt.Errorf("fileassoc: xdg-mime %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(output)), nil
}

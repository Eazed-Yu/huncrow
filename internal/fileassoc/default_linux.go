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

func (b linuxDefaultBackend) countDefaults(ctx context.Context) (int, int, error) {
	count := 0
	total := 0
	for _, a := range b.associations {
		current, err := b.run(ctx, "query", "default", strings.ToLower(a.MimeType))
		if err != nil {
			return 0, 0, err
		}
		total += len(a.Ext)
		if current == b.desktopID {
			count += len(a.Ext)
		}
	}
	return count, total, nil
}

func (b linuxDefaultBackend) makeDefault(ctx context.Context) (Outcome, error) {
	if len(b.associations) == 0 {
		return OutcomeApplied, ctx.Err()
	}
	select {
	case linuxDefaultWrite <- struct{}{}:
		defer func() { <-linuxDefaultWrite }()
	case <-ctx.Done():
		return 0, ctx.Err()
	}
	args := make([]string, 0, 2+len(b.associations))
	args = append(args, "default", b.desktopID)
	for _, a := range b.associations {
		args = append(args, strings.ToLower(a.MimeType))
	}
	if _, err := b.run(ctx, args...); err != nil {
		return 0, err
	}
	// xdg-mime can exit successfully even if the new default was not saved.
	count, total, err := b.countDefaults(ctx)
	if err != nil {
		return 0, err
	}
	if count != total {
		return 0, fmt.Errorf("fileassoc: xdg-mime set %s as default for %d of %d extensions", b.desktopID, count, total)
	}
	return OutcomeApplied, nil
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

package fileassoc

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	defaultConfirm  = ConfirmSystemSettings
	windowsFileExts = `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.`
)

type windowsDefaultBackend struct {
	cfg    Config
	read   func(key, name string) (string, error)
	launch func(context.Context, string) error
}

func openDefaultBackend(ctx context.Context, cfg Config) (defaultBackend, error) {
	b := &windowsDefaultBackend{cfg: cfg, read: readWindowsRegistryString, launch: openWindowsSettings}
	return b.whenRegistered(ctx)
}

func (b *windowsDefaultBackend) whenRegistered(ctx context.Context) (defaultBackend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.cfg.Name == "" {
		return nil, nil
	}
	_, err := b.read(RegisteredApplicationsKey, b.cfg.RegisteredApplicationName())
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}

func (b *windowsDefaultBackend) groupStatuses(ctx context.Context) ([]GroupStatus, error) {
	groups := make([]GroupStatus, 0, len(b.cfg.Associations))
	for _, association := range b.cfg.Associations {
		group := GroupStatus{Name: association.Name, Ext: association.Ext, Total: len(association.Ext)}
		for _, ext := range association.Ext {
			isDefault, err := b.isDefault(ctx, ext)
			if err != nil {
				return nil, err
			}
			if isDefault {
				group.Default++
			}
		}
		groups = append(groups, group)
	}
	return groups, nil
}

func (b *windowsDefaultBackend) isDefault(ctx context.Context, ext string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	key := windowsFileExts + ext
	progID, err := b.read(key+`\UserChoiceLatest\ProgId`, "ProgId")
	if errors.Is(err, registry.ErrNotExist) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		progID, err = b.read(key+`\UserChoice`, "ProgId")
	}
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.EqualFold(progID, b.cfg.ProgID(ext)), nil
}

func (b *windowsDefaultBackend) makeDefault(ctx context.Context, _ Progress) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	name := strings.ReplaceAll(url.QueryEscape(b.cfg.Name), "+", "%20")
	if err := b.launch(ctx, "ms-settings:defaultapps?registeredAppUser="+name); err != nil {
		return 0, fmt.Errorf("open Windows default apps settings: %w", err)
	}
	return OutcomeSystemSettings, nil
}

func readWindowsRegistryString(keyPath, name string) (string, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return "", fmt.Errorf("open HKCU\\%s: %w", keyPath, err)
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if err != nil {
		return "", fmt.Errorf("read HKCU\\%s value %q: %w", keyPath, name, err)
	}
	return value, nil
}

func openWindowsSettings(ctx context.Context, uri string) error {
	target, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	// ShellExecute can activate Shell extensions that require an STA thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err != nil && err != windows.Errno(windows.S_FALSE) {
		return fmt.Errorf("initialize COM for ShellExecute: %w", err)
	}
	defer windows.CoUninitialize()
	if err := ctx.Err(); err != nil {
		return err
	}
	return windows.ShellExecute(0, nil, target, nil, nil, windows.SW_SHOWNORMAL)
}

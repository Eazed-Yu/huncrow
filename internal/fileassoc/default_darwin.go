//go:build !ios

package fileassoc

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const defaultConfirm = ConfirmEachType

type darwinContentType struct {
	identifier      string
	audiovisual     bool
	defaultBundleID string
}

type darwinChange struct {
	ext, uti string
}

type darwinDefaultBackend struct {
	cfg         Config
	bundleID    string
	requestSlot chan struct{}
	readType    func(string) (darwinContentType, error)
	setDefault  func(context.Context, string, func(error))
}

var darwinDefaultSlot = make(chan struct{}, 1)

var loadDarwinFrameworks = sync.OnceValue(func() error {
	// Keep the frameworks loaded for the lifetime of their Objective-C classes.
	for _, name := range []string{"AppKit", "UniformTypeIdentifiers"} {
		path := "/System/Library/Frameworks/" + name + ".framework/" + name
		if _, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return fmt.Errorf("load %s: %w", name, err)
		}
	}
	return nil
})

func openDefaultBackend(ctx context.Context, cfg Config) (defaultBackend, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := loadDarwinFrameworks(); err != nil {
		return nil, err
	}
	defer darwinAutoreleasePool()()
	bundle := darwinMainBundle()
	bundleID := darwinString(bundle.Send(objc.RegisterName("bundleIdentifier")))
	url := bundle.Send(objc.RegisterName("bundleURL"))
	path := darwinString(url.Send(objc.RegisterName("URLByStandardizingPath")).Send(objc.RegisterName("path")))
	if bundleID == "" || !strings.EqualFold(filepath.Ext(path), ".app") {
		return nil, nil
	}
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	if workspace == 0 {
		return nil, errors.New("NSWorkspace shared workspace unavailable")
	}
	return &darwinDefaultBackend{
		cfg:         cfg,
		bundleID:    bundleID,
		requestSlot: darwinDefaultSlot,
		readType: func(ext string) (darwinContentType, error) {
			return darwinReadType(workspace, ext)
		},
		setDefault: func(ctx context.Context, ext string, completion func(error)) {
			darwinSetDefault(ctx, workspace, ext, completion)
		},
	}, nil
}

func (b *darwinDefaultBackend) groupStatuses(ctx context.Context) ([]GroupStatus, error) {
	groups := make([]GroupStatus, 0, len(b.cfg.Associations))
	for _, association := range b.cfg.Associations {
		group := GroupStatus{Name: association.Name}
		pending := make(map[string]struct{}, len(association.Ext))
		for _, ext := range association.Ext {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			kind, err := b.readType(ext)
			if err != nil {
				return nil, err
			}
			if kind.audiovisual {
				continue
			}
			group.Ext = append(group.Ext, ext)
			group.Total++
			if strings.EqualFold(kind.defaultBundleID, b.bundleID) {
				group.Default++
			} else {
				pending[strings.ToLower(kind.identifier)] = struct{}{}
			}
		}
		group.Pending = len(pending)
		groups = append(groups, group)
	}
	return groups, ctx.Err()
}

func (b *darwinDefaultBackend) pendingChanges(ctx context.Context) ([]darwinChange, error) {
	var changes []darwinChange
	seen := make(map[string]struct{})
	for _, ext := range b.cfg.Extensions() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		kind, err := b.readType(ext)
		if err != nil {
			return nil, err
		}
		if kind.audiovisual || strings.EqualFold(kind.defaultBundleID, b.bundleID) {
			continue
		}
		uti := strings.ToLower(kind.identifier)
		if _, duplicate := seen[uti]; duplicate {
			continue
		}
		seen[uti] = struct{}{}
		changes = append(changes, darwinChange{ext: ext, uti: kind.identifier})
	}
	return changes, ctx.Err()
}

func (b *darwinDefaultBackend) makeDefault(ctx context.Context, progress Progress) (Outcome, error) {
	select {
	case b.requestSlot <- struct{}{}:
	case <-ctx.Done():
		return OutcomeApplied, ctx.Err()
	}
	var inFlight chan error
	defer func() {
		b.releaseRequestSlot(inFlight)
	}()

	changes, err := b.pendingChanges(ctx)
	if err != nil {
		return OutcomeApplied, err
	}
	for i, change := range changes {
		if err := ctx.Err(); err != nil {
			return OutcomeApplied, err
		}
		result := make(chan error, 1)
		inFlight = result
		b.setDefault(ctx, change.ext, func(err error) {
			result <- err
		})
		select {
		case <-ctx.Done():
			return OutcomeApplied, ctx.Err()
		case err = <-result:
			inFlight = nil
		}
		if err := ctx.Err(); err != nil {
			return OutcomeApplied, err
		}
		if err == nil {
			err = b.verifyDefault(ctx, change.ext)
		}
		if err != nil {
			return OutcomeApplied, fmt.Errorf("set default app for .%s (%s): %w", change.ext, change.uti, err)
		}
		if progress != nil {
			progress(i+1, len(changes))
		}
	}
	return OutcomeApplied, ctx.Err()
}

func (b *darwinDefaultBackend) releaseRequestSlot(inFlight <-chan error) {
	if inFlight == nil {
		<-b.requestSlot
		return
	}
	// Cancellation ends our wait. Keep other changes out until AppKit
	// completes the request and dismisses any outstanding dialog.
	go func() {
		<-inFlight
		<-b.requestSlot
	}()
}

// verifyDefault reads the default app back. LaunchServices may report the
// old app for a moment after the completion handler runs, so it retries
// briefly before taking the change as declined.
func (b *darwinDefaultBackend) verifyDefault(ctx context.Context, ext string) error {
	for attempt := 0; ; attempt++ {
		kind, err := b.readType(ext)
		if err != nil {
			return err
		}
		if strings.EqualFold(kind.defaultBundleID, b.bundleID) {
			return nil
		}
		if attempt == darwinVerifyAttempts-1 {
			return ErrDeclined
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(darwinVerifyDelay):
		}
	}
}

const darwinVerifyAttempts = 5

var darwinVerifyDelay = 100 * time.Millisecond

func darwinMainBundle() objc.ID {
	return objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("mainBundle"))
}

func darwinTypeForExtension(ext string) (objc.ID, error) {
	if ext == "" || strings.IndexByte(ext, 0) >= 0 || !utf8.ValidString(ext) {
		return 0, fmt.Errorf("invalid filename extension %q", ext)
	}
	kind := objc.ID(objc.GetClass("UTType")).Send(objc.RegisterName("typeWithFilenameExtension:"), darwinNSString(ext))
	if kind == 0 {
		return 0, fmt.Errorf("no macOS content type for extension %q", ext)
	}
	return kind, nil
}

func darwinReadType(workspace objc.ID, ext string) (darwinContentType, error) {
	defer darwinAutoreleasePool()()
	kind, err := darwinTypeForExtension(ext)
	if err != nil {
		return darwinContentType{}, err
	}
	identifier := darwinString(kind.Send(objc.RegisterName("identifier")))
	audiovisual := objc.ID(objc.GetClass("UTType")).Send(objc.RegisterName("typeWithIdentifier:"), darwinNSString("public.audiovisual-content"))
	if audiovisual == 0 {
		return darwinContentType{}, errors.New("macOS audiovisual content type unavailable")
	}
	return darwinContentType{
		identifier:      identifier,
		audiovisual:     objc.Send[bool](kind, objc.RegisterName("conformsToType:"), audiovisual),
		defaultBundleID: darwinDefaultBundleID(workspace, kind),
	}, nil
}

func darwinDefaultBundleID(workspace, kind objc.ID) string {
	url := workspace.Send(objc.RegisterName("URLForApplicationToOpenContentType:"), kind)
	if url == 0 {
		return ""
	}
	bundle := objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("bundleWithURL:"), url)
	return darwinString(bundle.Send(objc.RegisterName("bundleIdentifier")))
}

func darwinSetDefault(ctx context.Context, workspace objc.ID, ext string, completion func(error)) {
	defer darwinAutoreleasePool()()
	kind, err := darwinTypeForExtension(ext)
	if err != nil {
		completion(err)
		return
	}
	url := darwinMainBundle().Send(objc.RegisterName("bundleURL"))
	block := objc.NewBlock(func(_ objc.Block, nativeErr objc.ID) {
		completion(darwinNSError(nativeErr))
	})
	// NSWorkspace copies the block for asynchronous completion.
	defer block.Release()
	if err := ctx.Err(); err != nil {
		completion(err)
		return
	}
	workspace.Send(objc.RegisterName("setDefaultApplicationAtURL:toOpenContentType:completionHandler:"), url, kind, block)
}

func darwinNSError(nativeErr objc.ID) error {
	if nativeErr == 0 {
		return nil
	}
	defer darwinAutoreleasePool()()
	description := darwinString(nativeErr.Send(objc.RegisterName("localizedDescription")))
	domain := darwinString(nativeErr.Send(objc.RegisterName("domain")))
	code := objc.Send[int](nativeErr, objc.RegisterName("code"))
	if domain == "NSCocoaErrorDomain" && code == 3072 { // NSUserCancelledError
		return fmt.Errorf("%w: %s (%s %d)", ErrDeclined, description, domain, code)
	}
	return fmt.Errorf("%s (%s %d)", description, domain, code)
}

func darwinString(value objc.ID) string {
	return objc.Send[string](value, objc.RegisterName("UTF8String"))
}

func darwinNSString(value string) objc.ID {
	return objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), value)
}

func darwinAutoreleasePool() func() {
	runtime.LockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	return func() {
		pool.Send(objc.RegisterName("drain"))
		runtime.UnlockOSThread()
	}
}

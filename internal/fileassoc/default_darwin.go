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
	"unicode/utf8"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type darwinContentType struct {
	object     objc.ID
	identifier string
}

type darwinDefaultBackend struct {
	extensions  []string
	bundlePath  string
	contentType func(string) (darwinContentType, error)
	defaultPath func(objc.ID) string
	setDefault  func(objc.ID, objc.Block)
}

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
	if darwinString(bundle.Send(objc.RegisterName("bundleIdentifier"))) == "" {
		return nil, nil
	}
	path := darwinStandardPath(bundle.Send(objc.RegisterName("bundleURL")))
	if !strings.EqualFold(filepath.Ext(path), ".app") {
		return nil, nil
	}
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	if workspace == 0 {
		return nil, errors.New("NSWorkspace shared workspace unavailable")
	}
	return &darwinDefaultBackend{
		extensions:  cfg.Extensions(),
		bundlePath:  path,
		contentType: darwinTypeForExtension,
		defaultPath: func(kind objc.ID) string {
			return darwinStandardPath(workspace.Send(objc.RegisterName("URLForApplicationToOpenContentType:"), kind))
		},
		setDefault: func(kind objc.ID, completion objc.Block) {
			url := darwinMainBundle().Send(objc.RegisterName("bundleURL"))
			workspace.Send(objc.RegisterName("setDefaultApplicationAtURL:toOpenContentType:completionHandler:"), url, kind, completion)
		},
	}, nil
}

func (b *darwinDefaultBackend) countDefaults(ctx context.Context) (int, error) {
	defer darwinAutoreleasePool()()
	count := 0
	for _, ext := range b.extensions {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		kind, err := b.contentType(ext)
		if err != nil {
			return 0, err
		}
		if b.defaultPath(kind.object) == b.bundlePath {
			count++
		}
	}
	return count, nil
}

func (b *darwinDefaultBackend) makeDefault(ctx context.Context) (Outcome, error) {
	seen := make(map[string]struct{})
	var failures []error
	for _, ext := range b.extensions {
		if ctx.Err() != nil {
			break
		}
		result, err := b.beginDefault(ctx, ext, seen)
		if result != nil {
			select {
			case err = <-result:
			case <-ctx.Done():
				// AppKit provides no way to cancel a request already submitted.
			}
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("set default app for .%s: %w", ext, err))
		}
	}
	return OutcomeApplied, errors.Join(append(failures, ctx.Err())...)
}

func (b *darwinDefaultBackend) beginDefault(ctx context.Context, ext string, seen map[string]struct{}) (<-chan error, error) {
	defer darwinAutoreleasePool()()
	kind, err := b.contentType(ext)
	if err != nil {
		return nil, err
	}
	identifier := strings.ToLower(kind.identifier)
	if _, duplicate := seen[identifier]; duplicate || ctx.Err() != nil {
		return nil, nil
	}
	seen[identifier] = struct{}{}

	// AppKit owns its copy for asynchronous completion. The buffer also allows
	// completion after the caller stops waiting.
	result := make(chan error, 1)
	block := objc.NewBlock(func(_ objc.Block, nativeErr objc.ID) {
		result <- darwinNSError(nativeErr)
	})
	defer block.Release()
	b.setDefault(kind.object, block)
	return result, nil
}

func darwinMainBundle() objc.ID {
	return objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("mainBundle"))
}

func darwinTypeForExtension(ext string) (darwinContentType, error) {
	if ext == "" || strings.IndexByte(ext, 0) >= 0 || !utf8.ValidString(ext) {
		return darwinContentType{}, fmt.Errorf("invalid filename extension %q", ext)
	}
	nsExt := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), ext)
	kind := objc.ID(objc.GetClass("UTType")).Send(objc.RegisterName("typeWithFilenameExtension:"), nsExt)
	identifier := darwinString(kind.Send(objc.RegisterName("identifier")))
	if identifier == "" {
		return darwinContentType{}, fmt.Errorf("no macOS content type for extension %q", ext)
	}
	return darwinContentType{object: kind, identifier: identifier}, nil
}

func darwinStandardPath(url objc.ID) string {
	return darwinString(url.Send(objc.RegisterName("URLByStandardizingPath")).Send(objc.RegisterName("path")))
}

func darwinString(value objc.ID) string {
	return objc.Send[string](value, objc.RegisterName("UTF8String"))
}

func darwinNSError(nativeErr objc.ID) error {
	if nativeErr == 0 {
		return nil
	}
	defer darwinAutoreleasePool()()
	description := darwinString(nativeErr.Send(objc.RegisterName("localizedDescription")))
	domain := darwinString(nativeErr.Send(objc.RegisterName("domain")))
	code := objc.Send[int](nativeErr, objc.RegisterName("code"))
	return fmt.Errorf("%s (%s %d)", description, domain, code)
}

func darwinAutoreleasePool() func() {
	runtime.LockOSThread()
	pool := objc.ID(objc.GetClass("NSAutoreleasePool")).Send(objc.RegisterName("new"))
	return func() {
		pool.Send(objc.RegisterName("drain"))
		runtime.UnlockOSThread()
	}
}

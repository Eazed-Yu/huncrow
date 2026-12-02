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

const darwinRolesAll uint32 = 0xFFFFFFFF // kLSRolesAll

type darwinContentType struct {
	identifier  string
	audiovisual bool
}

type darwinDefaultBackend struct {
	extensions      []string
	bundleID        string
	contentType     func(string) (darwinContentType, error)
	defaultBundleID func(uti string) string
	setDefault      func(uti, bundleID string) int32
}

var (
	darwinCopyDefaultRoleHandler func(objc.ID, uint32) objc.ID
	darwinSetDefaultRoleHandler  func(objc.ID, uint32, objc.ID) int32
	darwinCFRelease              func(objc.ID)
)

var loadDarwinFrameworks = sync.OnceValue(func() error {
	// Keep the frameworks loaded for the lifetime of their classes and symbols.
	for _, name := range []string{"Foundation", "UniformTypeIdentifiers", "CoreFoundation", "CoreServices"} {
		path := "/System/Library/Frameworks/" + name + ".framework/" + name
		if _, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
			return fmt.Errorf("load %s: %w", name, err)
		}
	}
	for _, symbol := range []struct {
		name   string
		target any
	}{
		{"LSCopyDefaultRoleHandlerForContentType", &darwinCopyDefaultRoleHandler},
		{"LSSetDefaultRoleHandlerForContentType", &darwinSetDefaultRoleHandler},
		{"CFRelease", &darwinCFRelease},
	} {
		address, err := purego.Dlsym(purego.RTLD_DEFAULT, symbol.name)
		if err != nil {
			return fmt.Errorf("load %s: %w", symbol.name, err)
		}
		purego.RegisterFunc(symbol.target, address)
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
	if bundleID == "" {
		return nil, nil
	}
	path := darwinStandardPath(bundle.Send(objc.RegisterName("bundleURL")))
	if !strings.EqualFold(filepath.Ext(path), ".app") {
		return nil, nil
	}
	return &darwinDefaultBackend{
		extensions:      cfg.Extensions(),
		bundleID:        bundleID,
		contentType:     darwinTypeForExtension,
		defaultBundleID: darwinDefaultBundleID,
		setDefault: func(uti, bundleID string) int32 {
			return darwinSetDefaultRoleHandler(darwinNSString(uti), darwinRolesAll, darwinNSString(bundleID))
		},
	}, nil
}

func (b *darwinDefaultBackend) countDefaults(ctx context.Context) (int, int, error) {
	defer darwinAutoreleasePool()()
	count, total := 0, 0
	for _, ext := range b.extensions {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		kind, err := b.contentType(ext)
		if err != nil {
			return 0, 0, err
		}
		if kind.audiovisual {
			continue
		}
		total++
		if strings.EqualFold(b.defaultBundleID(kind.identifier), b.bundleID) {
			count++
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	return count, total, nil
}

func (b *darwinDefaultBackend) makeDefault(ctx context.Context) (Outcome, error) {
	defer darwinAutoreleasePool()()
	seen := make(map[string]struct{})
	var failures []error
	for _, ext := range b.extensions {
		if ctx.Err() != nil {
			break
		}
		kind, err := b.contentType(ext)
		if err != nil {
			failures = append(failures, fmt.Errorf("set default app for .%s: %w", ext, err))
			continue
		}
		identifier := strings.ToLower(kind.identifier)
		if kind.audiovisual || strings.HasPrefix(identifier, "dyn.") {
			continue
		}
		if _, duplicate := seen[identifier]; duplicate {
			continue
		}
		seen[identifier] = struct{}{}
		if ctx.Err() != nil {
			break
		}
		if status := b.setDefault(kind.identifier, b.bundleID); status != 0 {
			failures = append(failures, fmt.Errorf("set default app for .%s (%s): OSStatus %d", ext, kind.identifier, status))
		}
	}
	return OutcomeApplied, errors.Join(append(failures, ctx.Err())...)
}

func darwinDefaultBundleID(uti string) string {
	// NSString and CFString are toll-free bridged.
	bundleID := darwinCopyDefaultRoleHandler(darwinNSString(uti), darwinRolesAll)
	if bundleID == 0 {
		return ""
	}
	defer darwinCFRelease(bundleID)
	return darwinString(bundleID)
}

func darwinMainBundle() objc.ID {
	return objc.ID(objc.GetClass("NSBundle")).Send(objc.RegisterName("mainBundle"))
}

func darwinTypeForExtension(ext string) (darwinContentType, error) {
	if ext == "" || strings.IndexByte(ext, 0) >= 0 || !utf8.ValidString(ext) {
		return darwinContentType{}, fmt.Errorf("invalid filename extension %q", ext)
	}
	utType := objc.ID(objc.GetClass("UTType"))
	kind := utType.Send(objc.RegisterName("typeWithFilenameExtension:"), darwinNSString(ext))
	identifier := darwinString(kind.Send(objc.RegisterName("identifier")))
	if identifier == "" {
		return darwinContentType{}, fmt.Errorf("no macOS content type for extension %q", ext)
	}
	audiovisual := utType.Send(objc.RegisterName("typeWithIdentifier:"), darwinNSString("public.audiovisual-content"))
	if audiovisual == 0 {
		return darwinContentType{}, errors.New("macOS audiovisual content type unavailable")
	}
	return darwinContentType{
		identifier:  identifier,
		audiovisual: objc.Send[bool](kind, objc.RegisterName("conformsToType:"), audiovisual),
	}, nil
}

func darwinStandardPath(url objc.ID) string {
	return darwinString(url.Send(objc.RegisterName("URLByStandardizingPath")).Send(objc.RegisterName("path")))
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

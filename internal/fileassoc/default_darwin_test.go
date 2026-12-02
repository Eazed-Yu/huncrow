//go:build !ios

package fileassoc

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestDarwinDefaultCountsExtensions(t *testing.T) {
	backend := newTestDarwinBackend(t)
	backend.defaultBundleID = func(uti string) string {
		switch strings.ToLower(uti) {
		case "net.daringfireball.markdown", "dyn.assigned", "public.waveform-audio", "public.mpeg-2-transport-stream":
			return strings.ToUpper(backend.bundleID)
		case "dyn.unassigned":
			return ""
		default:
			return "com.example.editor"
		}
	}
	count, total, err := backend.countDefaults(t.Context())
	if count != 3 || total != 6 || err != nil {
		t.Fatalf("countDefaults = %d, %d, %v; want 3, 6, nil", count, total, err)
	}
}

func TestDarwinDefaultSetsUniqueTypesAndSkipsMediaAndDynamic(t *testing.T) {
	backend := newTestDarwinBackend(t)
	var calls []string
	backend.setDefault = func(uti, bundleID string) int32 {
		if bundleID != backend.bundleID {
			t.Errorf("setter bundle ID = %q; want %q", bundleID, backend.bundleID)
		}
		calls = append(calls, uti)
		return 0
	}
	if outcome, err := backend.makeDefault(t.Context()); outcome != OutcomeApplied || err != nil {
		t.Fatalf("makeDefault = %v, %v; want OutcomeApplied, nil", outcome, err)
	}
	if want := []string{"net.daringfireball.markdown", "com.huncrow.type.go", "public.plain-text"}; !slices.Equal(calls, want) {
		t.Fatalf("setter calls = %v; want %v", calls, want)
	}
}

func TestDarwinDefaultContinuesAndAggregatesFailures(t *testing.T) {
	backend := newTestDarwinBackend(t)
	var calls []string
	backend.setDefault = func(uti, bundleID string) int32 {
		calls = append(calls, uti)
		switch uti {
		case "net.daringfireball.markdown":
			return -50
		case "com.huncrow.type.go":
			return -10814
		default:
			return 0
		}
	}
	_, err := backend.makeDefault(t.Context())
	if want := []string{"net.daringfireball.markdown", "com.huncrow.type.go", "public.plain-text"}; !slices.Equal(calls, want) {
		t.Errorf("setter calls = %v; want %v", calls, want)
	}
	var joined interface{ Unwrap() []error }
	if !errors.As(err, &joined) || len(joined.Unwrap()) != 2 {
		t.Fatalf("makeDefault error = %v; want two joined OSStatus failures", err)
	}
	for i, wantParts := range [][]string{
		{".md ", "net.daringfireball.markdown", "OSStatus -50"},
		{".go ", "com.huncrow.type.go", "OSStatus -10814"},
	} {
		message := joined.Unwrap()[i].Error()
		for _, part := range wantParts {
			if !strings.Contains(message, part) {
				t.Errorf("failure %q does not mention %q", message, part)
			}
		}
	}
}

func TestDarwinDefaultStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var resolved []string
	var calls []string
	backend := darwinDefaultBackend{
		extensions: []string{"md", "go"},
		bundleID:   "com.huncrow.app.test",
		contentType: func(ext string) (darwinContentType, error) {
			resolved = append(resolved, ext)
			return darwinContentType{identifier: "com.huncrow.type." + ext}, nil
		},
		setDefault: func(uti, bundleID string) int32 {
			calls = append(calls, uti)
			cancel()
			return 0
		},
	}
	if _, err := backend.makeDefault(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("makeDefault error = %v; want context.Canceled", err)
	}
	if _, err := backend.makeDefault(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("makeDefault with canceled context error = %v; want context.Canceled", err)
	}
	if want := []string{"md"}; !slices.Equal(resolved, want) {
		t.Errorf("resolved extensions = %v; want %v", resolved, want)
	}
	if want := []string{"com.huncrow.type.md"}; !slices.Equal(calls, want) {
		t.Errorf("setter calls = %v; want %v", calls, want)
	}
}

func TestDarwinDefaultRejectsInvalidExtensions(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	for _, ext := range []string{"", "md\x00txt", "\xff"} {
		if _, err := darwinTypeForExtension(ext); err == nil {
			t.Errorf("content type for %q: want an error", ext)
		}
	}
}

func newTestDarwinBackend(t *testing.T) *darwinDefaultBackend {
	t.Helper()
	kinds := map[string]darwinContentType{
		"md":       {identifier: "net.daringfireball.markdown"},
		"markdown": {identifier: "net.daringfireball.Markdown"},
		"wav":      {identifier: "public.waveform-audio", audiovisual: true},
		"ts":       {identifier: "public.mpeg-2-transport-stream", audiovisual: true},
		"dynset":   {identifier: "dyn.assigned"},
		"dynunset": {identifier: "dyn.unassigned"},
		"go":       {identifier: "com.huncrow.type.go"},
		"txt":      {identifier: "public.plain-text"},
	}
	return &darwinDefaultBackend{
		extensions: []string{"md", "markdown", "wav", "ts", "dynset", "dynunset", "go", "txt"},
		bundleID:   "com.huncrow.app.test",
		contentType: func(ext string) (darwinContentType, error) {
			kind, ok := kinds[ext]
			if !ok {
				t.Fatalf("unexpected extension %q", ext)
			}
			return kind, nil
		},
	}
}

//go:build !ios

package fileassoc

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ebitengine/purego/objc"
)

func TestDarwinDefaultCountsExtensions(t *testing.T) {
	backend := newTestDarwinBackend(t)
	backend.defaultPath = func(kind objc.ID) string {
		if kind == 1 || kind == 3 {
			return backend.bundlePath
		}
		return ""
	}
	count, err := backend.countDefaults(context.Background())
	if count != 2 || err != nil {
		t.Fatalf("countDefaults = %d, %v; want 2, nil", count, err)
	}
}

func TestDarwinDefaultSetsUniqueTypesAndReportsFailures(t *testing.T) {
	backend := newTestDarwinBackend(t)
	var calls []objc.ID
	backend.setDefault = func(kind objc.ID, completion objc.Block) {
		calls = append(calls, kind)
		if kind == 1 {
			domain := objc.ID(objc.GetClass("NSString")).Send(objc.RegisterName("stringWithUTF8String:"), "test.darwin.default")
			nativeErr := objc.ID(objc.GetClass("NSError")).Send(objc.RegisterName("errorWithDomain:code:userInfo:"), domain, 42, objc.ID(0))
			completion.Invoke(nativeErr)
		} else {
			completion.Invoke(objc.ID(0))
		}
	}
	outcome, err := backend.makeDefault(context.Background())
	if outcome != OutcomeApplied || err == nil || !strings.Contains(err.Error(), "test.darwin.default 42") {
		t.Fatalf("makeDefault = %v, %v; want a converted NSError", outcome, err)
	}
	if want := []objc.ID{1, 2}; !slices.Equal(calls, want) {
		t.Fatalf("setter calls = %v; want %v", calls, want)
	}
}

func TestDarwinDefaultLateCompletionAfterCancellation(t *testing.T) {
	backend := newTestDarwinBackend(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var retainedBlock objc.Block
	backend.setDefault = func(kind objc.ID, completion objc.Block) {
		if retainedBlock != 0 {
			t.Fatal("setter called again after cancellation")
		}
		retainedBlock = completion.Copy()
		cancel()
	}
	if _, err := backend.makeDefault(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("makeDefault = %v; want context.Canceled", err)
	}
	if retainedBlock == 0 {
		t.Fatal("setter was not called")
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		defer retainedBlock.Release()
		retainedBlock.Invoke(objc.ID(0))
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("late completion blocked")
	}

	retainedBlock = 0
	if _, err := backend.makeDefault(ctx); !errors.Is(err, context.Canceled) || retainedBlock != 0 {
		t.Fatalf("makeDefault with cancelled context = %v; setter called = %t", err, retainedBlock != 0)
	}
}

func TestDarwinDefaultRejectsInvalidExtensions(t *testing.T) {
	for _, ext := range []string{"", "md\x00txt", "\xff"} {
		if _, err := darwinTypeForExtension(ext); err == nil {
			t.Errorf("content type for %q: want an error", ext)
		}
	}
}

func newTestDarwinBackend(t *testing.T) *darwinDefaultBackend {
	t.Helper()
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	return &darwinDefaultBackend{
		bundlePath: "/Applications/Test.app",
		extensions: []string{"md", "markdown", "unknown"},
		contentType: func(ext string) (darwinContentType, error) {
			switch ext {
			case "unknown":
				return darwinContentType{object: 2, identifier: "dyn.example"}, nil
			case "markdown":
				return darwinContentType{object: 3, identifier: "net.daringfireball.Markdown"}, nil
			default:
				return darwinContentType{object: 1, identifier: "net.daringfireball.markdown"}, nil
			}
		},
	}
}

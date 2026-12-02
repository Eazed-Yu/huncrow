//go:build !ios

package fileassoc

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/ebitengine/purego/objc"
)

func TestDarwinDefaultGroupStatuses(t *testing.T) {
	backend, _ := newTestDarwinBackend()
	groups, err := backend.groupStatuses(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want := []GroupStatus{
		{Name: "Markdown", Ext: []string{"md", "markdown", "txt"}, Default: 2, Total: 3, Pending: 1},
		{Name: "Media"},
		{Name: "Data", Ext: []string{"dynset", "dynunset", "dynalias"}, Default: 1, Total: 3, Pending: 1},
		{Name: "Go", Ext: []string{"go"}, Total: 1, Pending: 1},
		{Name: "Plain text", Ext: []string{"txt"}, Total: 1, Pending: 1},
	}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("groupStatuses = %+v; want %+v", groups, want)
	}
}

func TestDarwinDefaultSetsPendingTypesSerially(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend, defaults := newTestDarwinBackend()
		requests := make(chan darwinTestRequest, 10)
		backend.setDefault = func(_ context.Context, ext string, complete func(error)) {
			requests <- darwinTestRequest{ext: ext, complete: complete}
		}
		defaulter := newTestDarwinDefaulter(backend)
		var progress [][2]int
		done := make(chan error, 1)
		go func() {
			_, err := defaulter.MakeDefault(t.Context(), nil, func(done, total int) {
				progress = append(progress, [2]int{done, total})
			})
			done <- err
		}()

		for _, want := range []string{"txt", "dynunset", "go"} {
			request := nextDarwinTestRequest(t, requests, want)
			synctest.Wait()
			if len(requests) != 0 {
				t.Fatalf("next request started before %q completed", want)
			}
			defaults[want] = backend.bundleID
			request.complete(nil)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if len(requests) != 0 {
			t.Fatal("unexpected extra request")
		}
		if want := [][2]int{{1, 3}, {2, 3}, {3, 3}}; !slices.Equal(progress, want) {
			t.Fatalf("progress = %v; want %v", progress, want)
		}
	})
}

func TestDarwinDefaultStopsOnFailure(t *testing.T) {
	nativeErr := errors.New("cannot assign this content type (NSOSStatusErrorDomain -10814)")
	for _, tt := range []struct {
		name       string
		completion error
		want       error
	}{
		{name: "cancelled by system", completion: ErrDeclined, want: ErrDeclined},
		{name: "unchanged after completion", want: ErrDeclined},
		{name: "native error for dynamic type", completion: nativeErr, want: nativeErr},
	} {
		t.Run(tt.name, func(t *testing.T) {
			backend, defaults := newTestDarwinBackend()
			var calls []string
			backend.setDefault = func(_ context.Context, ext string, complete func(error)) {
				calls = append(calls, ext)
				if ext == "txt" {
					defaults[ext] = backend.bundleID
					complete(nil)
					return
				}
				complete(tt.completion)
			}
			var progress [][2]int
			defaulter := newTestDarwinDefaulter(backend)
			_, err := defaulter.MakeDefault(t.Context(), nil, func(done, total int) {
				progress = append(progress, [2]int{done, total})
			})
			if !errors.Is(err, tt.want) {
				t.Fatalf("makeDefault error = %v; want %v", err, tt.want)
			}
			if !strings.Contains(err.Error(), ".dynunset (dyn.unassigned)") {
				t.Errorf("error missing extension or UTI: %v", err)
			}
			if want := []string{"txt", "dynunset"}; !slices.Equal(calls, want) {
				t.Errorf("setter calls = %v; want %v", calls, want)
			}
			if want := [][2]int{{1, 3}}; !slices.Equal(progress, want) {
				t.Errorf("progress = %v; want %v", progress, want)
			}
		})
	}
}

func TestDarwinDefaultStopsOnCancellationAndWaitsBeforeNextOperation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend, defaults := newTestDarwinBackend()
		requests := make(chan darwinTestRequest, 10)
		backend.setDefault = func(_ context.Context, ext string, complete func(error)) {
			requests <- darwinTestRequest{ext: ext, complete: complete}
		}
		firstCtx, cancel := context.WithCancel(t.Context())
		defer cancel()
		firstDone := make(chan error, 1)
		go func() {
			_, err := backend.makeDefault(firstCtx, nil)
			firstDone <- err
		}()
		first := nextDarwinTestRequest(t, requests, "txt")
		cancel()
		if err := <-firstDone; !errors.Is(err, context.Canceled) {
			t.Fatalf("first operation error = %v; want context.Canceled", err)
		}
		if _, err := backend.makeDefault(firstCtx, nil); !errors.Is(err, context.Canceled) {
			t.Fatalf("already canceled operation error = %v; want context.Canceled", err)
		}

		next := *backend
		next.cfg.Associations = []Association{{Name: "Source", Ext: []string{"txt", "go"}}}
		nextDone := make(chan error, 1)
		go func() {
			_, err := next.makeDefault(t.Context(), nil)
			nextDone <- err
		}()
		synctest.Wait()
		if len(requests) != 0 {
			t.Fatal("a request started while canceled operation's request was still active")
		}

		defaults["txt"] = backend.bundleID
		first.complete(nil)
		second := nextDarwinTestRequest(t, requests, "go")
		defaults["go"] = backend.bundleID
		second.complete(nil)
		if err := <-nextDone; err != nil {
			t.Fatal(err)
		}
		if len(requests) != 0 {
			t.Fatal("unexpected extra request")
		}
	})
}

func TestDarwinDefaultSkipsAlreadyDefaultTypes(t *testing.T) {
	backend, defaults := newTestDarwinBackend()
	for _, ext := range backend.cfg.Extensions() {
		defaults[ext] = backend.bundleID
	}
	backend.setDefault = func(_ context.Context, ext string, _ func(error)) {
		t.Fatalf("unexpected setter call for %q", ext)
	}
	outcome, err := backend.makeDefault(t.Context(), func(done, total int) {
		t.Fatalf("unexpected progress %d/%d", done, total)
	})
	if outcome != OutcomeApplied || err != nil {
		t.Fatalf("makeDefault = %v, %v; want OutcomeApplied, nil", outcome, err)
	}
}

func TestDarwinDefaultIgnoresCompletionAfterCancellation(t *testing.T) {
	backend, _ := newTestDarwinBackend()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	backend.setDefault = func(_ context.Context, ext string, complete func(error)) {
		if ext != "txt" {
			t.Errorf("setter called for %q; want txt", ext)
		}
		backend.readType = func(ext string) (darwinContentType, error) {
			t.Errorf("unexpected readback for %q after cancellation", ext)
			return darwinContentType{}, nil
		}
		cancel()
		complete(nil)
	}
	_, err := backend.makeDefault(ctx, func(done, total int) {
		t.Errorf("unexpected progress %d/%d after cancellation", done, total)
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("makeDefault error = %v; want context.Canceled", err)
	}
}

func TestDarwinDefaultRejectsInvalidExtensions(t *testing.T) {
	for _, ext := range []string{"", "md\x00txt", "\xff"} {
		if _, err := darwinTypeForExtension(ext); err == nil {
			t.Errorf("content type for %q: want an error", ext)
		}
	}
}

func TestDarwinDefaultNSError(t *testing.T) {
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	if err := darwinNSError(0); err != nil {
		t.Fatalf("darwinNSError(0) = %v; want nil", err)
	}

	defer darwinAutoreleasePool()()
	const description = "test native error description"
	info := objc.ID(objc.GetClass("NSDictionary")).Send(objc.RegisterName("dictionaryWithObject:forKey:"),
		darwinNSString(description), darwinNSString("NSLocalizedDescription"))
	for _, tt := range []struct {
		domain   string
		code     int
		declined bool
	}{
		{domain: "NSCocoaErrorDomain", code: 3072, declined: true},
		{domain: "NSCocoaErrorDomain", code: 3073},
		{domain: "NSOSStatusErrorDomain", code: 3072},
		{domain: "NSOSStatusErrorDomain", code: -10814},
	} {
		native := objc.ID(objc.GetClass("NSError")).Send(objc.RegisterName("errorWithDomain:code:userInfo:"),
			darwinNSString(tt.domain), tt.code, info)
		err := darwinNSError(native)
		if err == nil || errors.Is(err, ErrDeclined) != tt.declined {
			t.Fatalf("darwinNSError(%s %d) = %v; want non-nil error, declined = %t", tt.domain, tt.code, err, tt.declined)
		}
		for _, part := range []string{tt.domain, fmt.Sprint(tt.code), description} {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("error %q does not contain %q", err, part)
			}
		}
	}
}

type darwinTestRequest struct {
	ext      string
	complete func(error)
}

func nextDarwinTestRequest(t *testing.T, requests <-chan darwinTestRequest, ext string) darwinTestRequest {
	t.Helper()
	request := <-requests
	if request.ext != ext {
		t.Fatalf("setter called for %q; want %q", request.ext, ext)
	}
	return request
}

func newTestDarwinDefaulter(backend *darwinDefaultBackend) *Defaulter {
	d := NewDefaulter(backend.cfg)
	d.open = func(_ context.Context, cfg Config) (defaultBackend, error) {
		b := *backend
		b.cfg = cfg
		return &b, nil
	}
	return d
}

func newTestDarwinBackend() (*darwinDefaultBackend, map[string]string) {
	const bundleID = "com.huncrow.app.test"
	kinds := map[string]darwinContentType{
		"md":       {identifier: "net.daringfireball.markdown"},
		"markdown": {identifier: "net.daringfireball.Markdown"},
		"wav":      {identifier: "public.waveform-audio", audiovisual: true},
		"ts":       {identifier: "public.mpeg-2-transport-stream", audiovisual: true},
		"dynset":   {identifier: "dyn.assigned"},
		"dynunset": {identifier: "dyn.unassigned"},
		"dynalias": {identifier: "dyn.Unassigned"},
		"go":       {identifier: "com.huncrow.type.go"},
		"txt":      {identifier: "public.plain-text"},
	}
	defaults := map[string]string{
		"md":       strings.ToUpper(bundleID),
		"markdown": bundleID,
		"dynset":   bundleID,
		"txt":      "com.example.editor",
	}
	return &darwinDefaultBackend{
		cfg: Config{Associations: []Association{
			{Name: "Markdown", Ext: []string{"md", "markdown", "txt"}},
			{Name: "Media", Ext: []string{"wav", "ts"}},
			{Name: "Data", Ext: []string{"dynset", "dynunset", "dynalias"}},
			{Name: "Go", Ext: []string{"go"}},
			{Name: "Plain text", Ext: []string{"txt"}},
		}},
		bundleID:    bundleID,
		requestSlot: make(chan struct{}, 1),
		readType: func(ext string) (darwinContentType, error) {
			kind, ok := kinds[ext]
			if !ok {
				return darwinContentType{}, fmt.Errorf("unexpected extension %q", ext)
			}
			kind.defaultBundleID = defaults[ext]
			return kind, nil
		},
	}, defaults
}

func TestDarwinDefaultWaitsForLaunchServicesToReportTheChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend, defaults := newTestDarwinBackend()
		readType := backend.readType
		reads := 0
		backend.readType = func(ext string) (darwinContentType, error) {
			if ext == "go" {
				reads++
				if reads == 3 { // pending scan, then two stale reads after completion
					defaults[ext] = backend.bundleID
				}
			}
			return readType(ext)
		}
		backend.setDefault = func(_ context.Context, ext string, complete func(error)) {
			if ext != "go" {
				defaults[ext] = backend.bundleID
			}
			complete(nil)
		}
		if _, err := newTestDarwinDefaulter(backend).MakeDefault(t.Context(), []string{"Go"}, nil); err != nil {
			t.Fatalf("MakeDefault = %v; want the late change to count", err)
		}
	})
}

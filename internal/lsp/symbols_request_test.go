package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

const symbolRequestMethod = "textDocument/documentSymbol"

func verifyDocumentSymbolWire(t *testing.T, transcript, path string) {
	t.Helper()
	initialize := matchingEvents(t, transcript, "initialize")
	if len(initialize) != 1 {
		t.Fatalf("initialize requests = %d, want 1", len(initialize))
	}
	params := decodeParams[struct {
		Capabilities struct {
			TextDocument struct {
				DocumentSymbol struct {
					HierarchicalDocumentSymbolSupport bool
					SymbolKind                        struct{ ValueSet []int }
				}
			}
		}
	}](t, initialize[0])
	capability := params.Capabilities.TextDocument.DocumentSymbol
	wantKinds := make([]int, 26)
	for i := range wantKinds {
		wantKinds[i] = i + 1
	}
	if !capability.HierarchicalDocumentSymbolSupport || !slices.Equal(capability.SymbolKind.ValueSet, wantKinds) {
		t.Fatalf("documentSymbol capability = %+v, want hierarchy and kinds 1..26", capability)
	}
	requests := matchingEvents(t, transcript, symbolRequestMethod)
	if len(requests) != 1 {
		t.Fatalf("documentSymbol requests = %d, want 1", len(requests))
	}
	request := decodeParams[map[string]json.RawMessage](t, requests[0])
	var doc struct{ URI string }
	if err := json.Unmarshal(request["textDocument"], &doc); err != nil {
		t.Fatal(err)
	}
	if len(request) != 1 || doc.URI != fileURI(path) {
		t.Fatalf("documentSymbol params = %s, want only textDocument.uri %q", requests[0].Params, fileURI(path))
	}
}

func TestManagerDocumentSymbolsCapability(t *testing.T) {
	tests := []struct {
		name      string
		caps      json.RawMessage
		supported bool
	}{
		{"missing", json.RawMessage(`{}`), false},
		{"disabled", json.RawMessage(`{"documentSymbolProvider":false}`), false},
		{"options", json.RawMessage(`{"documentSymbolProvider":{"label":"Outline"}}`), true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "main.go")
			const text = "package main"
			m, transcript := fakeManager(t, root, fakeConfig{Capabilities: tc.caps})
			m.Open(path, "go", 1, text)
			managerReady(t, m)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			symbols, snapshot, err := m.DocumentSymbols(ctx, path)
			wantCount := 0
			if tc.supported {
				wantCount = 1
				if err != nil || symbols != nil || snapshot != text {
					t.Errorf("null response = %+v, %q, %v, want nil, %q, nil", symbols, snapshot, err, text)
				}
			} else if !errors.Is(err, ErrUnsupported) {
				t.Errorf("DocumentSymbols error = %v, want ErrUnsupported", err)
			}
			// A later response confirms the server has consumed preceding requests.
			if _, err := m.Hover(ctx, path, 0); err != nil {
				t.Fatal(err)
			}
			if count := len(matchingEvents(t, transcript, symbolRequestMethod)); count != wantCount {
				t.Errorf("documentSymbol requests = %d, want %d", count, wantCount)
			}
		})
	}
}

type documentSymbolsResult struct {
	symbols []DocumentSymbol
	text    string
	err     error
}

func requestDocumentSymbols(ctx context.Context, m *Manager, path string) <-chan documentSymbolsResult {
	result := make(chan documentSymbolsResult, 1)
	go func() {
		symbols, text, err := m.DocumentSymbols(ctx, path)
		result <- documentSymbolsResult{symbols, text, err}
	}()
	return result
}

func receiveDocumentSymbols(t *testing.T, ctx context.Context, result <-chan documentSymbolsResult) documentSymbolsResult {
	t.Helper()
	select {
	case got := <-result:
		return got
	case <-ctx.Done():
		t.Fatalf("waiting for documentSymbol response: %v", ctx.Err())
		return documentSymbolsResult{}
	}
}

type symbolWaitContext struct {
	context.Context
	onWait func()
}

func (c symbolWaitContext) Done() <-chan struct{} {
	c.onWait()
	return c.Context.Done()
}

func TestManagerDocumentSymbolsWaitsForInitialize(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	gate := filepath.Join(root, "initialize-gate")
	m, transcript := fakeManager(t, root, fakeConfig{
		Gate:         gate,
		Capabilities: json.RawMessage(`{"documentSymbolProvider":true,"textDocumentSync":2}`),
	})
	defer testFile(t, gate)
	const text = "starting"
	m.Open(path, "go", 1, text)
	waitFor(t, 5*time.Second, "initialize request", func() bool {
		return len(matchingEvents(t, transcript, "initialize")) == 1
	})
	if state := m.Status()[0].State; state != Starting {
		t.Fatalf("server = %v, want Starting", state)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	waiting := make(chan struct{})
	// Observe the query selecting on context cancellation while initialization is blocked.
	queryCtx := symbolWaitContext{ctx, sync.OnceFunc(func() { close(waiting) })}
	result := requestDocumentSymbols(queryCtx, m, path)
	select {
	case <-waiting:
	case got := <-result:
		t.Fatalf("query completed during initialization: %+v", got)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	testFile(t, gate)
	if got := receiveDocumentSymbols(t, ctx, result); got.err != nil || got.text != text {
		t.Fatalf("query after initialization = %+v, want snapshot %q", got, text)
	}
}

func TestManagerDocumentSymbolsUsesRequestSnapshot(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	gate := filepath.Join(root, "symbols-gate")
	m, transcript := fakeManager(t, root, fakeConfig{
		Capabilities:        json.RawMessage(`{"documentSymbolProvider":true,"textDocumentSync":2}`),
		DocumentSymbols:     encodeSymbolFixture(t, []symbolFixture{symbolOnFirstLine("😀", 1, 3)}),
		DocumentSymbolsGate: gate,
	})
	defer testFile(t, gate)
	const previous = "a😀z"
	m.Open(path, "go", 1, previous)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result := requestDocumentSymbols(ctx, m, path)
	waitForSymbolRequest(t, transcript)
	m.Change(path, 2, nil, "abc")
	testFile(t, gate)
	got := receiveDocumentSymbols(t, ctx, result)
	if got.err != nil || got.text != previous || len(got.symbols) != 1 {
		t.Fatalf("query = %+v, want one symbol and snapshot %q", got, previous)
	}
	span := Range{1, 5}
	if got.symbols[0].Range != span || got.symbols[0].Selection != span {
		t.Errorf("symbol = %+v, want range and selection %+v in the request snapshot", got.symbols[0], span)
	}
	if _, err := m.Hover(ctx, path, 0); err != nil {
		t.Fatal(err)
	}
	verifySymbolChangeOrder(t, transcript)
}

func verifySymbolChangeOrder(t *testing.T, transcript string) {
	t.Helper()
	var methods []string
	for _, event := range events(t, transcript) {
		switch event.Method {
		case symbolRequestMethod:
			methods = append(methods, event.Method)
		case "textDocument/didChange":
			methods = append(methods, event.Method)
			change := decodeParams[changeParams](t, event)
			if change.TextDocument.Version != 2 || len(change.ContentChanges) != 1 || change.ContentChanges[0].Text != "abc" {
				t.Errorf("didChange = %+v, want version 2 and text abc", change)
			}
		}
	}
	if want := []string{symbolRequestMethod, "textDocument/didChange"}; !slices.Equal(methods, want) {
		t.Errorf("request and change order = %v, want %v", methods, want)
	}
}

func TestManagerDocumentSymbolsCancelsInFlight(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	gate := filepath.Join(root, "symbols-gate")
	m, transcript := fakeManager(t, root, fakeConfig{
		Capabilities:        json.RawMessage(`{"documentSymbolProvider":true}`),
		DocumentSymbolsGate: gate,
	})
	defer testFile(t, gate)
	m.Open(path, "go", 1, "package main")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()
	result := requestDocumentSymbols(queryCtx, m, path)
	waitForSymbolRequest(t, transcript)
	cancelQuery()
	if got := receiveDocumentSymbols(t, ctx, result); !errors.Is(got.err, context.Canceled) {
		t.Fatalf("canceled query = %+v, want context.Canceled", got)
	}
}

func waitForSymbolRequest(t *testing.T, transcript string) {
	t.Helper()
	waitFor(t, 5*time.Second, "documentSymbol request", func() bool {
		return len(matchingEvents(t, transcript, symbolRequestMethod)) == 1
	})
}

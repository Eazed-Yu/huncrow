package lsp

// Severity is the protocol diagnostic severity (1 error, 2 warning,
// 3 information, 4 hint).
type Severity int

// Range is a half-open range of UTF-8 byte offsets in a document.
type Range struct{ Start, End int }

type Diagnostic struct {
	Range                 Range
	Severity              Severity
	Message, Source, Code string
}

// Edit describes a replacement whose range refers to the pre-change text.
type Edit struct {
	Range Range
	Text  string
}

type CompletionItem struct {
	Label, Detail, Documentation string
	Kind                         int
	InsertText                   string
	Snippet                      bool
	Replace                      *Range
	SortText, FilterText         string
}

type HoverResult struct {
	Contents string
	Markdown bool
	Range    *Range
}

type Location struct {
	Path  string
	Range Range
}

// State is a language server's current lifecycle state.
type State int

const (
	Missing State = iota
	Starting
	Ready
	Crashed
	Stopped
)

type ServerStatus struct {
	Name        string
	Languages   []string
	State       State
	Version     string
	Err         string
	Stderr      string // Captured stderr tail for a crashed process.
	InstallHint string
	Restarts    int
}

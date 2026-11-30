package app

import (
	"path/filepath"
	"testing"
)

func TestNavHistoryBackForward(t *testing.T) {
	var h navHistory
	a := navEntry{Path: "/p/a.go", Line: 1}
	b := navEntry{Path: "/p/b.go", Line: 2}
	c := navEntry{Path: "/p/c.go", Line: 3}
	h.Visit(a) // a -> b
	h.Visit(b) // b -> c
	got, ok := h.Back(c)
	if !ok || got != b {
		t.Fatalf("Back = %v, %v; want %v", got, ok, b)
	}
	got, ok = h.Back(b)
	if !ok || got != a {
		t.Fatalf("Back = %v, %v; want %v", got, ok, a)
	}
	if _, ok := h.Back(a); ok {
		t.Fatal("Back past the first place")
	}
	got, ok = h.Forward(a)
	if !ok || got != b {
		t.Fatalf("Forward = %v, %v; want %v", got, ok, b)
	}
	h.Visit(b) // b -> elsewhere clears Forward
	if h.CanForward() {
		t.Fatal("Visit kept the forward places")
	}
}

func TestNavHistoryVisitSkipsRepeatsAndEmpty(t *testing.T) {
	var h navHistory
	a := navEntry{Path: "/p/a.go"}
	h.Visit(navEntry{})
	h.Visit(a)
	h.Visit(a)
	if len(h.back) != 1 {
		t.Fatalf("back = %v, want one place", h.back)
	}
}

func TestNavHistoryLimit(t *testing.T) {
	var h navHistory
	for i := range navLimit + 10 {
		h.Visit(navEntry{Path: "/p/f.go", Line: i})
	}
	if len(h.back) != navLimit {
		t.Fatalf("len(back) = %d, want %d", len(h.back), navLimit)
	}
	if h.back[0].Line != 10 {
		t.Fatalf("oldest kept = %d, want 10", h.back[0].Line)
	}
}

func TestNavHistoryMoved(t *testing.T) {
	var h navHistory
	dir := filepath.FromSlash("/p/dir")
	h.Visit(navEntry{Path: filepath.Join(dir, "a.go")})
	h.Visit(navEntry{Path: filepath.FromSlash("/p/dirt/b.go")})
	h.Moved(dir, filepath.FromSlash("/p/new"))
	if want := filepath.FromSlash("/p/new/a.go"); h.back[0].Path != want {
		t.Fatalf("moved path = %q, want %q", h.back[0].Path, want)
	}
	if want := filepath.FromSlash("/p/dirt/b.go"); h.back[1].Path != want {
		t.Fatalf("sibling with a common prefix moved to %q", h.back[1].Path)
	}
}

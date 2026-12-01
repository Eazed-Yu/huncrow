package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func TestRecentOrderingAndDeduplication(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	parent := t.TempDir()
	first, second := filepath.Join(parent, "First"), filepath.Join(parent, "Second")
	for _, path := range []string{first, second} {
		if err := AddRecent(dir, path); err != nil {
			t.Fatal(err)
		}
	}
	entries := Recent(dir)
	if len(entries) != 2 || entries[0].Path != second || entries[1].Path != first {
		t.Fatalf("Recent() = %+v, want second then first", entries)
	}
	opened := entries[1].Opened
	if opened.IsZero() {
		t.Fatal("the initial opening time is empty")
	}
	reopened := first
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		reopened = filepath.Join(parent, "FIRST")
	}
	sep := string(os.PathSeparator)
	dirtyPath := filepath.Dir(reopened) + sep + "unused" + sep + ".." + sep + filepath.Base(reopened)
	if err := AddRecent(dir, dirtyPath); err != nil {
		t.Fatal(err)
	}
	entries = Recent(dir)
	if len(entries) != 2 || entries[0].Path != reopened || entries[1].Path != second {
		t.Fatalf("Recent() = %+v, want deduplicated first then second", entries)
	}
	if entries[0].Opened.Before(opened) {
		t.Fatalf("reopened time %v precedes original %v", entries[0].Opened, opened)
	}
}

func TestRecentLimit(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	const opens = 22
	for i := range opens {
		if err := AddRecent(dir, filepath.Join(parent, fmt.Sprintf("root-%02d", i))); err != nil {
			t.Fatal(err)
		}
	}
	entries := Recent(dir)
	if len(entries) != 20 {
		t.Fatalf("len(Recent()) = %d, want 20", len(entries))
	}
	for i, entry := range entries {
		want := filepath.Join(parent, fmt.Sprintf("root-%02d", opens-1-i))
		if entry.Path != want {
			t.Errorf("Recent()[%d].Path = %q, want %q", i, entry.Path, want)
		}
	}
}

func TestRecentMissing(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	workspace := filepath.Join(parent, "workspace")
	file := filepath.Join(parent, "file")
	writeSessionFixture(t, file, "no child directory")
	missing := filepath.Join(file, "workspace")
	for _, root := range []string{missing, workspace} {
		if err := AddRecent(dir, root); err != nil {
			t.Fatal(err)
		}
	}
	entries := Recent(dir)
	if len(entries) != 2 || !entries[0].Missing || !entries[1].Missing {
		t.Fatalf("Recent() = %+v, want both unavailable paths retained and marked missing", entries)
	}
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	entries = Recent(dir)
	if len(entries) != 2 || entries[0].Missing || !entries[1].Missing {
		t.Fatalf("Recent() after directory creation = %+v, want missing flag refreshed", entries)
	}
	if err := os.Remove(workspace); err != nil {
		t.Fatal(err)
	}
	entries = Recent(dir)
	if len(entries) != 2 || !entries[0].Missing {
		t.Fatalf("Recent() after directory deletion = %+v, want missing flag refreshed", entries)
	}
}

func TestRecentCorrupt(t *testing.T) {
	for _, source := range []string{`[{"path":`, `[null]`, `[{}]`} {
		t.Run(source, func(t *testing.T) {
			dir, root := t.TempDir(), t.TempDir()
			path := filepath.Join(dir, "recent.json")
			writeSessionFixture(t, path, source)
			if entries := Recent(dir); len(entries) != 0 {
				t.Fatalf("Recent() = %+v, want empty list for corrupt JSON", entries)
			}
			if err := AddRecent(dir, root); err == nil {
				t.Fatal("AddRecent() overwrote an invalid list without returning an error")
			}
			if count, err := MergeRecent(dir, []RecentEntry{{Path: root}}); count != 0 || err == nil {
				t.Fatalf("MergeRecent() = %d, %v, want 0 and an error for an invalid list", count, err)
			}
			if err := RemoveRecent(dir, root); err == nil {
				t.Fatal("RemoveRecent() did not report the invalid list")
			}
			if got, err := os.ReadFile(path); string(got) != source || err != nil {
				t.Fatalf("recent.json after failed mutations = %q, %v, want original content", got, err)
			}
			if err := ClearRecent(dir); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("corrupt recent.json still present or inaccessible: %v", err)
			}
		})
	}
}

func TestRecentRemoveAndClear(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	keep, remove := filepath.Join(parent, "keep"), filepath.Join(parent, "remove")
	if entries := Recent(dir); len(entries) != 0 {
		t.Fatalf("Recent() before first write = %+v, want empty", entries)
	}
	if err := RemoveRecent(dir, remove); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{keep, remove} {
		if err := AddRecent(dir, path); err != nil {
			t.Fatal(err)
		}
	}
	alias := remove + string(os.PathSeparator) + "."
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		alias = filepath.Join(parent, strings.ToUpper(filepath.Base(remove))) + string(os.PathSeparator) + "."
	}
	if err := RemoveRecent(dir, alias); err != nil {
		t.Fatal(err)
	}
	if entries := Recent(dir); len(entries) != 1 || entries[0].Path != keep {
		t.Fatalf("Recent() after removal = %+v, want only %q", entries, keep)
	}
	for range 2 {
		if err := ClearRecent(dir); err != nil {
			t.Fatal(err)
		}
	}
	if entries := Recent(dir); len(entries) != 0 {
		t.Fatalf("Recent() after clear = %+v, want empty", entries)
	}
}

func TestRecentConcurrentAdd(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	const opens = 8
	var calls sync.WaitGroup
	for i := range opens {
		calls.Go(func() {
			root := filepath.Join(parent, fmt.Sprintf("root-%d", i))
			if err := AddRecent(dir, root); err != nil {
				t.Errorf("AddRecent(%q): %v", root, err)
			}
		})
	}
	calls.Wait()
	if entries := Recent(dir); len(entries) != opens {
		t.Fatalf("recent workspace counts after concurrent additions = %d, want %d", len(entries), opens)
	}
}

func TestFolderClosedUntilWorkspaceOpens(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if FolderClosed(dir) {
		t.Fatal("FolderClosed() = true before any close")
	}
	if err := MarkFolderClosed(dir); err != nil {
		t.Fatal(err)
	}
	if !FolderClosed(dir) {
		t.Fatal("FolderClosed() = false after MarkFolderClosed")
	}
	if err := AddRecent(dir, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if FolderClosed(dir) {
		t.Fatal("FolderClosed() = true after a workspace opened")
	}
}

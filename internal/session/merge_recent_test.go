package session

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMergeRecentKeepsNewestOpening(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	t.Chdir(parent)
	base := time.Unix(1_700_000_000, 0).UTC()
	existing := filepath.Join(parent, "Existing")
	if err := writeJSON(recentFilePath(dir), []RecentEntry{{Path: existing, Opened: base}}); err != nil {
		t.Fatal(err)
	}
	alias := "Existing"
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		alias = strings.ToUpper(alias)
	}
	entries := []RecentEntry{
		{Path: filepath.Join(parent, "new"), Opened: base.Add(-time.Hour)},
		{Path: alias, Opened: base.Add(time.Hour)},
		{Path: "new", Opened: base.Add(2 * time.Hour)},
	}
	before := slices.Clone(entries)
	if count, err := MergeRecent(dir, entries); count != 1 || err != nil {
		t.Fatalf("MergeRecent() = %d, %v, want 1, nil", count, err)
	}
	if !slices.Equal(entries, before) {
		t.Fatalf("MergeRecent() changed inputs from %+v to %+v", before, entries)
	}
	want := []RecentEntry{
		{Path: filepath.Join(parent, "new"), Opened: base.Add(2 * time.Hour), Missing: true},
		{Path: filepath.Join(parent, alias), Opened: base.Add(time.Hour), Missing: true},
	}
	if recent := Recent(dir); !slices.Equal(recent, want) {
		t.Fatalf("Recent() = %+v, want %+v", recent, want)
	}
	if count, err := MergeRecent(dir, []RecentEntry{{Path: existing, Opened: base}}); count != 0 || err != nil {
		t.Fatalf("MergeRecent() with an older entry = %d, %v, want 0, nil", count, err)
	}
	if recent := Recent(dir); !slices.Equal(recent, want) {
		t.Fatalf("Recent() after merging an older entry = %+v, want %+v", recent, want)
	}
}

func TestMergeRecentCountsOnlyRetainedNewPaths(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	base := time.Unix(1_700_000_000, 0).UTC()
	var existing []RecentEntry
	for i := range RecentLimit {
		existing = append(existing, RecentEntry{
			Path: filepath.Join(parent, fmt.Sprintf("root-%d", i)), Opened: base.Add(time.Duration(i) * time.Second),
		})
	}
	if err := writeJSON(recentFilePath(dir), existing); err != nil {
		t.Fatal(err)
	}
	newest := RecentEntry{Path: filepath.Join(parent, "newest"), Opened: base.Add(time.Minute)}
	oldest := RecentEntry{Path: filepath.Join(parent, "oldest"), Opened: base.Add(-time.Minute)}
	if count, err := MergeRecent(dir, []RecentEntry{oldest, newest}); count != 1 || err != nil {
		t.Fatalf("MergeRecent() = %d, %v, want 1, nil", count, err)
	}
	recent := Recent(dir)
	if len(recent) != RecentLimit || recent[0].Path != newest.Path {
		t.Fatalf("Recent() = %+v, want %d entries beginning with %q", recent, RecentLimit, newest.Path)
	}
	for i, entry := range recent[1:] {
		if want := existing[RecentLimit-1-i]; entry.Path != want.Path || !entry.Opened.Equal(want.Opened) {
			t.Errorf("Recent()[%d] = %+v, want %+v", i+1, entry, want)
		}
	}
}

func TestMergeRecentConcurrentWithAdd(t *testing.T) {
	dir, parent := t.TempDir(), t.TempDir()
	const callsPerOperation = 5
	base := time.Unix(1_700_000_000, 0).UTC()
	var calls sync.WaitGroup
	for i := range callsPerOperation {
		calls.Go(func() {
			root := filepath.Join(parent, fmt.Sprintf("open-%d", i))
			if err := AddRecent(dir, root); err != nil {
				t.Errorf("AddRecent(%q): %v", root, err)
			}
		})
		calls.Go(func() {
			root := filepath.Join(parent, fmt.Sprintf("import-%d", i))
			if count, err := MergeRecent(dir, []RecentEntry{{Path: root, Opened: base}}); count != 1 || err != nil {
				t.Errorf("MergeRecent(%q) = %d, %v, want 1, nil", root, count, err)
			}
		})
	}
	calls.Wait()
	if entries := Recent(dir); len(entries) != 2*callsPerOperation {
		t.Fatalf("Recent() returned %d paths, want %d", len(entries), 2*callsPerOperation)
	}
}

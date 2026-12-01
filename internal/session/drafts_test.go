package session

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/document"
)

func TestDraftsPersistDeletedOriginalIndependentlyOfLayout(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "lost.txt")
	if err := os.WriteFile(path, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	stamp, err := document.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := DraftSnapshot{Sequence: 1, Drafts: []Draft{{
		Path: path, Text: "未保存\n", Encoding: document.UTF16LE, EOL: document.CRLF,
		Stamp: stamp, SavedEncoding: document.UTF8, SavedEOL: document.LF,
	}}}
	if err := SaveDrafts(dir, root, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, State{Root: root, Tabs: []Tab{{Path: path}}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if state, err := Load(dir, root); err != nil || len(state.Tabs) != 0 {
		t.Fatalf("layout tabs = %v, %v", state.Tabs, err)
	}
	if err := Delete(dir, root); err != nil {
		t.Fatal(err)
	}
	wantDrafts(t, dir, root, snapshot)
	wantDrafts(t, dir, t.TempDir(), DraftSnapshot{})
	if runtime.GOOS != "windows" {
		file, err := draftFilePath(dir, root)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{file, filepath.Dir(file)} {
			info, err := os.Stat(name)
			if err != nil || info.Mode().Perm()&0o077 != 0 {
				t.Fatalf("%s is not private: %v, %v", name, info, err)
			}
		}
	}
}

func TestDraftsRenameFailedSaveAndExplicitDiscard(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	old := DraftSnapshot{Sequence: 1, Drafts: []Draft{{Path: filepath.Join(root, "old"), Text: "dirty"}}}
	if err := SaveDrafts(dir, root, old); err != nil {
		t.Fatal(err)
	}
	renamed := DraftSnapshot{Sequence: 2, Drafts: []Draft{{Path: filepath.Join(root, "new"), Text: "dirty"}}}
	invalid := renamed.Drafts[0]
	invalid.Stamp.ModTime = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := SaveDrafts(dir, root, DraftSnapshot{Sequence: 2, Drafts: []Draft{invalid}}); err == nil {
		t.Fatal("invalid snapshot was written")
	}
	wantDrafts(t, dir, root, old)
	if err := SaveDrafts(dir, root, renamed); err != nil {
		t.Fatal(err)
	}
	wantDrafts(t, dir, root, renamed)
	cleared := DraftSnapshot{Sequence: 3}
	if err := SaveDrafts(dir, root, cleared); err != nil {
		t.Fatal(err)
	}
	for _, stale := range []DraftSnapshot{old, renamed, {Sequence: 3, Drafts: old.Drafts}} {
		if err := SaveDrafts(dir, root, stale); !errors.Is(err, ErrStaleDrafts) {
			t.Fatalf("stale snapshot %d: %v", stale.Sequence, err)
		}
	}
	wantDrafts(t, dir, root, cleared)
}

func TestDraftsRejectCorruptSnapshotWithoutReplacingIt(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	path, err := draftFilePath(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const corrupt = `{"version":1}`
	if err := os.WriteFile(path, []byte(corrupt), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDrafts(dir, root); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("load corrupt: %v", err)
	}
	if err := SaveDrafts(dir, root, DraftSnapshot{Sequence: 1}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("save corrupt: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != corrupt {
		t.Fatalf("corrupt snapshot changed: %s, %v", data, err)
	}
}

func wantDrafts(t *testing.T, dir, root string, want DraftSnapshot) {
	t.Helper()
	got, err := LoadDrafts(dir, root)
	if err != nil || got.Sequence != want.Sequence || len(got.Drafts) != len(want.Drafts) {
		t.Fatalf("loaded drafts = %+v, %v, want %+v", got, err, want)
	}
	for i, draft := range got.Drafts {
		draft.Stamp.ModTime = draft.Stamp.ModTime.UTC()
		expected := want.Drafts[i]
		expected.Stamp.ModTime = expected.Stamp.ModTime.UTC()
		if !reflect.DeepEqual(draft, expected) {
			t.Fatalf("loaded draft = %+v, want %+v", draft, expected)
		}
	}
}

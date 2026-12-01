//go:build darwin || linux || windows

package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestDraftOwnerAcrossProcesses(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "document.txt")
	first := DraftSnapshot{Sequence: 1, Drafts: []Draft{{Path: path, Text: "first editor"}}}
	owner, err := ClaimDrafts(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := owner.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := SaveDrafts(dir, root, DraftSnapshot{Sequence: 2}); !errors.Is(err, ErrDraftsInUse) {
		t.Fatalf("same-process competing write: %v", err)
	}
	out, err := runDraftOwnerHelper(t, dir, root)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("expected second process to be excluded, got %v: %s", err, out)
	}
	wantDrafts(t, dir, root, first)
	for _, scope := range [][2]string{{dir, t.TempDir()}, {t.TempDir(), root}} {
		if out, err := runDraftOwnerHelper(t, scope[0], scope[1]); err != nil {
			t.Fatalf("independent workspace or user data is blocked: %v: %s", err, out)
		}
	}
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	if out, err := runDraftOwnerHelper(t, dir, root); err != nil {
		t.Fatalf("next owner after close: %v: %s", err, out)
	}
	wantDrafts(t, dir, root, DraftSnapshot{Sequence: 2, Drafts: []Draft{{Path: path, Text: "second editor"}}})
}

func TestDraftOwnerFlushRejectsOutOfOrderSnapshots(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	owner, err := ClaimDrafts(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := owner.Close(); err != nil {
			t.Error(err)
		}
	})
	first := DraftSnapshot{Sequence: 1}
	if err := owner.Save(first); err != nil {
		t.Fatal(err)
	}
	if err := owner.Flush(first); err != nil {
		t.Fatalf("flush while the same sequence's UI acknowledgement is pending: %v", err)
	}
	latest := DraftSnapshot{Sequence: 3, Drafts: []Draft{{Path: filepath.Join(root, "file"), Text: "latest"}}}
	if err := owner.Flush(latest); err != nil {
		t.Fatal(err)
	}
	if err := owner.Save(DraftSnapshot{Sequence: 2}); !errors.Is(err, ErrStaleDrafts) {
		t.Fatalf("delayed write after flush = %v", err)
	}
	wantDrafts(t, dir, root, latest)
}

func runDraftOwnerHelper(t *testing.T, dir, root string) ([]byte, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestDraftOwnerProcessHelper$")
	cmd.Env = append(os.Environ(), "HUNCROW_TEST_DRAFT_STATE="+dir, "HUNCROW_TEST_DRAFT_ROOT="+root, "GORACE=atexit_sleep_ms=0")
	return cmd.CombinedOutput()
}

func TestDraftOwnerProcessHelper(t *testing.T) {
	dir, root := os.Getenv("HUNCROW_TEST_DRAFT_STATE"), os.Getenv("HUNCROW_TEST_DRAFT_ROOT")
	if dir == "" || root == "" {
		return
	}
	err := SaveDrafts(dir, root, DraftSnapshot{
		Sequence: 2, Drafts: []Draft{{Path: filepath.Join(root, "document.txt"), Text: "second editor"}},
	})
	if errors.Is(err, ErrDraftsInUse) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

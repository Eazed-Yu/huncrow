package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestSaverDebouncesUpdates(t *testing.T) {
	for _, test := range []struct {
		name  string
		delay time.Duration
		want  time.Duration
	}{
		{name: "short", delay: 5 * time.Millisecond, want: 5 * time.Millisecond},
		{name: "default", want: time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dir, root := t.TempDir(), t.TempDir()
				path := saverStatePath(t, dir, root)
				saver := NewSaver(dir, test.delay)

				saver.Update(State{Root: root, SearchQuery: "first"})
				time.Sleep(test.want / 3)
				saver.Update(State{Root: root, SearchQuery: "second"})
				time.Sleep(test.want / 3)
				saver.Update(State{Root: root, SearchQuery: "latest"})
				time.Sleep(test.want - time.Nanosecond)
				synctest.Wait()
				assertSaverFileMissing(t, path)

				time.Sleep(time.Nanosecond)
				synctest.Wait()
				if got := loadSaverState(t, dir, root).SearchQuery; got != "latest" {
					t.Fatalf("saved query = %q, want latest", got)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				time.Sleep(3 * test.want)
				synctest.Wait()
				assertSaverFileMissing(t, path)
			})
		})
	}
}

func TestSaverRejectsStaleTimer(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	saver := NewSaver(dir, time.Hour)
	saver.Update(State{Root: root, SearchQuery: "first"})
	staleGeneration := saver.generation
	saver.Update(State{Root: root, SearchQuery: "latest"})

	if err := saver.flushTimer(staleGeneration); err != nil {
		t.Fatal(err)
	}
	assertSaverFileMissing(t, saverStatePath(t, dir, root))
	if err := saver.Close(); err != nil {
		t.Fatal(err)
	}
	if got := loadSaverState(t, dir, root).SearchQuery; got != "latest" {
		t.Fatalf("saved query = %q, want latest", got)
	}
}

func TestSaverFlushWritesSnapshot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir, root := t.TempDir(), t.TempDir()
		file := filepath.Join(root, "document")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		st := State{Root: root, Tabs: []Tab{{Path: file, Line: 7}}, Expanded: []string{"folder/child"}}
		saver := NewSaver(dir, time.Hour)
		saver.Update(st)
		st.Tabs[0].Line = 42
		st.Expanded[0] = "other"

		if err := saver.Flush(); err != nil {
			t.Fatal(err)
		}
		got := loadSaverState(t, dir, root)
		if len(got.Tabs) != 1 || got.Tabs[0].Line != 7 {
			t.Fatalf("saved tabs = %+v, want original tab", got.Tabs)
		}
		if len(got.Expanded) != 1 || got.Expanded[0] != "folder/child" {
			t.Fatalf("saved expanded folders = %v, want [folder/child]", got.Expanded)
		}
		path := saverStatePath(t, dir, root)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := saver.Flush(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		assertSaverFileMissing(t, path)
	})
}

func TestSaverCloseFlushesAndIgnoresUpdates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir, root := t.TempDir(), t.TempDir()
		saver := NewSaver(dir, 5*time.Millisecond)
		saver.Update(State{Root: root, SearchQuery: "before close"})
		if err := saver.Close(); err != nil {
			t.Fatal(err)
		}
		if got := loadSaverState(t, dir, root).SearchQuery; got != "before close" {
			t.Fatalf("saved query = %q, want before close", got)
		}
		path := saverStatePath(t, dir, root)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		saver.Update(State{Root: root, SearchQuery: "after close"})
		if err := saver.Close(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		assertSaverFileMissing(t, path)
	})
}

func TestSaverRetainsFailedFlush(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir, root := filepath.Join(t.TempDir(), "state"), t.TempDir()
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		saver := NewSaver(dir, 5*time.Millisecond)
		saver.Update(State{Root: root, SearchQuery: "pending"})
		if err := saver.Flush(); err == nil {
			t.Fatal("Flush succeeded with a file in place of its state directory")
		}
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		assertSaverFileMissing(t, saverStatePath(t, dir, root))
		if err := saver.Flush(); err != nil {
			t.Fatal(err)
		}
		if got := loadSaverState(t, dir, root).SearchQuery; got != "pending" {
			t.Fatalf("saved query = %q, want pending", got)
		}
	})
}

func TestSaverConcurrentUpdates(t *testing.T) {
	dir, root := t.TempDir(), t.TempDir()
	saver := NewSaver(dir, time.Hour)
	var writers sync.WaitGroup
	for i := range 32 {
		writers.Go(func() {
			saver.Update(State{Root: root, SearchQuery: fmt.Sprint(i)})
		})
	}
	writers.Wait()
	saver.Update(State{Root: root, SearchQuery: "final"})
	if err := saver.Close(); err != nil {
		t.Fatal(err)
	}
	if got := loadSaverState(t, dir, root).SearchQuery; got != "final" {
		t.Fatalf("saved query = %q, want final", got)
	}
}

func saverStatePath(t *testing.T, dir, root string) string {
	t.Helper()
	path, err := stateFilePath(dir, root, runtime.GOOS)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func assertSaverFileMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("stat %q = %v, want file not to exist", path, err)
	}
}

func loadSaverState(t *testing.T, dir, root string) State {
	t.Helper()
	st, err := Load(dir, root)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

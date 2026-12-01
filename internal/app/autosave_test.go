package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/document"
)

func TestAutoSaveAfterDelayTracksSharedRevision(t *testing.T) {
	tab := makeEditorTab(1, filepath.Join(t.TempDir(), "file"), "disk")
	tab.stamp = document.Stamp{Size: 4}
	w := setupSplitWorkbench(tab)
	t.Cleanup(w.stopAutoSaveTimers)
	w.splitTab(tab.id)
	w.set.FilesAutoSave, w.set.FilesAutoSaveDelay = autoSaveAfterDelay, 60_000
	buffer := tab.st.Buffer
	buffer.Set("first")
	w.scheduleAutoSaves()
	first := w.autoSaveJobs[buffer]
	if first == nil || len(w.autoSaveJobs) != 1 {
		t.Fatal("expected one timer for both views")
	}
	w.scheduleAutoSaves()
	if w.autoSaveJobs[buffer] != first {
		t.Fatal("rendering without edits reset the timer")
	}
	buffer.Set("second")
	w.runAutoSave(buffer, first)
	if tab.saving {
		t.Fatal("stale timer saved a newer edit before its delay")
	}
	w.scheduleAutoSaves()
	if job := w.autoSaveJobs[buffer]; job == nil || job == first {
		t.Fatal("new edit did not schedule its own timer")
	}
	tab.conflict = true
	w.scheduleAutoSaves()
	if len(w.autoSaveJobs) != 0 {
		t.Fatal("conflict left an auto-save timer active")
	}
}

func TestAutoSaveOnFocusChangeAndBlockedStates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := document.Load(path, document.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	tab := makeEditorTab(1, path, doc.Text)
	tab.stamp, tab.enc, tab.eol = doc.Stamp, doc.Encoding, doc.EOL
	w := setupSplitWorkbench(tab)
	w.set.FilesAutoSave = autoSaveOnFocus
	buffer := tab.st.Buffer
	buffer.Set("edited")
	for name, change := range map[string]func(*docTab) func(){
		"deleted":      func(tab *docTab) func() { tab.deleted = true; return func() { tab.deleted = false } },
		"conflicted":   func(tab *docTab) func() { tab.conflict = true; return func() { tab.conflict = false } },
		"forced":       func(tab *docTab) func() { tab.force = true; return func() { tab.force = false } },
		"read failure": func(tab *docTab) func() { tab.err = errors.New("read failed"); return func() { tab.err = nil } },
		"save failure": func(tab *docTab) func() { tab.saveErr = errors.New("save failed"); return func() { tab.saveErr = nil } },
	} {
		t.Run(name, func(t *testing.T) {
			reset := change(tab)
			defer reset()
			w.autoSaveFocusChanged(buffer)
			w.autoSaveFocusChanged(nil)
			if tab.saving {
				t.Fatal("focus loss started an unsafe save")
			}
		})
	}
	w.autoSaveFocusChanged(buffer)
	w.autoSaveFocusChanged(buffer)
	if tab.saving {
		t.Fatal("moving between views of one buffer triggered auto-save")
	}
	w.autoSaveFocusChanged(nil)
	if !tab.saving {
		t.Fatal("focus loss did not start a save")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(path)
		if err == nil && string(data) == "edited" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("auto-save did not write the edit: data=%q, err=%v", data, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

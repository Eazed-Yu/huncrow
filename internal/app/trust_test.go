package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
)

func openTestFolder(t *testing.T, data, root string) *Workbench {
	t.Helper()
	w := New(Options{UserData: data})
	t.Cleanup(w.shutdown)
	folder, err := loadFolder(root, "", w.stateDir(), "", workspace.Options{})
	if err != nil || folder.drafts.err != nil {
		t.Fatalf("load folder: %v, %v", err, folder.drafts.err)
	}
	w.finishFolderLoad(w.folderLoad, folder, nil)
	return w
}

func TestUntrustedFolderShowsBannerWithoutAsking(t *testing.T) {
	w := openTestFolder(t, t.TempDir(), t.TempDir())
	if w.ask != nil {
		t.Fatalf("opening an untrusted folder must not ask in a dialog: %+v", w.ask)
	}
	if !w.trustBannerShown() {
		t.Fatal("an untrusted folder shows the restricted mode banner")
	}
	w.trustBannerClosed = map[string]bool{w.ws.Root(): true}
	if w.trustBannerShown() {
		t.Fatal("a closed banner stays hidden")
	}
}

func TestTrustedFolderShowsNoBanner(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	id, err := gitx.InspectWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	w := New(Options{UserData: data})
	dir := w.stateDir()
	w.shutdown()
	if err := session.SaveWorkspaceTrust(dir, id); err != nil {
		t.Fatal(err)
	}
	if w := openTestFolder(t, data, root); w.ask != nil || w.trust.ctx == nil || w.trustBannerShown() {
		t.Fatalf("a trusted folder opens trusted without asking or a banner: ask = %+v", w.ask)
	}
}

func TestOpenFolderOpensReadme(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"main.go", "readme.txt", "README.md"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w := openTestFolder(t, t.TempDir(), root)
	if len(w.tabs) != 1 {
		t.Fatalf("tabs = %d, want the README alone", len(w.tabs))
	}
	tab := w.tabs[0]
	if filepath.Base(tab.path) != "README.md" || !tab.preview || tab.mdMode != mdModePreview || w.active != tab.id {
		t.Fatalf("README tab = %q preview %v mode %v active %v", tab.path, tab.preview, tab.mdMode, w.active == tab.id)
	}
}

func TestOpenFolderWithoutReadmeOpensNothing(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := openTestFolder(t, t.TempDir(), root); len(w.tabs) != 0 {
		t.Fatalf("tabs = %d, want none", len(w.tabs))
	}
}

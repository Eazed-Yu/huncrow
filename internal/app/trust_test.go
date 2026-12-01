package app

import (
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

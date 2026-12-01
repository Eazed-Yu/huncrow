package app

import (
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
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

func TestFirstOpenAsksWorkspaceTrustOnce(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	w := openTestFolder(t, data, root)
	if w.ask == nil || w.ask.title != locales.WorkspaceTrustTitle() {
		t.Fatalf("first open of an untrusted folder must ask for trust, ask = %+v", w.ask)
	}
	w.ask = nil
	w.shutdown()
	if again := openTestFolder(t, data, root); again.ask != nil {
		t.Fatalf("reopening a folder already asked about must not ask again: %+v", again.ask)
	}
}

func TestFirstOpenOfTrustedFolderDoesNotAsk(t *testing.T) {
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
	if w := openTestFolder(t, data, root); w.ask != nil || w.trust.ctx == nil {
		t.Fatalf("a trusted folder opens trusted without asking: ask = %+v", w.ask)
	}
}

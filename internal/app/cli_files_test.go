package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui/editor"

	"github.com/Licoy/huncrow/internal/cli"
	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/locales"
)

func TestCLIWorkspacePathClassifiesLinks(t *testing.T) {
	root, other := appTestFolder(t), appTestFolder(t)
	file, outside := filepath.Join(root, "file"), filepath.Join(other, "outside")
	for _, path := range []string{file, outside} {
		if err := os.WriteFile(path, []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	alias := filepath.Join(other, "alias")
	inward := filepath.Join(other, "inward")
	outward := filepath.Join(root, "outward")
	for link, target := range map[string]string{alias: root, inward: file, outward: outside} {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	for path, want := range map[string]string{
		file: file, outside: "", filepath.Join(alias, "file"): file, inward: file, outward: "",
	} {
		if got := cliWorkspacePath(root, path); got != want {
			t.Errorf("workspace path %q: got %q, want %q", path, got, want)
		}
	}
}

func TestCLIGotoWaitsForDocumentAndCountsCharacters(t *testing.T) {
	w := New(Options{})
	t.Cleanup(w.shutdown)
	w.openWait = 0
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("first\n 猫abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.openCLIFiles([]cli.Target{{Path: path, Line: 2, Column: 3}})
	tab := w.activeTab()
	if tab.cliLocation != [2]int{2, 3} {
		t.Fatalf("no pending line/column before loading: %+v", tab.cliLocation)
	}
	doc, err := tab.documentFile().Load(document.LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	w.loaded(tab, doc, nil, false, nil, false)
	if got := tab.st.CursorPos(); got != (editor.Pos{Line: 1, Col: len(" 猫")}) {
		t.Fatalf("loaded caret = %+v, want the third character", got)
	}
	w.openCLIFiles([]cli.Target{{Path: path, Line: 2, Column: 1}})
	if got := tab.st.CursorPos(); got != (editor.Pos{Line: 1, Col: 0}) {
		t.Fatalf("existing tab caret = %+v, want the explicit first column", got)
	}
}

func TestShutdownReleasesUndeliveredFolderOwner(t *testing.T) {
	root, state := appTestFolder(t), appTestFolder(t)
	w := New(Options{StateDir: state})
	t.Cleanup(w.shutdown)
	w.openFolder(root)
	if !w.hasFolder(root) || w.folderResult == nil {
		t.Fatal("window did not reserve the root while preparing its workspace")
	}
	w.shutdown()
	owner, err := session.ClaimDrafts(state, root)
	closeDraftOwner(owner)
	if err != nil || w.hasFolder(root) {
		t.Fatalf("window shutdown did not release its in-flight folder: %v", err)
	}
}

func TestShellCommandsAreMacOSOnly(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		w := newTestWorkbench(t, goos)
		w.cmds = w.commands()
		for _, action := range []string{actionInstallShellCommand, actionUninstallShellCommand} {
			if (w.cmds[action] != nil) != (goos == "darwin") {
				t.Errorf("%s command registration on %s", action, goos)
			}
			found := false
			for _, item := range w.omniCommands() {
				found = found || item.action == action
			}
			if found != (goos == "darwin") {
				t.Errorf("%s command palette visibility on %s", action, goos)
			}
		}
	}
}

func TestShellCommandMessages(t *testing.T) {
	for _, tc := range []struct {
		install bool
		err     error
		want    string
	}{
		{true, nil, locales.ShellCommandInstalled()},
		{false, nil, locales.ShellCommandUninstalled()},
		{true, cli.ErrCanceled, ""},
		{true, cli.ErrNotInstalled, locales.ShellAppNotInstalled()},
		{true, cli.ErrConflict, locales.ShellCommandConflict(cli.ShellCommandPath)},
		{false, cli.ErrNotOurs, locales.ShellCommandNotOurs(cli.ShellCommandPath)},
		{true, errors.New("failure"), locales.ShellInstallFailed("failure")},
		{false, errors.New("failure"), locales.ShellUninstallFailed("failure")},
	} {
		if got := shellCommandMessage(tc.install, tc.err); got != tc.want {
			t.Errorf("installation=%t, err=%v: %q, want %q", tc.install, tc.err, got, tc.want)
		}
	}
}

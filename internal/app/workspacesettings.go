package app

import (
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) logWorkspaceSettingsReadError(root string, err error) {
	path := filepath.Join(root, ".vscode", "settings.json")
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		path, err = pathErr.Path, pathErr.Err
	}
	w.logf(outputApp, true, locales.WorkspaceSettingsReadFailed(path, err.Error()))
}

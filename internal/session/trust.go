package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/gitx"
)

type trustRecord struct {
	Version int
	Scope   gitx.WorkspaceIdentity
}

// LoadWorkspaceTrust recognizes only explicit approvals of the current scope.
func LoadWorkspaceTrust(dir, root string) (gitx.WorkspaceIdentity, bool, error) {
	id, err := gitx.InspectWorkspace(root)
	if err != nil || dir == "" {
		return id, false, err
	}
	path, err := trustPath(dir, id.Workspace.Path)
	if err != nil {
		return id, false, err
	}
	files, err := os.OpenRoot(filepath.Dir(path))
	if errors.Is(err, fs.ErrNotExist) {
		return id, false, nil
	}
	if err != nil {
		return id, false, err
	}
	defer files.Close()
	info, err := files.Lstat(filepath.Base(path))
	if errors.Is(err, fs.ErrNotExist) {
		return id, false, nil
	}
	if err != nil {
		return id, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 && runtime.GOOS != "windows" {
		return id, false, fmt.Errorf("session: invalid workspace trust record")
	}
	file, opened, err := fsutil.OpenRegular(files, filepath.Base(path))
	if err != nil {
		return id, false, err
	}
	defer file.Close()
	const maxTrustRecord = 128 << 10
	if !os.SameFile(info, opened) || opened.Size() > maxTrustRecord {
		return id, false, fmt.Errorf("session: invalid workspace trust record")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxTrustRecord+1))
	if err != nil {
		return id, false, err
	}
	var record trustRecord
	if len(data) > maxTrustRecord {
		return id, false, fmt.Errorf("session: workspace trust record is too large")
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return id, false, err
	}
	return id, record.Version == 1 && record.Scope == id, nil
}

// SaveWorkspaceTrust records an explicit decision for the validated scope.
func SaveWorkspaceTrust(dir string, id gitx.WorkspaceIdentity) error {
	path, err := trustPath(dir, id.Workspace.Path)
	if err != nil {
		return err
	}
	if err := id.Validate(); err != nil {
		return err
	}
	return writeJSON(path, trustRecord{Version: 1, Scope: id})
}

// RevokeWorkspaceTrust clears approval even if the Git directories changed.
func RevokeWorkspaceTrust(dir, root string) error {
	path, err := trustPath(dir, root)
	if err != nil {
		return err
	}
	return removeFile(path)
}

func trustPath(dir, root string) (string, error) {
	if dir == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("session: private workspace trust storage unavailable")
	}
	path, err := stateFilePath(dir, root, runtime.GOOS)
	return filepath.Join(dir, "trust", filepath.Base(path)), err
}

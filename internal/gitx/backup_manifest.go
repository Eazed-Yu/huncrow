package gitx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

const (
	discardBackupPrefix   = "huncrow-discard-"
	discardManifestName   = "manifest.json"
	discardManifestFormat = 1
)

// DiscardBackup describes an operation with tracked file changes left to undo.
// Treat the returned Files slice as caller-owned.
type DiscardBackup struct {
	ID        string
	Directory string
	Files     []DiscardBackupFile
}

// DiscardBackupFile describes an original file. BackupPath points to regular
// file bytes, LinkTarget records a symlink, and Missing records prior absence.
// Unverified means the operation ended before its resulting file was verified.
type DiscardBackupFile struct {
	Path, BackupPath, LinkTarget string
	Missing, Unverified          bool
}

type discardManifest struct {
	Version int             `json:"version"`
	Root    string          `json:"root"`
	GitDir  string          `json:"gitDir"`
	Backups []discardBackup `json:"backups"`
}

func (m discardManifest) belongsTo(r *Repo) bool {
	return m.Root == r.root && m.GitDir == r.gitDir
}

// ListDiscardBackups finds recoverable tracked-file backups for this worktree.
// A corrupt manifest is reported alongside any other backups found.
func (r *Repo) ListDiscardBackups() ([]DiscardBackup, error) {
	return r.ListDiscardBackupsContext(context.Background())
}

// ListDiscardBackupsContext allows callers to stop waiting for an active write.
func (r *Repo) ListDiscardBackupsContext(ctx context.Context) ([]DiscardBackup, error) {
	var result []DiscardBackup
	err := r.write(ctx, func() error {
		dir, err := r.discardBackupDir()
		if err != nil {
			return err
		}
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if ctx.Err() != nil {
				return errors.Join(ctx.Err(), err)
			}
			if entry.IsDir() && validDiscardID(entry.Name()) {
				summary, readErr := r.describeDiscardBackup(filepath.Join(dir, entry.Name()))
				err = errors.Join(err, readErr)
				if len(summary.Files) != 0 {
					result = append(result, summary)
				}
			}
		}
		return err
	})
	return result, err
}

func (r *Repo) describeDiscardBackup(dir string) (DiscardBackup, error) {
	manifest, err := readDiscardManifest(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Earlier versions did not write manifests.
		return DiscardBackup{}, nil
	}
	if err != nil {
		return DiscardBackup{}, err
	}
	if !manifest.belongsTo(r) {
		return DiscardBackup{}, nil
	}
	result := DiscardBackup{ID: filepath.Base(dir), Directory: dir}
	for _, backup := range manifest.Backups {
		entry := DiscardBackupFile{
			Path: backup.Name, LinkTarget: backup.Before.Link,
			Missing: !backup.Before.Exists, Unverified: backup.After == nil,
		}
		if backup.File != "" {
			entry.BackupPath = filepath.Join(dir, backup.File)
		}
		result.Files = append(result.Files, entry)
	}
	return result, nil
}

// RestoreDiscardBackup restores safe entries of a persisted backup. If a file
// has new edits, the file and its recovery entry are left in place.
func (r *Repo) RestoreDiscardBackup(id string) error {
	return r.RestoreDiscardBackupContext(context.Background(), id)
}

// RestoreDiscardBackupContext checks the current scope before restoring a backup.
func (r *Repo) RestoreDiscardBackupContext(ctx context.Context, id string) error {
	if !validDiscardID(id) {
		return fmt.Errorf("gitx: invalid discard backup ID %q", id)
	}
	dir, err := r.discardBackupDir()
	if err != nil {
		return err
	}
	state := &discardUndo{repo: r, dir: filepath.Join(dir, id)}
	return r.write(ctx, func() error {
		if r.trust != nil {
			if err := r.trust.Validate(); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return state.restore()
	})
}

func (r *Repo) discardBackupDir() (string, error) {
	r.settingsMu.RLock()
	dir := r.backupDir
	r.settingsMu.RUnlock()
	if dir == "" {
		return "", errors.New("gitx: discard backup directory is not configured")
	}
	return filepath.Abs(dir)
}

func validDiscardID(id string) bool {
	suffix, ok := strings.CutPrefix(id, discardBackupPrefix)
	_, err := strconv.ParseUint(suffix, 10, 32)
	return ok && err == nil && filepath.IsLocal(id)
}

func (u *discardUndo) saveManifest(backups []discardBackup) error {
	manifest := discardManifest{
		Version: discardManifestFormat, Root: u.repo.root, GitDir: u.repo.gitDir, Backups: backups,
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomic(filepath.Join(u.dir, discardManifestName), append(data, '\n'), 0o600)
}

func (u *discardUndo) recoveryError(err error) error {
	if err != nil && u.dir != "" && len(u.backups) > 0 {
		err = fmt.Errorf("gitx: tracked backup available at %s\n%w", u.dir, err)
	}
	if err != nil && len(u.quarantined) > 0 {
		dir := filepath.Dir(filepath.Dir(u.quarantined[0].Payload))
		err = fmt.Errorf("gitx: Windows recovery available at %s\n%w", dir, err)
	}
	return err
}

func readDiscardManifest(dir string) (discardManifest, error) {
	path := filepath.Join(dir, discardManifestName)
	if err := checkDiscardBackupPath(dir, true); err != nil {
		return discardManifest{}, err
	}
	if err := checkDiscardBackupPath(path, false); err != nil {
		return discardManifest{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return discardManifest{}, err
	}
	var m discardManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return discardManifest{}, fmt.Errorf("gitx: read discard manifest %q: %w", path, err)
	}
	if m.Version != discardManifestFormat || !filepath.IsAbs(m.Root) || !filepath.IsAbs(m.GitDir) {
		return discardManifest{}, fmt.Errorf("gitx: invalid discard manifest %q", path)
	}
	for _, backup := range m.Backups {
		if !validDiscardBackup(backup) {
			return discardManifest{}, fmt.Errorf("gitx: invalid discard backup in %q", path)
		}
	}
	return m, nil
}

func checkDiscardBackupPath(path string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	mode := info.Mode()
	if (directory && !mode.IsDir()) || (!directory && !mode.IsRegular()) ||
		(runtime.GOOS != "windows" && mode.Perm()&0o077 != 0) {
		return fmt.Errorf("gitx: discard backup path is not private: %s", path)
	}
	return nil
}

func validDiscardBackup(backup discardBackup) bool {
	name, err := discardPath(backup.Name)
	if err != nil || name != backup.Name {
		return false
	}
	if !backup.Before.Exists || backup.Before.Mode&fs.ModeSymlink != 0 {
		return backup.File == ""
	}
	index, err := strconv.Atoi(backup.File)
	return err == nil && index >= 0 && strconv.Itoa(index) == backup.File && backup.Before.Mode.IsRegular()
}

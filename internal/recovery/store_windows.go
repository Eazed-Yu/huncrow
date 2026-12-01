package recovery

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

const (
	recordName  = "manifest.json"
	payloadName = "payload"
)

type record struct {
	Version int
	Root    string
	Name    string
	Parent  fileIdentity
	Source  fileIdentity
}

func quarantine(root *os.Root, name string, expected fs.FileInfo) (_ Item, err error) {
	if !validName(name) || expected == nil {
		return Item{}, fmt.Errorf("recovery: invalid source %q", name)
	}
	store, err := openStore(true)
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	sourcePath := filepath.Join(root.Name(), name)
	if within(sourcePath, store.Name()) || within(store.Name(), sourcePath) {
		return Item{}, errors.New("recovery: cannot move into or out of the recovery store")
	}
	parent, err := checkedParent(root, name)
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	source, err := openEntry(parent, filepath.Base(name))
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, source.Close()) }()
	if err := unchanged(source, expected); err != nil {
		return Item{}, err
	}
	parentID, err := identify(parent)
	if err != nil {
		return Item{}, err
	}
	sourceID, err := identify(source)
	if err != nil {
		return Item{}, err
	}
	r := record{Version: 1, Root: filepath.Clean(root.Name()), Name: name, Parent: parentID, Source: sourceID}
	return moveToStore(store, source, r)
}

func moveToStore(store *os.Root, source *os.File, r record) (_ Item, err error) {
	id := rand.Text()
	if err := store.Mkdir(id, 0o700); err != nil {
		return Item{}, err
	}
	entry, err := store.OpenRoot(id)
	if err != nil {
		return Item{}, errors.Join(err, store.Remove(id))
	}
	keep := false
	defer func() {
		if !keep {
			err = errors.Join(err, removeRecord(entry))
		}
		err = errors.Join(err, entry.Close())
		if !keep {
			err = errors.Join(err, store.Remove(id))
		}
	}()
	if err := writeRecord(entry, r); err != nil {
		return Item{}, err
	}
	target, err := entry.Open(".")
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, target.Close()) }()
	item := r.item(store.Name(), id)
	if err := moveNoReplace(source, target, payloadName); err != nil {
		if _, statErr := entry.Lstat(payloadName); !errors.Is(statErr, fs.ErrNotExist) {
			keep = true
			return item, item.recoveryError(errors.Join(err, statErr))
		}
		if errors.Is(err, windows.ERROR_NOT_SAME_DEVICE) {
			return Item{}, fmt.Errorf("recovery: cannot move across volumes, original retained: %w", err)
		}
		return Item{}, fmt.Errorf("recovery: original retained: %w", err)
	}
	keep = true
	return item, nil
}

func list(root string) (_ []Item, err error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("recovery: expected an absolute workspace root")
	}
	store, err := openStore(false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	entries, err := fs.ReadDir(store.FS(), ".")
	if err != nil {
		return nil, err
	}
	var items []Item
	for _, child := range entries {
		if !child.IsDir() || !validID(child.Name()) {
			continue
		}
		r, readErr := readRecord(store, child.Name())
		if errors.Is(readErr, fs.ErrNotExist) {
			continue
		}
		if readErr != nil {
			err = errors.Join(err, fmt.Errorf("recovery: %s: %w", filepath.Join(store.Name(), child.Name()), readErr))
		} else if r.Root == filepath.Clean(root) {
			items = append(items, r.item(store.Name(), child.Name()))
		}
	}
	return items, err
}

func restore(root, id string) (err error) {
	if !filepath.IsAbs(root) || !validID(id) {
		return errors.New("recovery: invalid workspace root or item ID")
	}
	store, err := openStore(false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	r, err := readRecord(store, id)
	if err != nil {
		return fmt.Errorf("%w (recovery directory: %s)", err, filepath.Join(store.Name(), id))
	}
	if r.Root != filepath.Clean(root) {
		return errors.New("recovery: item belongs to a different workspace")
	}
	entry, err := store.OpenRoot(id)
	if err != nil {
		return err
	}
	moveErr := restoreItem(entry, r)
	if moveErr != nil {
		return r.item(store.Name(), id).recoveryError(errors.Join(moveErr, entry.Close()))
	}
	err = errors.Join(removeRecord(entry), entry.Close())
	return errors.Join(err, store.Remove(id))
}

func restoreItem(entry *os.Root, r record) (err error) {
	root, err := os.OpenRoot(r.Root)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	parent, err := checkedParent(root, r.Name)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, parent.Close()) }()
	if err := verifyIdentity(parent, r.Parent); err != nil {
		return fmt.Errorf("recovery: original parent: %w", err)
	}
	sourceParent, err := entry.Open(".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, sourceParent.Close()) }()
	payload, err := openEntry(sourceParent, payloadName)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, payload.Close()) }()
	if err := verifyIdentity(payload, r.Source); err != nil {
		return fmt.Errorf("recovery: payload: %w", err)
	}
	return moveNoReplace(payload, parent, filepath.Base(r.Name))
}

func verifyIdentity(file *os.File, expected fileIdentity) error {
	id, err := identify(file)
	if err == nil && id != expected {
		err = errors.New("entry has been replaced")
	}
	return err
}

func writeRecord(root *os.Root, record record) (err error) {
	file, err := root.OpenFile(recordName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if err := json.NewEncoder(file).Encode(record); err != nil {
		return err
	}
	return file.Sync()
}

func readRecord(store *os.Root, id string) (record, error) {
	dir, err := store.Lstat(id)
	if err != nil {
		return record{}, err
	}
	if !dir.IsDir() {
		return record{}, errors.New("recovery: invalid item directory")
	}
	if _, err := store.Lstat(filepath.Join(id, payloadName)); err != nil {
		return record{}, err
	}
	name := filepath.Join(id, recordName)
	info, err := store.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, errors.New("recovery: payload is present but its manifest is missing")
	}
	if err != nil {
		return record{}, err
	}
	if !info.Mode().IsRegular() {
		return record{}, errors.New("recovery: item manifest is not a regular file")
	}
	data, err := store.ReadFile(name)
	if err != nil {
		return record{}, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, err
	}
	if r.Version != 1 || !filepath.IsAbs(r.Root) || !validName(r.Name) {
		return record{}, errors.New("recovery: invalid manifest")
	}
	return r, nil
}

func removeRecord(root *os.Root) error {
	err := root.Remove(recordName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (r record) item(store, id string) Item {
	return Item{ID: id, Path: filepath.Join(r.Root, r.Name), Payload: filepath.Join(store, id, payloadName)}
}

func (i Item) recoveryError(err error) error {
	return fmt.Errorf("%w (recovery payload: %s)", err, i.Payload)
}

func validName(path string) bool {
	return filepath.IsLocal(path) && filepath.Clean(path) == path && path != "." && !strings.ContainsAny(path, ":\x00")
}

func validID(id string) bool {
	return len(id) >= 26 && len(id) <= 128 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

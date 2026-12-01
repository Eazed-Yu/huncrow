package recovery

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	recordName  = "manifest.json"
	payloadName = "payload"
)

func quarantine(root *os.Root, name string, expected fs.FileInfo) (_ Item, err error) {
	if !validName(name) || expected == nil {
		return Item{}, fmt.Errorf("recovery: invalid source %q", name)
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
	if sourceID.Volume != parentID.Volume {
		return Item{}, errors.New("recovery: source and parent are on different volumes")
	}
	path, err := sourcePath(parent, filepath.Base(name))
	if err != nil {
		return Item{}, err
	}
	r := record{Version: 1, Root: filepath.Clean(root.Name()), Name: name, Parent: parentID, Source: sourceID}
	return r.quarantineEntry(root, source, path)
}

func (r record) quarantineEntry(workspace *os.Root, source *os.File, path string) (_ Item, err error) {
	index, err := openStore(true)
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, index.Close()) }()
	indexPath, err := rootVolumePath(index)
	if err != nil {
		return Item{}, err
	}
	if overlaps(path, indexPath) {
		return Item{}, errors.New("recovery: cannot move into or out of the recovery store")
	}
	if strings.EqualFold(filepath.VolumeName(path), filepath.VolumeName(indexPath)) {
		return r.moveToStore(index, index, source)
	}
	store, err := externalStore(workspace, path)
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, store.Close()) }()
	storeID, err := storeIdentity(store)
	if err != nil {
		return Item{}, err
	}
	if storeID.Volume != r.Source.Volume {
		return Item{}, errors.New("recovery: storage volume changed before the move")
	}
	r.Version = 2
	r.Location = &volumeLocation{GUID: pathVolumeGUID(path), Store: storeID}
	return r.moveToStore(index, store, source)
}

func (r record) moveToStore(index, store *os.Root, source *os.File) (item Item, err error) {
	id := rand.Text()
	manifest, err := createItemDir(index, id)
	if err != nil {
		return Item{}, err
	}
	defer func() {
		if item.ID != "" {
			err = errors.Join(err, manifest.Close())
		} else {
			err = errors.Join(err, removeRecord(manifest), manifest.Close(), index.Remove(id))
		}
	}()
	entry := manifest
	if store != index {
		entry, err = createItemDir(store, id)
		if err != nil {
			return Item{}, err
		}
		defer func() {
			err = errors.Join(err, entry.Close())
			if item.ID == "" {
				err = errors.Join(err, store.Remove(id))
			}
		}()
	}
	// Publish and flush the manifest before making the payload reachable.
	if err := writeRecord(manifest, r); err != nil {
		return Item{}, err
	}
	return movePayload(source, entry, r.item(store.Name(), id))
}

func createItemDir(store *os.Root, id string) (*os.Root, error) {
	if err := store.Mkdir(id, 0o700); err != nil {
		return nil, err
	}
	entry, err := store.OpenRoot(id)
	if err != nil {
		return nil, errors.Join(err, store.Remove(id))
	}
	return entry, nil
}

func movePayload(source *os.File, entry *os.Root, item Item) (_ Item, err error) {
	target, err := entry.Open(".")
	if err != nil {
		return Item{}, err
	}
	defer func() { err = errors.Join(err, target.Close()) }()
	if err := moveNoReplace(source, target, payloadName); err != nil {
		if _, statErr := entry.Lstat(payloadName); !errors.Is(statErr, fs.ErrNotExist) {
			return item, item.recoveryError(errors.Join(err, statErr))
		}
		return Item{}, fmt.Errorf("recovery: original retained: %w", err)
	}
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
		item, readErr := listedItem(store, filepath.Clean(root), child.Name())
		if readErr != nil {
			err = errors.Join(err, fmt.Errorf("recovery: %s: %w", filepath.Join(store.Name(), child.Name()), readErr))
		} else if item.ID != "" {
			items = append(items, item)
		}
	}
	return items, err
}

func listedItem(index *os.Root, root, id string) (_ Item, err error) {
	r, err := readRecord(index, id)
	if errors.Is(err, fs.ErrNotExist) {
		return Item{}, nil
	}
	if err != nil || r.Root != root {
		return Item{}, err
	}
	store, err := r.payloadStore(index)
	if err != nil {
		return Item{}, err
	}
	if store != index {
		defer func() { err = errors.Join(err, store.Close()) }()
	}
	if err := checkPayload(store, id); errors.Is(err, fs.ErrNotExist) {
		return Item{}, nil
	} else if err != nil {
		return Item{}, err
	}
	return r.item(store.Name(), id), nil
}

func restore(root, id string) (err error) {
	if !filepath.IsAbs(root) || !validID(id) {
		return errors.New("recovery: invalid workspace root or item ID")
	}
	index, err := openStore(false)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, index.Close()) }()
	r, err := readRecord(index, id)
	if err != nil {
		return fmt.Errorf("%w (recovery directory: %s)", err, filepath.Join(index.Name(), id))
	}
	if r.Root != filepath.Clean(root) {
		return errors.New("recovery: item belongs to a different workspace")
	}
	store, err := r.payloadStore(index)
	if err != nil {
		return err
	}
	if store != index {
		defer func() { err = errors.Join(err, store.Close()) }()
	}
	if err := checkPayload(store, id); err != nil {
		return err
	}
	entry, err := store.OpenRoot(id)
	if err != nil {
		return err
	}
	moveErr := restoreItem(entry, r)
	if moveErr != nil {
		return r.item(store.Name(), id).recoveryError(errors.Join(moveErr, entry.Close()))
	}
	err = entry.Close()
	if store != index {
		err = errors.Join(err, store.Remove(id))
	}
	return errors.Join(err, index.Remove(filepath.Join(id, recordName)), index.Remove(id))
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

package recovery

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

type record struct {
	Version  int
	Root     string
	Name     string
	Parent   fileIdentity
	Source   fileIdentity
	Location *volumeLocation `json:",omitempty"`
}

func writeRecord(root *os.Root, r record) error {
	const pending = "manifest.tmp"
	file, err := root.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(file).Encode(r)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(pending, recordName)
	}
	if err != nil {
		return errors.Join(err, root.Remove(pending))
	}
	return nil
}

func readRecord(index *os.Root, id string) (record, error) {
	if err := checkItemDir(index, id); err != nil {
		return record{}, err
	}
	name := filepath.Join(id, recordName)
	info, err := index.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return record{}, missingRecord(index, id, err)
	}
	if err != nil {
		return record{}, err
	}
	if !info.Mode().IsRegular() {
		return record{}, errors.New("recovery: item manifest is not a regular file")
	}
	data, err := index.ReadFile(name)
	if err != nil {
		return record{}, err
	}
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return record{}, err
	}
	if !filepath.IsAbs(r.Root) || !validName(r.Name) || !r.validLocation() {
		return record{}, errors.New("recovery: invalid manifest")
	}
	return r, nil
}

func missingRecord(index *os.Root, id string, missing error) error {
	_, err := index.Lstat(filepath.Join(id, payloadName))
	if errors.Is(err, fs.ErrNotExist) {
		return missing
	}
	if err != nil {
		return err
	}
	return errors.New("recovery: payload is present but its manifest is missing")
}

func (r record) validLocation() bool {
	if r.Version == 1 {
		return r.Location == nil
	}
	return r.Version == 2 && r.Location != nil && validVolumeGUID(r.Location.GUID) &&
		r.Location.Store.Volume == r.Source.Volume && r.Parent.Volume == r.Source.Volume
}

func (r record) payloadStore(index *os.Root) (*os.Root, error) {
	if r.Location == nil {
		return index, nil
	}
	store, err := openVolumeStore(r.Location.GUID)
	if err != nil {
		return nil, err
	}
	if err := verifyStoreIdentity(store, r.Location.Store); err != nil {
		return nil, errors.Join(err, store.Close())
	}
	return store, nil
}

func checkItemDir(store *os.Root, id string) error {
	info, err := store.Lstat(id)
	if err != nil {
		return err
	}
	if info.Mode().Type() != fs.ModeDir {
		return errors.New("recovery: invalid item directory")
	}
	return nil
}

func checkPayload(store *os.Root, id string) error {
	if err := checkItemDir(store, id); err != nil {
		return err
	}
	_, err := store.Lstat(filepath.Join(id, payloadName))
	return err
}

func removeRecord(root *os.Root) error {
	err := root.Remove(recordName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

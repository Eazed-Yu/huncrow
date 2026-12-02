package lspinstall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Uninstall removes the recorded installation. Cleanup can remove files that
// the operating system kept locked.
func (in *Installer) Uninstall(name string) error {
	if _, ok := in.packages[name]; !ok {
		return ErrUnsupported
	}
	unlock, err := in.lock(context.Background(), name)
	if err != nil {
		return err
	}
	defer unlock()
	in.mu.Lock()
	defer in.mu.Unlock()
	state, err := in.readState()
	if err != nil {
		return err
	}
	entry, ok := state[name]
	if !ok {
		return nil
	}
	delete(state, name)
	if in.referenced(state, name, entry.Version) {
		return fmt.Errorf("%s %s is still used by a language server installation", name, entry.Version)
	}
	if err := in.writeState(context.Background(), state); err != nil {
		return err
	}
	in.removeOldVersion(state, name, entry.Version)
	return nil
}

// Cleanup removes abandoned staging files and unreferenced versions.
func (in *Installer) Cleanup() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	state, err := in.readState()
	if err != nil {
		return err
	}
	cleanupErr := cleanChildren(filepath.Join(in.root, ".tmp"), func(path string) bool {
		_, active := in.staging[path]
		return !active
	})
	for name := range in.packages {
		dir := filepath.Join(in.root, name)
		cleanupErr = errors.Join(cleanupErr, cleanChildren(dir, func(path string) bool {
			version := filepath.Base(path)
			return validComponent(version) && !in.referenced(state, name, version)
		}))
	}
	return cleanupErr
}

func cleanChildren(dir string, remove func(string) bool) error {
	if exists, err := managedDir(dir); err != nil || !exists {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var cleanupErr error
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		if remove(path) {
			cleanupErr = errors.Join(cleanupErr, os.RemoveAll(path))
		}
	}
	return cleanupErr
}

func (in *Installer) removeOldVersion(state map[string]stateEntry, name, version string) {
	if version == "" || in.referenced(state, name, version) {
		return
	}
	dir := filepath.Join(in.root, name)
	if exists, err := managedDir(dir); err == nil && exists {
		// A running process may keep its executable open on Windows.
		// Cleanup retries deletion after that process has exited.
		_ = os.RemoveAll(in.versionDir(name, version))
	}
}

func (in *Installer) referenced(state map[string]stateEntry, name, version string) bool {
	if state[name].Version == version {
		return true
	}
	if name != "node" {
		return false
	}
	if in.nodeUse[version] != 0 {
		return true
	}
	for _, entry := range state {
		if entry.NodeVersion == version {
			return true
		}
	}
	return false
}

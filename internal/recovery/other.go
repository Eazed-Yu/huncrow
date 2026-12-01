//go:build !windows

package recovery

import (
	"io/fs"
	"os"
)

func quarantine(*os.Root, string, fs.FileInfo) (Item, error) { return Item{}, errUnavailable }
func list(string) ([]Item, error)                            { return nil, nil }
func restore(string, string) error                           { return errUnavailable }

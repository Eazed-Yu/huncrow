// Package fileicons embeds file and folder icons from Material Icon Theme
// 5.40.0 (MIT, see resources/licenses/material-icon-theme-LICENSE), as the
// npm package material-icon-theme@5.40.0 ships them, and finds the icon of
// a file or a folder by its name, as the theme's manifest maps them.
//
// About 200 common icons are embedded; names the theme maps to others get
// the default file or folder icon. gen/main.go regenerates svg/ and
// mapping_gen.go from the npm package.
package fileicons

import (
	"embed"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed svg/*.svg
var files embed.FS

// The default icons.
const (
	defaultFile       = "file"
	defaultFolder     = "folder"
	defaultFolderOpen = "folder-open"
)

var (
	mu     sync.Mutex
	parsed = map[string]*ui.SVG{}
)

// Lookup returns the icon of a file or, with isDir, of a folder named name
// (a base name, not a path), open or closed. It matches as the theme does,
// without regard to case: a file's full name first, then its extensions
// from the longest, as "d.ts" before "ts" in "index.d.ts", then the default
// icon. Icons keep their own colors: draw them with ui.Image. It is safe
// from any goroutine.
func Lookup(name string, isDir, open bool) *ui.SVG {
	return icon(lookupName(strings.ToLower(name), isDir, open))
}

func lookupName(name string, isDir, open bool) string {
	if isDir {
		names, fallback := folderNames, defaultFolder
		if open {
			names, fallback = folderNamesExpanded, defaultFolderOpen
		}
		if n, ok := names[name]; ok {
			return n
		}
		return fallback
	}
	if n, ok := fileNames[name]; ok {
		return n
	}
	for i := 0; i < len(name); i++ {
		if name[i] != '.' {
			continue
		}
		if n, ok := fileExtensions[name[i+1:]]; ok {
			return n
		}
	}
	return defaultFile
}

func icon(name string) *ui.SVG {
	mu.Lock()
	defer mu.Unlock()
	if s, ok := parsed[name]; ok {
		return s
	}
	data, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		panic("fileicons: " + err.Error())
	}
	s := ui.MustParseSVG(data)
	parsed[name] = s
	return s
}

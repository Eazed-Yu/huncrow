package search

import (
	"path/filepath"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

var foldOverlayPaths = fsutil.EqualPath("A", "a")

type overlayIndex struct {
	exact      map[string]string
	pathForKey map[string]string
}

func newOverlayIndex(overlay map[string]string) overlayIndex {
	if len(overlay) == 0 {
		return overlayIndex{}
	}
	byKey := make(map[string]string, len(overlay))
	for path := range overlay {
		key := overlayPathKey(path)
		// When there is no exact match, use the first alias in lexical order.
		if preferred, ok := byKey[key]; !ok || path < preferred {
			byKey[key] = path
		}
	}
	return overlayIndex{exact: overlay, pathForKey: byKey}
}

func (o overlayIndex) text(path string) (string, bool) {
	if text, ok := o.exact[path]; ok {
		return text, true
	}
	if o.pathForKey == nil {
		return "", false
	}
	if original, ok := o.pathForKey[overlayPathKey(path)]; ok {
		return o.exact[original], true
	}
	return "", false
}

func overlayPathKey(path string) string {
	path = filepath.Clean(path)
	if foldOverlayPaths {
		return strings.Map(foldRune, path)
	}
	return path
}

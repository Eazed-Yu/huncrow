package workspace

import (
	"path/filepath"
	"slices"
	"strings"
)

// readmeExts ranks the extensions of README files, the most preferred first.
var readmeExts = []string{".md", ".markdown", ".mdx", ".txt", "", ".rst", ".adoc", ".org"}

// Readme returns the path of the README file at the workspace root, in any
// case of its name, or "" when it has none. README.md comes before the
// other formats, in the order of readmeExts.
func (w *Workspace) Readme() string {
	entries, err := w.List(w.root)
	if err != nil {
		return ""
	}
	best, rank := "", len(readmeExts)
	for _, e := range entries {
		if e.IsDir || e.Outside {
			continue
		}
		ext := filepath.Ext(e.Name)
		if !strings.EqualFold(strings.TrimSuffix(e.Name, ext), "readme") {
			continue
		}
		if i := slices.Index(readmeExts, strings.ToLower(ext)); i >= 0 && i < rank {
			best, rank = e.Path, i
		}
	}
	return best
}

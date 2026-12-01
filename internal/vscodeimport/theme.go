package vscodeimport

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/fsutil"
)

type extensionTheme struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Path  string `json:"path"`
}

func readTheme(ctx context.Context, s *Source, extensionsDir string) {
	const key = "workbench.colorTheme"
	raw, ok := s.settings[key]
	if !ok || ctx.Err() != nil {
		return
	}
	var label *string
	if err := json.Unmarshal(raw, &label); err != nil || label == nil {
		s.addProblem("settings.json", errors.New(key+" must be a string"))
		return
	}
	s.themeLabel = *label
	if s.themeLabel == "" {
		return
	}
	if extensionsDir != "" {
		s.themePath = findExtensionTheme(ctx, s, extensionsDir)
	}
	if s.themePath == "" {
		s.builtinThemeID = builtinThemeID(s.themeLabel)
	}
}

func findExtensionTheme(ctx context.Context, s *Source, extensionsDir string) string {
	entries, err := os.ReadDir(extensionsDir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.addProblem("extensions", err)
		}
		return ""
	}
	var bestPath string
	var bestMatch int
	for _, name := range newestExtensions(entries) {
		if ctx.Err() != nil {
			return ""
		}
		dir := filepath.Join(extensionsDir, name)
		for _, theme := range readExtensionThemes(s, dir) {
			if ctx.Err() != nil {
				return ""
			}
			match := theme.match(s.themeLabel)
			if match <= bestMatch {
				continue
			}
			file, err := importableThemePath(dir, theme.Path)
			if err != nil {
				s.addProblem(filepath.Join("extensions", name, "package.json"), err)
				continue
			}
			bestPath, bestMatch = file, match
		}
	}
	return bestPath
}

func importableThemePath(dir, relative string) (string, error) {
	file, err := extensionFilePath(dir, relative)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".json", ".vsix":
		return file, nil
	default:
		return "", errors.New("unsupported theme file extension, expected .json or .vsix")
	}
}

func (theme extensionTheme) match(label string) int {
	switch label {
	case theme.Label:
		return 2
	case theme.ID:
		return 1
	default:
		return 0
	}
}

func readExtensionThemes(s *Source, dir string) []extensionTheme {
	var manifest struct {
		Contributes struct {
			Themes []extensionTheme `json:"themes"`
		} `json:"contributes"`
	}
	path, err := extensionFilePath(dir, "package.json")
	if err == nil {
		err = readJSONC(path, '{', &manifest)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			s.addProblem(filepath.Join("extensions", filepath.Base(dir), "package.json"), err)
		}
		return nil
	}
	return manifest.Contributes.Themes
}

func extensionFilePath(dir, relative string) (string, error) {
	if !filepath.IsLocal(relative) || strings.ContainsAny(relative, "\x00:") {
		return "", errors.New("expected a relative extension file path")
	}
	// Keep the order of symlink traversal for paths containing parent segments.
	path := dir + string(filepath.Separator) + filepath.FromSlash(relative)
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if err := fsutil.CheckWithin(dir, resolved); err != nil {
		if errors.Is(err, fsutil.ErrOutside) {
			return "", fsutil.ErrOutside
		}
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fsutil.ErrNotRegular
	}
	return resolved, nil
}

var extensionDirPattern = regexp.MustCompile(`^(.+?)-([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([A-Za-z0-9.-]+))?(?:\+[A-Za-z0-9.-]+)?$`)

func newestExtensions(entries []os.DirEntry) []string {
	type extensionDir struct {
		name    string
		version []string
	}
	newest := make(map[string]extensionDir)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		key := name
		var version []string
		if match := extensionDirPattern.FindStringSubmatch(name); match != nil {
			key, version = match[1], match[2:]
		}
		prev, ok := newest[key]
		if !ok || compareExtensionVersions(version, prev.version) > 0 {
			newest[key] = extensionDir{name, version}
		}
	}
	names := make([]string, 0, len(newest))
	for _, ext := range newest {
		names = append(names, ext.name)
	}
	slices.Sort(names)
	return names
}

func compareExtensionVersions(a, b []string) int {
	if len(a) == 0 || len(b) == 0 {
		return cmp.Compare(len(a), len(b))
	}
	if order := slices.CompareFunc(a[:3], b[:3], compareVersionNumbers); order != 0 {
		return order
	}
	if a[3] == "" || b[3] == "" {
		return cmp.Compare(len(b[3]), len(a[3]))
	}
	return slices.CompareFunc(strings.Split(a[3], "."), strings.Split(b[3], "."), compareVersionIdentifiers)
}

func compareVersionNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if order := cmp.Compare(len(a), len(b)); order != 0 {
		return order
	}
	return strings.Compare(a, b)
}

func compareVersionIdentifiers(a, b string) int {
	const digits = "0123456789"
	aNumber := strings.Trim(a, digits) == ""
	bNumber := strings.Trim(b, digits) == ""
	switch {
	case aNumber && bNumber:
		return compareVersionNumbers(a, b)
	case aNumber:
		return -1
	case bNumber:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

func builtinThemeID(label string) string {
	switch label {
	case "Solarized Dark", "Solarized Light":
		return "solarized"
	case "Quiet Light":
		return "quiet-light"
	case "Dracula":
		return "dracula"
	case "One Dark Pro":
		return "one"
	case "Nord":
		return "nord"
	case "Night Owl":
		return "night-owl"
	case "Kanagawa":
		return "kanagawa"
	}
	for _, item := range [...]struct{ prefix, id string }{
		{"GitHub Dark", "github"},
		{"GitHub Light", "github"},
		{"Tokyo Night", "tokyo-night"},
		{"Catppuccin", "catppuccin"},
		{"Gruvbox", "gruvbox"},
		{"Ayu", "ayu"},
		{"Rosé Pine", "rose-pine"},
		{"Everforest", "everforest"},
		{"Vitesse", "vitesse"},
		{"Monokai Pro", "monokai-pro"},
	} {
		if strings.HasPrefix(label, item.prefix) {
			return item.id
		}
	}
	return ""
}

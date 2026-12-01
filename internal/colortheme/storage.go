package colortheme

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Licoy/huncrow/internal/fsutil"
)

// ImportFile imports a local JSON theme or VSIX pack as editable Huncrow JSON.
func ImportFile(srcPath, themesDir string) ([]Theme, error) {
	var themes []Theme
	switch strings.ToLower(filepath.Ext(srcPath)) {
	case ".json":
		theme, err := LoadFile(srcPath)
		if err != nil {
			return nil, err
		}
		themes = []Theme{theme}
	case ".vsix":
		data, err := readThemeFile(srcPath, maxVSIXBytes)
		if err != nil {
			return nil, err
		}
		themes, err = ParseVSIX(data)
		if err != nil {
			return nil, fmt.Errorf("parse VSIX %q: %w", srcPath, err)
		}
	default:
		return nil, fmt.Errorf("unsupported theme file %q; expected .json or .vsix", srcPath)
	}
	return storeThemes(themesDir, themes)
}

// NextCustomThemeName returns a unique, human-friendly custom theme name for
// themesDir based on baseName (e.g. "Huncrow Custom", "Huncrow Custom 2", ...).
// If baseName is blank, it defaults to "Custom Theme". It inspects existing
// files in themesDir (ignoring missing directories) so the generated filename
// will not collide with an existing theme file.
// The suggestion reflects the directory at the time of the check. If the
// directory is inaccessible, it returns the current candidate.
func NextCustomThemeName(themesDir, baseName string) string {
	stem := strings.TrimSpace(baseName)
	ending := " Custom"
	if stem == "" {
		stem, ending = "Custom Theme", ""
	} else {
		stem = strings.TrimSuffix(stem, ending)
	}
	name := stem + ending
	if themesDir == "" {
		return name
	}

	themeFilesMu.RLock()
	defer themeFilesMu.RUnlock()
	for suffix := 2; ; suffix++ {
		if _, err := os.Lstat(filepath.Join(themesDir, safeThemeSlug(name)+".json")); err != nil {
			return name
		}
		number := fmt.Sprintf(" %d", suffix)
		// Leave space in the slug for the suffix so the number survives truncation.
		_, end := themeSlugPrefix(stem, maxThemeSlugBytes-len(ending)-len(number))
		prefix := stem[:end]
		if end < len(stem) {
			prefix = strings.TrimRightFunc(prefix, unicode.IsSpace)
		}
		name = prefix + ending + number
	}
}

// CreateCustomTheme writes a new editable copy of the selected base theme.
// An unknown base ID selects Huncrow.
func CreateCustomTheme(themesDir, name, baseID string) (Theme, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Theme{}, errors.New("theme name is empty")
	}
	themes, _ := LoadDir(themesDir)
	registry := NewRegistry(themes)
	base, ok := registry.Lookup(baseID)
	if !ok {
		base, _ = registry.Lookup(DefaultID)
	}
	theme := Theme{Kind: base.Kind, Name: name, Source: "custom", Light: base.Light, Dark: base.Dark}
	stored, err := storeThemes(themesDir, []Theme{theme})
	if err != nil {
		return Theme{}, err
	}
	return stored[0], nil
}

func storeThemes(themesDir string, themes []Theme) (result []Theme, err error) {
	if len(themes) == 0 {
		return nil, nil
	}
	themeFilesMu.Lock()
	defer themeFilesMu.Unlock()
	if themesDir == "" {
		return nil, errors.New("themes directory is empty")
	}
	themesDir, err = filepath.Abs(themesDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(themesDir, 0o755); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(themesDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	existing, _ := loadThemeEntries(themesDir, entries)
	usedIDs := make(map[string]bool, len(existing))
	for _, theme := range existing {
		usedIDs[theme.ID] = true
	}
	stage, err := os.MkdirTemp(themesDir, ".huncrow-theme-*")
	if err != nil {
		return nil, err
	}
	stored := make([]Theme, 0, len(themes))
	defer func() {
		err = errors.Join(err, root.RemoveAll(filepath.Base(stage)))
		if err != nil {
			result = nil
			for _, theme := range stored {
				err = errors.Join(err, root.Remove(filepath.Base(theme.FilePath)))
			}
		}
	}()
	for _, theme := range themes {
		saved, err := publishTheme(root, stage, theme, usedIDs)
		if err != nil {
			return nil, err
		}
		stored = append(stored, saved)
	}
	return stored, nil
}

func publishTheme(root *os.Root, stage string, theme Theme, usedIDs map[string]bool) (Theme, error) {
	slug := themeIDSlug(theme.ID)
	if theme.ID == "" {
		slug = safeThemeSlug(theme.Name)
	}
	theme.ID = "user:" + slug
	if !validRegistryTheme(theme) {
		return Theme{}, fmt.Errorf("cannot save incomplete theme %q", theme.Name)
	}
	for suffix := 1; ; suffix++ {
		name := themeSlugCandidate(slug, suffix)
		theme.ID = "user:" + name
		if usedIDs[theme.ID] {
			continue
		}
		data, err := marshalTheme(theme)
		if err != nil {
			return Theme{}, err
		}
		if err := fsutil.WriteFileAtomic(filepath.Join(stage, "theme.json"), data, 0o644); err != nil {
			return Theme{}, err
		}
		name += ".json"
		// Publish a complete file without replacing any existing directory entry.
		err = root.Link(filepath.Join(filepath.Base(stage), "theme.json"), name)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return Theme{}, err
		}
		usedIDs[theme.ID] = true
		theme.FilePath = filepath.Join(root.Name(), name)
		return theme, nil
	}
}

const maxThemeSlugBytes = 100

func themeSlugCandidate(slug string, suffix int) string {
	if suffix == 1 {
		return slug
	}
	ending := fmt.Sprintf("-%d", suffix)
	for len(slug)+len(ending) > maxThemeSlugBytes {
		_, size := utf8.DecodeLastRuneInString(slug)
		slug = slug[:len(slug)-size]
	}
	return strings.TrimRight(slug, "-") + ending
}

func themeIDSlug(id string) string {
	if prefix, slug, ok := strings.Cut(id, ":"); ok && strings.EqualFold(prefix, "user") {
		id = slug
	}
	return safeThemeSlug(id)
}

// themeSlugPrefix also returns the first byte of name omitted by the limit.
func themeSlugPrefix(name string, limit int) (string, int) {
	var slug strings.Builder
	separator := false
	for i, char := range name {
		if !unicode.IsLetter(char) && !unicode.IsDigit(char) {
			separator = slug.Len() > 0
			continue
		}
		char = unicode.ToLower(char)
		size := utf8.RuneLen(char)
		if separator {
			size++
		}
		if slug.Len()+size > limit {
			return slug.String(), i
		}
		if separator {
			slug.WriteByte('-')
			separator = false
		}
		slug.WriteRune(char)
	}
	return slug.String(), len(name)
}

func safeThemeSlug(name string) string {
	value, _ := themeSlugPrefix(name, maxThemeSlugBytes)
	switch value {
	case "":
		return "theme"
	case "con", "prn", "aux", "nul":
		return "theme-" + value
	}
	if len(value) == 4 && (strings.HasPrefix(value, "com") || strings.HasPrefix(value, "lpt")) && value[3] >= '0' && value[3] <= '9' {
		return "theme-" + value
	}
	return value
}

// DeleteUserTheme removes a regular JSON file in themesDir. Paths that traverse
// outside themesDir and symbolic links as the final entry are refused.
func DeleteUserTheme(themesDir, filePath string) error {
	if themesDir == "" || filePath == "" {
		return errors.New("themes directory and file path are required")
	}
	themeFilesMu.Lock()
	defer themeFilesMu.Unlock()
	for part := range strings.SplitSeq(filepath.ToSlash(filePath), "/") {
		if part == ".." {
			return fmt.Errorf("%w: theme path %q contains '..'", fsutil.ErrOutside, filePath)
		}
	}
	dir, err := filepath.Abs(themesDir)
	if err != nil {
		return err
	}
	file, err := filepath.Abs(filePath)
	if err != nil {
		return err
	}
	name, err := filepath.Rel(dir, file)
	if err != nil || name == "." || !filepath.IsLocal(name) {
		return fmt.Errorf("%w: theme path %q is outside %q", fsutil.ErrOutside, filePath, themesDir)
	}
	if !strings.EqualFold(filepath.Ext(name), ".json") {
		return fmt.Errorf("theme path %q must have a .json extension", filePath)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("theme path %q is not a regular file", filePath)
	}
	return root.Remove(name)
}

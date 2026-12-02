// Package vscodeimport reads supported data from local VS Code installations.
// It reads recent folders from default-profile workspace storage and merges
// them by last-open time.
package vscodeimport

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Licoy/huncrow/internal/session"
)

// Install locates the user data and extensions of a VS Code distribution.
type Install struct {
	Name          string
	UserDir       string
	ExtensionsDir string
}

// Detect returns installed distributions in Code, Code - Insiders, VSCodium order.
func Detect(home, goos string, getenv func(string) string) []Install {
	var config string
	switch goos {
	case "darwin":
		if home != "" {
			config = filepath.Join(home, "Library", "Application Support")
		}
	case "linux":
		config = getenv("XDG_CONFIG_HOME")
		if config == "" && home != "" {
			config = filepath.Join(home, ".config")
		}
	case "windows":
		config = getenv("APPDATA")
	}
	if config == "" {
		return nil
	}

	var installs []Install
	for _, dist := range [...]struct{ name, configDir, dotdir string }{
		{"Visual Studio Code", "Code", ".vscode"},
		{"Visual Studio Code - Insiders", "Code - Insiders", ".vscode-insiders"},
		{"VSCodium", "VSCodium", ".vscode-oss"},
	} {
		userDir := filepath.Join(config, dist.configDir, "User")
		if info, err := os.Stat(userDir); err == nil && info.IsDir() {
			install := Install{Name: dist.name, UserDir: userDir}
			if home != "" {
				install.ExtensionsDir = filepath.Join(home, dist.dotdir, "extensions")
			}
			installs = append(installs, install)
		}
	}
	return installs
}

// Source is an immutable snapshot safe for concurrent use.
type Source struct {
	settings       map[string]json.RawMessage
	rawBindings    []json.RawMessage
	recent         []session.RecentEntry
	recentSkipped  int
	settingsCount  int
	bindingsCount  int
	themeLabel     string
	themePath      string
	builtinThemeID string
	problems       []string
}

// Preview describes the supported data in a snapshot. The caller owns Problems.
type Preview struct {
	Recent         int // Importable recent folders, up to [session.RecentLimit].
	Settings       int
	Keybindings    int
	ThemeLabel     string
	ThemeAvailable bool
	Problems       []string
}

// Preview returns a copy of the summary, including an independent Problems slice.
func (s *Source) Preview() Preview {
	return Preview{
		Recent:         min(len(s.recent), session.RecentLimit),
		Settings:       s.settingsCount,
		Keybindings:    s.bindingsCount,
		ThemeLabel:     s.themeLabel,
		ThemeAvailable: s.themePath != "" || s.builtinThemeID != "",
		Problems:       slices.Clone(s.problems),
	}
}

// Read inspects default-profile data. Missing optional files are empty and
// failures are reported per file in Preview. Cancellation discards the snapshot.
func Read(ctx context.Context, in Install, goos string) (*Source, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &Source{}
	if in.UserDir == "" {
		return s, nil
	}
	readSourceFile(s, in.UserDir, "settings.json", '{', &s.settings)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	readSourceFile(s, in.UserDir, "keybindings.json", '[', &s.rawBindings)
	s.settingsCount = len(mapSettings(s.settings, goos))
	bindings, _ := mapKeybindings(s.rawBindings, goos)
	s.bindingsCount = len(bindings)
	readRecent(ctx, s, in.UserDir, goos)
	readTheme(ctx, s, in.ExtensionsDir)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s, nil
}

func readSourceFile[T any](s *Source, dir, name string, opener byte, target *T) {
	var decoded T
	err := readJSONC(filepath.Join(dir, name), opener, &decoded)
	if err == nil {
		*target = decoded
	} else if !errors.Is(err, fs.ErrNotExist) {
		s.addProblem(name, err)
	}
}

func (s *Source) addProblem(name string, err error) {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	s.problems = append(s.problems, filepath.ToSlash(name)+": "+err.Error())
}

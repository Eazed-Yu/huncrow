// Package colortheme manages the workbench's built-in, imported, and custom
// color themes independently of the UI toolkit.
package colortheme

import (
	"cmp"
	"slices"
	"strings"
)

// Mode selects the appearance of dual-mode themes.
type Mode int

const (
	ModeSystem Mode = iota
	ModeLight
	ModeDark
)

// Kind describes the schemes a theme provides.
type Kind string

const (
	KindDual  Kind = "dual"
	KindLight Kind = "light"
	KindDark  Kind = "dark"
)

// Syntax holds code token colors. Confine mutation of a shared Syntax to one
// goroutine.
type Syntax struct {
	Keyword  Color `json:"keyword"`
	Function Color `json:"function"`
	Type     Color `json:"type"`
	String   Color `json:"string"`
	Number   Color `json:"number"`
	Comment  Color `json:"comment"`
	Punct    Color `json:"punct"`
	Field    Color `json:"field"`
}

// Scheme is a complete appearance palette. Confine mutation of a shared
// Scheme to one goroutine.
type Scheme struct {
	Dark bool

	Base, Chrome, Elev Color
	Line, Guide        Color
	Text, Text2, Text3 Color
	Hover, Select      Color
	CurLine            Color
	Accent, AccentText Color
	OnAccent           Color
	Added, Modified    Color
	Deleted, ErrSoft   Color
	Warning, WarnSoft  Color
	Info, InfoSoft     Color
	Hint, HintSoft     Color
	Shadow             Color

	Syntax Syntax
	ANSI   [16]Color
}

// Theme describes a built-in, imported, or custom theme. Callers own their
// copies, including their schemes, and must confine mutations to one goroutine.
type Theme struct {
	ID       string
	Name     string
	Author   string
	Source   string
	Kind     Kind
	Light    *Scheme
	Dark     *Scheme
	FilePath string
}

// Warning describes a nonfatal problem while loading user themes. Confine
// mutation of a shared Warning to one goroutine.
type Warning struct {
	File string
	Msg  string
}

// Resolved contains the active theme and concrete palette. The caller owns
// this value and must confine mutations to one goroutine.
type Resolved struct {
	Theme  Theme
	Scheme Scheme
	Dark   bool
}

// DefaultID is the default built-in theme ID.
const DefaultID = "huncrow"

// Registry holds built-in and user themes and supports concurrent use after
// construction. Construct a new Registry when user themes reload.
type Registry struct {
	themes []Theme
}

// NewRegistry adds valid user themes to the built-ins. The first theme with a
// given ID wins, and IDs are compared case-insensitively.
func NewRegistry(user []Theme) *Registry {
	themes := Builtin()
	builtinCount := len(themes)
	for _, entry := range user {
		if !validRegistryTheme(entry) {
			continue
		}
		if _, exists := findRegistryTheme(themes, entry.ID); exists {
			continue
		}
		entry = cloneTheme(entry)
		if entry.Light != nil {
			entry.Light.Dark = false
		}
		if entry.Dark != nil {
			entry.Dark.Dark = true
		}
		themes = append(themes, entry)
	}
	slices.SortFunc(themes[builtinCount:], func(a, b Theme) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return &Registry{themes: themes}
}

func validRegistryTheme(theme Theme) bool {
	if strings.TrimSpace(theme.ID) == "" {
		return false
	}
	switch theme.Kind {
	case KindDual:
		return theme.Light != nil && theme.Dark != nil
	case KindLight:
		return theme.Light != nil && theme.Dark == nil
	case KindDark:
		return theme.Dark != nil && theme.Light == nil
	default:
		return false
	}
}

// List returns copies of all themes in display order, built-ins followed by
// user themes sorted by name and ID.
func (r *Registry) List() []Theme {
	return cloneThemes(r.themes)
}

// Lookup finds a theme by ID, ignoring case, and returns a copy.
func (r *Registry) Lookup(id string) (Theme, bool) {
	theme, ok := findRegistryTheme(r.themes, id)
	return cloneTheme(theme), ok
}

func findRegistryTheme(themes []Theme, id string) (Theme, bool) {
	for _, theme := range themes {
		if strings.EqualFold(theme.ID, id) {
			return theme, true
		}
	}
	return Theme{}, false
}

// Resolve selects a scheme for the requested mode and applies customizations.
// A missing theme ID falls back to DefaultID. Single-scheme themes always use
// their only scheme.
func (r *Registry) Resolve(themeID string, mode Mode, systemDark bool, customizations map[string]string) Resolved {
	theme, ok := r.Lookup(themeID)
	if !ok {
		theme = cloneTheme(builtinThemes[0])
	}
	dark := mode == ModeDark || mode != ModeLight && systemDark
	scheme := theme.Light
	if theme.Kind == KindDark || theme.Kind == KindDual && dark {
		scheme = theme.Dark
	}
	return Resolved{Theme: theme, Scheme: ApplyCustomizations(*scheme, customizations), Dark: scheme.Dark}
}

func cloneThemes(themes []Theme) []Theme {
	clones := make([]Theme, len(themes))
	for i, theme := range themes {
		clones[i] = cloneTheme(theme)
	}
	return clones
}

func cloneTheme(theme Theme) Theme {
	if theme.Light != nil {
		light := *theme.Light
		theme.Light = &light
	}
	if theme.Dark != nil {
		dark := *theme.Dark
		theme.Dark = &dark
	}
	return theme
}

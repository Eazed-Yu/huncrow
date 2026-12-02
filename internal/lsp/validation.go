package lsp

import (
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/settings"
)

// ValidationCode identifies why a user server entry is invalid.
type ValidationCode int

const (
	ValidOK ValidationCode = iota
	InvalidName
	NameTaken
	CommandRequired
	FileTypesRequired
	InvalidFileType
	InvalidEnv
	InvalidSettingsJSON
	InvalidInitOptionsJSON
)

// ValidateServer checks entry under name. oldName is its current key (empty
// when adding), and user holds the current entries. Pass the existing key as
// oldName when editing a built-in server, including its first override.
func ValidateServer(name, oldName string, entry settings.LSPServer, user map[string]settings.LSPServer) ValidationCode {
	if strings.TrimSpace(name) == "" {
		return InvalidName
	}
	builtin := isBuiltinKey(name)
	if _, exists := user[name]; name != oldName && (exists || builtin) {
		return NameTaken
	}
	field, _ := entry.Validate()
	switch field {
	case "command":
		return CommandRequired
	case "fileTypes":
		return InvalidFileType
	case "env":
		return InvalidEnv
	case "settings":
		return InvalidSettingsJSON
	case "initializationOptions":
		return InvalidInitOptionsJSON
	}
	if !builtin {
		if len(entry.Command) == 0 {
			return CommandRequired
		}
		if len(entry.FileTypes) == 0 && !slices.ContainsFunc(entry.Languages, isBuiltinLanguage) {
			return FileTypesRequired
		}
	}
	return ValidOK
}

func isBuiltinLanguage(lang string) bool {
	return slices.ContainsFunc(builtinSpecs[:], func(spec ServerSpec) bool {
		return slices.Contains(spec.Languages, lang)
	})
}

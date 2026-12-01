package cli

import "errors"

// ShouldDetach always reports false on Windows.
func ShouldDetach(func(string) string, bool) bool { return false }

// Detach returns an error because relaunching in a new session is Unix-only.
func Detach(string, []string) error { return errors.ErrUnsupported }

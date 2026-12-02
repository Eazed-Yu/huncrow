//go:build !windows

package fileassoc

import "errors"

func updateRegistration(bool, registration) error { return errors.ErrUnsupported }

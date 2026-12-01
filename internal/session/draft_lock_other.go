//go:build !darwin && !linux && !windows

package session

import (
	"errors"
	"os"
)

func lockDraftFile(*os.File) error { return errors.ErrUnsupported }

func unlockDraftFile(*os.File) error { return errors.ErrUnsupported }

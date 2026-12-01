package vscodeimport

import (
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/keymap"
)

func TestVSCodeActionsExist(t *testing.T) {
	actions := keymap.Actions()
	for command, action := range vscodeActions {
		if !slices.Contains(actions, action) {
			t.Errorf("%s maps to unknown action %s", command, action)
		}
	}
}

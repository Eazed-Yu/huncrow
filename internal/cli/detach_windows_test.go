package cli

import (
	"errors"
	"testing"
)

func TestDetachWindows(t *testing.T) {
	if ShouldDetach(func(string) string { return "" }, false) {
		t.Error("Windows parent should not detach")
	}
	if err := Detach("huncrow.exe", nil); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Detach() error = %v, want %v", err, errors.ErrUnsupported)
	}
}

//go:build darwin && !ios && manual

package fileassoc

import (
	"os"
	"testing"
)

// TestDarwinDefaultStatusManual reads the actual default applications.
func TestDarwinDefaultStatusManual(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := NewDefaulter(cfg).Status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("status: %+v", got)
}

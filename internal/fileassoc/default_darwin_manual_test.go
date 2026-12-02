//go:build darwin && !ios && manual

package fileassoc

import (
	"os"
	"strings"
	"testing"
)

// TestDarwinDefaultStatusManual reads the system associations for mygo.json.
func TestDarwinDefaultStatusManual(t *testing.T) {
	data, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := loadDarwinFrameworks(); err != nil {
		t.Fatal(err)
	}
	defer darwinAutoreleasePool()()
	for _, ext := range cfg.Extensions() {
		kind, err := darwinTypeForExtension(ext)
		if err != nil {
			t.Errorf(".%s: %v", ext, err)
			continue
		}
		dynamic := strings.HasPrefix(strings.ToLower(kind.identifier), "dyn.")
		t.Logf(".%s: uti=%q audiovisual=%t dynamic=%t skipSet=%t handler=%q",
			ext, kind.identifier, kind.audiovisual, dynamic, kind.audiovisual || dynamic, darwinDefaultBundleID(kind.identifier))
	}
}

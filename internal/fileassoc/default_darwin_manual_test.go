//go:build darwin && !ios && manual

package fileassoc

import (
	"os"
	"strings"
	"testing"

	"github.com/ebitengine/purego/objc"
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
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(objc.RegisterName("sharedWorkspace"))
	if workspace == 0 {
		t.Fatal("NSWorkspace shared workspace unavailable")
	}
	seen := make(map[string]struct{})
	backend := darwinDefaultBackend{
		bundleID: cfg.Identifier,
		readType: func(ext string) (darwinContentType, error) {
			kind, err := darwinReadType(workspace, ext)
			if err == nil {
				skip := kind.audiovisual || strings.EqualFold(kind.defaultBundleID, cfg.Identifier)
				if !skip {
					uti := strings.ToLower(kind.identifier)
					_, skip = seen[uti]
					seen[uti] = struct{}{}
				}
				t.Logf(".%s: uti=%q audiovisual=%t skipWhenSettingAll=%t handler=%q",
					ext, kind.identifier, kind.audiovisual, skip, kind.defaultBundleID)
			}
			return kind, err
		},
	}
	for _, association := range cfg.Associations {
		t.Log(association.Name)
		backend.cfg.Associations = []Association{association}
		groups, err := backend.groupStatuses(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		group := groups[0]
		t.Logf("default=%d total=%d pending=%d", group.Default, group.Total, group.Pending)
	}
}

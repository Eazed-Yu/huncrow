package fileassoc

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestAppConfig checks the associations of the app's mygo.json, and that
// the macOS Info.plist, whose CFBundleDocumentTypes replace those mygo
// derives from fileAssociations, lists the same ones.
func TestAppConfig(t *testing.T) {
	config, err := os.ReadFile("../../mygo.json")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(config)
	if err != nil {
		t.Fatal(err)
	}
	as := cfg.Associations
	if len(as) == 0 {
		t.Fatal("no fileAssociations")
	}
	seen := map[string]bool{}
	for _, a := range as {
		if a.Name == "" || a.MimeType == "" || !strings.Contains(a.MimeType, "/") {
			t.Errorf("association %v needs a name and a MIME type", a.Ext)
		}
		for _, ext := range a.Ext {
			if ext == "" || ext != strings.ToLower(ext) || strings.ContainsAny(ext, "./ ") {
				t.Errorf("bad extension %q", ext)
			}
			if seen[ext] {
				t.Errorf("extension %q listed twice", ext)
			}
			seen[ext] = true
		}
	}

	var c struct {
		MacOS struct {
			InfoPlist struct {
				ImportedTypes []struct {
					Identifier string `json:"UTTypeIdentifier"`
					Tags       struct {
						Extensions []string `json:"public.filename-extension"`
					} `json:"UTTypeTagSpecification"`
				} `json:"UTImportedTypeDeclarations"`
				DocumentTypes []struct {
					Name       string   `json:"CFBundleTypeName"`
					Rank       string   `json:"LSHandlerRank"`
					Extensions []string `json:"CFBundleTypeExtensions"`
				} `json:"CFBundleDocumentTypes"`
			} `json:"infoPlist"`
		} `json:"macos"`
	}
	if err := json.Unmarshal(config, &c); err != nil {
		t.Fatal(err)
	}
	// Types declared for extensions macOS has none for, so that their
	// default app can be set (a dynamic type can't).
	declared := map[string]bool{}
	for _, ty := range c.MacOS.InfoPlist.ImportedTypes {
		if !strings.HasPrefix(ty.Identifier, "com.huncrow.type.") || len(ty.Tags.Extensions) == 0 {
			t.Errorf("imported type %q needs a com.huncrow.type. identifier and extensions", ty.Identifier)
		}
		for _, ext := range ty.Tags.Extensions {
			if !seen[ext] || declared[ext] {
				t.Errorf("imported type %s: extension %q is not in fileAssociations or declared twice", ty.Identifier, ext)
			}
			declared[ext] = true
		}
	}
	var mac []Association
	for _, d := range c.MacOS.InfoPlist.DocumentTypes {
		if len(d.Extensions) == 0 {
			continue // folders and other content types
		}
		if d.Rank != "Default" {
			t.Errorf("%s: LSHandlerRank %q, want Default", d.Name, d.Rank)
		}
		mac = append(mac, Association{Ext: d.Extensions, Name: d.Name})
	}
	if len(mac) != len(as) {
		t.Fatalf("Info.plist lists %d document types with extensions, fileAssociations %d", len(mac), len(as))
	}
	for i := range as {
		if mac[i].Name != as[i].Name || !slices.Equal(mac[i].Ext, as[i].Ext) {
			t.Errorf("Info.plist type %d is %s %v, fileAssociations %s %v", i, mac[i].Name, mac[i].Ext, as[i].Name, as[i].Ext)
		}
	}
}

func TestParse(t *testing.T) {
	cfg, err := Parse([]byte(`{"name":"App","identifier":"com.ex-ample.app","fileAssociations":[{"ext":["GO"],"name":"Go","mimeType":"text/x-go"},{"ext":["c","h"],"name":"C","mimeType":"text/x-csrc"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Extensions(); !slices.Equal(got, []string{"go", "c", "h"}) {
		t.Errorf("Extensions = %v", got)
	}
	if got := cfg.ProgID("Go"); got != "com.example.app.go" {
		t.Errorf("ProgID = %q", got)
	}
	if _, err := Parse([]byte(`{"fileAssociations":[{"name":"x"}]}`)); err == nil {
		t.Error("an association without extensions parsed")
	}
	if cfg, err := Parse([]byte(`{}`)); err != nil || cfg.Associations != nil {
		t.Errorf("Parse({}) = %v, %v", cfg, err)
	}
}

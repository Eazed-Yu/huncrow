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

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
					Types      []string `json:"LSItemContentTypes"`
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
	tagged := map[string][]string{} // type -> extensions
	declared := map[string]bool{}
	for _, ty := range c.MacOS.InfoPlist.ImportedTypes {
		if !strings.HasPrefix(ty.Identifier, "com.huncrow.type.") || len(ty.Tags.Extensions) == 0 {
			t.Errorf("imported type %q needs a com.huncrow.type. identifier and extensions", ty.Identifier)
		}
		for _, ext := range ty.Tags.Extensions {
			if !seen[ext] || declared[ext] || videoExtensions[ext] {
				t.Errorf("imported type %s: extension %q is not in fileAssociations, declared twice or video", ty.Identifier, ext)
			}
			declared[ext] = true
		}
		tagged[ty.Identifier] = ty.Tags.Extensions
	}
	for ext, ty := range systemTypes {
		tagged[ty] = append(tagged[ty], ext)
	}

	// The document types: those of all files (Alternate), then one per
	// association, in order, claiming types that cover its extensions.
	var mac []Association
	claimed := map[string]string{}
	for _, d := range c.MacOS.InfoPlist.DocumentTypes {
		if d.Rank == "Alternate" {
			for _, ext := range d.Extensions {
				if !videoExtensions[ext] {
					t.Errorf("%s: Alternate extension %q", d.Name, ext)
				}
			}
			continue
		}
		if len(d.Extensions) > 0 || len(d.Types) == 0 {
			t.Errorf("%s: list LSItemContentTypes, not CFBundleTypeExtensions", d.Name)
		}
		if d.Rank != "Owner" && d.Rank != "Default" {
			t.Errorf("%s: LSHandlerRank %q, want Owner or Default", d.Name, d.Rank)
		}
		var exts []string
		for _, ty := range d.Types {
			if other, ok := claimed[ty]; ok {
				t.Errorf("%s and %s both claim %s", other, d.Name, ty)
			}
			claimed[ty] = d.Name
			if tagged[ty] == nil && !thirdPartyTypes[ty] {
				t.Errorf("%s: unknown type %s", d.Name, ty)
			}
			exts = append(exts, tagged[ty]...)
		}
		mac = append(mac, Association{Ext: exts, Name: d.Name})
	}
	if len(mac) != len(as) {
		t.Fatalf("Info.plist lists %d document types for associations, fileAssociations %d", len(mac), len(as))
	}
	for i, a := range as {
		if mac[i].Name != a.Name {
			t.Errorf("Info.plist type %d is %s, fileAssociations %s", i, mac[i].Name, a.Name)
		}
		for _, ext := range a.Ext {
			if !videoExtensions[ext] && !slices.Contains(mac[i].Ext, ext) {
				t.Errorf("%s: no type in Info.plist covers .%s", a.Name, ext)
			}
		}
		for _, ext := range mac[i].Ext {
			if !slices.Contains(a.Ext, ext) {
				t.Errorf("%s: Info.plist covers .%s, which is not in fileAssociations", a.Name, ext)
			}
		}
	}
}

// systemTypes are the types macOS declares for extensions in mygo.json.
var systemTypes = map[string]string{
	"py": "public.python-script", "js": "com.netscape.javascript-source", "mjs": "com.netscape.javascript-source",
	"java": "com.sun.java-source", "swift": "public.swift-source", "c": "public.c-source", "h": "public.c-header",
	"cpp": "public.c-plus-plus-source", "cc": "public.c-plus-plus-source", "cxx": "public.c-plus-plus-source",
	"hpp": "public.c-plus-plus-header", "hh": "public.c-plus-plus-header", "hxx": "public.c-plus-plus-header",
	"php": "public.php-script", "rb": "public.ruby-script", "sh": "public.shell-script", "bash": "public.bash-script",
	"zsh": "public.zsh-script", "ksh": "public.ksh-script", "yaml": "public.yaml", "yml": "public.yaml",
	"json": "public.json", "md": "net.daringfireball.markdown", "markdown": "net.daringfireball.markdown",
	"css": "public.css", "diff": "public.patch-file", "patch": "public.patch-file", "r": "com.apple.rez-source",
	"mk": "public.make-source", "mak": "public.make-source",
}

// thirdPartyTypes are declared by other apps for extensions Huncrow also
// declares its own type for; whichever the system picks, Huncrow claims it.
var thirdPartyTypes = map[string]bool{
	"com.microsoft.typescript": true, "org.iso.sql": true, "public.protobuf-source": true,
	"public.toml": true, "com.microsoft.ini": true,
}

// videoExtensions are TypeScript extensions macOS takes for MPEG transport
// streams, which Huncrow only lists as an Alternate handler.
var videoExtensions = map[string]bool{"ts": true, "mts": true}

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

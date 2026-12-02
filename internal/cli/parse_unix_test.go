//go:build darwin || linux

package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParseOtherURISchemeAsPath(t *testing.T) {
	wd := t.TempDir()
	arg := "https://example.test/report.go"
	want := Request{Missing: []string{wd + "/" + arg}}
	if got, err := Parse([]string{arg}, wd); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Parse(%q) = %#v, %v, want %#v", arg, got, err, want)
	}
}

func TestParseUnixPathKinds(t *testing.T) {
	wd := t.TempDir()
	writeCLIFile(t, wd, "note:8:2")
	for _, link := range [][2]string{
		{"file-link", "note:8:2"},
		{"folder-link", "."},
		{"missing-link", "missing"},
		{"device-link", os.DevNull},
	} {
		if err := os.Symlink(link[1], filepath.Join(wd, link[0])); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-g", "file-link:2", "note:8:2", "folder-link", "missing-link", "device-link", "note:8:2/child", "--", "note:8:2"}
	req, err := Parse(args, wd)
	want := Request{
		Folders: []string{filepath.Join(wd, "folder-link")},
		Files: []Target{
			{Path: filepath.Join(wd, "file-link"), Line: 2},
			{Path: filepath.Join(wd, "note:8:2")},
		},
		Missing: []string{filepath.Join(wd, "missing-link"), filepath.Join(wd, "device-link"), filepath.Join(wd, "note:8:2/child")},
	}
	if err != nil || !reflect.DeepEqual(req, want) {
		t.Fatalf("Parse() = %#v, %v, want %#v", req, err, want)
	}
}

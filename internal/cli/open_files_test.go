package cli

import (
	"path/filepath"
	"testing"
)

func TestArgumentOpenFiles(t *testing.T) {
	wd := t.TempDir()
	for _, name := range []string{"example.GO", "location.go", "unassociated.txt", "undelivered.go", "unparsed.go"} {
		writeCLIFile(t, wd, name)
	}
	path := filepath.Join(wd, "example.GO")
	uri := localFileURL(path)
	args := []string{"example.GO", uri.String(), filepath.FromSlash("./example.GO"), "-g", "location.go:4:2", "unassociated.txt", "undelivered.go"}
	req, err := Parse(args, wd)
	if err != nil {
		t.Fatal(err)
	}
	pending := req.ArgumentOpenFiles(append(args, "unparsed.go"), wd, []string{"go"})
	if pending == nil {
		t.Fatal("ArgumentOpenFiles missed all expected callbacks")
	}
	unclean := wd + string(filepath.Separator) + filepath.FromSlash("./example.GO")
	for _, callback := range []string{unclean, path, path} {
		if !pending.Consume(callback) {
			t.Errorf("Consume(%q) missed an argument callback", callback)
		}
	}
	for _, name := range []string{"example.GO", "location.go", "unassociated.txt", "unparsed.go"} {
		if pending.Consume(filepath.Join(wd, name)) {
			t.Errorf("Consume(%q) suppressed an independent open", name)
		}
	}
	pending.Clear()
	if pending.Consume(filepath.Join(wd, "undelivered.go")) {
		t.Error("Consume suppressed a later open after argument delivery ended")
	}
	if unpackaged := req.ArgumentOpenFiles(args, wd, nil); unpackaged.Consume(path) {
		t.Error("Consume suppressed an open from an unpackaged build")
	}
}

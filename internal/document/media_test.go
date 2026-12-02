package document

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/workspace"
)

func TestLoadMediaKindsAndDecodeBinary(t *testing.T) {
	for _, tc := range []struct {
		ext  string
		data string
		kind Kind
	}{
		{"MP4", "\x00\x00\x00\x14ftyp", Video},
		{"m4v", "\x00\x00\x00\x14ftyp", Video},
		{"mov", "\x00\x00\x00\x14ftyp", Video},
		{"3gp", "\x00\x00\x00\x14ftyp", Video},
		{"webm", "\x1a\x45\xdf\xa3", Video},
		{"mkv", "\x1a\x45\xdf\xa3", Video},
		{"avi", "RIFF\x00\x00\x00\x00AVI ", Video},
		{"ogv", "OggS", Video},
		{"mp3", "ID3", Audio},
		{"wav", "RIFF\x00\x00\x00\x00WAVE", Audio},
		{"ogg", "OggS", Audio},
		{"oga", "OggS", Audio},
		{"flac", "fLaC", Audio},
		{"m4a", "\x00\x00\x00\x14ftyp", Audio},
		{"m4b", "\x00\x00\x00\x14ftyp", Audio},
		{"aac", "\xff\xf9", Audio},
	} {
		t.Run(tc.ext, func(t *testing.T) {
			path := writeFixture(t, "media."+tc.ext, tc.data)
			loaded, err := Load(path, LoadOptions{})
			if err != nil {
				t.Fatal(err)
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			want := Doc{
				Path: path, Kind: tc.kind, ReadOnly: true,
				Stamp: Stamp{Size: int64(len(tc.data)), ModTime: info.ModTime()},
			}
			assertMediaDoc(t, loaded, want)
			decoded, err := Decode(path, []byte(tc.data), LoadOptions{})
			if err != nil {
				t.Fatal(err)
			}
			assertMediaDoc(t, decoded, Doc{Kind: Binary})
			assertNotMedia(t, tc.ext)
		})
	}
}

func assertMediaDoc(t *testing.T, got *Doc, want Doc) {
	t.Helper()
	if !reflect.DeepEqual(*got, want) {
		t.Errorf("document = %+v, want %+v", got, want)
	}
}

func assertNotMedia(t *testing.T, ext string) {
	t.Helper()
	const plain = "plain text\r\n"
	path := writeFixture(t, "wrong."+ext, plain)
	doc, err := Load(path, LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != Text || doc.Text != "plain text\n" || doc.Stamp != fixtureStamp(t, path) {
		t.Errorf("Load with wrong signature = %+v", doc)
	}
	assertDecodeMatchesLoad(t, path, plain, LoadOptions{}, doc)
}

func TestLoadMediaAlternateSignatures(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		kind Kind
	}{
		{"moov.mov", "....moov", Video},
		{"mdat.mov", "....mdat", Video},
		{"wide.mov", "....wide", Video},
		{"free.mov", "....free", Video},
		{"skip.mov", "....skip", Video},
		{"frame.mp3", "\xff\xe0", Audio},
		{"tagged.flac", "ID3", Audio},
		{"tagged.aac", "ID3", Audio},
		{"adts.aac", "\xff\xf0", Audio},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, tc.name, tc.data)
			doc, err := Load(path, LoadOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if doc.Kind != tc.kind {
				t.Errorf("Load kind = %v, want %v", doc.Kind, tc.kind)
			}
		})
	}
}

func TestLoadMediaNearMisses(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		kind Kind
	}{
		{"offset.mp4", "ftyp", Text},
		{"legacy.mp4", "....moov", Text},
		{"short.mov", "....moo", Text},
		{"short.mkv", "\x1a\x45\xdf", Text},
		{"wrong.avi", "RIFF....WAVE", Text},
		{"short.wav", "RIFF....WAV", Text},
		{"fake.wav", "FAKE....WAVE", Text},
		{"short.ogv", "Ogg", Text},
		{"short.mp3", "\xff", Text},
		{"invalid.mp3", "\xff\xdf", Text},
		{"invalid.aac", "\xff\xf2", Text},
		{"wrong.mp4", "\x00\x00\x00\x14foo!", Binary},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, tc.name, tc.data)
			doc, err := Load(path, LoadOptions{})
			if err != nil {
				t.Fatal(err)
			}
			stamp := fixtureStamp(t, path)
			stamp.lossy = doc.Lossy
			if doc.Kind != tc.kind || doc.Stamp != stamp {
				t.Errorf("Load with wrong signature = %+v, want kind %v with a hash", doc, tc.kind)
			}
			assertDecodeMatchesLoad(t, path, tc.data, LoadOptions{}, doc)
		})
	}
}

func TestLoadMediaAboveSizeLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		kind Kind
	}{
		{"clip.avi", "RIFF....AVI ", Video},
		{"sound.wav", "RIFF....WAVE", Audio},
		{"renamed.mp4", "just text", TooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFixture(t, tc.name, tc.data)
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			ws, err := workspace.Open(filepath.Dir(path), workspace.Options{})
			if err != nil {
				t.Fatal(err)
			}
			const limit = 1
			options := LoadOptions{MaxSize: limit}
			for _, file := range []File{{Path: path}, {Path: tc.name, Workspace: ws}} {
				doc, err := file.Load(options)
				if err != nil {
					t.Fatal(err)
				}
				stamp := Stamp{Size: int64(len(tc.data)), ModTime: info.ModTime()}
				if file.Workspace != nil {
					stamp.WorkspaceTarget = tc.name
				}
				assertMediaDoc(t, doc, Doc{Path: file.Path, Kind: tc.kind, ReadOnly: true, Stamp: stamp})
				if got, err := file.Check(doc.Stamp); err != nil || got != Unchanged {
					t.Errorf("Check = (%v, %v), want unchanged", got, err)
				}
			}
			decoded, err := Decode(tc.name, []byte(tc.data), options)
			if err != nil {
				t.Fatal(err)
			}
			assertMediaDoc(t, decoded, Doc{Kind: TooLarge, ReadOnly: true})
		})
	}
}

func TestCheckMediaMetadata(t *testing.T) {
	for _, scoped := range []bool{false, true} {
		name := "ordinary"
		if scoped {
			name = "workspace"
		}
		t.Run(name, func(t *testing.T) {
			path := writeFixture(t, "sound.ogg", "OggSoriginal")
			setFixtureTime(t, path, time.Unix(1_700_000_000, 0))
			file := File{Path: path}
			if scoped {
				ws, err := workspace.Open(filepath.Dir(path), workspace.Options{})
				if err != nil {
					t.Fatal(err)
				}
				file.Path = filepath.Base(path)
				file.Workspace = ws
			}
			doc, err := file.Load(LoadOptions{})
			if err != nil {
				t.Fatal(err)
			}
			check := func(want State) {
				t.Helper()
				if got, err := file.Check(doc.Stamp); err != nil || got != want {
					t.Errorf("Check = (%v, %v), want %v", got, err, want)
				}
			}
			check(Unchanged)
			if err := os.WriteFile(path, []byte("OggSmodified"), 0o600); err != nil {
				t.Fatal(err)
			}
			setFixtureTime(t, path, doc.Stamp.ModTime)
			check(Unchanged)
			if runtime.GOOS != "windows" {
				// A metadata comparison still works when only writes are permitted.
				if err := os.Chmod(path, 0o200); err != nil {
					t.Fatal(err)
				}
			}
			setFixtureTime(t, path, doc.Stamp.ModTime.Add(time.Hour))
			check(Modified)
			if err := os.Truncate(path, doc.Stamp.Size+1); err != nil {
				t.Fatal(err)
			}
			setFixtureTime(t, path, doc.Stamp.ModTime)
			check(Modified)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			check(Deleted)
		})
	}
}

func TestCheckWorkspaceMediaTarget(t *testing.T) {
	path := writeFixture(t, "first.bin", "OggS")
	dir := filepath.Dir(path)
	second := filepath.Join(dir, "second.bin")
	if err := os.WriteFile(second, []byte("OggS"), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Unix(1_700_000_000, 0)
	setFixtureTime(t, path, when)
	setFixtureTime(t, second, when)
	link := filepath.Join(dir, "sound.ogg")
	if err := os.Symlink(filepath.Base(path), link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip(err)
		}
		t.Fatal(err)
	}
	ws, err := workspace.Open(dir, workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	file := File{Path: filepath.Base(link), Workspace: ws}
	doc, err := file.Load(LoadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Kind != Audio || doc.Stamp.WorkspaceTarget != "first.bin" {
		t.Fatalf("Load = %+v, want audio at the resolved original target", doc)
	}
	relink := func(target string) {
		t.Helper()
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	relink(filepath.Base(second))
	if state, err := file.Check(doc.Stamp); state != Modified || err != nil {
		t.Errorf("Check with changed target = (%v, %v), want modified", state, err)
	}
	relink(writeFixture(t, "outside.ogg", "OggS"))
	if _, err := file.Load(LoadOptions{}); !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Errorf("Load external target = %v, want workspace scope error", err)
	}
	if state, err := file.Check(doc.Stamp); state != Modified || !errors.Is(err, workspace.ErrOutsideWorkspace) {
		t.Errorf("Check external target = (%v, %v), want modified with workspace scope error", state, err)
	}
}

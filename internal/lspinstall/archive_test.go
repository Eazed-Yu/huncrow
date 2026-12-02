package lspinstall

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type archiveTestEntry struct {
	name, body, target string
	mode               fs.FileMode
}

func TestArchiveFormats(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz", "gz"} {
		t.Run(format, func(t *testing.T) {
			const executable = "bin/server"
			entries := []archiveTestEntry{{name: executable, body: "test server", mode: 0755}}
			if format != "gz" {
				entries = append(entries, archiveTestEntry{name: "lib/support", body: "extra data", mode: 0644})
			}
			data := archiveFixture(t, format, entries)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if agent := r.UserAgent(); agent != "Huncrow" {
					t.Errorf("User-Agent = %q", agent)
				}
				if r.URL.Path == "/" {
					http.Redirect(w, r, "/asset", http.StatusFound)
					return
				}
				_, _ = w.Write(data)
			}))
			defer server.Close()

			staging := archiveTestStaging(t)
			var progress []Progress
			a := fixtureAsset(server.URL, format, executable, data)
			if err := installArchive(t.Context(), server.Client(), a, staging, func(p Progress) {
				progress = append(progress, p)
			}); err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				checkExtractedEntry(t, staging, entry)
			}
			checkArchiveProgress(t, progress, int64(len(data)))
			checkNoArchiveDownload(t, staging)
		})
	}
}

func TestArchiveChecksumMismatch(t *testing.T) {
	data := archiveFixture(t, "gz", []archiveTestEntry{{body: "server"}})
	server := serveArchiveFixture(data)
	defer server.Close()
	staging := archiveTestStaging(t)
	a := fixtureAsset(server.URL, "gz", "server", []byte("other content"))
	if err := installArchive(t.Context(), server.Client(), a, staging, nil); !errors.Is(err, ErrChecksum) {
		t.Fatalf("installArchive: %v, want ErrChecksum", err)
	}
	checkNoArchiveDownload(t, staging)
	if entries, err := os.ReadDir(staging); err != nil || len(entries) != 0 {
		t.Fatalf("staging contains %v, error %v", entries, err)
	}
}

func TestArchiveDownloadCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-req.Context().Done()
	}))
	defer server.Close()
	staging := archiveTestStaging(t)
	a := fixtureAsset(server.URL, "gz", "server", []byte("unused"))
	err := installArchive(ctx, server.Client(), a, staging, func(p Progress) {
		if p.Stage == StageDownload && p.Done > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("installArchive: %v, want context.Canceled", err)
	}
	checkNoArchiveDownload(t, staging)
}

func TestArchiveRejectsUnsafePaths(t *testing.T) {
	for _, tc := range []struct {
		name, format string
		extra        []archiveTestEntry
	}{
		{"zip slip", "zip", []archiveTestEntry{{name: "../outside", body: "outside", mode: 0644}}},
		{"tar slip", "tar.gz", []archiveTestEntry{{name: "../outside", body: "outside", mode: 0644}}},
		{"absolute", "zip", []archiveTestEntry{{name: "/outside", body: "outside", mode: 0644}}},
		{"windows absolute", "zip", []archiveTestEntry{{name: "C:/outside", body: "outside", mode: 0644}}},
		{"backslash", "zip", []archiveTestEntry{{name: `..\outside`, body: "outside", mode: 0644}}},
		{"zip outside link", "zip", []archiveTestEntry{{name: "link", target: "../outside"}}},
		{"tar outside link", "tar.gz", []archiveTestEntry{{name: "link", target: "../outside"}}},
		{"absolute link", "tar.gz", []archiveTestEntry{{name: "link", target: "/outside"}}},
		{"link chain", "tar.gz", []archiveTestEntry{{name: "bin/up", target: ".."}, {name: "bin/link", target: "up/../outside"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staging := archiveTestStaging(t)
			outside := filepath.Join(filepath.Dir(staging), "outside")
			if err := os.WriteFile(outside, []byte("untouched"), 0600); err != nil {
				t.Fatal(err)
			}
			entries := append([]archiveTestEntry{{name: "bin/server", body: "test server", mode: 0755}}, tc.extra...)
			data := archiveFixture(t, tc.format, entries)
			server := serveArchiveFixture(data)
			defer server.Close()
			a := fixtureAsset(server.URL, tc.format, "bin/server", data)
			if err := installArchive(t.Context(), server.Client(), a, staging, nil); err == nil {
				t.Fatal("unsafe archive was accepted")
			}
			if contents, err := os.ReadFile(outside); err != nil || string(contents) != "untouched" {
				t.Fatalf("outside file = %q, error %v", contents, err)
			}
		})
	}
}

func TestArchivePreservesRelativeSymlinks(t *testing.T) {
	for _, format := range []string{"zip", "tar.gz"} {
		t.Run(format, func(t *testing.T) {
			const target = "../lib/npm-cli.js"
			data := archiveFixture(t, format, []archiveTestEntry{
				{name: "bin/npm", target: target},
				{name: "bin/npm-alias", target: "npm"},
				{name: "lib/npm-cli.js", body: "npm fixture", mode: 0755},
			})
			server := serveArchiveFixture(data)
			defer server.Close()
			staging := archiveTestStaging(t)
			a := fixtureAsset(server.URL, format, "bin/npm-alias", data)
			err := installArchive(t.Context(), server.Client(), a, staging, nil)
			if runtime.GOOS == "windows" {
				if err == nil || !strings.Contains(err.Error(), "unsupported on Windows") {
					t.Fatalf("installArchive: %v, want Windows symlink error", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if link, err := os.Readlink(filepath.Join(staging, "bin", "npm")); err != nil || link != target {
				t.Fatalf("relative symlink target = %q, error %v", link, err)
			}
			if body, err := os.ReadFile(filepath.Join(staging, "bin", "npm-alias")); err != nil || string(body) != "npm fixture" {
				t.Fatalf("symlink chain read = %q, error %v", body, err)
			}
		})
	}
}

func archiveTestStaging(t *testing.T) string {
	t.Helper()
	staging := filepath.Join(t.TempDir(), "content")
	if err := os.Mkdir(staging, 0700); err != nil {
		t.Fatal(err)
	}
	return staging
}

func serveArchiveFixture(data []byte) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(data)
	}))
}

func fixtureAsset(url, format, executable string, data []byte) asset {
	return asset{url, fmt.Sprintf("%x", sha256.Sum256(data)), format, executable, int64(len(data))}
}

func checkExtractedEntry(t *testing.T, staging string, entry archiveTestEntry) {
	t.Helper()
	path := filepath.Join(staging, filepath.FromSlash(entry.name))
	if body, err := os.ReadFile(path); err != nil || string(body) != entry.body {
		t.Fatalf("read %s = %q, error %v", entry.name, body, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if mode := info.Mode().Perm(); mode != entry.mode {
			t.Errorf("mode of %s = %o, want %o", entry.name, mode, entry.mode)
		}
	}
}

func checkArchiveProgress(t *testing.T, events []Progress, size int64) {
	t.Helper()
	if len(events) < 4 || events[0] != (Progress{Stage: StageDownload, Total: size}) {
		t.Fatalf("progress events = %+v", events)
	}
	var done int64
	for _, event := range events[:len(events)-2] {
		if event.Stage != StageDownload || event.Done < done || event.Total != size {
			t.Fatalf("invalid download progress %+v after %d bytes", event, done)
		}
		done = event.Done
	}
	if done != size || events[len(events)-2].Stage != StageVerify || events[len(events)-1].Stage != StageExtract {
		t.Fatalf("progress events = %+v, want download of %d bytes, verify, extract", events, size)
	}
}

func checkNoArchiveDownload(t *testing.T, staging string) {
	t.Helper()
	children, err := os.ReadDir(filepath.Dir(staging))
	if err != nil || len(children) != 1 || children[0].Name() != filepath.Base(staging) {
		t.Fatalf("staging parent contains %v, error %v", children, err)
	}
}

func archiveFixture(t *testing.T, format string, entries []archiveTestEntry) []byte {
	t.Helper()
	var target bytes.Buffer
	if format == "zip" {
		writeZipFixture(t, &target, entries)
		return target.Bytes()
	}
	gz := gzip.NewWriter(&target)
	if format == "gz" {
		if _, err := gz.Write([]byte(entries[0].body)); err != nil {
			t.Fatal(err)
		}
	} else {
		writeTarFixture(t, gz, entries)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return target.Bytes()
}

func writeZipFixture(t *testing.T, target *bytes.Buffer, entries []archiveTestEntry) {
	t.Helper()
	writer := zip.NewWriter(target)
	for _, entry := range entries {
		header := &zip.FileHeader{Name: entry.name}
		header.SetMode(entry.mode)
		body := entry.body
		if entry.target != "" {
			header.SetMode(fs.ModeSymlink | 0777)
			body = entry.target
		}
		out, err := writer.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := out.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeTarFixture(t *testing.T, target *gzip.Writer, entries []archiveTestEntry) {
	t.Helper()
	writer := tar.NewWriter(target)
	for _, entry := range entries {
		header := &tar.Header{Name: entry.name, Mode: int64(entry.mode), Size: int64(len(entry.body))}
		if entry.target != "" {
			header.Typeflag = tar.TypeSymlink
			header.Linkname = entry.target
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := writer.Write([]byte(entry.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

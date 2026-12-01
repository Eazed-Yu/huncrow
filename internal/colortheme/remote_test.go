package colortheme

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	openVSXFixturePath     = "/open/api/pub/theme"
	marketplaceFixturePath = "/market/_apis/public/gallery/publishers/pub/vsextensions/theme/latest/vspackage"
)

func TestFetchRemoteDirectJSON(t *testing.T) {
	base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.RequestURI() {
		case "/Dawn.JSON?token=a%2Fb":
			http.Redirect(w, r, "/themes/download", http.StatusFound)
		case "/themes/download":
			_, _ = io.WriteString(w, `{"include":"parts/base.json", "tokenColors":"../syntax.tmTheme", "colors":{"editor.background":"#fcfcfc"}}`)
		case "/themes/parts/base.json":
			_, _ = io.WriteString(w, `{"type":"light", "include":"../common.json"}`)
		case "/themes/common.json":
			_, _ = io.WriteString(w, `{"colors":{"terminal.ansiRed":"#13579b"}}`)
		case "/syntax.tmTheme":
			_, _ = io.WriteString(w, exampleTextMateTheme)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})
	dir := t.TempDir()
	themes, err := FetchRemote(t.Context(), base+"/Dawn.JSON?token=a%2Fb", dir, &FetchOptions{Client: client})
	if err != nil || len(themes) != 1 {
		t.Fatalf("FetchRemote = %+v, %v", themes, err)
	}
	theme := themes[0]
	if theme.ID != "user:dawn" || theme.Kind != KindLight || theme.Light == nil || filepath.Dir(theme.FilePath) != dir {
		t.Fatalf("theme = %+v", theme)
	}
	scheme := theme.Light
	if scheme.Base.Hex() != "#fcfcfc" || scheme.ANSI[1].Hex() != "#13579b" || scheme.Syntax.Function.Hex() != "#334455" {
		t.Fatalf("scheme = %+v", scheme)
	}
	checkImportedThemes(t, dir, themes)
}

func TestFetchRemoteDirectVSIX(t *testing.T) {
	archive := remoteThemePack(t)
	gzipArchive := gzipThemeVSIX(t, archive)
	base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain.VSIX":
			_, _ = w.Write(archive)
		case "/wrapper.vsix":
			_, _ = w.Write(gzipArchive)
		case "/content-encoding.vsix":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gzipArchive)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})
	for _, name := range []string{"plain.VSIX", "wrapper.vsix", "content-encoding.vsix"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			themes, err := FetchRemote(t.Context(), base+"/"+name, dir, &FetchOptions{Client: client})
			if err != nil || len(themes) != 4 {
				t.Fatalf("FetchRemote = %+v, %v", themes, err)
			}
			checkImportedThemes(t, dir, themes)
		})
	}
}

func TestFetchRemoteOpenVSXAndSlugs(t *testing.T) {
	archive := remoteThemePack(t)
	base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case openVSXFixturePath:
			_, _ = fmt.Fprintf(w, `{"files":{"download":%q}}`, "../../pack/package")
		case "/open/pack/package":
			_, _ = w.Write(archive)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})
	options := remoteFixtureOptions(base, client)
	for _, test := range []struct {
		input string
		want  []string
	}{
		{"pub.theme", []string{"Dark", "Ocean Sky Dark", "Ocean Sky", "Last"}},
		{"https://marketplace.visualstudio.com/items?itemName=pub.theme", []string{"Dark", "Ocean Sky Dark", "Ocean Sky", "Last"}},
		{"https://open-vsx.org/extension/pub/theme", []string{"Dark", "Ocean Sky Dark", "Ocean Sky", "Last"}},
		{"vscodethemes.com/e/pub.theme/ocean-sky", []string{"Ocean Sky", "Dark", "Ocean Sky Dark", "Last"}},
		{"vscodethemes.com/e/pub.theme/oceanskyd", []string{"Ocean Sky Dark", "Dark", "Ocean Sky", "Last"}},
		{"vscodethemes.com/e/pub.theme/no-match", []string{"Dark", "Ocean Sky Dark", "Ocean Sky", "Last"}},
	} {
		t.Run(test.input, func(t *testing.T) {
			dir := t.TempDir()
			themes, err := FetchRemote(t.Context(), test.input, dir, options)
			var names []string
			for _, theme := range themes {
				names = append(names, theme.Name)
			}
			if err != nil || !slices.Equal(names, test.want) {
				t.Fatalf("FetchRemote = %v, %v, want %v", names, err, test.want)
			}
			checkImportedThemes(t, dir, themes)
		})
	}
}

func TestFetchRemoteMarketplaceFallback(t *testing.T) {
	archive := remoteThemePack(t)
	for _, failure := range []string{"discovery", "metadata", "download", "archive"} {
		t.Run(failure, func(t *testing.T) {
			var openCalls, marketCalls atomic.Int32
			base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case openVSXFixturePath:
					openCalls.Add(1)
					switch failure {
					case "discovery":
						http.NotFound(w, r)
					case "metadata":
						_, _ = io.WriteString(w, `{"files":{}}`)
					default:
						_, _ = fmt.Fprintf(w, `{"files":{"download":"http://%s/open/package.vsix"}}`, r.Host)
					}
				case "/open/package.vsix":
					if failure == "download" {
						http.NotFound(w, r)
					} else {
						_, _ = io.WriteString(w, "invalid archive")
					}
				case marketplaceFixturePath:
					marketCalls.Add(1)
					if openCalls.Load() != 1 {
						t.Error("Marketplace requested before OpenVSX")
					}
					_, _ = w.Write(archive)
				default:
					t.Errorf("unexpected request %s", r.URL)
					http.NotFound(w, r)
				}
			})
			dir := t.TempDir()
			themes, err := FetchRemote(t.Context(), "pub.theme", dir, remoteFixtureOptions(base, client))
			if err != nil || len(themes) != 4 || marketCalls.Load() != 1 {
				t.Fatalf("FetchRemote = %+v, %v, Marketplace calls = %d", themes, err, marketCalls.Load())
			}
		})
	}
}

func TestFetchRemoteDoesNotFallBackOnCancelOrStorageError(t *testing.T) {
	archive := remoteThemePack(t)
	for _, cancelImport := range []bool{true, false} {
		t.Run(fmt.Sprintf("cancel=%t", cancelImport), func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case openVSXFixturePath:
					if cancelImport {
						cancel()
						w.WriteHeader(http.StatusServiceUnavailable)
					} else {
						_, _ = io.WriteString(w, `{"files":{"download":"/pack.vsix"}}`)
					}
				case "/pack.vsix":
					_, _ = w.Write(archive)
				default:
					t.Errorf("unexpected request %s", r.URL)
					http.NotFound(w, r)
				}
			})
			dir := filepath.Join(t.TempDir(), "themes")
			if !cancelImport {
				if err := os.WriteFile(dir, []byte("keep"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			themes, err := FetchRemote(ctx, "pub.theme", dir, remoteFixtureOptions(base, client))
			if err == nil || cancelImport && !errors.Is(err, context.Canceled) || themes != nil {
				t.Fatalf("FetchRemote = %+v, %v", themes, err)
			}
			if cancelImport {
				if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("themes directory after cancellation: %v", err)
				}
			} else if data, err := os.ReadFile(dir); err != nil || string(data) != "keep" {
				t.Fatalf("storage failure changed existing file: %q, %v", data, err)
			}
		})
	}
}

func TestFetchRemoteRejectsUnsafeReferencesAndFailedSources(t *testing.T) {
	base, client := remoteTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/absolute.json":
			_, _ = io.WriteString(w, `{"include":"//other.invalid/parts.json"}`)
		case "/redirect.json":
			_, _ = io.WriteString(w, `{"tokenColors":"to-other"}`)
		case "/to-other":
			http.Redirect(w, r, "http://other.invalid/parts.tmTheme", http.StatusFound)
		case "/broken.json":
			_, _ = io.WriteString(w, `{"name":"Missing theme fields"}`)
		case openVSXFixturePath:
			w.WriteHeader(http.StatusBadGateway)
		case marketplaceFixturePath:
			w.WriteHeader(http.StatusNotFound)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	})
	for _, test := range []struct {
		input string
		want  []string
	}{
		{base + "/absolute.json", []string{"expected a relative theme URL"}},
		{base + "/redirect.json", []string{"same origin"}},
		{base + "/broken.json", []string{"missing VS Code theme fields"}},
		{"pub.theme", []string{"OpenVSX", "HTTP 502", "Marketplace", "HTTP 404"}},
	} {
		t.Run(test.input, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "themes")
			themes, err := FetchRemote(t.Context(), test.input, dir, remoteFixtureOptions(base, client))
			if err == nil || themes != nil {
				t.Fatalf("FetchRemote = %+v, %v", themes, err)
			}
			for _, want := range test.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want %q", err, want)
				}
			}
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("themes directory after failed import: %v", err)
			}
		})
	}
}

func checkImportedThemes(t *testing.T, dir string, themes []Theme) {
	t.Helper()
	reloaded, warnings := LoadDir(dir)
	if len(warnings) != 0 || len(reloaded) != len(themes) {
		t.Fatalf("reloaded %d themes with warnings %v, want %d themes", len(reloaded), warnings, len(themes))
	}
	for _, theme := range themes {
		index := slices.IndexFunc(reloaded, func(item Theme) bool { return item.ID == theme.ID })
		if index < 0 || !reflect.DeepEqual(reloaded[index], theme) {
			t.Errorf("theme %q did not round trip", theme.ID)
		}
	}
}

func remoteThemePack(t *testing.T) []byte {
	t.Helper()
	return makeThemeVSIX(t, map[string]string{
		vsixManifest: `{"publisher":"pub", "contributes":{"themes":[
			{"label":"Dark", "path":"themes/dark.json"},
			{"label":"Ocean Sky Dark", "path":"themes/midnight.json"},
			{"label":"Ocean Sky", "path":"themes/dawn.json"},
			{"label":"Last", "path":"themes/last.json"}]}}`,
		"extension/themes/dark.json":     `{"type":"dark"}`,
		"extension/themes/midnight.json": `{"type":"dark"}`,
		"extension/themes/dawn.json":     `{"type":"light"}`,
		"extension/themes/last.json":     `{"type":"light"}`,
	})
}

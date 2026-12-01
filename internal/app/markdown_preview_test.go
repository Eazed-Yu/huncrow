package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/fsutil"
	mdpkg "github.com/Licoy/huncrow/internal/markdown"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestMarkdownPreviewLocalSVG(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := New(Options{})
	w.ws, w.wsCtx = ws, t.Context()
	tab := makeEditorTab(1, filepath.Join(ws.Root(), "README.md"), "![badge](badge.SVG)")
	load := w.markdownOptions(&theme.Dark, tab).LoadImage

	const badge = `<?xml version="1.0" encoding="UTF-8"?>
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 18 10">
  <style>.badge { fill: url(#shade); }</style>
  <defs>
    <linearGradient id="shade"><stop stop-color="#345"/><stop offset="1" stop-color="#abc"/></linearGradient>
    <path id="tile" d="M0 0H18V10H0Z"/>
  </defs>
  <use class="badge" xlink:href="#tile"/>
</svg>`
	const legacy = "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><svg viewBox=\"0 0 1 1\"><title>Caf\xe9</title><rect width=\"1\" height=\"1\"/></svg>"
	for name, svg := range map[string]string{"badge.SVG": badge, "legacy.svg": legacy} {
		writeMarkdownSVG(t, filepath.Join(ws.Root(), name), svg)
		src, err := load(name)
		if bitmap, ok := src.(*ui.Bitmap); err != nil || !ok || bitmap == nil {
			t.Fatalf("load %q: got %T, err = %v; want a bitmap", name, src, err)
		}
	}
}

func TestMarkdownPreviewSVGRejections(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := New(Options{})
	w.ws, w.wsCtx = ws, t.Context()
	tab := makeEditorTab(1, filepath.Join(ws.Root(), "README.md"), "")
	load := w.markdownOptions(&theme.Light, tab).LoadImage

	outside := filepath.Join(t.TempDir(), "outside.svg")
	writeMarkdownSVG(t, outside, `<svg viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`)
	writeMarkdownSVG(t, filepath.Join(ws.Root(), "wide.svg"), `<svg width="4097" height="1"/>`)
	writeMarkdownSVG(t, filepath.Join(ws.Root(), "area.svg"), `<svg width="2049" height="2048"/>`)
	large := filepath.Join(ws.Root(), "large.svg")
	writeMarkdownSVG(t, large, `<svg viewBox="0 0 1 1"/>`)
	if err := os.Truncate(large, (8<<20)+1); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(ws.Root(), "dir.svg"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		source string
		want   error
	}{
		{"wide.svg", mdpkg.ErrPreviewImageLimit},
		{"area.svg", mdpkg.ErrPreviewImageLimit},
		{"large.svg", mdpkg.ErrPreviewImageLimit},
		{"dir.svg", fsutil.ErrNotRegular},
		{"https://example.test/image.svg", mdpkg.ErrPreviewImageLocal},
		{outside, workspace.ErrOutsideWorkspace},
	} {
		if src, err := load(tc.source); src != nil || !errors.Is(err, tc.want) {
			t.Errorf("load %q: got %T, err = %v; want nil source and %v", tc.source, src, err, tc.want)
		}
	}
	t.Run("outside symlink", func(t *testing.T) {
		if err := os.Symlink(outside, filepath.Join(ws.Root(), "link.svg")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if src, err := load("link.svg"); src != nil || !errors.Is(err, workspace.ErrOutsideWorkspace) {
			t.Fatalf("load symlink: got %T, err = %v; want nil source and %v", src, err, workspace.ErrOutsideWorkspace)
		}
	})
}

func writeMarkdownSVG(t *testing.T, path, svg string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
}

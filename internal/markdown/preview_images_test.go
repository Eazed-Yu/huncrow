package markdown

import (
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/workspace"
)

func TestMarkdownPreviewImageLimits(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	putPreviewPNG(t, filepath.Join(ws.Root(), "photo.png"), 4, 3)
	putPreviewPNG(t, filepath.Join(ws.Root(), "wide.png"), previewImageSide+1, 1)
	large := filepath.Join(ws.Root(), "large.png")
	if err := os.WriteFile(large, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(large, previewImageBytes+1); err != nil {
		t.Fatal(err)
	}
	loader := NewPreviewImages(t.Context(), ws, filepath.Join(ws.Root(), "readme.md"))
	var bounds image.Rectangle
	var calls int
	use := func(img image.Image) { bounds = img.Bounds(); calls++ }
	if err := loader.Load("./photo.png", use); err != nil || bounds.Dx() != 4 || bounds.Dy() != 3 {
		t.Fatalf("local image %v: %v", bounds, err)
	}
	for _, tc := range []struct {
		src  string
		want error
	}{
		{"wide.png", ErrPreviewImageLimit},
		{"large.png", ErrPreviewImageLimit},
		{".", fsutil.ErrNotRegular},
		{"https://example.test/image.png", ErrPreviewImageLocal},
		{filepath.Join(t.TempDir(), "photo.png"), workspace.ErrOutsideWorkspace},
	} {
		if err := loader.Load(tc.src, use); !errors.Is(err, tc.want) {
			t.Errorf("load %q: %v, want %v", tc.src, err, tc.want)
		}
	}
	if calls != 1 {
		t.Fatal("invalid sources reached the preview")
	}
}

func TestMarkdownPreviewImageRequestBudget(t *testing.T) {
	ws, err := workspace.Open(t.TempDir(), workspace.Options{})
	if err != nil {
		t.Fatal(err)
	}
	putPreviewPNG(t, filepath.Join(ws.Root(), "photo.png"), 1, 1)
	loader := NewPreviewImages(t.Context(), ws, filepath.Join(ws.Root(), "doc.md"))
	for range previewImageCount {
		if err := loader.Load("photo.png", func(image.Image) {}); err != nil {
			t.Fatal(err)
		}
	}
	if err := loader.Load("photo.png", func(image.Image) {}); !errors.Is(err, ErrPreviewImageLimit) {
		t.Fatalf("image count beyond the budget: %v", err)
	}
}

func putPreviewPNG(t *testing.T, path string, width, height int) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(f, image.NewGray(image.Rect(0, 0, width, height))), f.Close()); err != nil {
		t.Fatal(err)
	}
}

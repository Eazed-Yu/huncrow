package markdown

import (
	"bytes"
	"context"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"sync"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"

	"github.com/Licoy/huncrow/internal/fsutil"
	"github.com/Licoy/huncrow/internal/workspace"
)

const (
	previewImageBytes  = 8 << 20
	previewTotalBytes  = 32 << 20
	previewImagePixels = 4 << 20
	previewTotalPixels = 16 << 20
	previewImageSide   = 4096
	previewImageCount  = 24
)

var (
	ErrPreviewImageLimit = errors.New("markdown: image preview resource limit reached")
	ErrPreviewImageLocal = errors.New("markdown: image must be a local workspace file")
	previewQueue         = make(chan struct{}, 2*previewImageCount)
	previewWorkers       = make(chan struct{}, 2)
)

// PreviewImages is a concurrent-safe image loader for one preview's cache.
type PreviewImages struct {
	ctx      context.Context
	ws       *workspace.Workspace
	document string
	mu       sync.Mutex
	requests int
	bytes    int
	pixels   int
}

func NewPreviewImages(ctx context.Context, ws *workspace.Workspace, document string) *PreviewImages {
	return &PreviewImages{ctx: ctx, ws: ws, document: document}
}

// Load admits bounded work and decodes a single raster image. The standard
// GIF decoder reads only the first frame.
func (p *PreviewImages) Load(source string, use func(image.Image)) error {
	kind, path := ResolveAsset(p.document, source)
	if p.ws == nil || kind != AssetLocal || path == "" {
		return ErrPreviewImageLocal
	}
	if err := p.reserve(1, 0, 0); err != nil {
		return err
	}
	select {
	case previewQueue <- struct{}{}:
		defer func() { <-previewQueue }()
	default:
		return ErrPreviewImageLimit
	}
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	case previewWorkers <- struct{}{}:
		defer func() { <-previewWorkers }()
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	data, err := readPreviewImage(p.ws, path)
	if err != nil {
		return err
	}
	if err := p.reserve(0, len(data), 0); err != nil {
		return err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if config.Width <= 0 || config.Height <= 0 || config.Width > previewImageSide ||
		config.Height > previewImageSide || config.Width*config.Height > previewImagePixels {
		return ErrPreviewImageLimit
	}
	if err := p.reserve(0, 0, config.Width*config.Height); err != nil {
		return err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if err := p.ctx.Err(); err != nil {
		return err
	}
	use(img)
	return nil
}

func (p *PreviewImages) reserve(requests, bytes, pixels int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.requests+requests > previewImageCount || p.bytes+bytes > previewTotalBytes ||
		p.pixels+pixels > previewTotalPixels {
		return ErrPreviewImageLimit
	}
	p.requests += requests
	p.bytes += bytes
	p.pixels += pixels
	return nil
}

func readPreviewImage(ws *workspace.Workspace, path string) (_ []byte, err error) {
	root, name, err := ws.FileRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	file, info, err := fsutil.OpenRegular(root, name)
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if info.Size() > previewImageBytes {
		return nil, ErrPreviewImageLimit
	}
	data, err := io.ReadAll(io.LimitReader(file, previewImageBytes+1))
	if len(data) > previewImageBytes {
		return nil, ErrPreviewImageLimit
	}
	return data, err
}

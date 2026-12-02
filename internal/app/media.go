package app

import (
	"context"
	"image"
	"image/draw"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/media"
)

type mediaAudio interface {
	Player() *audio.Player
	Format() string
	Close() error
}

type tabMedia struct {
	animation       *ui.VideoPlayer
	video           *ui.VideoPlayer
	audio           mediaAudio
	offAudioEnd     func()
	loading         bool
	resumeAnimation bool
	seek            float64
	dragging        bool
}

func (t *docTab) isPlaybackMedia() bool {
	return t.kind == kindVideo || t.kind == kindAudio || t.kind == kindImage && t.animated
}

func releaseMedia(t *docTab) {
	m := t.media
	t.media = tabMedia{}
	if m.animation != nil {
		m.animation.Pause()
		m.animation.Close()
	}
	if m.video != nil {
		m.video.Pause()
		m.video.Close()
	}
	if m.audio != nil {
		if m.offAudioEnd != nil {
			m.offAudioEnd()
		}
		m.audio.Player().Pause()
		go closeMediaAudio(m.audio)
	}
}

func closeMediaAudio(a mediaAudio) {
	if err := a.Close(); err != nil {
		slog.Error("close audio preview", "error", err)
	}
}

type preparedPreview struct {
	img            ui.ImageSource
	animation      ui.VideoDecoder
	audio          mediaAudio
	stopAudioClose func() bool
}

func prepareAudioPreview(ctx context.Context, path string) (*preparedPreview, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	a, err := media.OpenAudio(path)
	if err != nil {
		return nil, err
	}
	return pendingAudioPreview(ctx, a), nil
}

func pendingAudioPreview(ctx context.Context, a mediaAudio) *preparedPreview {
	// The window may close without running its queued update. Cancellation
	// closes the audio unless the main thread has already taken ownership.
	return &preparedPreview{audio: a, stopAudioClose: context.AfterFunc(ctx, func() { closeMediaAudio(a) })}
}

func (p *preparedPreview) takeAudio() mediaAudio {
	if p == nil || p.audio == nil || !p.stopAudioClose() {
		return nil
	}
	a := p.audio
	p.audio = nil
	return a
}

func (p *preparedPreview) discardAudio() {
	if a := p.takeAudio(); a != nil {
		go closeMediaAudio(a)
	}
}

type webPDecoder struct{ *media.WebPAnimation }

func (d webPDecoder) Next() (ui.VideoFrame, error) {
	img, delay, err := d.WebPAnimation.Next()
	return ui.VideoFrame{Image: img, Duration: delay}, err
}

func prepareImagePreview(path string, doc *document.Doc) *preparedPreview {
	p := &preparedPreview{}
	if len(doc.Data) == 0 {
		return p
	}
	p.img, _ = ui.DecodeImage(doc.Data)
	if !doc.Animated {
		return p
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".gif":
		p.animation, _ = ui.NewGIFDecoder(doc.Data)
	case ".png", ".apng":
		p.animation, _ = ui.NewAPNGDecoder(doc.Data)
	case ".webp":
		anim, err := media.NewWebPAnimation(doc.Data)
		if err != nil {
			break
		}
		d := webPDecoder{anim}
		first, err := d.Next()
		if err != nil {
			break
		}
		// The decoder reuses its canvas. Keep an independent first frame
		// in the bitmap even when later frames fail.
		rgba := image.NewRGBA(first.Image.Bounds())
		draw.Draw(rgba, rgba.Bounds(), first.Image, rgba.Bounds().Min, draw.Src)
		p.img = ui.NewBitmap(rgba)
		if d.Rewind() == nil {
			p.animation = d
		}
	}
	return p
}

func (w *Workbench) installMediaPreview(t *docTab, doc *document.Doc, p *preparedPreview) {
	switch doc.Kind {
	case document.Image:
		t.kind, t.img, t.imgW, t.imgH = kindImage, nil, doc.Width, doc.Height
		if p != nil {
			t.img = p.img
			if p.animation != nil {
				if player, err := ui.NewVideoPlayer(p.animation); err == nil {
					t.media.animation = player.SetLoop(true)
				}
			}
		}
	case document.Video:
		t.kind = kindVideo
		// MyGo hands the path off to the system media framework.
		if player, err := video.Open(t.path); err == nil {
			t.media.video = player
			player.Pause()
		}
	case document.Audio:
		t.kind = kindAudio
		if a := p.takeAudio(); a != nil {
			w.installAudioPreview(t, a)
		}
	}
}

func (w *Workbench) installAudioPreview(t *docTab, a mediaAudio) {
	t.media.audio = a
	player := a.Player()
	gen := t.loadGen
	t.media.offAudioEnd = player.OnEnd(func() {
		w.updateLive(func() {
			if t.loadGen == gen && t.media.audio == a && !t.media.dragging {
				t.media.seek = player.Position().Seconds()
			}
		})
	})
}

func (w *Workbench) syncMediaVisibility() {
	var visible [2]*docTab
	if !w.bottomOpen || !w.bottomMax {
		visible[0] = w.activeTabIn(0)
		if w.splitOpen {
			visible[1] = w.activeTabIn(1)
		}
	}
	for _, t := range w.tabs {
		t.media.setVisible(t == visible[0] || t == visible[1])
	}
}

func (m *tabMedia) setVisible(visible bool) {
	if visible {
		if m.resumeAnimation {
			m.animation.Play()
			m.resumeAnimation = false
		}
		return
	}
	if m.animation != nil && m.animation.Playing() {
		m.animation.Pause()
		m.resumeAnimation = true
	}
	if m.video != nil && m.video.Playing() {
		m.video.Pause()
	}
	if m.audio != nil && m.audio.Player().Playing() {
		m.audio.Player().Pause()
	}
	m.dragging = false
}

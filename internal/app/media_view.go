package app

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const mediaRefreshInterval = 250 * time.Millisecond

type mediaPlayback interface {
	Play()
	Pause()
	Playing() bool
	Position() time.Duration
	Duration() time.Duration
	Seek(time.Duration)
	Loop() bool
}

type mediaControls struct {
	mediaPlayback
	muted    bool
	setMuted func(bool)
	setLoop  func(bool)
}

func mediaTime(d time.Duration) string {
	s := int64(max(d, 0) / time.Second)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func mediaPlayButton(c *ui.Context, p mediaPlayback) {
	icon, label := icons.Play, locales.MediaPlay()
	if p.Playing() {
		icon, label = icons.Pause, locales.MediaPause()
	}
	IconButton{Icon: icon, Label: label}.Build(c).OnClick(func() {
		if p.Playing() {
			p.Pause()
		} else {
			p.Play()
		}
	})
}

func (w *Workbench) imageSurface(c *ui.Context, p *theme.Palette, t *docTab) {
	if player := t.media.animation; player != nil {
		frame := ui.Video(c, player).Fit(ui.ScaleDown).Grow(1).MinHeight(0).Label(t.name())
		if player.Err() == nil {
			return
		}
		frame.Hidden(true)
		releaseMedia(t)
	}
	if t.img != nil {
		ui.Image(c, t.img).Fit(ui.ScaleDown).Grow(1).MinHeight(0).Label(t.name())
		return
	}
	notice(c, p, icons.Image, locales.NoticeImageTitle(), locales.NoticeImageHint(), func() {
		w.openExternally(c, p, t)
	})
}

func (w *Workbench) videoPreview(c *ui.Context, p *theme.Palette, t *docTab) {
	if t.deleted {
		ui.Box(c).Grow(1).MinHeight(0)
		return
	}
	if t.media.loading {
		mediaLoading(c, p)
		return
	}
	player := t.media.video
	if player == nil {
		w.videoFailureNotice(c, p, t)
		return
	}
	ui.Column(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Gap(theme.Space12).Padding(theme.Space24).Clip().
		Children(func() {
			// The element also advances the native engine's loading state.
			frame := ui.Video(c, player).Fit(ui.ScaleDown).Grow(1).MinHeight(0).Label(t.name())
			switch {
			case player.Err() != nil:
				frame.Hidden(true)
				releaseMedia(t)
				w.videoFailureNotice(c, p, t)
			case !player.Ready():
				frame.Hidden(true)
				mediaLoading(c, p)
			default:
				showMediaControls(c, p, &t.media, mediaControls{
					mediaPlayback: player,
					muted:         player.Muted(),
					setMuted:      func(muted bool) { player.SetMuted(muted) },
					setLoop:       func(loop bool) { player.SetLoop(loop) },
				})
			}
		})
}

func mediaLoading(c *ui.Context, p *theme.Palette) {
	label := locales.MediaLoading()
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(theme.Space8).Role(ui.RoleStatus).Label(label).Children(func() {
		ui.Spinner(c).FontSize(theme.IconSize).TextColor(p.Text3)
		ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text3)
	})
}

func (w *Workbench) videoFailureNotice(c *ui.Context, p *theme.Palette, t *docTab) {
	notice(c, p, icons.Film, locales.NoticeVideoTitle(), locales.NoticeVideoHint(), func() {
		w.openExternally(c, p, t)
	})
}

func (w *Workbench) audioPreview(c *ui.Context, p *theme.Palette, t *docTab) {
	if t.deleted {
		ui.Box(c).Grow(1).MinHeight(0)
		return
	}
	if t.media.loading {
		mediaLoading(c, p)
		return
	}
	a := t.media.audio
	if a == nil {
		notice(c, p, icons.Music, locales.NoticeAudioTitle(), locales.NoticeAudioHint(), func() {
			w.openExternally(c, p, t)
		})
		return
	}
	player := a.Player()
	ui.Column(c).Grow(1).MinHeight(0).Center().Gap(theme.Space8).Padding(theme.Space24).Clip().Children(func() {
		ui.Icon(c, icons.Music).FontSize(theme.EmptyIconSize).TextColor(p.Text3)
		ui.Text(c, t.name()).FontSize(theme.FontTitle).FontWeight(theme.WeightSemibold).
			TextColor(p.Text2).TextAlign(ui.Center)
		ui.Text(c, locales.MediaAudioInfo(strings.ToUpper(a.Format()), mediaTime(player.Duration()))).
			FontSize(theme.FontSmall).TextColor(p.Text3).TextAlign(ui.Center)
		showMediaControls(c, p, &t.media, mediaControls{
			mediaPlayback: player,
			muted:         player.Volume() == 0,
			setMuted: func(muted bool) {
				if muted {
					player.SetVolume(0)
				} else {
					player.SetVolume(1)
				}
			},
			setLoop: func(loop bool) { player.SetLoop(loop) },
		})
	})
}

func showMediaControls(c *ui.Context, p *theme.Palette, tab *tabMedia, controls mediaControls) {
	if controls.Playing() {
		// Video also drives a frame for each picture. Refresh the controls
		// even for a video whose pictures are farther apart.
		c.After(mediaRefreshInterval)
	}
	ui.Row(c).WidthPercent(100).MaxWidth(theme.MediaControlsMaxWidth).AlignSelf(ui.Center).
		Gap(theme.Space8).Children(func() {
		mediaPlayButton(c.Key("media-play"), controls)
		duration, position := controls.Duration(), tab.syncPosition(controls)
		ui.Text(c, locales.MediaTime(mediaTime(position), mediaTime(duration))).
			FontSize(theme.FontSmall).TextColor(p.Text3).SingleLine().Shrink(0)
		mediaSeek(c.Key("media-seek"), tab, controls, duration)
		icon, label := icons.Volume, locales.MediaMute()
		if controls.muted {
			icon, label = icons.VolumeMuted, locales.MediaUnmute()
		}
		IconButton{Icon: icon, Label: label, On: controls.muted}.Build(c.Key("media-mute")).
			OnClick(func() { controls.setMuted(!controls.muted) })
		loop := controls.Loop()
		IconButton{Icon: icons.Repeat, Label: locales.MediaLoop(), On: loop}.Build(c.Key("media-loop")).
			OnClick(func() { controls.setLoop(!loop) })
	})
}

func (tab *tabMedia) syncPosition(controls mediaPlayback) time.Duration {
	if tab.dragging {
		return time.Duration(tab.seek * float64(time.Second))
	}
	position := controls.Position()
	tab.seek = position.Seconds()
	return position
}

func mediaSeek(c *ui.Context, tab *tabMedia, controls mediaPlayback, duration time.Duration) {
	slider := ui.Slider(c, &tab.seek, 0, max(duration.Seconds(), 0)).Grow(1).MinWidth(0).
		Label(locales.MediaSeek()).Disabled(duration <= 0)
	button, pressed := slider.PressedButton()
	tab.dragging = pressed && button == 0 && duration > 0
	if duration > 0 {
		slider.Cursor(ui.CursorPointer).OnChange(func() {
			controls.Seek(time.Duration(tab.seek * float64(time.Second)))
		})
	} else {
		slider.Cursor(ui.CursorDefault)
	}
}

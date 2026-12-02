package app

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"io"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/document"
)

func TestMediaTime(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "0:00"},
		{0, "0:00"},
		{59 * time.Second, "0:59"},
		{61 * time.Second, "1:01"},
		{time.Hour + 3*time.Minute + 9*time.Second, "1:03:09"},
	} {
		if got := mediaTime(tc.d); got != tc.want {
			t.Errorf("mediaTime(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
}

func TestWebPPreviewDecoder(t *testing.T) {
	p := prepareImagePreview("file.WebP", &document.Doc{Animated: true, Data: previewWebP(t)})
	decoder, ok := p.animation.(webPDecoder)
	if p.img == nil || !ok {
		t.Fatal("animated WebP needs an independent still frame and a decoder")
	}
	for i, want := range []time.Duration{25 * time.Millisecond, 75 * time.Millisecond} {
		frame, err := decoder.Next()
		if err != nil || frame.Image == nil || frame.Duration != want {
			t.Fatalf("frame %d = %v, %v, want an image for %v", i, frame.Duration, err, want)
		}
	}
	if _, err := decoder.Next(); err != io.EOF {
		t.Fatalf("end = %v, want EOF", err)
	}
	if got := decoder.Duration(); got != 100*time.Millisecond {
		t.Fatalf("duration = %v, want 100ms", got)
	}
	if err := decoder.Rewind(); err != nil {
		t.Fatal(err)
	}
	if frame, err := decoder.Next(); err != nil || frame.Duration != 25*time.Millisecond {
		t.Fatalf("first frame after rewind = %v, %v", frame.Duration, err)
	}
}

// This uses the 1x1 VP8L payloads in internal/media/webp_anim_test.go, with
// independent frames so the adapter's delay and rewind behavior are observable.
func previewWebP(t *testing.T) []byte {
	t.Helper()
	chunk := func(name string, payload []byte) []byte {
		data := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(payload)))
		data = append(data, payload...)
		if len(payload)%2 != 0 {
			data = append(data, 0)
		}
		return data
	}
	frame := func(delay byte, encoded string) []byte {
		bits, err := hex.DecodeString(encoded)
		if err != nil {
			t.Fatal(err)
		}
		header := make([]byte, 16)
		header[12], header[15] = delay, 2
		return chunk("ANMF", append(header, chunk("VP8L", bits)...))
	}
	return chunk("RIFF", slices.Concat(
		[]byte("WEBP"),
		chunk("VP8X", []byte{2, 0, 0, 0, 0, 0, 0, 0, 0, 0}),
		chunk("ANIM", make([]byte, 6)),
		frame(25, "2f000000000710fd8ffe0722a2ff01"),
		frame(75, "2f000000000710d1fffe0722a2ff01"),
	))
}

type audioCloseProbe struct {
	player *audio.Player
	calls  atomic.Int32
	closed chan struct{}
}

func newAudioCloseProbe() *audioCloseProbe {
	player := audio.NewSound(48000, 1, []float32{0}).NewPlayer()
	return &audioCloseProbe{player: player, closed: make(chan struct{})}
}

func (p *audioCloseProbe) Player() *audio.Player { return p.player }
func (p *audioCloseProbe) Format() string        { return "WAV" }
func (p *audioCloseProbe) Close() error {
	p.player.Close()
	if p.calls.Add(1) == 1 {
		close(p.closed)
	}
	return nil
}

func (p *audioCloseProbe) waitClosed(t *testing.T) {
	t.Helper()
	select {
	case <-p.closed:
		if n := p.calls.Load(); n != 1 {
			t.Fatalf("audio closed %d times, want once", n)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("audio was not closed")
	}
}

func TestDiscardStaleAudioPreview(t *testing.T) {
	for _, change := range []string{"closed tab", "new generation", "deleted during reload", "closed window"} {
		t.Run(change, func(t *testing.T) {
			w := newTestWorkbench(t, "")
			tab := &docTab{id: 1, kind: kindLoading, path: "song.wav"}
			w.tabs = []*docTab{tab}
			if change == "deleted during reload" {
				tab.kind = kindAudio
				w.load(tab, true)
				if tab.kind != kindAudio || !tab.media.loading {
					t.Fatal("reload lost the tab's media kind")
				}
			}
			before := snapshotReload(tab)
			a := newAudioCloseProbe()
			result := loadResult{doc: &document.Doc{Kind: document.Audio}, preview: pendingAudioPreview(w.ctx, a)}
			switch change {
			case "closed tab":
				w.dropTabs([]int{tab.id})
			case "new generation":
				tab.loadGen++
			case "deleted during reload":
				w.markDiskDeleted(tab, true)
				if tab.kind != kindAudio || !tab.deleted || tab.media.loading {
					t.Fatal("deletion during reload lost the tab's media kind")
				}
			case "closed window":
				w.shutdown()
				// The queued update may never run after the window closes.
				a.waitClosed(t)
			}
			w.finishReload(tab, before, result, false)
			a.waitClosed(t)
			if tab.media.audio != nil {
				t.Fatal("stale audio was assigned to the tab")
			}
		})
	}
}

func TestReleaseMediaWhenTabChanges(t *testing.T) {
	for _, change := range []string{"close", "replace preview", "replace with diff", "reload", "delete", "move", "shutdown"} {
		t.Run(change, func(t *testing.T) {
			w := newTestWorkbench(t, "")
			w.openWait = 0
			root := attachTestWorkspace(t, w, map[string]string{"next.txt": "next"})
			tab := &docTab{id: 1, kind: kindAudio, path: filepath.Join(root, "first.wav"), scope: w.ws, preview: true}
			w.tabs, w.active, w.nextID = []*docTab{tab}, tab.id, tab.id+1
			a := newAudioCloseProbe()
			ctx, cancel := context.WithCancel(w.ctx)
			defer cancel()
			pending := pendingAudioPreview(ctx, a)
			w.installMediaPreview(tab, &document.Doc{Kind: document.Audio}, pending)
			pending.discardAudio()
			switch change {
			case "close":
				w.closeTabs([]int{tab.id})
			case "replace preview":
				if next := w.openFile(filepath.Join(root, "next.txt"), true); next != tab {
					t.Fatal("expected reuse of the audio preview tab")
				}
			case "replace with diff":
				w.openDiffDoc("diff", &diffDoc{file: tab.path})
			case "reload":
				w.load(tab, true)
			case "delete":
				w.markDiskDeleted(tab, true)
			case "move":
				w.moved(tab.path, filepath.Join(root, "next.wav"))
			case "shutdown":
				w.shutdown()
			}
			if tab.media.audio != nil {
				t.Fatal("audio remained attached to the tab")
			}
			a.waitClosed(t)
		})
	}
}

func TestSplitPlaybackMediaLoadsIndependently(t *testing.T) {
	for _, tc := range []struct {
		kind     tabKind
		animated bool
	}{{kindImage, true}, {kindVideo, false}, {kindAudio, false}} {
		tab := &docTab{id: 1, kind: tc.kind, animated: tc.animated, path: filepath.Join(t.TempDir(), "preview")}
		w := setupSplitWorkbench(tab)
		w.openWait = 0
		if tc.kind == kindAudio {
			tab.media.audio = newAudioCloseProbe()
		} else {
			p := prepareImagePreview("image.webp", &document.Doc{Animated: true, Data: previewWebP(t)})
			player, err := ui.NewVideoPlayer(p.animation)
			if err != nil {
				t.Fatal(err)
			}
			if tc.animated {
				tab.media.animation = player
			} else {
				tab.media.video = player
			}
		}
		t.Cleanup(func() { releaseMedia(tab) })
		if canSharePeer(tab) {
			t.Fatalf("playback media kind %d can share a preview", tc.kind)
		}
		w.splitTab(tab.id)
		peer := w.activeTabIn(1)
		if peer == nil || peer.kind != kindLoading || peer.loadGen == tab.loadGen ||
			peer.media.animation != nil || peer.media.video != nil || peer.media.audio != nil {
			t.Fatalf("playback media kind %d was not independently loaded", tc.kind)
		}
	}
	if !canSharePeer(&docTab{kind: kindImage}) {
		t.Fatal("static images should still share their preview")
	}
}

func TestAnimationPausesWhileHidden(t *testing.T) {
	p := prepareImagePreview("image.webp", &document.Doc{Animated: true, Data: previewWebP(t)})
	player, err := ui.NewVideoPlayer(p.animation)
	if err != nil {
		t.Fatal(err)
	}
	tab := &docTab{id: 1, kind: kindImage, animated: true, media: tabMedia{animation: player}}
	other := &docTab{id: 2, kind: kindText}
	w := setupSplitWorkbench(tab, other)
	t.Cleanup(func() { releaseMedia(tab) })
	w.activate(other.id, false)
	w.syncMediaVisibility()
	if player.Playing() {
		t.Fatal("a hidden animation kept playing")
	}
	w.activate(tab.id, false)
	w.syncMediaVisibility()
	if !player.Playing() {
		t.Fatal("a visible animation did not resume")
	}
	player.Pause()
	w.activate(other.id, false)
	w.syncMediaVisibility()
	w.activate(tab.id, false)
	w.syncMediaVisibility()
	if player.Playing() {
		t.Fatal("a manually paused animation resumed")
	}
}

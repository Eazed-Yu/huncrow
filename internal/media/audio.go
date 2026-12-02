package media

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// ErrUnsupportedAudio reports a file that no registered decoder plays: an
// unrecognized format, or a recognized container whose stream fails to decode
// (such as Opus in Ogg). OpenAudio wraps it together with the decoder's error.
var ErrUnsupportedAudio = errors.New("media: unsupported audio format")

// Audio is an open audio file and its player. Its methods are safe to call
// concurrently.
type Audio struct {
	player *audio.Player
	format string
	stream *audioStream
}

// OpenAudio opens a file and creates a paused stream of its recognized format.
func OpenAudio(path string) (*Audio, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("media: open audio: %w", err)
	}
	// OpenStream uses the same two calls, but omits the decoder's format name.
	decoder, format, err := newDecoder(f)
	if err != nil {
		var pathErr *fs.PathError
		if !errors.As(err, &pathErr) {
			err = fmt.Errorf("%w: %w", ErrUnsupportedAudio, err)
		}
		return nil, errors.Join(fmt.Errorf("media: decode audio %q: %w", path, err), f.Close())
	}
	stream := &audioStream{Decoder: decoder, file: f, done: make(chan struct{})}
	return &Audio{player: audio.NewPlayer(stream), format: format, stream: stream}, nil
}

// Player returns the stream's playback controls.
func (a *Audio) Player() *audio.Player { return a.player }

// Format returns the name of the decoder selected by MyGo.
func (a *Audio) Format() string { return a.format }

// Close stops the player and waits for its stream to close the file.
// Repeated calls return the same close result.
func (a *Audio) Close() error {
	a.player.Close()
	<-a.stream.done
	return a.stream.err
}

// newDecoder recovers from panics in third-party decoders, which some raise
// on malformed input (oggvorbis indexes past truncated pages).
func newDecoder(f *os.File) (d audio.Decoder, format string, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, format, err = nil, "", fmt.Errorf("%w: decoder panic: %v", ErrUnsupportedAudio, r)
		}
	}()
	return audio.NewDecoder(f)
}

// MyGo calls Close on the decoder goroutine after its last read or seek.
type audioStream struct {
	audio.Decoder
	file *os.File
	done chan struct{}
	err  error
}

func (s *audioStream) Close() error {
	s.err = s.file.Close()
	close(s.done)
	return s.err
}

// Read ends the stream with an error instead of crashing the app when the
// decoder panics on malformed data.
func (s *audioStream) Read(buf []float32) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			n, err = 0, fmt.Errorf("media: audio decoder panic: %v", r)
		}
	}()
	return s.Decoder.Read(buf)
}

// SetPosition fails instead of crashing the app when the decoder panics.
func (s *audioStream) SetPosition(frame int64) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("media: audio decoder panic: %v", r)
		}
	}()
	return s.Decoder.SetPosition(frame)
}

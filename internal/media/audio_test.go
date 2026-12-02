package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
)

func TestOpenAudioWAV(t *testing.T) {
	a, err := OpenAudio(writeTestAudio(t, testWAV()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	if a.Format() != "wav" || a.Player().Duration() != 100*time.Millisecond {
		t.Fatalf("format = %q, duration = %v; want wav, 100ms", a.Format(), a.Player().Duration())
	}
	if a.Player().Playing() {
		t.Fatal("player started on open")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := a.Close(); err != nil {
				t.Errorf("concurrent Close: %v", err)
			}
		})
	}
	wg.Wait()
	if _, err := a.stream.file.Read(make([]byte, 1)); !errors.Is(err, fs.ErrClosed) {
		t.Errorf("file.Read after Close = %v; want fs.ErrClosed", err)
	}
}

func TestOpenAudioErrors(t *testing.T) {
	if a, err := OpenAudio(filepath.Join(t.TempDir(), "missing.wav")); a != nil || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("OpenAudio missing file = %v, %v; want fs.ErrNotExist", a, err)
	}
	badWAV := testWAV()[:13]
	_, _, decodeErr := audio.NewDecoder(bytes.NewReader(badWAV))
	if decodeErr == nil || errors.Is(decodeErr, audio.ErrFormat) {
		t.Fatalf("bad WAV fixture has wrong decoder error: %v", decodeErr)
	}
	tests := []struct {
		name string
		data []byte
		want []error
	}{
		{"unrecognized", []byte{0xc6, 0xd4, 0xa2, 0x8b, 0x34}, []error{ErrUnsupportedAudio, audio.ErrFormat}},
		{"empty", nil, []error{ErrUnsupportedAudio, io.EOF}},
		{"recognized but malformed", badWAV, []error{ErrUnsupportedAudio, decodeErr}},
		{"ogg without vorbis", append([]byte("OggS"), make([]byte, 60)...), []error{ErrUnsupportedAudio}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a, err := OpenAudio(writeTestAudio(t, tt.data))
			if a != nil {
				t.Fatalf("OpenAudio = %v, %v; want nil", a, err)
			}
			for _, want := range tt.want {
				if !errors.Is(err, want) {
					t.Fatalf("OpenAudio error %v; want errors.Is %v", err, want)
				}
			}
		})
	}
}

func writeTestAudio(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audio.bin")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func testWAV() []byte {
	const (
		sampleRate = 8000
		sampleSize = 2 // mono 16-bit PCM
		frames     = 800
	)
	wav := make([]byte, 44+frames*sampleSize)
	le := binary.LittleEndian
	copy(wav, "RIFF")
	le.PutUint32(wav[4:], uint32(len(wav)-8))
	copy(wav[8:], "WAVEfmt ")
	le.PutUint32(wav[16:], 16)
	le.PutUint16(wav[20:], 1) // PCM
	le.PutUint16(wav[22:], 1) // mono
	le.PutUint32(wav[24:], sampleRate)
	le.PutUint32(wav[28:], sampleRate*sampleSize)
	le.PutUint16(wav[32:], sampleSize)
	le.PutUint16(wav[34:], sampleSize*8)
	copy(wav[36:], "data")
	le.PutUint32(wav[40:], frames*sampleSize)
	return wav
}

type panicDecoder struct{ audio.Decoder }

func (panicDecoder) Read([]float32) (int, error) { panic("boom") }
func (panicDecoder) SetPosition(int64) error     { panic("boom") }

func TestAudioStreamRecoversDecoderPanics(t *testing.T) {
	s := &audioStream{Decoder: panicDecoder{}}
	if n, err := s.Read(make([]float32, 4)); n != 0 || err == nil {
		t.Fatalf("Read = %d, %v; want error", n, err)
	}
	if err := s.SetPosition(0); err == nil {
		t.Fatal("SetPosition = nil; want error")
	}
}

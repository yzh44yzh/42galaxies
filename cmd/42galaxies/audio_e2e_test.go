package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/yzh44yzh/42galaxies/internal/miditest"
	"github.com/yzh44yzh/42galaxies/internal/render"
)

const audioSampleRate = 48000

// writeTone makes a stereo WAV with a known audible interval, independent of
// FFmpeg's input generators. Both channels must be aligned together.
func writeTone(t *testing.T, path string, duration, toneStart, toneEnd float64) {
	t.Helper()

	frames := int(duration * audioSampleRate)
	data := make([]byte, 44+frames*4)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1) // PCM
	binary.LittleEndian.PutUint16(data[22:], 2) // stereo
	binary.LittleEndian.PutUint32(data[24:], audioSampleRate)
	binary.LittleEndian.PutUint32(data[28:], audioSampleRate*4)
	binary.LittleEndian.PutUint16(data[32:], 4)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], uint32(frames*4))

	for i := 0; i < frames; i++ {
		at := float64(i) / audioSampleRate
		var sample int16

		if at >= toneStart && at < toneEnd {
			sample = int16(8192 * math.Sin(2*math.Pi*440*at))
		}

		binary.LittleEndian.PutUint16(data[44+4*i:], uint16(sample))
		binary.LittleEndian.PutUint16(data[46+4*i:], uint16(sample))
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func audioStreams(t *testing.T, path string) []struct{ CodecName, Duration string } {
	t.Helper()

	data, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_name,duration", "-of", "json", path).Output()
	if err != nil {
		t.Fatal(err)
	}

	var probe struct {
		Streams []struct {
			CodecName string `json:"codec_name"`
			Duration  string `json:"duration"`
		}
	}

	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatal(err)
	}

	result := make([]struct{ CodecName, Duration string }, len(probe.Streams))

	for i, s := range probe.Streams {
		result[i].CodecName, result[i].Duration = s.CodecName, s.Duration
	}

	return result
}

func decodeAudio(t *testing.T, path string) []float32 {
	t.Helper()

	data, err := exec.Command("ffmpeg", "-v", "error", "-i", path,
		"-map", "0:a:0", "-f", "f32le", "-ac", "1", "-ar", "48000", "pipe:1").Output()
	if err != nil {
		t.Fatal(err)
	}

	samples := make([]float32, len(data)/4)

	for i := range samples {
		samples[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*i:]))
	}

	return samples
}

func audioRMS(t *testing.T, samples []float32, at float64) float64 {
	t.Helper()

	start, end := int(at*audioSampleRate), int((at+0.05)*audioSampleRate)

	if end > len(samples) {
		t.Fatalf("audio ended before %.2fs: %d samples", at, len(samples))
	}

	var energy float64

	for _, v := range samples[start:end] {
		energy += float64(v) * float64(v)
	}

	return math.Sqrt(energy / float64(end-start))
}

func TestEndToEnd_AudioAlignment(t *testing.T) {
	requireFFmpeg(t)

	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 64, 36

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	dir := t.TempDir()
	audio := filepath.Join(dir, "tone with spaces.wav")
	writeTone(t, audio, 1.25, 0.75, 1.25)
	longAudio := filepath.Join(dir, "long.wav")
	writeTone(t, longAudio, 4, 0, 4)
	data := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))

	for _, tc := range []struct {
		name, offset, input string
		audible, quiet      []float64
	}{
		{"baseline", "0", audio, []float64{1.4}, []float64{0.9, 2.2}},
		{"delay", "0.25", audio, []float64{1.65}, []float64{1.1, 1.35, 2.3}},
		{"advance", "-1", audio, []float64{0.4}, []float64{0.1, 1.2}},
		{"fully-trimmed", "-2", audio, nil, []float64{0.1, 1.2, 2.2}},
		{"starts-after-end", "3", audio, nil, []float64{0.1, 1.2, 2.2}},
		{"trim-long-audio", "0", longAudio, []float64{1, 2.3}, []float64{0.1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := renderFixture(
				t,
				dir,
				tc.name,
				data,
				"--audio",
				tc.input,
				"--audio-offset",
				tc.offset,
			)
			streams := audioStreams(t, out)

			if len(streams) != 1 || streams[0].CodecName != "aac" {
				t.Fatalf("expected AAC audio, got %+v", streams)
			}

			duration, err := strconv.ParseFloat(streams[0].Duration, 64)
			if err != nil || math.Abs(duration-2.5) > 0.03 {
				t.Fatalf("audio duration = %v, want 2.5s", streams[0].Duration)
			}

			if got := frameCount(t, out); got != 150 {
				t.Errorf("audio changed video duration: %d frames", got)
			}

			samples := decodeAudio(t, out)

			for _, at := range tc.audible {
				if rms := audioRMS(t, samples, at); rms < 0.05 {
					t.Errorf("expected sound at %.2fs, RMS=%v", at, rms)
				}
			}

			for _, at := range tc.quiet {
				if rms := audioRMS(t, samples, at); rms > 0.005 {
					t.Errorf("expected silence at %.2fs, RMS=%v", at, rms)
				}
			}
		})
	}

	silent := renderFixture(t, dir, "silent", data)

	if streams := audioStreams(t, silent); len(streams) != 0 {
		t.Errorf("audio added without --audio: %+v", streams)
	}
}

func TestEndToEnd_PrerenderAudio(t *testing.T) {
	requireFFmpeg(t)

	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 64, 36

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	dir := t.TempDir()
	audio := filepath.Join(dir, "long.wav")
	writeTone(t, audio, 30, 0, 30)
	data := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 1)),
		miditest.E(20160, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(
		t,
		dir,
		"audio-preview",
		data,
		"--prerender",
		"--audio",
		audio,
		"--audio-offset",
		"0.25",
	)
	streams := audioStreams(t, out)

	if len(streams) != 1 || streams[0].Duration != "20.000000" {
		t.Fatalf("preview audio duration: %+v", streams)
	}

	if got := frameCount(t, out); got != 1200 {
		t.Errorf("preview duration = %d frames", got)
	}

	samples := decodeAudio(t, out)

	if rms := audioRMS(t, samples, 0.5); rms > 0.005 {
		t.Errorf("preview lost alignment delay: %v", rms)
	}

	if rms := audioRMS(t, samples, 19.9); rms < 0.05 {
		t.Errorf("preview audio faded before cut: %v", rms)
	}
}

func TestRun_InvalidAudio(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		if err := run(
			[]string{
				samplePath(t, "x-mass-song-2023.mid"),
				"--info",
				"--audio",
				filepath.Join(t.TempDir(), "missing.wav"),
			},
			io.Discard,
			io.Discard,
		); err == nil {
			t.Error("missing audio accepted")
		}
	})
	t.Run("invalid", func(t *testing.T) {
		requireFFmpeg(t)

		bad := filepath.Join(t.TempDir(), "bad.wav")
		if err := os.WriteFile(bad, []byte("not audio"), 0o644); err != nil {
			t.Fatal(err)
		}

		mid := filepath.Join(t.TempDir(), "empty.mid")
		if err := os.WriteFile(
			mid,
			miditest.SMF(0, 480, miditest.Track(miditest.E(0, miditest.EOT))),
			0o644,
		); err != nil {
			t.Fatal(err)
		}

		if err := run(
			[]string{mid, "-o", filepath.Join(t.TempDir(), "out.mp4"), "--audio", bad},
			io.Discard,
			io.Discard,
		); err == nil {
			t.Error("invalid audio accepted")
		}
	})
}

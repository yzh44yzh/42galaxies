package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yzh44yzh/42galaxies/internal/miditest"
)

// run reports usage errors without touching ffmpeg.
func TestRun_UsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no input file":      {"-o", "out.mp4"},
		"missing output":     {"song.mid"},
		"unknown background": {"song.mid", "-o", "out.mp4", "--background", "blue"},
		"negative lead-in":   {"song.mid", "-o", "out.mp4", "--lead-in", "-1"},
	} {
		if err := run(args, io.Discard); err == nil {
			t.Errorf("%s: run(%v) = nil, want error", name, args)
		}
	}
}

// Input-file failures must surface as clear errors.
func TestRun_InputErrors(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.mp4")

	t.Run("missing file", func(t *testing.T) {
		err := run([]string{filepath.Join(dir, "nope.mid"), "-o", out}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "nope.mid") {
			t.Errorf("run error = %v, want it to name the missing file", err)
		}
	})

	t.Run("not a MIDI file", func(t *testing.T) {
		bad := filepath.Join(dir, "bad.mid")
		os.WriteFile(bad, []byte("definitely not midi"), 0o644)
		if err := run([]string{bad, "-o", out}, io.Discard); err == nil {
			t.Error("run = nil, want error for garbage input")
		}
	})

	t.Run("SMPTE timebase rejected", func(t *testing.T) {
		smpte := filepath.Join(dir, "smpte.mid")
		data := miditest.SMF(1, 0xE728, miditest.Track(
			miditest.E(0, miditest.NoteOn(60, 100)),
			miditest.E(80, miditest.NoteOff(60)),
			miditest.E(0, miditest.EOT),
		))
		os.WriteFile(smpte, data, 0o644)
		err := run([]string{smpte, "-o", out}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "SMPTE") {
			t.Errorf("run error = %v, want a clear SMPTE rejection", err)
		}
	})
}

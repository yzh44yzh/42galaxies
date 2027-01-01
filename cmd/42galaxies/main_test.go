package main

import (
	"bytes"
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
		"no input file":          {"-o", "out.mp4"},
		"missing output":         {"song.mid"},
		"offset without audio":   {"song.mid", "-o", "out.mp4", "--audio-offset", "1"},
		"nonfinite audio offset": {"song.mid", "-o", "out.mp4", "--audio-offset", "NaN"},
		"unknown animation": {
			"song.mid",
			"-o",
			"out.mp4",
			"--animation",
			"left-motion",
		},
		"unknown background": {"song.mid", "-o", "out.mp4", "--background", "blue"},
		"negative lead-in":   {"song.mid", "-o", "out.mp4", "--lead-in", "-1"},
	} {
		if err := run(args, io.Discard, io.Discard); err == nil {
			t.Errorf("%s: run(%v) = nil, want error", name, args)
		}
	}
}

// Input-file failures must surface as clear errors.
func TestRun_InputErrors(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "out.mp4")
	t.Run("missing file", func(t *testing.T) {
		err := run(
			[]string{filepath.Join(dir, "nope.mid"), "-o", out},
			io.Discard,
			io.Discard,
		)
		if err == nil || !strings.Contains(err.Error(), "nope.mid") {
			t.Errorf("run error = %v, want it to name the missing file", err)
		}
	})
	t.Run("not a MIDI file", func(t *testing.T) {
		bad := filepath.Join(dir, "bad.mid")
		os.WriteFile(bad, []byte("definitely not midi"), 0o644) //nolint:errcheck // test helper.

		if err := run([]string{bad, "-o", out}, io.Discard, io.Discard); err == nil {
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
		os.WriteFile(smpte, data, 0o644) //nolint:errcheck // test helper.
		err := run([]string{smpte, "-o", out}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "SMPTE") {
			t.Errorf("run error = %v, want a clear SMPTE rejection", err)
		}
	})
}

// The summary is available before encoding, even when ffmpeg cannot run.
func TestRun_PrintsInfoBeforeEncoding(t *testing.T) {
	dir := t.TempDir()
	mid := filepath.Join(dir, "short.mid")
	data := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir) // no encoder: tests reporting order without rendering

	var stdout, stderr bytes.Buffer
	err := run([]string{mid, "-o", filepath.Join(dir, "out.mp4")}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "ffmpeg") {
		t.Fatalf("want encoder failure, got %v", err)
	}

	for _, want := range []string{
		"MIDI: " + mid,
		"MIDI duration: 500ms",
		"Video duration: 2.5s",
		"Channels with notes: 1",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("missing %q in stdout: %s", want, stdout.String())
		}
	}

	if !strings.HasSuffix(stdout.String(), "Rendering: 0%\n") ||
		strings.Contains(stdout.String(), "Rendering: 100%") {
		t.Errorf("invalid progress on encoder failure: %q", stdout.String())
	}

	if stderr.Len() != 0 {
		t.Errorf("summary leaked to stderr: %s", stderr.String())
	}
}

func TestRun_InfoOnly(t *testing.T) {
	dir := t.TempDir()
	mid := filepath.Join(dir, "short.mid")
	output := filepath.Join(dir, "untouched.mp4")
	data := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir) // info must succeed without ffmpeg installed

	for _, args := range [][]string{
		{mid, "--info"},
		{mid, "--info", "--prerender"},
		{"--info", mid},
		{mid, "--info", "-o", output},
	} {
		var stdout, stderr bytes.Buffer

		if err := run(args, &stdout, &stderr); err != nil {
			t.Fatalf("run(%v): %v", args, err)
		}

		for _, want := range []string{
			"MIDI: " + mid,
			"MIDI duration: 500ms",
			"Video duration: 2.5s",
			"Channels with notes: 1",
		} {
			if !strings.Contains(stdout.String(), want) {
				t.Errorf("missing %q in stdout: %s", want, stdout.String())
			}
		}

		if strings.Contains(stdout.String(), "Rendering:") {
			t.Errorf("info mode printed progress: %s", stdout.String())
		}

		if stderr.Len() != 0 {
			t.Errorf("unexpected stderr: %s", stderr.String())
		}
	}

	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Errorf("info mode touched output: %v", err)
	}
}

// An encoder can accept all frames and still fail while finalizing the file.
func TestRun_EncoderFinalizationFailure(t *testing.T) {
	dir := t.TempDir()
	mid := filepath.Join(dir, "empty.mid")
	data := miditest.SMF(0, 480, miditest.Track(miditest.E(0, miditest.EOT)))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}

	encoder := "#!/bin/sh\ncat >/dev/null\necho 'finalization failed' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(encoder), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var stdout bytes.Buffer
	err := run(
		[]string{mid, "-o", filepath.Join(dir, "out.mp4"), "--lead-in", "0"},
		&stdout,
		io.Discard,
	)
	if err == nil || !strings.Contains(err.Error(), "finalization failed") {
		t.Fatalf("expected finalization error, got %v", err)
	}

	if !strings.HasSuffix(stdout.String(), "\rRendering: 99%\n") ||
		strings.Contains(stdout.String(), "Rendering: 100%") {
		t.Errorf("invalid progress after failed finalization: %q", stdout.String())
	}
}

func TestRun_InfoReportsExtendedMotionDuration(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // info does not require an encoder

	mid := filepath.Join(t.TempDir(), "short.mid")
	data := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}

	for _, kind := range []string{"right-motion", "top-motion"} {
		var out bytes.Buffer

		if err := run(
			[]string{mid, "--info", "--animation", kind},
			&out,
			io.Discard,
		); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(out.String(), "MIDI duration: 500ms\nVideo duration: 5.8s") {
			t.Errorf("incorrect motion durations: %s", out.String())
		}
	}
}

func TestRun_PrerenderInfoCapsDuration(t *testing.T) {
	for _, kind := range []string{"default", "right-motion", "top-motion"} {
		var out bytes.Buffer

		if err := run(
			[]string{
				samplePath(t, "x-mass-song-2023.mid"),
				"--info",
				"--prerender",
				"--animation",
				kind,
			},
			&out,
			io.Discard,
		); err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(out.String(), "MIDI duration: 1m28s\nVideo duration: 20s") {
			t.Errorf("incorrect preview duration for %s: %s", kind, out.String())
		}

		if strings.Contains(out.String(), "Rendering:") {
			t.Errorf("info mode printed progress: %s", out.String())
		}
	}
}

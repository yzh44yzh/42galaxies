package timeline_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/miditest"
)

func TestInfo_DefaultsAndOriginalDuration(t *testing.T) {
	tl := read(t, miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(1, miditest.NoteOn(60, 0)), // velocity zero is not another note
		miditest.E(0, miditest.EOT),
	)))
	info := tl.Info

	if info.Duration >= tl.Notes[0].End || info.Duration != 1041*time.Microsecond {
		t.Errorf(
			"original duration = %v, clamped note end = %v",
			info.Duration,
			tl.Notes[0].End,
		)
	}

	if info.Tempo != 120 || !info.DefaultTempo || info.TempoChanges != 0 || info.Notes != 1 {
		t.Fatalf("unexpected default metadata: %+v", info)
	}

	var out bytes.Buffer

	if err := info.Write(&out, "short.mid", 1750*time.Millisecond); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"MIDI: short.mid", "MIDI duration: 1ms", "Video duration: 1.75s",
		"Tempo: 120.00 BPM (default); 0 changes",
		"Format: 0; tracks: 1; ticks per quarter note: 480",
		"Channels with notes: 1; notes: 1; pitch range (MIDI): 60–60",
		"Time signature: not specified",
		"Channel 1: 1 notes; pitch range (MIDI): 60–60; instrument not specified",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in summary:\n%s", want, out.String())
		}
	}
}

func TestInfo_TracksChannelsAndChanges(t *testing.T) {
	tl := read(t, miditest.SMF(1, 480,
		miditest.Track(
			miditest.E(0, miditest.Tempo(500000)),
			miditest.E(0, []byte{0xff, 0x58, 4, 3, 2, 24, 8}), // 3/4
			miditest.E(480, miditest.Tempo(500000)),           // redundant tempo
			miditest.E(0, miditest.Tempo(1000000)),            // 60 BPM from beat 1
			miditest.E(480, miditest.EOT),                     // file ends at 1.5s
		),
		miditest.Track(
			miditest.E(0, []byte{0xff, 3, 5, 'P', 'i', 'a', 'n', 'o'}),
			miditest.E(0, []byte{0xff, 4, 4, 'K', 'e', 'y', 's'}),
			miditest.E(0, []byte{0xc2, 0}), // channel 3 program 0
			miditest.E(0, []byte{0x92, 48, 90}),
			miditest.E(240, []byte{0x82, 48, 0}),
			miditest.E(240, []byte{0xc2, 40}), // program change at 0.5s
			miditest.E(0, []byte{0x92, 72, 90}),
			miditest.E(240, []byte{0x82, 72, 0}),
			miditest.E(0, miditest.EOT),
		),
		miditest.Track(
			miditest.E(0, []byte{0x92, 60, 100}), // channel 3 also in this track
			miditest.E(0, []byte{0x99, 36, 100}), // channel 10 percussion
			miditest.E(0, []byte{0xc7, 3}),       // program-only channel 8 excluded
			miditest.E(480, []byte{0x82, 60, 0}),
			miditest.E(0, []byte{0x89, 36, 0}),
			miditest.E(0, miditest.EOT),
		),
	))
	info := tl.Info

	if info.Tracks != 3 || len(info.Channels) != 2 || info.Notes != 4 ||
		info.Duration != 1500*time.Millisecond {
		t.Fatalf("unexpected file counts or duration: %+v", info)
	}

	if info.Tempo != 120 || info.DefaultTempo || info.MinTempo != 60 || info.MaxTempo != 120 ||
		info.TempoChanges != 1 {
		t.Errorf("unexpected tempo summary: %+v", info)
	}

	if c := info.Channels[0]; c.Number != 3 || c.Notes != 3 || c.MinKey != 48 ||
		c.MaxKey != 72 {
		t.Errorf("channel 3 summary = %+v", c)
	}

	var out bytes.Buffer

	if err := info.Write(&out, "multi.mid", 5*time.Second); err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"Tempo: 120.00 BPM; range 60.00–120.00 BPM; 1 changes",
		"Time signatures: 3/4 at 0s", `Track 2: "Piano"; instrument "Keys"`,
		`Channel 3: 3 notes; pitch range (MIDI): 48–72; instrument "Keys"; program 0 (GM:`,
		"program 40 (GM:",
		"at 500ms",
		"Channel 10: 1 notes; pitch range (MIDI): 36–36; GM percussion channel",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in summary:\n%s", want, out.String())
		}
	}
}

func TestInfo_NoNotes(t *testing.T) {
	tl := read(t, miditest.SMF(0, 480, miditest.Track(miditest.E(0, miditest.EOT))))
	var out bytes.Buffer

	if err := tl.Info.Write(&out, "empty.mid", time.Second/60); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(
		out.String(),
		"Channels with notes: 0; notes: 0; pitch range (MIDI): none",
	) {
		t.Errorf("unexpected empty summary: %s", out.String())
	}
}

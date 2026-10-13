package timeline_test

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/miditest"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

func duration(t *testing.T, data []byte) time.Duration {
	t.Helper()
	d, err := timeline.TrackDuration(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("TrackDuration: unexpected error: %v", err)
	}
	return d
}

// Notes collects every NoteOn with velocity > 0, with wall-clock start times
// from the tempo map, plus the track duration (spec §3).
func TestNotes_CollectsNoteOns(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM: 0.5 s per beat
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(240, miditest.NoteOn(64, 90)),
		miditest.E(240, miditest.NoteOff(60)),
		miditest.E(0, miditest.NoteOn(64, 0)), // velocity 0 = NoteOff: no note
		miditest.E(480, miditest.NoteOn(67, 127)),
		miditest.E(0, miditest.EOT),
	))
	notes, dur, err := timeline.Notes(bytes.NewReader(f))
	if err != nil {
		t.Fatalf("Notes: unexpected error: %v", err)
	}
	want := []timeline.Note{
		{Start: 0, Key: 60, Vel: 100},
		{Start: 250 * time.Millisecond, Key: 64, Vel: 90},
		{Start: time.Second, Key: 67, Vel: 127},
	}
	if len(notes) != len(want) {
		t.Fatalf("Notes = %v, want %v", notes, want)
	}
	for i, n := range notes {
		if n != want[i] {
			t.Errorf("notes[%d] = %+v, want %+v", i, n, want[i])
		}
	}
	if dur != time.Second {
		t.Errorf("Notes duration = %v, want %v", dur, time.Second)
	}
}

// A mid-song tempo change must be honored in note start times: 120 BPM for
// ticks 0→480 (0.5 s), then 60 BPM — the note at tick 960 starts at 1.5 s.
func TestNotes_HonorsTempoMapChanges(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.Tempo(1000000)), // 60 BPM
		miditest.E(0, miditest.NoteOn(64, 100)),
		miditest.E(480, miditest.NoteOn(67, 100)),
		miditest.E(0, miditest.EOT),
	))
	notes, _, err := timeline.Notes(bytes.NewReader(f))
	if err != nil {
		t.Fatalf("Notes: unexpected error: %v", err)
	}
	wantStarts := []time.Duration{0, 500 * time.Millisecond, 1500 * time.Millisecond}
	if len(notes) != len(wantStarts) {
		t.Fatalf("Notes = %v, want %d notes", notes, len(wantStarts))
	}
	for i, n := range notes {
		if n.Start != wantStarts[i] {
			t.Errorf("notes[%d].Start = %v, want %v", i, n.Start, wantStarts[i])
		}
	}
}

// A mid-song tempo change must be honored: 120 BPM for ticks 0→480
// (0.5 s), then 60 BPM for ticks 480→960 (1.0 s) — 1.5 s total. A
// constant-tempo assumption would give 1.0 s.
func TestTrackDuration_HonorsTempoMapChanges(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.Tempo(1000000)), // 60 BPM mid-note
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	want := 1500 * time.Millisecond
	if got := duration(t, f); got != want {
		t.Errorf("TrackDuration = %v, want %v", got, want)
	}
}

// SMPTE-timebase files are a PoC limitation: they must be rejected with a
// clear error (division 0xE728 = SMPTE 25 fps, 40 subframes).
func TestTrackDuration_RejectsSMPTE(t *testing.T) {
	f := miditest.SMF(1, 0xE728, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(80, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	_, err := timeline.TrackDuration(bytes.NewReader(f))
	if !errors.Is(err, timeline.ErrSMPTE) {
		t.Errorf("TrackDuration error = %v, want ErrSMPTE", err)
	}
}

// The repo's test fixture: 90 BPM (666667 µs/quarter), TPQN 480, last event
// at tick 46560 = 97 quarter notes → exactly 97×666667 µs. (Verified against
// an independent parse of the file.)
func TestTrackDuration_PanteraRosaSample(t *testing.T) {
	f, err := os.Open("../../samples/pantera_rosa.mid")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	defer f.Close()
	d, err := timeline.TrackDuration(f)
	if err != nil {
		t.Fatalf("TrackDuration: unexpected error: %v", err)
	}
	want := 64666699 * time.Microsecond
	if d != want {
		t.Errorf("TrackDuration = %v, want %v", d, want)
	}
}

// A constant-tempo file: 120 BPM (500000 µs/quarter), TPQN 480, a note
// spanning ticks 0→960 (2 beats) must last exactly 1 second.
func TestTrackDuration_ConstantTempo(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(960, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	if got := duration(t, f); got != time.Second {
		t.Errorf("TrackDuration = %v, want %v", got, time.Second)
	}
}

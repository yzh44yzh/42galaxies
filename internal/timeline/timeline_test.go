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

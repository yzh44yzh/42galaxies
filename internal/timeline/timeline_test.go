package timeline_test

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/miditest"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

func read(t *testing.T, data []byte) *timeline.Timeline {
	t.Helper()

	tl, err := timeline.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Read: unexpected error: %v", err)
	}

	return tl
}

// Notes are collected with their full lifecycle span: NoteOn/NoteOff matched
// per key (a velocity-0 NoteOn is a NoteOff), hanging notes end at
// end-of-track, wall-clock times come from the tempo map (spec §3, §5).
// 120 BPM (500000 µs/quarter), TPQN 480: one beat = 0.5 s.
func TestRead_CollectsNotes(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(240, miditest.NoteOn(64, 90)),
		miditest.E(240, miditest.NoteOff(60)), // note 60: ticks 0→480
		miditest.E(0, miditest.NoteOn(64, 0)), // velocity 0 = NoteOff: note 64 ends at 480
		miditest.E(
			480,
			miditest.NoteOn(67, 127),
		), // hanging at end-of-track (960): clamped to half a beat
		miditest.E(0, miditest.EOT),
	))

	tl := read(t, f)
	want := []timeline.Note{
		{
			Lifecycle: timeline.Lifecycle{
				Start:     0,
				End:       500 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0,
				EndBeat:   1,
			},
			Key: 60,
			Vel: 100,
		},
		{
			Lifecycle: timeline.Lifecycle{
				Start:     250 * time.Millisecond,
				End:       500 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0.5,
				EndBeat:   1,
			},
			Key: 64,
			Vel: 90,
		},
		{
			Lifecycle: timeline.Lifecycle{
				Start:     time.Second,
				End:       1250 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 2,
				EndBeat:   2.5,
			},
			Key: 67,
			Vel: 127,
		},
	}

	if len(tl.Notes) != len(want) {
		t.Fatalf("Read notes = %v, want %v", tl.Notes, want)
	}

	for i, n := range tl.Notes {
		if n != want[i] {
			t.Errorf("notes[%d] = %+v, want %+v", i, n, want[i])
		}
	}
}

// A note shorter than half a beat (TPQN/2 = 240 ticks) is treated as
// sustaining for half a beat; a note of exactly half a beat is not clamped
// (spec §3). The fade runs from the clamped end.
func TestRead_MinNoteDuration(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(100, miditest.NoteOff(60)), // 100 ticks < 240: clamped to 240
		miditest.E(140, miditest.NoteOn(64, 100)),
		miditest.E(240, miditest.NoteOff(64)), // 240 ticks = half a beat: not clamped
		miditest.E(0, miditest.EOT),
	))

	tl := read(t, f)
	want := []timeline.Note{
		{
			Lifecycle: timeline.Lifecycle{
				Start:     0,
				End:       250 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0,
				EndBeat:   0.5,
			},
			Key: 60,
			Vel: 100,
		},
		{
			Lifecycle: timeline.Lifecycle{
				Start:     250 * time.Millisecond,
				End:       500 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0.5,
				EndBeat:   1,
			},
			Key: 64,
			Vel: 100,
		},
	}

	if len(tl.Notes) != len(want) {
		t.Fatalf("Read notes = %v, want %v", tl.Notes, want)
	}

	for i, n := range tl.Notes {
		if n != want[i] {
			t.Errorf("notes[%d] = %+v, want %+v", i, n, want[i])
		}
	}
}

// A hanging note (no NoteOff by end of track) ends at end-of-track; the
// minimum-duration clamp still applies on top (spec §3).
func TestRead_HangingNote(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(100, miditest.EOT), // end-of-track at 100 < half a beat: clamped to 240
	))

	tl := read(t, f)
	want := timeline.Note{
		Lifecycle: timeline.Lifecycle{
			Start:     0,
			End:       250 * time.Millisecond,
			Fade:      1500 * time.Millisecond,
			StartBeat: 0,
			EndBeat:   0.5,
		},
		Key: 60,
		Vel: 100,
	}

	if len(tl.Notes) != 1 {
		t.Fatalf("Read notes = %v, want the single hanging note", tl.Notes)
	}

	if tl.Notes[0] != want {
		t.Errorf("note = %+v, want %+v", tl.Notes[0], want)
	}
}

// A hanging note ends at its OWN track's end-of-track, not at the last
// event of the file (spec §3): in a format-1 file the tracks have different
// lengths, and a note still open when its track ends sustains only to that
// track's end.
func TestRead_HangingNoteEndsAtOwnTrackEnd(t *testing.T) {
	f := miditest.SMF(1, 480,
		miditest.Track(
			miditest.E(0, miditest.Tempo(500000)),
			miditest.E(0, miditest.NoteOn(60, 100)),
			miditest.E(480, miditest.EOT), // short track ends at tick 480
		),
		miditest.Track(
			miditest.E(0, miditest.NoteOn(64, 100)),
			miditest.E(1920, miditest.NoteOff(64)),
			miditest.E(0, miditest.EOT), // last event of the file: tick 1920
		),
	)
	tl := read(t, f)
	want := []timeline.Note{
		// hanging: ends at its track's end (tick 480 = 0.5s), not at 1920 (2s)
		{
			Lifecycle: timeline.Lifecycle{
				Start:     0,
				End:       500 * time.Millisecond,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0,
				EndBeat:   1,
			},
			Key: 60,
			Vel: 100,
		},
		{
			Lifecycle: timeline.Lifecycle{
				Start:     0,
				End:       2 * time.Second,
				Fade:      1500 * time.Millisecond,
				StartBeat: 0,
				EndBeat:   4,
			},
			Key: 64,
			Vel: 100,
		},
	}

	if len(tl.Notes) != len(want) {
		t.Fatalf("Read notes = %v, want %v", tl.Notes, want)
	}

	for i, n := range tl.Notes {
		if n != want[i] {
			t.Errorf("notes[%d] = %+v, want %+v", i, n, want[i])
		}
	}
}

// A NoteOff with no matching NoteOn is ignored.
func TestRead_OrphanNoteOffIgnored(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))

	if tl := read(t, f); len(tl.Notes) != 0 {
		t.Errorf("Read notes = %v, want none (orphan NoteOff)", tl.Notes)
	}
}

// Notes come out sorted by start tick even when tracks interleave (format 1:
// track 2's note precedes track 1's), so downstream RNG draws are
// deterministic.
func TestRead_NotesSortedByStart(t *testing.T) {
	f := miditest.SMF(1, 480,
		miditest.Track(
			miditest.E(0, miditest.Tempo(500000)),
			miditest.E(480, miditest.NoteOn(64, 90)),
			miditest.E(480, miditest.NoteOff(64)),
			miditest.E(0, miditest.EOT),
		),
		miditest.Track(
			miditest.E(0, miditest.NoteOn(60, 100)),
			miditest.E(960, miditest.NoteOff(60)),
			miditest.E(0, miditest.EOT),
		),
	)
	tl := read(t, f)

	if len(tl.Notes) != 2 {
		t.Fatalf("Read notes = %v, want 2", tl.Notes)
	}

	if tl.Notes[0].Key != 60 || tl.Notes[1].Key != 64 {
		t.Errorf(
			"notes = [%+v %+v], want key 60 (tick 0) before key 64 (tick 480)",
			tl.Notes[0],
			tl.Notes[1],
		)
	}
}

// A mid-song tempo change is honored in note times: 120 BPM up to tick 960
// (1.0 s), then 60 BPM. Fade length is three beats through the tempo map after
// NoteOff: the two notes below have the same tick length (480) but different
// fade durations — 2.5 s crossing the tempo change, 3.0 s at 60 BPM
// (spec §5).
func TestRead_FadeFollowsNoteOffTempo(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(480, miditest.Tempo(1000000)), // 60 BPM from tick 960
		miditest.E(0, miditest.NoteOn(62, 100)),
		miditest.E(480, miditest.NoteOff(62)),
		miditest.E(0, miditest.EOT),
	))

	tl := read(t, f)
	want := []timeline.Note{
		{
			Lifecycle: timeline.Lifecycle{
				Start:     0,
				End:       500 * time.Millisecond,
				Fade:      2500 * time.Millisecond,
				StartBeat: 0,
				EndBeat:   1,
			},
			Key: 60,
			Vel: 100,
		},
		{
			Lifecycle: timeline.Lifecycle{
				Start:     time.Second,
				End:       2 * time.Second,
				Fade:      3 * time.Second,
				StartBeat: 2,
				EndBeat:   3,
			},
			Key: 62,
			Vel: 100,
		},
	}

	if len(tl.Notes) != len(want) {
		t.Fatalf("Read notes = %v, want %v", tl.Notes, want)
	}

	for i, n := range tl.Notes {
		if n != want[i] {
			t.Errorf("notes[%d] = %+v, want %+v", i, n, want[i])
		}
	}
}

// BeatsAt inverts the tempo map: wall-clock time → song beats (ticks/TPQN).
// Same fixture shape as the fade test: 120 BPM to tick 960, then 60 BPM, so
// beats accumulate at 2/s then 1/s. Queries run past the last event (the
// fade tail needs that).
func TestBeatsAt(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(480, miditest.Tempo(1000000)),
		miditest.E(0, miditest.NoteOn(62, 100)),
		miditest.E(480, miditest.NoteOff(62)),
		miditest.E(0, miditest.EOT),
	))

	tl := read(t, f)

	for _, tc := range []struct {
		d    time.Duration
		want float64
	}{
		{-time.Second, 0},
		{0, 0},
		{250 * time.Millisecond, 0.5},
		{500 * time.Millisecond, 1},
		{time.Second, 2},
		{1500 * time.Millisecond, 2.5},
		{2 * time.Second, 3},
		{3 * time.Second, 4}, // past the last event: final tempo extrapolates
	} {
		if got := tl.BeatsAt(tc.d); got != tc.want {
			t.Errorf("BeatsAt(%v) = %v, want %v", tc.d, got, tc.want)
		}
	}
}

// SMPTE-timebase files are a PoC limitation: they must be rejected with a
// clear error (division 0xE728 = SMPTE 25 fps, 40 subframes).
func TestRead_RejectsSMPTE(t *testing.T) {
	f := miditest.SMF(1, 0xE728, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(80, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	_, err := timeline.Read(bytes.NewReader(f))
	if !errors.Is(err, timeline.ErrSMPTE) {
		t.Errorf("Read error = %v, want ErrSMPTE", err)
	}
}

// The repo's test fixture: 120 BPM, TPQN 480, 264 notes on two channels.
// Every note sustains for at least half a beat and fades for three beats.
func TestRead_XMassSong2023Sample(t *testing.T) {
	f, err := os.Open("../../samples/x-mass-song-2023.mid")
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}

	defer f.Close() //nolint:errcheck // test helper, caller handles t.Fatal.

	tl, err := timeline.Read(f)
	if err != nil {
		t.Fatalf("Read: unexpected error: %v", err)
	}

	if len(tl.Notes) != 264 || len(tl.Info.Channels) != 2 || tl.Info.Tempo != 120 ||
		tl.Info.Duration != 88*time.Second {
		t.Fatalf("unexpected x-mass-song-2023.mid metadata: %+v", tl.Info)
	}

	for i, n := range tl.Notes {
		if n.End < n.Start+250*time.Millisecond {
			t.Errorf(
				"notes[%d] span %v..%v: shorter than half a 120-BPM beat",
				i,
				n.Start,
				n.End,
			)
		}

		if n.Fade != 1500*time.Millisecond {
			t.Errorf("notes[%d].Fade = %v, want three 120-BPM beats (1.5s)", i, n.Fade)
		}

		if i > 0 && n.Start < tl.Notes[i-1].Start {
			t.Errorf(
				"notes[%d].Start = %v < previous %v: not sorted",
				i,
				n.Start,
				tl.Notes[i-1].Start,
			)
		}
	}
}

// A constant-tempo file: 120 BPM (500000 µs/quarter), TPQN 480, a note
// spanning ticks 0→960 (2 beats) ends exactly 1 second in.
func TestRead_ConstantTempo(t *testing.T) {
	f := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(960, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))

	tl := read(t, f)

	if len(tl.Notes) != 1 || tl.Notes[0].End != time.Second || tl.Notes[0].EndBeat != 2 {
		t.Errorf("notes = %+v, want one note ending at 1s / 2 beats", tl.Notes)
	}
}

// Channel identity survives matching, minimum duration, and hanging notes,
// including when the same channel is spread across tracks.
func TestRead_PreservesChannels(t *testing.T) {
	tl := read(t, miditest.SMF(1, 480,
		miditest.Track(
			miditest.E(0, []byte{0x92, 60, 100}),
			miditest.E(0, []byte{0x99, 60, 90}),
			miditest.E(480, []byte{0x89, 60, 0}),
			miditest.E(480, []byte{0x82, 60, 0}),
			miditest.E(0, miditest.EOT),
		),
		miditest.Track(
			miditest.E(480, []byte{0x92, 64, 80}), // same channel, hanging
			miditest.E(480, miditest.EOT),
		),
	))

	if len(tl.Notes) != 3 {
		t.Fatalf("got %d notes, want 3", len(tl.Notes))
	}

	want := map[uint8]struct {
		channel uint8
		end     time.Duration
	}{
		90:  {9, 500 * time.Millisecond},
		100: {2, time.Second},
		80:  {2, time.Second},
	}

	for _, n := range tl.Notes {
		w := want[n.Vel]

		if n.Channel != w.channel || n.End != w.end {
			t.Errorf("note = %+v, want channel %d and end %v", n, w.channel, w.end)
		}
	}
}

func TestSustainAtLeast_ExtendsThroughTempoMap(t *testing.T) {
	tl := read(t, miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(480, miditest.Tempo(1000000)), // 60 BPM after beat 2
		miditest.E(0, miditest.EOT),
	)))
	originalDuration := tl.Info.Duration
	tl.SustainAtLeast(7.6)
	n := tl.Notes[0]

	if n.EndBeat != 7.6 || n.End != 6600*time.Millisecond || n.Fade != 3*time.Second {
		t.Errorf(
			"extended lifecycle = %+v, want sustain to beat 7.6 / 6.6s and fade 3s",
			n.Lifecycle,
		)
	}

	if got := tl.BeatsAt(n.End + n.Fade); got != 10.6 {
		t.Errorf("tail beat = %v, want 10.6 (lookup must extend beyond original fade)", got)
	}

	if tl.Info.Duration != originalDuration {
		t.Errorf("visual sustain changed original MIDI duration: %v", tl.Info.Duration)
	}
}

func TestSustainAtLeast_PreservesLongNotesAndRoundsUp(t *testing.T) {
	tl := read(t, miditest.SMF(1, 96, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(10, miditest.NoteOff(60)),
		miditest.E(0, miditest.NoteOn(64, 100)),
		miditest.E(1152, miditest.NoteOff(64)), // 12 beats, already longer than travel
		miditest.E(0, miditest.EOT),
	)))
	original := append([]timeline.Note(nil), tl.Notes...)
	tl.SustainAtLeast(0) // default policy

	if !reflect.DeepEqual(tl.Notes, original) {
		t.Fatal("default policy changed note lifetimes")
	}

	tl.SustainAtLeast(7.6)

	if n := tl.Notes[0]; n.EndBeat < 7.6 || n.EndBeat > 7.6+1.0/96 {
		t.Errorf("minimum must round up to the next tick: %v", n.EndBeat)
	}

	if tl.Notes[1] != original[1] {
		t.Errorf("long note changed: %+v vs %+v", tl.Notes[1], original[1])
	}

	once := append([]timeline.Note(nil), tl.Notes...)
	tl.SustainAtLeast(7.6)

	if !reflect.DeepEqual(tl.Notes, once) {
		t.Fatal("reapplying minimum extended sustain again")
	}
}

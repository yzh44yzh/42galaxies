// Package timeline reads a Standard MIDI File and computes its wall-clock
// timeline, honoring the full tempo map (see GLOSSARY.md).
package timeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"time"

	"gitlab.com/gomidi/midi/v2/smf"
)

// ErrSMPTE is returned for SMPTE-timebase MIDI files, which the PoC does
// not support (spec §3).
var ErrSMPTE = errors.New("SMPTE-timebase MIDI files are not supported")

// Tunable note spans (spec §3, §5): a note sustains at least minNoteBeats
// (its NoteOff is pushed back if earlier), and its fade lasts fadeBeats through
// the full tempo map.
const (
	minNoteBeats = 0.5
	fadeBeats    = 3.0
)

// Lifecycle is a note's full lifecycle span (spec §3, §5): wall-clock
// NoteOn/effective sustain end from the tempo map, the fade-out (three beats
// through the tempo map), and the beat-domain growth span.
type Lifecycle struct {
	Start, End time.Duration // wall-clock NoteOn/effective sustain end
	Fade       time.Duration // fade-out: three beats through the tempo map

	// StartBeat/EndBeat are the span in beats (ticks/TPQN),
	// tempo-independent: growth through sustain and fade is measured in beats.
	StartBeat, EndBeat float64
}

// Shifted returns the lifecycle moved dt later on the wall-clock timeline
// (e.g. onto the video timeline by the lead-in); the fade length and the
// beat domain are unchanged.
func (l Lifecycle) Shifted(dt time.Duration) Lifecycle {
	l.Start += dt
	l.End += dt

	return l
}

// Note is one note in the score with its full lifecycle span. Only NoteOn
// events with velocity > 0 start notes; a velocity-0 NoteOn is a NoteOff,
// which gomidi reports as such (spec §3).
type Note struct {
	Lifecycle
	Key, Vel uint8
	Channel  uint8 // MIDI channel, 0–15
}

// Timeline is a MIDI file's wall-clock timeline: its notes (sorted by start
// time) and the tempo map needed to convert wall-clock time back to beats.
type Timeline struct {
	Notes             []Note
	Info              Info // original file metadata, unaffected by animation timing
	smf               *smf.SMF
	tpqn              int64
	beatsSearchHiTick int64 // upper tick bound for BeatsAt's binary search
}

// Read parses a Standard MIDI File: every note (all tracks and channels
// merged) and the tempo map. NoteOffs are matched to NoteOns per channel
// and key, first-open first-closed; hanging notes (no
// NoteOff by end of track) end at their own track's end-of-track; notes
// shorter than half a beat are treated as sustaining for half a beat
// (spec §3).
func Read(r io.Reader) (*Timeline, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading MIDI: %w", err)
	}

	// gomidi panics on SMPTE-timebase files, so reject them up front: the
	// high bit of the header division field marks a SMPTE timebase.
	// Malformed headers fall through to gomidi's own error reporting.
	if len(data) >= 14 && string(data[:4]) == "MThd" && data[12]&0x80 != 0 {
		return nil, ErrSMPTE
	}

	f, err := smf.ReadFrom(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("reading MIDI: %w", err)
	}

	tpqn := int64(960)

	if mt, ok := f.TimeFormat.(smf.MetricTicks); ok {
		tpqn = int64(mt.Resolution())
	}

	// ticks converts song beats to ticks at the file's TPQN resolution.
	ticks := func(beats float64) int64 { return int64(beats * float64(tpqn)) }
	type pending struct {
		tick     int64
		key, vel uint8
	}

	type span struct {
		start, end int64 // absolute ticks
		key, vel   uint8
		channel    uint8
	}

	type noteKey struct{ ch, key uint8 }

	var spans []span
	var maxTick int64

	for _, tr := range f.Tracks {
		var abs int64
		open := map[noteKey][]pending{} // unmatched NoteOns in this track

		for _, e := range tr {
			abs += int64(e.Delta)

			if abs > maxTick {
				maxTick = abs
			}

			var ch, key, vel uint8
			msg := smf.Message(e.Message)

			switch {
			case msg.GetNoteStart(&ch, &key, &vel):
				k := noteKey{ch, key}
				open[k] = append(open[k], pending{abs, key, vel})
			case msg.GetNoteEnd(&ch, &key):
				k := noteKey{ch, key}
				q := open[k]

				if len(q) == 0 {
					continue // NoteOff without a NoteOn
				}

				p := q[0]
				open[k] = q[1:]
				spans = append(spans, span{p.tick, abs, p.key, p.vel, k.ch})
			}
		}

		// Hanging notes end at their own track's end-of-track (spec §3).
		// Map keys are iterated in sorted order so the note order — and
		// with it the seeded layout downstream — stays deterministic.
		keys := make([]noteKey, 0, len(open))

		for k := range open {
			keys = append(keys, k)
		}

		sort.Slice(keys, func(i, j int) bool {
			if keys[i].ch != keys[j].ch {
				return keys[i].ch < keys[j].ch
			}

			return keys[i].key < keys[j].key
		})

		for _, k := range keys {
			for _, p := range open[k] {
				spans = append(spans, span{p.tick, abs, p.key, p.vel, k.ch})
			}
		}
	}

	// Minimum note duration: shorter than half a beat sustains for half a
	// beat (spec §3). The clamped end may lie past end-of-track.
	minTicks := ticks(minNoteBeats)
	maxEnd := maxTick

	for i := range spans {
		if spans[i].end-spans[i].start < minTicks {
			spans[i].end = spans[i].start + minTicks
		}

		if spans[i].end > maxEnd {
			maxEnd = spans[i].end
		}
	}

	sort.SliceStable(spans, func(i, j int) bool { return spans[i].start < spans[j].start })

	tl := &Timeline{
		Info: inspect(f, tpqn),
		smf:  f,
		tpqn: tpqn,

		// BeatsAt is queried up to the last fade-out, at (maxEnd+fadeBeats).
		beatsSearchHiTick: maxEnd + ticks(fadeBeats),
	}

	for _, s := range spans {
		tl.Notes = append(tl.Notes, Note{
			Lifecycle: Lifecycle{
				Start: time.Duration(f.TimeAt(s.start)) * time.Microsecond,
				End:   time.Duration(f.TimeAt(s.end)) * time.Microsecond,
				Fade: time.Duration(
					f.TimeAt(s.end+ticks(fadeBeats))-f.TimeAt(s.end),
				) * time.Microsecond,
				StartBeat: float64(s.start) / float64(tpqn),
				EndBeat:   float64(s.end) / float64(tpqn),
			},
			Key:     s.key,
			Vel:     s.vel,
			Channel: s.channel,
		})
	}

	return tl, nil
}

// SustainAtLeast extends each note's visual sustain to at least beats from
// its birth, preserving longer notes. It recomputes the three-beat fade through
// the full tempo map and extends the lookup range for motion/growth in the tail.
// Info continues to describe the original MIDI events. Minimums are rounded up
// to MIDI ticks so fading never starts before the requested beat.
func (t *Timeline) SustainAtLeast(beats float64) {
	if beats <= 0 {
		return
	}

	minTicks := int64(math.Ceil(beats * float64(t.tpqn)))

	for i := range t.Notes {
		n := &t.Notes[i]
		startTick := int64(math.Round(n.StartBeat * float64(t.tpqn)))
		endTick := int64(math.Round(n.EndBeat * float64(t.tpqn)))

		if endTick >= startTick+minTicks {
			continue
		}

		endTick = startTick + minTicks
		fadeEndTick := endTick + int64(fadeBeats*float64(t.tpqn))
		n.EndBeat = float64(endTick) / float64(t.tpqn)
		n.End = midiTime(t.smf, endTick)
		n.Fade = midiTime(t.smf, fadeEndTick) - n.End
		t.beatsSearchHiTick = max(t.beatsSearchHiTick, fadeEndTick)
	}
}

// BeatsAt inverts the tempo map: the number of beats (ticks/TPQN) elapsed at
// wall-clock time d since the start of the file. Times past the last event
// extrapolate at the final tempo.
func (t *Timeline) BeatsAt(d time.Duration) float64 {
	if d <= 0 {
		return 0
	}

	us := d.Microseconds()
	tick := sort.Search(int(t.beatsSearchHiTick)+1, func(tick int) bool {
		return t.smf.TimeAt(int64(tick)) >= us
	})

	return float64(tick) / float64(t.tpqn)
}

// VideoEnd returns the moment the last note has fully faded, shifted by
// leadIn. If there are no notes, returns zero.
func (t *Timeline) VideoEnd(leadIn time.Duration) time.Duration {
	var end time.Duration

	for _, n := range t.Notes {
		e := n.End + n.Fade

		if e > end {
			end = e
		}
	}

	return end + leadIn
}

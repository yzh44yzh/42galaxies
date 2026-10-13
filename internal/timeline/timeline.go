// Package timeline reads a Standard MIDI File and computes its wall-clock
// timeline, honoring the full tempo map (see GLOSSARY.md).
package timeline

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"time"

	"gitlab.com/gomidi/midi/v2/smf"
)

// ErrSMPTE is returned for SMPTE-timebase MIDI files, which the PoC does
// not support (spec §3).
var ErrSMPTE = errors.New("SMPTE-timebase MIDI files are not supported")

// Note is one note in the score. Only NoteOn events with velocity > 0 become
// notes; a velocity-0 NoteOn is a NoteOff, which gomidi reports as such
// (spec §3).
type Note struct {
	Start    time.Duration // wall-clock NoteOn time, from the tempo map
	Key, Vel uint8
}

// TrackDuration returns the wall-clock time from the start of the MIDI file
// to its last event, honoring every tempo change in the file.
func TrackDuration(r io.Reader) (time.Duration, error) {
	_, d, err := Notes(r)
	return d, err
}

// Notes reads a Standard MIDI File and returns every note in it (all tracks
// and channels merged, in file order) together with the track duration.
// Wall-clock times honor the full tempo map (spec §3).
func Notes(r io.Reader) ([]Note, time.Duration, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, 0, fmt.Errorf("reading MIDI: %w", err)
	}
	// gomidi panics on SMPTE-timebase files, so reject them up front: the
	// high bit of the header division field marks a SMPTE timebase.
	// Malformed headers fall through to gomidi's own error reporting.
	if len(data) >= 14 && string(data[:4]) == "MThd" && data[12]&0x80 != 0 {
		return nil, 0, ErrSMPTE
	}

	f, err := smf.ReadFrom(bytes.NewReader(data))
	if err != nil {
		return nil, 0, fmt.Errorf("reading MIDI: %w", err)
	}

	at := func(ticks int64) time.Duration {
		return time.Duration(f.TimeAt(ticks)) * time.Microsecond
	}
	var maxTicks int64
	var notes []Note
	for _, tr := range f.Tracks {
		var abs int64
		for _, e := range tr {
			abs += int64(e.Delta)
			if abs > maxTicks {
				maxTicks = abs
			}
			var ch, key, vel uint8
			if smf.Message(e.Message).GetNoteStart(&ch, &key, &vel) {
				notes = append(notes, Note{Start: at(abs), Key: key, Vel: vel})
			}
		}
	}

	return notes, at(maxTicks), nil
}

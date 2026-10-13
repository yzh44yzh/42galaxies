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

// TrackDuration returns the wall-clock time from the start of the MIDI file
// to its last event, honoring every tempo change in the file.
func TrackDuration(r io.Reader) (time.Duration, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return 0, fmt.Errorf("reading MIDI: %w", err)
	}
	// gomidi panics on SMPTE-timebase files, so reject them up front: the
	// high bit of the header division field marks a SMPTE timebase.
	// Malformed headers fall through to gomidi's own error reporting.
	if len(data) >= 14 && string(data[:4]) == "MThd" && data[12]&0x80 != 0 {
		return 0, ErrSMPTE
	}

	f, err := smf.ReadFrom(bytes.NewReader(data))
	if err != nil {
		return 0, fmt.Errorf("reading MIDI: %w", err)
	}

	var maxTicks int64
	for _, tr := range f.Tracks {
		var abs int64
		for _, e := range tr {
			abs += int64(e.Delta)
		}
		if abs > maxTicks {
			maxTicks = abs
		}
	}

	return time.Duration(f.TimeAt(maxTicks)) * time.Microsecond, nil
}

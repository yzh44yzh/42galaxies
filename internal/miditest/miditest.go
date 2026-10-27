// Package miditest builds minimal Standard MIDI File byte fixtures for tests.
package miditest

import "encoding/binary"

// Ev is a MIDI event at Delta ticks after the previous event in its track.
type Ev struct {
	Delta int
	Msg   []byte
}

// E is an Ev constructor for terse fixtures: E(480, NoteOn(60, 100)).
func E(delta int, msg []byte) Ev { return Ev{Delta: delta, Msg: msg} }

// VLQ encodes n as a MIDI variable-length quantity.
func VLQ(n int) []byte {
	var buf [4]byte
	i := len(buf) - 1
	buf[i] = byte(n & 0x7F)

	for n >>= 7; n > 0; n >>= 7 {
		i--
		buf[i] = byte(n&0x7F) | 0x80
	}

	return buf[i:]
}

func NoteOn(key, vel int) []byte { return []byte{0x90, byte(key), byte(vel)} }
func NoteOff(key int) []byte     { return []byte{0x80, byte(key), 0} }

// Tempo is a tempo-change meta event with the given µs per quarter note.
func Tempo(usPerQuarter int) []byte {
	return []byte{
		0xFF,
		0x51,
		0x03,
		byte(usPerQuarter >> 16),
		byte(usPerQuarter >> 8),
		byte(usPerQuarter),
	}
}

// EOT is the end-of-track meta event.
var EOT = []byte{0xFF, 0x2F, 0x00}

// Track packs events into an MTrk chunk.
func Track(evs ...Ev) []byte {
	var body []byte

	for _, e := range evs {
		body = append(body, VLQ(e.Delta)...)
		body = append(body, e.Msg...)
	}

	out := []byte("MTrk")
	out = binary.BigEndian.AppendUint32(out, uint32(len(body)))

	return append(out, body...)
}

// SMF packs tracks into a whole Standard MIDI File. division is the raw
// header field: TPQN for metric time, or a SMPTE timebase (high bit set).
func SMF(format, division uint16, tracks ...[]byte) []byte {
	out := []byte("MThd")
	out = binary.BigEndian.AppendUint32(out, 6)
	out = binary.BigEndian.AppendUint16(out, format)
	out = binary.BigEndian.AppendUint16(out, uint16(len(tracks)))
	out = binary.BigEndian.AppendUint16(out, division)

	for _, tr := range tracks {
		out = append(out, tr...)
	}

	return out
}

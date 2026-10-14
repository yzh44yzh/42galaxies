// Package animation defines the animation types shared by placement and rendering.
package animation

import "fmt"

// Type selects how circles are placed and move. The zero value is Default.
type Type uint8

const (
	Default Type = iota
	RightMotion
)

// Right-motion geometry and shared travel speed, in song beats.
const (
	RightMotionStartX      = 0.95
	RightMotionBeatsAcross = 8.0
)

// MinimumSustainBeats keeps right-motion circles opaque until their centers
// reach the left edge. Default retains the MIDI-derived sustain duration.
func (kind Type) MinimumSustainBeats() float64 {
	if kind == RightMotion {
		return RightMotionStartX * RightMotionBeatsAcross
	}
	return 0
}

// Parse accepts the animation names exposed by the CLI.
func Parse(name string) (Type, error) {
	switch name {
	case "default":
		return Default, nil
	case "right-motion":
		return RightMotion, nil
	default:
		return Default, fmt.Errorf("invalid --animation %q: want default|right-motion", name)
	}
}

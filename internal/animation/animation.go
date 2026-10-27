// Package animation defines the animation types shared by placement and rendering.
package animation

import "fmt"

// Type selects how circles are placed and move. The zero value is Default.
type Type uint8

const (
	Default Type = iota
	RightMotion
	TopMotion
)

// Motion entry coordinates as fractions of the frame, and travel periods in beats.
const (
	RightMotionStartX      = 0.95
	RightMotionBeatsAcross = 8.0
	TopMotionStartY        = 0.05
	TopMotionBeatsAcross   = 8.0
)

// MinimumSustainBeats keeps moving circles opaque until their centers
// reach the far edge. Default retains the MIDI-derived sustain duration.
func (kind Type) MinimumSustainBeats() float64 {
	switch kind {
	case RightMotion:
		return RightMotionStartX * RightMotionBeatsAcross
	case TopMotion:
		return (1 - TopMotionStartY) * TopMotionBeatsAcross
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
	case "top-motion":
		return TopMotion, nil
	default:
		return Default, fmt.Errorf(
			"invalid --animation %q: want default|right-motion|top-motion",
			name,
		)
	}
}

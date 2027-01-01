// Package animation defines the animation interface, shape types, and draw
// context for the 42galaxies video renderer.
package animation

import (
	"fmt"
	"image"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// Config carries the parameters an animation needs at initialization.
type Config struct {
	Width, Height int
	FPS           int
	Seed          int64
	LeadIn        time.Duration
	BeatsAt       func(time.Duration) float64
}

// Animation produces shapes for each frame of a video. The lifecycle is:
// Init → Process(note) for each paired note → Update(wallClock) for each
// frame → Flush for cleanup.
type Animation interface {
	Init(Config)
	Process(note timeline.Note)
	Update(wallClock time.Duration) []Shape
	Flush() []Shape
}

// Shape is a drawable element. Each concrete shape knows how to draw itself
// via DrawContext.
type Shape interface {
	Draw(ctx DrawContext)
}

// DrawContext provides typed drawing methods for each shape type.
// Implementations live in the render package.
type DrawContext interface {
	DrawParticle(Particle)
	DrawLine(Line)
	DrawGradient(Gradient)
	Image() *image.RGBA
}

// Type selects how circles are placed and move. The zero value is Default.
type Type uint8

const (
	// Deprecated: use the Animation interface instead.
	Default Type = iota
	// Deprecated: use the Animation interface instead.
	RightMotion
	// Deprecated: use the Animation interface instead.
	TopMotion
)

// Motion entry coordinates as fractions of the frame, and travel periods in beats.
const (
	// Deprecated: use the Animation interface instead.
	RightMotionStartX = 0.95
	// Deprecated: use the Animation interface instead.
	RightMotionBeatsAcross = 8.0
	// Deprecated: use the Animation interface instead.
	TopMotionStartY = 0.05
	// Deprecated: use the Animation interface instead.
	TopMotionBeatsAcross = 8.0
)

// MinimumSustainBeats keeps moving circles opaque until their center
// reaches the far edge. Default retains the MIDI-derived sustain duration.
//
// Deprecated: use the Animation interface instead.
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
//
// Deprecated: use the Animation interface instead.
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

// growthPerBeat is how much of its target radius a particle gains per beat.
const growthPerBeat = 0.5

// initialOpacity lets underlying particles show through from birth.
const initialOpacity = 0.8

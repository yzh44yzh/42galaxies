package animation

import (
	"image/color"
	"math"
	"math/rand"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// DefaultAnim is the default particle animation: particles appear at seeded
// random positions, grow while sustained, and fade after NoteOff.
type DefaultAnim struct {
	config    Config
	rng       *rand.Rand
	notes     []noteState
	count     int // number of active channels
	bands     [16]int
	active    [16]bool
	bandH     float64
	computed  bool
	positions []particlePos
}

type particlePos struct {
	X, Y, R float64
	C       color.NRGBA
}

// noteState is a note with its lifecycle fields.
type noteState struct {
	note timeline.Note
}

// Init sets up the animation with the given config.
func (a *DefaultAnim) Init(config Config) {
	a.config = config
	a.rng = rand.New(rand.NewSource(config.Seed))
	a.notes = nil
	a.count = 0
	a.bands = [16]int{}
	a.active = [16]bool{}
	a.computed = false
	a.positions = nil
}

// Process adds a note to the animation's internal state.
func (a *DefaultAnim) Process(note timeline.Note) {
	a.notes = append(a.notes, noteState{note: note})
}

// computePositions computes channel bands and particle positions.
func (a *DefaultAnim) computePositions() {
	for i := range a.active {
		a.active[i] = false
	}

	for _, n := range a.notes {
		a.active[n.note.Channel] = true
	}

	count := 0

	for ch, used := range a.active {
		if used {
			a.bands[ch] = count
			count++
		}
	}

	a.count = count
	a.bandH = float64(a.config.Height) / float64(count)
	a.positions = make([]particlePos, len(a.notes))
	a.rng = rand.New(rand.NewSource(a.config.Seed))

	for i, n := range a.notes {
		r := TargetRadius(n.note.Vel, a.config.Height) / float64(count)
		top := float64(a.bands[n.note.Channel]) * a.bandH
		randX := a.rng.Float64()
		randY := a.rng.Float64()

		a.positions[i] = particlePos{
			X: r + randX*float64(a.config.Width-2*int(r)),
			Y: top + r + randY*(a.bandH-2*r),
			R: r,
			C: PitchClassColor(uint8(n.note.Key) % 12),
		}
	}

	a.computed = true
}

// Update returns particles for the current wall-clock time.
func (a *DefaultAnim) Update(wallClock time.Duration) []Shape {
	if !a.computed {
		a.computePositions()
	}

	result := make([]Shape, 0, len(a.notes))

	for i, ns := range a.notes {
		// Shift note start/end by lead-in for wall-clock comparison.
		start := ns.note.Start + a.config.LeadIn
		end := ns.note.End + a.config.LeadIn

		if wallClock < start {
			continue // not born yet
		}

		beats := float64(0)

		if a.config.BeatsAt != nil {
			beats = a.config.BeatsAt(wallClock)
		}

		r := a.positions[i].R * (1 + growthPerBeat*(beats-ns.note.StartBeat))
		alpha := initialOpacity

		if wallClock > end {
			if ns.note.Fade <= 0 {
				continue // gone
			}

			alpha = initialOpacity * (1 - float64(wallClock-end)/float64(ns.note.Fade))

			if alpha <= 0 {
				continue
			}
		}

		c := a.positions[i].C
		c.A = uint8(math.Round(alpha * 255))
		result = append(result, Particle{X: a.positions[i].X, Y: a.positions[i].Y, R: r, C: c})
	}

	return result
}

// Flush returns any remaining shapes for cleanup.
func (a *DefaultAnim) Flush() []Shape {
	return nil
}

// VideoEnd returns the moment the last note has fully faded.
func (a *DefaultAnim) VideoEnd() time.Duration {
	var end time.Duration

	for _, n := range a.notes {
		e := n.note.End + n.note.Fade

		if e > end {
			end = e
		}
	}

	return end
}

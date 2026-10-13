// Package circles maps notes to the circles they spawn: target radius from
// velocity, color from pitch class, position from a seeded RNG (spec §6).
package circles

import (
	"image/color"
	"math"
	"math/rand"
	"sort"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// TargetRadius maps a note's velocity (0–127) to the circle's radius at
// birth: 20–240 px at 2560×1440, scaled proportionally with frame height
// (spec §6).
func TargetRadius(vel uint8, frameHeight int) float64 {
	const minR, maxR = 20.0, 240.0
	return (minR + (maxR-minR)*float64(vel)/127.0) * float64(frameHeight) / 1440.0
}

// PitchClassColor maps a pitch class (note number mod 12) to the circle
// color on the hue wheel: HSV (pc/12, 0.85, 1.0). Octaves share a color
// (spec §6).
func PitchClassColor(pc uint8) color.RGBA {
	r, g, b := hsv(float64(pc)/12.0, 0.85, 1.0)
	return color.RGBA{r, g, b, 0xFF}
}

// Place births one circle per note: birth at the note's start time shifted by
// the lead-in, NoteOff and fade carried over on the video timeline, color from
// pitch class, target radius from velocity, and a uniform-random position with
// margin ≥ target radius (fully in-frame at birth) drawn from a seeded RNG
// (spec §5-6). Circles are returned sorted by birth time for painter's-order
// compositing (spec §7); the RNG draws in that same order, so a given seed
// always yields the same layout.
func Place(notes []timeline.Note, seed int64, leadIn time.Duration) []render.Circle {
	cs := make([]render.Circle, len(notes))
	for i, n := range notes {
		cs[i] = render.Circle{
			At:        leadIn + n.Start,
			End:       leadIn + n.End,
			Fade:      n.Fade,
			StartBeat: n.StartBeat,
			EndBeat:   n.EndBeat,
			R:         TargetRadius(n.Vel, render.Height),
			C:         PitchClassColor(n.Key % 12),
		}
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].At < cs[j].At })
	rng := rand.New(rand.NewSource(seed))
	for i := range cs {
		r := cs[i].R
		cs[i].X = r + rng.Float64()*(render.Width-2*r)
		cs[i].Y = r + rng.Float64()*(render.Height-2*r)
	}
	return cs
}

// hsv is the standard HSV→RGB conversion, h, s, v ∈ [0, 1].
func hsv(h, s, v float64) (uint8, uint8, uint8) {
	i := math.Floor(h * 6)
	f := h*6 - i
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float64
	switch int(i) % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	case 5:
		r, g, b = v, p, q
	}
	return uint8(r * 255), uint8(g * 255), uint8(b * 255)
}

// Package circles maps notes to the circles they spawn: target radius from
// velocity, color from pitch class, position from a seeded RNG (spec §6).
package circles

import (
	"image/color"
	"math"
	"math/rand"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// TargetRadius maps a note's velocity (0–127) to the circle's radius at
// birth: 30–360 px at 2560×1440, scaled proportionally with frame height
// (spec §6).
func TargetRadius(vel uint8, frameHeight int) float64 {
	const minR, maxR = 30.0, 360.0

	return (minR + (maxR-minR)*float64(vel)/127.0) * float64(frameHeight) / 1440.0
}

// PitchClassColor maps a pitch class (note number mod 12) to the circle
// color on the hue wheel: HSV (pc/12, 0.85, 1.0). Octaves share a color
// (spec §6).
func PitchClassColor(pc uint8) color.RGBA {
	r, g, b := hsv(float64(pc)/12.0, 0.85, 1.0)

	return color.RGBA{r, g, b, 0xFF}
}

// Place births one circle per note: the note's lifecycle shifted onto the
// video timeline by the lead-in, color from pitch class, target radius from
// velocity scaled to the channel band height, and a uniform-random position
// vertically inside that band at birth, drawn from a seeded RNG (spec §5-6).
// Default uses random X fully in-frame; RightMotion fixes X at 95% of width,
// allowing initial clipping at the right edge. Both consume the same RNG
// draws so seed and Y positions remain consistent across animation types.
// Default and RightMotion use fixed equal-height bands in channel-number order;
// TopMotion uses equal-width columns in right-to-left channel order, random
// X within column margins, and fixed Y at 5% of height. Growth can extend
// beyond any band or column. Place does
// NOT sort: render.NewScene owns the birth-order sort for painter's-order
// compositing (spec §7). The RNG draws positions in the input order, so
// pass notes in a deterministic order (timeline.Read returns them sorted by
// start time) and a given seed always yields the same layout.
func Place(
	notes []timeline.Note,
	seed int64,
	leadIn time.Duration,
	kind animation.Type,
) []render.Circle {
	cs := make([]render.Circle, len(notes))

	if len(notes) == 0 {
		return cs
	}

	var active [16]bool

	for _, n := range notes {
		active[n.Channel] = true
	}

	var bands [16]int
	count := 0

	for channel, used := range active {
		if used {
			bands[channel] = count
			count++
		}
	}

	bandHeight := float64(render.Height) / float64(count)
	rng := rand.New(rand.NewSource(seed))

	for i, n := range notes {
		r := TargetRadius(n.Vel, render.Height) / float64(count)
		top := float64(bands[n.Channel]) * bandHeight
		randomX, randomY := rng.Float64(), rng.Float64()
		cs[i] = render.Circle{
			Animation: kind,
			Lifecycle: n.Lifecycle.Shifted(leadIn),
			R:         r,
			C:         PitchClassColor(n.Key % 12),
			X:         r + randomX*(float64(render.Width)-2*r),
			Y:         top + r + randomY*(bandHeight-2*r),
		}

		switch kind {
		case animation.RightMotion:
			cs[i].X = animation.RightMotionStartX * float64(render.Width)
		case animation.TopMotion:
			columnWidth := float64(render.Width) / float64(count)
			left := float64(count-1-bands[n.Channel]) * columnWidth
			cs[i].X = left + r + randomX*(columnWidth-2*r)
			cs[i].Y = animation.TopMotionStartY * float64(render.Height)
		}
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

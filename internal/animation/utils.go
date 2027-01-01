package animation

import (
	"image/color"
	"math"
)

// TargetRadius maps a note's velocity (0–127) to the particle's radius at
// birth: 30–360 px at 2560×1440, scaled proportionally with frame height.
func TargetRadius(vel uint8, frameHeight int) float64 {
	const minR, maxR = 30.0, 360.0

	return (minR + (maxR-minR)*float64(vel)/127.0) * float64(frameHeight) / 1440.0
}

// PitchClassColor maps a pitch class (note number mod 12) to the particle
// color on the hue wheel: HSV (pc/12, 0.85, 1.0). Octaves share a color.
func PitchClassColor(pc uint8) color.NRGBA {
	r, g, b := hsv(float64(pc)/12.0, 0.85, 1.0)

	return color.NRGBA{r, g, b, 0xFF}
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

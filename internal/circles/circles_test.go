package circles_test

import (
	"image/color"
	"math"
	"testing"

	"github.com/yzh44yzh/42galaxies/internal/circles"
)

// Target radius is a linear map of velocity 0–127 → 30–360 px at 2560×1440,
// scaled proportionally with frame height (spec §6).
func TestTargetRadius(t *testing.T) {
	for _, tc := range []struct {
		vel    uint8
		height int
		want   float64
	}{
		{0, 1440, 30},
		{127, 1440, 360},
		{64, 1440, 196.29921259842519}, // 30 + 330×64/127
		{127, 720, 180},                // half height, half radius
		{0, 720, 15},
	} {
		if got := circles.TargetRadius(tc.vel, tc.height); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf(
				"TargetRadius(%d, %d) = %v, want %v",
				tc.vel,
				tc.height,
				got,
				tc.want,
			)
		}
	}
}

// Circle color is the pitch class on a hue wheel: HSV (pc/12, 0.85, 1.0)
// (spec §6). Expected values worked out from the standard HSV→RGB conversion.
func TestPitchClassColor(t *testing.T) {
	for _, tc := range []struct {
		pc   uint8
		want color.RGBA
	}{
		{0, color.RGBA{255, 38, 38, 255}},   // C: red
		{1, color.RGBA{255, 146, 38, 255}},  // C#
		{2, color.RGBA{255, 255, 38, 255}},  // D: yellow
		{3, color.RGBA{146, 255, 38, 255}},  // D#
		{6, color.RGBA{38, 255, 255, 255}},  // F#: cyan
		{9, color.RGBA{146, 38, 255, 255}},  // A: violet
		{11, color.RGBA{255, 38, 146, 255}}, // B
	} {
		if got := circles.PitchClassColor(tc.pc); got != tc.want {
			t.Errorf("PitchClassColor(%d) = %v, want %v", tc.pc, got, tc.want)
		}
	}
}

// Every pitch class gets its own color.
func TestPitchClassColor_AllDistinct(t *testing.T) {
	seen := map[color.RGBA]int{}

	for pc := uint8(0); pc < 12; pc++ {
		seen[circles.PitchClassColor(pc)]++
	}

	if len(seen) != 12 {
		t.Errorf("got %d distinct colors for 12 pitch classes, want 12", len(seen))
	}
}

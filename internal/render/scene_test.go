package render_test

import (
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/render"
)

var (
	black = color.RGBA{0, 0, 0, 0xFF}
	red   = color.RGBA{255, 38, 38, 0xFF}  // pitch class 0
	cyan  = color.RGBA{38, 255, 255, 0xFF} // pitch class 6
)

func rgbaAt(img *image.RGBA, x, y int) color.RGBA {
	i := img.PixOffset(x, y)
	p := img.Pix
	return color.RGBA{p[i], p[i+1], p[i+2], p[i+3]}
}

// A circle appears exactly at its frame-quantized birth time: frame N shows
// t = N/60 s, so a birth time rounds to the nearest frame (max error ±8.3
// ms), and the circle persists to the end of the video (spec §4-5).
func TestScene_AppearsAtBirthFrameAndPersists(t *testing.T) {
	for _, tc := range []struct {
		at        time.Duration
		wantFrame int
	}{
		{0, 0},
		{8 * time.Millisecond, 0},    // 0.48 frames rounds down
		{16 * time.Millisecond, 1},   // 0.96 frames rounds up
		{500 * time.Millisecond, 30}, //
		{508 * time.Millisecond, 30}, // 30.48 rounds down
		{512 * time.Millisecond, 31}, // 30.72 rounds up
	} {
		c := render.Circle{X: 500, Y: 500, R: 100, C: red, At: tc.at}
		s := render.NewScene([]render.Circle{c}, black)

		if tc.wantFrame > 0 {
			if got := rgbaAt(s.Frame(tc.wantFrame-1), 500, 500); got != black {
				t.Errorf("At=%v frame %d (before birth): center = %v, want background %v",
					tc.at, tc.wantFrame-1, got, black)
			}
		}
		if got := rgbaAt(s.Frame(tc.wantFrame), 500, 500); got != red {
			t.Errorf("At=%v frame %d (birth): center = %v, want %v", tc.at, tc.wantFrame, got, red)
		}
		if got := rgbaAt(s.Frame(tc.wantFrame+600), 500, 500); got != red {
			t.Errorf("At=%v frame %d (later): center = %v, want %v — circles persist to video end",
				tc.at, tc.wantFrame+600, got, red)
		}
	}
}

// Overlapping circles composite with plain source-over alpha in painter's
// order: the later-born circle covers the earlier one in the overlap, and the
// scene sorts by birth time itself (spec §7).
func TestScene_LaterBornOnTop(t *testing.T) {
	first := render.Circle{X: 1000, Y: 720, R: 200, C: red, At: 0}
	second := render.Circle{X: 1200, Y: 720, R: 200, C: cyan, At: time.Second}
	// Passed in reverse birth order on purpose: the scene must sort.
	s := render.NewScene([]render.Circle{second, first}, black)

	// (1100, 720) is 100 px from both centers — deep inside both circles.
	if got := rgbaAt(s.Frame(0), 1100, 720); got != red {
		t.Errorf("before second birth: overlap = %v, want first circle %v", got, red)
	}
	img := s.Frame(60)
	if got := rgbaAt(img, 1100, 720); got != cyan {
		t.Errorf("after second birth: overlap = %v, want later-born %v on top", got, cyan)
	}
	// (900, 720) is inside the first circle only.
	if got := rgbaAt(img, 900, 720); got != red {
		t.Errorf("first-only region = %v, want %v", got, red)
	}
}

// Circle stamps are antialiased analytically: full coverage inside the rim, a
// ~1.5px linear coverage ramp at the rim, zero coverage outside (spec §8).
func TestScene_AntialiasedRim(t *testing.T) {
	c := render.Circle{X: 500, Y: 500, R: 100, C: red, At: 0}
	img := render.NewScene([]render.Circle{c}, black).Frame(0)

	if got := rgbaAt(img, 500, 500); got != red {
		t.Errorf("center = %v, want full-coverage %v", got, red)
	}
	if got := rgbaAt(img, 599, 500); got != red {
		t.Errorf("99px from center = %v, want full-coverage %v (rim starts at r-0.75)", got, red)
	}
	if rim := rgbaAt(img, 600, 500); rim.R == 0 || rim.R == 255 || rim.A != 255 {
		t.Errorf("rim pixel 100px from center = %v, want a partial blend of background and %v", rim, red)
	}
	if got := rgbaAt(img, 602, 500); got != black {
		t.Errorf("102px from center = %v, want background %v (past the ramp)", got, black)
	}
}

// Masks are cached keyed by radius quantized to 1px: radii rounding to the
// same integer draw the identical stamp, different integers draw differently
// (spec §8).
func TestScene_RadiusQuantizedTo1px(t *testing.T) {
	frame := func(r float64) *image.RGBA {
		c := render.Circle{X: 500, Y: 500, R: r, C: red, At: 0}
		return render.NewScene([]render.Circle{c}, black).Frame(0)
	}
	a, b, c := frame(100.2), frame(100.4), frame(104.6)
	diff := 0
	for y := 380; y < 620; y++ {
		for x := 380; x < 620; x++ {
			if rgbaAt(a, x, y) != rgbaAt(b, x, y) {
				t.Fatalf("r=100.2 and r=100.4 differ at (%d,%d): %v vs %v — want the same 100px mask",
					x, y, rgbaAt(a, x, y), rgbaAt(b, x, y))
			}
			if rgbaAt(a, x, y) != rgbaAt(c, x, y) {
				diff++
			}
		}
	}
	if diff == 0 {
		t.Error("r=100.2 and r=104.6 drew identically — want different masks (100px vs 105px)")
	}
}

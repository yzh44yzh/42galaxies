package render_test

import (
	"bytes"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/render"
)

var (
	visibleRed         = color.RGBA{204, 30, 30, 255}
	visibleCyanOverRed = color.RGBA{71, 210, 210, 255}
	black              = color.RGBA{0, 0, 0, 0xFF}
	red                = color.RGBA{255, 38, 38, 0xFF}  // pitch class 0
	cyan               = color.RGBA{38, 255, 255, 0xFF} // pitch class 6
)

// sustained is the lifecycle of a note that never ends within the test: the
// circle does not fade.
const sustained = time.Hour

func rgbaAt(img *image.RGBA, x, y int) color.RGBA {
	i := img.PixOffset(x, y)
	p := img.Pix

	return color.RGBA{p[i], p[i+1], p[i+2], p[i+3]}
}

// extent measures the drawn radius of a circle: the largest horizontal
// distance from its center to a non-background pixel on the center row. With
// 1px-quantized stamps this equals the quantized radius (±1 for rim
// anti-aliasing), whatever the circle's alpha.
func extent(img *image.RGBA, cx, cy int, bg color.RGBA) int {
	max := 0

	for x := cx + 1; x < img.Bounds().Max.X; x++ {
		if rgbaAt(img, x, cy) != bg {
			max = x - cx
		}
	}

	return max
}

// A circle appears exactly at its frame-quantized birth time: frame N shows
// t = N/60 s, so a birth time rounds to the nearest frame (max error ±8.3
// ms), and the circle persists while the note sustains (spec §4-5).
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
		c := render.Circle{
			X: 500,
			Y: 500,
			R: 100,
			C: red,
			Lifecycle: render.Lifecycle{
				Start: tc.at,
				End:   sustained,
				Fade:  time.Second,
			},
		}
		s := render.NewScene([]render.Circle{c}, black, nil)

		if tc.wantFrame > 0 {
			if got := rgbaAt(s.Frame(tc.wantFrame-1), 500, 500); got != black {
				t.Errorf(
					"At=%v frame %d (before birth): center = %v, want "+
						"background %v",
					tc.at, tc.wantFrame-1, got, black)
			}
		}

		if got := rgbaAt(s.Frame(tc.wantFrame), 500, 500); got != visibleRed {
			t.Errorf(
				"At=%v frame %d (birth): center = %v, want %v",
				tc.at,
				tc.wantFrame,
				got,
				visibleRed,
			)
		}

		if got := rgbaAt(s.Frame(tc.wantFrame+600), 500, 500); got != visibleRed {
			t.Errorf(
				"At=%v frame %d (still sustained): center = %v, want %v — "+
					"circles persist while the note sustains",
				tc.at, tc.wantFrame+600, got, visibleRed)
		}
	}
}

// Overlapping circles composite with plain source-over alpha in painter's
// order: the later-born circle blends over the earlier one in the overlap, and the
// scene sorts by birth time itself (spec §7).
func TestScene_LaterBornOnTop(t *testing.T) {
	first := render.Circle{
		X:         1000,
		Y:         720,
		R:         200,
		C:         red,
		Lifecycle: render.Lifecycle{Start: 0, End: sustained, Fade: time.Second},
	}
	second := render.Circle{
		X:         1200,
		Y:         720,
		R:         200,
		C:         cyan,
		Lifecycle: render.Lifecycle{Start: time.Second, End: sustained, Fade: time.Second},
	}

	// Passed in reverse birth order on purpose: the scene must sort.
	s := render.NewScene([]render.Circle{second, first}, black, nil)

	// (1100, 720) is 100 px from both centers — deep inside both circles.
	if got := rgbaAt(s.Frame(0), 1100, 720); got != visibleRed {
		t.Errorf("before second birth: overlap = %v, want first circle %v", got, visibleRed)
	}

	img := s.Frame(60)
	if got := rgbaAt(img, 1100, 720); got != visibleCyanOverRed {
		t.Errorf(
			"after second birth: overlap = %v, want later-born %v on top",
			got,
			visibleCyanOverRed,
		)
	}

	// (900, 720) is inside the first circle only.
	if got := rgbaAt(img, 900, 720); got != visibleRed {
		t.Errorf("first-only region = %v, want %v", got, visibleRed)
	}
}

// Circle stamps are antialiased analytically: full coverage inside the rim, a
// ~1.5px linear coverage ramp at the rim, zero coverage outside (spec §8).
func TestScene_AntialiasedRim(t *testing.T) {
	c := render.Circle{
		X:         500,
		Y:         500,
		R:         100,
		C:         red,
		Lifecycle: render.Lifecycle{Start: 0, End: sustained, Fade: time.Second},
	}
	img := render.NewScene([]render.Circle{c}, black, nil).Frame(0)

	if got := rgbaAt(img, 500, 500); got != visibleRed {
		t.Errorf("center = %v, want full-coverage %v", got, visibleRed)
	}

	if got := rgbaAt(img, 599, 500); got != visibleRed {
		t.Errorf(
			"99px from center = %v, want full-coverage %v (rim starts at r-0.75)",
			got,
			visibleRed,
		)
	}

	if rim := rgbaAt(img, 600, 500); rim.R == 0 || rim.R == 255 || rim.A != 255 {
		t.Errorf(
			"rim pixel 100px from center = %v, want a partial blend of background "+
				"and %v",
			rim,
			red,
		)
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
		c := render.Circle{
			X:         500,
			Y:         500,
			R:         r,
			C:         red,
			Lifecycle: render.Lifecycle{Start: 0, End: sustained, Fade: time.Second},
		}

		return render.NewScene([]render.Circle{c}, black, nil).Frame(0)
	}
	a, b, c := frame(100.2), frame(100.4), frame(104.6)
	diff := 0

	for y := 380; y < 620; y++ {
		for x := 380; x < 620; x++ {
			if rgbaAt(a, x, y) != rgbaAt(b, x, y) {
				t.Fatalf(
					"r=100.2 and r=100.4 differ at (%d,%d): %v vs %v — want "+
						"the same 100px mask",
					x, y, rgbaAt(a, x, y), rgbaAt(b, x, y))
			}

			if rgbaAt(a, x, y) != rgbaAt(c, x, y) {
				diff++
			}
		}
	}

	if diff == 0 {
		t.Error(
			"r=100.2 and r=104.6 drew identically — want different masks (100px vs " +
				"105px)",
		)
	}
}

// A sustained circle grows +50% of its target radius per beat (spec §5). The
// scene's beatsAt maps frame time to song beats; this fake runs at 120 BPM (2
// beats/s). Growth continues while the fade runs.
func TestScene_Growth(t *testing.T) {
	beatsAt := func(d time.Duration) float64 { return 2 * d.Seconds() } // 120 BPM
	c := render.Circle{
		X: 1000, Y: 720, R: 100, C: red,
		Lifecycle: render.Lifecycle{
			Start:     0,
			End:       time.Second,
			Fade:      time.Second,
			StartBeat: 0,
			EndBeat:   2,
		}, // NoteOff at beat 2 = t 1.0s at 120 BPM
	}
	s := render.NewScene([]render.Circle{c}, black, beatsAt)

	for _, tc := range []struct {
		frame int
		want  int // extent ≈ radius: 100 → 150 → 200 → 250 through fade
	}{
		{0, 100},   // t=0, 0 beats
		{30, 150},  // t=0.5s, 1 beat: +50%
		{60, 200},  // t=1.0s, 2 beats: +100%, NoteOff
		{90, 250},  // t=1.5s, mid-fade: growth continues
		{119, 298}, // t≈1.98s, nearly faded: still growing
	} {
		img := s.Frame(tc.frame)

		if got := extent(img, 1000, 720, black); got < tc.want-1 || got > tc.want+1 {
			t.Errorf("frame %d: extent = %d, want %d±1", tc.frame, got, tc.want)
		}
	}
}

// Without a beatsAt the scene cannot map time to beats, so circles hold their
// target radius while sustained (unit tests for static scenes rely on this).
func TestScene_NilBeatsAtMeansNoGrowth(t *testing.T) {
	c := render.Circle{
		X: 1000,
		Y: 720,
		R: 100,
		C: red,
		Lifecycle: render.Lifecycle{
			Start:     0,
			End:       sustained,
			Fade:      time.Second,
			StartBeat: 1,
			EndBeat:   99,
		},
	}
	s := render.NewScene([]render.Circle{c}, black, nil)

	if got := extent(s.Frame(600), 1000, 720, black); got != 100 {
		t.Errorf("extent = %d, want 100 (no growth without a tempo map)", got)
	}
}

// After NoteOff the alpha ramps linearly 0.8 → 0 over the fade span; the circle
// is removed at alpha 0 (spec §5). Fade 0.5s from t=1.0s: half-faded at
// t=1.25s, gone at t=1.5s.
func TestScene_Fade(t *testing.T) {
	c := render.Circle{
		X: 500,
		Y: 500,
		R: 100,
		C: red,
		Lifecycle: render.Lifecycle{
			Start: 0,
			End:   time.Second,
			Fade:  500 * time.Millisecond,
		},
	}
	s := render.NewScene([]render.Circle{c}, black, nil)

	if got := rgbaAt(s.Frame(60), 500, 500); got != visibleRed {
		t.Errorf(
			"at NoteOff (t=1.0s): center = %v, want initial opacity %v",
			got,
			visibleRed,
		)
	}

	// Half-way through the fade the center blends half the circle color over
	// the background: red {255,38,38} over black at alpha 0.4.
	mid := rgbaAt(s.Frame(75), 500, 500)
	want := color.RGBA{102, 15, 15, 0xFF}

	for ch, d := range map[string][2]int{
		"R": {int(mid.R), int(want.R)},
		"G": {int(mid.G), int(want.G)},
		"B": {int(mid.B), int(want.B)},
	} {
		if d[0] < d[1]-3 || d[0] > d[1]+3 {
			t.Errorf(
				"mid-fade (t=1.25s): center channel %s = %d, want %d±3 (linear "+
					"alpha ramp)",
				ch,
				d[0],
				d[1],
			)
		}
	}

	late := rgbaAt(s.Frame(89), 500, 500) // t≈1.483s: alpha ≈ 1/30

	if late == black || late.R >= mid.R {
		t.Errorf(
			"late fade (t≈1.483s): center = %v, want dimmer than mid-fade %v but "+
				"not yet background",
			late,
			mid,
		)
	}

	if got := rgbaAt(s.Frame(90), 500, 500); got != black {
		t.Errorf(
			"at fade end (t=1.5s): center = %v, want background %v — circle removed "+
				"at alpha 0",
			got,
			black,
		)
	}
}

// A zero fade removes the circle right after its End (no fade span).
func TestScene_ZeroFadeRemovedAfterEnd(t *testing.T) {
	c := render.Circle{
		X:         500,
		Y:         500,
		R:         100,
		C:         red,
		Lifecycle: render.Lifecycle{Start: 0, End: time.Second, Fade: 0},
	}
	s := render.NewScene([]render.Circle{c}, black, nil)

	if got := rgbaAt(s.Frame(60), 500, 500); got != visibleRed {
		t.Errorf("at End (t=1.0s): center = %v, want %v", got, visibleRed)
	}

	if got := rgbaAt(s.Frame(61), 500, 500); got != black {
		t.Errorf("after End with zero fade: center = %v, want background %v", got, black)
	}
}

// VideoEnd is the moment the last circle has fully faded: the video length
// replaces the fixed tail (spec §4).
func TestScene_VideoEnd(t *testing.T) {
	cs := []render.Circle{
		{
			Lifecycle: render.Lifecycle{
				Start: 0,
				End:   time.Second,
				Fade:  500 * time.Millisecond,
			},
		}, // gone 1.5s
		{
			Lifecycle: render.Lifecycle{
				Start: 0,
				End:   2 * time.Second,
				Fade:  time.Second,
			},
		}, // gone 3.0s
		{
			Lifecycle: render.Lifecycle{
				Start: 3 * time.Second,
				End:   4 * time.Second,
				Fade:  250 * time.Millisecond,
			},
		}, // gone 4.25s
	}

	if got := render.NewScene(cs, black, nil).VideoEnd(); got != 4250*time.Millisecond {
		t.Errorf("VideoEnd = %v, want 4.25s (max End+Fade)", got)
	}

	if got := render.NewScene(nil, black, nil).VideoEnd(); got != 0 {
		t.Errorf("VideoEnd of empty scene = %v, want 0", got)
	}
}

// Motion follows song beats across a tempo change, keeps Y fixed, and
// continues alongside growth during the fade. Seeking does not mutate positions.
func TestScene_RightMotion(t *testing.T) {
	beatsAt := func(d time.Duration) float64 {
		if d <= 2*time.Second {
			return 2 * d.Seconds()
		}

		return 4 + (d - 2*time.Second).Seconds()
	}
	c := render.Circle{
		Animation: animation.RightMotion,
		X:         2432, Y: 720, R: 10, C: red,
		Lifecycle: render.Lifecycle{
			Start:     time.Second,
			End:       2 * time.Second,
			Fade:      3 * time.Second,
			StartBeat: 2,
			EndBeat:   4,
		},
	}
	scene := render.NewScene([]render.Circle{c}, black, beatsAt)

	if got := rgbaAt(scene.Frame(59), 2432, 720); got != black {
		t.Fatalf("circle appeared before birth: %v", got)
	}

	for _, tc := range []struct{ frame, x, radius int }{
		{60, 2432, 10},  // birth at beat 2
		{90, 2112, 15},  // one beat later
		{120, 1792, 20}, // NoteOff, tempo slows from 120 to 60 BPM
		{180, 1472, 25}, // one slow beat, during fade
		{240, 1152, 30}, // still moving and growing through fade
	} {
		img := scene.Frame(tc.frame)
		left, right := render.Width, -1

		for x := 0; x < render.Width; x++ {
			if rgbaAt(img, x, 720) != black {
				left, right = min(left, x), max(right, x)
			}
		}

		if left != tc.x-tc.radius || right != tc.x+tc.radius {
			t.Errorf(
				"frame %d: bounds %d..%d, want %d..%d",
				tc.frame,
				left,
				right,
				tc.x-tc.radius,
				tc.x+tc.radius,
			)
		}
	}

	before := scene.Frame(60)
	scene.Frame(240)

	if !bytes.Equal(before.Pix, scene.Frame(60).Pix) {
		t.Error("frame rendering accumulated motion instead of evaluating from birth")
	}

	if got := scene.VideoEnd(); got != 5*time.Second {
		t.Errorf("motion changed video duration: %v", got)
	}

	if got := rgbaAt(scene.Frame(300), 832, 720); got != black {
		t.Errorf("circle still visible after fade: %v", got)
	}
}

func TestScene_TopMotion(t *testing.T) {
	beatsAt := func(d time.Duration) float64 {
		if d <= 2*time.Second {
			return 2 * d.Seconds()
		}

		return 4 + (d - 2*time.Second).Seconds()
	}
	c := render.Circle{Animation: animation.TopMotion, X: 1280, Y: 72, R: 10, C: red,
		Lifecycle: render.Lifecycle{
			Start:     time.Second,
			End:       2 * time.Second,
			Fade:      3 * time.Second,
			StartBeat: 2,
			EndBeat:   4,
		}}
	scene := render.NewScene([]render.Circle{c}, black, beatsAt)

	for _, tc := range []struct{ frame, y, radius int }{
		{60, 72, 10}, {90, 252, 15}, {120, 432, 20}, {180, 612, 25}, {240, 792, 30},
	} {
		img := scene.Frame(tc.frame)
		top, bottom := render.Height, -1

		for y := 0; y < render.Height; y++ {
			if rgbaAt(img, 1280, y) != black {
				top, bottom = min(top, y), max(bottom, y)
			}
		}

		if top != tc.y-tc.radius || bottom != tc.y+tc.radius {
			t.Errorf(
				"frame %d vertical bounds %d..%d, want %d..%d",
				tc.frame,
				top,
				bottom,
				tc.y-tc.radius,
				tc.y+tc.radius,
			)
		}
	}

	birth := scene.Frame(60)
	scene.Frame(240)

	if !bytes.Equal(birth.Pix, scene.Frame(60).Pix) {
		t.Error("motion accumulated when seeking")
	}

	if got := scene.VideoEnd(); got != 5*time.Second {
		t.Errorf("unexpected video end: %v", got)
	}
}

package circles_test

import (
	"fmt"
	"image/color"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/circles"
	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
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

// Place births one circle per note, preserving the input order (sorting by
// birth time for painter's-order compositing is render.NewScene's job,
// spec §7): birth time = note start + lead-in, color from pitch class
// (octaves share), radius from velocity (spec §6).
func TestPlace(t *testing.T) {
	notes := []timeline.Note{
		{
			Lifecycle: timeline.Lifecycle{Start: 1500 * time.Millisecond},
			Key:       72,
			Vel:       127,
		}, // C6: same color as C5
		{
			Lifecycle: timeline.Lifecycle{Start: 0},
			Key:       60,
			Vel:       64,
		}, // C5
		{
			Lifecycle: timeline.Lifecycle{Start: 500 * time.Millisecond},
			Key:       67,
			Vel:       1,
		}, // G5
	}
	got := circles.Place(notes, 1, 500*time.Millisecond, animation.Default)
	want := []render.Circle{
		{
			Lifecycle: render.Lifecycle{Start: 2000 * time.Millisecond},
			R:         360,
			C:         color.RGBA{255, 38, 38, 255},
		},
		{
			Lifecycle: render.Lifecycle{Start: 500 * time.Millisecond},
			R:         196.29921259842519,
			C:         color.RGBA{255, 38, 38, 255},
		},
		{
			Lifecycle: render.Lifecycle{Start: 1000 * time.Millisecond},
			R:         32.59842519685039,
			C:         color.RGBA{38, 146, 255, 255},
		},
	}

	if len(got) != len(want) {
		t.Fatalf("Place returned %d circles, want %d", len(got), len(want))
	}

	for i, c := range got {
		if c.Start != want[i].Start {
			t.Errorf(
				"circles[%d].Start = %v, want %v (input order preserved, "+
					"lead-in added)",
				i,
				c.Start,
				want[i].Start,
			)
		}

		if math.Abs(c.R-want[i].R) > 1e-9 {
			t.Errorf("circles[%d].R = %v, want %v", i, c.R, want[i].R)
		}

		if c.C != want[i].C {
			t.Errorf("circles[%d].C = %v, want %v", i, c.C, want[i].C)
		}
	}
}

// Place carries the note's lifecycle onto the circle, shifted onto the video
// timeline by the lead-in: birth and NoteOff times, fade length, and the
// beat-domain growth span (spec §5).
func TestPlace_LifecycleFields(t *testing.T) {
	notes := []timeline.Note{{
		Lifecycle: timeline.Lifecycle{
			Start:     500 * time.Millisecond,
			End:       1500 * time.Millisecond,
			Fade:      500 * time.Millisecond,
			StartBeat: 1, EndBeat: 3,
		},
		Key: 60, Vel: 64,
	}}
	got := circles.Place(notes, 1, 500*time.Millisecond, animation.Default)

	if len(got) != 1 {
		t.Fatalf("Place returned %d circles, want 1", len(got))
	}

	c := got[0]

	if c.Start != time.Second {
		t.Errorf("Start = %v, want 1s (lead-in + start)", c.Start)
	}

	if c.End != 2*time.Second {
		t.Errorf("End = %v, want 2s (lead-in + note end)", c.End)
	}

	if c.Fade != 500*time.Millisecond {
		t.Errorf("Fade = %v, want 500ms", c.Fade)
	}

	if c.StartBeat != 1 || c.EndBeat != 3 {
		t.Errorf(
			"beats = %v..%v, want 1..3 (growth domain is song beats, no lead-in)",
			c.StartBeat,
			c.EndBeat,
		)
	}
}

// Same seed → identical layout; different seed → different layout (spec §6).
func TestPlace_SeededReproducibility(t *testing.T) {
	notes := make([]timeline.Note, 16)

	for i := range notes {
		notes[i] = timeline.Note{
			Lifecycle: timeline.Lifecycle{
				Start: time.Duration(i) * 100 * time.Millisecond,
			},
			Key: uint8(60 + i),
			Vel: uint8(30 + 4*i),
		}
	}

	a := circles.Place(notes, 42, 0, animation.Default)
	b := circles.Place(notes, 42, 0, animation.Default)

	if !reflect.DeepEqual(a, b) {
		t.Error("same seed produced different layouts")
	}

	c := circles.Place(notes, 43, 0, animation.Default)

	if reflect.DeepEqual(a, c) {
		t.Error("different seeds produced identical layouts")
	}
}

// Every circle is fully in-frame at birth: margin ≥ target radius (spec §6).
func TestPlace_FullyInFrameAtBirth(t *testing.T) {
	notes := make([]timeline.Note, 64)

	for i := range notes {
		notes[i] = timeline.Note{
			Lifecycle: timeline.Lifecycle{
				Start: time.Duration(i) * 10 * time.Millisecond,
			},
			Key: uint8(i),
			Vel: uint8(1 + i%127),
		}
	}

	for seed := int64(0); seed < 8; seed++ {
		for _, c := range circles.Place(notes, seed, 0, animation.Default) {
			if c.X < c.R || c.X > float64(render.Width)-c.R || c.Y < c.R ||
				c.Y > float64(render.Height)-c.R {
				t.Errorf("seed %d: circle at (%v,%v) r=%v not fully in %dx%d frame",
					seed, c.X, c.Y, c.R, render.Width, render.Height)
			}
		}
	}
}

func TestPlace_ChannelBands(t *testing.T) {
	for _, count := range []int{1, 2, 3, 16} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			notes := make([]timeline.Note, count*2)

			for i := range notes {
				// Descending input order must not determine band order. Notes
				// for each channel recur later, after a long silent interval.
				channel := count - 1 - i%count
				notes[i] = timeline.Note{Channel: uint8(channel), Key: 60, Vel: 127,
					Lifecycle: timeline.Lifecycle{
						Start: time.Duration(i) * time.Minute,
					}}
			}

			for seed := int64(0); seed < 8; seed++ {
				got := circles.Place(notes, seed, 0, animation.Default)

				if !reflect.DeepEqual(
					got,
					circles.Place(notes, seed, 0, animation.Default),
				) {
					t.Fatal("channel layout is not deterministic")
				}

				for i, c := range got {
					height := float64(render.Height) / float64(count)
					top := float64(notes[i].Channel) * height

					if c.Y-c.R < top || c.Y+c.R > top+height || c.X < c.R ||
						c.X+c.R > float64(render.Width) {
						t.Errorf(
							"channel %d circle (%v,%v) radius %v "+
								"outside birth band %v..%v",
							notes[i].Channel,
							c.X,
							c.Y,
							c.R,
							top,
							top+height,
						)
					}

					if want := 360.0 / float64(count); c.R != want {
						t.Errorf("radius = %v, want %v", c.R, want)
					}
				}
			}
		})
	}
}

func TestPlace_UnusedChannelsDoNotLeaveGaps(t *testing.T) {
	notes := []timeline.Note{
		{Channel: 9, Key: 60, Vel: 127}, // channel 10 goes below channel 3
		{Channel: 2, Key: 60, Vel: 127},
	}
	cs := circles.Place(notes, 1, 0, animation.Default)

	if cs[0].Y-cs[0].R < 720 || cs[1].Y+cs[1].R > 720 || cs[0].R != 180 || cs[1].R != 180 {
		t.Fatalf("expected two filled bands in channel order, got %+v", cs)
	}

	if got := circles.Place(nil, 1, 0, animation.Default); len(got) != 0 {
		t.Errorf("empty notes spawned circles: %+v", got)
	}
}

func TestPlace_GrowthExtendsIntoNeighboringBand(t *testing.T) {
	notes := []timeline.Note{
		{
			Channel: 2,
			Key:     60,
			Vel:     127,
			Lifecycle: timeline.Lifecycle{
				End:  time.Second,
				Fade: 1500 * time.Millisecond,
			},
		},
		{Channel: 9, Key: 66, Vel: 127},
	}
	cs := circles.Place(notes, 1, 0, animation.Default)

	// Isolate the upper circle so the lower circle cannot color this pixel.
	scene := render.NewScene(
		cs[:1],
		color.RGBA{A: 255},
		func(d time.Duration) float64 { return 2 * d.Seconds() },
	)
	x, y := int(math.Round(cs[0].X)), 730 // just inside the lower band

	if p := scene.Frame(0).RGBAAt(x, y); p.R != 0 {
		t.Fatalf("upper circle already crosses the band at birth: %v", p)
	}

	if p := scene.Frame(90).RGBAAt(x, y); p.R == 0 {
		t.Error("growing upper circle was clipped at its band boundary")
	}
}

func TestPlace_RightMotion(t *testing.T) {
	notes := []timeline.Note{
		{Channel: 9, Key: 60, Vel: 127},
		{Channel: 2, Key: 66, Vel: 64},
	}

	for seed := int64(0); seed < 8; seed++ {
		moving := circles.Place(notes, seed, time.Second, animation.RightMotion)
		stationary := circles.Place(notes, seed, time.Second, animation.Default)

		for i, c := range moving {
			if c.Animation != animation.RightMotion ||
				c.X != 0.95*float64(render.Width) {
				t.Errorf(
					"right-motion circle has incorrect type or birth X: %+v",
					c,
				)
			}

			if c.Y != stationary[i].Y || c.R != stationary[i].R ||
				c.C != stationary[i].C ||
				c.Lifecycle != stationary[i].Lifecycle {
				t.Errorf(
					"animation changed Y, radius, color, or lifecycle: %+v "+
						"vs %+v",
					c,
					stationary[i],
				)
			}
		}

		if !reflect.DeepEqual(
			moving,
			circles.Place(notes, seed, time.Second, animation.RightMotion),
		) {
			t.Fatal("right-motion placement is not deterministic")
		}
	}
}

func TestPlace_TopMotionColumns(t *testing.T) {
	for _, count := range []int{1, 2, 7, 16} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			notes := make([]timeline.Note, count*2)

			for i := range notes {
				notes[i] = timeline.Note{Channel: uint8(
					count - 1 - i%count,
				), Key: 60, Vel: 127,
					Lifecycle: timeline.Lifecycle{
						Start: time.Duration(i) * time.Minute,
					}}
			}

			for seed := int64(0); seed < 8; seed++ {
				cs := circles.Place(notes, seed, time.Second, animation.TopMotion)

				if !reflect.DeepEqual(
					cs,
					circles.Place(
						notes,
						seed,
						time.Second,
						animation.TopMotion,
					),
				) {
					t.Fatal("top-motion positions are not deterministic")
				}

				for i, c := range cs {
					width := float64(render.Width) / float64(count)
					left := float64(count-1-int(notes[i].Channel)) * width

					if c.X-c.R < left || c.X+c.R > left+width {
						t.Errorf(
							"channel %d circle X=%v radius=%v "+
								"outside column %v..%v",
							notes[i].Channel,
							c.X,
							c.R,
							left,
							left+width,
						)
					}

					if c.Animation != animation.TopMotion || c.Y != 72 ||
						c.R != 360.0/float64(count) ||
						c.Start != notes[i].Start+time.Second {
						t.Errorf("unexpected top-motion circle: %+v", c)
					}
				}
			}
		})
	}

	// Unused MIDI channels leave no gaps: channel 3 right, channel 10 left.
	notes := []timeline.Note{{Channel: 9, Vel: 127}, {Channel: 2, Vel: 127}}
	cs := circles.Place(notes, 1, 0, animation.TopMotion)

	if cs[0].X+cs[0].R > 1280 || cs[1].X-cs[1].R < 1280 {
		t.Fatalf("channels not placed from right to left: %+v", cs)
	}
}

package circles_test

import (
	"image/color"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/circles"
	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// Target radius is a linear map of velocity 0–127 → 20–240 px at 2560×1440,
// scaled proportionally with frame height (spec §6).
func TestTargetRadius(t *testing.T) {
	for _, tc := range []struct {
		vel    uint8
		height int
		want   float64
	}{
		{0, 1440, 20},
		{127, 1440, 240},
		{64, 1440, 130.86614173228347}, // 20 + 220×64/127
		{127, 720, 120},                // half height, half radius
		{0, 720, 10},
	} {
		if got := circles.TargetRadius(tc.vel, tc.height); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("TargetRadius(%d, %d) = %v, want %v", tc.vel, tc.height, got, tc.want)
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
		{Lifecycle: timeline.Lifecycle{Start: 1500 * time.Millisecond}, Key: 72, Vel: 127}, // C6: same color as C5
		{Lifecycle: timeline.Lifecycle{Start: 0}, Key: 60, Vel: 64},                        // C5
		{Lifecycle: timeline.Lifecycle{Start: 500 * time.Millisecond}, Key: 67, Vel: 1},    // G5
	}
	got := circles.Place(notes, 1, 500*time.Millisecond)
	want := []render.Circle{
		{Lifecycle: render.Lifecycle{Start: 2000 * time.Millisecond}, R: 240, C: color.RGBA{255, 38, 38, 255}},
		{Lifecycle: render.Lifecycle{Start: 500 * time.Millisecond}, R: 130.86614173228347, C: color.RGBA{255, 38, 38, 255}},
		{Lifecycle: render.Lifecycle{Start: 1000 * time.Millisecond}, R: 21.732283464566929, C: color.RGBA{38, 146, 255, 255}},
	}
	if len(got) != len(want) {
		t.Fatalf("Place returned %d circles, want %d", len(got), len(want))
	}
	for i, c := range got {
		if c.Start != want[i].Start {
			t.Errorf("circles[%d].Start = %v, want %v (input order preserved, lead-in added)", i, c.Start, want[i].Start)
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
			Start: 500 * time.Millisecond, End: 1500 * time.Millisecond, Fade: 500 * time.Millisecond,
			StartBeat: 1, EndBeat: 3,
		},
		Key: 60, Vel: 64,
	}}
	got := circles.Place(notes, 1, 500*time.Millisecond)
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
		t.Errorf("beats = %v..%v, want 1..3 (growth domain is song beats, no lead-in)", c.StartBeat, c.EndBeat)
	}
}

// Same seed → identical layout; different seed → different layout (spec §6).
func TestPlace_SeededReproducibility(t *testing.T) {
	notes := make([]timeline.Note, 16)
	for i := range notes {
		notes[i] = timeline.Note{Lifecycle: timeline.Lifecycle{Start: time.Duration(i) * 100 * time.Millisecond}, Key: uint8(60 + i), Vel: uint8(30 + 4*i)}
	}
	a := circles.Place(notes, 42, 0)
	b := circles.Place(notes, 42, 0)
	if !reflect.DeepEqual(a, b) {
		t.Error("same seed produced different layouts")
	}
	c := circles.Place(notes, 43, 0)
	if reflect.DeepEqual(a, c) {
		t.Error("different seeds produced identical layouts")
	}
}

// Every circle is fully in-frame at birth: margin ≥ target radius (spec §6).
func TestPlace_FullyInFrameAtBirth(t *testing.T) {
	notes := make([]timeline.Note, 64)
	for i := range notes {
		notes[i] = timeline.Note{Lifecycle: timeline.Lifecycle{Start: time.Duration(i) * 10 * time.Millisecond}, Key: uint8(i), Vel: uint8(1 + i%127)}
	}
	for seed := int64(0); seed < 8; seed++ {
		for _, c := range circles.Place(notes, seed, 0) {
			if c.X < c.R || c.X > float64(render.Width)-c.R || c.Y < c.R || c.Y > float64(render.Height)-c.R {
				t.Errorf("seed %d: circle at (%v,%v) r=%v not fully in %dx%d frame",
					seed, c.X, c.Y, c.R, render.Width, render.Height)
			}
		}
	}
}

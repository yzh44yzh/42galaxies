package main

// End-to-end tests: MIDI fixture in → mp4 out → frames decoded back with
// ffmpeg → pixel assertions. h264/yuv420p is lossy, so color assertions use
// a per-channel tolerance; positions come from the same circles.Place call
// the CLI wiring uses (default seed 1, lead-in 0.5s).

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/circles"
	"github.com/yzh44yzh/42galaxies/internal/miditest"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
}

// decodeFrame extracts frame n (0-based) from an mp4 via ffmpeg.
func decodeFrame(t *testing.T, mp4 string, n int) image.Image {
	t.Helper()
	p := filepath.Join(t.TempDir(), "frame.png")
	cmd := exec.Command("ffmpeg", "-y", "-i", mp4,
		"-vf", fmt.Sprintf(`select=eq(n\,%d)`, n), "-vframes", "1", p)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("extracting frame %d of %s: %v\n%s", n, mp4, err, out)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func close(a, b, tol int) bool { return a > b-tol && a < b+tol }

// nearColor reports whether the pixel at (x, y) is within tol per channel of
// want (decoded video never matches the rendered RGBA exactly).
func nearColor(img image.Image, x, y int, want color.RGBA, tol int) bool {
	r, g, b, _ := img.At(x, y).RGBA()
	return close(int(r>>8), int(want.R), tol) &&
		close(int(g>>8), int(want.G), tol) &&
		close(int(b>>8), int(want.B), tol)
}

// countColor counts pixels within tol per channel of want.
func countColor(img image.Image, want color.RGBA, tol int) int {
	n := 0
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if nearColor(img, x, y, want, tol) {
				n++
			}
		}
	}
	return n
}

// place runs the same note→circle mapping the CLI wiring uses, so tests can
// assert where the circles should land without duplicating its logic.
func place(t *testing.T, data []byte, seed int64) []struct {
	X, Y float64
	R    float64
	C    color.RGBA
	At   time.Duration
} {
	t.Helper()
	notes, _, err := timeline.Notes(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("timeline.Notes: %v", err)
	}
	cs := circles.Place(notes, seed, 500*time.Millisecond)
	out := make([]struct {
		X, Y float64
		R    float64
		C    color.RGBA
		At   time.Duration
	}, len(cs))
	for i, c := range cs {
		out[i].X, out[i].Y, out[i].R, out[i].C, out[i].At = c.X, c.Y, c.R, c.C, c.At
	}
	return out
}

// A single NoteOn spawns one circle that appears at its frame-quantized
// birth frame (note at song t=0 + 0.5s lead-in → frame 30), in the note's
// pitch-class color, and persists to the end of the video (acceptance: "one
// circle appearing at the correct frame, in the expected pitch-class color").
func TestEndToEnd_SingleNote(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	mid := filepath.Join(dir, "one.mid")
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM: 0.5s per beat
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if err := run([]string{mid, "-o", out}, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}

	cs := place(t, data, 1)
	if len(cs) != 1 {
		t.Fatalf("Place returned %d circles, want 1", len(cs))
	}
	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	want := circles.PitchClassColor(60 % 12)

	if nearColor(decodeFrame(t, out, 29), cx, cy, want, 16) {
		t.Errorf("frame 29 (before birth): circle color already visible at (%d,%d)", cx, cy)
	}
	if !nearColor(decodeFrame(t, out, 30), cx, cy, want, 16) {
		t.Errorf("frame 30 (birth): pixel (%d,%d) is not the pitch-class color %v", cx, cy, want)
	}
	if !nearColor(decodeFrame(t, out, 100), cx, cy, want, 16) {
		t.Errorf("frame 100 (later): circle did not persist at (%d,%d)", cx, cy)
	}
}

// Same input + same (default) seed → byte-identical output, and the output
// really does contain the circle (acceptance: "byte-identical output across
// runs").
func TestEndToEnd_DeterministicBytes(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	mid := filepath.Join(dir, "song.mid")
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(240, miditest.NoteOn(66, 90)),
		miditest.E(240, miditest.NoteOff(60)),
		miditest.E(240, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}
	var outs [][]byte
	for i := range 2 {
		out := filepath.Join(dir, fmt.Sprintf("out%d.mp4", i))
		if err := run([]string{mid, "-o", out}, io.Discard); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		outs = append(outs, b)
	}
	if !bytes.Equal(outs[0], outs[1]) {
		t.Error("two runs with the same input and default seed produced different bytes")
	}
	if countColor(decodeFrame(t, filepath.Join(dir, "out0.mp4"), 60), circles.PitchClassColor(0), 16) == 0 {
		t.Error("rendered video contains no circle-color pixels — circles are not being drawn")
	}
}

// Two overlapping circles composite source-over with the later-born on top
// (acceptance: "visible in a two-note overlapping fixture"). Seed 2 places
// the two 240px circles with centers 279px apart — a deep full-coverage lens.
func TestEndToEnd_LaterBornOnTop(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	mid := filepath.Join(dir, "two.mid")
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 127)),   // red, born t=0
		miditest.E(480, miditest.NoteOn(66, 127)), // cyan, born t=0.5s
		miditest.E(0, miditest.NoteOff(60)),
		miditest.E(480, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if err := run([]string{mid, "-o", out, "--seed", "2"}, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}

	cs := place(t, data, 2)
	if len(cs) != 2 {
		t.Fatalf("Place returned %d circles, want 2", len(cs))
	}
	c1, c2 := cs[0], cs[1]
	d := math.Hypot(c1.X-c2.X, c1.Y-c2.Y)
	if d >= c1.R+c2.R-100 {
		t.Fatalf("fixture broken: circles (r %.0f, %.0f) no longer deeply overlap (d=%.0f)", c1.R, c2.R, d)
	}
	// Midpoint of the centers: deep inside both circles. The unit vector from
	// c2 to c1, extended (r-10) past c1's center: inside c1 only.
	mx, my := int(math.Round((c1.X+c2.X)/2)), int(math.Round((c1.Y+c2.Y)/2))
	ux, uy := (c1.X-c2.X)/d, (c1.Y-c2.Y)/d
	ox, oy := int(math.Round(c1.X+ux*(c1.R-10))), int(math.Round(c1.Y+uy*(c1.R-10)))

	img := decodeFrame(t, out, 100) // both born by frame 60
	if !nearColor(img, mx, my, c2.C, 16) {
		t.Errorf("overlap (%d,%d) = pixel not near later-born color %v", mx, my, c2.C)
	}
	if !nearColor(img, ox, oy, c1.C, 16) {
		t.Errorf("first-only region (%d,%d) = pixel not near earlier color %v", ox, oy, c1.C)
	}
}

// A chord — several NoteOns in the same frame — shows several independent
// circles (acceptance: chord fixture).
func TestEndToEnd_Chord(t *testing.T) {
	requireFFmpeg(t)
	dir := t.TempDir()
	mid := filepath.Join(dir, "chord.mid")
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)), // pc 0: red
		miditest.E(0, miditest.NoteOn(64, 100)), // pc 4: green
		miditest.E(0, miditest.NoteOn(67, 100)), // pc 7: blue
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.NoteOff(64)),
		miditest.E(0, miditest.NoteOff(67)),
		miditest.E(0, miditest.EOT),
	))
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out.mp4")
	if err := run([]string{mid, "-o", out}, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}

	img := decodeFrame(t, out, 30)
	for _, pc := range []uint8{0, 4, 7} {
		if n := countColor(img, circles.PitchClassColor(pc), 16); n < 20000 {
			t.Errorf("pitch class %d: only %d px of its color visible, want a substantial circle (≥20000)", pc, n)
		}
	}
}

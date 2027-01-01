package main

// End-to-end tests: MIDI fixture in → mp4 out → frames decoded back with
// ffmpeg → pixel assertions. h264/yuv420p is lossy, so color assertions use
// a per-channel tolerance; positions come from the same circles.Place call
// the CLI wiring uses (default seed 1, lead-in 0.5s).
import (
	"bufio"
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
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/circles"
	"github.com/yzh44yzh/42galaxies/internal/miditest"
	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not on PATH")
	}
}

// nolint:unparam // test helper: name varies per call site.
func samplePath(t *testing.T, name string) string {
	t.Helper()

	_, file, _, ok := runtime.Caller(0)

	if !ok {
		t.Fatal("samplePath: no caller")
	}

	return filepath.Join(filepath.Dir(file), "..", "..", "samples", name)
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

	defer f.Close() //nolint:errcheck // test helper, caller handles t.Fatal.

	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}

	return img
}

// frameCount counts the video stream's frames with ffprobe.
func frameCount(t *testing.T, mp4 string) int {
	t.Helper()

	out, err := exec.Command("ffprobe", "-v", "error", "-count_frames",
		"-select_streams", "v:0", "-show_entries", "stream=nb_read_frames",
		"-of", "csv=p=0", mp4).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", mp4, err)
	}

	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("parsing ffprobe frame count %q: %v", out, err)
	}

	return n
}

// near reports whether a is within tol of b.
func near(a, b, tol int) bool { return a > b-tol && a < b+tol }

// nearColor reports whether the pixel at (x, y) is within tol per channel of
// want (decoded video never matches the rendered RGBA exactly).
func nearColor(img image.Image, x, y int, want color.RGBA, tol int) bool {
	r, g, b, _ := img.At(x, y).RGBA()

	return near(int(r>>8), int(want.R), tol) &&
		near(int(g>>8), int(want.G), tol) &&
		near(int(b>>8), int(want.B), tol)
}

// visibleColor is the expected 80%-opaque fill over a solid background.
func visibleColor(c, bg color.RGBA) color.RGBA {
	blend := func(fg, back uint8) uint8 {
		return uint8(math.Round(0.8*float64(fg) + 0.2*float64(back)))
	}

	return color.RGBA{blend(c.R, bg.R), blend(c.G, bg.G), blend(c.B, bg.B), 255}
}

func onBlack(c color.RGBA) color.RGBA { return visibleColor(c, color.RGBA{0, 0, 0, 255}) }

// channel reads one color channel ('r', 'g', 'b') of the pixel at (x, y).
func channel(img image.Image, x, y int, ch byte) int {
	r, g, b, _ := img.At(x, y).RGBA()

	switch ch {
	case 'r':
		return int(r >> 8)
	case 'g':
		return int(g >> 8)
	default:
		return int(b >> 8)
	}
}

// countColor counts pixels within tol per channel of want.
// nolint:unparam // test helper: tol varies per call site.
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

// hExtent measures a circle's drawn radius on decoded video: the largest
// horizontal distance from the center to a pixel near the circle's color on
// the center row.
func hExtent(img image.Image, cx, cy int, want color.RGBA, tol int) int {
	max := 0

	for x := cx + 1; x < img.Bounds().Max.X; x++ {
		if nearColor(img, x, cy, want, tol) {
			max = x - cx
		}
	}

	return max
}

// place runs the same note→circle mapping the CLI wiring uses, so tests can
// assert where the circles should land without duplicating its logic.
func place(t *testing.T, data []byte, seed int64) []struct {
	X, Y float64
	R    float64
	C    color.RGBA
} {
	t.Helper()

	tl, err := timeline.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("timeline.Read: %v", err)
	}

	cs := circles.Place(tl.Notes, seed, 500*time.Millisecond, animation.Default)
	out := make([]struct {
		X, Y float64
		R    float64
		C    color.RGBA
	}, len(cs))

	for i, c := range cs {
		out[i].X, out[i].Y, out[i].R, out[i].C = c.X, c.Y, c.R, c.C
	}

	return out
}

func renderFixture(t *testing.T, dir, name string, data []byte, args ...string) string {
	t.Helper()

	mid := filepath.Join(dir, name+".mid")
	if err := os.WriteFile(mid, data, 0o644); err != nil {
		t.Fatal(err)
	}

	out := filepath.Join(dir, name+".mp4")
	var stdout bytes.Buffer

	if err := run(append([]string{mid, "-o", out}, args...), &stdout, io.Discard); err != nil {
		t.Fatalf("run: %v", err)
	}

	text := stdout.String()

	if !strings.Contains(text, "\nRendering: 0%") ||
		!strings.HasSuffix(text, "\rRendering: 100%\n") {
		t.Fatalf("missing progress start or completion in stdout: %q", text)
	}

	last := -1

	for _, match := range regexp.MustCompile(`Rendering: (\d+)%`).FindAllStringSubmatch(
		text,
		-1,
	) {
		percent, _ := strconv.Atoi(match[1])

		if percent <= last || percent > 100 {
			t.Fatalf("progress is not increasing: %q", text)
		}

		last = percent
	}

	return out
}

// A single sustained note: appears at its frame-quantized birth frame, grows
// while sustained (+50% of target radius per beat at 120 BPM: ~130px in 0.45s
// at velocity 100), fades linearly over three beats after NoteOff, and the video
// ends when the fade completes (acceptance: growth, fade, video length).
//
// Timeline (120 BPM, TPQN 480, note ticks 0→480): born t=0 → frame 30 with
// the 0.5s lead-in; NoteOff t=0.5 → frame 60; fade 1.5s → gone at frame 150.
// Video length = lead-in + fade end = 2.5s → exactly 150 frames.
func TestEndToEnd_SingleNoteLifecycle(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM: 0.5s per beat
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, dir, "one", data)

	if got := frameCount(t, out); got != 150 {
		t.Errorf(
			"video = %d frames, want 150 (0.5s lead-in + note end at 0.5s + 1.5s fade)",
			got,
		)
	}

	cs := place(t, data, 1)

	if len(cs) != 1 {
		t.Fatalf("Place returned %d circles, want 1", len(cs))
	}

	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	want := onBlack(circles.PitchClassColor(60 % 12))

	if nearColor(decodeFrame(t, out, 29), cx, cy, want, 16) {
		t.Errorf("frame 29 (before birth): circle color already visible at (%d,%d)", cx, cy)
	}

	if !nearColor(decodeFrame(t, out, 30), cx, cy, want, 16) {
		t.Errorf(
			"frame 30 (birth): pixel (%d,%d) is not the pitch-class color %v",
			cx,
			cy,
			want,
		)
	}

	// Growth: the circle is visibly larger mid-sustain than at birth.
	// Birth radius 290 (velocity 100); at frame 57 (t=0.95s, 0.9 beats
	// sustained) the radius is 290·1.45 ≈ 420.
	birth := hExtent(decodeFrame(t, out, 30), cx, cy, want, 48)
	grown := hExtent(decodeFrame(t, out, 57), cx, cy, want, 48)

	if grown-birth < 25 {
		t.Errorf(
			"no visible growth: extent %d at birth, %d mid-sustain, want a ≥25px "+
				"increase",
			birth,
			grown,
		)
	}

	// Fade: the center dims monotonically through the fade span.
	r90 := channel(decodeFrame(t, out, 90), cx, cy, 'r')   // alpha 0.8 × 2/3
	r105 := channel(decodeFrame(t, out, 105), cx, cy, 'r') // alpha 0.4
	r120 := channel(decodeFrame(t, out, 120), cx, cy, 'r') // alpha 0.8 × 1/3

	if r90 <= r105+20 || r105 <= r120+20 {
		t.Errorf(
			"fade not monotonic: R at frames 90/105/120 = %d/%d/%d, want strictly "+
				"decreasing",
			r90,
			r105,
			r120,
		)
	}

	if r105 < 86 || r105 > 118 {
		t.Errorf("frame 105 mid-fade: R = %d, want ≈102 (40%% of 255)", r105)
	}

	// The last frame of the video is nearly faded out (alpha 0.8/90).
	last := decodeFrame(t, out, 149)

	if channel(last, cx, cy, 'r') > 32 {
		t.Errorf(
			"last frame: R = %d, want nearly faded out (<32)",
			channel(last, cx, cy, 'r'),
		)
	}
}

// Three-beat fades follow the full tempo map: A crosses the tempo change
// and fades for 2.5s, while B fades for 3s at 60 BPM. Including the lead-in,
// the video ends at 5.5s (330 frames).
func TestEndToEnd_FadeFollowsNoteOffTempo(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)), // 120 BPM
		miditest.E(0, miditest.NoteOn(60, 127)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(480, miditest.Tempo(1000000)), // 60 BPM from tick 960
		miditest.E(0, miditest.NoteOn(66, 127)),
		miditest.E(480, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, dir, "tempo", data)

	if got := frameCount(t, out); got != 330 {
		t.Errorf(
			"video = %d frames, want 330 (0.5s lead-in + second fade ending 5.0s in)",
			got,
		)
	}

	cs := place(t, data, 1)

	if len(cs) != 2 {
		t.Fatalf("Place returned %d circles, want 2", len(cs))
	}

	ax, ay := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	bx, by := int(math.Round(cs[1].X)), int(math.Round(cs[1].Y))

	// A's three-beat fade crosses the tempo change and lasts 2.5s;
	// B's lasts 3s. Sample before B's birth and after A is gone to avoid
	// overlapping circles contaminating the center-color assertions.
	if r := channel(decodeFrame(t, out, 75), ax, ay, 'r'); !near(r, 184, 16) {
		t.Errorf("A end + 0.25s: R = %d, want ≈184 (90%% of initial opacity)", r)
	}

	if g := channel(decodeFrame(t, out, 285), bx, by, 'g'); !near(g, 51, 16) {
		t.Errorf("B end + 2.25s: G = %d, want ≈51 (25%% of initial opacity)", g)
	}
}

// A hanging note (no NoteOff in the file) ends at end-of-track, sustains and
// fades like any note, and the video still ends at its fade-out (acceptance:
// hanging-note fixture renders to completion).
//
// Timeline (120 BPM, NoteOn at tick 0, end-of-track at tick 480): NoteOff
// taken at t=0.5s → frame 60 with lead-in; gone at frame 150. Video: 150
// frames.
func TestEndToEnd_HangingNote(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.EOT), // no NoteOff: ends at end-of-track
	))
	out := renderFixture(t, dir, "hanging", data)

	if got := frameCount(t, out); got != 150 {
		t.Errorf(
			"video = %d frames, want 150 (hanging note ends at t=0.5s, then fades "+
				"1.5s)",
			got,
		)
	}

	cs := place(t, data, 1)

	if len(cs) != 1 {
		t.Fatalf("Place returned %d circles, want 1", len(cs))
	}

	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	want := onBlack(circles.PitchClassColor(60 % 12))

	if !nearColor(decodeFrame(t, out, 60), cx, cy, want, 16) {
		t.Errorf(
			"frame 60 (end-of-track): circle not at initial opacity %v — hanging "+
				"note should sustain to end-of-track",
			want,
		)
	}

	if r := channel(decodeFrame(t, out, 105), cx, cy, 'r'); r < 86 || r > 118 {
		t.Errorf("frame 105: R = %d, want ≈102 (mid-fade after end-of-track)", r)
	}

	if r := channel(decodeFrame(t, out, 149), cx, cy, 'r'); r > 32 {
		t.Errorf("last frame: R = %d, want nearly faded out (<32)", r)
	}
}

// Same input + same (default) seed → byte-identical output, and the output
// really does contain the circle (acceptance: "byte-identical output across
// runs").
func TestEndToEnd_DeterministicBytes(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(240, miditest.NoteOn(66, 90)),
		miditest.E(240, miditest.NoteOff(60)),
		miditest.E(240, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	outs := make([][]byte, 2)

	for i := range 2 {
		var args []string

		if i == 1 {
			args = []string{"--animation", "default"}
		}

		out := renderFixture(t, dir, fmt.Sprintf("det%d", i), data, args...)
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}

		outs = append(outs, b)
	}

	if !bytes.Equal(outs[0], outs[1]) {
		t.Error("two runs with the same input and default seed produced different bytes")
	}

	if countColor(
		decodeFrame(t, filepath.Join(dir, "det0.mp4"), 60),
		onBlack(circles.PitchClassColor(0)),
		16,
	) == 0 {
		t.Error(
			"rendered video contains no circle-color pixels — circles are not being " +
				"drawn",
		)
	}
}

// diffPixels counts the pixels whose channels differ by more than tol
// between two same-size frames.
func diffPixels(a, b image.Image, tol int) int {
	n := 0
	bounds := a.Bounds()

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			ar, ag, ab, _ := a.At(x, y).RGBA()
			br, bg, bb, _ := b.At(x, y).RGBA()

			if !near(int(ar>>8), int(br>>8), tol) ||
				!near(int(ag>>8), int(bg>>8), tol) ||
				!near(int(ab>>8), int(bb>>8), tol) {
				n++
			}
		}
	}

	return n
}

// The --seed flag drives circle placement: the same fixture rendered with
// two different seeds puts the circles in different places, so the rendered
// frames differ over whole circle areas (acceptance: "--seed changes circle
// placement"). Both renders still show both circles — only the layout moves.
func TestEndToEnd_SeedChangesPlacement(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 127)),
		miditest.E(480, miditest.NoteOn(66, 127)),
		miditest.E(0, miditest.NoteOff(60)),
		miditest.E(480, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	outA := renderFixture(t, dir, "seed1", data, "--seed", "1")
	outB := renderFixture(t, dir, "seed42", data, "--seed", "42")

	// The two layouts must actually differ, else the frame comparison below
	// proves nothing.
	a, b := place(t, data, 1), place(t, data, 42)
	moved := false

	for i := range a {
		if math.Hypot(a[i].X-b[i].X, a[i].Y-b[i].Y) > a[i].R {
			moved = true
		}
	}

	if !moved {
		t.Fatal("fixture broken: seeds 1 and 42 place circles at nearly the same spots")
	}

	// Frame 60: both circles born and at 80% opacity in both renders.
	frameA, frameB := decodeFrame(t, outA, 60), decodeFrame(t, outB, 60)

	if n := diffPixels(frameA, frameB, 32); n < 20000 {
		t.Errorf(
			"frames from different seeds differ in only %d px, want circle-scale "+
				"movement (≥20000)",
			n,
		)
	}

	for _, img := range []image.Image{frameA, frameB} {
		if countColor(img, onBlack(circles.PitchClassColor(0)), 16) == 0 {
			t.Error(
				"render contains no circle-color pixels — circles are not being " +
					"drawn",
			)
		}
	}
}

// --background white flips only the background fill: the white render shows
// the same circle at the same position with the same color as the default
// black render, over a white field (acceptance: "white-background video with
// identical circle geometry").
func TestEndToEnd_WhiteBackground(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	black := renderFixture(t, dir, "bgblack", data)
	white := renderFixture(t, dir, "bgwhite", data, "--background", "white")
	cs := place(t, data, 1)
	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	want := onBlack(circles.PitchClassColor(60 % 12))
	blackFrame, whiteFrame := decodeFrame(t, black, 30), decodeFrame(t, white, 30)

	// Identical circle geometry: the same center carries the 80%-opaque
	// pitch-class color blended over each background.
	if !nearColor(blackFrame, cx, cy, want, 16) ||
		!nearColor(
			whiteFrame,
			cx,
			cy,
			visibleColor(circles.PitchClassColor(0), color.RGBA{255, 255, 255, 255}),
			16,
		) {
		t.Errorf(
			"circle center (%d,%d) is not the pitch-class color %v in both renders",
			cx,
			cy,
			want,
		)
	}

	// Corners are outside the birth circle (fully in-frame at birth, spec §6):
	// they carry only the background fill.
	for _, p := range []image.Point{{10, 10}, {2549, 10}, {10, 1429}, {2549, 1429}} {
		if !nearColor(whiteFrame, p.X, p.Y, color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}, 16) {
			t.Errorf("white render: corner (%d,%d) is not white", p.X, p.Y)
		}

		if !nearColor(blackFrame, p.X, p.Y, color.RGBA{0, 0, 0, 0xFF}, 16) {
			t.Errorf("black render: corner (%d,%d) is not black", p.X, p.Y)
		}
	}

	// Nearly all of the white render's 2560×1440 frame is background.
	if n := countColor(whiteFrame, color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}, 16); n < 3000000 {
		t.Errorf(
			"white render has only %d near-white px, want most of the 2560×1440 frame",
			n,
		)
	}
}

// --lead-in 0 drops the pre-roll: the first note is born at frame 0 and the
// video is exactly the note's span plus its fade (acceptance: "first note at
// frame 0"). Circle positions don't depend on the lead-in.
func TestEndToEnd_LeadInZero(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, dir, "noleadin", data, "--lead-in", "0")

	// No lead-in: video = note end 0.5s + three-beat fade 1.5s = 120 frames.
	if got := frameCount(t, out); got != 120 {
		t.Errorf("video = %d frames, want 120 (no lead-in: note end 0.5s + 1.5s fade)", got)
	}

	cs := place(t, data, 1)
	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))
	want := onBlack(circles.PitchClassColor(60 % 12))

	if !nearColor(decodeFrame(t, out, 0), cx, cy, want, 16) {
		t.Errorf(
			"frame 0: the first note's circle is not at (%d,%d) in color %v — want "+
				"birth at frame 0",
			cx,
			cy,
			want,
		)
	}
}

// Two overlapping circles composite source-over with the later-born on top
// (acceptance: "visible in a two-note overlapping fixture"). Seed 2 places
// the two 360px circles — a deep full-coverage lens.
// At frame 60 (t=1.0s) both are at 80% opacity: the second is just born, the
// first is at its NoteOff instant (fade starts one frame later).
func TestEndToEnd_LaterBornOnTop(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 127)),   // red, born t=0
		miditest.E(480, miditest.NoteOn(66, 127)), // cyan, born t=0.5s
		miditest.E(0, miditest.NoteOff(60)),
		miditest.E(480, miditest.NoteOff(66)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, dir, "two", data, "--seed", "2")
	cs := place(t, data, 2)

	if len(cs) != 2 {
		t.Fatalf("Place returned %d circles, want 2", len(cs))
	}

	c1, c2 := cs[0], cs[1]
	d := math.Hypot(c1.X-c2.X, c1.Y-c2.Y)

	if d >= c1.R+c2.R-100 {
		t.Fatalf(
			"fixture broken: circles (r %.0f, %.0f) no longer deeply overlap (d=%.0f)",
			c1.R,
			c2.R,
			d,
		)
	}

	// Midpoint of the centers: deep inside both circles. The unit vector from
	// c2 to c1, extended (r-10) past c1's center: inside c1 only.
	mx, my := int(math.Round((c1.X+c2.X)/2)), int(math.Round((c1.Y+c2.Y)/2))
	ux, uy := (c1.X-c2.X)/d, (c1.Y-c2.Y)/d
	ox, oy := int(math.Round(c1.X+ux*(c1.R-10))), int(math.Round(c1.Y+uy*(c1.R-10)))
	img := decodeFrame(t, out, 60) // both born and at 80% opacity

	if !nearColor(img, mx, my, visibleColor(c2.C, onBlack(c1.C)), 16) {
		t.Errorf("overlap (%d,%d) = pixel not near later-born color %v", mx, my, c2.C)
	}

	if !nearColor(img, ox, oy, onBlack(c1.C), 16) {
		t.Errorf(
			"first-only region (%d,%d) = pixel not near earlier color %v",
			ox,
			oy,
			c1.C,
		)
	}
}

// A chord — several NoteOns in the same frame — shows several independent
// circles (acceptance: chord fixture).
func TestEndToEnd_Chord(t *testing.T) {
	requireFFmpeg(t)

	dir := t.TempDir()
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
	out := renderFixture(t, dir, "chord", data)
	img := decodeFrame(t, out, 30)

	for _, pc := range []uint8{0, 4, 7} {
		if n := countColor(img, onBlack(circles.PitchClassColor(pc)), 16); n < 20000 {
			t.Errorf(
				"pitch class %d: only %d px of its color visible, want a "+
					"substantial circle (≥20000)",
				pc,
				n,
			)
		}
	}
}

// Acceptance (spec §10): render the sample through the CLI at reduced
// 640×360 resolution. x-mass-song-2023.mid has 264 notes on two channels at
// 120 BPM. The final sustain ends at 88s, followed by a three-beat (1.5s)
// fade; with the 0.5s lead-in, the video lasts 90s (5400 frames).
func TestEndToEnd_XMassSong2023Sample(t *testing.T) {
	if testing.Short() {
		t.Skip("acceptance render of the full sample")
	}

	requireFFmpeg(t)

	// Reduced resolution for speed; the spec'd 2560×1440 is restored after.
	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 640, 360

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	const wantFrames = 5400
	out := filepath.Join(t.TempDir(), "x-mass-song-2023.mp4")
	if err := run(
		[]string{samplePath(t, "x-mass-song-2023.mid"), "-o", out},
		io.Discard,
		io.Discard,
	); err != nil {
		t.Fatalf("run: %v", err)
	}

	if got := frameCount(t, out); got != wantFrames {
		t.Errorf(
			"video = %d frames, want %d (0.5s lead-in + last fade ending 89.5s in)",
			got,
			wantFrames,
		)
	}

	// The first circle appears at the frame nearest its MIDI timestamp plus
	// lead-in; the frame before is still plain background.
	f, err := os.Open(samplePath(t, "x-mass-song-2023.mid"))
	if err != nil {
		t.Fatal(err)
	}

	tl, err := timeline.Read(f)
	f.Close() //nolint:errcheck // test helper, caller handles t.Fatal.

	if err != nil {
		t.Fatalf("timeline.Read: %v", err)
	}

	cs := circles.Place(tl.Notes, 1, 500*time.Millisecond, animation.Default)
	firstFrame := int(
		math.Round((tl.Notes[0].Start + 500*time.Millisecond).Seconds() * render.FPS),
	)
	cx, cy := int(math.Round(cs[0].X)), int(math.Round(cs[0].Y))

	if nearColor(decodeFrame(t, out, firstFrame-1), cx, cy, onBlack(cs[0].C), 16) {
		t.Errorf(
			"frame %d (before the first note): circle color already visible at (%d,%d)",
			firstFrame-1,
			cx,
			cy,
		)
	}

	if !nearColor(decodeFrame(t, out, firstFrame), cx, cy, onBlack(cs[0].C), 16) {
		t.Errorf(
			"frame %d (first note): pixel (%d,%d) is not the first circle's color %v",
			firstFrame,
			cx,
			cy,
			cs[0].C,
		)
	}

	// Content appears then disappears: the non-black pixel counts start at
	// 0, rise once notes begin, and fall back to 0 by the last frame.
	counts := nonBlackCounts(t, out)

	if len(counts) != wantFrames {
		t.Fatalf("decoded %d frames, want %d", len(counts), wantFrames)
	}

	for i := 0; i < firstFrame; i++ {
		if counts[i] != 0 {
			t.Errorf(
				"frame %d: %d non-black px before the first note (frame %d), "+
					"want 0",
				i,
				counts[i],
				firstFrame,
			)
			break
		}
	}

	if counts[firstFrame] == 0 {
		t.Errorf(
			"frame %d (first note): no content, want the first circle visible",
			firstFrame,
		)
	}

	peak, lastNonBlack := 0, -1

	for i, n := range counts {
		if n > peak {
			peak = n
		}

		if n > 0 {
			lastNonBlack = i
		}
	}

	if peak < 2000 {
		t.Errorf("peak content = %d px, want a substantial scene (≥2000)", peak)
	}

	if lastNonBlack <= firstFrame || lastNonBlack >= wantFrames-1 {
		t.Errorf(
			"content last visible on frame %d, want strictly between the first note "+
				"(%d) and the last frame (%d)",
			lastNonBlack,
			firstFrame,
			wantFrames-1,
		)
	}

	if counts[wantFrames-1] != 0 {
		t.Errorf(
			"last frame: %d non-black px, want 0 — the video ends when the last "+
				"circle has fully faded",
			counts[wantFrames-1],
		)
	}
}

// nonBlackCounts decodes the whole video in one ffmpeg pass and counts, per
// frame, the pixels clearly above the black background: any channel > 32.
// Fade tails (≤ ~6/255 in the last frames) and h264 codec noise on black
// stay well below that threshold.
func nonBlackCounts(t *testing.T, mp4 string) []int {
	t.Helper()

	cmd := exec.Command("ffmpeg", "-i", mp4, "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("ffmpeg stdout: %v", err)
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting ffmpeg: %v", err)
	}

	frame := make([]byte, render.Width*render.Height*4)
	var counts []int
	br := bufio.NewReaderSize(stdout, 1<<20)

	for {
		if _, err := io.ReadFull(br, frame); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf(
				"decoding %s: %v\nffmpeg output: %s",
				mp4,
				err,
				bytes.TrimSpace(stderr.Bytes()),
			)
		}

		n := 0

		for i := 0; i < len(frame); i += 4 {
			if frame[i] > 32 || frame[i+1] > 32 || frame[i+2] > 32 {
				n++
			}
		}

		counts = append(counts, n)
	}

	if err := cmd.Wait(); err != nil {
		t.Fatalf(
			"decoding %s: %v\nffmpeg output: %s",
			mp4,
			err,
			bytes.TrimSpace(stderr.Bytes()),
		)
	}

	return counts
}

func TestEndToEnd_ChannelBands(t *testing.T) {
	requireFFmpeg(t)

	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, []byte{0x92, 60, 127}), // channel 3, upper band
		miditest.E(0, []byte{0x99, 66, 127}), // channel 10, lower band
		miditest.E(480, []byte{0x82, 60, 0}),
		miditest.E(0, []byte{0x89, 66, 0}),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, t.TempDir(), "bands", data)
	cs := place(t, data, 1)

	if len(cs) != 2 || cs[0].Y+cs[0].R > 720 || cs[1].Y-cs[1].R < 720 {
		t.Fatalf("channels 3 and 10 should occupy upper and lower halves: %+v", cs)
	}

	img := decodeFrame(t, out, 30)

	for _, c := range cs {
		cx, cy := int(math.Round(c.X)), int(math.Round(c.Y))

		if !nearColor(img, cx, cy, onBlack(c.C), 16) {
			t.Errorf("channel circle missing at (%d,%d), want %v", cx, cy, onBlack(c.C))
		}
	}
}

func TestEndToEnd_RightMotion(t *testing.T) {
	requireFFmpeg(t)

	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 640, 360

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 127)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, t.TempDir(), "motion", data, "--animation", "right-motion")
	tl, err := timeline.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	cs := circles.Place(tl.Notes, 1, 500*time.Millisecond, animation.RightMotion)
	cy := int(math.Round(cs[0].Y))
	birth := decodeFrame(t, out, 30)

	if !nearColor(birth, 608, cy, onBlack(circles.PitchClassColor(0)), 16) {
		t.Error("circle did not start at 95% of frame width")
	}

	// Three beats after birth: center 608−3×80=368, radius 90×2.5=225.
	// This frame is still opaque: the center has not reached the left edge.
	moving := decodeFrame(t, out, 120)
	left, right := render.Width, -1

	for x := 0; x < render.Width; x++ {
		if channel(moving, x, cy, 'r') > 32 {
			left, right = min(left, x), max(right, x)
		}
	}

	if !near((left+right)/2, 368, 4) || !near((right-left)/2, 225, 4) {
		t.Errorf("motion frame bounds %d..%d: want center 368 and radius 225", left, right)
	}

	// At beat 7.6 (video t=4.3s), the center reaches the left edge and
	// fading only now begins. A pixel inside the growing circle stays bright.
	arrival := decodeFrame(t, out, 258)

	if r := channel(arrival, 200, cy, 'r'); !near(r, 204, 16) {
		t.Errorf("arrival at left edge: R=%d, want full initial opacity (~204)", r)
	}

	midFade := decodeFrame(t, out, 303) // video t=5.05s, half of the 3-beat fade

	if r := channel(midFade, 200, cy, 'r'); !near(r, 102, 16) {
		t.Errorf("fade after left-edge arrival: R=%d, want ~102", r)
	}

	if got := frameCount(t, out); got != 348 {
		t.Errorf(
			"right-motion video duration = %d frames, want 348 (7.6 beat sustain + "+
				"3 beat fade + lead-in)",
			got,
		)
	}

	if r := channel(decodeFrame(t, out, 347), 200, cy, 'r'); r > 32 {
		t.Errorf("last frame did not fade out: R=%d", r)
	}
}

func TestEndToEnd_TopMotion(t *testing.T) {
	requireFFmpeg(t)

	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 640, 360

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.Tempo(500000)),
		miditest.E(0, miditest.NoteOn(60, 32)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	out := renderFixture(t, t.TempDir(), "top-motion", data, "--animation", "top-motion")
	tl, err := timeline.Read(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}

	cs := circles.Place(tl.Notes, 1, 500*time.Millisecond, animation.TopMotion)
	cx := int(math.Round(cs[0].X))

	if !nearColor(decodeFrame(t, out, 30), cx, 18, onBlack(circles.PitchClassColor(0)), 16) {
		t.Error("circle did not enter at 5% of height")
	}

	// Three beats after birth: Y=18+3*45=153, radius≈28.3*2.5≈71.
	moving := decodeFrame(t, out, 120)
	top, bottom := render.Height, -1

	for y := 0; y < render.Height; y++ {
		if channel(moving, cx, y, 'r') > 32 {
			top, bottom = min(top, y), max(bottom, y)
		}
	}

	if !near((top+bottom)/2, 153, 4) || !near((bottom-top)/2, 71, 4) {
		t.Errorf("vertical motion bounds %d..%d: want center153 and radius71", top, bottom)
	}

	if r := channel(decodeFrame(t, out, 258), cx, 320, 'r'); !near(r, 204, 16) {
		t.Errorf("bottom-edge arrival: R=%d, want initial opacity ~204", r)
	}

	if r := channel(decodeFrame(t, out, 303), cx, 320, 'r'); !near(r, 102, 16) {
		t.Errorf("fade after bottom-edge arrival: R=%d, want ~102", r)
	}

	if got := frameCount(t, out); got != 348 {
		t.Errorf("top-motion video = %d frames, want348", got)
	}
}

func TestEndToEnd_Prerender(t *testing.T) {
	requireFFmpeg(t)

	oldW, oldH := render.Width, render.Height
	render.Width, render.Height = 160, 90

	t.Cleanup(func() { render.Width, render.Height = oldW, oldH })

	// A channel first appearing after the cut still contributes to the layout.
	// The first note sustains past 20s, so the final preview frame must not fade.
	data := miditest.SMF(1, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 1)),
		miditest.E(19680, miditest.NoteOff(60)), // 20.5s
		miditest.E(1440, []byte{0x99, 66, 100}), // channel 10 at 22s
		miditest.E(480, []byte{0x89, 66, 0}),
		miditest.E(0, miditest.EOT),
	))
	dir := t.TempDir()
	full := renderFixture(t, dir, "full", data)
	preview := renderFixture(t, dir, "preview", data, "--prerender")

	if got := frameCount(t, preview); got != 1200 {
		t.Errorf("preview = %d frames, want 1200", got)
	}

	for _, frame := range []int{600, 1199} {
		a, b := decodeFrame(t, full, frame), decodeFrame(t, preview, frame)

		if n := diffPixels(a, b, 16); n > 100 {
			t.Errorf(
				"preview differs from full render at frame %d in %d pixels",
				frame,
				n,
			)
		}
	}

	// A naturally short input is identical with or without preview mode.
	short := miditest.SMF(0, 480, miditest.Track(
		miditest.E(0, miditest.NoteOn(60, 100)),
		miditest.E(480, miditest.NoteOff(60)),
		miditest.E(0, miditest.EOT),
	))
	shortFull := renderFixture(t, dir, "short-full", short)
	shortPreview := renderFixture(t, dir, "short-preview", short, "--prerender")
	a, err := os.ReadFile(shortFull)
	if err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(shortPreview)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(a, b) {
		t.Error("preview changed or padded a naturally short video")
	}
}

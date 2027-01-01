// Package render draws the circle scene frame by frame and encodes the
// frames into an h264 mp4 with optional AAC audio via an ffmpeg subprocess
// (spec §8).
package render

import (
	"bufio"
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os/exec"
	"sort"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// Output parameters (spec §9). Var, not const, so tests can render smaller
// frames; the CLI never changes them.
var (
	Width  = 2560
	Height = 1440
)

// FPS is the frame rate: frame N shows time t = N/FPS s (spec §4).
const FPS = 60

// FrameCount is the frame-quantized length of a video: the video covers its
// full duration, so a fractional frame count rounds up — the video ends when
// the last circle has fully faded, not up to half a frame before it
// (spec §4). Frame N shows time t = N/60 s.
func FrameCount(d time.Duration) int {
	return int(math.Ceil(d.Seconds() * FPS))
}

// frameAt is the frame showing time t: note events snap to the nearest frame
// (max visual timing error ±8.3 ms, spec §4).
func frameAt(t time.Duration) int {
	return int(math.Round(t.Seconds() * FPS))
}

// Lifecycle is a circle's span on the video timeline: the note's lifecycle
// shifted by the lead-in. Aliased from the timeline package so a note's
// lifecycle carries onto its circle without a field-by-field copy.
type Lifecycle = timeline.Lifecycle

// Circle is one circle in the scene with its full lifecycle (spec §5): born
// at Start with target radius R, growing through sustain and fade,
// and removed when fully transparent. Start is
// frame-quantized at render time: the circle first appears on the frame
// nearest to Start.
type Circle struct {
	Animation animation.Type // placement and motion policy
	X, Y      float64        // center, pixels
	R         float64        // target radius (radius at birth), pixels
	C         color.RGBA     // fill color, opaque

	// Lifecycle on the video timeline (lead-in included): birth at Start,
	// Effective sustain ends at End (fade starts), fade 0.8→0 over Fade;
	// Fade ≤ 0 removes the circle right after End. StartBeat/EndBeat are
	// the song beats (ticks/TPQN) at birth/effective sustain end.
	// Growth at time t follows the beats elapsed since StartBeat,
	// including beats during the fade (spec §5).
	Lifecycle
}

// growthPerBeat is how much of its target radius a circle gains
// per beat (spec §5). Tunable.
const growthPerBeat = 0.5

// initialOpacity lets underlying circles show through from birth (spec §5).
const initialOpacity = 0.8

// Larger, longer-lived circles must not retain every radius stamp indefinitely.
const maxMaskCacheBytes = 64 << 20

// Scene is a set of circles over a solid background, drawn frame by frame
// (spec §7-8).
type Scene struct {
	circles   []Circle
	birth     []int // birth frame per circle, parallel to circles
	bg        color.RGBA
	masks     map[int]*image.Alpha // radius quantized to 1px → stamp mask
	beatsAt   func(time.Duration) float64
	maskBytes int
}

// NewScene returns a Scene drawing circles over bg. The scene owns the
// birth-order invariant: it stably sorts a copy of circles by birth time,
// so later-born circles composite on top (painter's order, spec §7).
// beatsAt maps video time to song beats (the inverse tempo map) and drives
// growth and motion; nil means neither growth nor motion.
func NewScene(circles []Circle, bg color.RGBA, beatsAt func(time.Duration) float64) *Scene {
	cs := make([]Circle, len(circles))
	copy(cs, circles)
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Start < cs[j].Start })

	s := &Scene{circles: cs, bg: bg, masks: map[int]*image.Alpha{}, beatsAt: beatsAt}

	if s.beatsAt == nil {
		s.beatsAt = func(time.Duration) float64 { return 0 }
	}

	s.birth = make([]int, len(cs))

	for i, c := range cs {
		s.birth[i] = frameAt(c.Start)
	}

	return s
}

// VideoEnd is the moment the last circle has fully faded; the video ends
// there, with no fixed tail (spec §4).
func (s *Scene) VideoEnd() time.Duration {
	var end time.Duration

	for _, c := range s.circles {
		if e := c.goneAt(); e > end {
			end = e
		}
	}

	return end
}

// goneAt is the moment the circle has fully faded: sustained until End,
// then the fade runs out over Fade (spec §5).
func (c Circle) goneAt() time.Duration {
	return c.End + c.Fade
}

// Frame renders frame f: the background plus every circle alive at f, in
// painter's order (spec §4, §7). Each call returns a fresh image.
func (s *Scene) Frame(f int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(img, img.Bounds(), image.NewUniform(s.bg), image.Point{}, draw.Src)
	t := time.Duration(f) * time.Second / FPS
	beats := s.beatsAt(t)

	for i, c := range s.circles {
		if s.birth[i] > f {
			break
		}

		r, alpha := c.state(beats, t)

		if alpha <= 0 {
			continue // fully faded: removed (spec §5)
		}

		switch c.Animation {
		case animation.RightMotion:
			// Evaluate from birth on each frame, including through the fade.
			// All circles travel one screen width every eight song beats.
			c.X -= float64(Width) * max(beats-c.StartBeat, 0) /
				animation.RightMotionBeatsAcross
		case animation.TopMotion:
			c.Y += float64(Height) * max(beats-c.StartBeat, 0) /
				animation.TopMotionBeatsAcross
		}

		s.stamp(img, c, r, alpha)
	}

	return img
}

// state evaluates growth of +50% of target radius per beat through sustain
// and fade, with a linear alpha ramp 0.8→0 after sustain (spec §5).
// beats is the song time in beats.
func (c Circle) state(beats float64, t time.Duration) (radius, alpha float64) {
	b := max(beats, c.StartBeat)
	radius = c.R * (1 + growthPerBeat*(b-c.StartBeat))
	alpha = initialOpacity

	if t > c.End {
		if c.Fade <= 0 {
			return radius, 0
		}

		alpha = initialOpacity * (1 - float64(t-c.End)/float64(c.Fade))

		if alpha < 0 {
			alpha = 0
		}
	}

	return radius, alpha
}

// stamp draws one circle onto dst via its cached mask: the mask carries the
// antialiased coverage, the uniform source carries the color and the fade
// alpha, so one mask serves all colors and fade levels (spec §8).
func (s *Scene) stamp(dst *image.RGBA, c Circle, r, alpha float64) {
	qr := int(math.Round(r))

	if qr < 1 {
		qr = 1
	}

	m := s.mask(qr)
	pad := qr + 1

	// The stamp is pinned to whole pixels: the effective center lands at
	// (round(X), round(Y)), an invisible ≤0.5px shift at PoC radii.
	px, py := int(math.Round(c.X))-pad, int(math.Round(c.Y))-pad
	rect := image.Rect(px, py, px+m.Bounds().Dx(), py+m.Bounds().Dy()).Intersect(dst.Bounds())

	if rect.Empty() {
		return
	}

	mp := image.Pt(rect.Min.X-px, rect.Min.Y-py)

	// The fade rides on the source color's alpha. NRGBA, not RGBA: RGBA is
	// already-premultiplied, so an alpha < 0xFF there would draw at full
	// strength; NRGBA premultiplies on conversion and blends correctly.
	col := color.NRGBA{c.C.R, c.C.G, c.C.B, uint8(math.Round(alpha * 255))}
	draw.DrawMask(dst, rect, image.NewUniform(col), image.Point{}, m, mp, draw.Over)
}

// mask returns the antialiased alpha stamp for a circle of radius qr pixels,
// generating and caching it on first use. Coverage is analytic: per-pixel
// signed distance to the rim with a ~1.5px linear ramp (spec §8) — NOT
// x/image/vector cubic rasterization, which produced fill artifacts (#5).
func (s *Scene) mask(qr int) *image.Alpha {
	if m, ok := s.masks[qr]; ok {
		return m
	}

	pad := qr + 1 // one pixel past the rim's outer edge
	size := 2*pad + 1
	m := image.NewAlpha(image.Rect(0, 0, size, size))
	r := float64(qr)
	inner, outer := (r-0.75)*(r-0.75), (r+0.75)*(r+0.75)
	or := math.Sqrt(outer)
	ramp := or - math.Sqrt(inner)

	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x-pad), float64(y-pad)
			d2 := dx*dx + dy*dy

			if d2 >= outer {
				continue
			}

			cov := 1.0

			if d2 > inner {
				cov = (or - math.Sqrt(d2)) / ramp
			}

			m.SetAlpha(x, y, color.Alpha{A: uint8(math.Round(cov * 255))})
		}
	}

	if len(m.Pix) <= maxMaskCacheBytes {
		if s.maskBytes+len(m.Pix) > maxMaskCacheBytes {
			clear(s.masks)
			s.maskBytes = 0
		}

		s.masks[qr] = m
		s.maskBytes += len(m.Pix)
	}

	return m
}

// AudioInput supplies an optional audio track. Start is its effective start
// on the video timeline (lead-in plus user offset); negative starts trim audio.
type AudioInput struct {
	Path  string
	Start time.Duration
}

// Encode writes frames rendered from scene to outPath as a 2560×1440
// 60 fps h264 mp4, optionally with AAC audio (spec §8-9). If non-nil, progress receives the number
// of frames submitted after each successful write. Returning an error stops
// encoding. A successful return from Encode confirms encoder finalization.
func Encode(
	outPath string,
	frames int,
	scene *Scene,
	audio *AudioInput,
	progress func(int) error,
) error {
	args := []string{"-y",
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", Width, Height), "-r", fmt.Sprint(FPS),
		"-i", "pipe:0",
	}

	if audio != nil {
		duration := float64(frames) / FPS
		filter := "asetpts=PTS-STARTPTS"

		if audio.Start < 0 {
			filter += fmt.Sprintf(
				",atrim=start=%.9f,asetpts=PTS-STARTPTS",
				-audio.Start.Seconds(),
			)
		} else if audio.Start > 0 {
			// adelay uses milliseconds; all=1 applies the delay to every channel.
			filter += fmt.Sprintf(
				",adelay=delays=%.6f:all=1",
				audio.Start.Seconds()*1000,
			)
		}

		filter += fmt.Sprintf(",apad,atrim=duration=%.9f", duration)
		args = append(args, "-i", audio.Path,
			"-map", "0:v:0", "-map", "1:a:0", "-af", filter,
			"-c:a", "aac", "-b:a", "192k", "-t", fmt.Sprintf("%.9f", duration))
	}

	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "20", outPath)
	cmd := exec.Command("ffmpeg", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("ffmpeg stdin: %w", err)
	}

	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting ffmpeg: %w", err)
	}

	w := bufio.NewWriterSize(stdin, 1<<20)
	var werr error

	for i := 0; i < frames && werr == nil; i++ {
		_, werr = w.Write(scene.Frame(i).Pix)
		if werr == nil && progress != nil {
			werr = progress(i + 1)
		}
	}

	if werr == nil {
		werr = w.Flush()
	}

	if err := stdin.Close(); err != nil && werr == nil {
		werr = fmt.Errorf("closing stdin: %w", err)
	}

	if err := cmd.Wait(); err != nil && werr == nil {
		werr = fmt.Errorf("ffmpeg: %w", err)
	}

	if werr != nil {
		return fmt.Errorf(
			"encoding %s: %w\nffmpeg output: %s",
			outPath,
			werr,
			stderrTail(&stderr),
		)
	}

	return nil
}

// stderrTail returns the last bytes of ffmpeg's log, enough to show why a
// run failed without flooding the error message.
func stderrTail(b *bytes.Buffer) []byte {
	const max = 1000
	out := b.Bytes()

	if len(out) > max {
		out = out[len(out)-max:]
	}

	return bytes.TrimSpace(out)
}

// Package render draws the circle scene frame by frame and encodes the
// frames into a silent h264 mp4 by piping raw RGBA to an ffmpeg subprocess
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
)

// Output parameters (spec §9).
const (
	Width  = 2560
	Height = 1440
	FPS    = 60
)

// FrameCount is the frame-quantized length of a video: frame N shows time
// t = N/60 s (spec §4).
func FrameCount(d time.Duration) int {
	return int(math.Round(d.Seconds() * FPS))
}

// Circle is one circle in the scene with its full lifecycle (spec §5): born
// at At with target radius R, growing while sustained, freezing at End, then
// fading over Fade and removed when fully transparent. At is frame-quantized
// at render time: the circle first appears on the frame nearest to At.
type Circle struct {
	X, Y float64    // center, pixels
	R    float64    // target radius (radius at birth), pixels
	C    color.RGBA // fill color, opaque
	At   time.Duration
	// End is the NoteOff time: growth freezes and the fade starts. Fade is
	// the alpha 1→0 span after End; Fade ≤ 0 removes the circle right after
	// End. Both are on the video timeline (lead-in included).
	End, Fade time.Duration
	// StartBeat/EndBeat are the song beats (ticks/TPQN) at NoteOn/NoteOff:
	// the growth domain. Growth at time t follows the beats elapsed since
	// StartBeat, clamped to EndBeat (spec §5).
	StartBeat, EndBeat float64
}

// Scene is a set of circles over a solid background, drawn frame by frame
// (spec §7-8).
type Scene struct {
	circles []Circle
	birth   []int // birth frame per circle, parallel to circles
	bg      color.RGBA
	masks   map[int]*image.Alpha // radius quantized to 1px → stamp mask
}

// NewScene returns a Scene drawing circles over bg. Circles are stably
// sorted by birth time, so later-born circles composite on top (painter's
// order, spec §7).
func NewScene(circles []Circle, bg color.RGBA) *Scene {
	cs := make([]Circle, len(circles))
	copy(cs, circles)
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].At < cs[j].At })
	s := &Scene{circles: cs, bg: bg, masks: map[int]*image.Alpha{}}
	s.birth = make([]int, len(cs))
	for i, c := range cs {
		s.birth[i] = FrameCount(c.At)
	}
	return s
}

// Frame renders frame f: the background plus every circle born by f, in
// painter's order (spec §4, §7). Each call returns a fresh image.
func (s *Scene) Frame(f int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	draw.Draw(img, img.Bounds(), image.NewUniform(s.bg), image.Point{}, draw.Src)
	for i, c := range s.circles {
		if s.birth[i] > f {
			break
		}
		s.stamp(img, c)
	}
	return img
}

// stamp draws one circle onto dst via its cached mask: the mask carries the
// antialiased coverage, the uniform source carries the color, so one mask
// serves all colors (spec §8).
func (s *Scene) stamp(dst *image.RGBA, c Circle) {
	qr := int(math.Round(c.R))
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
	draw.DrawMask(dst, rect, image.NewUniform(c.C), image.Point{}, m, mp, draw.Over)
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
	s.masks[qr] = m
	return m
}

// Encode writes frames rendered from scene to outPath as a silent 2560×1440
// 60 fps h264 mp4 (spec §8-9).
func Encode(outPath string, frames int, scene *Scene) error {
	cmd := exec.Command("ffmpeg", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", Width, Height), "-r", fmt.Sprint(FPS),
		"-i", "pipe:0",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "20",
		outPath)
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
	}
	if werr == nil {
		werr = w.Flush()
	}
	stdin.Close()
	if err := cmd.Wait(); err != nil && werr == nil {
		werr = fmt.Errorf("ffmpeg: %w", err)
	}
	if werr != nil {
		return fmt.Errorf("encoding %s: %w\nffmpeg output: %s", outPath, werr, stderrTail(&stderr))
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

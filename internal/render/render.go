// Package render draws shapes frame by frame and encodes the frames into an
// h264 mp4 with optional AAC audio via an ffmpeg subprocess (spec §8).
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
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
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
// the last shape has fully faded, not up to half a frame before it
// (spec §4). Frame N shows time t = N/60 s.
func FrameCount(d time.Duration) int {
	return int(math.Ceil(d.Seconds() * FPS))
}

// Larger, longer-lived particles must not retain every radius stamp
// indefinitely.
const maxMaskCacheBytes = 64 << 20

// masks caches antialiased circle stamps keyed by quantized radius.
var masks = map[int]*image.Alpha{}

// maskBytes tracks the total bytes in the mask cache.
var maskBytes int

// drawContext implements animation.DrawContext with antialiased drawing.
type drawContext struct {
	img *image.RGBA
}

func (ctx drawContext) DrawParticle(p animation.Particle) {
	qr := int(math.Round(p.R))

	if qr < 1 {
		qr = 1
	}

	m := mask(qr)
	pad := qr + 1

	px, py := int(math.Round(p.X))-pad, int(math.Round(p.Y))-pad
	rect := image.Rect(px, py, px+m.Bounds().Dx(), py+m.Bounds().Dy()).Intersect(ctx.img.Bounds())

	if rect.Empty() {
		return
	}

	mp := image.Pt(rect.Min.X-px, rect.Min.Y-py)

	col := color.NRGBA{p.C.R, p.C.G, p.C.B, p.C.A}
	draw.DrawMask(ctx.img, rect, image.NewUniform(col), image.Point{}, m, mp, draw.Over)
}

func (ctx drawContext) DrawLine(l animation.Line) {
	ctx.drawLine(l.X1, l.Y1, l.X2, l.Y2, l.C)
}

func (ctx drawContext) DrawGradient(g animation.Gradient) {
	ctx.drawGradient(g.X1, g.Y1, g.X2, g.Y2, g.C1, g.C2)
}

func (ctx drawContext) Image() *image.RGBA {
	return ctx.img
}

// drawLine draws an antialiased line between two points.
func (ctx drawContext) drawLine(x0, y0, x1, y1 float64, c color.NRGBA) {
	dx := math.Abs(x1 - x0)
	dy := math.Abs(y1 - y0)
	slope := dx > dy

	if slope {
		if x0 > x1 {
			x0, x1 = x1, x0
			y0, y1 = y1, y0
		}

		for x := x0; x <= x1; x++ {
			t := (x - x0) / dx
			y := y0 + t*(y1-y0)
			ctx.setPixel(int(math.Round(x)), int(math.Round(y)), c)
		}
	} else {
		if y0 > y1 {
			x0, x1 = x1, x0
			y0, y1 = y1, y0
		}

		for y := y0; y <= y1; y++ {
			t := (y - y0) / dy
			x := x0 + t*(x1-x0)
			ctx.setPixel(int(math.Round(x)), int(math.Round(y)), c)
		}
	}
}

// drawGradient draws an antialiased gradient line segment.
func (ctx drawContext) drawGradient(x0, y0, x1, y1 float64, c1, c2 color.NRGBA) {
	dx := x1 - x0
	dy := y1 - y0
	length := math.Sqrt(dx*dx + dy*dy)

	if length == 0 {
		return
	}

	steps := int(math.Ceil(length))

	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := x0 + t*dx
		y := y0 + t*dy

		r := uint8(float64(c1.R)*(1-t) + float64(c2.R)*t)
		g := uint8(float64(c1.G)*(1-t) + float64(c2.G)*t)
		b := uint8(float64(c1.B)*(1-t) + float64(c2.B)*t)
		a := uint8(float64(c1.A)*(1-t) + float64(c2.A)*t)

		ctx.setPixel(int(math.Round(x)), int(math.Round(y)), color.NRGBA{r, g, b, a})
	}
}

// setPixel sets a single pixel in the image.
func (ctx drawContext) setPixel(x, y int, c color.NRGBA) {
	bounds := ctx.img.Bounds()

	if x < bounds.Min.X || x >= bounds.Max.X || y < bounds.Min.Y || y >= bounds.Max.Y {
		return
	}

	i := ctx.img.PixOffset(x, y)
	p := ctx.img.Pix

	bgR := int(p[i])
	bgG := int(p[i+1])
	bgB := int(p[i+2])
	bgA := int(p[i+3])

	fgA := int(c.A)

	if fgA == 255 {
		p[i], p[i+1], p[i+2], p[i+3] = c.R, c.G, c.B, c.A

		return
	}

	if fgA == 0 {
		return
	}

	p[i] = uint8((int(c.R)*fgA + bgR*(255-fgA)) / 255)
	p[i+1] = uint8((int(c.G)*fgA + bgG*(255-fgA)) / 255)
	p[i+2] = uint8((int(c.B)*fgA + bgB*(255-fgA)) / 255)
	p[i+3] = uint8(255 - (255-fgA)*(255-bgA)/255)
}

// mask returns the antialiased alpha stamp for a circle of radius qr pixels,
// generating and caching it on first use. Coverage is analytic: per-pixel
// signed distance to the rim with a ~1.5px linear ramp (spec §8).
func mask(qr int) *image.Alpha {
	if m, ok := masks[qr]; ok {
		return m
	}

	pad := qr + 1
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
		if maskBytes+len(m.Pix) > maxMaskCacheBytes {
			clear(masks)
			maskBytes = 0
		}

		masks[qr] = m
		maskBytes += len(m.Pix)
	}

	return m
}

// AudioInput supplies an optional audio track. Start is its effective start
// on the video timeline (lead-in plus user offset); negative starts trim audio.
type AudioInput struct {
	Path  string
	Start time.Duration
}

// Encode renders frames produced by anim to outPath as a 2560×1440 60 fps
// h264 mp4, optionally with AAC audio (spec §8-9). If non-nil, progress
// receives the number of frames submitted after each successful write.
// Returning an error stops encoding. A successful return confirms encoder
// finalization.
func Encode(
	outPath string,
	frames int,
	anim animation.Animation,
	bg color.RGBA,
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
		img := image.NewRGBA(image.Rect(0, 0, Width, Height))
		draw.Draw(img, img.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)

		wallClock := time.Duration(i) * time.Second / FPS
		shapes := anim.Update(wallClock)

		for _, s := range shapes {
			s.Draw(drawContext{img: img})
		}

		_, werr = w.Write(img.Pix)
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

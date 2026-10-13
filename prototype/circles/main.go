// PROTOTYPE: throwaway renderer for wayfinder ticket "Render a sample circles
// video to react to" (https://github.com/yzh44yzh/42galaxies/issues/5).
// Question: does the settled circle spec look right in motion? Not production code.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand"
	"os"
	"os/exec"
	"sort"

	"gitlab.com/gomidi/midi/v2"
	"gitlab.com/gomidi/midi/v2/smf"
)

type note struct {
	start, end int64 // absolute ticks (end already min-duration-clamped)
	key, vel   uint8
	x, y, r    float64 // position + target radius (pixels)
	cr, cg, cb uint8
}

var (
	in      = flag.String("in", "", "input .mid file")
	out     = flag.String("o", "out.mp4", "output mp4")
	secs    = flag.Float64("seconds", 20, "seconds to render")
	w       = flag.Int("w", 1280, "width")
	h       = flag.Int("h", 720, "height")
	fps     = flag.Int("fps", 60, "frames per second")
	seed    = flag.Int64("seed", 1, "RNG seed")
	leadIn  = flag.Float64("lead-in", 0.5, "seconds before first event")
	inspect = flag.Bool("inspect", false, "print MIDI facts and exit")
)

var debugStamp bool
var curFrame int

func init() { flag.BoolVar(&debugStamp, "debug-stamp", false, "log stamp geometry") }

func main() {
	flag.Parse()
	song, err := smf.ReadFile(*in)
	must(err)
	mt, ok := song.TimeFormat.(smf.MetricTicks)
	if !ok {
		panic("SMPTE time format unsupported")
	}
	tpqn := float64(mt.Resolution())
	if tpqn == 0 {
		tpqn = 960
	}

	// --- collect notes ---
	type key struct{ ch, note uint8 }
	type pending struct {
		ticks int64
		vel   uint8
	}
	open := map[key][]pending{}
	var notes []note
	var maxTick int64
	for _, tr := range song.Tracks {
		var abs int64
		for _, ev := range tr {
			abs += int64(ev.Delta)
			if abs > maxTick {
				maxTick = abs
			}
			m := midi.Message(ev.Message)
			var ch, k, v uint8
			if m.GetNoteStart(&ch, &k, &v) {
				open[key{ch, k}] = append(open[key{ch, k}], pending{abs, v})
			} else if m.GetNoteEnd(&ch, &k) {
				q := open[key{ch, k}]
				if len(q) == 0 {
					continue
				}
				st := q[0]
				open[key{ch, k}] = q[1:]
				notes = append(notes, note{start: st.ticks, end: abs, key: k, vel: st.vel})
			}
		}
	}
	// hanging notes: end at end-of-track
	for k, q := range open {
		for _, st := range q {
			notes = append(notes, note{start: st.ticks, end: maxTick, key: k.note, vel: st.vel})
		}
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].start < notes[j].start })

	// min duration: half a beat
	halfBeat := int64(tpqn / 2)
	for i := range notes {
		if notes[i].end-notes[i].start < halfBeat {
			notes[i].end = notes[i].start + halfBeat
		}
	}

	sec := func(ticks int64) float64 { return float64(song.TimeAt(ticks)) / 1e6 }

	if *inspect {
		fmt.Printf("format=%d tracks=%d tpqn=%.0f maxTick=%d dur=%.1fs notes=%d\n",
			song.Format(), len(song.Tracks), tpqn, maxTick, sec(maxTick), len(notes))
		fmt.Printf("tempo changes: %v\n", song.TempoChanges())
		for i, n := range notes[:min(8, len(notes))] {
			fmt.Printf("note[%d] key=%d vel=%d %.2fs..%.2fs\n", i, n.key, n.vel, sec(n.start), sec(n.end))
		}
		return
	}

	// --- circle geometry/colors (seeded, reproducible) ---
	rng := rand.New(rand.NewSource(*seed))
	scale := float64(*h) / 1440.0
	for i := range notes {
		n := &notes[i]
		n.r = (20 + (240-20)*float64(n.vel)/127.0) * scale
		n.x = n.r + rng.Float64()*(float64(*w)-2*n.r)
		n.y = n.r + rng.Float64()*(float64(*h)-2*n.r)
		hue := float64(n.key%12) / 12.0
		n.cr, n.cg, n.cb = hsv(hue, 0.85, 1.0)
	}

	// --- ffmpeg pipe ---
	cmd := exec.Command("ffmpeg", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba", "-s", fmt.Sprintf("%dx%d", *w, *h), "-r", fmt.Sprint(*fps),
		"-i", "pipe:0",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "20", *out)
	stdin, err := cmd.StdinPipe()
	must(err)
	cmd.Stderr = os.Stderr
	must(cmd.Start())

	img := image.NewRGBA(image.Rect(0, 0, *w, *h))
	bg := image.NewUniform(color.NRGBA{0, 0, 0, 255})
	total := int(*secs * float64(*fps))
	// time->ticks via binary search on TimeAt (monotonic)
	ticksAt := func(t float64) int64 {
		return int64(sort.Search(int(maxTick), func(tt int) bool {
			return sec(int64(tt)) >= t
		}))
	}

	for f := 0; f < total; f++ {
		curFrame = f
		t := float64(f)/float64(*fps) - *leadIn
		draw.Draw(img, img.Bounds(), bg, image.Point{}, draw.Src)
		if t >= 0 {
			ft := ticksAt(t)
			for _, n := range notes {
				ts, te := sec(n.start), sec(n.end)
				if t < ts {
					break // sorted by start
				}
				fadeBeat := sec(n.end+int64(tpqn)) - te // one beat at NoteOff tempo
				if t > te+fadeBeat {
					continue // fully faded
				}
				// tempo-synced growth, frozen at NoteOff
				growTicks := ft - n.start
				if ft > n.end {
					growTicks = n.end - n.start
				}
				r := n.r * (1 + 0.25*(float64(growTicks)/tpqn))
				alpha := 1.0
				if t > te {
					alpha = 1 - (t-te)/fadeBeat
				}
				stamp(img, n.x, n.y, r, color.NRGBA{n.cr, n.cg, n.cb, uint8(255 * alpha)})
			}
		}
		if debugStamp && f == 890 {
		}
		if f == 300 || f == 890 {
			pngOut(img, fmt.Sprintf("/tmp/opencode/proto-circles/frame-%04d.png", f))
		}
		if debugStamp && f == 300 {
			fmt.Printf("--- frame 300 t=%.4f ---\n", t)
			for _, n := range notes {
				ts, te := sec(n.start), sec(n.end)
				if t >= ts && t <= te+1 {
					fmt.Printf("note start=%d end=%d key=%d vel=%d x=%.3f y=%.3f nr=%.3f\n", n.start, n.end, n.key, n.vel, n.x, n.y, n.r)
				}
			}
		}
		if _, err := stdin.Write(img.Pix); err != nil {
			break // ffmpeg closed (e.g. -frames limit)
		}
	}
	stdin.Close()
	must(cmd.Wait())
	fmt.Printf("wrote %s (%d frames)\n", *out, total)
}

// stamp draws one antialiased, alpha-blended circle via a bbox-sized rasterizer.
// stamp draws one antialiased, alpha-blended circle analytically: per-pixel
// signed distance to the circle rim, smooth coverage ramp over ~1.5px.
// (The x/image/vector bbox rasterizer produced fill artifacts at some
// coordinates — see ticket #5 findings — so the prototype rasterizes directly.)
func stamp(dst *image.RGBA, cx, cy, r float64, c color.NRGBA) {
	rect := image.Rect(int(math.Floor(cx-r-1)), int(math.Floor(cy-r-1)), int(math.Ceil(cx+r+1)), int(math.Ceil(cy+r+1))).Intersect(dst.Bounds())
	if rect.Empty() {
		return
	}
	if debugStamp && curFrame == 300 {
		fmt.Printf("stamp cx=%.4f cy=%.4f r=%.4f rect=%v dxdy=%dx%d\n", cx, cy, r, rect, rect.Dx(), rect.Dy())
	}
	inner := (r - 0.75) * (r - 0.75)
	outer := (r + 0.75) * (r + 0.75)
	or := math.Sqrt(outer)
	ramp := or - math.Sqrt(inner)
	sa := float64(c.A) / 255
	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			dx, dy := float64(x)+0.5-cx, float64(y)+0.5-cy
			d2 := dx*dx + dy*dy
			if d2 >= outer {
				continue
			}
			cov := 1.0
			if d2 > inner {
				cov = (or - math.Sqrt(d2)) / ramp
			}
			a := cov * sa
			ia := 1 - a
			i := dst.PixOffset(x, y)
			dst.Pix[i+0] = uint8(float64(c.R)*a + float64(dst.Pix[i+0])*ia)
			dst.Pix[i+1] = uint8(float64(c.G)*a + float64(dst.Pix[i+1])*ia)
			dst.Pix[i+2] = uint8(float64(c.B)*a + float64(dst.Pix[i+2])*ia)
		}
	}
}

func pngOut(img *image.RGBA, path string) {
	f, err := os.Create(path)
	must(err)
	defer f.Close()
	must(png.Encode(f, img))
}

func hsv(h, s, v float64) (uint8, uint8, uint8) {
	i := math.Floor(h * 6)
	f := h*6 - i
	p := v * (1 - s)
	q := v * (1 - f*s)
	t := v * (1 - (1-f)*s)
	var r, g, b float64
	switch int(i) % 6 {
	case 0:
		r, g, b = v, t, p
	case 1:
		r, g, b = q, v, p
	case 2:
		r, g, b = p, v, t
	case 3:
		r, g, b = p, q, v
	case 4:
		r, g, b = t, p, v
	case 5:
		r, g, b = v, p, q
	}
	return uint8(r * 255), uint8(g * 255), uint8(b * 255)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Command renderbench measures per-frame wall time for drawing one 2560x1440
// frame of 200 overlapping translucent antialiased circles with several Go 2D
// software-rendering approaches, then projects the time needed to render a
// 3-minute 60fps video (10800 frames).
//
// Variants:
//
//	gg        - github.com/fogleman/gg, DrawCircle + SetRGBA255 + Fill per circle
//	xvector   - golang.org/x/image/vector rasterizer, cubic-bezier circle per circle
//	scanft    - github.com/srwiley/rasterx Filler over github.com/srwiley/scanFT painter
//	stamp     - pre-rasterized AA circle masks (image.Alpha) + image/draw.DrawMask
//	stamp-par - stamp, sharded over horizontal bands on 16 goroutines
//
// All variants draw the same deterministic circle set onto an opaque
// background with source-over alpha blending.
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math/rand"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/fogleman/gg"
	"github.com/srwiley/rasterx"
	"github.com/srwiley/scanFT"
	"golang.org/x/image/vector"
)

const (
	W        = 2560
	H        = 1440
	NCircles = 200
	Warmup   = 10
	Frames   = 130
	Par      = 16
)

// Circle is one translucent circle to draw.
type Circle struct {
	X, Y, R float64
	Src     *image.Uniform // premultiplied color incl. alpha
	RGBA    [4]int         // non-premultiplied 8-bit channels (for gg)
}

func makeCircles() []Circle {
	rng := rand.New(rand.NewSource(42))
	cs := make([]Circle, NCircles)
	for i := range cs {
		a := uint32(64 + rng.Intn(192)) // alpha 64..255
		cr := uint32(60 + rng.Intn(196))
		cg := uint32(60 + rng.Intn(196))
		cb := uint32(60 + rng.Intn(196))
		cs[i] = Circle{
			X: rng.Float64() * W,
			Y: rng.Float64() * H,
			R: 20 + rng.Float64()*100,
			Src: image.NewUniform(color.RGBA{
				R: uint8((cr*a + 127) / 255),
				G: uint8((cg*a + 127) / 255),
				B: uint8((cb*a + 127) / 255),
				A: uint8(a),
			}),
			RGBA: [4]int{int(cr), int(cg), int(cb), int(a)},
		}
	}
	return cs
}

var bg = image.NewUniform(color.RGBA{13, 13, 26, 255})

// cubicCircle appends a 4-segment cubic-bezier circle to the rasterizer.
func cubicCircle(z *vector.Rasterizer, cx, cy, r float64) {
	const k = 0.5522847498307936 // 4/3*(sqrt(2)-1)
	kr := k * r
	z.MoveTo(float32(cx+r), float32(cy))
	z.CubeTo(float32(cx+r), float32(cy-kr), float32(cx+kr), float32(cy-r), float32(cx), float32(cy-r))
	z.CubeTo(float32(cx-kr), float32(cy-r), float32(cx-r), float32(cy-kr), float32(cx-r), float32(cy))
	z.CubeTo(float32(cx-r), float32(cy+kr), float32(cx-kr), float32(cy+r), float32(cx), float32(cy+r))
	z.CubeTo(float32(cx+kr), float32(cy+r), float32(cx+r), float32(cy+kr), float32(cx+r), float32(cy))
	z.ClosePath()
}

// bench runs draw for Warmup+Frames frames, times the frames after warmup,
// prints throughput, and returns a checksum of sampled pixels.
func bench(name string, drawFrame func(f int) uint64) uint64 {
	var sum uint64
	for f := 0; f < Warmup; f++ {
		sum += drawFrame(f)
	}
	var measured time.Duration
	for f := Warmup; f < Warmup+Frames; f++ {
		t0 := time.Now()
		sum += drawFrame(f)
		measured += time.Since(t0)
	}
	perFrame := measured / Frames
	fmt.Printf("%-9s %8.2f ms/frame  %7.1f fps  -> 3min@60fps (10800 frames) in %v\n",
		name, float64(perFrame)/1e6, 1/perFrame.Seconds(),
		(perFrame*10800).Round(time.Second))
	return sum
}

var savePNG = flag.Bool("png", false, "save one sample frame per variant to out-<variant>.png")

var pngDir string

func saveFrame(name string, img image.Image) {
	f, err := os.Create(pngDir + "/out-" + name + ".png")
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		panic(err)
	}
}

func benchGG(cs []Circle) uint64 {
	dc := gg.NewContext(W, H)
	img := dc.Image().(*image.RGBA)
	sum := bench("gg", func(f int) uint64 {
		dc.SetRGB(0.05, 0.05, 0.1)
		dc.Clear()
		for _, c := range cs {
			dc.DrawCircle(c.X, c.Y, c.R)
			dc.SetRGBA255(c.RGBA[0], c.RGBA[1], c.RGBA[2], c.RGBA[3])
			dc.Fill()
		}
		return uint64(img.Pix[(f*7919)%len(img.Pix)])
	})
	if *savePNG {
		saveFrame("gg", img)
	}
	return sum
}

func benchXVector(cs []Circle) uint64 {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	z := vector.NewRasterizer(W, H)
	sum := bench("xvector", func(f int) uint64 {
		draw.Draw(dst, dst.Bounds(), bg, image.Point{}, draw.Src)
		for _, c := range cs {
			z.Reset(W, H)
			cubicCircle(z, c.X, c.Y, c.R)
			z.Draw(dst, dst.Bounds(), c.Src, image.Point{})
		}
		return uint64(dst.Pix[(f*7919)%len(dst.Pix)])
	})
	if *savePNG {
		saveFrame("xvector", dst)
	}
	return sum
}

func benchXVectorBB(cs []Circle) uint64 {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	// Rasterizer sized to each circle's bounding box: x/image/vector's
	// accumulateMask is O(rasterizer width*height) per Draw, so a
	// canvas-sized rasterizer costs a full frame per circle. A bbox-sized
	// rasterizer (<256px wide) also stays on the fixed-point SIMD path.
	z := &vector.Rasterizer{}
	sum := bench("xvector-bb", func(f int) uint64 {
		draw.Draw(dst, dst.Bounds(), bg, image.Point{}, draw.Src)
		for _, c := range cs {
			r := int(c.R + 0.5)
			want := image.Rect(int(c.X)-r-1, int(c.Y)-r-1, int(c.X)+r+1, int(c.Y)+r+1)
			clip := want.Intersect(dst.Bounds())
			if clip.Empty() {
				continue
			}
			// Rasterizer covers exactly the clipped rect; circle coords are
			// translated into its local space (out-of-bounds coords are OK).
			z.Reset(clip.Dx(), clip.Dy())
			cubicCircle(z, c.X-float64(clip.Min.X), c.Y-float64(clip.Min.Y), c.R)
			z.Draw(dst, clip, c.Src, image.Point{})
		}
		return uint64(dst.Pix[(f*7919)%len(dst.Pix)])
	})
	if *savePNG {
		saveFrame("xvector-bb", dst)
	}
	return sum
}

func benchScanFT(cs []Circle) uint64 {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	painter := scanFT.NewRGBAPainter(dst)
	painter.Op = draw.Over
	scanner := scanFT.NewScannerFT(W, H, painter)
	filler := rasterx.NewFiller(W, H, scanner)
	sum := bench("scanft", func(f int) uint64 {
		draw.Draw(dst, dst.Bounds(), bg, image.Point{}, draw.Src)
		for _, c := range cs {
			painter.SetColor(c.Src.C)
			filler.Clear()
			rasterx.AddCircle(c.X, c.Y, c.R, filler)
			filler.Stop(true)
			scanner.Draw()
		}
		return uint64(dst.Pix[(f*7919)%len(dst.Pix)])
	})
	if *savePNG {
		saveFrame("scanft", dst)
	}
	return sum
}

// maskCache renders and caches antialiased circle masks, one per integer radius.
type maskCache struct {
	masks map[int]*image.Alpha
}

func newMaskCache() *maskCache { return &maskCache{masks: map[int]*image.Alpha{}} }

func (mc *maskCache) get(r int) *image.Alpha {
	if m, ok := mc.masks[r]; ok {
		return m
	}
	s := 2*r + 2 // +1px border so the AA edge is never clipped
	m := image.NewAlpha(image.Rect(0, 0, s, s))
	z := vector.NewRasterizer(s, s)
	cubicCircle(z, float64(r+1), float64(r+1), float64(r))
	z.Draw(m, m.Bounds(), image.NewUniform(color.Alpha{255}), image.Point{})
	mc.masks[r] = m
	return m
}

func stampFrame(dst *image.RGBA, mc *maskCache, cs []Circle, clip image.Rectangle) {
	draw.Draw(dst, clip, bg, image.Point{}, draw.Src)
	for _, c := range cs {
		r := int(c.R + 0.5)
		m := mc.get(r)
		rect := image.Rect(int(c.X)-r-1, int(c.Y)-r-1, int(c.X)+r+1, int(c.Y)+r+1)
		if !rect.Intersect(clip).Empty() {
			draw.DrawMask(dst, rect, c.Src, image.Point{}, m, image.Point{}, draw.Over)
		}
	}
}

func benchStamp(cs []Circle) uint64 {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	mc := newMaskCache()
	sum := bench("stamp", func(f int) uint64 {
		stampFrame(dst, mc, cs, dst.Bounds())
		return uint64(dst.Pix[(f*7919)%len(dst.Pix)])
	})
	if *savePNG {
		saveFrame("stamp", dst)
	}
	return sum
}

func benchStampPar(cs []Circle) uint64 {
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	mc := newMaskCache()
	// Pre-render all masks on the main goroutine; band goroutines only read them.
	for _, c := range cs {
		mc.get(int(c.R + 0.5))
	}
	bandH := H / Par
	sum := bench("stamp-par", func(f int) uint64 {
		var wg sync.WaitGroup
		for b := 0; b < Par; b++ {
			y0 := b * bandH
			y1 := y0 + bandH
			if b == Par-1 {
				y1 = H
			}
			clip := image.Rect(0, y0, W, y1)
			sub := dst.SubImage(clip).(*image.RGBA)
			wg.Add(1)
			go func() {
				defer wg.Done()
				stampFrame(sub, mc, cs, clip)
			}()
		}
		wg.Wait()
		return uint64(dst.Pix[(f*7919)%len(dst.Pix)])
	})
	if *savePNG {
		saveFrame("stamp-par", dst)
	}
	return sum
}

func main() {
	flag.StringVar(&pngDir, "pngdir", ".", "directory for -png output")
	flag.Parse()
	fmt.Printf("GOMAXPROCS=%d, %s, frame=%dx%d, circles=%d, frames=%d (+%d warmup)\n\n",
		runtime.GOMAXPROCS(0), runtime.Version(), W, H, NCircles, Frames, Warmup)

	variants := []struct {
		name string
		run  func([]Circle) uint64
	}{
		{"gg", benchGG},
		{"xvector", benchXVector},
		{"xvector-bb", benchXVectorBB},
		{"scanft", benchScanFT},
		{"stamp", benchStamp},
		{"stamp-par", benchStampPar},
	}
	fmt.Println("checksums (sanity, non-zero expected) printed after each run")
	sums := make([]uint64, 0, len(variants))
	for _, v := range variants {
		sums = append(sums, v.run(makeCircles()))
	}
	for i, v := range variants {
		fmt.Printf("  checksum %-9s %d\n", v.name, sums[i]%1000003)
	}
}

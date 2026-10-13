# Choose the Go 2D offscreen rendering library

Research for the 42galaxies PoC: render a Standard MIDI File into a silent
2560×1440 60fps h264 MP4 of animated circles, offline and deterministic, each
frame computed from its timestamp and piped as raw frames to `ffmpeg`.

## Verdict

**Use the Go standard library `image/draw` plus `golang.org/x/image/vector`.**
It is the only candidate that satisfies every hard requirement: headless image
buffers by construction (no window, no GPU, no display), filled circles with
alpha and antialiasing at 1440p, BSD-3-Clause licensed, and maintained by the
Go team (commits within days of writing). It is also the fastest option
measured: **13.96 ms/frame (72 fps) single-threaded** with the sprite-stamp
pattern, scaling to **4.58 ms/frame (219 fps)** when sharded over 16 CPU
bands — a 3-minute 60fps track's 10,800 frames draw in **2m31s**, or **49s**
parallel. `github.com/fogleman/gg` is a viable runner-up (friendliest API,
57 fps measured) but has not seen a commit since 2021, which fails the
"actively maintained" requirement.

## Benchmark

Code: [`bench/`](bench) (`go run .` inside `research/bench`; `-png` writes a
sample frame per variant). Workload: one 2560×1440 RGBA frame, opaque dark
background, 200 deterministic overlapping translucent circles (radius 20–120,
alpha 64–255), source-over blending. Machine: 12th-gen Intel i7-12700 (20
logical cores), Go 1.26.0 linux/amd64. 130 timed frames after 10 warmup;
per-frame wall time below. Frame drawing only — ffmpeg h264 encoding overlaps
with rendering in the pipe and is not the bottleneck at these rates.

| Variant | ms/frame | fps | draw time, 3-min video (10,800 frames) |
|---|---|---|---|
| `gg` (DrawCircle+Fill per circle) | 17.68 | 57 | 3m11s |
| `x/image/vector`, canvas-sized rasterizer | 3487 | 0.3 | **10h28m — catastrophic** |
| `x/image/vector`, bbox-sized rasterizer | 21.13 | 47 | 3m48s |
| `rasterx` + `scanFT` (freetype-derived scanner) | 19.09 | 52 | 3m26s |
| `image/draw` stamp (cached AA masks + `DrawMask`) | **13.96** | **72** | **2m31s** |
| stamp, 16 horizontal bands in parallel | **4.58** | **219** | **49s** |

Correctness: `xvector` vs `xvector-bb` produce identical pixel checksums, as
do `stamp` vs `stamp-par`; sample PNG frames from every variant are visually
indistinguishable (AA edges, alpha compositing verified).

The `xvector` catastrophe is a usage trap, not a library defect:
`vector.Rasterizer.Draw` runs `accumulateMask()` over the **entire
rasterizer-sized buffer** on every call
([vector.go rasterizeDstRGBASrcUniformOpOver](https://cs.opensource.google/go/x/image/+/v0.47.0:vector/vector.go;l=393)),
so a canvas-sized rasterizer costs a full 2560×1440 pass *per circle*.
Sizing the rasterizer to the shape's clipped bounding box (and translating
coordinates into it) restores O(area-of-shape) cost — this is the
`xvector-bb` row. Bboxes under 512px also stay on the fixed-point path with
SIMD accumulation on amd64
([vector.go floatingPointMathThreshold](https://cs.opensource.google/go/x/image/+/v0.47.0:vector/vector.go;l=49)).

## Candidates

### `image/draw` + `golang.org/x/image/vector` — winner

- Headless: pure-Go image buffers; no window/GPU/display anywhere in the
  dependency graph.
- Features: antialiased vector rasterizer (fixed-point 26.6 with amd64 SIMD
  accumulation, or floating-point for large targets); alpha via `draw.Over`
  with premultiplied `image.Uniform` sources; `image/draw.DrawMask` for
  mask-modulated blits.
- Throughput: 72 fps single-threaded (stamp), 219 fps sharded — see table.
- Maintenance/license: BSD-3-Clause; maintained by the Go team (x/image
  commits within days of writing; [pkg.go.dev](https://pkg.go.dev/golang.org/x/image/vector)).
- API is low-level: no `DrawCircle` helper — a circle is four cubic Béziers
  (~15 lines, see `bench/main.go:cubicCircle`). For the PoC's
  circles-with-fades the recommended pattern is sprite stamping: rasterize an
  AA circle into an `image.Alpha` mask once per (quantized) radius, then per
  frame `draw.DrawMask(dst, rect, image.NewUniform(premultipliedColorWithFadeAlpha), …, mask, …, draw.Over)`.
  Fade alpha rides in the source color; AA rides in the mask. Sub-pixel
  positioning can be added by quantizing positions or keeping 2–4 sub-pixel
  mask phases if banding ever shows.

### `github.com/fogleman/gg` — runner-up (fails "actively maintained")

- Headless: yes, pure Go, `NewContext(w,h)` → `image.RGBA`
  ([README](https://github.com/fogleman/gg)).
- Features: `DrawCircle`/`Fill`, `SetRGBA255` alpha, AA, gradients, text —
  the nicest API of the bunch.
- Throughput: 17.68 ms/frame = 57 fps; a 3-minute track draws in ≈3m11s —
  adequate, and it parallelizes with the same band trick as stamp (separate
  per-band context + clip, then composite).
- License: MIT.
- Maintenance: **last commit 2021-09-28**, 81 open issues
  ([commits](https://github.com/fogleman/gg/commits/master)). Stable and
  widely used, but effectively unmaintained — the PoC requirement says
  "actively maintained", so gg stays a fallback, not the pick.

### Ebiten (`github.com/hajimehoshi/ebiten/v2`) — disqualified

- Extremely healthy project: Apache-2.0, daily commits, v2.10.5 released
  2026-10-09 ([pkg.go.dev](https://pkg.go.dev/github.com/hajimehoshi/ebiten/v2)).
- But there is **no window-system-free, GPU-free path**. Rendering always
  requires a graphics driver context (OpenGL/DirectX/Metal) obtained through
  a window system; on Linux that means X11/Wayland, or Xvfb plus a Mesa GL
  (llvmpipe) for fake headless. Upstream's own words on the (rejected)
  headless-mode PR: "This PR still requires RunGameWithOptions, a graphics
  context, and a window system (for example, Xvfb on Linux). It does not
  provide software rendering or window-system-free execution"
  ([PR #3908](https://github.com/hajimehoshi/ebiten/pull/3908);
  related: [issue #3495](https://github.com/hajimehoshi/ebiten/issues/3495),
  [docs: EBITENGINE_GRAPHICS_LIBRARY](https://pkg.go.dev/github.com/hajimehoshi/ebiten/v2#hdr-Environment_variables)).
- That violates the hard requirement "no window, no GPU context required
  (plain CLI process)". The whole game-loop model (Update/Draw at TPS,
  vsync pacing) is also the wrong shape for frame-exact offline rendering.

### Others surfaced

- **`github.com/srwiley/rasterx` + `scanFT`** (BSD-3-Clause): competent
  scanline AA rasterizer; 19.09 ms/frame = 52 fps measured — mid-pack,
  roughly gg speed. Last commits 2022; SVG-centric API; no advantage over
  the winner. ([rasterx](https://pkg.go.dev/github.com/srwiley/rasterx),
  [scanFT](https://pkg.go.dev/github.com/srwiley/scanFT))
- **`github.com/tdewolff/canvas`** (MIT, actively maintained, pushed
  2026-09-23): rich canvas API; software rasterization now via its own
  `scanx` package ([renderers/rasterizer](https://github.com/tdewolff/canvas/tree/master/renderers/rasterizer)).
  Still v0.x (API churn) and far more machinery than the PoC needs; consider
  only if the visual grows beyond circles into arbitrary paths/text.
- **`github.com/llgcode/draw2d`** (BSD-2-Clause, some 2026 activity): older
  freetype-derived rasterizer; no advantage over the winner.

## How the PoC would use it

```text
frame(t):
    draw.Draw(img, bounds, bgUniform, …, draw.Src)        // clear
    for each note active at t:                             // sorted by onset
        alpha := fade(note, t)
        draw.DrawMask(img, circleRect, uniform{color, alpha}, …,
                      maskCache[radius], …, draw.Over)     // stamp
    write img.Pix to ffmpeg stdin                          // rawvideo rgba
```

- One `*image.RGBA` (2560×1440) reused across frames; masks cached per
  integer radius in a map/LRU (pre-rendered with `vector.Rasterizer` at
  startup or on first use — each costs microseconds).
- Deterministic: pure integer/float math, fixed note schedule from the MIDI
  timestamp → same bytes every run. Parallel band sharding (disjoint
  `SubImage` strips, one goroutine per strip) preserves determinism while
  cutting draw time ~3× at 16 bands; each pixel is still written by exactly
  one goroutine.
- ffmpeg: `ffmpeg -f rawvideo -pix_fmt rgba -s 2560x1440 -r 60 -i - …out.mp4`,
  encode proceeds concurrently with rendering.

## Reproduce

```bash
cd research/bench
go run .            # prints the table above
go run . -png       # also writes out-*.png sample frames
```

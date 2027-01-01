# Animation Interface Implementation Plan

## Files changed

| File | Action |
|---|---|
| `internal/animation/animation.go` | Rewrite — `Animation` interface, `Config`, `Shape` |
| `internal/animation/particle.go` | New — `Particle` struct + `Draw()` |
| `internal/animation/line.go` | New — `Line` struct + `Draw()` |
| `internal/animation/gradient.go` | New — `Gradient` struct + `Draw()` |
| `internal/render/render.go` | Modify — `DrawContext` + render loop in `Encode()` |
| `internal/circles/circles.go` | Deprecate — mark `Place()` as deprecated |
| `internal/circles/circles_test.go` | Deprecate — mark tests as deprecated |
| `cmd/42galaxies/main.go` | Modify — remove `circles.Place()`, accept animation constructor |
| `internal/render/render_test.go` | Update — for new render loop |
| `internal/render/scene_test.go` | Update/remove — scene-based tests no longer apply |

## Steps

### 1. Create shape types (`internal/animation/`)

- `particle.go` — `Particle` with `X, Y, R, A float64`, `C color.NRGBA`, `Draw(ctx DrawContext)` calls `ctx.DrawParticle(p)`
- `line.go` — `Line` with `X1, Y1, X2, Y2 float64`, `C color.NRGBA`, `Draw(ctx DrawContext)` calls `ctx.DrawLine(l)`
- `gradient.go` — `Gradient` with `X1, Y1, X2, Y2 float64`, `C1, C2 color.NRGBA`, `Draw(ctx DrawContext)` calls `ctx.DrawGradient(g)`

### 2. Rewrite `internal/animation/animation.go`

Replace `Type` enum with:

```go
type Config struct {
    Width, Height int
    FPS           int
    BeatsAt       func(time.Duration) float64
}

type Animation interface {
    Init(Config)
    Process(note timeline.Note)
    Update(beats float64) []Shape
    Flush() []Shape
}

type Shape interface {
    Draw(ctx DrawContext)
}
```

Remove `Type`, `Parse()`, motion constants (`RightMotionStartX`, etc.), and `MinimumSustainBeats()`.

### 3. Add `DrawContext` to `internal/render/render.go`

```go
type DrawContext struct {
    Img *image.RGBA
}

func (ctx DrawContext) DrawParticle(p Particle)
func (ctx DrawContext) DrawLine(l Line)
func (ctx DrawContext) DrawGradient(g Gradient)
```

- `DrawParticle`: use existing mask/circle antialiasing logic from `Scene.stamp()` and `Scene.mask()`
- `DrawLine`: draw a line between two points (antialiased)
- `DrawGradient`: draw a gradient between two points

### 4. Replace `Scene` with animation-driven render loop in `Encode()`

Current `Scene` and `Scene.Frame()` are replaced by a render loop:

```go
func Encode(outPath string, frames int, anim Animation, bg color.RGBA, audio *AudioInput, progress func(int) error) error {
    anim.Init(Config{Width, Height, FPS, beatsAt})
    // ... frame loop calling anim.Update(beats), drawing shapes, writing to ffmpeg
    anim.Flush()
}
```

Frame rendering:

```go
for f := 0; f < frames; f++ {
    frameTime := time.Duration(f) * time.Second / render.FPS
    beats := beatsAt(frameTime)
    shapes := anim.Update(beats)
    img := renderFrame(shapes, bg)  // draws shapes onto image.RGBA
    ffmpegPipe.Write(img.Pix)
}
```

### 5. Update `cmd/42galaxies/main.go`

- Remove `animation.Type` / `animation.Parse()` usage
- Remove `circles.Place()` call
- Accept animation constructor from CLI (`--animation` selects which constructor to call)
- Pass `beatsAt` function to animation via config

### 6. Deprecate `internal/circles/`

- Mark `circles.Place()` with `// Deprecated: use the animation interface.`
- Mark tests as deprecated

### 7. Update tests

- `internal/animation/` — add tests for `Particle.Draw()`, `Line.Draw()`, `Gradient.Draw()`
- `internal/render/` — update `render_test.go` for new render loop
- `internal/render/scene_test.go` — update or remove (scene-based tests no longer apply)

## Dependencies

- `animation` package imports `timeline` (for `Note`)
- `render` package imports `animation` (for `Shape`, `Particle`, `Line`, `Gradient`)
- `main` imports both `animation` and `render`
- `circles` is no longer imported by `main`

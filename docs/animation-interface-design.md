# Animation Interface Design

## Overview

The animation system is a stateful, event-driven pipeline: MIDI events flow into an animation, which produces shapes for each frame. Each animation type (particles, lines, gradients, etc.) implements the `Animation` interface.

## Interface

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

### Lifecycle

1. `Init(config)` — animation sets up internal state
2. `Process(note)` — called per paired MIDI note (NoteOn/NoteOff merged), builds state
3. `Update(beats)` — called per frame, returns shapes to draw for that frame
4. `Flush()` — called at end, returns cleanup shapes

### Config

- `Width`, `Height` — video dimensions (2560×1440)
- `FPS` — frame rate (60)
- `BeatsAt` — tempo map inversion: converts wall-clock time to song beats, for tempo-aware behavior

### Process input

Receives `timeline.Note` — a paired NoteOn/NoteOff with lifecycle timing baked in (Start, End, Fade, StartBeat, EndBeat), plus Key, Velocity, Channel. The animation does not pair events itself.

### Shape types

Three concrete types, each carrying only the fields it needs. Alpha is baked into the color (use `color.NRGBA` with alpha channel).

**Particle** — point with position, size, color, alpha

```go
type Particle struct {
    X, Y, R, A float64
    C            color.NRGBA
}
```

**Line** — two endpoints + color

```go
type Line struct {
    X1, Y1, X2, Y2 float64
    C                color.NRGBA
}
```

**Gradient** — two endpoints + two colors

```go
type Gradient struct {
    X1, Y1, X2, Y2 float64
    C1, C2         color.NRGBA
}
```

Each shape's `Draw(ctx)` calls the appropriate typed method on `DrawContext`.

### DrawContext

Wraps `*image.RGBA` + drawing primitives. Each shape calls the appropriate typed method:

```go
type DrawContext struct {
    Img *image.RGBA
}

func (ctx DrawContext) DrawParticle(p Particle)
func (ctx DrawContext) DrawLine(l Line)
func (ctx DrawContext) DrawGradient(g Gradient)
```

### Event model

- Single stream of events (not per-channel)
- One animation per render (no layered/simultaneous)
- Animation decides how to handle channels internally

## Key principles

- Animation is not about circle positioning — it's about MIDI events → visual output (particles, lines, gradients, etc.)
- Each animation type owns its own placement, motion, and visual behavior
- Shapes are data-oriented: each carries only the fields it needs
- The render pipeline handles frame-level filtering and actual drawing

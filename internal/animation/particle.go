package animation

import "image/color"

// Particle is a point-like shape with position, radius, color, and alpha.
type Particle struct {
	X, Y, R float64
	C       color.NRGBA
}

// Draw renders the particle onto the draw context.
func (p Particle) Draw(ctx DrawContext) {
	ctx.DrawParticle(p)
}

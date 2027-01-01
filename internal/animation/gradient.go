package animation

import "image/color"

// Gradient is a gradient line segment between two points with two colors.
type Gradient struct {
	X1, Y1, X2, Y2 float64
	C1, C2         color.NRGBA
}

// Draw renders the gradient onto the draw context.
func (g Gradient) Draw(ctx DrawContext) {
	ctx.DrawGradient(g)
}

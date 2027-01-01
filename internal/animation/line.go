package animation

import "image/color"

// Line is a line segment between two points with a single color.
type Line struct {
	X1, Y1, X2, Y2 float64
	C              color.NRGBA
}

// Draw renders the line onto the draw context.
func (l Line) Draw(ctx DrawContext) {
	ctx.DrawLine(l)
}

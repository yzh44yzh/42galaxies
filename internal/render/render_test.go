package render_test

import (
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/render"
)

// Frame count is the frame-quantized video length: duration × 60 fps,
// rounded to the nearest frame (spec §4).
func TestFrameCount(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want int
	}{
		{1500 * time.Millisecond, 90},       // 1.5 s
		{66166699 * time.Microsecond, 3970}, // 66.166699 s rounds to 3970
	} {
		if got := render.FrameCount(tc.d); got != tc.want {
			t.Errorf("FrameCount(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}
}

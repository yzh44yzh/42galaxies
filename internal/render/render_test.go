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
		{1500 * time.Millisecond, 90},       // lead-in + tail with an empty track
		{66166699 * time.Microsecond, 3970}, // the pantera_rosa.mid render length
	} {
		if got := render.FrameCount(tc.d); got != tc.want {
			t.Errorf("FrameCount(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}
}

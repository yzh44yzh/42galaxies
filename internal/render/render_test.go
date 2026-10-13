package render_test

import (
	"testing"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/render"
)

// Frame count is the frame-quantized video length: the video covers its
// full duration, so a fractional frame count rounds UP — the video ends when
// the last circle has fully faded, not up to half a frame before (spec §4).
func TestFrameCount(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want int
	}{
		{1500 * time.Millisecond, 90},       // exactly 1.5 s → exactly 90 frames
		{1501 * time.Millisecond, 91},       // 90.06 frames: the fade completes during frame 90
		{66166699 * time.Microsecond, 3971}, // 66.166699 s = 3970.00194 frames → 3971
	} {
		if got := render.FrameCount(tc.d); got != tc.want {
			t.Errorf("FrameCount(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}
}

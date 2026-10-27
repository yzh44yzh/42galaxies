package render

import (
	"image/color"
	"testing"
)

func TestMaskCacheBoundsLargeCircleMemory(t *testing.T) {
	s := NewScene(nil, color.RGBA{A: 255}, nil)
	var generated int

	for r := 1000; r < 1020; r++ {
		m := s.mask(r)
		generated += len(m.Pix)

		if s.maskBytes > maxMaskCacheBytes {
			t.Fatalf("cache grew to %d bytes, above %d", s.maskBytes, maxMaskCacheBytes)
		}

		if cached := s.mask(r); cached != m {
			t.Fatal("repeated radius did not reuse cached mask")
		}
	}

	if generated <= maxMaskCacheBytes || len(s.masks) == 20 {
		t.Fatal("test did not exercise eviction of larger lifetime masks")
	}

	var retained int

	for _, m := range s.masks {
		retained += len(m.Pix)
	}

	if retained != s.maskBytes {
		t.Errorf("cache accounting = %d bytes, actual %d", s.maskBytes, retained)
	}
}

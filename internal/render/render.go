// Package render encodes solid-color frames into a silent h264 mp4 by
// piping raw RGBA frames to an ffmpeg subprocess (spec §8).
package render

import (
	"bufio"
	"bytes"
	"fmt"
	"image/color"
	"math"
	"os/exec"
	"time"
)

// Output parameters (spec §9).
const (
	Width  = 2560
	Height = 1440
	FPS    = 60
)

// FrameCount is the frame-quantized length of a video: frame N shows time
// t = N/60 s (spec §4).
func FrameCount(d time.Duration) int {
	return int(math.Round(d.Seconds() * FPS))
}

// Encode writes frames identical solid-color frames to outPath as a silent
// 2560×1440 60 fps h264 mp4.
func Encode(outPath string, frames int, bg color.RGBA) error {
	frame := make([]byte, Width*Height*4)
	for i := 0; i < len(frame); i += 4 {
		frame[i], frame[i+1], frame[i+2], frame[i+3] = bg.R, bg.G, bg.B, 0xFF
	}

	cmd := exec.Command("ffmpeg", "-y",
		"-f", "rawvideo", "-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", Width, Height), "-r", fmt.Sprint(FPS),
		"-i", "pipe:0",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "20",
		outPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("ffmpeg stdin: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting ffmpeg: %w", err)
	}

	w := bufio.NewWriterSize(stdin, 1<<20)
	var werr error
	for i := 0; i < frames && werr == nil; i++ {
		_, werr = w.Write(frame)
	}
	if werr == nil {
		werr = w.Flush()
	}
	stdin.Close()
	if err := cmd.Wait(); err != nil && werr == nil {
		werr = fmt.Errorf("ffmpeg: %w", err)
	}
	if werr != nil {
		return fmt.Errorf("encoding %s: %w\nffmpeg output: %s", outPath, werr, stderrTail(&stderr))
	}
	return nil
}

// stderrTail returns the last bytes of ffmpeg's log, enough to show why a
// run failed without flooding the error message.
func stderrTail(b *bytes.Buffer) []byte {
	const max = 1000
	out := b.Bytes()
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return bytes.TrimSpace(out)
}

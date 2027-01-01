// 42galaxies renders a Standard MIDI File into an MP4 of animated
// circles in sync with the music (docs/poc-spec.md). Circles are born at
// their notes, grow while sustained, fade after NoteOff, and the video ends
// when the last circle has fully faded.
package main

import (
	"flag"
	"fmt"
	"image/color"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/animation"
	"github.com/yzh44yzh/42galaxies/internal/circles"
	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "42galaxies: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("42galaxies", flag.ContinueOnError)
	fs.SetOutput(stderr)

	out := fs.String("o", "", "output mp4 path (required unless --info)")
	audioPath := fs.String("audio", "", "optional audio file for the MP4")
	audioOffset := fs.Float64(
		"audio-offset",
		0,
		"audio offset from MIDI time zero in seconds; positive delays, negative advances",
	)
	prerender := fs.Bool("prerender", false, "render at most the first 20 seconds")
	infoOnly := fs.Bool("info", false, "show MIDI information without rendering")
	animationName := fs.String(
		"animation",
		"default",
		"animation type: default|right-motion|top-motion",
	)
	seed := fs.Int64("seed", 1, "RNG seed for circle placement")
	background := fs.String("background", "black", "background fill: black|white")
	leadIn := fs.Float64("lead-in", 0.5, "seconds of video before the first note event")

	fs.Usage = func() {
		//nolint:errcheck // stderr writes in usage are non-critical.
		fmt.Fprintln(
			stderr,
			"usage: 42galaxies input.mid -o out.mp4 [--audio file] [--audio-offset "+
				"seconds] [--prerender] [--animation "+
				"default|right-motion|top-motion] [--seed N] [--background "+
				"black|white] [--lead-in 0.5]",
		)
		//nolint:errcheck
		fmt.Fprintln(
			stderr,
			"       42galaxies input.mid --info [--prerender] [--lead-in 0.5]",
		)
		fs.PrintDefaults()
	}

	// The usage line puts the input file before the flags, but stdlib flag
	// stops parsing at the first positional argument. Parse in a loop to
	// allow the input path anywhere on the command line.
	var inputs []string
	rest := args

	for {
		if err := fs.Parse(rest); err != nil {
			return err
		}

		if fs.NArg() == 0 {
			break
		}

		inputs = append(inputs, fs.Arg(0))
		rest = fs.Args()[1:]
	}

	if len(inputs) != 1 {
		fs.Usage()

		return fmt.Errorf("want exactly one input MIDI file, got %d", len(inputs))
	}

	if *out == "" && !*infoOnly {
		fs.Usage()

		return fmt.Errorf("missing required -o output path")
	}

	animationType, err := animation.Parse(*animationName)
	if err != nil {
		return err
	}

	var bg color.RGBA

	switch *background {
	case "black":
		bg = color.RGBA{0, 0, 0, 0xFF}
	case "white":
		bg = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
	default:
		return fmt.Errorf("invalid --background %q: want black|white", *background)
	}

	if *leadIn < 0 {
		return fmt.Errorf("--lead-in must be >= 0, got %v", *leadIn)
	}

	if math.IsNaN(*audioOffset) || math.IsInf(*audioOffset, 0) {
		return fmt.Errorf("--audio-offset must be finite")
	}

	if *audioPath == "" && *audioOffset != 0 {
		return fmt.Errorf("--audio-offset requires --audio")
	}

	var audio *render.AudioInput

	if *audioPath != "" {
		start := *leadIn + *audioOffset

		if math.IsNaN(start) || math.IsInf(start, 0) ||
			math.Abs(start) >= float64(math.MaxInt64)/float64(time.Second) {
			return fmt.Errorf("audio start time is out of range")
		}

		f, err := os.Open(*audioPath)
		if err != nil {
			return fmt.Errorf("opening audio: %w", err)
		}

		info, statErr := f.Stat()
		f.Close() //nolint:errcheck // stat already succeeded or failed.

		if statErr != nil {
			return fmt.Errorf("reading audio: %w", statErr)
		}

		if !info.Mode().IsRegular() {
			return fmt.Errorf("audio input must be a regular file: %s", *audioPath)
		}

		path, err := filepath.Abs(*audioPath)
		if err != nil {
			return fmt.Errorf("resolving audio path: %w", err)
		}

		audio = &render.AudioInput{
			Path:  path,
			Start: time.Duration(start * float64(time.Second)),
		}
	}

	f, err := os.Open(inputs[0])
	if err != nil {
		return fmt.Errorf("opening input: %w", err)
	}

	defer f.Close() //nolint:errcheck // file close errors are rare and non-critical.

	tl, err := timeline.Read(f)
	if err != nil {
		return err
	}

	tl.SustainAtLeast(animationType.MinimumSustainBeats())
	leadInDur := time.Duration(*leadIn * float64(time.Second))
	cs := circles.Place(tl.Notes, *seed, leadInDur, animationType)

	// The scene's growth clock runs on song beats: video time minus lead-in
	// through the inverse tempo map.
	beatsAt := func(vt time.Duration) float64 { return tl.BeatsAt(vt - leadInDur) }
	scene := render.NewScene(cs, bg, beatsAt)

	// The video ends when the last circle has fully faded — no fixed tail
	// (spec §4).
	length := scene.VideoEnd()

	if length <= 0 {
		length = leadInDur // no notes: a bare lead-in of background
	}

	frames := render.FrameCount(length)

	if frames == 0 {
		frames = 1 // degenerate input (no notes, no lead-in)
	}

	if *prerender {
		frames = min(frames, 20*render.FPS)
	}

	videoDuration := time.Duration(frames) * time.Second / render.FPS
	if err := tl.Info.Write(stdout, inputs[0], videoDuration); err != nil {
		return fmt.Errorf("writing MIDI info: %w", err)
	}

	if *infoOnly {
		return nil
	}

	if _, err := fmt.Fprint(stdout, "Rendering: 0%"); err != nil {
		return fmt.Errorf("writing rendering progress: %w", err)
	}

	lastPercent := 0
	progress := func(done int) error {
		percent := min(done*100/frames, 99)

		if percent == lastPercent {
			return nil
		}

		lastPercent = percent
		_, err := fmt.Fprintf(stdout, "\rRendering: %d%%", percent)

		return err
	}

	if err := render.Encode(*out, frames, scene, audio, progress); err != nil {
		//nolint:errcheck // end progress line before error on stderr.
		fmt.Fprintln(stdout) // end the progress line before the error on stderr

		return err
	}

	if _, err := fmt.Fprintln(stdout, "\rRendering: 100%"); err != nil {
		return fmt.Errorf("writing rendering progress: %w", err)
	}

	return nil
}

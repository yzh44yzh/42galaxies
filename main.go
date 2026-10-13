// 42galaxies renders a Standard MIDI File into a silent MP4 of animated
// circles in sync with the music (docs/poc-spec.md). This slice proves the
// thinnest complete path: MIDI in → valid silent video out.
package main

import (
	"flag"
	"fmt"
	"image/color"
	"io"
	"os"
	"time"

	"github.com/yzh44yzh/42galaxies/internal/render"
	"github.com/yzh44yzh/42galaxies/internal/timeline"
)

// tail is the fixed span of video time after the last MIDI event.
const tail = time.Second

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "42galaxies: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("42galaxies", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "output mp4 path (required)")
	fs.Int64("seed", 1, "RNG seed for circle placement (used once circles land)")
	background := fs.String("background", "black", "background fill: black|white")
	leadIn := fs.Float64("lead-in", 0.5, "seconds of video before the first note event")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: 42galaxies input.mid -o out.mp4 [--seed N] [--background black|white] [--lead-in 0.5]")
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
	if *out == "" {
		fs.Usage()
		return fmt.Errorf("missing required -o output path")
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

	f, err := os.Open(inputs[0])
	if err != nil {
		return fmt.Errorf("opening input: %w", err)
	}
	defer f.Close()
	trackDur, err := timeline.TrackDuration(f)
	if err != nil {
		return err
	}

	length := time.Duration(*leadIn*float64(time.Second)) + trackDur + tail
	return render.Encode(*out, render.FrameCount(length), bg)
}

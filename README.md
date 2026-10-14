# 42galaxies

A Go CLI that renders a Standard MIDI File into a **silent MP4** of animated circles, perfectly in sync with the music (see [docs/poc-spec.md](docs/poc-spec.md)).

## Usage

```
42galaxies input.mid -o out.mp4 [--prerender] [--animation default|right-motion|top-motion] [--seed N] [--background black|white] [--lead-in 0.5]
42galaxies input.mid --info [--prerender] [--lead-in 0.5]
```

Output: silent h264 mp4, 2560×1440 @ 60 fps. SMPTE-timebase MIDI files are rejected (PoC limitation).

Before rendering, the CLI prints a readable MIDI summary to stdout: initial tempo,
BPM range and change count, original MIDI duration, planned video duration,
format, tracks, ticks per quarter note, note count, pitch range, and declared
time signatures. Each channel containing notes gets a line with its note count,
pitch range, instrument metadata, and program changes. Channel numbers are 1–16;
program numbers are 0–127. Program names are labeled GM because their meaning
depends on the sound bank. Errors and usage remain on stderr.

`--info` prints the same summary and exits without rendering. It needs neither
`-o` nor `ffmpeg`; video duration is the planned duration for the selected lead-in.

Rendering progress follows the summary on stdout as one updating line:
`Rendering: 42%`. It starts at 0%, updates when the whole percentage changes,
and holds at 99% while the encoder finishes. Only successful encoding prints
100%, followed by a newline. `--info` does not print progress.

For `default` and `right-motion`, channels containing notes occupy equal-height
horizontal bands, ordered by MIDI channel number from top to bottom. Circles start inside their band at a size
scaled to its height, then grow freely into neighboring space. Bands remain
fixed during silence and have no labels or divider lines. A single channel
uses the full screen.

Choose an animation with `--animation`:

- `default`: circles appear at seeded random positions and grow in place.
- `right-motion`: circles start at 95% of the frame width, with seeded random Y
  positions in their channel bands. They move left one frame width every eight
  beats while growing. They stay at 80% opacity until both the note has ended
  and their center has reached the left edge (7.6 beats from birth), then fade
  over three beats while continuing to move and grow. Tempo changes affect
  motion and lifetime; video duration includes the extended fade. Large circles
  can start partly beyond the right edge.

- `top-motion`: channels occupy equal-width vertical columns in channel-number
  order from right to left. Circles start at 5% height, with seeded random X
  inside their column, and move down one screen height every eight beats. They
  stay at 80% opacity until both the note ends and the center reaches the bottom,
  then fade over three beats while moving and growing. Columns stay fixed and
  unmarked; circles can grow across them. Birth radii use the same channel-count
  scaling as the other types.

Use `--prerender` for a quick visual check: render at most the first 20 seconds
of video, including the lead-in, with the same quality, layout, seed, and animation
as the full render. It ends with a direct cut, without an added fade. Shorter
videos retain their natural ending. `--info --prerender` reports the capped
planned duration, and rendering progress covers only the preview.

### Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o` | (required for rendering) | Output mp4 path |
| `--prerender` | false | Render only the first 20 seconds (or less for shorter videos) |
| `--info` | false | Print MIDI information and exit without rendering |
| `--animation` | default | Animation type: `default`, `right-motion`, or `top-motion` |
| `--seed` | 1 | RNG seed for circle placement; same input + same seed → byte-identical video |
| `--background` | black | Background fill: `black` or `white` (flips only the background) |
| `--lead-in` | 0.5 | Seconds of video before the first note event |

### Requirements

- `ffmpeg` on `PATH` for rendering (not needed with `--info`)

## Development

```
make build
make render             # render samples/x-mass-song-2023.mid to out.mp4
make render ANIMATION=top-motion
make prerender          # first 20 seconds, saved to preview.mp4
make prerender ANIMATION=top-motion
go test ./... -count=1   # end-to-end tests need ffmpeg on PATH
```

`make render` and `make prerender` build the app first. Override `SAMPLE`, `OUTPUT`, or `ANIMATION`
to render another file, change the output path, or select an animation type.

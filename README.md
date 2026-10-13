# 42galaxies

A Go CLI that renders a Standard MIDI File into a **silent MP4** of animated circles, perfectly in sync with the music (see [docs/poc-spec.md](docs/poc-spec.md)).

## Usage

```
42galaxies input.mid -o out.mp4 [--seed N] [--background black|white] [--lead-in 0.5]
```

Output: silent h264 mp4, 2560×1440 @ 60 fps. SMPTE-timebase MIDI files are rejected (PoC limitation).

### Flags

| Flag | Default | Meaning |
| --- | --- | --- |
| `-o` | (required) | Output mp4 path |
| `--seed` | 1 | RNG seed for circle placement; same input + same seed → byte-identical video |
| `--background` | black | Background fill: `black` or `white` (flips only the background) |
| `--lead-in` | 0.5 | Seconds of video before the first note event |

### Requirements

- `ffmpeg` on `PATH` (frames are piped to it for encoding)

## Development

```
go build -o 42galaxies .
go test ./... -count=1   # end-to-end tests need ffmpeg on PATH
```

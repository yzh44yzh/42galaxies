# Research: Choose the Go MIDI parsing library

**Ticket:** [Choose the Go MIDI parsing library](https://github.com/yzh44yzh/42galaxies/issues/2)
**Date:** 2026-10-13

## Verdict

**Use `gitlab.com/gomidi/midi/v2` (the `smf` subpackage).** It is the only candidate that
satisfies every hard requirement out of the box: NoteOn/NoteOff with absolute ticks (delta
accumulation over `TrackEvent.Delta`), a first-class tempo map (`SMF.TempoChanges()`), a
built-in tempo-map-aware tick→time conversion (`SMF.TimeAt(absTicks)`), native handling of the
NoteOn-velocity-0-as-NoteOff convention (`GetNoteStart`/`GetNoteEnd`), MIT license, pure Go
(stdlib-only imports), and active maintenance (v2.3.24 published 2026-06-15). Every alternative
surfaced fails at least one hard requirement (archived, dormant, or no tempo map).

## Requirements recap

42galaxies renders a Standard MIDI File into a silent video, offline and deterministic: each
frame is computed from its timestamp. So the MIDI library must provide:

1. NoteOn/NoteOff events with absolute tick position, note number, velocity.
2. The full tempo map (all tempo-change events, including mid-song changes) for tick→seconds.
3. Handling of the NoteOn-velocity-0-as-NoteOff convention (or makes it easy).
4. Actively maintained, permissively licensed, pure Go preferred.

## Winner: `gitlab.com/gomidi/midi/v2`

- **Module:** `gitlab.com/gomidi/midi/v2`, latest **v2.3.24, published 2026-06-15**
  (<https://pkg.go.dev/gitlab.com/gomidi/midi/v2>). Home repo: <https://gitlab.com/gomidi/midi>;
  official GitHub mirror: <https://github.com/gomidi/midi> (360 stars, mirror pushed 2026-05-31).
- **License:** MIT (<https://pkg.go.dev/gitlab.com/gomidi/midi/v2?tab=licenses>).
- **Maintenance:** GitLab commit log shows steady 2026 activity: `v2.3.24` (2026-06-15),
  `v2.3.23` (2026-02-24), `v2.3.22` (2026-02-10), test/sysex work (2026-04-16)
  (<https://gitlab.com/gomidi/midi/-/commits/master>). The legacy v1 line
  (`gitlab.com/gomidi/midi`, last tag v1.23.7, 2021-05-26) is superseded by v2 — do not use v1.
- **Pure Go:** the `smf` package imports only stdlib (`bytes`, `encoding/binary`, `io`,
  `sort`, `time`, …) plus the module's own internal packages
  (<https://pkg.go.dev/gitlab.com/gomidi/midi/v2/smf?tab=imports>). CGO drivers (rtmidi,
  portmidi) are separate optional modules for live I/O, not needed for file parsing.
- **Adoption:** module imported by 171 known packages; `smf` subpackage by 80
  (<https://pkg.go.dev/gitlab.com/gomidi/midi/v2?tab=importedby>).

### Requirement-by-requirement evidence (all cites: <https://pkg.go.dev/gitlab.com/gomidi/midi/v2/smf>)

1. **Absolute-tick NoteOn/NoteOff with note + velocity.** `smf.ReadFile(path)` /
   `smf.ReadFrom(io.Reader)` return `*smf.SMF` with `Tracks []smf.Track`; a `Track` is
   `[]smf.TrackEvent`, each carrying `Delta uint32` and `Message`. Accumulating `Delta` yields
   absolute ticks (this exact pattern is in the package's own example). The message type
   exposes `GetNoteOn(channel, key, velocity)` / `GetNoteOff(channel, key, velocity)`.
2. **Full tempo map.** `func (me *SMF) TempoChanges() TempoChanges`, where
   `type TempoChange struct { AbsTicks int64; AbsTimeMicroSec int64; BPM float64 }` — i.e. the
   library already walks the whole file, collects every tempo event (including mid-song
   changes) and pre-computes its absolute time. Query helpers:
   `TempoChanges.TempoAt(absTicks) float64` and `TempoChanges.TempoChangeAt(absTicks)`.
3. **Tick→seconds honoring mid-song tempo changes, built in.**
   `func (me *SMF) TimeAt(absTicks int64) (absTimeMicroSec int64)` — documented as
   "returns the absolute time for a given absolute tick (considering the tempo changes)".
   This is precisely the conversion the renderer needs per event/frame boundary.
4. **Velocity-0 convention handled natively.** `smf.Message.GetNoteStart(channel, key, velocity)`
   matches only NoteOn with velocity > 0; `GetNoteEnd(channel, key)` matches "a NoteOnMsg with
   a velocity == 0 or a NoteOffMsg". No manual special-casing needed.

Useful extras for this project: `SMF.TimeFormat` (`MetricTicks` resolution, SMPTE `TimeCode`
also supported), SMF format 0/1/2 reading, JSON marshal/unmarshal of whole files (handy for
debugging fixtures), `smf.TracksReader` for higher-level filtered iteration.

## Other candidates evaluated

### `github.com/go-audio/midi` — rejected

- **Archived by its owner on 2026-02-21** (<https://github.com/go-audio/midi>); last release
  v1.0.0, 2019-04-17 (<https://pkg.go.dev/github.com/go-audio/midi>). Fails "actively maintained".
- No full tempo map: `Track.Tempo()` returns a single `int` — one tempo per track, no list of
  tempo changes, no tempo-map-aware tick→time conversion.
- Its own README defers to the winner: "you might want to check out the excellent gomidi
  library … His library is lower level but more complete".

### `github.com/moutend/go-midi` — rejected

- Dormant: last push 2024-08-04, v0.3.1 from 2020-11-03, 9 stars, imported by 5
  (<https://pkg.go.dev/github.com/moutend/go-midi>). MIT, pure Go.
- Events carry **delta times only**; no absolute-tick helper, and **no tempo-map API at all** —
  `TimeDivision.SetBPM` merely rewrites the header division for writing. We'd have to build
  tempo-map parsing and tick→seconds entirely ourselves. Fails requirement 2.

### `github.com/sinshu/go-meltysynth` — rejected (not a parser library)

- A pure-Go SoundFont **synthesizer** whose SMF support is an internal sequencer detail
  (<https://github.com/sinshu/go-meltysynth>), dormant since 2023-04-07. Using it for parsing
  means depending on a synth engine and its incidental, untested-for-reuse file loader.

## How the PoC would use it

```go
import (
    "gitlab.com/gomidi/midi/v2/smf"
)

song, err := smf.ReadFile("song.mid")      // *smf.SMF
// Tempo map (already includes every mid-song change, with precomputed abs times):
tempoMap := song.TempoChanges()            // smf.TempoChanges == []*smf.TempoChange{AbsTicks, AbsTimeMicroSec, BPM}

// Collect notes with absolute ticks and seconds:
for _, track := range song.Tracks {
    var absTicks int64
    for _, ev := range track {
        absTicks += int64(ev.Delta)
        var ch, key, vel uint8
        switch {
        case ev.Message.GetNoteStart(&ch, &key, &vel):      // NoteOn, vel > 0
            tSec := float64(song.TimeAt(absTicks)) / 1e6     // tempo-map-aware tick→seconds
            _ = tSec // spawn circle: key, vel, starts at tSec
        case ev.Message.GetNoteEnd(&ch, &key):              // NoteOff OR NoteOn vel == 0
            // circle for (ch, key) ends at song.TimeAt(absTicks)
        }
    }
}
```

Notes for the PoC:

- Determinism is trivially preserved: parsing happens once up front; the renderer only does
  `TimeAt(absTicks)` lookups per event — no clocks, no realtime dependencies.
- For multi-track (format 1) files, tempo events normally live in track 0; `TempoChanges()`/
  `TimeAt()` already scan all tracks, so no special handling is needed.
- If we ever need the raw tempo event list (e.g. to pre-bake a frame→tick lookup table for the
  60 fps raster), `tempoMap` gives `{AbsTicks, AbsTimeMicroSec, BPM}` triples directly.

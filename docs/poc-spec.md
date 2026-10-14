# PoC Spec: MIDI → circles video

The locked specification for the 42galaxies proof of concept. Complete enough that an implementation session needs no further decisions. Produced by wayfinder map [#1](https://github.com/yzh44yzh/42galaxies/issues/1); vocabulary follows [GLOSSARY.md](../GLOSSARY.md).

## 1. What it is

A Go CLI that renders a Standard MIDI File into a **MP4** of animated circles, perfectly in sync with the music:

```
42galaxies input.mid -o out.mp4 [--audio file] [--audio-offset seconds] [--prerender] [--animation default|right-motion|top-motion] [--seed N] [--background black|white] [--lead-in 0.5]
42galaxies input.mid --info [--prerender] [--lead-in 0.5]
```

No config file, no subcommands. Defaults: `--animation default`, `--seed 1`, `--background black`, `--lead-in 0.5`.

## 2. Scope

**In:** one MIDI file plus an optional audio track in, one video out; all notes rendered together with one band or column per active MIDI channel; one visual entity (the circle).

**Out** (the `idea.md` "Improving" section, each a future effort): per-channel/voice-distinct animation styles, interval/chord/harmony recognition, audio-driven animation (without MIDI), real-time input, h265.

## 3. MIDI ingestion

Library: **`gitlab.com/gomidi/midi/v2`** (`smf` subpackage) — full tempo map via `SMF.TempoChanges()`, tempo-aware tick→seconds via `SMF.TimeAt()`, MIT license, actively maintained. (Research: [#2](https://github.com/yzh44yzh/42galaxies/issues/2).)

- Read `NoteOn` (velocity > 0) and `NoteOff` events with absolute tick positions, note number, velocity, and MIDI channel.
- `NoteOn` with velocity 0 **is** a `NoteOff` (gomidi: `GetNoteEnd` handles natively).
- **Hanging notes** (no `NoteOff` by end of track): `NoteOff` taken at end-of-track.
- **Minimum note duration**: a note shorter than **half a beat** (TPQN/2 ticks) is treated as sustaining for half a beat. Tunable constant.
- Tempo: the full tempo map is honored, including mid-song changes. All beat math uses quarter notes (`ticks / TPQN`).
- SMPTE-timebase files: reject with a clear error (PoC limitation).

## 4. Timeline and sync

- 60 fps; **frame N shows time t = N/60 s** exactly (offline deterministic rendering, never real-time capture). Note events are frame-quantized: max visual timing error ±8.3 ms.
- The video timeline starts with a fixed **lead-in** (default 0.5 s) before the first note event.
- **Video length**: ends when the last circle has fully faded. `--prerender` caps
  the output at 20 seconds (1,200 frames), including the lead-in, without padding
  shorter videos or adding an ending fade. Keep the full scene and all channels
  when placing circles so the preview matches the full render’s opening. Quality,
  seed, animation, and layout are identical. Planned video duration (including in
  `--info` mode) and progress use the capped frame count.

## 5. Circle lifecycle

A circle is born on `NoteOn` and removed when fully transparent:

| Phase | Rule |
| --- | --- |
| Birth | Appears at its **target radius** (not 0), at 80% opacity |
| Sustain | Grows **+50% of target radius per beat** (ticks/TPQN; tempo-independent beat count), linear, unbounded. Tunable constant. |
| `NoteOff` | Default begins fading; moving types wait for the center to reach the far edge if needed. Growth continues at the same rate. |
| Fade | Alpha ramps linearly 0.8 → 0 over **exactly three beats** through the tempo map (`TimeAt(end + 3*TPQN) − TimeAt(end)`); growth continues |

## 6. Visual mapping

- **Color**: pitch class (`note % 12`) → hue wheel, HSV `(pc/12, 0.85, 1.0)`. Octaves share color.
- **Target radius**: linear map of velocity 0–127 → **30–360 px at 2560×1440**, scaled proportionally with frame height and divided by the number of channels containing notes, for every animation type. Tunable range.
- **Channel bands (`default`, `right-motion`)**: channels containing notes occupy equal-height horizontal bands, ordered by MIDI channel number from top to bottom, with no gaps for unused channels. The same channel across tracks shares a band. Bands stay fixed throughout the video, including silence, and have no divider lines or labels. One active channel uses the full frame.
- **Position (`default`)**: uniform random within the note’s channel band with margin ≥ target radius (fully inside the band **at birth**), from a **seeded RNG** (`--seed`, default 1 → reproducible runs). Grown circles may extend into neighboring bands and clip at the frame edges; no band clipping, re-positioning, or radius clamping.
- **Background**: solid `--background` fill (black default, white optional).

### Animation types

One animation type applies to the whole video, selected with
`--animation default|right-motion|top-motion` (default: `default`). Unknown types are rejected.

- **default**: the existing seeded random X/Y placement and stationary centers.
- **right-motion**: every circle starts at `x = 0.95 × frameWidth`, with the same
  seeded random Y placement and radius scaling in channel bands. Large circles
  may initially clip at the right edge. For `b` beats since birth,
  `x = 0.95 × frameWidth − frameWidth × max(b, 0) / 8`. All circles share a speed
  of one screen width per eight beats, honoring the full tempo map. Y stays fixed.
  Movement continues through sustain and fade alongside growth. Sustain ends at
  the later of MIDI NoteOff (including the minimum note duration) and 7.6 beats
  after birth, when the center reaches the left edge. Keep 80% opacity until then,
  followed by the existing three-beat fade through the tempo map. Round the
  minimum sustain up to MIDI ticks, preserving longer notes. Video duration and
  the inverse tempo lookup include the extended tail. Frame clipping and
  painter's order remain the same. No wraparound.

- **top-motion**: active channels occupy equal-width vertical columns ordered by
  channel number from right to left, without gaps for unused channels. Columns
  stay fixed during silence and have no separators or labels. At birth, X is
  seeded random within the column with radius margins; Y is `0.05 × frameHeight`.
  Radius scaling is identical to the other types, including single-channel size.
  For `b` beats since birth, `y = 0.05 × frameHeight + frameHeight × max(b, 0) / 8`;
  X stays fixed. Motion follows the tempo map, including through fade. Sustain
  ends after both NoteOff and center arrival at the bottom (7.6 beats after birth,
  rounded up to MIDI ticks), then the existing three-beat fade runs. Growth can
  cross column boundaries, and circles clip only at frame edges. Video duration
  includes the extended tail. There is no wraparound.

## 7. Compositing

Circles overlap freely and composite with **plain source-over alpha**, later-born circles drawn on top (painter's order). No additive blending, no collision avoidance. Chords are simply several circles born in the same frame.

## 8. Rendering pipeline

- **Offline, deterministic**: per frame, evaluate all active circles at that frame's timestamp and draw.
- **Circle stamps**: antialiased circle masks generated **analytically** (per-pixel signed distance to the rim, ~1.5 px linear coverage ramp). Cache masks keyed by radius quantized to 1 px, with a 64 MiB budget (clear the cache when a new stamp would exceed it, and do not cache oversized stamps); fade is applied via the uniform source color's alpha in `draw.DrawMask`, so one mask serves all colors and fade levels.
  - ⚠️ Do **not** rasterize per-circle cubic paths with `x/image/vector`'s bbox rasterizer: it produced fill artifacts (~9% area loss, position-dependent) in the prototype ([#5](https://github.com/yzh44yzh/42galaxies/issues/5)). The stamp-cache pattern itself is unaffected — only mask *generation* changes.
- **Stack**: Go stdlib `image`, `image/draw` (+ `golang.org/x/image` as needed). Headless, no GPU/window. Frames are independent → sharding across goroutines is allowed but optional. (Research: [#3](https://github.com/yzh44yzh/42galaxies/issues/3) — benchmarked 72 fps single-threaded / 219 fps parallel at 1440p with 200 overlapping circles; a 3-minute track renders in ~2.5 min.)
- **Encoding**: pipe raw RGBA frames to an `ffmpeg` subprocess (no cgo/bindings):

  ```
  ffmpeg -y -f rawvideo -pix_fmt rgba -s 2560x1440 -r 60 -i pipe:0 \
         -c:v libx264 -pix_fmt yuv420p -crf 20 out.mp4
  ```

## 9. Output parameters

h264 video, mp4 container, **optional AAC audio track**, 2560×1440, 60 fps.

Before encoding, print MIDI information to stdout: original file duration (last
MIDI event through the tempo map), planned video duration (including lead-in,
fade, and frame rounding), initial BPM (label the 120 BPM default when implicit),
BPM range for changing tempo, number of actual tempo changes, MIDI format, track
count, ticks per quarter note, count of channels containing notes, note count,
pitch range in MIDI note numbers, declared time signatures, and track names.
`--info` prints this same summary and exits before encoding, without requiring
`-o` or `ffmpeg`. Video duration remains the planned duration for the selected lead-in.
Include one line per channel with notes, pitch range, explicit instrument
metadata where attributable, and chronological program changes (0–127, with GM
names labeled as such). Display channels as 1–16; channel 10 is labeled as the
GM percussion channel. Do not infer instruments when metadata is absent.

During rendering, print `Rendering: N%` to stdout after the MIDI summary,
updating the same line with a carriage return at each changed whole percentage
of frames submitted. Start at 0%, cap at 99% until the encoder exits successfully,
then print 100% and a newline. On failure, end the line without printing 100%.
`--info` does not print progress.

### Optional audio

`--audio path` adds the first audio stream from a file supported by the installed
FFmpeg. MIDI still drives all animation. Encode audio as AAC at 192 kbps; without
this option, output remains silent. `--audio-offset seconds` defaults to zero and
requires `--audio` when nonzero. Reject non-finite offsets and missing audio files.

Align source audio time zero to MIDI time zero, after the configured lead-in:
`audio start on video timeline = lead-in + audio-offset`. Positive offsets delay
sound; negative offsets advance it. Trim any audio preceding video time zero.
The frame-quantized video duration remains authoritative: trim excess audio,
pad short or fully trimmed audio with silence, and never extend the video.
Apply exactly the same offset to previews, trimming audio at the preview limit.
No extra ending fade or playback-speed changes are applied.

Use [FFmpeg audio filters](https://ffmpeg.org/ffmpeg-filters.html): reset timestamps,
trim negative starts, delay positive starts on every channel, pad silence, and
trim to the planned output duration. Map only the generated video and the
selected audio stream. Encoder success still controls the 100% progress report.

The Makefile exposes optional `AUDIO` and `AUDIO_OFFSET` for both `render` and
`prerender`; an empty `AUDIO` preserves silent output.

## 10. Acceptance

- `42galaxies samples/x-mass-song-2023.mid -o out.mp4` renders the sample in sync at full resolution, with active channels in their assigned bands.
- Deterministic: same input + same seed → byte-identical frames.
- Sync: a note's `NoteOn` frame corresponds to its tempo-map timestamp within one frame (±8.3 ms).

## Tunable constants (implementation surface)

Growth rate (0.5/beat), initial opacity (0.8), fade length (3 beats), minimum note duration (½ beat), radius range (30–360 px @1440p), lead-in (0.5 s), seed (1), HSV saturation/value (0.85/1.0), CRF (20).

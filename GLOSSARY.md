# 42galaxies

A CLI tool that generates video animation perfectly in sync with a music track. MIDI drives animation; an optional audio file supplies the soundtrack. Output is an MP4.

## Language

**Circle**:
The single visual entity of the PoC. Born on a note's `NoteOn` at its target radius, grows in sync with the tempo through sustain and fade, fades after its effective sustain ends, and is removed when fully transparent.
_Avoid_: bubble, blob, shape

**Target radius**:
A circle's radius at birth, linearly mapped from the note's velocity (0–127 → ~30–360px at 2560×1440 for one active channel), scaled with frame height and divided by the number of active channels.

**Pitch class**:
Note number mod 12. Determines circle color via a hue wheel, so all octaves of the same pitch share a color.

**Tempo map**:
The full sequence of tempo-change events in a MIDI file, used to convert MIDI ticks to wall-clock seconds. Honored in full, including mid-song tempo changes.

**Frame quantization**:
Snapping note-event timestamps to 60fps frame boundaries, giving at most ±8.3ms of visual timing error.

**Lead-in**:
A fixed span of video time before the first note event.

**Hanging note**:
A note with no `NoteOff` before the end of its track. Its `NoteOff` is taken at that track's end-of-track: it sustains and grows like any long note, then fades. (`NoteOn` with velocity 0 is not a hanging note — it *is* a `NoteOff`, handled at the parsing layer.)

**Fade**:
The transparency ramp a circle undergoes after its effective sustain ends: from 80% opacity to fully transparent over exactly three beats through the tempo map. The circle continues growing during the fade. For `default`, sustain ends at `NoteOff` (subject to the minimum note duration). For `right-motion`, it ends after both `NoteOff` and the center reaching the left edge; for `top-motion`, after both `NoteOff` and center arrival at the bottom.

**Channel band**:
A fixed region assigned to a MIDI channel containing notes. For `default` and `right-motion`, bands are horizontal and follow channel-number order from top to bottom. For `top-motion`, they are equal-width vertical columns ordered from right to left. Circles may grow into neighboring regions.

**Animation type**:
The placement and motion style selected for the whole video. `default` grows circles in place at random positions. `right-motion` starts circles near the right edge and moves them left together as they grow, giving the impression of a camera traveling right. `top-motion` starts circles near the top and moves them downward together.

**Audio offset**:
A constant shift of the audio track relative to MIDI time zero, after the video lead-in. Positive offsets delay audio; negative offsets advance it. Audio before video time zero is trimmed. It does not change playback speed or video duration.

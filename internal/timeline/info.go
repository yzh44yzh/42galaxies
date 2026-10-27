package timeline

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"gitlab.com/gomidi/midi/v2/gm"
	"gitlab.com/gomidi/midi/v2/smf"
)

// Info describes the original MIDI events, before minimum note duration,
// lead-in, or fade is applied.
type Info struct {
	Format, Tracks, TPQN int
	Duration             time.Duration
	Tempo                float64
	MinTempo, MaxTempo   float64
	TempoChanges         int
	DefaultTempo         bool
	Notes                int
	MinKey, MaxKey       uint8
	Channels             []ChannelInfo
	TrackLabels          []string
	TimeSignatures       []string
}

// ChannelInfo counts NoteOn events with positive velocity on one channel.
// Number is the human-readable MIDI channel number (1–16).
type ChannelInfo struct {
	Number         int
	Notes          int
	MinKey, MaxKey uint8
	Instruments    []string
	Programs       []programChange
}

type programChange struct {
	tick    int64
	program uint8
	at      time.Duration
}

func inspect(f *smf.SMF, tpqn int64) Info {
	info := Info{Format: int(f.Format()), Tracks: len(f.Tracks), TPQN: int(tpqn)}
	var channels [16]ChannelInfo
	var maxTick int64

	for i, tr := range f.Tracks {
		var tick int64
		var trackName string
		var instruments []string
		var trackChannels [16]bool
		var prefix uint8
		hasPrefix := false

		for _, e := range tr {
			tick += int64(e.Delta)
			maxTick = max(maxTick, tick)
			msg := smf.Message(e.Message)
			var ch, key, vel, program, num, denom uint8
			var text string

			switch {
			case msg.GetNoteStart(&ch, &key, &vel):
				c := &channels[ch]
				c.Number = int(ch) + 1

				if c.Notes == 0 {
					c.MinKey, c.MaxKey = key, key
				}

				c.MinKey, c.MaxKey = min(c.MinKey, key), max(c.MaxKey, key)
				c.Notes++
				trackChannels[ch] = true

				if info.Notes == 0 {
					info.MinKey, info.MaxKey = key, key
				}

				info.MinKey, info.MaxKey = min(info.MinKey, key),
					max(info.MaxKey, key)
				info.Notes++
			case msg.GetProgramChange(&ch, &program):
				channels[ch].Programs = append(
					channels[ch].Programs,
					programChange{
						tick:    tick,
						program: program,
						at:      midiTime(f, tick),
					},
				)
			case msg.GetMetaTrackName(&text):
				trackName = text
			case msg.GetMetaChannel(&prefix):
				hasPrefix = true
			case msg.GetMetaInstrument(&text), msg.GetMetaProgramName(&text):
				if hasPrefix && prefix < 16 {
					channels[prefix].Instruments = appendUnique(
						channels[prefix].Instruments,
						text,
					)
				} else {
					instruments = appendUnique(instruments, text)
				}
			case msg.GetMetaMeter(&num, &denom):
				info.TimeSignatures = append(
					info.TimeSignatures,
					fmt.Sprintf("%d/%d at %s", num, denom, midiTime(f, tick)),
				)
			}
		}

		// Unscoped track metadata can identify a channel only when the track
		// contains notes on exactly one channel.
		channel, count := 0, 0

		for ch, used := range trackChannels {
			if used {
				channel, count = ch, count+1
			}
		}

		if count == 1 {
			for _, name := range instruments {
				channels[channel].Instruments = appendUnique(
					channels[channel].Instruments,
					name,
				)
			}
		}

		if trackName != "" || len(instruments) > 0 {
			label := fmt.Sprintf("Track %d: %q", i+1, trackName)

			for _, name := range instruments {
				label += fmt.Sprintf("; instrument %q", name)
			}

			info.TrackLabels = append(info.TrackLabels, label)
		}
	}

	info.Duration = midiTime(f, maxTick)
	tempos := f.TempoChanges() // TimeAt above sorts the tempo map.
	info.Tempo = tempos.TempoAt(0)
	info.DefaultTempo = tempos.TempoChangeAt(0) == nil
	info.MinTempo, info.MaxTempo = info.Tempo, info.Tempo
	previous := info.Tempo

	for i, tc := range tempos {
		// Only the last tempo at a given tick takes effect.
		if tc.AbsTicks == 0 || (i+1 < len(tempos) && tempos[i+1].AbsTicks == tc.AbsTicks) {
			continue
		}

		info.MinTempo, info.MaxTempo = min(info.MinTempo, tc.BPM),
			max(info.MaxTempo, tc.BPM)

		if tc.BPM != previous {
			info.TempoChanges++
			previous = tc.BPM
		}
	}

	for _, c := range channels {
		if c.Notes > 0 {
			sort.SliceStable(
				c.Programs,
				func(i, j int) bool {
					return c.Programs[i].tick < c.Programs[j].tick
				},
			)
			info.Channels = append(info.Channels, c)
		}
	}

	return info
}

func midiTime(f *smf.SMF, tick int64) time.Duration {
	return time.Duration(f.TimeAt(tick)) * time.Microsecond
}

func appendUnique(names []string, name string) []string {
	for _, existing := range names {
		if existing == name {
			return names
		}
	}

	return append(names, name)
}

func pitchRange(notes int, low, high uint8) string {
	if notes == 0 {
		return "none"
	}

	return fmt.Sprintf("%d–%d", low, high)
}

// Write prints a readable summary. videoDuration is the frame-quantized output
// duration, supplied by the renderer. Pitch ranges use MIDI note numbers to
// avoid ambiguous octave naming conventions; program numbers are 0–127.
func (info Info) Write(w io.Writer, filename string, videoDuration time.Duration) error {
	var b strings.Builder
	fmt.Fprintf(&b, "MIDI: %s\n", filename)
	fmt.Fprintf(
		&b,
		"MIDI duration: %s\nVideo duration: %s\n",
		info.Duration.Round(time.Millisecond),
		videoDuration.Round(time.Millisecond),
	)
	fmt.Fprintf(&b, "Tempo: %.2f BPM", info.Tempo)

	if info.DefaultTempo {
		b.WriteString(" (default)")
	}

	if info.TempoChanges > 0 {
		fmt.Fprintf(&b, "; range %.2f–%.2f BPM", info.MinTempo, info.MaxTempo)
	}

	fmt.Fprintf(&b, "; %d changes\n", info.TempoChanges)
	fmt.Fprintf(
		&b,
		"Format: %d; tracks: %d; ticks per quarter note: %d\n",
		info.Format,
		info.Tracks,
		info.TPQN,
	)
	fmt.Fprintf(
		&b,
		"Channels with notes: %d; notes: %d; pitch range (MIDI): %s\n",
		len(info.Channels),
		info.Notes,
		pitchRange(info.Notes, info.MinKey, info.MaxKey),
	)

	if len(info.TimeSignatures) == 0 {
		b.WriteString("Time signature: not specified\n")
	} else {
		fmt.Fprintf(&b, "Time signatures: %s\n", strings.Join(info.TimeSignatures, "; "))
	}

	for _, label := range info.TrackLabels {
		fmt.Fprintln(&b, label)
	}

	for _, c := range info.Channels {
		fmt.Fprintf(
			&b,
			"Channel %d: %d notes; pitch range (MIDI): %s",
			c.Number,
			c.Notes,
			pitchRange(c.Notes, c.MinKey, c.MaxKey),
		)

		for _, name := range c.Instruments {
			fmt.Fprintf(&b, "; instrument %q", name)
		}

		if c.Number == 10 {
			b.WriteString("; GM percussion channel")
		}

		previous := -1

		for _, pc := range c.Programs {
			if int(pc.program) == previous {
				continue
			}

			fmt.Fprintf(&b, "; program %d", pc.program)

			if c.Number != 10 {
				fmt.Fprintf(&b, " (GM: %s)", gm.Instr(pc.program))
			}

			fmt.Fprintf(&b, " at %s", pc.at.Round(time.Millisecond))
			previous = int(pc.program)
		}

		if len(c.Instruments) == 0 && len(c.Programs) == 0 && c.Number != 10 {
			b.WriteString("; instrument not specified")
		}

		b.WriteByte('\n')
	}

	_, err := io.WriteString(w, b.String())

	return err
}

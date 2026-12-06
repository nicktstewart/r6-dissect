# Round clock and timers

The replay has no wall clock. Time comes from two timer signals in the game-events channel, read at the ticks
of the blocks that hold them.

Code: `dissect/clock.go`, `dissect/time.go`, `roundClock.at` in `dissect/movement.go`.

## Timer signals

| Signal | Bytes | Value |
| --- | --- | --- |
| whole-second marker | `1F 07 EF C9 04 [u32 seconds]` | the timer shown in game (Y8S1+) |
| precise timer | `22 18 37 46 6C 04 [u32 milliseconds]`, or the same property opening a `23 [u64 timer entity]` record | property `6C463718`: the exact time left |
| old marker | `1E F1 11 AB [u8 n]["m:ss" or "s"]` | before Y8S1, a text timer |

- The precise timer is sent on nearly every tick. It counts down prep, action and the defuser timer, and drops to
  0 at round end. Kill events carry the same property.
- Marker N is sent when the precise timer is just under N + 1 s (219 of 224 markers in one round were within
  0.05 s of N + 1). Interpolating markers as N.0 therefore reads about 1 s low.
- The parser ignores marker values above 600.

## Countdowns

| Phase | Countdown |
| --- | --- |
| prep | 45 → 0 |
| action | 180 → 0 (its first reading rounded up gives the action length) |
| planted | 45 → 0, the defuser timer, starting at the plant tick |

A plant switches to the 45 s defuser timer: the action timer jumps down (for example 64 → 44). A plant
completing as the action timer reads 44 shows no jump, so the plant tick from the [defuser](defuser.md) also
splits the clock. When a round ends early the timer drops straight to 0.

## Building the clock

The parser takes one precise reading per tick (the lowest) and splits them into countdowns where the timer jumps
up, jumps down by more than 3 s, or at the plant tick. The countdown starting highest is action, the one before it
prep, the one after it planted. Times are interpolated between readings; the whole-second markers are a fallback.

| Output | Meaning |
| --- | --- |
| `phase` | `prep`, `action` or `planted` |
| `clock` | seconds left on the timer shown in game; never below 0 |
| `time` | seconds since the action began (negative in prep); never decreases within a round |

`time` in the planted phase is the action time before the plant + 45 − defuser timer.

### Edge cases

- **Variable tick rate.** The rate can change within a phase (one round ticked 44.6 per second for 137 s of action,
  then 29.4). Dividing ticks by one median rate put a third of deaths more than 3 s off; interpolate the timer.
- **Stray markers.** A lone `0` marker sits near the start of the file. A marker in the header region can get a
  wrong tick; the longest run of increasing ticks is kept.
- **Stray readings.** A stray precise reading (often 44.836 s at tick 1536) can split a countdown in two. A
  countdown that picks up again at or just below its last reading (no more than gap / 20 ticks per second + 0.5 s
  lower), with no plant in between, continues the one before.
- **Between countdowns** (prep's last reading to action's first, 1–60 ticks) `time` runs linearly from one to the
  other.
- **After a countdown ends** (time out, the defuser timer at 0, the round's end) `clock` reads 0 while `time` keeps
  running by ticks.
- No timer reading repeats for more than 10 ticks in any countdown (1,133 rounds checked).
- **No timer at all.** Solo custom games write no timer markers (Y11S4). Without this fallback every `time` was 0,
  so the viewer showed a round's destruction all at 0:00. `phase` is empty, `clock` 0, and `time` the
  recording's own seconds since its first frame, from the frame time table (`Reader.TickSeconds`,
  [overview](overview.md)). A custom-game VOD lined up with its replays this way to the frame.

### Plants that complete after 0:00

A plant takes 7 s. One started with less than 7 s on the action timer keeps running after the timer reaches 0:00:

- The precise timer's readings stop at about 0.03 s; its 0 readings are not kept.
- The round goes on, and the defuser timer starts at 45 s on the tick the plant completes, up to 7 s later.
- The broadcast shows 0.00 in that window.

The parser keeps `phase` = `action` and `clock` = 0 until the plant tick, and runs `time` on by ticks. The tick
rate across the window comes from the plant's own progress (its seconds left count down in real time), else the
mean timer rate over the 60 readings on each side. The planted phase starts at the plant tick's real time. With
this rule, crossing plants last 6.95–7.0 s like the others, and defuser readouts matched tournament broadcasts to
within 0.1 s on five rounds.

About 6.5 % of completed plants in the pro corpus cross 0:00.

## Kill feed times

A kill's `timeInSeconds` is the whole second of the precise timer at the death tick (a kill at 145.29 s reads
145). After a plant it is the defuser timer. Kills in the after-0:00 window read 0.

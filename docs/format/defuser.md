# Defuser

The replay names who plants and who disables the defuser, and who carries it. Both come from replicated objects:
interaction objects in the game-events channel, and the defuser item's own entity updates.

Code: `dissect/defuser_events.go`, `dissect/defuse.go`.

## Interaction objects

Every player has a slot object that names the player and points at the player's interaction object
([Players](players.md#slot-objects-in-the-game-events-channel)). Records use the object encoding on
[File layout](overview.md#replicated-objects-in-the-game-events-channel).

| Record | Property | Value |
| --- | --- | --- |
| `23 [slot]` (through Y11S3) | `C845D4EE` (8) | header player ID |
| `1B [slot]` (Y11S4) | `CE91504C` (12 bytes), then `22` and `C845D4EE` | the Y11S4 slot record opens with this property; the player ID follows |
| `23 [slot]` | `D09B508A` (36) | profile UUID |
| `1B [slot]` | `CA8DC027` | `[u64 interaction object]`; reassigned at prep and at action start |
| `23 [interaction]` | `E9068CE5` (4) | kind: 0 plant, 1 disable, 2 idle |
| `23 [interaction]` | `EB7FA3E9` (4) | progress, f32 1 → 0 |
| `23 [interaction]` | `D958C8A9` (n) | seconds left as text (`"6.980"`; empty when idle) |
| `23 [interaction]` | `484CB451` (8) | a defuser handle (`0x65000000_000493xx`): set on the actor's object when an attempt starts, and on every defender's object the moment a plant completes |

In file order: `E5 8C 06 E9` (kind), `A9 C8 58 D9` (seconds left), `51 B4 4C 48` (handle), `27 C0 8D CA`
(interaction link).

### Reading an attempt

The progress runs only on the acting player's own object, so slot → interaction object → player ID names the
planter or disabler exactly.

1. An attempt starts with the kind set to 0 (plant) or 1 (disable).
2. It ends with kind 2 (that record still carries the last value) or a cleared value.

**Completion.**

- A plant completed when the defuser handle is set on the defenders' objects at its end. The last value is not
  enough: a planter killed with 0.051 s left gets no handle and the round goes on.
- A team without players (a solo custom game, seen in Y11S4) never receives the handle, and no completion row
  is written to the kill feed. There a plant is completed when its time left falls below 0.1 s.
- A disable completed when it reached 0, or got below 0.1 s and either was never released or is the round's last
  attempt. A completed disable ends the round: its last frame can read 0.001 before the idle record, and some
  recordings stop before the `"0.000"` frame.

**Pitfalls.**

- Half the progress values are the record's first property, without the `22` prefix. A scan for
  `22 A9 C8 58 D9` alone misses them, including most `"0.000"` frames.
- Idle records can repeat the last value of a finished attempt, and a lone `"0.000"` can follow a plant's idle
  record by a few ticks. Neither is an attempt.
- If two players' slots name the same interaction object, the link is not usable.

Validated on 3,213 attempts in 2,185 pro rounds: every attempt named, every actor on the acting side, every
planter equal to the defuser's carrier when the plant began.

## Carrier

The defuser item is asset `9933C177`: the spawn that ever reaches the world. The round's other defuser-asset
spawns stay at (0, 0, −100). It names its carrier in its own entity updates:

| Flags | Meaning |
| --- | --- |
| `0x0260` with `02 [u64 player ID]` | assigned at the start of the round |
| `0x05E0` with `02 [u64 player ID]` | picked up |
| `0x17A0`, then falling `0x0180` updates | dropped; the world position ends the carry |
| `0x03C0` (Y11S3) | placed when a plant starts |
| `0x05A0` at (0, 0, 0) | picked up again, without an ID (the field is sent only when it changes) |
| `0x0380` at (0, 0, −100) | picked up again after an interrupted plant, without an ID |

The same pick-up update right after the last carrier's death clears the defuser at the round's end and is not a
pick-up.

Export: `defuserCarriers: [{player, from, to, ended, at, rest}]`, with `ended` one of `dropped`, `planted`,
`plant interrupted` (the defuser then lies placed; replanting it needs no pick-up) and `rest` where a dropped
defuser came to rest.

## Plants and disables in the match feedback

With interaction objects, the match feedback's plant and disable entries are rebuilt from the attempts: one
start per attempt, one completion per completed attempt. They are placed among the kills by their position in
the replay, because feed times restart at the plant and time alone misorders them.

## Older replays

Replays without interaction objects (none in the Y11S2+ pro pool) fall back to the marker reader:

- `22 A9 C8 58 D9 [u8 n][seconds left as text]` is read wherever it appears.
- A value more than 2 s above the previous one, before a plant, is a new plant attempt.
- The actor is inferred from feed names, alive players and nearby references, with the nearest player of the
  acting side as the last resort (`playerBy: "nearest"`).

That inference named the wrong player for about 1 in 8 plants on the pro corpus and could invent disable
completions; it is only used when interaction objects are missing.

The round's result also corrects the feed. In Y11S2+, a round the attackers won (from the score increase) drops
any disable completion: an interrupted disable can emit a zero timer at round end.

# Timeline channel

The timeline channel is the game's own log of the round: kills, team kills, suicides, downs, revives, the start of
the action phase and plants, each with its tick and the players as player IDs. It names the downer of every down,
including downs that end in a revive, which no other signal does. Y11S2+; the Y9S2 and Y11S1 layouts are read
without the gaps it fills.

Code: `dissect/timeline.go` (decoders, `readTimeline`), `dissect/timeline_fill.go` (gaps it fills).

## Channel

`TimelineChannel` (CRC32 `832DE4EE`), read through the channel framing ([File layout](overview.md)). Each entry
holds a list of events, and later entries repeat the earlier ones (an entry is the log so far), so do not count
events per entry: merge all entries and keep each distinct event once. A body with several blocks (long rounds,
Team Deathmatch) repeats an entry at the block boundary as well. The order of events within an entry is their
order in time.

Players are 20-byte seats:

```
seat: [u64 player ID][u64 image][u32 side]
```

The player ID is the header's `playerid` ([Players](players.md)). An ID of `FFFFFFFFFFFFFFFF` is no player (a down
without a downer, seen twice). `image` and `side` are not used by the parser.

## Layout per season

All integers little-endian. Each layout must read an entry exactly; the parser tries Y11S3+, then Y11S2, and
before Y11S2 builds Y11S1. Before Y11S1 builds it tries Y9S2 first. The channel is read from Y9S2 (code 8303162)
on.

### Y11S3 and Y11S4

```
[u32 n] then n events [u8 kind][u32 tick] + body
```

| Kind | Event | Body |
| --- | --- | --- |
| 1 | kill | `[u64 weapon][u64 source][seat killer][seat victim][u8 headshot]` |
| 2 | team kill | the same |
| 3 | suicide | `[u64 weapon][u64 source][seat victim]` |
| 5 | down | `[u64 source][seat downer][seat victim]` |
| 7 | revive | `[u64 source][seat reviver][seat revived]` |
| 9 | phase | `[u32 phase]` |
| 10 | defuser | `[seat player][u8 action]` |

- `weapon` is the kill feed's weapon hash ([Loadouts](loadouts.md#weapon-names)). `source` looks like an entity ID
  (`F0xxxxxx`); it is not used.
- Phase 3 is the start of the action phase, the only value seen (one per round, 0–0.32 s after the round clock's
  action start). Prep, the plant and the round's end have no phase event.
- Defuser action 1 is a plant starting and 2 a plant completing. Action 7 was seen once (an unranked round with no
  plant). Disables have no event.
- A down by the victim's own gadget names the victim as downer; the suicide that follows has no killer.

### Y11S2

Up to five u32-counted lists in a row:

```
[u32 n] kills   n × [u32 tick][u32 kind][seat killer][seat victim][u64 weapon][u64 source][u8 headshot]   65 B; kind 3 a team kill
[u32 n] downs   n × [u32 tick][seat downer][seat victim][u64 source]                                     52 B
[u32 n] revives n × [u32 tick][seat reviver][seat revived][u64 source]                                   52 B
[u32 n] phases  n × [u32 tick][u32 phase]                                                                8 B
[u32 n] defuser n × [u32 tick][u32 action][u64 source][seat player]                                      36 B
```

The defuser list was found here: the Y11S2 builds 9769907 and 9820472 have it (the reference implementation's
layout ends after the phases). An early entry is five zero counts. Suicides have no list. The reference implementation since
found it too (SorrowXXX/r6-rec-reverse PR #20: every payload of two rounds of build 9838928 has the fifth list);
the parser still reads an entry that ends after the phases.

### Y11S1

```
[u32 n] then n × [u32 tick][u32 kind][u64 source][u64 killer ID][u64 victim ID][16 bytes][u64 weapon][u8 headshot]
```

57 bytes per record, or 41 without the 16 bytes. Kills only. From the reference implementation; no local Y11S1
replay was available to check it.

### Y9S2

```
[u32 0]
[u32 n] kills   n × [u32 tick][u32 kind][u64 killer ref][u32 side][u8 ordinal]   21 B
[u32 n] phases  n × [u32 tick][u32 phase]                                        8 B
```

Measured on code 8365666 by nezumi0627 ([SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse)
PR #20, MIT): 25 of 25 kills match a death in the HUD's life state 0–7 ticks later. The killer ref is a per-round
entity reference, not a player ID, and there is no victim or weapon, so `kill` events carry only the tick. Kind
is always 1, side 3 or 4, and ordinal counts the killer's kills in the round. Phases: 1 the round's start, 2 the
action phase's start, 3 the round's end (`roundPhase` is the raw value, so 3 does not mean what it means from
Y11S2 on). A non-zero first word would head a list of unknown size and is rejected. Not checked on local
replays. The Y11S1 layout comes back by Y10S3 (9319182).

## JSON: `timeline`

One element per event, sorted by tick:

| Field | Meaning |
| --- | --- |
| `type` | `kill`, `teamKill`, `suicide`, `down`, `revive`, `phase` or `defuser` |
| `tick` | the event's own tick (not the entry's) |
| `seconds` | the [frame time table](overview.md#frame-time-table)'s time at the tick |
| `phase`, `clock`, `time` | the round clock at the tick ([Round clock](clock.md)) |
| `actor`, `target` | usernames: killer / downer / reviver / plant player, and victim / revived player |
| `actorID`, `targetID` | a player ID that is not in the header (none seen) |
| `weapon`, `weaponName`, `headshot` | kills, team kills and suicides |
| `roundPhase`, `action` | the raw phase and defuser action |

## Gaps it fills

- **Downs without a downer.** Health downs that end in a revive, with the round, or whose scoreboard credit was
  not found take the timeline's downer: `downedBy` with `downedByFrom: "timeline"`. A down by the victim's own
  gadget gets the victim as downer; it is not credited as a kill. Filled downs that end finished then give the feed
  row its `creditedTo` like scoreboard credits do.
- **Feed rows without a killer.** A `Death` row whose death the timeline gives a killer becomes a `Kill` with
  `from: "timeline"`. On the local rounds every such row was a suicide, which stays a `Death`.
- **Team Deathmatch.** The kill feed recycles its rows over the 10-minute round, so "a kill is the first appearance
  of a row" finds only a few kills. For `matchType` Team Deathmatch the kill and death rows of `matchFeedback` are
  the timeline's kills (`Kill`) and suicides (`Death`), with `from: "timeline"`. `deaths` then holds every death,
  one per timeline kill, team kill or suicide ([Kill feed](kill-feed.md#team-deathmatch)); health and movement
  follow every life ([Health](health.md#respawns-team-deathmatch), [Lives](entities.md#lives-team-deathmatch)).

## Validation

On 139 local rounds with a timeline (99 Y11S4, 25 Y11S3, 15 Y11S2; ranked, unranked, quick match, custom and
tournament rounds):

| Check | Result |
| --- | --- |
| kills and team kills against the kill feed (outside Team Deathmatch) | 899 / 899 with the same victim, killer, headshot, weapon and team kill flag; none extra on either side |
| tick | the timeline's tick is 0–11 ticks before the feed row's for 99 % of kills (at most 31), the same tick for 22 % |
| feed rows without killer | 6 / 6 are timeline suicides |
| Team Deathmatch (one round, 153 kills) | per-player kills and deaths equal the scoreboard's change for all 10 players |
| downs against [health](health.md) downs | 256 of 258 timeline downs match a health down within 300 ticks; the other 2 died 5 ticks after the down and have no health down |
| health downs without a timeline down | 20 of 276: 19 are a downed state for 2–9 ticks right before the death (a kill, not a down), 1 a self-revive |
| downer against the scoreboard's credit | 217 / 219; in the other 2 the timeline has no downer or the victim themselves, and the scoreboard credits the finisher |
| revives | 20 / 20 health downs that end revived have a timeline revive at the revive tick |
| defuser action 1 against `defuserActions` plant starts | 56 / 56, same player, within 9 ticks |
| defuser action 2 against completed plants | 25 / 25, within 6 ticks of the plant's last progress frame |

## Credit

The layouts were found by Zaesho in an open pull request to
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT; `format/channels.go`:
`DecodeTimelineY11S1`, `DecodeTimelineY11S2`, `DecodeTimelineY11S3`). r6-dissect reimplements them; the Y11S2 defuser
list, the no-player ID, the action and phase meanings and the checks above are from this parser's work.

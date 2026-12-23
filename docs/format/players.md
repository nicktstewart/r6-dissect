# Players and teams

A player appears in four places: the header's player block ([Header](header.md#player-keys)), a player record
in the body (username, operator, spawn), player-list entries that link the player to the character entity they
control, and replicated objects in the game-events channel (slot, scoreboard and health objects).

Code: `dissect/player.go`, `dissect/bodies.go`, `dissect/header.go` (`resolveTeamRoles`),
`dissect/defuser_events.go` (`slotOfPlayerProp`).

## Player records

A player record is found by the pattern `22 07 94 9B DC` (property `DC9B9407`, the name), followed by the
username as `[u8 n][n bytes]`. The parser then reads forward:

| Step | Pattern | What follows | Versions |
| --- | --- | --- | --- |
| operator | seek `40 F2 15 04`, skip 8 bytes | `[u8 flag]`, then `[u8][u64 operator]` and a `22` byte | Y7S4+; a flag of `9D` marks a repeat of the pattern, not a player |
| operator (old) | seek `22 A9 26 0B E4` | `[u8][u64 operator]` | before Y7S4 |
| dissect ID | seek `33 D8 3D 4F 23` | 4 bytes, the record's internal player ID | Y11S2_1+ also accept `8C 61 1A 75 23`; Y7S2 and earlier use `E6 F9 7D 86` |
| spawn | seek `AF 98 99 CA` | `[u8 n][spawn name]` | an attacker's chosen spawn; an empty name is valid only when the byte 10 bytes later is `1B` |
| UI ID | seek `38 DF EE 88`, skip 13 | `[u8][u64]` | Y9S3+; used to match operator swaps |
| profile ID | seek `8A 50 9B D0` | `[u8 n][profile ID]` | when the header has a recording profile ID |
| player ID | `EE D4 45 C8 08 [u64]` | the header's `playerid` | Y11S2+; searched within 4 KB, before the next record |

Notes:

- An operator of 0 is an empty slot, and a byte other than `22` after the operator is not a player.
- Records come in team order: the first five are team 0, the rest team 1.
- In Y11S2+ records the field right after the profile ID is `22 C7 A4 35 5B 04 [u32 0]`, not an ID. Reading it as
  an 8-byte ID gave every player of a header-less team the same bogus ID; the ID is the later `C845D4EE`
  property.
- Players are matched to header players by username, or by dissect ID (Y8S2+). A record whose username is not
  in the header adds a player.
- A defender's spawn is the site name, not a spawn point.

### Operator swaps

An attacker who changes operator in prep produces `22 A9 26 0B E4 [u8][u64 operator]`:

- Y9S3+: skip 402 bytes, then `[u8][u64 UI ID]` names the player.
- Before Y9S3: skip 5 bytes, then 4 bytes, the dissect ID.

## Team roles

Every competitive operator belongs to one side, so the parser votes with all players' operators: an attacker
on team 0 or a defender on team 1 votes "team 0 attacks", the reverse votes for team 1. Recruit and unknown
operators abstain. The header's `alliance` (3 attack, 4 defense) decides only when no operator votes.
Teams swap sides between rounds, never within one, so roles are per round.

Checked on 433 sampled pro rounds: the roles agree with every player's operator, with `alliance` wherever it is
recorded, with spawn positions and with the defuser planter.

## Player lists: which entity a player controls

Before the entity channel, the body holds player lists: chains of entries, one per player per update.

```
[u64 player ID][u8 type][u8 mask][header rest][fields selected by mask]
```

The header rest is `FF`, or `[u8 slot][u8][FF]` when the type has both `0x08` and `0x10` set (`0x39`, `0xF9`).
Type bit `0x01` is set when the character slot holds a body (`0x21`, `0x39`, `0x61`, `0xE1`, `0xF9`) and clear
when it is emptied (`0x20` / `0x22` with entity 0, at death).

### Through Y11S3

Mask fields, in this order:

| Bit | Field |
| --- | --- |
| `0x01` | `[u8][u64 entity]` drone slot; one more u8 before the entity when the type has `0x80` |
| `0x10` | 8 bytes, not decoded |
| `0x04` | `[u64 entity]` character slot: the body the player controls; 0 = cleared |
| `0x20` | after the character slot, not decoded |

Bits `0x02`, `0x08`, `0x40` and `0x80` were never seen with a character slot. Common forms:

| Bytes after the player ID | Meaning |
| --- | --- |
| `21 04 FF [character]` | character |
| `39 14 0N 01 FF [8 bytes][character]` | defender's character with the 8-byte field |
| `61 05 FF [u8][drone][character]` | attacker's prep drone and body in one update at the end of prep |
| `61 15 FF [u8][drone][8 bytes][character]` | the same with the 8-byte field |
| `F9 01 00 01 FF [u8][u8][drone]` | prep drone |
| `E1 01 FF ...` | a drone deployed later |

### Y11S4

Y11S4 renumbered the mask. `0x01` is now the character slot and `0x04` the undecoded 8 bytes, which come before
it:

| Bit | Field |
| --- | --- |
| `0x04` | `[f32 yaw][f32 pitch]` view angles through a camera or drone ([Actions](actions.md#which-camera-or-drone)) |
| `0x01` | `[u64 entity]` character slot |

| Bytes after the player ID | Meaning |
| --- | --- |
| `21 01 FF [character]` | character |
| `39 01 0N 0x FF [character]` | character |
| `39 05 0N 0x FF [8 bytes][character]` | character with the 8-byte field |
| `61 00 ...`, `60 00 ...`, `79 00 0N 00 FF [entity]` | mask `0x00`: an entity right after the header, never the player's character (drones) |

The recording player's entries start `01 01 [character]` with no header; the parser finds that body through the
fallback below. With the Y11S4 layout, 9 of 10 players link by slot.

In Team Deathmatch the parser reads the recording player's entries too, as `[u8 type][01][u64 entity]` (`07 01
[body]` at a respawn, `02 01` or `03 01` and eight zero bytes at a death), or `[type][01][3 bytes][u64 entity]`
when the type has `0x08` and `0x10` set (`39 01 00 01 01 [body]` in the opening snapshot). On the three local
rounds they give every life of the recording player, like the other players' slots. Other modes keep the
fallback.

The parser reads the layout of the replay's version first (Y11S4 from code 10050079). Only when that leaves a
header player without a body does it try the other layout, and it keeps that one only if it links more players.

### Rules and edge cases

- The character slot is the player's body. Over all 5,404 pro rounds checked, no slot body belongs to two
  players and every tracked body is the slot body.
- Players without a decoded slot fall back to a heuristic: the entity after the player's ID with the most
  character position updates, skipping bodies listed for others and entities spawned as another class.
- **Skopos** is never her own body. Her character slot names one of her two shells (kind 482, asset
  `2472B3A5`) and switches between them as she does (for example tick 1 shell A, 259 shell B, 5848 shell A,
  10848 cleared at her death). Shell updates carry the drone bit `0x40`.
- **Team Deathmatch respawns.** Each respawn spawns a new body. The slot is cleared 0–10 ticks after each death
  (the [timeline](timeline.md) kill) and names the new body at the respawn, usually 2–4 s later (81 ticks at the
  shortest). Every slot body of a player is a separate life; see [Lives](entities.md#lives-team-deathmatch).
- A listed body with no position update (an attacker who had not moved when the recording ended) has only its
  spawn position.
- After a kill the body keeps updating for 2–12 s (ragdoll), so the last update is not the death. Use the death
  tick from the [kill feed](kill-feed.md#death-tick).
- Ruled out: the u64 directly before a `0x1FFC` full-state record is often a player ID, but it belongs to the
  previous record. The `0x39` slot byte is not the player's index in the header team.

Files where a player has no body: recordings that end during prep (attackers have no body yet), attackers who
never spawned, and files with no entity stream (one file decompresses to 344 bytes).

## Slot objects in the game-events channel

Every player also has a slot object in the game-events channel. It names the player and points at the player's
interaction object, which the defuser uses ([Defuser](defuser.md)).

| Version | Record that names the player |
| --- | --- |
| through Y11S3 | `23 [u64 slot] EE D4 45 C8 08 [u64 player ID]` (the player ID is the first property) |
| Y11S4 | `1B [u64 slot] 4C 50 91 CE [12 bytes] 22 EE D4 45 C8 08 [u64 player ID]` |

In Y11S4 the slot record opens with property `CE91504C` (12 bytes), then `22` and the player ID. Some Y11S4
records put other 16-byte properties (`[hash][12 bytes]` and a separator byte) between the slot and
`CE91504C`; `5C23374C` is one seen in a flex match. The parser looks back up to 40 bytes from the player ID for
the prefix property, then back from there in 17-byte steps for a `1B` or `23` record whose u64 is an entity ID.

The slot also carries `D09B508A` (36 bytes: the profile UUID).

## Substitutes

When a player leaves a match and another player takes the slot, later rounds list both under one player ID:
the player who left in the header, the substitute added from the body's player records (so last). Seen in 5
local Y11S4 ranked rounds of 2 matches. In every one:

- the substitute has the scoreboard row, the body link (player lists, so the movement track), the loadout
  and the timeline's kills and deaths;
- the player who left has none of them, but the kill feed still prints their name for the substitute's
  kills and deaths.

The parser marks the player who left with `replacedBy` (the substitute's username), skips them wherever it
matches by player ID, and moves the kill feed rows that name them to the substitute (`dissect/substitutes.go`). It
does so only when exactly two players of one team share an ID: Y8S2 replays give several players, often a whole
team, the same ID, which is not a substitution.
On those rounds the feed's kills then match the scoreboard and the timeline for every player.

A player who leaves without a substitute keeps their own ID; they have no track or loadout from the round
they left in.

## Bodies before Y10S4

Builds before Y10S4 have no controller channel, so nothing assigns character slots. The first full update of a
character (1,000 bytes or more; a drone's 220 bytes end the same way) ends with its player:

```
[u8 seat 0-4][u8 team index][u32 role: 3 attack, 4 defence][u64 player ID] (0 to 8 bytes)
07 [u8 seat][u8 team index][u64 player ID]          without the role
```

Checked on Y11S3 rounds, where character slots exist: every body named both ways has the same player. Until 2026-12 the
parser guessed from player lists here and named 2 to 5 bodies per round, some of them wrongly.

In Y8S1 to Y9S1 (nine rounds) the full states end differently, but still name their player near the start: at byte 167
of an attacker's first state (about 1,700 to 2,000 bytes), and at byte 12 to 85 of a defender's second (2,300 to 2,800
bytes; the first, about 1,300, has no ID). An entity whose first state is over 1,000 bytes is a body; a drone's is 233
to 245.

The view in Y8S1 and Y8S2 is sent once per update, right before a fixed run of bytes:

```
02 00 [view quaternion: f32 x, y, z, w] 01 FF C4 03 42 3C 0F 1A
```

**Player IDs.** When the header lacks a team, its players come from their player records. From Y8S2 to Y11S4 the field
after the profile ID there is empty (`[04][u32 0]`) and the ID is the `[EE D4 45 C8][08][u64]` field after it. Until
2026-12 builds before Y11S2 read the empty field, so those players shared one wrong ID and most had no track.

# Kill feed, deaths and scoreboard

Three signals describe a death: the kill feed row, the scoreboard's death total, and the team status flip. This
page covers all three and how the parser picks the death tick.

Code: `dissect/deaths.go`, `dissect/scoreboard_rows.go`, `dissect/kill_credit.go`, `dissect/feedback.go`
(before Y11S2), `dissect/scoreboard.go` (legacy scoreboard).

## Kill feed rows (Y11S2+)

A feed row is a replicated object in the game-events channel:

```
23 [u64 row entity] 59 34 E5 8B 04 [u32] then properties until a byte other than 22 / 26
22 [u32 hash][u8 n][n bytes]              value: u8, u32, u64, or a string of n bytes
26 [u32 hash][u32 index][u8 n][n bytes]   list element
```

| Hash | Value |
| --- | --- |
| `BA3C13D9` | killer username (empty: a death without killer, or an unnamed killer) |
| `700F19AC` | victim username (empty for an unnamed victim) |
| `70DE98C1` | killer's side as the recording player sees it: 1 the recording player's team, 2 the other team, 0 when there is no killer |
| `507B2E78` | victim's side, the same way; equal to the killer's: team kill |
| `4EA45BC3` | u8 headshot (1 = headshot) |
| `65DD6CF8` | u64 weapon or gadget hash ([Loadouts](loadouts.md#weapon-names)) |
| `B616D882` / `D79D9D41` | killer / victim operator icon: the header's `roleimage` (checked on one round) |
| `37BF3E90`, `0B64ADA5`, `5BC4BC84`, `8F0292B5`, `41B24805`, `7F29E296` (f32 5.0), … | display state; `5BC4`, `8F02`, `41B2` change when the row is re-sent |

- A row is sent again whenever its display fields change, so **a kill is the first appearance of a row entity**
  with a victim. The record's tick block gives the exact tick.
- Weapon hashes are per gun, not per operator (`516BCD48` is used by Smoke, Mute and Solis). They are the item
  hashes of the players' loadouts.
- Team kills are rows with equal team values; keep them.
- In Team Deathmatch the row entities are reused over the round, so first appearances find only a few kills; the
  parser takes that mode's kills from the [timeline channel](timeline.md), which also gives the killer of a row
  without one when there is one (on local rounds those rows were all suicides).
- The team values are sides relative to the recording player, not team indexes: on 80 kills of 11 local Y11S4
  rounds, the killer's value was 1 for all 51 killers on the recording player's team and 2 for all 29 on the
  other team, while "team index + 1" fit only 44. Pro rounds recorded by an observer were not checked.

### Unnamed players

Some Y11S3 and Y11S4 players have an empty `playername` in the header (in Y11S4, a substitute who joined a
ranked match mid-way, unnamed in every round after). Their player record, its later name fields, their
feed rows and the "has found the bombs" messages carry the empty string too. No other string in the header, the
gap before the first zstd frame or the decompressed body names them.

In their feed rows the empty side still has its team, while a death without killer has killer team 0. So a row
with an empty name and a non-zero team is the unnamed player's kill or death. The parser records it under the
username `""`; two unnamed players in one round would share that key.

### Before Y11S2

The same marker `59 34 E5 8B 04` starts the old message format (`readMatchFeedback`):

| Versions | Skip after the marker |
| --- | --- |
| Y9S1Update3+ | 38 bytes |
| Y9S1 to before Y9S1Update3 | 9 bytes, a byte that must be `04`, then 24 bytes |
| before Y9S1 | 1 byte, then seek `00 00 00 22 E3 09 00 79` |

Then `[u8 size]`:

- **size 0, kill.** Expect `22 D9 13 3C BA` (`BA3C13D9`), then `[u8 n][killer]`, 15 bytes not decoded,
  `[u8 n][victim]`, 56 bytes, `[u8 headshot]`. An empty killer with a victim is a death without killer.
- **size > 0, message** (before Y9S1 only): `size` bytes of text. "bombs" or "objective" is the objective being
  located, "BattlEye" a BattlEye message, "left" a player leaving.

Time comes from the last whole-second marker before the message, so the round-ending kill often read 0. The old
reader also never set headshots for Y11S2+ and dropped team kills; the Y11S2+ reader above replaces it.

## Team status

A small channel of per-player status entries:

```
[u32 tick][u32 size][u32 0] [u8 count] count × ([u64 player ID][u8 status][u8 flags][u8 FF][extra])
```

| Status | Meaning |
| --- | --- |
| `21` | alive (bit 0) |
| `20` | dead |
| `22` | at the death, with flag `04` on the death entry |

- Status bits `40` / `80` add fields after `FF` (`[u8][u64 entity]`, 8 more bytes with flag `10`), so find entries
  by player ID rather than by fixed stride.
- Flag `20` (`21 20`) shows on living players and is not a down state.
- The flip lags the death: median 0.38 s, p95 2.0 s. It is missing for about 10 % of deaths, mostly the round's
  last.

## Scoreboard rows (Y11S2+)

Each player object has a stat row:

```
1B [u64 player object] EB 21 9B 38 [u64 stat row]                 link; the totals before the round follow it
1B [u64 player object] 27 C0 8D CA ... 22 07 94 9B DC [n][name]    within 256 bytes: the player's name
23 [u64 stat row] [u32 hash][u8 4][i32] (22 [u32 hash][u8 4][i32])*
```

| Hash | Match total |
| --- | --- |
| `9DB1D21C` | kills |
| `725D9CCD` | deaths |
| `9E7F734D` | assists |
| `D2D4A331` | plants |
| `804FDAEC` | score (signed: team kills make it negative) |
| `F4F41083` | always 0 in pro rounds |

- Values are **match totals**. The round's change is end minus start.
- The totals before the round sit right after the link record. `tickBefore` gives meaningless ticks there; do
  not sort them by tick.
- The death total rises on the death tick, and the kill total rises on the same tick for the credited player.
- The player object is the one that also links [loadouts](loadouts.md) and [health](health.md). It carries
  `CA8DC027`, the same property the [defuser](defuser.md) slot uses to point at the interaction object; whether
  they are the same object has not been checked.

**Score events** (`scoreTicks`, [tick, change]): +100 a kill (+20 headshot), +75 an assist (the finisher of
someone else's downed player gets it on the death tick), +10 / +5 / +2 utility and spotting events, round-end
bonuses. A down scores nothing when it happens.

**Who gets the kill.** The scoreboard credits the player who downed the victim and gives the finisher an assist;
the feed names the finisher. When the last standing member of a team dies, its downed players die on the same
tick, and the feed credits whoever downed them, with that player's weapon, even when that player is dead.

### Legacy scoreboard markers

Before the row decoding, the scoreboard was read from cells found by marker, `[marker][04][u32 value]`, and
attributed to players from nearby references:

| Marker | Value |
| --- | --- |
| `EC DA 4F 80` | score |
| `1C D2 B1 9D` | kills |
| `4D 73 7F 9E` | assists |

This attribution was wrong for about 6 % of scores and 20 % of assists on Y11S2+ rounds. It remains for older
replays.

## Death tick

- The death tick is the feed row's tick, or the scoreboard death's tick when that is earlier by at most 3 s. The
  feed row comes 0–1 tick after the scoreboard for about 90 % of deaths and up to 3 s later when several rows queue.
- A few deaths have no feed row with a readable tick (rows at the end of the file); they take the scoreboard
  tick.
- After death the body keeps sending updates (median 3.0 s, p95 9 s) and drifts (median 0.9 m), so neither the
  body stopping nor freezing marks the death. The camera block does freeze at the death tick.

Validated on 2,870 deaths in 420 rounds over 8 leagues: every death has a feed row, 2,869 a scoreboard death,
and scoreboard round deaths equal feed deaths for every player.

With movement, Y11S3 and Y11S4 deaths also carry the killing hit from the dead character's animation table:
`hitDamage`, `hitSide`, `hitZone` and `hitHead` ([Posture](entities.md#posture)).

### Team Deathmatch

Outside Team Deathmatch `deaths` holds one death per player. In Team Deathmatch it holds every death of the round,
one entry per [timeline](timeline.md) kill, team kill or suicide, in tick order:

- `timelineTick` is the timeline event's tick; `scoreboardTick` the nearest unused rise of the victim's scoreboard
  death total within 300 ticks. `tick` is the earlier of the two, as above (the timeline's in practice: the
  scoreboard follows 0–29 ticks later, median 4); `source` is `timeline` or `timeline+scoreboard`.
- `killer` is the timeline's killer (empty for a suicide); `life` counts the victim's deaths from 1, so death `n`
  ends life `n` of the player's [movement track](entities.md#lives-team-deathmatch).
- `feedTick` and `statusTick` are not set: the feed rows are recycled and the team status gives one death only.
- With movement each death takes the killing hit from the dead table of the body of the life it ended.

On three local rounds (413 deaths) every death got a killing hit, and 393 a scoreboard tick. Of the other 20, 18
belong to a player who left during the round and the player who joined in their place: the leaver's scoreboard row
holds only the joiner's 5 deaths, and the joiner has no row of their own.

## Not decoded

- The down (DBNO) tick in this channel (it is in the [health component](health.md)).
- The other feed and status fields; the scoreboard's `F4F41083`.

# Entity records and movement

The entity channel is the bulk of a replay (about 85 % of the decompressed data). It holds every spawn, state
update and removal of dynamic entities: characters, drones, gadgets, carried items, ropes. Player tracks, aim,
stance and vaults come from here.

Code: `dissect/movement.go`, `dissect/entities.go`, `dissect/aim.go`, `dissect/bodies.go`, `dissect/posture.go`.
Objects, assets and ownership are on [Objects and ownership](objects.md).

## Record layout

Every record in the entity channel is

```
[u16 ?][u64 entity][u32 length][u32 archetype][length − 4 bytes]
```

| Archetype (bytes) | Share of records | Meaning |
| --- | --- | --- |
| `60 73 85 FE` | 99.8 % | state update: `[u16 flags][fields]` |
| `61 73 85 FE` | ~0.1 % | spawn of a dynamic entity |
| `62 73 85 FE` | ~0.1 % | spawn of a static map object (IDs like `0x5EE463xxxx`), never updated; not exported |
| `63 73 85 FE` | rare | removal: the entity was destroyed, picked up or expired |

Entity IDs look like `0x00000000F0xxxxxx`.

### Before Y10S3

Older builds have a u16 length:

```
EntityChannel entry: [u16 n] n × record
record, Y10S3 on:    [u64 entity][u32 length][u32 archetype][length − 4 bytes]
record, before:      [u64 entity][u16 length][u32 archetype][length − 4 bytes]
```

The u16 layout reads every non-empty entity entry of the Y8S1, Y8S2 and Y9S1 test replays exactly and the u32
layout none; u32 is measured from code 9319182 (Y10S3) on. The switch between 8211379 (Y9S1) and 9319182 is not
measured, so an entry there takes the layout that reads it exactly; the two layouts reject each other's entries.
Measured by nezumi0627 in [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT, PR #13).

With `-m`, before code 9319182, the parser rewrites every entry, prelude block and opening that reads exactly
as u16 into the u32 layout (`dissect/entities_u16.go`) after the pattern readers ran, then runs the decoders on
the result. The Y9S1 test replay has 5,015 such payloads with 107,682 records. Movement then reads; spawn records
have another layout in these builds, so `entities` is left out ([Season changes](seasons.md)).

In V4 (Y6S1) there is no EntityChannel: each entity is a stream of its own, its opening the spawn record and its
entries bare packets `[archetype][u8 mask][groups]` without entity or length. Not read.

## Spawns

```
[u64 entity][u32 length][61 73 85 FE][u64 entity][u32 0][f32 x, y, z][8 bytes][f32 qz, qw][u8]
[u64 sibling entity][u32 n][n × u32 tag][u32 asset][u8]...
```

Offsets from the start of the archetype:

| Offset | Field |
| --- | --- |
| −12 | u64 entity |
| −4 | u32 length: the entity's **kind** |
| +4 | u64 entity again (must equal the first) |
| +16 | f32 x, y, z |
| +53 | u32 n (tag count, at most 16 seen) |
| +57 | n × u32 tags, then u32 **asset** |

- The spawn length groups entity classes, so the parser calls it `kind`. The asset names the type.
- Objects created in an inventory sit at (0, 0, −100) until deployed; the first real position is the placement.
  Below z −50 an entity is treated as hidden.

| Kind | Class |
| --- | --- |
| 478 | character |
| 482 | Skopos shell |
| 154 | drone |
| 130 | surface objects: barricades, hatch reinforcements, wall reinforcements, Castle panels |
| 142, 146, 150, 138, 126, 122, 114, 110, 90 | gadgets and projectiles |
| 250 | dropped weapon |
| 94, 98, 262, 266 | weapons and attachments carried by players |
| 102 | the Y11S4 MBZ-19 (carried; matched by asset `C17C147F`) |

## Removals

A removal record is the archetype alone (length 4). The removal time is the tick of the block holding the
record. The u32 after it is not a tick: it is the next block's tick when the record ends a block, and the next
record's entity ID otherwise.

## State updates

`flags` select the fields present:

| Bits | Meaning |
| --- | --- |
| `0x180` both set | position: `f32 x, y, z` + 4 bytes, first field |
| `0x280` both set | rotation: quaternion `f32 x, y, z, w`, after the position (characters: yaw only) |
| `0x40` | set on drone updates (`0x01C0`, `0x03E0`), never on character updates (`0x01B0`, `0x01B8`, `0x03B8`) |
| without `0x80` | other layouts (`0x0330`, `0x0530`, `0x0638`, …): interactions, no position (below) |

- Heading: the rotation about Z is `2·atan2(qz, qw)`. Characters and drones face along local +Y, so the heading
  (counter-clockwise from +X) is that angle + 90°.
- Updates are sent on change. A stationary player produces gaps; hold the last value. A drone update without a
  rotation keeps the drone's last heading: the export's samples carry it forward (earlier exports wrote 0 there).
- z separates floors. On Chalet, for example: basement ≈ −3.5, 1F ≈ 0–1, 2F ≈ 4.4.
- Quaternions with NaN components occur; check before use.

### Full character updates

Character updates are full state records of about 1 kB. Inside them, in order of use:

| Block | Bytes | Page section |
| --- | --- | --- |
| animation bones | `02`, then per bone `[u8 0][u32 hash][f32 offset x, y, z][f32 1][quaternion][f32 1]`, hashes `58988870` then `9B14362C` | not the aim |
| animation graph | after the two bones | [Melee](melee.md) |
| camera block | `01 A5 F3 B2 A5 01 00 00 00 ...` | [Aim](#aim) |
| stance | after `EC B2 2D 7C EC B2 2D 7C` | [Stance](#stance) |

The first bone starts with `02 00 70 88 98 58`. Its rotation does not follow the view: reading it as the head
put the aim a median 15° off the victim at kills.

Downed players' character updates are shorter (under 900 bytes) in their last 1.5 s for most players finished by
another player.

### Aim

The view is a camera block inside character updates (Y11S2+):

```
01 A5 F3 B2 A5 01 00 00 00 [f32 ?] [u32 mask] [fields in mask order]
```

| Mask bit | Field |
| --- | --- |
| `0x2` | view rotation: quaternion x, y, z, w, first |
| `0x8` | an f32 after it |
| `0x40000`, `0x80000` | a list `[u32 n] n × (35 A2 16 DB 00 00 48 42)` and a property `30 FE 44 A6 [f32]` |
| `0x40`, `0x80`, `0x100000`, … | more fields, not decoded |

The quaternion's local +Y axis is where the player looks. With `fx = 2(xy − zw)`, `fy = 1 − 2(x² + z²)`,
`fz = 2(yz + xw)`: heading = `atan2(fy, fx)`, pitch = `asin(fz)`. The parser rejects quaternions whose squared
norm is outside 0.98–1.02 (this also rejects NaN).

The block is sent when the view changes (about half of all updates) and can end exactly at the record's end; the
last value holds. Validated on 3,110 gun kills: the view heading at the death tick is a median 1.3° off the
bearing to the victim. The view leads the body's heading by a median 1°.

A body that stands still sends no position, but its updates still carry the view, about 25 times a second. The export
lists those views in each track's `look`; the samples alone leave the view stale or, interpolated, drifting. Against
the direction of the first bullet of aimed bursts (1,336 shots, 24 rounds of 4 matches, Y11S4) the error falls from
13.3 % over 5° to 4.9 %, and its median from 0.9° to 0.6°. Set over a recording of the same round (Club House,
2026-12-23, game at 90° and 4:3), nine moments where the player stood still fit with nothing left to correct.

### Stance

The hash `7C2DB2EC` appears twice in a row (`EC B2 2D 7C EC B2 2D 7C`). The f32 60 bytes after the start of the
pair (76 bytes from Y11S4) is the posture:

| Value | Posture |
| --- | --- |
| 1 | standing |
| 0 | crouched |
| −1 | prone, or downed |

Values in between occur while changing; values outside −1.01…1.01 are rejected. A downed player also reads −1;
the health state tells the two apart ([Health](health.md)). Within a season the offset is the same in every
layout and on every pool map checked. In Y11S4 the field moved 16 bytes later: of the f32 fields after the pair,
only offset 60 (Y11S3) and offset 76 (Y11S4) always read within ±1, mostly exactly 1, 0 or −1 (Y11S4 ranked
round: 42 849 updates, 71 % 1, 22 % 0, 2 % −1).

Speeds with the posture held confirm it: standing p99 4.8 m/s, crouched 3.6 m/s, prone 0.8 m/s, downed crawl
0.6 m/s.

Eye heights the parser uses: 1.6 m standing, 1.1 m crouched, 0.35 m prone, linear in between.

Measured heights of the camera over the position are lower: 1.47 m standing and 0.94 m crouched (the recording above;
7 cm off fits clearly worse). Leaning while standing moves it 0.21 m to that side and about 0.07 m down, and tilts it
7° to 8°. Bullets start about 0.12 m under the camera (6,000 shots): 1.34 m standing, 0.82 m crouched, 0.26 m prone.

### Posture

Code: `dissect/posture.go`. JSON: each movement track's `postures` list and the death fields below. The same
table's item fields (what the player does with a gadget, a drone or the reinforcement) are in
[Player actions](actions.md).

Character updates carry the character's animation variables as one table:

```
[u16 len1][u32 schema][u16 len2][variables]
```

The schema hash names the layout, which changes every season. The table, the schema hashes and most field offsets
come from the pull request [SorrowXXX/r6-rec-reverse#2](https://github.com/SorrowXXX/r6-rec-reverse/pull/2)
(MIT, `format/entity.go`: `AnimSchemas`, `DecodeActorPosture`, `DecodeY11S3DeathReaction`). That code looks for the
table only after the marker `0C B2 B9 4C`, which precedes it in under 1 % of updates (about 17 per player per
round). The same table without the marker is in 99.7 % of character updates, and the [stance](#stance) pair
`EC B2 2D 7C EC B2 2D 7C` sits inside it, so the parser finds the table from the stance marker and checks the hash
and both lengths.

Offsets from the schema hash:

| Field | Y11S3 `2405010A` (722 / 694) | Y11S4 `1DA01F18` (726 / 698) |
| --- | --- | --- |
| stance marker | 188 | 188 |
| u32 movement state | 64 | 100 |
| f32 lean target (−90, 0, 90) | 136 | 152 |
| u32 gait | 144 | 156 |
| f32 ground pitch (degrees, on foot) | 224 | 232 |
| u32 aiming down sights | 348 | 352 |
| f32 ADS blend 0–1 | 484 | 468 |
| u32 hit damage class (dead) | 44 | 48 |
| u32 hit side (dead) | 56 | 60 |
| u32 hit zone (dead) | 60 | 64 |

The same table holds the held weapon's class and fire mode, the horizontal speed and the last hit taken (lethal
or not): see [Weapons](weapons.md#player-table-class-fire-mode-speed-last-hit).

The reference also lists a Y11S2 schema (`93FD52AC`) and five older ones; no table with the Y11S2 hash was found in
the local Y11S2 rounds, so the parser decodes Y11S3 and Y11S4 only.

**Movement state.**

| Value | `state` | Check (Y11S4; 100 rounds, or 30 where marked) |
| --- | --- | --- |
| 0 | (on foot) | |
| 1 | `interact` | every defuser disable reads 1 throughout; also short (0.2–1 s) gadget interactions (30) |
| 2 | `ladder` | 55 % of its moving samples climb faster than 1 m/s with under 0.6 m/s horizontal motion (30) |
| 4 | `vault` | the feet rise more than 0.25 m in 98 % of 815 vault episodes |
| 5 | `phone` | while a player's own drone moves, the player reads 5 in 90 % of 66,283 drone samples |
| 6 | `dead` | 99.8 % of its readings are after the death tick; read for 201 of 203 deaths (30) |
| 7 | `downed` | 99.9 % of 4,927 samples inside a [down](health.md) |
| 12 | `rappel` | 92 % of 48,620 samples inside a [rappel](rappel.md) interval |
| 14 | `revive` | another player reads 14 in the 8 s before each of the 5 revives (30) |

The reference names 6 "interact"; here it only follows deaths. The older note that the state field sat 44 bytes
before the stance marker (5 for every vault) was a different, unstable reading.

**Gait.** 0 idle, 1 slow, 2 walk, 3 run, 4 sprint, 5 airborne or dead. The median speed between consecutive samples
by gait: 0.1, 0.6, 1.9, 2.8 and 3.9 m/s (Y11S4, 30 rounds).

**Lean and ADS.** While sprinting (gait 4) the lean is 0 and ADS is off in 99.7 % of 534,520 readings, as the game
forces. Of gun shots ([ammo](loadouts.md#ammo)), 82 % (Y11S4) and 84 % (Y11S3) are fired with ADS set; the flag
agrees with the blend (over 0.5) in 96 % of readings (30 rounds). The lean target is ±90 in 38 % of readings
(left 17 %, right 21 % in the reference's naming); the first animation bone moves sideways in opposite directions
for the two values, and `lean` keeps the reference's sign: `lean` 1 is right of the view, −1 left. Checked on
fights with a hit (r6-scout's `apps/desktop/sight`, 2026-12-13): when the straight line from the shooter's eye to the
target is blocked by the 3D level, moving the eye 0.4 m right of the view for 1 (left for −1) clears it 121 times,
the other way 18.

**Ground pitch.** On foot, the f32 pitch is within 5° of the camera block's pitch ([aim](#aim)) in 99.7 % of
572,492 readings (30 rounds). It is not exported (the camera pitch already is).

**`postures`.** Each movement track lists the posture when it changes: `state`, `gait`, `lean` and `ads` (zero
values omitted), with the tick, phase, timer and elapsed time. An entry holds until the next. The list is taken from
every update with the table, also when the body does not move (a player on the phone sends no positions), and ends
at the death tick like the samples. About 2,700 entries per round.

**Death hit.** The dead character's table holds the hit that killed it. Each death (`deaths`) gets, from the first
`dead` reading within 1 s before to 3 s after its tick:

| Field | Codes |
| --- | --- |
| `hitDamage` | 0 AR, 1 SMG, 2 LMG, 3 DMR (and the CSRX 300), 4 pistol (and hand cannons), 5 shotgun (and slugs), 6 machine pistol, 9 `explosive` (gadgets, melee, gas pipes); other codes are left empty |
| `hitSide` | 1 front, 2 back, 3 left, 4 right, 6 blast: where the hit came from relative to the victim's body |
| `hitZone`, `hitHead` | the body zone code; 1 and 17 are the head |

The side codes differ from the reference's notes (2 left, 3 back); the bins here are the killer's bearing from the
victim against the victim's body heading at death.

| Check | Y11S4 | Y11S3 |
| --- | --- | --- |
| deaths with a feed kill that get a hit | 99.7 % of 630 | 100 % of 174 |
| gun kills: damage class matches the weapon's class | 97.1 % of 587 | 93.6 % of 171 |
| non-gun kills read `explosive` | 87.8 % of 41 | 3 of 3 |
| `hitHead` equals the feed's headshot | 99.0 % of 628 | 98.9 % of 174 |
| side matches the killer's bearing (front, back, left, right in 90° bins) | 90.9 % of 591 | 92.7 % of 165 |

### Interaction layouts

The non-`0x80` layouts (`0x0330`, `0x0530`, `0x0638`, …) are interactions: placing a gadget or reinforcement,
planting, picking up. They carry no position but a target transform after `04 60 58 32 02`: world x, y, z,
w = 1, then a quaternion. It is zero outside interactions (examples: the wall point of a reinforcement, a gadget's
spot 1.5 m up a wall). The player's position holds through them. Their other fields are not decoded.

### Placement updates

The placement update of a deployed object (`0x03C0`, `0x03A0` and similar) holds the full quaternion, then a
byte (`02`, `0E`, …) and `[u64 player ID]`: the placing player. See [Ownership](objects.md#ownership).

## Vaults

A vault is in the ordinary position updates. z is the feet and follows the animation:

1. z rises linearly onto the obstacle (median 2.65 m/s, p10–p90 1.95–3.3; about 0.37 s).
2. z holds exactly on the obstacle's top while the body moves on slowly (about 0.34 s, under 1.5 m/s).
3. z falls back linearly (about 0.34 s) when vaulting over, or stays up when climbing onto it.

The plateau is the top surface: every vault through one hole tops out at the same z to within 2 mm. Typical tops:
0.9 m (window sills, tables), 1.05–1.25 m (holes cut above a wall's base).

Detector used by the hole classes: z rises by 0.3–1.7 m at over 1.8 m/s, holds for at least 0.12 s at under
1.5 m/s, and the player moves at least 0.3 m.

## Map shape from movement

Feet z is the walkable surface under the player, so many rounds of tracks map it: occupancy shows furniture and
wall footprints, the most common feet height per cell shows split levels, stairs and raised spots, and vault tops
show sills and climbable objects. A 2.5-D model (walkable cells, floor heights, stairs, climbable tops) is
possible from replays alone. Walls, ceilings, cover heights and destructible wall extents are not in the replay.

## Track rules

How the parser turns updates into a player's track (`readMovement`):

- The body comes from the character slot ([Players](players.md#player-lists-which-entity-a-player-controls)).
- A sample whose tick exceeds a later sample's is dropped (wrong ticks on the opening snapshot block).
- Tracks end at the death tick ([Kill feed](kill-feed.md#death-tick)). After death the body keeps sending
  updates for a median 3.0 s (p95 9 s) and drifts a median 0.9 m. In Team Deathmatch each life ends at its own
  death instead (below).
- A few single steps of 2–3 m faster than 10 m/s remain, often several players at the same tick right after prep
  starts. They look like position corrections.

## Lives (Team Deathmatch)

In Team Deathmatch players respawn over the 10-minute round, and each respawn spawns a new body that the
player's character slot names ([Players](players.md#rules-and-edge-cases)). The parser follows the slot from
body to body, so a player's track holds every life:

- `movement[].lives` lists the lives: `life` (from 1), `entity` (the body), `startTick` (the slot names the body;
  0 for the opening snapshot), `endTick` (the slot is cleared or names another body; omitted while the body is
  still controlled at the end), `deathTick` (the death that ended the life, the same tick as in `deaths`) and
  `deployTick` (below). Every track of a Team Deathmatch round has `lives`, also with one life.
- Each sample (and each posture change) carries `life`, and `entity` names its body. A trail should break where
  `life` changes.
- A life takes the player's first death from its start to its end (plus 30 ticks); its samples and postures
  after that death are dropped. The track's `deathTick` is set only when the last life ended in a death.
- **Creation and deploy.** A respawned body (and the body of a player who joined during the round) first sends
  one position where it is created, near the team's starting spawn, and then usually nothing for 300–550 ticks
  until the player deploys at the chosen spawn point, often tens of metres away (in 15 % of respawns the two
  are within 5 m, or the player moves at once). `deployTick` is the first sample the player controls: the second
  sample when it comes more than 150 ticks after the first or more than 5 m away, else the first. Samples before
  it can be skipped when drawing.
- Players without a decoded slot (the fallback heuristic) get no lives; their track ends at their first death.

Validated on three local rounds (Emerald Plains twice, Chalet; 413 deaths): the number of lives equals the
scoreboard's deaths + 1 for every player who was in the game to the end and respawned after their last death; a
life ends within 15 ticks after 412 of the 413 timeline deaths (the other: the recording player's slot cleared
761 ticks late); after `deployTick` no step between consecutive samples of a life exceeds 5 m.

## How gadgets end

Deduced from the records around each entity (`dissect/entity_ends.go`), after r6-rec-reverse's `recexport`
(`objectEnds`, `droppedGadgets`, `selmaStages`, MIT):

| Field | Rule |
| --- | --- |
| `endCause`, `endedBy` | for an entity removed while in the world: `shot` when a shot ends within 0.6 m of it, 0.6 s before to 0.05 s after (`endedBy` the shooter, of either side); the gadget of a blast within 4 m, 0.6 s before to 0.1 s after (`endedBy` its player), or `detonated` when the blast is its owner's own; `pickedUp` when the owner is within 2 m and nothing else explains it |
| `droppedBy` | the player who died within 1 s and 0.5 m of where it appeared |
| `follows` | Ace's S.E.L.M.A.: each step is a new strip with the same owner, within 0.1 m across, 0.45–0.6 m lower and 0.5–4.5 s later (about 1.1 s in Y11S4 pro rounds); `follows` is the entity of the step before |
| `owners` | later updates that name another player than the placer (`{tick, …, player}`): a drone Mozzie captured, a picked-up defuser (after r6-rec-reverse `owners.csv`) |
| `width` | a barricade's nominal width: 1.183 m single doorway, 1.412 m window, 2.183 m double doorway, 2.603 m wide (r6-rec-reverse `BarricadeArchetypeWidths`) |

On 60 pro rounds, of 2,755 gadgets removed in the world 1,079 ended by their own blast, 66 shot, 43 picked up, 68 by
another blast; 31 of 39 S.E.L.M.A. made a second step.

## Map object states

The fixed parts of the map (static entities) send updates whose transform group (mask `0x80`) carries a state word:
`[u8 s]`, then `s&1` position (16 bytes), `s&2` quaternion (16), `s&4` placed flag (1), `s&8` `[u16 word]`. `mapStates`
lists every change of the word (the word starts at 0) with the object's position and yaw; `hatch` marks objects
within 1.5 m of a known hatch of the map. On hatches `0x8000` (32768) is intact and 0 is broken (r6-rec-reverse
`map_states.csv`); the other values (`0x4000`, `0xC000`) are not named. About 150 objects per round.

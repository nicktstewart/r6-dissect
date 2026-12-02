# Entity records and movement

The entity channel is the bulk of a replay (about 85 % of the decompressed data). It holds every spawn, state
update and removal of dynamic entities: characters, drones, gadgets, carried items, ropes. Player tracks, aim,
stance and vaults come from here.

Code: `dissect/movement.go`, `dissect/entities.go`, `dissect/aim.go`, `dissect/bodies.go`.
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
- Updates are sent on change. A stationary player produces gaps; hold the last value.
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

**Movement state (not exported).** The same records hold a u32 movement state: 0 idle, 1–4 rising with speed,
5 traversal (every vault, climb and the death animation reads 5 from the first rise to the landing). It sat 44
bytes before the stance marker in the layouts checked, but its offset moves between layouts, so it is not used.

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
  updates for a median 3.0 s (p95 9 s) and drifts a median 0.9 m.
- A few single steps of 2–3 m faster than 10 m/s remain, often several players at the same tick right after prep
  starts. They look like position corrections.

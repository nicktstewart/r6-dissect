# Rappel

Rappel ropes are entities. The rope and its hook never name a player; the rappeller is found from the character's
body rotation and from geometry.

Code: `dissect/rappel.go`.

## Rope objects

Every attacker gets one rope when the action phase starts: two entities spawned in the action-start snapshot at
(0, 0, −100) (in some rounds (0, 0, 0)):

| Entity | Kind | Asset |
| --- | --- | --- |
| rope | 126 | `2312A2FC` |
| hook | 122 | `23121FFD` |

The hook's entity ID is usually the rope's + 4, but it can be rope − 4 or further away. A rope's first world
update (its anchor) is bit for bit its hook's first world position; that pairs them. Pairs spawned equal the
number of attackers in 99 % of pro rounds.

### Hook updates

`[u16 flags]`, low byte `0x80`; the high byte selects fields in order:

| Bit | Field |
| --- | --- |
| `0x01` | position, f32 x, y, z + 4 bytes: the top of the rope on the roof edge or wall top |
| `0x02` | quaternion, 4 × f32: the hook leans 45° out from the wall (local +Z) and swings with the player |
| `0x04` | u8 state: 1 while the rope is in use, 0 when it is put away |

- The snapshot sets state 1 at the hidden position, so a use starts when the hook gets a world position (`0x0380`,
  or `0x0780` with state 1 for a later use) and ends at state 0 (`0x0480` / `0x0680`).
- While in use the hook slides along the edge after the player. On an axis-aligned edge its position keeps one
  coordinate's float bits.
- The snapshot record can sit in a block with a bogus tick (4,160,737 in one round), so read these records in file
  order.

### Rope updates

| Flags | Field |
| --- | --- |
| `0x01` (low byte `0x80` on the first placement, `0x40` later) | the anchor, set when the attach animation starts, median 0.7 s before the hook goes live |
| `0x02` with low byte `0x40` | `[3 bytes][point A][point B]`, each f32 x, y, z, w: A (w = 1) just outside the anchor, B (w = 3) the end hanging with the player |
| `0x0440` | four points, not decoded |
| `0x04C0` | another layout, not decoded |

Point B's z follows the player's z (correlation 0.94–0.999), about 0.4 m below and 0.6 m out from the player.

The anchor is the walkable top: over the top, the rappeller's highest point equals the anchor's z (median 0.00 m,
p95 0.03 m over 6,146 rappels).

Outside its own records the hook appears only in the game-events channel, next to the rappeller's character, at
the attach and release ticks (seen in one round; not used).

## Who is on the rope

Two independent signals name the player:

- **The character's wall frame.** On the ground a character only turns about Z. On a rope the body quaternion
  turns so that the body's up axis (local +Z) points out of the wall, horizontal, with its forward axis (local +Y)
  up, or down while hanging upside down. A span starts when the up axis is within 17° of horizontal and ends when it
  is back within 45° of vertical. The tilt starts 0.0–0.8 s (median 0.16 s) before the hook goes live. Spans pair
  with the use whose hook goes live up to 1 s after (or 0.5 s before) the span starts, closest first; when two
  players attach within a few ticks the nearest track breaks the tie.
- **Geometry.** The rappeller stays next to the hook (median horizontal distance 0.18 m, at most 0.76 m on 76
  hand-checked uses, the next player at least 2.1 m away) and on the rope's wall plane.

The two agree for 99.4 % of 10,042 uses on 2,007 pro rounds. A wall frame alone is not a rappel detector: short
falls, vaults and bodies tilted from prep also produce it. The rope is the detector.

## Time on the rope

| Field | Rule |
| --- | --- |
| `from` | start of the wall frame, else the hook going live |
| `to` | the last position next to the hook (horizontally within 0.8 m and not above the edge) or the frame's end, whichever is later; a death at the hook ends it at the death tick |
| `entered` | from the first position at least 0.5 m off the wall plane within 2 s: `window` (inside, more than 1.5 m below the edge), `top` (inside, level with the edge), `dropped` (outside), `died`, `end`, `unknown` |
| `invertedSeconds` | time upside down (21 % of rappels) |
| `side` | the wall's outward normal by compass (world +y north), from the hook's movement along the edge, else its lean snapped to 45° |

The body can turn upright while still climbing (one rappeller rose 2 m upright before swinging in through a
window), and the hook is put away 0–1.8 s (median 0.0 s) after the player is off it, which is why `to` uses
positions.

Validated by hand on 76 uses (two per map on 10 maps): no false intervals, `from` within 0.2 s of leaving the
ground, `entered` right for all 76, no missed rappels. Not checked against footage.

Ladders look similar in tracks (fixed x, y, a steady 2.4 m/s up to a ledge) but have no rope and no wall frame.

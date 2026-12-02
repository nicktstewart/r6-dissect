# Melee

Melee swings (the knife, Aruni's and Skopos's punches, Azami's kunai) write no event, no destruction hit and no
property. The in-game replay animates them from the character's animation graph, which every full character
update carries. Sledge's hammer is different: it writes an event.

Code: `dissect/animgraph.go`, `dissect/melee.go`, `dissect/meleetarget.go`.

## Animation graph

The graph follows the two animation bones in a full character update (`02 00 70 88 98 58 ...`, then
`02` + 2 × 41 bytes, then two lead bytes; see [Entity records](entities.md#full-character-updates)):

```
groups:  [u16 a][u8 b][u8 n] then n nodes, then 00 00
node:    0B [u32 type][u16 id][u64 graph handle][f32 × 3]           blend node (weights)
         07 [u32 type][u16 id][u64 graph handle][u32 0][i32 slot]   state node
         04 [u32 type][36 bytes]
```

- The type hash is the node class.
- The id is the node in the operator's graph. Ids differ between operators, so ids alone name nothing.
- A state node's slot (`FF FF FF xx`) is the layer it plays in.
- The bone marker can also occur earlier in an update (another bone list). The graph follows the occurrence after
  which the groups parse; reading only the first occurrence hides some players' swings.

## A swing

A swing adds, for a fixed time (median 0.84 s, p10–p90 0.62–0.95 s), one or both of:

| Layer | Nodes |
| --- | --- |
| `arms` | state `75F94D30` in slot `0x0B` (`07 30 4D F9 75 01 00 … 0B FF FF FF`), with `B675F36C` in slot `0x0A`, group header `1.0` |
| `body` | state `B675F36C` in slot `0x02` (id per graph) and a group `02 00 01 02` of two blend nodes `75FC5A8B` (`0B 8B 5A FC 75 …`) |

Where both appear they start on the same update. Example of a body group:

```
00 00 03 00 00 01 07 6C F3 75 B6 20 01 … 02 FF FF FF 00 00 02 00 01 02 0B 8B 5A FC 75 E0 00 … 0B 8B 5A FC 75 B2 00 …
```

A single `75FC5A8B` with the slot-2 state, or `75FC5A8B` as a state node, is something else (drone and gadget
handling, weapon draw).

The swing is the same animation for every operator; the parser's `kind` (`knife`, `punch` for Aruni, `skopos`,
`kunai` for Azami) comes from the operator.

### Timing

The hit lands a median 0.23 s after the first swing update (p10–p90 0.17–0.27 s, from knife damage on barricades).

### Reliability

| Check | Result |
| --- | --- |
| melee kills with a swing of the killer starting up to 1 s before | 72 of 80 |
| knife damage on barricades and panels, non-shield operators | 89 % have a swing |
| the same, Montagne and Blitz | 4 of 155: a shield bash is not in the graph |
| swings during which the swinger fired or threw a gadget | 4 of 1,700 |

Misses: Caveira's interrogations are credited as melee kills but have no swing; some prone kills show only a single
`75FC5A8B`.

## Sledge's hammer

None of 328 hammer impacts had a swing in the graph. Its impacts are an event of the carried hammer (kind 142,
class `A8399847`) with the exact point ([Destruction](destruction.md#blasts)). The parser adds them to `melee` as
`kind: hammer`.

## What a swing hit

The replay has the swing and the view, not the contact. The parser casts the view ray from the eye at the hit time
(2 cm steps) and takes the first thing within reach + 0.3 m:

- a player (vertical capsule, radius 0.4 m, height by stance);
- a placed object (barricades, Armor Panels and reinforcements as boxes in the entity's axes; hatch
  reinforcements; drones and gadgets 0.35 m);
- else the floor (feet height), ceiling (2.7 m over the feet) or a wall within reach.

Walls come from the calibrated floor plan (`by: plan`): `R6_MAP_CALIBRATION` names `maps/calibration.json` and
`R6_MAP_IMAGES` a local checkout of the floor-plan images, and pixels darker than 90 of 255 are walls. Walls can
also come from the round's bullet impacts on that plane (`by: hits`); without the floor plans only those are found. Doorways are drawn closed on
the plans, so an object up to 0.5 m behind a plan wall wins.

Reach is 1.6 m: eye to the knife-damage point on barricades is a median 0.92 m (p90 1.52 m), eye to the victim's
chest at melee kills 1.13 m (p90 1.58 m). The view at the hit time is a median 14° off the contact point.

Validated against knife damage on barricades (84 % target the barricade) and melee kills (77 % target the victim).

## Not decoded

- The shield bash (Montagne, Blitz, Clash).
- Knife damage with no graph change at all (seen for Deimos, Ram and Ying, all on barricades with the player within
  2 m).
- What a swing opens: the replay has the swing and its point, not the opening.

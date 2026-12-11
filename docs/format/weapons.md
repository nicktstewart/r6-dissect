# Weapons in hand, shots and hits

Each weapon a player carries is an entity of the entity channel. Its updates hold the weapon's state (idle,
firing, drawing, putting away, reloading) and an event log that has one entry per round fired and a trace of the
line of fire. The player's animation table adds the weapon class and fire mode, the horizontal speed, and the
last hit the player took. Y11S2+ for weapons and shots (with `-m`); Y11S3+ for class, fire mode, speed and hits.

Code: `dissect/weapons.go`. JSON: `weapons`, `shots`, `health[].events[]` hit fields, `deaths[].hitRegion`,
`movement[].samples[].speed`.

The component dispatch, the group layouts, the D-group tags, the weapon block, the attachment slots and the
player-table offsets come from [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT;
H-114, H-207, H-212, H-228, H-229, H-236, H-441, H-447, H-500; `format/movement.go`, `format/entity.go`
`DecodeBulletRaysInDGroup` and `DecodeWeaponAttachments`, `format/player_actions_y11s4.go`, PRs #5, #6 and #8),
reimplemented here. The shot events, the weapon states of Y11S2 and Y11S4, the links to players and loadout slots,
and the checks below are this parser's.

## Weapon entities

The parser walks the entity channel record by record ([channels](overview.md#channels)):

```
entry:  [u16 n] n × record
record: [u64 entity][u32 size][u32 archetype 0xFE8573xx][size − 4 bytes]
```

A carried weapon's spawn record ([Spawns](entities.md#spawns)) has the component chain

| Component | Group |
| --- | --- |
| `F7D56BD9` | 12 bytes: u32 and the attachment entity |
| `24A9CE56` | lists |
| `B2133B51` | P packet carrying the weapon block |
| `F8017953` | the D group, an event log |

(spawn size 266 in Y11S2, 250 in Y11S4; some carried weapons and launchers have the chain without the lists). An
update is

```
[u32 0xFE857360][u8 mask][groups]
```

Mask bit `0x80` adds the transform group first; then bit `1 << (6 − i)` adds the group of chain[i], in chain order,
so the D group always comes last. All 41,085 weapon updates of a Y11S4 round frame to the byte; in a Y11S2 round
24 of 41,033 do not (they carry mask bits outside the chain) and are skipped.

The weapon's player is the character it is attached to ([holder](objects.md#ownership)). Every player has two weapon
entities, primary and secondary; they are told apart by the HUD ammo count: a weapon takes the loadout slot whose
ammo count goes down within 20 ticks of the most of its shots ([Ammo](loadouts.md#ammo)). A weapon that never fired
takes the slot its player's other weapon did not take. Weapons outside the loadout (Zofia's KS79 launcher, for
example) keep their shots without a slot.

## Weapon block

The P packet's block (`[u16 len][u32 hash][len − 4 bytes]`):

| Season | Hash | Length |
| --- | --- | --- |
| Y11S1 (reference) | `AA075363` | 72 |
| Y11S2 | `8BFF08F2` | 84 |
| Y11S4 | `3D215B63` | 92 |

After the hash: u32 `0x10` (`0x20` in Y11S4), u32 state, u32, f32 duration of the state (s), then a progress
fraction. The JSON's `weapons[].states` lists each change (4 and 5 merged):

| Code | `state` | Check |
| --- | --- | --- |
| 0 | `idle` | |
| 4, 5 | `firing` | alternate shot after shot (a pair of updates per shot when the weapon is far from the recorder) |
| 6 | `cycling` | 0.3 s after each shot of pump shotguns (name probable) |
| 2, 3, 7, 8, 9, 10, 31 | `reloading` | starts inside a HUD reload of the same slot: 91 %, 99 %, 96 %, 99 %, 96 %, 95 %, 100 % (Y11S4; Y11S2 alike) |
| 12 | `drawing` | lasts the draw time (0.65 s on the rifles seen); 0 of 3,814 inside a HUD reload |
| 13 | `puttingAway` | lasts the put-away time (0.35 s) |
| 1, 11, 22–36 | (code only) | rare, or not tied to the HUD reload flag (35, which the Y11S1 reference calls a reload start, starts inside one 11 % of the time) |

## D group

```
[u8 n] n × ([u8 tag][value])
```

| Tag | Size (to Y11S2 / from Y11S3) | Meaning |
| --- | --- | --- |
| `02` | 2 (+32) | u16 flags; bit `0x1000` adds 4 entity refs |
| `03` | 2 | between traces |
| `04` | 6 | u8 0, u8 active, f32 blend 0–1 |
| `06` | 46 / 62 | trace: `[u16][f32 origin x, y, z][f32 1][f32 unit direction][f32 0][f32 range][f32 distance to the impact][u32]` |
| `07` | 18 | |
| `08` | 6 | u16, f32 |
| `09` | 10 / 18 | u16, entity ref |
| `0A` | 14 (+32, +8) | cycle: `[u16 flags][4 × u64 if flags & 0x1000][u32 sub-code][u32][f32 cycle time, s][8 bytes if sub-code 8]` |

The sizes of tags `06` and `09` grew in Y11S3. Since the D group ends the record, the parser takes whichever sizes
read it exactly to the end.

**Cycle sub-codes.** 0 is a round fired: one per round, the count follows the HUD ammo count ([Checks](#checks)).
7 follows the last shot of a burst, 8 starts a reload and 9 ends or cancels one. The cycle time is the weapon's
time between rounds (0.075 s for an 800 rounds-per-minute SMG, 0.273 s for a pump shotgun); `weapons[].fireInterval`
is its most frequent value.

**Traces.** While a weapon fires, tag `06` is written about once per tick with the origin moving with the player.
The direction changes at each shot: for 78 % of the shots the trace right after the cycle entry has the new
direction, for 15 % it changed one to three traces before (so the trace after the entry also has it), and for 7 % it
changes one to five traces later. A shot takes the first trace after its cycle entry (in the same update or a later
one within 16 ticks). The second distance ends on the impact decal (the reference finds 80 % within 0.3 m); when it is
0 or out of range the first one is used.

## Attachments

The spawn record's slot table (after the chain and the u64 asset: `[u32][u32 m] m × ([u64 item][u32 slot][u32])`)
names the weapon's attachments and cosmetics by slot hash (H-114, names probable):

| Slot hash | Key in `attachments` |
| --- | --- |
| `486B73A0` | `sight` |
| `9DCD3281` | `barrel` |
| `94C8A274` | `grip` |
| `6490DD28` | `underbarrel` |
| `CEFA4DB2` | `magazine` |
| `02302D3D` | `skin` |
| `33E7DDEF` | `attachmentSkin` |
| `40FCADEE` | `charm` |

The values are item ids of the game, consistent across players (one id per attachment model). `attachmentNames`
gives the game's name of the sight, barrel, grip, underbarrel and magazine ids (`HOLOGRAPHIC_GenTypeA`,
`FLASH HIDER_3PRONGHK`, `none` for an empty slot) from `uidToName.txt` of
[ArtemisDevGroup/Chisel](https://github.com/ArtemisDevGroup/Chisel) (MIT, 2024; `dissect/attachments_generated.go`,
see `THIRD_PARTY_NOTICES.md`), when the id is in the list and its slot agrees. It names 80 % of the ids in 20 Y11S4
and 30 pro rounds (sights 60–70 %: newer sights are not in the 2024 list).

## Player table: class, fire mode, speed, last hit

Offsets from the schema hash of the [animation table](entities.md#posture):

| Field | Y11S3 `2405010A` | Y11S4 `1DA01F18` |
| --- | --- | --- |
| u32 weapon class | 432 | 432 |
| u32 fire mode: 0 automatic, 3 semi-automatic or pump | 612 | 616 |
| f32 horizontal speed, m/s | 328 | 332 |
| u32 last hit damage class | 44 | 48 |
| u32 last hit side | 56 | 60 |
| u32 last hit zone | 60 | 64 |

**Class and fire mode.** `weapons[].class` and `fireMode` are the most frequent values at the weapon's shots. Each
weapon reads one value in every round. Classes seen on Y11S4: 0 most assault rifles, SMGs and some marksman rifles
(the Mk 14 EBR with fire mode 3), 1 some assault rifles (L85A2, AR33), 3 SMG-11, 4 pistols and revolvers, 6 machine
pistols, 7 shotguns, 8 the 417. The class is not the hit damage class below.

**Speed.** `speed` on each movement sample is the table's last value at the sample (absent when 0).

**Last hit.** The table latches the last hit the player took, lethal or not: damage class (0 AR, 1 SMG, 2 LMG,
3 DMR, 4 pistol, 5 shotgun, 6 machine pistol, 9 explosive), side (1 front, 2 back, 3 left, 4 right, 6 blast) and
zone. Each `damage` event in `health[].events` takes the values of the victim's first table at or within 32 ticks
after it (`hitDamage`, `hitSide`, `hitZone`, `hitRegion`); deaths have had them from the dead table
([Posture](entities.md#posture)) and now also `hitRegion`.

| Zone | `hitRegion` |
| --- | --- |
| 1, 17 | `head` |
| 2–7 | `arm` |
| 8, 9 | `torso` (upper, lower) |
| 10 | `pelvis` |
| 11–16 | `leg` (thighs, lower legs, feet) |

The reference names the sides of each arm and leg zone; they are not checked here, so the JSON keeps the coarse
region and the zone code.

## Checks

Y11S4: 167 rounds of 7 matches (local, `-m`). Y11S2: 215 rounds of 40 matches (no animation table, so no class,
speed or hits there).

| Check | Y11S4 | Y11S2 |
| --- | --- | --- |
| weapons matched to a loadout slot | 2,929 of 3,294 (209 of the rest fired: launchers, shields) | 4,247 of 4,963 |
| shots vs HUD ammo drops, per matched weapon | 69,695 vs 67,958; 60.7 % equal, 94.4 % within 10 % (or 1) | — |
| shots vs HUD ammo drops, per player (both slots, no matching) | 70,150 vs 68,245; 86.8 % within 10 % | 104,010 vs 105,055; 88.1 % |
| shots with an ammo drop of the player within ±20 ticks | 92.5 % | 92.8 % |
| shots with a trace | 99.2 % | 99.2 % |
| trace direction vs camera aim at the shot | median 1.2°, 68 % ≤ 2°, 89 % ≤ 5° | median 1.1°, 88 % ≤ 5° |
| killer's last shot ≤ 1 s before a kill: closest approach to the victim's body axis | median 0.23 m, 93 % ≤ 1 m (1,238 kills) | median 0.22 m, 93 % ≤ 1 m |
| the same ray's end point to the victim's axis | median 0.98 m, 51 % ≤ 1 m | median 0.96 m |
| death hit region `head` vs kill-feed headshot (not explosive) | 86.2 % of 1,380 (FN 73, FP 118) | — |
| lethal damage event region `head` vs kill-feed headshot | 84.3 % of 1,437 | — |
| damage events with hit details | 98.1 % of 4,578 | — |
| `speed` vs position deltas (samples 3–12 ticks apart) | median ratio 1.05, median difference 0.36 m/s, r = 0.74 | — |

Notes:

- Shots exceed the ammo drops by one or two on many weapons: a shot whose HUD ammo reading is merged with the next
  reload (the reload takes the magazine out, and drops inside a reload down to 0 or 1 round are not counted), and
  shots at the end of a life, after the last ammo reading. A reload with rounds left drops the HUD count to the
  chambered round (23 → 1 → 31), which is why drops during a HUD reload are left out.
- The end point is often past the victim: the trace's distance is to the first impact on the map, and a bullet that
  hits a player goes on to a wall behind. Use the closest approach to tell whom a shot passed.
- The headshot disagreements were not examined one by one. The table keeps the last hit the player took, which for a
  player downed and finished later need not be the hit the kill feed reports. The first 5-round match agreed 25/25.
- Weapons far from the recording player are replicated at a lower rate (an update every 9 ticks instead of every
  tick); the D group still logs each shot, so counts hold, but traces arrive in batches.

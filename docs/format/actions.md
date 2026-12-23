# Player actions

What each player does with an item, read from the character's animation table: the gadget, ability or drone in
hand and how far its use has gone (taken out, held, released, placing, put away), throws, deploys, drone launches,
reinforcing, planting, picking objects up, reloading, and looking through a drone or a camera. Each player's HUD
observation view model adds when they look through a drone or a camera and when they watch another player after
death. Y11S3 and Y11S4.

Code: `dissect/actions.go`. JSON: `actions` (with `--movement`), and two flags on `players[].loadout` items.

The field positions, the kind and step values and most item names come from
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT, `format/player_actions.go`,
`format/player_actions_y11s4.go`, `format/items.go`; `data/HYPOTHESES.md` H-420 to H-437, H-447, H-448 and H-450).
This parser reimplements them. The link from the player object to the observation view model, the item names
marked below and the checks on this page were worked out here.

## Fields in the animation table

The animation table is the one [posture](entities.md#posture) reads, found the same way. Offsets count from the
schema hash (the reference counts from the end of the hash, 4 bytes later).

| Field | Y11S4 (`1DA01F18`) | Y11S3 (`2405010A`) | Values |
| --- | --- | --- | --- |
| kind of use | +76 | +68 | 1 throw, 7 drone, 8 deploy, 11 ability from the hand, 9 and 10 operator-specific, 0 none |
| step | +88 | +72 | 1 take out, 2 hold, 3 release, 12 placing, 13 put away; 5, 6, 8, 14, 17 seen, not named |
| item id | +72 | +76 | the item handled ([Item ids](#item-ids)), 0 none |
| pickup id | +68 | +100 | the item id of an object being picked up |
| observation | +104 | +108 | 1 raising the phone, 2 looking through a drone or camera, 3 lowering it |
| hands | +116 | +116 | 2 reloading, 11 something other than a firearm in hand (not exported) |
| reload | +656 | +652 | 1 empty magazine, 2 rounds left, 3 shell by shell, 5 end of the shell loop, 0 not reloading |

"Empty" and "end of the shell loop" are the reference's probable names. Earlier seasons have other layouts and are
not read.

## Actions

`actions` is one list for the round, sorted by start tick:

```
{username, teamIndex, action, itemId, item, start, end, steps: [{step, tick, time}], released, source, life}
```

`start`, `end` and `released` are `{tick, phase, clock, time}` as elsewhere. `end` is absent when the action was
still going on at the end of the recording. `life` is the Team Deathmatch life.

| `action` | From | Meaning |
| --- | --- | --- |
| `throw`, `deploy`, `drone`, `ability` | kind of use 1, 8, 7, 11 | one use of `item` |
| `reinforce` | kind 8, item 207 | reinforcing a wall or hatch |
| `plant` | kind 8, item 213 | planting the defuser |
| `equip` | kind 0 with an item | an item in hand with no use recorded (Buck's and Kali's rifle-mounted gadget) |
| `9`, `10`, … | other kinds | the kind as a number (9: Blitz's flash, Finka, Oryx, Glaz's sight; 10: Sledge's hammer) |
| `pickup` | pickup id | picking up the object `item` |
| `reload` | reload | a reload; `steps` are `empty`, `partial`, `shell`, `shell_end` |
| `observe` | observation 2 (`source` `body`), or the HUD (`source` `hud`) | looking through a drone or a camera |
| `spectate` | the HUD | watching another player (after death) |

Rules:

- One use is one item id. The kind is often cleared a few blocks before the item id and set a few blocks after it,
  so the item id alone starts and ends a use; a use that starts without a kind takes the first kind set.
- `steps` lists each change of step, with its tick and `time`; `released` is the first `release` (throws and drone
  launches). A deploy that reached `placing` was placed or started; one that ends on `put_away` was cancelled.
- Readings out of tick order are dropped, and so are readings after the player's death (of that life in Team
  Deathmatch, as for postures; `R6_KEEP_AFTER_DEATH=1` keeps them). An action open at the death ends there.
- The pickup field also holds a few ids of objects that are not the player's (202, Rook's armor, by many
  operators, which is a pickup; 531, Oryx's dash, by defenders of every operator, not understood).

## Observation view model

Each player object links to the player's observation view model, which the HUD channel updates:

```
1B [u64 player object] FB 2C E4 69 [u64 view model] [u32]       ObservationalToolsVM (69E42CFB)
op 22/23 on the view model: B5 9A 8F CF 01 [u8]                  IsObservingObservationalTool (CF8F9AB5)
op 22/23 on the view model: 49 D8 60 4F 01 [u8]                  IsObservingPlayer (4F60D849)
```

The player object is the scoreboard's (see [Loadouts](loadouts.md#loadout-records)); the link property is
`69E42CFB`. A stretch where `IsObservingObservationalTool` (`CF8F9AB5`) is 1 is an `observe` action with `source`
`hud`, a stretch where `IsObservingPlayer` (`4F60D849`) is 1 a `spectate` action. Both cover dead players: a dead player watching the cameras is an `observe`, a dead
player following a teammate a `spectate`.

The HUD also has `~IsReinforcing` (`60A8C6FC`), but only for the recording player; the table's reinforcement is
read for everyone. `IsInPartyChat` (`91EDF2DC`) and `IsCloseToSurface` (`63236075`, Maverick's reticle) were 0 in
every round and are not read.

### Which camera or drone

The view model links to a view model of the tool on screen. There is one per tool and team; most exist when the
recording starts, so their first values are in the prelude, in the same encoding.

```
1A 10 15 2E DB [u64 tool view model] [u32]                        on the player's view model (0 = none yet)
op 22/23 on the tool view model: 3E AA D3 0A 08 [u64 entity]      the camera or drone
op 22/23 on the tool view model: C7 A4 35 5B 04 [u32 kind]        1 map camera, 2 drone, 3 drone put out in the action
                                                                  phase, 4 Yokai, 5 Black Eye, 6 Evil Eye, 7 bulletproof
                                                                  camera, 9 Argus, 10 RCE-Ratero, 13 Kludge, 18 Skopos
```

A map camera is a static object of the map: its spawn record in the prelude has the position and rotation. The
others are in `entities`. The writes of one tick belong together (the flag comes before the tool).

When the recording starts the attackers are on their preparation drones already. Only changes are sent after that, so
the player's own view model has to be read from the prelude too (`[23][u64 view model]`, then `22 B5 9A 8F CF 01 01`).
Checked against the entity each player observes in the controller channel (r6-rec-reverse H-326), 137 Y11S4 rounds,
one check every 120 ticks: 65,608 agree, 496 have no view (short, the flag is already 0), none names another tool.

Where the player turns it is in the controller channel, in their player-list entry: the 8-byte field (mask `0x04`
from Y11S4) is `[f32 yaw][f32 pitch]`, radians, sent when it changes. It is not read from older builds, whose mask
differs. Yaw adds to the heading and pitch to the tilt, about the world's vertical, however the camera is mounted:

| Tool | Resting direction |
| --- | --- |
| map camera | its +Y axis |
| gadget camera on a wall | its +Z axis (the last rotation, sent when it lands) |
| gadget camera on a ceiling | straight down; heading of its -Y axis |
| gadget camera on a floor | straight up; heading not found, `restGuess` |
| drones | the heading of the samples, level |

Checked with the pings players placed while looking through a tool (the ping should be in the middle of the view),
147 Y11S4 rounds: `views` covers every second of `observe`; 168 of 170 pings from map cameras are within 5° (median
0.9°), all 310 from gadget cameras on walls and ceilings (median 0.2 to 0.4°), and no ping from a drone
is more than 15° off its heading. A drone's tilt while it drives is not found: 1 ping in 6 is more than 15° above or
below. The heading of a drone that turns on the spot comes in updates with a rotation and no position. Yokai's tilt
does not fit (median 24° off). Evil Eye on a floor was seen on 3 placements and a Black Eye on 1, too few to
find the heading.

`views` lists each stretch: `username`, `tool`, `kind`, `position` (map cameras), `rest` and `look`.

## Loadout flags

Two booleans of the loadout slot view models, on the [slot object](loadouts.md#loadout-records), are copied to
the loadout item when the last value written for the slot's item is 1:

| Hash | Name | Item field | Seen on (167 Y11S4 rounds) |
| --- | --- | --- | --- |
| `82175732` | `UseAsEquippedWeapon` | `heldAsWeapon` | the shields of Blitz, Blackbeard, Montagne and Clash (gadget slot) |
| `29BDD412` | `HasOperatorGadgetAttachment` | `gadgetAttachment` | the primaries of Nomad, Buck and Kali, and Glaz's OTs-03 |

The reference saw `UseAsEquippedWeapon` only on Blitz and Blackbeard.

## Item ids

The ids are the same in Y11S3 and Y11S4. Names follow the loadout names (`dissect/weapons_generated.go`) where the
game renamed a gadget. "Reference" ids are named in r6-rec-reverse H-448 (operator-only ids by the one operator who
uses them, grenades by the effect after the throw, shared deployables by their HUD icon). "Here" ids were named by
this parser: every use in 167 Y11S4 rounds is by a player whose loadout holds the named gadget, and an
operator-only id by one operator.

| Id | Item | Operator | Source |
| --- | --- | --- | --- |
| 100 | Frag Grenade | | reference |
| 101 | Stun Grenade | | reference |
| 102 | Smoke Grenade | | reference |
| 104 | Nitro Cell | | reference |
| 106 | Remote Gas Grenade | Smoke | here |
| 109 | Cluster Charge | Fuze | here |
| 112 | Black Eye | Valkyrie | reference |
| 115 | Grzmot Mine | Ela | reference |
| 116 | Impact Grenade | | reference |
| 121 | Gu Mine | Lesion | reference |
| 122 | EE-ONE-D | Lion | reference |
| 123 | Candela (thrown) | Ying | here |
| 127 | Prisma | Alibi | here |
| 128 | Proximity Alarm | | reference |
| 129 | Rtila Electroclaw | Kaid | reference |
| 131 | Trax Stingers | Gridlock | here |
| 132 | Mag-NET | Wamai | reference |
| 133 | Impact EMP Grenade | | here |
| 135 | F-NATT Dread Mine | Fenrir | here |
| 200 | Breach Charge | | reference |
| 201 | Deployable Shield | | reference |
| 202 | Armor Pack | Rook | here |
| 203 | Signal Disruptor | Mute | reference |
| 204 | Claymore | | reference |
| 205 | Exothermic Charge | Thermite | reference |
| 206 | Barbed Wire | | reference |
| 207 | Reinforcement | | reference |
| 209 | Shock Wire | Bandit | reference |
| 211 | Entry Denial Device | Kapkan | reference |
| 212 | Active Defense System | Jager | reference |
| 213 | Defuser | | reference |
| 215 | Welcome Mat | Frost | reference |
| 219 | Black Mirror | Mira | reference |
| 222 | Evil Eye | Maestro | here |
| 223 | Candela (placed) | Ying | here |
| 226 | Bulletproof Camera | | reference |
| 228 | Surya Gate | Aruni | here |
| 229 | Hard Breach Charge | | here |
| 230 | Volcan Canister | Goyo | reference |
| 231 | Observation Blocker | | reference |
| 300 | Drone | | reference |
| 301 | Shock Drone | Twitch | reference |
| 302 | Yokai | Echo | here |
| 303 | RCE-Ratero Charge | Flores | here |
| 304 | Kludge Drone | Brava | here |
| 400 | Breaching Hammer | Sledge | here |
| 501 | Cardiac Sensor | Pulse | here |
| 502 | Rifle-mounted gadget (Airjab Launcher, Skeleton Key, LV Explosive Lance) | | reference |
| 503 | Flip Sight | Glaz | here |
| 504 | G52-Tactical Shield (the reference's Flash Shield) | Blitz | reference |
| 505 | Le Roc Shield | Montagne | here |
| 506 | Electronics Detector | IQ | reference |
| 514 | Eyenox Model III | Jackal | here |
| 517 | Adrenal Surge | Finka | here |
| 520 | Jegeo Payload (the reference's Logic Bomb) | Dokkaebi | reference |
| 522 | CCE Shield MK2 | Clash | here |
| 524 | Pest Launcher (seen only as a pickup) | Mozzie | here |
| 525 | HEL Presence Reduction | Nokk | here |
| 526 | Glance Smart Glasses | Warden | reference |
| 531 | Remah Dash | Oryx | here |
| 532 | Gemini Replicator | Iana | here |
| 533 | Banshee | Melusi | reference |
| 535 | S.E.L.M.A. Aqua Breacher | Ace | reference |
| 541 | Kona Station | Thunderbird | reference |
| 543 | Talon-8 Clear Shield | Osa | reference |
| 544 | Razorbloom Shell | Thorn | reference |
| 545 | Kiba Barrier | Azami | reference |
| 554 | R.O.U. Projector System | Sens | reference |
| 555 | SPEC-IO Electro-Sensor | Solis | here |
| 562 | BU-GI Auto Breacher | Ram | reference |
| 563 | Zoto Canister | Tubarao | here |
| 565 | DeathMARK Tracker | Deimos | reference |
| 568 | V10 Pantheon Shells | Skopos | reference |
| 569 | H.U.L.L. Adaptable Shield | Blackbeard | reference |
| 573 | E-HEAL Monitor (the reference's Stim Pistol) | Doc | reference |
| 576 | T.R.I.P. Connector | Denari | reference |
| 578 | Soliton Radar MK III | Solid Snake | reference |

Not named: 564 (kind 9, Fuze, 17 uses), 570 (kind 9, Blackbeard, 5 uses) and 583 (pickup, Solid Snake, 4 uses).

## Checks

On 167 Y11S4 rounds (159 with actions; the 8 others are local custom rounds with at most one tracked player) and 9 Y11S3 rounds:

| Check | Y11S4 | Y11S3 |
| --- | --- | --- |
| uses of an operator-only id by that operator (header operator) | 3,792 / 3,796; the 4 others have that gadget in their loadout (wrong header operator) | 287 / 287 |
| reinforcements followed by a reinforcement, barricade or hatch cover object of the type within 2.5 s | 1,228 / 1,247 (98.5 %) | 59 / 63 |
| deploys that reached `placing` followed by an object of the item's type (or the operator's gadget) | 1,652 / 1,925 (85.8 %) | 98 / 113 |
| drone launches (`release`) with a drone of the type placed from the take-out to 2.5 s after | 462 / 507 (91.1 %) | 26 / 28 |
| throws (`release`) followed by a spawned object of the type | 868 / 1,858 (46.7 %) | 39 / 91 |
| reloads overlapping a HUD reload ([`reloads`](loadouts.md#reloads)), and the reverse | 5,858 / 5,958 (98.3 %), 5,856 / 5,977 (98.0 %) | 279 / 283, 279 / 283 |
| plants matching a [defuser](defuser.md) plant of the same player | 63 / 63 (start median −0.11 s, end +0.26 s after completion) | 3 / 3 |
| `spectate` starting after the player's death | 1,551 / 1,554 | 97 / 97 |
| `observe` (body) overlapping an `observe` (HUD) | 1,541 / 1,962 (78.5 %) | 105 / 126 |
| `observe` (HUD) of a living player overlapping an `observe` (body) | 1,563 / 1,695 (92.2 %) | 107 / 119 |

Throws match less often because grenades leave no object and many gadget objects are created before the throw (in
the opening snapshot, or from a pool); where each throw creates its object the match is close to complete: Gu Mine
132 / 133, Prisma 37 / 38, Candela 20 / 20, Trax Stingers 26 / 26, Kiba Barrier 59 / 61, S.E.L.M.A. 52 / 56,
Remote Gas Grenade 13 / 15. In the other direction, 2,220 of 2,706 owned objects of 24 gadget types created during
the round (82 %) fall inside an action of the owner (reinforcements 1,052 / 1,052).

This also corrected two object names in `entities`: Thorn's asset `A4F06DF2` was typed `Razorbloom Shell` and is her
barbed wire (per round, its count equals her Barbed Wire deploys: 2 in most rounds, none when she carries the
Deployable Shield), and `192E34C1`, typed `Thorn gadget`, is the Razorbloom Shell (its count equals her shell throws).

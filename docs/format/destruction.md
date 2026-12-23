# Destruction

The replay records where projectiles hit surfaces, where explosives and breaching tools went off, and damage on
placed objects. It also records the game's own cuts: every place a wall, floor or object was cut, by which of the
game's destruction inputs, and when an object fell ([Cuts](#cuts)). It does not store the cut shapes: the game
cuts its procedural walls again when it plays a replay. `holes` and their classes below are reconstructed from
the hits and blasts, and their shapes are a model; `cuts` are what the game did.

Code: `dissect/destruction.go` (hit attribution), `dissect/holes.go` (planes, discs, damage records),
`dissect/holeclass.go` (usage classes), `dissect/holegeom.go` (geometric classes, studs), `dissect/blasts.go`,
`dissect/charges.go`, `dissect/gadgets.go`, `dissect/surface.go`, `dissect/realblast.go` (cuts). Event layout: [Events channel](events-channel.md).

## What the replay records

| Source | Destruction hits | Blast event | Damage on placed objects |
| --- | --- | --- | --- |
| bullets, pellets, slugs | yes: one event per impact | no | yes (per-weapon damage types) |
| explosives and breaching gadgets | no | yes | yes, for some (Thermite on reinforcements) |
| Sledge's hammer | no | yes (event of the carried hammer) | yes |
| knife, Aruni's and Skopos's punches, Azami's kunai | no | no | knife damage on barricades and panels |
| Ram's BU-GI, Maverick's torch | no | no class found | yes |

- Walls are static map objects. A wall's ID appears once (when a reinforcement attaches to it), and no per-wall
  damage state exists.
- Melee swings are in the character's animation graph instead ([Melee](melee.md)).
- No destructive event was found for Gonne-6, Brava's Kludge or Deimos's gadget.

## Materials

The hit's class and size name the surface material, not the weapon: 97 % of hits in a 0.3 m cell share one
class + size whatever fired them, the two faces of one wall can differ, and every weapon class produces every
material with the same strength mix.

| Class | Size(s) | Notes |
| --- | --- | --- |
| `5D0A63AC` | 0.22 | most common |
| `5D0A6307` | (0.455, 0.349, 0.188, 0.235), (0.376), (0.169, 0.169, 0.169, 0.941), (0.486, 0.067, 0.067, 1), (0.451, 0.965, 0.439, 0.235) | several size sets |
| `5D0B0364` | 0.376 | strength 0.5 mostly |
| `5D0B0B58` | 0.749 | wood: 30 % within 1.2 m of a barricade |
| `5D0B0558`, `5D0B0BE3`, `5D0A6354`, `5D0B0DC6`, `B68255C8`, `CCB3F91F` | | less common |

Strength (1.0, 0.8, 0.5) follows the material. Hits on surfaces that do not break (concrete, metal) are recorded
too.

## Hit timing

A hit is written 0–12 ticks (up to 0.4 s at 30 ticks per second) before the ammo update of its shot; 0 and 3
ticks are the commonest. All pellets of a shotgun shot share a tick (a median 24 hits).

## Damage on placed objects

Damage to barricades, panels and reinforcements sits in the object's own state update (records up to 400 bytes):

```
... [f32 x, y, z: hit point in the object's axes][20 bytes][u64 source entity][u32 0][4 bytes][u32 damage type] ...
```

The source is a charge entity or a player's character. The hit point's components are within ±5 m.

| Damage type | Source |
| --- | --- |
| `4688197C` | Thermite's Exothermic Charge (on both panels of a reinforcement pair; writes no hits) |
| `F1A5C282` | knife (player within 2 m, no ammo spent) |
| `F1A5C286` | Sledge's hammer |
| `22EBA95E` | Ram's BU-GI |
| `EFAF08C0` | Maverick's torch |
| `30B0CE3C`, `30B0CE3F`, `DC1E1EAD`, `30B0CE39`, `2B315EB2`, `F1A5C23A` | bullet classes shared by many weapons |

`dissect/damage_generated.go` names 25 types after the source dealing 90 %+ of them (mostly breaching tools:
Thermite, Hibana, Ace, Maverick, Kali, Ram, Sledge, Zofia, Goyo, Kiba, Tachanka).

Removal records give exact openings for objects: barricades and hatch reinforcements removed (and when), gadgets
destroyed.

## Blasts

Blast events (layout on [Events channel](events-channel.md#blasts)) give where, when and what, not the opening.
Classes named by the operator present in every round where they occur and by the gadget removed at the spot:

| Class | Gadget | Destroys (from Ubisoft's guides) |
| --- | --- | --- |
| `A8399847` (held) | Breaching Hammer (Sledge) | soft |
| `9163E1EC` | Breach Charge | soft |
| `71FE3FBF` | Hard Breach Charge | hard |
| `2D0283DA` | Frag Grenade | soft |
| `4C0C2C86` | Impact Grenade | soft |
| `54389129`, `1057F817` | Nitro Cell | soft |
| `4C0C2A68` | Claymore | soft |
| `F23CF90B` | S.E.L.M.A. (Ace) | hard |
| `52CE0ABA` | X-KAIROS (Hibana) | hard |
| `B37E9D9D` | Exothermic Charge (Thermite) | hard |
| `3497E57E` | Cluster Charge (Fuze) | soft |
| `953749E8` | Breaching Round (Ash) | soft |
| `2A406A06` | LV Explosive Lance (Kali) | gadgets |
| `8F84DCB7` | KS79 Lifeline (Zofia) | soft |
| `09BEE76A` | Mag-NET detonation (Wamai); owner is the caught projectile's | soft |
| `91F9544B` | RCE-Ratero (Flores) | soft |
| `D3EECB5C` | Volcán Canister (Goyo) | soft |
| `9163F39F`, `4A0CF417`, `FE22F693`, `08FBF45C`, `09CC27C9`, `FF9550EA`, `61BAC58A`, `6C0E50AC`, `510F03BD` | stun / concussion, smoke, Impact EMP, Shumikha, fire, Capitão bolt, Airjab, Candela | none |

Owners are found for 98–100 % of blasts of every class through the gadget removed at the spot, except Flores's
drone, which is owned by operator.

## Attribution of hits

Each hit gets a `source` (player, operator, item, method):

1. **shot**: a decrease of a player's loaded rounds ([ammo](loadouts.md#ammo)) up to 0.4 s after the hit, with the
   hit inside the weapon's cone around that player's view from 0.125 s before the hit to the ammo update: 10°
   (shotguns 16°) or 0.6 m off the view line at short range. The best view relative to its cone wins. The victim of
   a character hit is never its shooter.
2. **entity**: no shot; a gadget removed from 0.2 s before to 1.25 s after the hit within 3.5 m, or sitting within
   1.5 m.
3. **near**: no shot; the player whose eyes are within 2.2 m of the hit and who looks at it within 50°. Mostly the
   first shotgun shot of a round, which has no ammo update before it.

Windows are in seconds, not ticks, because tick rates differ between rounds. On 952 pro rounds 97.3 % of surface
hits are attributed; against the feed killer and against player damage on barricades, about 95 % are right. Most
wrong cases are two players shooting the same spot.

### Hits per source

Every bullet makes **one disc per face** it hits; only pellets make more. The disc radius is the material's, so
the area opened per hit depends on the wall, not the gun.

| Source | Hits per shot (p50 / p90) | Discs per face | Share on floors |
| --- | --- | --- | --- |
| AR, DMR, LMG, hand cannon, slug shotgun | 3 / 6–7 | 1 | 12–30 % |
| SMG, machine pistol, pistol | 2 / 6 | 1 | 16–18 % |
| shotgun (pellets) | 24 / 34 | 7 (3–8 by weapon) | 30 % |

Pellet discs per face: M590A1 8, ITA12L 8, Super Shorty 7, ITA12S 7, M870 7, M1014 6, Skeleton Key 5, SIX12 4,
Bailiff 410 3.

## Holes from hits

Holes are built from projectile hits only. Hits on characters, shields and gadgets are left out.

**Planes.** Hits are grouped by their own normal: walls by the horizontal normal folded onto 0–180° (both faces of
a wall are one plane, within 12°) and the offset along it (within 0.4 m); floors by a vertical normal. Hits within
1.1 m horizontally and 1.4 m vertically of a barricade or Castle panel are left out: those are doorways and windows.

**Discs.** Hits on one plane whose discs touch form a hole; the union of discs is its shape. The disc radius is
the stored radius × `holeRadiusScale` = **0.8**. The scale is fitted on players passing through holes: at 0.8 the
body fits inside 71 % of crossings, and the share rises only slowly beyond it. So a melee-sized hit (0.455 m)
opens 0.36 m, a bullet (0.22 m) 0.18 m, a pellet (0.376 m) 0.30 m.

Bullets and pellets on reinforced panels are dropped. Shotgun holes made before a wall was reinforced are not yet
marked closed.

### Usage classes

Each wall hole gets `class`, `basis` and `evidence` from how players used it in the round:

| Class | Rule |
| --- | --- |
| `rotate` | a track passes through at floor level |
| `vaultRotate` | crossed only with a vault (feet rising 0.25–1.8 m over the floor at the wall); `sill` is the median rise |
| `head`, `crouch`, `foot` | not crossed; looked through from within 2.5 m for ≥ 1 s, or a kill line through it; the median height of those lines above the floor decides: < 0.6 m foot, < 1.3 m crouch, else head |
| `other` | unused holes, floor holes, low holes used by standing players or right beside a doorway |

A crossing counts only when a body column (0.3 m wide, from 0.15 m above the feet to 1.0 m crouched or 1.5 m
standing) lies at least 90 % inside the discs. Crossings beside barricades, and crossings at a spot already crossed
more than 3 s before the hole opened (a natural opening), are ignored. Hand-checked on 56 holes: 88 % of the decided
ones right.

### Geometric classes

`geometry` per wall hole, from the opening alone (union of discs at scale 0.8, rastered at 5 cm, heights above the
floor beside it):

| Class | Rule |
| --- | --- |
| `walkable` | open from at most 0.3 m above the floor to 1.75 m, 0.45 m wide |
| `crouchWalkable` | the same up to 1.25 m only |
| `vaultable` | a sill 0.3–1.35 m above the floor with 0.75 m open above it, 0.45 m wide |
| `head`, `crouch`, `foot` | none of those; a 10 cm opening at 1.25–1.75 m, else 0.6–1.25 m, else 0.05–0.6 m |
| `none` | nothing a body or a sightline fits through |

`fits` is the class of the opening; `class` drops a passable fit to its sightline band when the stud rules keep the
studs. Reconstructed openings are often smaller than the real ones, because the lower part of many walked-through
holes was opened by something without hits (a knife, a punch, a hammer or a charge).

## Studs

Soft walls hold wooden studs. The replay has no stud event: every hit is one disc of the surface's material. The
parser applies rules from the project author's review of match footage, with distances fitted on crossings:

- All shotguns, slugs included, break wall studs from within 4 m.
- DMRs, LMGs, other bullets and the knife never break wall studs.
- Sledge's hammer always breaks wall studs: a hammer impact on a wall within 0.5 m of a hole's plane and 0.75 m of
  its discs marks the hole's studs broken.
- Aruni's and Skopos's punches break studs (not in the replay, so not applied).

## Floors and hatches

Floors are never passable, whatever hits them, except hatches. Floor joists are metal; hatches have wooden studs.

| Floor hole `geometry` | When |
| --- | --- |
| `floor` | a floor or ceiling hole, not on a hatch |
| `hatch` | the hole lies on a hatch (this round's hatch reinforcements plus the map's hatch table) |
| `hatchOpen` | this round's hatch reinforcement was removed, or a gadget opened the hatch |

Hatches are opened by: Hard Breach and Thermite always; X-KAIROS (4 pellets reinforced, 2 soft) and S.E.L.M.A.
(2 reinforced, 1 soft); on an unreinforced hatch, the soft breach charge, impact grenade, KS79, Nitro Cell, frag,
Ash's round, Kali's lance, Flores's drone and the hammer; shotguns from within 4 m, DMRs in 3 shots, LMGs in 12. A
hatch is reinforced when a reinforcement lies on it when the gadget goes off.

## Surfaces

Every destruction event says whether it landed on a wall, a floor (top of a slab) or a ceiling (underside of the
slab above): `surface` and `surfaceBy`.

| Events | `surfaceBy` | Rule |
| --- | --- | --- |
| hits | `normal` | the hit's normal: up floor, down ceiling, else wall; a bullet through a slab writes both faces |
| holes in walls | `normals` | the plane of their hits |
| holes in slabs | `shooters`, else `normals` | floor when most shooters stood above it, ceiling when below |
| placed charges (Breach, Hard Breach, Exothermic) | `rotation` | the removed charge's placement rotation: local +Z is the surface normal |
| other blasts, Sledge's hammer | `height`, `height+actor` | feet levels of all players within 1 m: within 0.12 m of a level is a slab, a ceiling when its maker stood more than 1 m below, else a floor; 0.3 m or more above a level with none within 0.6 m above is a wall; else `unknown` |
| melee | none | no event exists |

Other rotations do not hold the surface: S.E.L.M.A., X-KAIROS pellets, Kali's lance and grenades have +Z up on walls
and floors alike. The hammer event's orientation is always upright; its surface comes from the point's height over
the feet (up to 0.1 m floor, else wall).

## Charge and gadget openings

Charges write no hits, so their openings are added to `holes` from their blasts, with `gadget` set,
`geometry.classBy` "author rule", `geometry.chargeHeight` (the charge's centre above the floor below it) and the
crossings within 0.9 m afterwards. Rules (from the project author; thresholds fitted on crossings):

| Gadget | On a wall | On a hatch | Elsewhere on a slab |
| --- | --- | --- | --- |
| Hard Breach Charge | `crouchWalkable` below 0.9 m, else `vaultable` | opens it | `floor` |
| Exothermic Charge | `walkable`; `vaultable` when placed 1.7 m or higher from a rappel | opens it | `floor` |
| Breach Charge | like Thermite's, but `none` where a reinforcement covers the spot | opens an unreinforced hatch | `floor` |
| Impact Grenade, KS79, Nitro Cell | below 0.35 m `foot`, 0.35–0.6 m `crouchWalkable`, 0.6–1.2 m `walkable`, above `vaultable`; under 0.15 m it is on the floor | | |

Blasts of one gadget on one wall spot (within 1 m along the floor and 2.2 m up) are one opening; their count and
height give the class. "Crouch or vault" means `crouchWalkable` below 0.9 m, else `vaultable`; "walk or vault"
splits at 1.2 m; "peek" is the sightline band at its height.

| Gadget | Opening |
| --- | --- |
| X-KAIROS | up to 9 pellets peek; 10–17 crouch or vault; 18 or more walk or vault |
| S.E.L.M.A. | stacked up the wall (one throw makes 2): 1–2 crouch or vault, from the lowest; 3 or more walkable |
| Sledge's hammer (walls) | 1 swing crouch or vault; 2 or more walkable |
| Skeleton Key (hits) | shells from within 4 m: 1 crouch or vault, 2 or more walkable |
| Ash's Breaching Round | walkable; crouch below 0.5 m, vault above 1.5 m |
| Frag Grenade | a foot hole at most; opens soft hatches |
| Claymore, Cluster Charge, Volcán | peek |
| Kali's lance | peek; about 10 shots crouch or vault |
| Flores's RCE-Ratero | crouch or vault |
| Sens, Smoke | none |

Not in the replay, so not modelled: the knife (peek), Aruni's and Skopos's punches (1 peek, 4 crouch or vault, about
8 walk), Maverick's torch (its cut points are `B2168A7A` effects), Noor's lance.

Known disagreement: players often cross low Hard Breach openings standing, which contradicts `crouchWalkable`. The
stance at the crossing may lag, or the openings are bigger than the rule.

## Cuts

`cuts` and `cutObjects` in each round. The layout follows [SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse)
(MIT), its notes H-402 and H-441 ("RealBlast"), reimplemented in `dissect/realblast.go`.

- An object's update payload starting `60 73 85 FE` holds groups of cuts. A group is either the byte `FE` (the
  object collapsed) or a header naming the input (a u64 content ID) with a 3×3 rotation, then up to 1024 records
  of 40 bytes: position in the object's frame, a flag, a unit direction, a type and a scale.
- Map panels and floors are static spawns (`62 73 85 FE`): the object's position follows at +16 and its
  rotation quaternion at +28 (+32 before Y10S4). Barricades and reinforcements use their entity transform.
  `position` is in the replay's world frame.

| Field | Meaning |
| --- | --- |
| `object`, `on` | the entity cut, and `map` or the placed object's type |
| `position`, `direction` | where, and along which direction (a shot's), in the world frame |
| `source` | the content ID (decimal) of the game's destruction input |
| `scale` | how much of the input's size this cut used: 1 for grenades and charges, 0.1 to 1 for bullets |
| `rotation` | the input's frame in the world frame, when it is not the identity: its rows are the input's x, y and z axes. For charges z points out of the wall and y up. Stored in the object's frame and turned by the object's rotation; a reinforcement's cut and the wall's behind it then agree |
| `type`, `flag` | record fields not yet understood (`type` is a piece index for bullets, `FFFFFFFF` for grenades) |
| `cutObjects[].collapsed` | when the whole object fell |

The inputs live in the game's files, not in the replay: one resource each (type `95216C40`), holding the
strength it breaks with, a box's half sizes and offset (along the cut's `rotation`) or a radius, for bullets how
far around the hit fragments break, and how many chunks of what size the hole breaks into (the layout is in
r6-maps' `src/destruction.rs`).
[r6-maps](https://github.com/nicktstewart/r6-maps) reads them from the player's own installation and writes them
into its levels, so the desktop app's 3D view sizes each cut as the game does ([3D view](../3d.md)). Measured on
Y11S4:

| Input | Cuts with |
| --- | --- |
| impact grenade | a 0.7 m sphere, strength 100000 |
| rifle bullets | fragments within 7 to 17 cm, strength 175 |
| shotgun pellets | fragments within 20 cm, strength 1850 |
| a 0.4 m sphere seen only on soft walls | strength 50000 |
| Exothermic (Thermite) | a box 2.2 m wide, 3.2 m tall and 2.44 m deep, 0.5 m below the charge and 1.08 m into the wall; strength 10000000 |
| Hard Breach Charge | an ellipsoid 1 m wide and tall, 0.25 m into the wall; strength 2500000 |
| S.E.L.M.A. (Ace) | an ellipsoid 1.6 m wide and 0.54 m tall; strength 5000000 |
| BU-GI (Ram) | an ellipsoid 1.5 m across its path and 0.6 m along it, every 0.4 m of the path; strength 1000000 |

An input with half sizes is a box when its radius is its largest half size (Exothermic: 1.22) and an ellipsoid when
its radius is the distance to the box's corner (Hard Breach: 0.8382 for half sizes 0.5, 0.5, 0.45). The
openings of hard breaches are squares with rounded corners all the same: after 254 Hard Breach Charges the nearest later
hit on the panel is 0.53 m from the charge straight up or sideways and 0.67 m diagonally (a circle would give the same
distance), which fits `|x/a|^6 + |y/b|^6 = 1`. After 358 Exothermic Charges it is about 1.1 m to each side and above, with
the corners rounded, and hits go on within 0.25 m of the floor: a low lip of the reinforcement stays.

On a Consulate round, Thermite's cut on the reinforcement and the cuts on the wall behind it share one position
and, once turned into the world frame, one rotation.

On a Theme Park team deathmatch, 2677 cuts landed on 240 map objects and 44 objects fell. Bullet cuts sit within
0.3 m of the replay's destruction hits; impact grenade cuts sit on the blast, about 19 ticks after it.

# Replay format notes

> These notes come from the research behind this parser. Paths under `research/` name the analysis
> scripts and data used at the time; they are not part of this repository. The code in `dissect/` is the
> reference: each rule here points to the file that implements it.

Established 2026-10-27 by differential analysis of decompressed replays (`--dump`), mainly Y11S3
(`Y11S3_Alpha04/9918362`) ranked rounds; movement also checked on Y11S2 (`Y11S2_Alpha04`). Offsets are into
the decompressed data. All integers are little-endian.

## File map

After the header, the decompressed replay is a set of channels. Each channel is a chain of tick blocks:

```
[u32 tick][u32 size][u32 0][size bytes]
```

Consecutive blocks are adjacent, sometimes with a 2-byte gap. `research/format/streams.py` lists the chains. In
R01 of `Match-2026-10-03_14-42-43-44668` (73.0 MB):

| Channel | Blocks | Size | Contents |
| --- | --- | --- | --- |
| Team status | 708 | 76 KB | every player's ID followed by a status byte; bit 0 = alive (`0x21` alive, `0x20` dead); see "Deaths, kill feed and scoreboard" |
| Entities | 6,433 | 62.8 MB | entity records: state updates, spawns, static spawns, removals (below) |
| Events | 3,247 | 1.5 MB | `[seq][u32 hash][payload]` events with entity IDs and positions; includes surface impacts |
| Properties | 6,192 | 7.4 MB | `0x22 [u32 hash] [type] [value]` / `0x23 [u64 entity]` property state (ammo, inventory counts, …) |
| Game events | 6,209 | 0.8 MB | round timer, kill feed, defuser progress, scoreboard |
| Small channels | ~350 | 58 KB | not decoded |

Ticks are not a fixed rate. Between timer markers they usually advance about 215–255 per second,
differing between rounds and between prep and action (one Lair match advances ~30 per second).
Interpolate between timer markers. Event channels nest smaller blocks inside larger ones, so for an
event the nearest preceding header is the precise tick (`tickBefore`), not the outer chain block.

Coincidental headers are common: float data such as `00 80 3F 00` reads as tick 4,161,536. Before the fix
they gave 4,748 empty tracks in 1,245 of 5,404 pro rounds (706 of 839 on Clubhouse): a fake block (tick
4,369,100 and 4 MB, or tick 61,492 and 3.9 MB in a round that ends at tick 57,536) chained onto a real one,
the scanner skipped its size, every entity update inside got the fake tick, and the death trim then cut
the whole track. `findTickBlocks` now

- rejects headers with a tick above the round's last timer marker + 5% + 2,000 (marker ticks above twice
  their 90th percentile are themselves coincidental and ignored; entity updates run at most ~3% past the
  last marker in 25 rounds checked);
- ends a chain at any block over 64 KB (real blocks are under ~32 KB) and scans inside it, and `tickAt`
  takes the innermost block holding an offset.

In some rounds the block holding the opening entity snapshot carries a wrong but plausible tick (18,542
before blocks with ticks 256 and 10). Updates arrive in tick order, so a track sample whose tick exceeds
a later sample's is dropped (`dropOutOfOrder`).

## Entity records

Every record in the entity channel is

```
[u16 ?][u64 entity][u32 length][u32 archetype][length − 4 bytes]
```

with four archetypes (R01 counts):

| Archetype | Records | Meaning |
| --- | --- | --- |
| `60 73 85 FE` | 182,052 | state update: `[u16 flags][fields]` |
| `61 73 85 FE` | 216 | spawn of a dynamic entity |
| `62 73 85 FE` | 135 | spawn of a static map object (IDs like `0x5EE463xxxx`), never updated |
| `63 73 85 FE` | 20 | removal (no body; the block's tick is the time): the entity was destroyed, picked up or expired |

Entity IDs look like `0x00000000F0xxxxxx`.

### State updates

`flags` select the fields present:

| Bits | Meaning |
| --- | --- |
| `0x180` both set | position: `f32 x, y, z` + 4 bytes, first field |
| `0x280` both set | rotation: quaternion `f32 x, y, z, w`, after the position (characters: yaw only) |
| `0x40` | set on drone updates (`0x01C0`, `0x03E0`), never on character updates (`0x01B0`, `0x01B8`, `0x03B8`) |
| without `0x80` | other layouts (`0x0330`, `0x0530`, …); the fields at the start are not the position |

The rotation about Z is `2·atan2(qz, qw)`; characters and drones face along their local +Y axis, so the heading (counter-clockwise from +X) is that angle + 90°. Confirmed in game (a player walking forward) and against the direction of travel: aim heading is a median 16° off it, drones 16°, without the offset 85°. Updates are sent on change, so a stationary player produces gaps. Hold the
last value. Coordinates are metres; z separates floors (Chalet: basement ≈ −3.5, 1F ≈ 0–1, 2F ≈ 4.4).

Character updates also carry two animation bones: `02` then per bone `[u8 0][u32 hash][f32 offset x, y,
z][f32 1][quaternion][f32 1]`, hashes `58988870` then `9B14362C`. They are **not** the aim (see "Aim" below);
until 2026-10-28 the first one was read as the head, which put the aim a median 15° off the victim at kills.

### Aim (2026-10-28)

The view is a camera block in character updates (`dissect/aim.go`):

```
01 A5 F3 B2 A5 01 00 00 00 [f32 ?] [u32 mask] [fields in mask order]
```

Mask bit `0x2`: the view rotation, a full quaternion x, y, z, w; its local +Y axis is where the player looks
(heading = atan2 of its x, y; pitch = asin of its z). Bit `0x8` adds an f32 after it, bits `0x40000`/`0x80000` a
list `[u32 n] n × (35 A2 16 DB 00 00 48 42)` and a property `30 FE 44 A6 [f32]`, and rare bits (`0x40`, `0x80`,
`0x100000`, …) more fields not decoded. The block is sent when the view changes (about half of all updates)
and can end exactly at the record's end; the last value holds. Checks (480 rounds, research/audits/audit_aim.py,
3,110 gun kills, view at the death tick against the bearing to the victim): heading median 1.3° off (p75 2.5°,
p90 4.9°, 29 over 30°); the body heading gives median 1.1° (69 over 30°); pitch against the eye-to-chest
pitch median 2.1° (p90 5.7°) where the heading is within 10°. The old head-bone aim on the same kills: median
15°, 930 over 30°, and its pitch was anti-correlated with the victim's height (victims 15°+ below read a median
+4.6° pitch). The view heading follows the body's heading to within a median 1° (p90 14°: the view leads the
body). Quaternions with NaN components occur; the first build without a NaN check broke the JSON export of 96
of 480 rounds.

The placement update of a deployed object (`0x03C0`, `0x03A0` and similar) holds the full quaternion
and then a byte (`02`, `0E`, …) and `[u64 player ID]`: the placing player. In R01 and R09 every such ID
matched the gadget's operator or the drone's player list; two proximity guesses for the same objects were wrong.

### Stance (2026-10-29)

Character updates are full state records (about 1 kB each). The hash `7C2DB2EC` appears twice in a row
(`EC B2 2D 7C EC B2 2D 7C`), and the f32 60 bytes after its start is the posture: **1 standing, 0 crouched,
−1 prone**, values in between while changing (`dissect/aim.go`, `characterStance`; export: `stance` on every
movement sample, the last value holds). A downed player is also −1; the health state (`downed`, see
"Health, damage and downs") tells the two apart. The offset is the same in every layout and on every pool
map checked (no value outside −1…1 on 3 rounds per map).

How it was found and checked (`research/format/stance_search.py`, 16 Clubhouse rounds with raw updates and 297
rounds of kill-time updates over all maps):

- Search: at 267 gun headshots within 15 m the killer's eye height implied by the exact view pitch
  (victim's head at 1.6 m) splits by this field and no other byte: killer at 0 and victim at 1, median
  eye height 1.12 m; both at 1, 1.58 m; killer at 1 and victim at 0, the victim's head at 1.21 m.
- Speeds with the value held for 0.25 s (16 rounds): standing p99 4.8 m/s (93,582 windows), crouched p99
  3.6 m/s (12,703), −1 while healthy p99 0.82 m/s (471, the prone crawl), −1 while downed p99 0.64 m/s
  (394, the downed crawl).
- Downed: 2,441 of 3,324 updates of downed players read −1, the rest are the transitions in and out;
  healthy players read −1 in 79 stretches on 16 rounds (prone).

Eye heights used by the hole classes (`eyeHeight`): 1.6 m standing, 1.1 m crouched, 0.35 m prone,
linear in between.

The same records hold a movement state u32 (in the layouts of the 16 Clubhouse rounds, 44 bytes before
the marker): 0 idle, 1–4 rising with speed, **5 traversal**: every vault and climb (and the death
animation) reads 5 from the first rise to the landing. Its offset moves between layouts (other rounds
put the speed field there), so it is not exported; vaults are read from z instead (see "Vaults").

### Vaults (2026-10-29)

A vault is in the ordinary position updates (the `0x80` layouts); z is the feet and follows the
animation: it rises linearly onto the obstacle (median 2.65 m/s, p10–p90 1.95–3.3; 0.37 s), holds
exactly on the obstacle's top while the body moves on slowly (0.34 s, under 1.5 m/s), then falls back
linearly (0.34 s) when vaulting over, or stays up when climbing onto it. The plateau is the top surface:
every vault through one hole tops out at the same z to within 2 mm, and a climb onto an object holds the
plateau height afterwards. Typical tops: 0.9 m (window sills, tables), 1.05–1.25 m (holes cut above the
wall's base).

The non-`0x80` layouts (`0x0330`, `0x0530`, `0x0638`, …) are not vaults: they are interactions (placing a
gadget or reinforcement, planting, picking up). Their updates carry no position but a target transform
after `04 60 58 32 02`: world x, y, z, w = 1, then a quaternion; it is zero outside interactions (e.g. the
wall point of a reinforcement, a gadget's spot 1.5 m up a wall). The position holds through them.

Detector (`research/maps/surface.py`; checked by `research/validate/vault_check.py`): z rises by 0.3–1.7 m at over
1.8 m/s, holds for at least 0.12 s at under 1.5 m/s, and the player moves at least 0.3 m. On 16 Clubhouse
rounds it agrees with the movement state 5 for 139 vaults; 44 more have the same z signature (rise 0.9 m,
2.6 m/s, plateau 0.34 s) where the state field is unreadable (layouts that move it), and 53 state-5
stretches with a rise were missed (rises without a clean plateau).

### Objects and 3D from movement (2026-10-29)

Feet z is the walkable surface under the player, so many rounds of tracks map it: `research/maps/surface.py`
collects every alive sample (rappels left out) and the vault tops, `research/maps/surface_plot.py` grids them at
20 cm per floor band against the siegemaps drawing. On all 839 Clubhouse pro rounds (22.2 M samples,
8,409 vaults; images `tmp/holes/club3d_B.png`, `_1F`, `_2F`, `_roof`, `club3d_view.png`):

- Occupancy: cells nobody ever stands in inside rooms are the furniture and wall footprints; on 2F and B
  they match the drawn tables, beds, counters and shelves, and outside they show parked cars and
  containers the drawing leaves out.
- z-surface (most common feet height per cell): split levels inside one floor (part of Clubhouse 1F is
  0.85 m lower), stairs and ramps as gradients, the sloped outdoor ground, and raised spots where players
  stand on objects (a second level 0.3–1.6 m above the cell's floor: a 1.0 m platform, table and counter
  tops on 2F).
- Vault tops: rings around objects players climb onto (a 2F counter at about 1.1 m), lines along windows
  and wall holes; heights over the start floor on 2F: 0.6–0.8 m 413, 0.8–0.95 m 3,295, 0.95–1.1 m 733,
  1.1–1.3 m 1,570.

What it cannot give: anything nobody walks on or vaults (wall heights, ceilings, the shape of tall
furniture, cover players only crouch behind), detail under the 20 cm grid, and areas few players visit.
A usable 2.5-D model (per floor: walkable cells, floor height, stairs, step heights, climbable object
tops, vault sills) is achievable from replays alone; a full 3D model (walls, ceilings, cover geometry,
destructible wall extents) is not. In-game geometry would add exactly that: the pre-fractured wall
pieces (true hole shapes instead of disc unions), materials, cover heights and sight lines. Siege's
assets are in Ubisoft's `.forge` archives; no maintained public tool was found that extracts Siege maps
(community extractors for the same engine family cover other games), and Ubisoft's terms restrict
extracting and redistributing assets. Realistic sources are the replays (this), models built by hand
from footage, or a licence from Ubisoft.

### Ownership (2026-10-28)

`WorldEntity.ownerBy` says how the replay names `owner`. Where nothing does, `owner` stays empty and
`ownerGuess` holds a candidate with its method in `ownerGuessBy`, never presented as the owner:
`nearest` (the closest player within 3 m at placement), `impact` (destruction hits within 0.6 m in the
40 ticks before, each in a tick where exactly one player's carried item has an event: a weapon firing),
`kill` (a gas pipe: the player the feed credits with a Gas Pipe kill within 60 ticks).

| ownerBy | Source |
| --- | --- |
| `record` | the player ID in an update of the entity (the placement update) |
| `holder` | a carried item: its updates hold `[u64 character entity][u64 own entity]` (shields, hammers, weapons, Warden's glasses, …) |
| `operator` | an operator's asset (`dissect/assets.go`, including the effect assets below), and one player plays that operator |
| `playerList` | the `0xF9`/`0xE1` player-list entries (drones) |
| `weapon` | a dropped weapon (kind 250): every player's weapons exist twice from the opening snapshot, the carried one (kind 266, attached to the character) and the dropped twin with the same asset, which falls where the player dies. Owner = the one player carrying that asset; when two players carry it, the owner of a weapon that falls on the same tick and is one of the two |
| `twin` | an object whose asset only one player holds (kind 90 drops of carried kind-94 gadgets, …); when several hold it, the one whose carried object has an update within 2 ticks of the drop's placement (the carried gadget changes in the tick it is thrown: `[flags 0x04C0][..][u64 character]`), if that names one player |
| `source` | an effect whose first position equals, bit for bit, a position of an owned gadget, or whose x, y lie within 5 cm (z within 1.5 m) of where an owned gadget rests when it appears |
| `cloud` | a cell of a cloud (same asset, placed within 64 ticks and 2.1 m of another cell; clouds grow on a 1.4 m grid) whose other cells have one `source` owner |
| `rappel` | a rappel rope (`2312A2FC`) or hook (`23121FFD`): the attacker who hung on it (see "Rappel"). A rope's first world update (its anchor) is bit for bit its hook's first world position; that pairs them (the hook is rope + 4, rope − 4 or further away) |

Effect assets. A gas, fire or spike effect starts at its gadget: a Fenrir gas cloud's centre cell has
the x, y float bits of the F-NATT mine, Tachanka's fire appears within 1 mm of where the canister
landed, Smoke's cloud and Gridlock's spikes at their canister and Trax. Linking effects to gadgets this
way over 433 pro rounds gave one operator per asset every time, and in `tmp/pro.jsonl.gz` each of these
assets appears only in rounds with that operator, so they are named in `assets.go` and owned by
`operator`: `3DD052F0` Fenrir gas, `50FB7BA8` Gridlock spikes, `E0382770` Sens, `A6BEE65B` Grim,
`0FF3F201` Goyo fire, `3D84699E` Tachanka fire, `CB4038CF` Mira, `160A8450` Smoke gas, `3D8472E8`
Capitão, `3DE66209` Dokkaebi, `4ADB4F87`/`8DB0C343` Rauora, and by association only `E7D38DF9` Lion,
`4AE7772E` Skopos, `1DE0BEB4` Buck. Kind-134 `0C1194AE` ("breach") appears bit-exactly at defenders'
gadgets (Fenrir, Jäger, Goyo, Castle) and takes their owner (`source`).

When the replay has no placer ID, and why (25 rounds byte-checked, `research/validate/validate_owners.py` over 433):

- **Map objects.** Unowned barricades sit at 16–26 fixed positions per map in every round (in
  `tmp/pro.jsonl.gz`, 99.9–100 % of them per map at positions seen in half the rounds); player-placed
  barricades carry a `record`. The defuser's updates name whoever carries it; it gets no owner (the
  planter is in `defuserActions`). Solid Snake's death markers (`5B61C856`) with a record name the player
  who died there (423/423 were killed); 336 have none.
- **Carried equipment and weapons** never get a placement update; they are attached to the character
  (`holder`) or have a carried twin (`weapon`, `twin`). 3,870 of 3,913 `weapon` owners were killed per
  the feed; the other 43 are in rounds whose kill feed is empty or incomplete.
- **Effects** (clouds, fire, spikes, kind 122/126) contain no player ID, no character entity and no
  instigator in the events channel; they are owned through the gadget they start at (`source`,
  `operator`).
- **Gadgets thrown or projected** by some operators (Kiba Barrier, Gu Mine clouds, Dokkaebi, Solis,
  Sens, Nomad) often lack the placement update; the asset's operator owns them.
- **Gas pipes** (`F8AE4EE0`, type `gas pipe`, a map object since 2026-10-29): the map's gas pipes
  bursting (kill-feed weapon `1050EF458E`, "Gas Pipe"). A pool of five is created in the opening
  snapshot; each is placed at one of a few fixed spots per map (in `tmp/pro.jsonl.gz` 85–98 % of them in
  1 m cells seen 10+ times on Bank, Border, Clubhouse, Fortress, Kafe, Lair, Nighthaven and Villa) 6–11
  ticks after shotgun pellets, bullets or melee hit that spot, and removed 100–400 ticks later. Of 29
  Gas Pipe kills over 5,404 rounds, 18 fall within ±50 ticks and 1.4–4 m of one. No record names a
  player; `ownerGuess` carries the shooter (`impact`) or the credited killer (`kill`). Fire
  extinguishers do not appear among the placed entities (static map objects, archetype `62`, are not
  exported).
- **Still without an exact owner** (433 rounds on 2026-10-29, 51,952 entities, after the fixes below):
  24 entities (0.05 %): `61FE5B05` (11; five spawned together mid-round, placed later at varying spots,
  no operator association), 9 kind-90 `802CD159` drops whose carried twins two players hold and neither
  or both update in the drop's tick, 4 ropes. Before (main at `e531cb6`): 1,053 player-related entities
  (2.0 %): ropes not paired with their hook (515; the code assumed hook = rope + 4), `F8AE4EE0` (433,
  now gas pipes), kind-90 drops (84), dropped weapons in Skopos rounds (10: her carried weapons hang on
  her shells, which the holder search did not count as her bodies), `61FE5B05` (11).

Removal records are the archetype alone (length 4): the removal time is the tick of the block holding
the record. The u32 after it, read as the tick before, is the next block's tick when the record ends a
block (one tick off) and the next record's entity ID otherwise (ticks like 4,028,052,141).

`ownerBy` on the same 433 rounds, main (`e531cb6`) → 2026-10-29: rappel 4.2 → 5.2 %, twin 1.0 → 1.1 %,
holder 4.3 → 4.3 % (+24 Skopos weapons), unowned player-related 1,053 → 24; gas pipes 433 (217 with an
`ownerGuess`: 216 `impact`, 1 `kill`). Checks: every operator asset owned by that operator's player
(16,652 `record`, 7,118 `operator`, 573 `holder`); 3,920 of 3,956 `weapon` owners killed per the feed
(the 36 others in rounds whose feed is incomplete).

Accuracy (433 rounds, 2026-10-28): 16,642 operator gadgets with a `record` all belong to that operator's player,
as do 7,151 `operator` and 542 `holder` owners of operator assets; 8,682 barricades, reinforcements,
hatch covers and drones with a `record` are on the right side (defenders' drones are Skopos's). The
`nearest` guess, scored on entities whose owner the replay names, is right 82 % of the times it answers
and wrong 18 % (worse for thrown objects: 11.7 % right, 14.9 % wrong on `operator` gadgets), which is why
it is no longer an owner. `ownerBy` over the sample, before → after: record 49.7 → 49.7 %, operator 5.1 →
13.8 %, weapon – → 7.5 %, holder – → 4.2 %, twin – → 1.0 %, source – → 0.3 %, nearest 12.5 → 0 % (0.8 %
keep an `ownerGuess`), none 32.6 → 22.6 % (of which map objects 17.1 %: default barricades, the
defuser, death markers without a record).

### Team roles

Every competitive player picks an operator of their side, so `resolveTeamRoles` (`dissect/header.go`)
votes with all players' operators (Recruit and unknown abstain); the header's per-player `alliance` (3
attack, 4 defense, 0 when not recorded) decides only when no operator votes. Over 433 sampled rounds the
roles agree with every player's operator, with alliance wherever it is recorded, with spawn positions
(attackers' first positions farther from the round's reinforcements: 386 ok, 0 wrong, 47 undecidable)
and with the defuser planter (84 ok, 0 wrong) (`research/validate/validate_roles.py`). Over the 5,404-round corpus
only one round lacked roles: a truncated CNL Border round with no player records, where the old code
derived roles only at the 10th player record. Clubhouse rounds do have roles; what they lack is defender
tracks (26 of 48 sampled Clubhouse rounds are undecidable by spawn, mostly because one team has no
track), a movement issue.

### Spawns

```
[u64 entity][u32 length][61 73 85 FE][u64 entity][u32 0][f32 x, y, z][8 bytes][f32 qz, qw][u8]
[u64 sibling entity][u32 n][n × u32 tag][u32 asset][u8]...
```

Objects created in an inventory sit at (0, 0, −100) until deployed; the first real position is the
placement. The spawn record length groups classes (`kind`): 478 character, 154 drone, 130 surface
objects (barricades, hatch covers, reinforcements, Castle panels), 142/146/150/138/126/122/114/110/90
gadgets and projectiles, 250 dropped weapon, 94/98/262/266 weapons and attachments carried by players.
`asset` identifies the type.

Asset names come from `research/generate/name_assets.py` over 104 rounds: an asset belongs to an operator when
that operator was in every round it appeared in (3+ rounds) and it was placed next to them. The table
is `dissect/assets.go`. Shared types: `9933C177` defuser; `8C0910xx` barricades; `8C09105A` hatch cover
(the only kind-130 asset placed flat; it is the hatch reinforcement, see "Hatch reinforcements" below);
`4D70xxxx` wall reinforcements (all 490 checked stand upright; a panel's position is its bottom-centre on the defenders' face, about 0.2 m
off the wall's centre, with local X along the wall, Y up and Z through it, confirmed by a Thermite charge whose
hit points on both panels map to the charge's exact x and z); `206C5Fxx` Castle panels (placed at the exact positions of
barricades removed seconds earlier); kind-154 `FC174xxx` and others are drone skins. `5B61C856` appears
where each player dies, only in rounds with Solid Snake.

Over 5,404 pro rounds every hand-named asset matched the operator of the players who placed it, and
`research/generate/gen_assets.py` attributes 176 more (`dissect/assets_generated.go`): an asset is an operator's when
90%+ of its owned instances (5+) belong to that operator's players. What stays unnamed is mostly ownerless
effects (smoke clouds and fire lasting 12–20 s, projectiles lasting ~0.2 s).

## Hatch reinforcements (2026-10-30)

The entity the export calls `hatch cover` (asset `8C09105A`, kind 130) is a defender's **hatch reinforcement**:
`owner` is who reinforced it, `placed` when, `removed` when it was taken off (rarely written: a Hard Breach on it
leaves `removed` empty, so take the opening blast or `hatchOpen` hole on it as the end). Soft hatches have no
entity. The type name stays `hatch cover` so older corpora and scripts keep working. Checked on every round of the
corpus (`research/vertical/hatches.py`, 5,356 rounds of 9 maps):

- Budget: wall panels + covers placed by the defenders are at most 10 (the team's reinforcements) in 4,876 of
  5,356 rounds (91 %); 807 of the 1,789 rounds with a cover use exactly 10. Of the 480 rounds over 10, 408 have
  10 or more wall panels by themselves (343 with no cover at all), so the excess is in the wall-panel list
  (e.g. panels listed twice); only 72 exceed 10 because of covers.
- Place: 3,706 of 3,745 covers lie on the hatch table (`mapHatches`, with the author's 10 added hatches); the owner stands on the hatch's floor
  0.8 m from it (median; 3,736 of 3,740 on the same floor) when it is placed: hatches are reinforced from above.
- Passage: 1,075 falls through a hatch while a cover is on it; 1,046 (97.3 %) come after a reinforced-hatch
  breacher opened it (Hard Breach 596, X-KAIROS 415, Thermite 29, S.E.L.M.A. 6); 29 have none recorded
  (Maverick's torch has no blast). 4,903 falls through hatches without a cover: 4,896 (99.9 %) with no such
  breacher, opened by gunfire 4,639 times and the hammer 21 times.

So `hatchReinforced` (`dissect/gadgets.go`) now counts covers too (until removed), and soft-hatch gadgets no longer
open a reinforced hatch. Confidence: high (no VOD check). Per round: `tmp/vertical/hatch_reinforcements.json`
from the script.

## Player ↔ entity

Player lists before the entity channel are chains of entries, one per player per update:

```
[u64 player ID][u8 type][u8 mask][header rest][fields selected by mask, in this order]
  header rest: [0xFF], or [u8 slot][u8][0xFF] when type has both 0x08 and 0x10 (0x39, 0xF9)
  mask 0x01:   [u8][u64 entity]   drone slot (one more u8 before the entity when type has 0x80)
  mask 0x10:   8 bytes            not decoded
  mask 0x04:   [u64 entity]       character slot: the body the player controls; 0 = cleared
  mask 0x20:   after the character slot, not decoded
```

Mask bits 0x02, 0x08, 0x40 and 0x80 never appeared with a character slot. Type bit 0x01 is set when the
slot holds a body (`0x21`, `0x39`, `0x61`, `0xE1`, `0xF9`) and clear when it is emptied (`0x20 04` /
`0x22 04` with entity 0, at death). Common forms: `21 04 FF [character]`, `39 14 0N 01 FF [8][character]`,
`61 05 FF [u8][drone][character]` (an attacker's prep drone and body in one update at the end of prep),
`61 15 FF [u8][drone][8][character]`, `F9 01 00 01 FF [u8][u8][drone]` (prep drone), `E1 01 FF ..`
(a drone deployed later).

**Y11S4 (2026-12-02, one ranked match on Border, 6 rounds).** The mask was renumbered: `0x01` is now the
character slot and `0x04` the undecoded 8 bytes, which come before it. Forms: `21 01 FF [character]`,
`39 01 0N 0x FF [character]`, `39 05 0N 0x FF [8][character]`. Entries with mask `0x00` (`61 00`, `60 00`,
`79 00 0N 00 FF`) carry an entity right after the header that was never the player's character (drones).
`bodyLinks` reads the layout of the replay's version first (Y11S4 from code version 10050079, the
first Y11S4 build seen; the last Y11S3 build seen is 10048442). Only when that leaves a header player without a body
no one else names does it try the other layout, and it keeps that one only if it links more players. Y11S3 rounds read
unchanged (41 local and pro rounds byte-identical), Y11S4 rounds link 9 of 10 players by slot. The tenth is the
recording player, whose entries start `01 01 [character]` with no header; the fallback finds the same body.

The parser (`dissect/bodies.go`) takes the character slot as the player's body. Over all 5,404 pro rounds
no slot body belongs to two players and every tracked body is the slot body (see below).
Players without a decoded slot fall back to the older heuristic (the entity after the player's ID with
the most character position updates), which skips listed bodies and entities spawned as another class
than the listed bodies (it linked attackers to their prep drones).

Skopos is never her own body: the character slot names one of her two shells (kind 482, asset
`2472B3A5`) and switches between them as she does, for example tick 1 shell A, 259 shell B, 5848 shell A,
10848 cleared (her death); the shells move exactly in those intervals. Shell updates carry the drone bit
0x40. Her track follows the controlled shell: `bodies` lists both and each sample's `entity` says which
one. The shells also stay in `entities`.

A listed body with no position update (an attacker who had not moved when the recording ended) gets one
sample at its spawn position and `static: true`.

Player IDs come from the header's `playerid` properties. The player records repeat them only in the
`[EE D4 45 C8][08][u64]` field (it matched the header ID for all 200 players checked); the field right
after the profile ID is `[22 C7 A4 35 5B][04][u32 0]`, which the parser used to read as an 8-byte ID.
That mattered in `Match-2026-08-15_18-07-27-32928-R01`, whose header lists only team 0: all five team-1
players got the same bogus ID and no track.

Checked against deaths: the character's last update falls 2–12 s after the kill-feed time (the body
keeps updating), and the order of last updates matches the kill order.

Ruled out: the u64 directly before a `0x1FFC` full-state record is often a player ID, but it belongs to
the previous record and pairs players with the wrong entity. The `0x39` slot byte is not the player's
index in the header team (83 of 100).

### Players without a track

`research/validate/validate_tracking.py --all --bytes` over all 5,404 pro rounds (54,005 player-rounds), 2026-10-28:
53,850 players (99.71%) have a track with samples. The character slot of every tracked player is the
body the track follows; no two players share a body; no character-class entity with 20+ position updates
is left without a player; every defender's body appears with the recording's first prep samples and
every attacker's at the end of prep, never within 5 m of a defender. 106 single steps of 2.0–2.9 m faster
than 10 m/s remain in 29 rounds (none over 3 m; often several players at the same ticks right after prep
starts), which look like position corrections, not link errors.

Before these fixes 388 players had no track and 4,748 more had a track with no samples:

| Cause | Players | Now |
| --- | --- | --- |
| Death trim on wrong ticks from coincidental tick blocks (see "File map") | 4,748 empty | tracked |
| The old heuristic missed the character slot, mostly when it follows the drone slot (`61 05`/`61 15`/`61 25`/`61 35`) | 131 | tracked |
| Skopos: her slot names her shells, whose updates carry the drone bit | 92 | tracked through the shells |
| Header without team 1, bogus record IDs (`Match-2026-08-15_18-07-27-32928-R01`) | 5 | tracked |
| Body never sent a plain position update (round ends at action start); only `0x1FFC` full-state updates | 5 | tracked |
| Prep-only recording: the file ends during prep (timer markers 44 down to ~15, no action phase), attackers have no body yet, only their drones move | 134 in 27 files | no body exists |
| Never spawned: attacker without any character slot entry or kill-feed row, one body fewer than players, only their prep drone in the file | 11 in 8 rounds | no body exists |
| No entity stream: `Match-2026-09-04_14-48-45-5472-R11` decompresses to 344 bytes | 10 | no data |

The rounds with empty tracks included 706 of the 839 Clubhouse rounds. The fixes also moved 193 tracks
that the old heuristic had put on a drone, gadget or dropped weapon (spawn kinds 154, 146, 122, 110, …) to
the player's character or Skopos shell.

## Round clock

`1F 07 EF C9 04 [u32 whole seconds]` is the timer shown in game, followed shortly by
`22 18 37 46 6C 04 [u32 milliseconds]` (property `0x6C463718`), the precise remaining time. Kill events
carry the same property. Countdowns restart for prep (45 → 0) and action (180 → 0); a plant switches to
the 45 s defuser timer (the action timer jumps down, e.g. 64 → 44). A plant completing as the action
timer reads 44 shows no jump, so the plant tick from the defuser progress splits the clock too. A lone
`0` marker sits near the start of the file, a marker in the header can get a wrong tick (the longest run
of increasing ticks is kept), and when a round ends early the timer drops straight to 0.

Kill feed `timeInSeconds` is the whole second of the precise timer at the death tick (kill at 145.29 s
reads 145); after a plant it is the defuser timer. Marker N is sent when the precise timer is just under
N+1 s, so interpolating markers read about 1 s low; the clock now interpolates the precise timer
(`dissect/clock.go`) and keeps the markers as a fallback; see "Deaths, kill feed and scoreboard".

### Plants that complete after 0:00 (2026-10-31)

A plant takes 7 s. One started with less than 7 s on the action timer keeps running after the timer reaches
0:00: the precise timer's readings stop at about 0.03 s (its 0 readings are not kept), the round goes on, and the
defuser timer starts at 45 s on the tick the plant completes, up to 7 s later. The broadcast shows 0.00 in that
window. 75 of the 1,148 completed plants in the corpus cross 0:00; 24 of those rounds have kills in the window.

Rules (`dissect/clock.go`, `roundClock.at` in `dissect/movement.go`):

- `time` (seconds since the action began) never decreases over the ticks of a round. Between 0:00 and the plant
  it runs on by ticks; the tick rate across the window comes from the plant's own progress (its seconds left
  count down in real time), else the mean of the timer's rate over the last and first 60 readings around it (the
  rate can differ by 15 % across the window). The planted phase starts at the plant tick's real time
  (`plantElapsed`), so the defuser phase's `time` is the action time before the plant + 45 − defuser timer.
- `phase` stays `action` and `clock` reads 0 until the plant tick; the plant's `end` is in the action phase, as
  for plants completed before 0:00.
- `clock` never goes below 0: past the end of any countdown (time out, a plant cut short at 0:00, the defuser
  timer at 0, the round's end) it reads 0 while `time` keeps running by ticks. Before, it extrapolated below 0.
- Between two countdowns (prep's last reading to action's first, 1–60 ticks) `time` runs linearly from one to
  the other: the two extrapolations disagreed by up to 0.1 s and made `time` step back for a tick in about 1 %
  of rounds.
- No other stall: over 1,133 rounds no timer reading repeats for more than 10 ticks in any countdown.
- A jump that is not a phase change: a stray reading (often 44.836 s at tick 1536) split a countdown in two. In
  40 rounds it split the action countdown and the second part became a "planted" phase without a plant, its
  length its first reading rounded up: every later `time` was up to 0.84 s late. In 60 rounds it split prep (prep
  times off by up to 36.65 s) and in 9 the defuser countdown (post-plant times off by up to 5.16 s). A countdown that picks
  up again at or just below its last reading (no more than gap / 20 ticks per second + 0.5 s lower), with no plant
  in between, now continues the one before. Over the 200 rounds whose times moved, a planted phase appears exactly
  when a plant completed.
- `research/scout/detect.py` timed deaths from their timer reading: a death in the window read the action timer's
  last reading (0.03 s, so 179.97 s; before the fix the planted phase's 45 s + 180 s). Where the timer has stopped
  (reading below 0.1 s) it now takes the death tick through the samples, as the other pipelines do.

Before the fix the window went to the planted phase, extrapolated back from the defuser timer: `time` fell from
about 179.97 to 180 − the stall (Border R09: 178.81) and climbed back to 180.0 at the plant; the plant's `end`
read 180.0 (68 of the 75; crossing plants' length median 4.53 s, as low as 0.10 s) and the whole defuser phase
read early by the stall (0.6 to 6.9 s). After: crossing plants last 6.95–7.0 s like the others and the defuser
phase matches the broadcast (`research/validate/clock_zero_check.py`).

Broadcast check (EWC 2026 livestreams; each round's offset taken from the broadcast's own action timer, which
shows hundredths below 10 s and whole seconds, floored, above; predicted defuser readout 3 s and 15 s after the
replay's plant completion should be 42.00 and 30.00):

| Round | Stall | Old time: +3 s / +15 s | New time: +3 s / +15 s |
| --- | --- | --- | --- |
| Day 10 Border R09 (FURIA–FaZe) | 1.16 s | 43.20 / 31.24 | 42.03 / 30.09 |
| Day 10 Lair R01 | 1.54 s | 43.58 / 31.57 | 42.03 / 30.02 |
| Day 9 Consulate R09 (FaZe–Geekay) | 5.20 s | 0.00 (action timer) / 35.23 | 42.05 / 30.03 |
| Day 4 Lair R11 (FaZe–Virtus.pro) | 6.00 s | 0.00 (action timer) / round over | 42.01 / round over |
| Day 10 Lair R12, plant before 0:00 (control) | none | 42.10 / round over | same |

Kill feed `timeInSeconds` and `matchFeedback[].clock` / `deaths[].clock` read the precise timer directly
(`timerAt`) and do not change: kills in the window read 0. Their feed order was already right (placed by replay
position).

## Defuser

Established 2026-10-28 over the 2,185 pro rounds with a defuser action (`research/validate/validate_defuser.py`).

**Who plants and disables is in the replay.** The game-events channel uses records
`23 [u64 object]` followed by properties `[u32 hash][u8 length][value]`, each later property prefixed by
`22` (`1B [u64 object]` records carry `[u32 hash][u64 reference]`). Every player has a slot object that
names its player and points at the player's interaction object:

| Record | Property | Value |
| --- | --- | --- |
| `23 [slot]` | `C845D4EE` (8) | header player ID (also `D09B508A`, 36 bytes: the profile UUID) |
| `1B [slot]` (Y11S4) | `CE91504C` (12 bytes, then `22` and `C845D4EE`) | Y11S4 opens the slot record with this property; the player ID follows it (`slotOfPlayerProp`) |
| `1B [slot]` | `CA8DC027` | `[u64 interaction object]`; reassigned at prep and at action start |
| `23 [interaction]` | `E9068CE5` (4) | kind: 0 plant, 1 disable, 2 idle |
| `23 [interaction]` | `EB7FA3E9` (4) | progress, f32 1 → 0 |
| `23 [interaction]` | `D958C8A9` (n) | seconds left as text ("6.980"; empty when idle) |
| `23 [interaction]` | `484CB451` (8) | a defuser handle (`0x65000000_000493xx`): set on the actor's object when an attempt starts, and on every defender's object the moment a plant completes |

The progress runs only on the acting player's own object, so slot → interaction object → player ID names
the planter or disabler exactly (`playerBy: "interaction"`). An attempt starts with the kind set to 0 or 1,
and ends with kind 2 (that record still carries the last value) or a cleared value.

- **Completion.** A plant completed when the defuser handle is set on the defenders' objects at its end.
  The last value is not enough: a planter killed with 0.051 s left gets no handle and the round went on.
  A team without players (a solo custom game, Y11S4) never receives the handle, and no completion row is
  written to the kill feed; there a plant is completed when its time left falls below 0.1 s.
  A disable completed when it reached 0, or got below 0.1 s and either was never released or is the
  round's last attempt (a completed disable ends the round: its last frame can read 0.001 before the idle
  record, and some recordings stop before the "0.000" frame).
- **Pitfalls.** Half the progress values are the record's first property, without the `22` prefix: the
  old `22 A9 C8 58 D9` scan missed them (including most "0.000" frames). Idle records can repeat the last
  value of a finished attempt, and a lone "0.000" can follow a plant's idle record by a few ticks; neither is
  an attempt.
- **Carrier.** The defuser item (asset `9933C177`, the spawn that ever reaches the world; the round's other
  defuser-asset spawns stay at (0, 0, −100)) names its carrier in its own entity updates: `02 [u64 player ID]`
  in flags `0x0260` (assigned at the start) and `0x05E0` (picked up). A world position ends the carry:
  `0x17A0` then falling `0x0180` updates for a drop, `0x03C0` (Y11S3) for the placement when a plant
  starts. A carrier picking it up again sends `0x05A0` at (0, 0, 0), or `0x0380` at (0, 0, −100) after an
  interrupted plant, without an ID (the field is only sent when it changes); the same update right after
  the last carrier's death clears the defuser at the round's end and is not a pick-up. Output:
  `defuserCarriers: [{player, from, to, ended, at, rest}]`, with `ended` one of `dropped`, `planted`,
  `plant interrupted` (the defuser then lies placed; replanting it needs no pick-up) and `rest` where a
  dropped defuser came to rest.
- **Feedback.** With interaction objects the match feedback's plant and disable entries are rebuilt from
  the attempts (one start per attempt, one completion per completed attempt), placed among the kills by
  their position in the replay (feed times restart at the plant, so time alone misorders them). The legacy marker code
  inferred those names (alive players, timer aliases) and invented disable completions; it now runs only
  for replays without interaction objects (none in the pro pool), with the nearest-player guess
  (`playerBy: "nearest"`) as the last resort.

**Validation** (`research/validate/validate_defuser.py` over the 2,185 pro rounds with a defuser action; no round
with a DefusedBomb or DisabledDefuser outcome lacks one, and a full pass over 1,560 rounds found no attempts
in rounds the old parser had none for):

| Check | Result |
| --- | --- |
| attempts named from the interaction object | 3,213 / 3,213 |
| actor on the acting side (attackers plant, defenders disable) | 3,213 / 3,213 |
| planter = the defuser's carrier when the plant began | 2,731 / 2,731 (one replanting of a placed defuser and one replay whose entity blocks do not chain have no carrier) |
| actor within 2 m of the defuser for the whole attempt | 2,982 / 2,990 tracked; the 8 are track gaps (the actor's last sample is up to 15 m away and seconds old) |
| completed disable → defenders won | 264 / 264; every DisabledDefuser round has one |
| completed plant, no completed disable → attackers won | 884 / 884; every DefusedBomb round has a completed plant |
| plant on a floor of its site (z band of the floor named in the site) | 2,733 / 2,733 |
| plant nearest to plants of its own site on that floor | 2,723 / 2,728 checkable: 2 Border plants 0.9 m apart across the Tellers/Workshop boundary, 3 with an unmapped localized site name |
| carrier on attack | 4,782 / 4,782 carries |
| drop at the carrier | 1,547 / 1,611 within 2 m, 33 at 2–3 m (thrown), 30 where the carrier's track is stale, 1 at 3.1 m |
| pick-up at the defuser | 2,414 / 2,435 within 2.5 m, 6 at 2.5–3.5 m, 15 stale tracks |
| carrier alive while carrying | 4,728 / 4,730; 2 drops come 3–4 s after the kill-feed entry |

Interrupted attempts (1,801): 695 end with the actor's death, 391 with the end of the round, 571 are let
go by a player who lives on, 144 have no later movement to tell (no track, or stationary).

Against the old parser (3,187 attempts): it attributed 1,848 from its inferred feed names (200 wrong) and
1,339 by proximity (179 wrong); 36 "completed" plants and disables did not complete (planter killed at
0.051 s, 0.019 s …; the action timer kept running), 6 "disables" were plants after an interrupted plant it
had counted as completed, and one was a phantom one-frame disable. Its plant and disable feed entries
carried names inferred by the marker code, not read from the game: wrong for 200 of 1,690 plants.

## Deaths, kill feed and scoreboard (2026-10-28)

Y11S2+ (all pro rounds). Code: `dissect/deaths.go`, `dissect/scoreboard_rows.go`; validation:
`research/validate/validate_deaths.py`.

### Kill feed rows

A feed row is a replicated object in the game-events channel:

```
23 [u64 row entity] 59 34 E5 8B 04 [u32] then properties until a byte other than 0x22/0x26
22 [u32 hash][u8 n][n bytes]              value: u8, u32, u64, or a string of n bytes
26 [u32 hash][u32 index][u8 n][n bytes]   list element
```

| Hash | Value |
| --- | --- |
| `BA3C13D9` | killer username (empty: a death without killer, or an unnamed player, below) |
| `700F19AC` | victim username (empty for an unnamed player) |
| `70DE98C1` / `507B2E78` | killer / victim team index + 1 (equal: team kill) |
| `4EA45BC3` | u8 headshot |
| `65DD6CF8` | u64 weapon or gadget hash |
| `B616D882` / `D79D9D41` | killer / victim operator icon: the header's `roleImage` (checked on Villa R01 only) |
| `37BF3E90`, `0B64ADA5`, `5BC4BC84`, `8F0292B5`, `41B24805`, `7F29E296` (f32 5.0), … | display state; `5BC4`, `8F02`, `41B2` change when the row is re-sent |

Unnamed players (2026-11-12): some Y11S3 players have an empty `playername` in the header, and their
player record, its two later name fields, the feed rows and the "has found the bombs" messages carry the
empty string too; no other string in the header, the gap before the first zstd frame or the decompressed
stream names them (checked in Match-2026-11-10_22-02-46-22064 and 22-43-35-22064 against the all-named
21-25-45-22064). In their feed rows the empty side still has its team, while a death without killer has
killer team 0 (APAC-N 2026-09-05 Dplus KIA v RRX game 3 R03), so a row with an empty name and a team is
the unnamed player's kill or death; the reader records it under the username "". Two unnamed players in
one round would share that key.

A row is sent again whenever its display fields change, so a kill is the first appearance of a row
entity. The old reader searched 160 bytes after `22 D9 13 3C BA` for header usernames and set the
headshot flag to false for every Y11S2+ kill; it also dropped team kills.

### Timer

The precise timer is property `6C463718` (`[0x23][u64 timer entity]` or `[0x22]`, u32 ms) on nearly every
tick; it counts prep, action and the defuser timer, and drops to 0 at round end. The whole-second marker
`1F07EFC9` N is sent when the precise timer is just under N+1 s (219 of 224 markers in Villa R01 are within
0.05 s of N+1), so `roundClock`, which treats marker N as N.0 s, reads about 1 s low: movement samples'
`clock` minus the precise timer at the same tick is median −0.95 s (p5 −0.99, p95 +0.36) over 2,606 deaths.
The samples' `time` (elapsed since action start) divides ticks by one median rate, but the rate changes
within a phase (Villa R01: 44.6 ticks/s for the first 137 s of action, 29.4 after), so it is off from
180 − timer by more than 3 s for 836 of 2,606 deaths (median +2.1 s, p95 +23.7 s); over all 5,390 rounds
the same: clock median −0.95 s, elapsed off by more than 3 s for 13,932 of 33,513 deaths.

Fixed (`dissect/clock.go`): the clock interpolates the precise readings (one per tick, the lowest),
split into countdowns where the timer jumps up, jumps down by more than 3 s, or at the plant tick; the
countdown starting highest is action, the one before prep, the one after planted. Elapsed time is the
action length (its first reading rounded up, 180 s) minus the timer; prep counts down to 0; after a plant
it is the action time before the plant plus 45 s minus the defuser timer (from the plant tick, which can come after 0:00: "Plants that complete after 0:00"). On the same 420 rounds, the last
movement sample at or before each death minus the precise timer at the death is median +0.03 s (the
sample is slightly earlier), and elapsed minus (180 − timer) median −0.03 s, within 1 s for 2,442 of
2,562 deaths; the rest are samples more than 1 s before the death (stationary players).

`timeInSeconds` of a kill is now the whole second of the precise timer at the death tick. The old value
was the last whole-second marker read before the row in byte order; for the round-ending kill that was
the drop to 0 (214 of 2,862 kills read 0; their real timer was median 29.7 s, p5 3.1 s).

### Team status

`[u32 tick][u32 size][u32 0] [u8 count] count × ([u64 player ID][u8 status][u8 flags][u8 FF][extra])`;
status bit 0 alive (`21` alive, `20` dead, `22` at the death, with flag `04` on the death entry).
Status bits `40`/`80` add fields after `FF` (`[u8][u64 entity]`, 8 more bytes with flag `10`), so
entries are found by player ID. Flag `20` (`2120`) shows on living players and is not a down (DBNO) state.
The flip lags the death: median 0.38 s, p95 2.0 s; it is missing for 298 of 2,870 deaths, 239 of them
the round's last death.

### Scoreboard rows

Each player object has a stat row:

```
1B [u64 player object] EB 21 9B 38 [u64 stat row]              link; the totals before the round follow it
1B [u64 player object] 27 C0 8D CA ... 22 07 94 9B DC [n][name]  (within 256 bytes) the player's name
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

Values are match totals; the round's change is end minus start. The totals before the round sit right
after the link record, where `tickBefore` gives meaningless ticks (they were sometimes sorted after the
round's updates). The death total rises on the death tick; the kill total rises on the same tick for the
credited player. Score changes are exported as `scoreTicks` ([tick, change]): +100 a kill (+20 headshot), +75
an assist (the finisher of someone else's downed player gets it on the death tick), +10/+5/+2 utility and
spotting events, round-end bonuses; a down scores nothing when it happens.

The old marker-based reader (`readScoreboard*`) attributed values by searching nearby bytes: on 30 rounds
its score differed from the row for 19 of 299 players (one read 4294967291, a negative score as u32)
and its round assists for 63 of 299.

### Death tick

Three signals: the feed row's tick, the scoreboard death total rising, and the status flip. The death
tick is the feed tick, or the scoreboard tick when it is earlier by at most 3 s (the feed row is 0–1
tick after the scoreboard for 2,573 of 2,870 deaths and up to 3 s later for 128, when several rows queue);
tracks end there (`deathTick` on the track, `deaths` in the export; `R6_KEEP_AFTER_DEATH=1` keeps the
rest for research). After death the body keeps sending updates for median 3.0 s (p95 9 s) and drifts
median 0.9 m (ragdoll), and the head-bone aim keeps changing, so neither stopping nor freezing marks the
death.

### Validation on 420 rounds

`validate_deaths.py`, 420 rounds round-robin over 8 leagues and their events (all 10 pool maps), against
the corpus exported before this change:

| Check | Result |
| --- | --- |
| deaths with a feed row | 2,870 of 2,870 (scoreboard 2,869, status 2,572) |
| scoreboard death within 2 ticks of the death tick | 2,861; 8 at 7–10 ticks after, 1 without |
| scoreboard round deaths = feed deaths, per player | 4,199 of 4,199 |
| killer on the other team | 2,861 of 2,869 kills; 8 team kills (flagged; dropped before) |
| scoreboard kill credited to the feed killer (within 1 s) | 2,800 of 2,861; 47 to a teammate, 14 to an enemy (trades within 1 s) |
| scoreboard round kills = feed kills, per player | 4,077 of 4,199; per team 837 of 840 |
| killer dead before the kill | 11 (gadgets and projectiles, bullets in flight under 1 s) |
| killer distance | median 9.5 m, p95 20.6 m |
| killer aim within 10° / 30° of the victim (35 gun-like weapons) | 44% / 72% of 1,622 kills (aim is the last update before the kill, so stale) |
| headshots | 54% of gun-like kills, 44% of others; aim height at the victim does not separate them, so not verified |
| scoreboard plants = feed plants | 4,138 of 4,199 (feed plant attribution) |
| match totals carried to the next round | 540 of 540 |
| feed time 0 | 214 before, 18 now (timer under 1 s) |
| victim track ends at the death | last sample median 0.03 s before, p95 0.87 s; 67 more than 3 s (stationary); 19 victims untracked |
| what the old whole-second trim kept | within 1 s for 2,068 of 2,486; ended median 0.55 s early (the clock reads 1 s low); 189 never cut (feed time 0) |
| victims walking away after death (> 5 m) | 18 of 2,788 |

Over all 5,390 rounds (14 of 5,404 files were missing at run time; 1,283 rounds hit the `findTickBlocks`
chaining bug fixed on acc/tracking and are left out of the track checks only): 37,146 feed kills and
deaths; 37,118 deaths with a scoreboard death, 33,989 with a status flip; scoreboard round deaths = feed
deaths for 53,814 of 53,815 player-rounds; kill credit to the feed killer 36,218 of 36,975 (633 to a
teammate, 109 to the other team within the 1 s window, 15 none); round kills = feed kills 52,291 of
53,815; feed time 0 before 2,298, now 329 (all checked ones are under 1 s on the precise timer); 7
deaths had no feed row with a readable tick (rows at the end of the file; now take the scoreboard tick).

Residuals explained (420-round sample, `R6_AIM_SAMPLES=1` and the precise death tick):

- Kill credit to a teammate: in 59 of 60 cases the feed killer's scoreboard kills are one lower than the
  feed's and their assists rose, and the credited teammate's kill total rose on the death tick. The
  scoreboard credits the player who downed the victim (DBNO) and gives the finisher an assist; the feed
  names the finisher. In 8 the downer was already dead. No down state was found in the status channel.
- Killers dead before the kill (11): Thorn `569241315F` (3, 0.5–15 s; Thorn-only, aim error 58°: the
  Razorbloom Shell), Tachanka `43DB0502E3` (2, 1.8–2.4 s; the Shumikha fire), and kills 1–22 s after the
  killer's death with the killer's gun hash (Ela, Bandit, Mozzie, Twitch, Solid Snake, Dokkaebi):
  consistent with a downed victim bleeding out, credited to the downer.
- Feed time 0 (18): all have a precise timer under 1 s.
- Killers without a track (17): Skopos (9; two bodies), IQ, Blitz, Twitch, Dokkaebi: untracked players
  (entity linking), not the feed.
- Aim: superseded. The "head bone" was not the aim (see "Aim" under "State updates"): at the exact death
  tick its heading was a median 15° off the victim (930 of 3,110 gun kills over 30°). The camera block gives
  median 1.3°; its 29 remaining kills over 30° are audited one by one in `research/audits/audit_aim.md`.

Weapon hashes are per gun, not per operator: e.g. `516BCD48` is used by Smoke, Mute and Solis, `7F41C55CB`
by Warden, Valkyrie and Tubarão. They are the item hashes of the players' loadouts, named in "Loadouts and
weapon names" below.

Bodies moving after death (all 5,404 rounds, `research/audits/audit_bodies.md`): 204 of 36,719 victims went more than
5 m. None is a wrong death tick or a living player: wherever the samples are trustworthy the view (camera
block) freezes at the death tick. 158 are physical (84 running bodies sliding 5–6 m in ~1.6 s, 47 falls of
median 4 m, 14 of them thrown by explosives, 15 blast or close-range pushes, 9 slow drifts over 5–25 s, one body
hidden at z −100). 46 are errors fixed on acc/tracking: 12 wrong player↔body links (all 12, and no other
track, have no camera block at all) and 34 rounds with the `findTickBlocks` bogus ticks.

Downed (DBNO) players (`research/audits/audit_aim.md`): when the last standing member of a team dies, its downed
players die on the same tick, and the feed credits whoever downed them, with that player's weapon, even when
that player is aiming elsewhere or already dead; the scoreboard credits the downer of a player finished by
someone else (the finisher gets the assist and +75 score). The down itself has no score event and is not
decoded; downed players' character updates are shorter (under 900 bytes) in the last 1.5 s for 90% of victims
finished by another player against 11% of headshot victims.

Open: the down (DBNO) tick; the meaning of the other feed and status fields; the scoreboard's `F4F41083`.

## Loadouts and weapon names (2026-10-28)

Y11S2+ (all pro rounds). Code: `dissect/loadout.go`, `dissect/weapons_generated.go`; corpus:
`research/corpus/weapon_corpus.py`; names: `research/generate/gen_weapons.py` with `research/data/operator_loadouts.json`.
Export: each player's `loadout` (primary, secondary, gadget, secondaryGadget, drone: hash, name,
magazine, loaded, reserve); each kill's `weaponName` and `weaponSlot` (the killer's slot holding it).

### Loadout records

Each player object owns an inventory with five slots; each slot holds an item whose type is the same
u64 hash the kill feed's `65DD6CF8` carries:

```
1B [u64 player object] E8 D1 E5 39 [u64 inventory] [u32]
1B [u64 inventory] [u32 slot][u64 slot object] [u32]     or, right after a 1B [inventory] record,
1A [u32 slot][u64 slot object] [u32]                       (the parent is the record before; defenders)
23 [u64 slot object] 3B D7 3F C1 01 xx 1A D1 9C 57 16 [u64 holder] [u32]
1B [u64 holder] A5 7A AA 29 [u64 item] [u32]
23 [u64 item] 0E 9E BE 88 08 [u64 item hash] 22 B2 97 EF 0C 08 [u64]
```

The player object is the scoreboard's (`27 C0 8D CA` … `22 07 94 9B DC [name]`).

| Slot hash | Slot |
| --- | --- |
| `BCACE5ED` | drone (attackers; `3A06A685ED` for every attacker; defenders' slot object is 0) |
| `2BA12793` | primary (shield operators: the shield, the same item as the gadget slot) |
| `83409903` | secondary (Blackbeard: his rifle; his primary is the H.U.L.L. shield) |
| `C7A0D64C` | unique gadget (Sentry and Striker: their second general gadget) |
| `F7B590D8` | general gadget |

Inventories are sent near the start of the file and again when a player changes operator or loadout
(attackers' first inventory is often a default kit replaced later), so the last record of each slot
wins. Ammo hangs off the slot: `1B [slot object] A5 7A AA 29 [u64] 5F 85 CC 85` (or the `1A` form after
`23 [slot object] 3B D7 3F C1 01 xx`), then `1A 1E D1 7F D6 [u64 ammo]`, and
`23 [ammo] 77 CA 96 DE 04 [u32 loaded]` with `22 [hash] 04 [u32]` properties: `6D5B6D3E` reserve,
`56F5440A` magazine size, `34BC4BAA` magazines, `400AC829` total. Loaded is magazine + 1 for closed-bolt
guns (a round chambered) and equals the magazine for shotguns and LMGs. Later `77CA96DE` updates count
shots: one round per 2–3 ticks for automatic guns, 4 or more for semi-automatic DMRs and pump shotguns.

On 2,400 rounds every player has a loadout, and the kill's weapon is one of the killer's items for
16,444 of 16,519 kills (99.55%). The other 75: melee (37), Goyo's Volcán Canister set off by
someone else (23), `1050EF458E` (14) and `5814BDE662` (1, Azami).

### Naming

`gen_weapons.py` names an item from the slot it sits in, the operators carrying it there (all corpus
loadouts, not only kills) and its magazine, against the operator pages' loadouts:

- primary/secondary: the weapon of that slot all carriers have; ties are broken by weapons already given
  to another hash of the same carriers, then by magazine size, then by an exact operator set;
- unique gadget: the carrier's unique ability (shields for shield operators);
- general gadget: the one general gadget all carriers have;
- a few players' header operator is wrong: their whole kit is another operator's (one listed as Hibana
  with Sens's kit, Grim with Kali's, two Strikers with Flores's). The unique gadget names the operator,
  so these players are relabeled first (7 of 24,000 players on 2,400 rounds).

Every name agrees with the magazine size where it is known (`MAGAZINES`). The ammo also shows the
Y11S3 balance changes: the SMG-12 holds 32 rounds in August rounds and 22 from September, and the CSRX 300's
reserve went from 30 to 45. Season changes the operator
pages lacked show up as carriers outside the reference: the XK23 for Sens and Rauora (Y11S2), the Glaive-12
for Valkyrie (3 players in October finals) and the Impact EMP Grenade for Dokkaebi.

201 hashes are named (every loadout hash seen plus melee); they cover 16,504 of 16,519 feed kills
(99.91%) on 2,400 rounds sampled round-robin over leagues and events. Notes:

- Same gun, two hashes: CAMRS (`31ABCC4BE` Buck, `5A2F13BB5C` Brava) and 5.7 USG (`516BCD54` Ash, Fenrir,
  Nøkk; `3D3EE2B4A4` Zero). Each is the only weapon of that operator matching the slot and magazine.
- Blackbeard's `28B79886B`: both his rifles have 20-round magazines; this one fires a round per 3 ticks
  (79 of 97 gaps, like the AK-74M), the 417 and PMR90A2 per 4+, so it is the automatic Mk17 CQB, not the
  SR-25 (Striker's SR-25 is `31ABCC922`).
- Goyo's `2EEBC1BDF4` (Volcán Canister) kills are credited to whoever set it off, any operator.
- `B8B88AD5` (no loadout slot): melee. Kills by operators of both sides, never a headshot, the killer
  0.7–1.4 m from the victim in 11 of 11 checked; victims are often shield operators.
- `1050EF458E` (no loadout slot): **Gas Pipe**, the explosion and fire of a map gas pipe (added to the
  refreshed maps with Siege X), credited to the player who set it off. Identified by the author on VOD
  (2026-10-28) of the two newest cases: 2026-10-17 BNK FearX vs SCARZ, Clubhouse R14, 0:09, and
  2026-10-16 Cloud9 vs M80, Kafe R02, 2:57. The earlier audit, kept for its evidence: all 5,404 rounds (`research/audits/audit_bodies.py` side list,
  `research/audits/audit_weapons.py`): 29 kills by 13 operators of both sides (Thorn 11, Solis 3, Wamai, Goyo,
  Capitão, Smoke 2 each, Glaz, Gridlock, Castle, Zofia, Fuze, Hibana, Pulse), 4 team kills, never a
  headshot; victims of 18 operators (Zofia 6). Seven victims had been still for 1–16 s with the short
  character updates of a downed player, six of them after a Thorn's Razorbloom went off near them (two
  Thorns dead 14–15 s before): bleed-outs. In the other 22 the victim was moving and alive, the killer 5–20 m
  away and mostly facing them (median 14°), and in about half the killer's own explosive or fire gadget
  (Solis's, Goyo's, Wamai's, Capitão's bolt and fire, Fuze's bomblets, Pulse's, Gridlock's) was removed
  0–3 s before within 2–5 m of the victim. Consistent with damage that has no item of its own (explosion,
  fire, bleed-out) credited to the last attacker; the replay holds nothing that names it.
- `5814BDE662` (no loadout slot): Azami's melee (her kunai, which replaces the standard knife). See
  `weapons_generated.go`'s comment for the evidence.

Open: the item property `0CEF97B2` (u64, skin or attachment); whether the ammo updates'
tick spacing can name guns that share an operator set and magazine.

## Rappel (2026-10-28)

Code: `dissect/rappel.go`; corpus and statistics: `research/corpus/rappel_corpus.py`, `research/analysis/rappel_stats.py`
(sample report `research/analysis/rappel_report.md`). Export (`-m`): `rappels`, one entry per stretch on a rope;
`killerOnRappel`/`victimOnRappel` on kill feed rows and deaths, `sourceOnRappel` on damage dealt by a
player. `R6_RAPPEL_FRAMES=1` adds `rappelFrames` (the character-only signal below) and `rappelRopes`.

### Rope objects

Every attacker gets one rope when the action phase starts: two entities spawned in the action-start
snapshot at (0, 0, −100) (some rounds (0, 0, 0)), a rope (kind 126, asset `2312A2FC`) and its hook (kind
122, asset `23121FFD`), usually with entity ID rope + 4. Neither names a player. Pairs spawned equal the
number of attackers in 1,990 of 2,007 pro rounds (9,962 pairs for 10,032 attackers; no pair was found in the other 17).

Hook updates (`[u16 flags]`, low byte `0x80`; the high byte selects fields in order):

| Bit | Field |
| --- | --- |
| `0x01` | position, f32 x, y, z + 4 bytes: the top of the rope on the roof edge or wall top |
| `0x02` | quaternion, 4 × f32: the hook leans 45° out from the wall (local +Z) and swings with the player |
| `0x04` | u8 state: 1 while the rope is in use, 0 when it is put away |

The snapshot sets state 1 at the hidden position, so a use starts when the hook gets a world position
(`0x0380`, or `0x0780` with state 1 for a later use) and ends at state 0 (`0x0480`/`0x0680`). While the
rope is in use the hook slides along the edge after the player (its position keeps one coordinate's
float bits on an axis-aligned edge). The snapshot record can sit in a block with a bogus tick
(4,160,737 in one Clubhouse round), so the records are read in file order.

Rope updates: `0x01` the anchor (low byte `0x80` on the first placement, `0x40` later), set when the
attach animation starts, median 0.7 s before the hook goes live; with low byte `0x40`, `0x02`
`[3 bytes][point A][point B]`, each f32 x, y, z, w: A (w = 1) just outside the anchor, B (w = 3) the
end hanging with the player. Over 16 uses on 3 rounds B's z follows the player's z with correlation
0.94–0.999, 0.4 m below it (p10 0.6, p90 0.3) and 0.6 m out from it (p90 0.8 m). `0x0440` updates carry
four points and `0x04C0` another layout; not needed.

The anchor is the walkable top: over the top, the rappeller's highest point equals the anchor's z
(median 0.00 m, 95th percentile 0.03 m over 6,146 rappels). Outside its own records the hook appears only in the game-events channel, next to the
rappeller's character, at the attach and release ticks (checked on one Kafe round; not used).

### Who is on the rope

Two independent signals name the player:

- **The character's wall frame.** On the ground a character only turns about Z. On a rope the body
  quaternion turns so that the body's up axis (local +Z) points out of the wall, horizontal, with its
  forward axis (local +Y) up, or down while hanging upside down. Rotations are sent on change; a span
  starts when the up axis is within 17° of horizontal and ends when it is back within 45° of vertical.
  The tilt starts 0.0–0.8 s (median 0.16 s) before the hook goes live. Spans are paired with the use
  whose hook goes live up to 1 s after (or 0.5 s before) the span starts, closest first; when two
  players attach within a few ticks the nearest track breaks the tie.
- **Geometry.** The rappeller's track stays next to the hook: median horizontal distance over a use
  0.18 m (max 0.76 m), the next player at least 2.1 m (median 9.6 m) on the 76 hand-checked uses; the
  rappeller's position sits on the rope's wall plane (median offset ≤ 0.1 m on 70 of 76; the rest hang
  on walls with corners or insets that one plane does not fit).

On 2,007 pro rounds (`research/corpus/rappel_corpus.py`, stratified over maps and leagues): 10,042 uses, all
by attackers; the wall frame and the nearest track name the same player for 9,985, the frame alone 33,
the track alone 11, the rope's other uses 13. 10,026 of 10,065 wall-frame spans overlap a rope use of the
same player; the other 39 (29 attackers, 10 defenders) are falls and vaults under 1 s, tilts right after
a rappel ended, and bodies tilted for the whole round from prep or until death, none with a live hook in
the cases checked. The wall frame alone therefore is not a rappel detector; the rope is.

### Time on the rope

`from` is the start of the wall frame (else the hook going live). `to` is the last position next to the
hook (horizontally within 0.8 m and not above the edge) or the frame's end, whichever is later: the body
can turn upright while still climbing on the rope (a Chalet rappeller rose 2 m upright before swinging in
through a window), and the hook is put away 0–1.8 s (median 0.0, p90 0.3 s) after the player is off it. A
death while the last position is still at the hook ends the stretch at the death tick. `entered` comes
from the first position at least 0.5 m off the wall plane within 2 s: `window` (inside and more than
1.5 m below the edge: a window, or an opening at the foot of the wall), `top` (inside, level with the
edge), `dropped` (outside), `died`, `end`, `unknown`. `invertedSeconds` is the time upside down
(21 % of rappels). `floor` is the z band of `research/data/map_calibration.json` at the player's median
position, `side` the wall's outward normal by compass (world +y north): the hook's movement along the edge
when it moved more than 0.3 m, else its lean snapped to 45°.

### Validation

Hand check: 76 uses on 20 rounds, two per map on all 10 pool maps (stratified over leagues), each read
as a position trace (height and distance from the wall plane every 0.6 s, finer at the ends). All 76 are
attackers on a rope: every one leaves the ground or a ledge as `from` begins, keeps to the wall plane
and changes height by at least 1 m, and leaves it at `to` (over the edge, through a window, or let go).
False intervals: 0 of 76. Boundaries: `from` within 0.2 s of leaving the ground; `to` at most 0.3 m into
the step-off. `entered` agreed with the trace for all 76, counting one descent to the ground followed by
a walk inside as `window`.

Missed rappels: an independent detector over all 200 player tracks of those rounds (at least 1.2 m of
height change within 0.35 m horizontally, under 6 m/s, outside prep) found 74 segments, all inside a
rappel, and 7 others: ladders (fixed x, y, a steady 2.4 m/s up to a ledge, no rope and no wall frame; one
by a defender). Fast drops (hatches, ledges) were left out. Missed: 0. The wall frame, which does not use
the ropes, found no stretch without a rope use on these rounds; on the corpus the 39 unexplained spans
above were checked by sample and are not rappels. That check caught one bug (the bogus-tick snapshot hid
3 uses in a Clubhouse round).

Not checked against footage. Not decoded: damage between players (only kills), so a rappel fight is a
kill with the killer or victim on a rope; the rope's `0x0440`/`0x04C0` layouts; the character's
non-`0x80` update layouts (`0x0530`, `0x0638`), which turned out to be interactions, not vaults (see "Vaults").

## Health, damage and downs (2026-10-28)

Y11S2+ (all pro rounds). Code: `dissect/health.go`; validation: `research/validate/validate_health.py`. Export:
`health` per player: `spawn`/`max` at action start, `final`, `damageTaken`, `healed`, `deathTick`,
`timeline` (tick, phase, clock, health, max, state, bleed), `events` and `downs`. `R6_HEALTH_RAW=1` adds
the raw records.

### Sources

- lumina-r6/siege-dissect `3c2298a` (`dissect/health.go`) first read health: property `25 26 76 C9`
  inside `23 [entity] 00000000`, mapped to players by guessing the nearest player ID, damage taken as
  max − min. The guess and max − min are wrong (stale snapshots, heals).
- prestonwillis10/r6-dissect `becc28b` (PR #3, `dissect/health.go`) found the link from the player to its
  health component and the state property (downs, revives); `d8a0d4d` (`fp/s25-damage-taken`) sums
  health drops into damage taken. Its docs (`docs/superpowers/plans/2026-10-21-fork-port-12-damage-from-health.md`)
  list the component's properties and state that no property names who dealt the damage.
- wnc-replay/replay-tool (`analysis/health.go`) scans all bytes for `4171D3C3` + f32 and attributes a
  value to the nearest preceding entity-like u32. Its own note says the values are only 0, under 5, or
  100+; it is not the live health and is not used.

This implementation reads the same component as prestonwillis10's, but through the scoreboard's player
object (`playerObjectNames`), with exact ticks and every property.

### Records

```
1B [u64 player object] 41 54 DC C4 [u64 health]
23 [u64 health] [u32 hash][u8 n][value] (22 [u32 hash][u8 n][value])*
```

Properties are sent when they change, so a record holds only what changed.

| Hash | Type | Meaning |
| --- | --- | --- |
| `C9762625` | u32 | current health |
| `72A64911` | u32 | maximum: 100/110/125 by operator; Rook armor +25 (135/150), back on death |
| `DAD23F01` | u32 | boost cap: maximum + 20 |
| `FB9DBF08` | f32 | health / maximum (6,298 of 6,301 checked) |
| `C9527BDD` | f32 | the fraction before the last change |
| `A5F688E7` | u32 | state: 0 healthy, 1 boosted (above the maximum), 2 wounded (≤ 20, e.g. revived), 3 downed, 4 dead |
| `F9995E72` | f32 | bleed-out progress while downed (about 0.007 per 24 ticks) |
| `7BCFAD80` | f32 | boost left / maximum (0.182 = 20/110), falls with the boost |
| `38DF5F91` | u8 | down flag; stale outside a down, not used |
| `D961FC99` | u8 | 1 once damaged; sent on change only, so not on every hit, not used |

Each round file opens with a snapshot of every component before the entity stream. For defenders it is
current; for attackers it still holds the previous round (dead, wounded, another operator's maximum),
and a reset to full health follows in prep. The spawn is the last full-health reset (or operator change)
before action, else the snapshot. 17 of 4,199 players (seed 7) had only a stale snapshot and no update at all
(spawn 0; four rounds).

### Reading

- **Damage**: a health drop. Two hits between replication updates arrive as one record; the trail
  fraction then lies between the old and new value and splits off the last hit (42 splits in 420 rounds).
- **Boost decay** (state 1, −1 HP about every second, Finka's Adrenal Surge and Doc's overheal) is not
  damage. **Heal** (Finka below the maximum, Thunderbird's Kóna: +20 then +1 per ~10 ticks, merged),
  **boost** (above the maximum), **armor** (maximum and health rise together), **revive** (0 → 20; Y11S4 Doc's self-revive with the E-HEAL Monitor: 0 → 100, then +1 HP steps
  to the maximum).
  Y11S4 Doc's heal (on himself and on teammates, also right after a revive): a step every 24–40 ticks
  (up to ~140 at the start) that grows from 1 HP to 5–8 HP until full (24 → 125 in 947 ticks; 20 → 110 in
  1,472). Seen in 6 rounds of 3 matches, always on a team with Doc. Steps of up to 10 HP within 160 ticks of the
  last are merged into one heal; a pause of ~2 s (465 ticks, once) starts a new one.
- **Armor in two records** (Y11S4, one Coastline round): the maximum rises first and the health follows
  8 ticks later; a health rise equal to a maximum rise within 32 ticks is armor, not a heal.
- **After death** the component can still report a health value (0 → 12 about 18 s after a death, one
  Y11S4 round); a dead player's health stays 0.
- **Down**: state 3, health 0. It ends dead (finished, or bled out when progress ≥ 0.99), revived (health
  rises), or with the round. Leaving downed for wounded at 0 health is pending: in finished downs that
  wounded state lands on the death tick and dead follows 4–9 ticks later; a revive raises the health to 20.
- **Death**: state 4; health 0 (the record often holds only the state: a headshot). The lethal hit is the
  damage that leaves 0; its amount is the health that was left (overkill is not recorded).
- A whole team dead for one tick and healthy the next (rounds without kills) is not a death.
- **Sources**: no property names the attacker (all values are scalars), and no record in the events or
  entity channels references the victim at a hit. Only lethal hits get a source: the kill feed's killer
  (weapon, headshot) for a kill, the scoreboard's credit at the death for a finished down (the scoreboard
  credits the downer). The credit may arrive with the feed row, up to ~10 ticks after the death, and an
  update can raise a kill total by 2.

### Validation (two samples of 420 rounds, seeds 7 and 13, against the merged `deaths` export)

| Check | Seed 7 | Seed 13 |
| --- | --- | --- |
| players with a health component | 4,199 / 4,199 | 4,196 / 4,196 |
| deaths with a dead state | 2,870 / 2,870 | 2,880 / 2,880 |
| health death (0 health, or end of the down) at the death tick | 2,720 same tick, 102 1–3 ticks before, 2 3 after, 46 further (all within 0.05 s on the precise timer) | 2,725; 122; 1; 32 |
| downed then finished; down end − death tick | 727 (+1 bled out); 0 for 692, −1 for 30, < −3 for 6 | 763; 723, 32, 6 |
| non-downed deaths with a lethal hit from the feed killer | 2,142 / 2,142 | 2,116 / 2,117 |
| health ≤ maximum (≤ maximum + 20 while boosted) | 21,786 / 21,786 samples | 20,821 / 20,821 |
| conservation (spawn + gains − damage − decay = final) | 4,199 / 4,199 | 4,196 / 4,196 |
| trail = previous health (action) | 3,389 equal, 20 split, 26 gains, 4 mismatches (Clash, Blitz: trail = new fraction) | 3,255; 22; 21; 5 |
| scoreboard credit at a death | 2,788 feed killer, 61 a teammate who downed the victim, 0 unexplained, 12 none | 2,788; 70; 0; 11 |
| finished downs: downer = finisher / ≠ / unknown | 659 / 64 / 4 | 686 / 72 / 5 |
| downs: finished / revived / round end | 727 / 42 / 28 | 763 / 30 / 36 |
| killers dead before their kill | 6 downed the victim before dying; 5 gadgets (Razorbloom, Shumikha) | 6; 1 |
| headshot kills | 1,293 straight to dead (726 already damaged), 116 finishing a downed player, 0 downed by a headshot | 1,314; 125; 0 |

Revives set 20 health and wounded (39 of 42; 2 still at 0 at the round end, 1 at 30 = revive and heal).
No down follows a down without a revive. Unknown downers: team kills of a downed teammate, deaths
without killer, and kills the scoreboard never credited.

Damage per hit, from the hits in the burst before a gun kill (hits within 0.6 s of each other ending in
the kill, credited to the kill's weapon for this check only): every weapon has one dominant value, 904 of
1,449 hits within 10 % of it, 454 below (limbs ×0.75, range falloff), 91 above (17 exact multiples: two
bullets in one update; the rest probably another shooter). Modes: M4 44, 556xi 47, L85A2 47, R4-C 39,
F2 37, AR33 41, AK-74M 44, M762 45, AK-12 40, 552 Commando 43, 417 69, Mk 14 EBR 60, OTs-03 71, PMR90A2 62,
MP7 32, MP5 27, MP5K 30, Vector 23, P90 22, SMG-11 32, SMG-12 28, MPX 26, Scorpion 23, UZK50Gi 36,
9x19VSN 34, TCSG12 75, .44 Vendetta 78. A headshot kills outright: no headshot kill downed its victim.

Open: the source of non-lethal hits; the downer of revived downs (the reviver could come from the +50
score of a teammate, as prestonwillis10 does; score updates are not kept per tick); `7BCFAD80` before
Y11S2; the spawn of players with only a stale snapshot.

## Events channel and destruction

The events channel is column-oriented. A block body is `[u8 sections]`, then for each set bit in the
order `0x01 0x04 0x08 0x10 0x20 0x02 0x40 0x80`, `[u32 count][count entries]`:

| Bit | Entry |
| --- | --- |
| `0x01` | header `[u32 class][u32 flags][u64 entity][u32 seq][u32][u64 instigator][u32]` (until 2026-10-29 the instigator was read 4 bytes early, at offset 20, so it never matched an entity) |
| `0x04` | `[u32 seq][u32 property][u32]` |
| `0x08` | `[u32 seq][u32 property][f32]` |
| `0x10` | `[u32 seq][u32 property][4 × f32]` |
| `0x20` | `[u32 seq][u32 property][4 × f32]` (quaternions) |
| `0x02` | `[u32 seq][3 bytes]` |
| `0x40` | `[u32 seq][u32 property][u32 n][n × (f32 x, y, z, w)]`: point lists (paths that grow tick by tick) |
| `0x80` | `[u8 tag][u32 seq][payload]`: tag 1 = 29 bytes, tag 2 = 1, tag 3 = 36; tags 1 and 3 start with a property hash |

Properties attach to the header with the same sequence number. Blocks parse exactly
(`research/format/events.py`, `dissect/events_channel.go`): all of R01 and 113,200 of 113,205 blocks over 40 random pro rounds.

**Destruction hits** are events carrying `31B59556` (position), `4AB8E3F1` (size; first value is the
radius), `87174651` (strength: 1.0, 0.8, 0.5), `5EE5E952` (quaternion whose +Z axis is the surface
normal; its sign tells which face), and two direction quaternions `B20CBA99`/`D096B6C7`. They are
**projectile impacts only** (bullets, pellets, slugs): melee, Sledge's hammer and explosives write none
(see "Destruction sources"). The class and size name the **surface material, not the weapon**: on 80
rounds 97 % of hits in a 0.3 m cell share one class+size whatever fired them, the two faces of one wall
can differ (one face `5D0A63AC` 0.22 m, the other `5D0A6307` 0.455/0.349/0.188/0.235), and every weapon
class produces every material with the same strength mix (`5D0A63AC`: 0.82–0.92 at strength 1 for all
classes; `5D0B0364`: 0.78–0.90 at 0.5). Until 2026-10-29 the classes were read as sources (bullets,
pellets, melee); that was wrong. Materials by frequency: `5D0A63AC` 0.22, `5D0A6307` with sizes
(0.455, 0.349, 0.188, 0.235), (0.376), (0.169, 0.169, 0.169, 0.941), (0.486, 0.067, 0.067, 1),
(0.451, 0.965, 0.439, 0.235), `5D0B0364` 0.376, `5D0B0B58` 0.749 (wood: 30 % within 1.2 m of a
barricade), `5D0B0558`, `5D0B0BE3`, `5D0A6354`, `5D0B0DC6`, `B68255C8`, `CCB3F91F`. Some classes are hits on
things that are not walls (`Target`, left out of holes): `58416DD5`/`58416DB5`/`A79268B0` a character
(the instigator is the character hit, a median 0.38 m from its centre; it was the shooter for 14 of 2,222
checked), `069992C1` a character (entity field; floors, strength 0), `9F6C89FE` carried shields,
`9B309C6A` Kiba Barrier foam (97 % within 1.2 m of one), `C528937A` Mira's Black Mirror, `0364833E`
Castle's Armor Panel, `3DA77D01` Rauora's panel. Other classes without a size are effects (debris,
splinters, sparks).

**The replay does not store hole geometry.** Walls are static map objects; a wall's ID appears once (when
a reinforcement attaches to it) and no per-wall damage state exists. The game reapplies the hits against
the map's pre-fractured walls when it plays a replay. So holes are reconstructed: hits on one plane whose
discs touch form a hole, the union of discs is its shape (`dissect/holes.go`). Checked: prep holes from
melee hits form floor-to-ceiling rotation shapes about 2 × 2.3 m; a barricade later removed and replaced
by a Castle panel shows as a hole of its size. The disc radius is calibrated against players passing through
holes (`holeRadiusScale` 0.8, see "Hole shapes and classes"); hits on surfaces that do not break (concrete,
metal) still form "holes". Bullets and pellets on reinforced panels are dropped; effects `E30131DB` (95%) and
`B2168A7A` (82%) occur almost only on reinforced panels, i.e. they mark metal (`research/format/vfx_materials.py`
over 88 rounds). Shotgun holes made before a wall was reinforced are not yet marked closed.

**Damage on placed objects** sits in their entity updates: the source entity (a charge, or a player's
character) 16 bytes before a u32 damage type and 32 bytes after the hit point in the object's own axes.
Thermite's Exothermic Charge on two reinforcements writes no destruction hits, only this damage (type
`4688197C`) on both panels. Players shooting barricades and panels leave per-weapon damage types. `research/generate/gen_damage.py` names 25
types after the source dealing 90%+ of them over 5,404 pro rounds (`dissect/damage_generated.go`; mostly
breaching tools: Thermite, Hibana, Ace, Maverick, Kali, Ram, Sledge, Zofia, Goyo, Kiba, Tachanka). Shared
weapon classes (`30B0CE3C`, `30B0CE3F`, `DC1E1EAD`, …) span many operators and stay unnamed. `F1A5C282`
is the knife: on 330 rounds its 1,174 cases have the player within 2 m (99 %) and no ammo spent (98 %);
the bullet types have an ammo update within 0.5 s in 99–100 % (`research/validate/destruction_attrib_check.py`
uses player damage on barricades as ground truth for the hits' sources).

Removal records give exact openings: barricades and hatch covers removed (and when), gadgets destroyed.

**Hit ticks.** A hit is written 0–12 ticks (at 30 ticks/s; up to 0.4 s) before the ammo update of its
shot; 0 and 3 ticks are the commonest (isolated single shots, 120 rounds). All pellets of a shotgun shot
share a tick (a median 24 hits), which was read until 2026-10-29 as batching ("up to 60 hits on one tick
in prep, which no player can swing": those were shotgun shots). The classification below still allows
3 s for a hole's first hit.

## Hole shapes and classes (2026-10-29)

Holes are built from projectile hits only; openings made by melee, Sledge's hammer and explosives have no
hits and are not holes (see "Destruction sources", which also adds each hole's `sources` and the
geometric `geometry` class beside the usage class below). Hits on characters, shields and gadgets
(`target`) are left out of holes since 2026-10-29.

Code: `dissect/holes.go` (planes and discs), `dissect/holeclass.go` (classes). Research scripts:
`research/destruction/hole_evidence.py` (per-hole evidence over 40 rounds per map, natural openings from the other
rounds), `research/destruction/hole_scale.py` (disc scale), `research/destruction/hole_panels.py` (hand-check panels),
`research/corpus/export_compact.py` (the compact exports they read, from `tmp/holes/`).

**Planes.** Hits are grouped by their own normal: walls by the horizontal normal folded onto 0–180° (both
faces of a wall are one plane, within 12°) and the offset along it (within 0.4 m), floors by a vertical
normal. Until 2026-10-29 the normal was snapped to the nearest world axis and offsets binned at 0.35 m,
which split or mixed holes on diagonal walls (Clubhouse, Kafe). Hits within 1.1 m (horizontally) and
1.4 m (vertically) of a barricade or Castle panel are left out: they are doorways and windows, not walls.

**Disc scale (`holeRadiusScale` = 0.8).** No in-game hole shape is available, so the scale comes from the
players: a body that passes through a hole must fit inside it. Over 8,269 crossings of hole planes on 160
pro rounds (40 Clubhouse, 40 Kafe, 40 Chalet, 40 Bank; Python reconstruction at full stored radius, crossings at
natural openings removed), for the 1,053 crossings whose centre lies well inside a hole of 5+ hits, the
share whose body (a box 0.4 m wide from 0.2 m above the feet, or the sill when vaulting, to 1.6 m standing
or 1.1 m crouched) fits inside the union at scale s:

| s | 0.5 | 0.6 | 0.7 | 0.8 | 0.9 | 1.0 | 1.2 | 1.6 | 2.0 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| fits | 0.30 | 0.50 | 0.65 | 0.71 | 0.75 | 0.78 | 0.82 | 0.87 | 0.90 |

The share rises steeply to 0.7–0.8 and then only slowly (the rest pass beside the hole: doorways next to
it, holes larger than their hits). The knee does not depend on the assumed body: half-widths 0.1–0.3 m
and heights 0.8–1.0× give 0.69–0.77 at 0.8. The old 0.5 fitted 30 %. Vault sills agree: the feet top out
exactly on the remaining wall (the same height to ±2 mm on every vault through one hole), and the hole's
lower edge at the crossing sits just above it. View rays of players peeking through holes within 1.2 m
(2,725 peeks; only rays inside the full stored radius were counted) pass a median 0.51 of the radius from a hit. So holes are about 0.8 of the
stored radius: a melee hit (0.455 m) opens 0.36 m, a bullet (0.22 m) 0.18 m, a pellet (0.376 m) 0.30 m.

**Classes.** Each wall hole gets `class`, `basis` and `evidence` (floor height `floorZ` beside it, hole
`bottom`/`top` above it, `crossings`, `sill`, `peekSeconds`, `peekers`, `kills`, `useHeight`, `useStance`):

| Class | Rule |
| --- | --- |
| `rotate` | a track passes through at floor level |
| `vaultRotate` | crossed only with a vault (feet rising 0.25–1.8 m over the floor at the wall); `sill` is the median rise |
| `head`, `crouch`, `foot` | not crossed; looked through from within 2.5 m for ≥ 1 s (view ray through the discs, from 2 s after the first hit) or a kill line through it (3 s after); the time-weighted median height of those lines above the user's floor decides: < 0.6 m foot, < 1.3 m crouch, else head |
| `other` | the rest (`unused`), floor holes (`floor`), low holes looked through by standing players or right beside a walked doorway |

A crossing counts only when the body fits: a column 0.3 m wide from 0.15 m above the feet (above the sill
when vaulting) up to 1.0 m (vaulting, crouched or prone) or 1.5 m (standing) lies at least 90 % inside the
discs (grown by 5 cm). It is ignored when beside a barricade or Castle panel, or when a track crossed the
plane at the same place more than 3 s before the hole opened (a natural opening). A crossing near several
holes (fragments of one opening) goes to the hole holding it deepest. The floor is the most common feet
height within 3 m on each side; the higher side is the reference (stepping down beyond a rotate is not
a vault).

**Validation.** 80 pro rounds (8 per map, all 10 pool maps; `tmp/holes/v`): per round about 2.4 rotates,
0.4 vault rotates, 7.4 head, 2.6 crouch and 0.2 foot holes; 311 other holes (mostly bullet clusters)
and 114 floor holes. A stratified sample of 56 holes (12 per class as first classified, 6 other) was
checked by hand on panels (`research/destruction/hole_panels.py`): the wall face-on with the discs, this round's
crossings and the feet height around each, the view-ray hits through the wall coloured by stance, the
kill lines, and every crossing of the same plane in the other 39 rounds of that map, marked where no hit
had landed within 1.5 m in that round (the wall was intact, so the place is a natural opening).

| Class given | Holes | Right | Wrong | Unsure |
| --- | --- | --- | --- | --- |
| rotate | 9 | 8 | 1 (doorway beside bullet holes) | 0 |
| vaultRotate | 7 | 6 | 1 (other rounds vault there with the wall intact: a window) | 0 |
| head | 12 | 10 | 0 | 2 |
| crouch | 11 | 5 | 3 (two window frames, one used at head height) | 3 (1.1–1.2 m, crouch or head) |
| foot | 4 | 1 | 1 (doorway edge) | 2 |
| other | 13 | 12 | 0 | 1 |
| all | 56 | 42 (75 %) | 6 (11 %) | 8 (14 %) |

On the decided ones, 42 of 48 (88 %). The checks found and fixed four rules before this count: crossings
beside a hole (the body-column rule), the floor reference for vaults beside a step, standing users of low
holes, and doorway floors. Remaining weaknesses: (1) a single round cannot tell a natural window or
doorway from a hole next to it: the other rounds of the map can (the panels do), the exporter does not
use them yet; (2) crouch against head depends on a 1.3 m line that splits holes used at 1.1–1.3 m both
ways; (3) foot holes are rare (0.2 per round) and mostly near doorways. The hand check reads movement
and aim, not footage; the doubtful cases are listed for VOD checks in the hand-off.

## Destruction sources (2026-10-29)

Code: `dissect/destruction.go` (hit attribution), `dissect/blasts.go` (gadget destruction),
`dissect/holes.go` (`sources` per hole), `dissect/holegeom.go` (geometric class and studs). Research:
`research/corpus/destruction_corpus.py` builds a corpus with the research trace (952 pro rounds: 30 per operator
whose gadget destroys surfaces, 12 per map); `destruction_attrib_check.py`, `destruction_model.py`,
`destruction_blasts.py`, `destruction_gadgets.py`, `destruction_studs.py`, `destruction_geometry.py`,
`destruction_classify_check.py` and `destruction_vod_cases.py` read it. Export: each destruction hit's
`source` and `target`, `blasts`, each hole's `sources` and `geometry`.

### What the replay records

Only projectiles write destruction hits. Checked three ways:

- Damage on barricades (entity updates, "Events channel and destruction") names the player and a damage
  type. Over 330 rounds the knife's type `F1A5C282` (1,174 cases: the player within 2 m 99 %, no ammo
  spent within 0.5 s 98 %) has a destruction hit within 1 m and 0.5 s in 1 % of cases; the bullet types
  (`30B0CE3C`, `30B0CE3F`, `DC1E1EAD`, `30B0CE39`, `2B315EB2`, `F1A5C23A`) in 72–83 %. Sledge's hammer
  (`F1A5C286`) 4 %, Ram's BU-GI (`22EBA95E`) 0 %, Maverick's torch (`EFAF08C0`) 2 %.
- Aruni (10 rounds): no hit within 2.2 m of her in prep was hers; no event class is specific to her
  melee (her and Skopós's only specific events are weapon recoil `6A351732` and, for Skopós, hits on her
  shells). Knife swings leave no event at all; on barricades the hit effect `EBE56382` appears (87 %). The
  swings themselves are in the character's animation graph (see "Melee").
- Gadgets: of the explosive and breaching gadgets removed in 64 rounds, 87–100 % have no destruction hit
  within 3.5 m and 1.25 s (BU-GI 19 of 19, Hibana's charge 12 of 12, Ash's rounds 4 of 4, Zofia's
  grenades 39 of 41, X-KAIROS pellets 129 of 132); the few hits are shots at the gadget.

What the replay has for them instead is a **blast**: an effect event at the spot,
`[class][31B59556 position][3318D90A 3 or 4][66B0F313 team colour]`, often with an orientation, and for
Sledge's hammer an event of the carried hammer (kind 142) with the impact point and surface
(`A8399847`, `D548767F`, `FE319967`). The game must rebuild that destruction from the gadget; the replay
gives where, when and what, not the opening. Classes were named by the operator present in every round
where the class occurs and, for general gadgets, by the general gadget every owner of the gadget removed
at the spot carries (`destruction_blasts.py`, 952 rounds); the colour is the team (orange or blue), not
the side. On 560 rounds:

| Class | Gadget | Destroys (guides) | Blasts | Owner found |
| --- | --- | --- | --- | --- |
| `A8399847` (held) | Breaching Hammer (Sledge) | soft | 259 | 100 % |
| `9163E1EC` | Breach Charge | soft | 45 | 100 % |
| `71FE3FBF` | Hard Breach Charge | hard | 357 | 100 % |
| `2D0283DA` | Frag Grenade | soft | 818 | 100 % |
| `4C0C2C86` | Impact Grenade | soft | 579 | 100 % |
| `54389129`, `1057F817` | Nitro Cell | soft | 388 | 100 % |
| `4C0C2A68` | Claymore | soft | 6 | 100 % |
| `F23CF90B` | S.E.L.M.A. (Ace) | hard | 563 | 100 % |
| `52CE0ABA` | X-KAIROS (Hibana) | hard | 1,010 | 100 % |
| `B37E9D9D` | Exothermic Charge (Thermite) | hard | 141 | 100 % |
| `3497E57E` | Cluster Charge (Fuze) | soft | 162 | 98 % |
| `953749E8` | Breaching Round (Ash) | soft | 45 | 100 % |
| `2A406A06` | LV Explosive Lance (Kali) | gadgets | 93 | 100 % |
| `8F84DCB7` | KS79 Lifeline (Zofia) | soft | 306 | 98 % |
| `09BEE76A` | Mag-NET detonation (Wamai) | soft | 342 | 100 % (the caught projectile's owner) |
| `91F9544B` | RCE-Ratero (Flores) | soft | 251 | 8 % before the operator rule |
| `D3EECB5C` | Volcán Canister (Goyo) | soft | 483 | 100 % |
| `9163F39F`, `4A0CF417`, `FE22F693`, `08FBF45C`, `09CC27C9`, `FF9550EA`, `61BAC58A`, `6C0E50AC`, `510F03BD` | stun/concussion, smoke, Impact EMP, Shumikha, fire, Capitão bolt, Airjab, Candela | none | | |

Not found: Ram's BU-GI and Maverick's torch have damage on reinforcements and barricades but no blast
class (the torch has `B2168A7A` effects, 82 % on reinforced panels); no destructive event was found for Gonne-6, Brava's Kludge or Deimos's
gadget. "Destroys" comes from Ubisoft's operator guides (Ram: impact-sized
holes in soft floors; Kali: holes in breakable surfaces but not reinforced; Ace: two S.E.L.M.A.s open a
reinforced hatch; Hibana: 4 pellets open a hatch, Grim Sky addendum) and the wiki, not from the replay.

### Attribution of hits

Each hit gets `source` (player, operator, kind, item, item class, by, angle, range, delay):

1. **shot**: a decrease of a player's loaded rounds (ammo updates, "Loadouts") up to 0.4 s after the hit,
   with the hit inside the weapon's cone around that player's view from 0.125 s before the hit to the ammo
   update: 10° (shotguns 16°) or 0.6 m off the view line at short range; the best view relative to its
   cone wins. The victim of a character hit is never its shooter. Windows are in seconds: rounds tick at
   about 30 per second, CNL and some Esports World Cup rounds at 200–430.
2. **entity**: no shot; a gadget removed from 0.2 s before to 1.25 s after the hit within 3.5 m, or
   sitting within 1.5 m (mostly shots at the gadget whose ammo was not matched; Aruni's Surya Gate).
3. **near**: no shot; the player whose eyes are within 2.2 m of the hit and who looks at it within 50°.
   Mostly the first shotgun shot of a round, which has no ammo update before it.

The windows and cones were swept on 64 rounds (`R6_ATTRIB=…` overrides them): 5° cones and tick windows
attributed 85.5 % of action hits; 10°/16° with 0.6 m and windows in seconds 97.4 %, at the same accuracy.

Over the 952 rounds (1,659,376 surface hits): **97.3 % attributed** (prep 98.4 %, action 96.8 %,
planted 96.5 %); by shot 98.9 %, entity 0.3 %, near 0.4 % of the attributed. Accuracy against what the
replay names independently:

| Check | Right | Wrong | None |
| --- | --- | --- | --- |
| hits on the victim in the 15 ticks up to a gun kill: the feed's killer | 6,656 (95.9 %); weapon right 6,646 | 284 | 47 |
| hits within 0.6 m and 15 ticks of player damage on barricades and panels: that player | 6,797 (94.6 %) | 386 | 590 |

Most wrong cases are two shooters firing at the same spot (a teammate's line 0.2–0.8° off where the
killer's is 1–2°).

### Destruction per source

`destruction_model.py` groups attributed hits into stimuli (one ammo update of one player and weapon) on
400 rounds. Every bullet makes **one disc per face** it hits; only pellets make more. The disc's radius is
the material's (0.22 m on `5D0A63AC`, 0.376 m on `5D0B0364`, …), so the opened area per hit depends on
the wall, not the gun. Surfaces per shot are 0.4 m plane bins (both faces of a wall can share one).

| Source | Shots | Hits per shot (p50/p90) | Surfaces | Discs per face | Area per shot on the first face, m² (p50/p90) | Floors | Range, m |
| --- | --- | --- | --- | --- | --- | --- | --- |
| AR | 41,244 | 3/7 | 2 | 1 | 0.18/0.46 | 12 % | 11.0 |
| SMG | 22,632 | 2/6 | 1 | 1 | 0.29/0.48 | 17 % | 8.8 |
| machine pistol | 8,393 | 2/6 | 1 | 1 | 0.29/0.48 | 18 % | 8.0 |
| pistol | 5,713 | 2/6 | 1 | 1 | 0.20/0.48 | 16 % | 8.4 |
| DMR | 12,057 | 3/6 | 2 | 1 | 0.15/0.42 | 14 % | 12.2 |
| LMG | 6,460 | 3/6 | 2 | 1 | 0.09/0.42 | 23 % | 5.0 |
| sniper (CSRX 300) | 121 | 3/5 | 2 | 1 | 0.09/0.81 | 7 % | 14.7 |
| hand cannon | 1,472 | 3/6 | 2 | 1 | 0.09/0.42 | 30 % | 4.3 |
| slug shotgun (TCSG12, Glaive-12) | 6,979 | 3/6 | 2 | 1 | 0.20/0.42 | 24 % | 4.9 |
| shotgun (pellets) | 15,327 | 24/34 | 5 | 7 | 0.42/1.03 | 30 % | 3.6 |

Pellet shotguns per weapon: M590A1 8 discs per face, ITA12L 8, Super Shorty 7, ITA12S 7, M870 7, M1014 6,
Skeleton Key 5 (63 % on floors), SIX12 4, Bailiff 410 3; 0.36–0.46 m² per shot. The strength value
(1.0, 0.8, 0.5) follows the material, not the weapon. Melee, Sledge's hammer and every gadget: blasts
only (above).

### Studs

Soft walls hold wooden studs. The wiki ("Destruction") says bullets and the knife cannot break them and
close-range shotgun blasts can; Ubisoft's Y4S3 designer's notes aim for shotguns to break any beam
blocking a rotation, and the Y11S1 notes give Skopós's melee "bigger holes" that "destroy wood studs
(Aruni behavior)". **The replay has no stud event**: every hit is one disc of the surface's material
and no class, size, strength or other event separates a stud. So studs are a model, fitted on crossings
(`destruction_studs.py`, 520 rounds): wall holes at least 0.6 m², 0.6 m wide and 1.0 m high, by the
closest shot of each source (metres from the eye):

| Holes holding | 0–1 | 1–2 | 2–3 | 3–4 | 4–5 | 5–6 | 6–9 | ≥ 9 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| shotgun pellets: crossed | 79 % of 141 | 67 % of 926 | 47 % of 1,201 | 22 % of 1,014 | 5 % of 842 | 1 % of 811 | 0.2 % of 1,835 | 0.1 % of 2,112 |
| slugs (TCSG12, Glaive-12) | 53 % of 51 | 48 % of 148 | 33 % of 142 | 31 % of 118 | 22 % of 93 | 7 % of 56 | 7 % of 173 | 6 % of 309 |

Without pellets or slugs from within 5 m: bullets only 43 of 7,014 crossed (0.6 %); AR, SMG, machine
pistol, pistol and DMR within 3 m 0–5 %; Tachanka's DP27 within 3 m 20 % (27 of 133); .44 Vendetta within
5 m 3 of 9; D-50 1 of 24. Close range alone is not the reason (rotations are made from close by): AR holes
from within 3 m were crossed 3 % (3 of 113). The model (`studRange`): studs break under pellets from
within 4 m, slugs and the .44 Vendetta within 5 m, the DP27 within 3 m; `studsBy` names the source.

**Author's rules (VOD review, 2026-10-29)** override the model:

- "Sledge's hammer always breaks studs in walls, never studs in floors (other than hatches), since floor
  studs are metal (other than hatches with the wooden studs)." Checked on Elevate v FURY, Nighthaven Labs
  R05, Darkk.FURY: the impact at action 1:12 was a floor hit; at 1:11 the floor shows floorboards broken
  out over a strip several boards wide with the metal joists intact, so nobody can drop through.
- So **floors are never passable, whatever hits them, except hatches**: floor and ceiling holes get `geometry` with
  class `floor` (studs kept: "floor joists are metal"), `hatch` when the hole lies on a hatch (wooden
  studs) or `hatchOpen` when this round's hatch cover was removed. Hatches are this round's hatch covers
  plus `mapHatches` (`dissect/hatches_generated.go`, `research/generate/gen_hatches.py`: covers clustered at 1 m
  over 952 rounds, because a round lists a cover only when it changes). The pellet and slug stud model
  applies to walls only.
- **The hammer breaks wall studs**: a hammer impact on a wall (a blast whose surface is wall, see "Surfaces") within
  0.5 m of a wall hole's plane and 0.75 m of its discs marks the hole's studs broken (`studsBy`
  "Breaching Hammer (player)"). The hammer's own opening has no hits, so it is not a hole by itself.
- Skopós: "I don't think so? I saw like 70% of the prep phase and no punches" (Can You Be My Enemy v
  SCARZ, Clubhouse R07, YANAGI.BME), so that round says nothing about her melee either way.

Re-validated on 463 rounds (`research/validate/destruction_floor_check.py`, `destruction_classify_check.py`) and
the 468 rounds of the VOD days (`research/destruction/vod_days.py`):

- Slab holes: 52,110 `floor` (floor or ceiling surface), 1,224 `hatch`, 3 `hatchOpen`. Players dropped
  through slab holes (feet falling 1.5 m within 0.8 s over the hole's discs) 531 times: 312 on hatches,
  219 elsewhere. Of those 219, 154 are at spots where players drop in two or more other rounds too
  (ledges, stairwells, hatches the table misses); 65 are only in their round, mostly on Clubhouse (around
  (−66.8, 105.5, 8.1) and (−79.0, 102.8, 2.0)), left for a VOD check.
- The hammer rule marks 8 wall holes in 468 rounds: hammer openings have no hits, so bullet holes rarely
  sit on them. The wall-hole numbers, measured on exports from before the hammer rule (which touches too few holes to move them): walked through: passable fit
  88.3 %, after studs 85.4 %; vaulted 79.8 % / 75.3 %; false passable at most 8.1 %; 0.7 % of the holes
  the stud model blocks were crossed).

### Surfaces (2026-10-29)

Every destruction event says whether it landed on a wall, a floor (the top of a slab) or a ceiling (the
underside of the slab above): `surface` and `surfaceBy` on hits, holes and blasts (`dissect/surface.go`).
Checked by `research/validate/destruction_surface_check.py`.

| Events | Method (`surfaceBy`) | Rule |
| --- | --- | --- |
| hits (bullets, pellets, slugs) | `normal` | the hit's normal: up floor, down ceiling, else wall. A bullet through a slab writes both faces, entry and exit |
| holes in walls | `normals` | the plane of their hits |
| holes in slabs | `shooters`, else `normals` | floor when most of the hole's shooters stood above it (opened from above), ceiling when below; without shooters, the majority of hit normals |
| placed charges (Breach Charge, Hard Breach Charge, Exothermic Charge) | `rotation` | the removed charge's placement rotation: local +Z is the surface normal |
| other blasts, Sledge's hammer | `height`, `height+actor` | feet levels of all players within 1 m: within 0.12 m of a level is a slab, then a ceiling when the player who made it stood more than 1 m below, else a floor; 0.3 m or more above a level with none within 0.6 m above is a wall; else `unknown` |
| melee (knife, Aruni, Skopós) | none | no event exists (see "What the replay records") |

Other rotations do not hold the surface: S.E.L.M.A., X-KAIROS pellets, Kali's lance and grenades have
their +Z axis up on walls and floors alike, and the blasts' own orientation reads "wall" for 160 of 197
frags that the height rule puts on the floor.

Validation:

- Height rule against the hits' normals (463 rounds, every 20th hit): wall hits read wall 68.3 %, slab
  3.6 %, unknown 28.1 %; floor hits slab 52.7 %, wall 19.2 %; ceiling hits slab 31.5 %, wall 30.3 %. So a
  wall from the height rule is reliable (3.6 % of wall hits read as slab) while slabs are often unknown or
  read as wall where nobody stands. The hits are the harder case: blasts sit on surfaces players use.
- Actor rule on slab hits with a known shooter: floor faces 95 % floor (2,704 of 2,843); ceiling faces only
  12 % ceiling (125 of 1,069), because a bullet fired from above also writes the slab's underside as it
  exits. For blasts, which have one surface, it is the only cue the replay gives.
- Placed charges, rotation against height: walls 285 wall and 30 slab (wall charges low on a wall beside a
  split floor level); floors 104 slab and 9 wall. Agreement 91 % (389 of 428).
- Author's case: Elevate v FURY, Nighthaven Labs R05, Darkk.FURY's hammer at action 1:12 is a floor hit
  (author); the height rule gives floor (`height+actor`) for it and the swings at 1:40, 1:10, 1:08, 1:05,
  1:01 and 0:51 on the same strip at the floor level 32.3 m; 2:08 and 0:41 are walls (1.3 and 1.0 m above
  their floors).

Labels over the 468 VOD-day rounds: blasts wall 4,410 (rotation 303, height 4,107), floor 1,331 (rotation
141, height+actor 1,154, height 36), ceiling 103 (height+actor), unknown 2,739 (mostly effects thrown into
the air or where nobody stands: smoke, stun, Candela, fire); holes wall 153,405, floor 37,643 (shooters
36,447), ceiling 15,694 (shooters 15,353).

### Charge openings (2026-10-29)

Charges write no destruction hits, so their openings are added to `holes` from their blasts, with
`gadget` set, `geometry.classBy` "author rule", `geometry.chargeHeight` (the charge's centre above the
floor below it: the highest feet level within 1.5 m under it) and the crossings of the wall within 0.9 m
of the charge afterwards (`dissect/charges.go`). The rules are the author's (2026-10-29), for charges that
went off (the blast event says so):

| Gadget | On a wall | On a hatch | Elsewhere on a floor or ceiling |
| --- | --- | --- | --- |
| Hard Breach Charge | vaultable or crouch-walkable: `crouchWalkable` below 0.9 m, else `vaultable` | always opens it (`hatchOpen`) | `floor` (never passable) |
| Exothermic Charge (Thermite) | standing-walkable (`walkable`); `vaultable` when placed high from a rappel (1.7 m or more, the placer on a rope when placing it); can also partly open an adjacent wall at a corner (`note`) | always opens it fully | `floor` |
| Breach Charge | like Thermite's, but only on soft walls: `none` when a reinforcement covers the spot | opens an unreinforced hatch | `floor` |
| Impact Grenade | `walkable`, `vaultable` or `crouchWalkable`, or only a `foot` hole when it went off too low: below 0.35 m foot, 0.35–0.6 m crouch-walkable, 0.6–1.2 m walkable, above vaultable; less than 0.15 m up it is on the floor | — | — |

The thresholds are not the author's: they come from what players did. `research/destruction_charges.py`
and `destruction_impacts.py` (748 rounds; the wall from the charge's rotation, crossings within 0.9 m):

- Hard breaches on walls (303): centred below 0.6 m 64, crossed 60 (71 crossings standing, 21 crouched);
  0.6–0.9 m 81, crossed 61 (120 crouched, 7 standing); 0.9–1.2 m 24, crossed 5; 1.2 m or more 118, crossed 1.
  Standing crossings through low hard breaches contradict "crouch-walkable" unless the stance (minimum
  over ±4 samples) misses a crouch; this is a VOD check.
- Thermite on walls (188): ground placements sit 1.17–1.54 m up (p10–p90), crossed 61 % (217 walking, 35
  crouched, 1 vault); from a rappel 23, 0.09–2.39 m up, crossed 9 (12 walking). So "high" is above every
  ground placement: 1.7 m.
- Soft breach charges on walls (34): crossed 26 (68 walking, 7 crouched).
- Impact grenades at spots nobody had passed earlier in the round, passed afterwards: below 0.35 m 15 of 83
  (a foot hole), 0.35–0.6 m 3 of 8, 0.6–0.9 m 33 of 67 (22 walking, 11 crouched), 0.9–1.2 m 117 of 181 (105
  walking), 1.2–1.6 m 7 of 21, 1.6 m or more 0 of 138. A thrown grenade has no rotation: the wall's
  orientation comes from wall hits within 1.5 m, else crossings are not counted.

Validation of the charge and gadget openings (`research/validate/destruction_charge_check.py`, the 468
VOD-day rounds exported with the current build). The crossings are those within 0.9 m of the opening
along the wall afterwards, typed by stance and rise; "too small" counts crossings the class rules out
(standing through crouch-walkable, anything but a vault through vaultable, anything through foot):

| Gadget, class | Openings | Crossed | Crossings standing / crouched / vault | Too small |
| --- | --- | --- | --- | --- |
| Thermite, walkable | 97 | 62 | 139 / 32 / 5 | 0 |
| Soft Breach Charge, walkable | 22 | 16 | 26 / 11 / 0 | 0 |
| Impact grenade, walkable | 193 | 77 | 196 / 78 / 1 | 0 |
| Impact grenade, vaultable (1.2 m or more) | 56 | 10 | 16 / 4 / 0 | 20 |
| Hard Breach, crouch-walkable (below 0.9 m) | 103 | 86 | 66 / 79 / 0 | 66 |
| Hard Breach, vaultable | 75 | 2 | 0 / 2 / 0 | 2 |
| S.E.L.M.A., crouch-walkable / vaultable / walkable | 167 / 69 / 9 | 50 / 2 / 5 | 31/44/0; 4/1/0; 8/8/0 | 31; 5; 0 |
| Flores's drone, crouch-walkable / vaultable | 36 / 39 | 8 / 20 | 13/4/0; 59/5/1 | 13; 64 |
| Nitro Cell, walkable / vaultable / crouch / foot | 43 / 99 / 15 / 13 | 7 / 9 / 7 / 2 | | 0 / 12 / 14 / 3 |
| X-KAIROS on walls: head / crouch / foot / crouch-walkable | 38 / 29 / 8 / 2 | 0 / 7 / 2 / 1 | | |
| Volcán, head / crouch | 153 / 43 | 15 / 2 | | |
| Hatches opened (hatchOpen): Hard Breach 90, X-KAIROS 28, Thermite 2, S.E.L.M.A. 2, others 4 | | | | |

The walkable rules hold: no crossing contradicts them, and Thermite, the soft breach and walkable impact
grenades are crossed in 40–73 % of cases. The contradictions are where a class is smaller than walkable:
standing crossings through low hard breaches (66, against 79 crouched), through vaultable Flores and KS79
openings, and through crouch-walkable S.E.L.M.A. openings. Either the stance at the crossing lags (the
minimum over ±4 samples), or a body passes beside the opening (a doorway or another hole within 0.9 m),
or these openings are bigger than the rule says; the VOD list asks about the hard breach case. Crossings
through peek-class openings (Volcán, X-KAIROS, Kali) are crossings beside them for the same reason.

**Gadget openings by count** (`dissect/gadgets.go`). The author's answers to 16 questions
(`research/founder_destruction_answers.md`, 2026-10-29) override online sources and replay fits. Blasts of
one gadget on one wall spot (within 1 m along the floor and 2.2 m up the wall) are one opening; their count
and the opening's height above the floor below give the class. "Crouch or vault" is one opening at
different heights: crouch-walkable when centred below 0.9 m, else vaultable; "walk or vault" splits at
1.2 m; "peek" is the sightline band at its height (`head`, `crouch` or `foot`).

| Gadget | Opening | Author's answer |
| --- | --- | --- |
| Hibana's X-KAIROS (any wall) | up to 9 pellets peek; 10–17 crouch or vault; 18 or more walk or vault | #1, #2 |
| Ace's S.E.L.M.A. | breaches stacked up the wall (one throw makes 2): 1–2 crouch or vault, from the lowest; 3 or more walkable | #3 |
| Sledge's hammer (walls) | 1 swing crouch or vault; 2 or more walkable | #5 |
| Buck's Skeleton Key (hits) | shells from within 4 m: 1 crouch or vault, 2 or more walkable (applied to the hit hole) | #6 |
| Ash's Breaching Round | walkable; crouch below 0.5 m, vault above 1.5 m (placed badly) | #11 |
| Zofia's KS79, Nitro Cell | as an impact grenade | #12, #13 |
| Frag Grenade | a foot (prone) hole at most; opens soft hatches | #13 |
| Claymore, Fuze's Cluster Charge, Goyo's Volcán | peek | #13, #14 |
| Kali's lance | peek; about 10 shots crouch or vault | #14 |
| Flores's RCE-Ratero | crouch or vault | #14 |
| Sens, Smoke | none | #16 |

Not in the replay, so not modelled: the knife (peek, never breaks studs, #9), Aruni's and Skopós's punch
(1 peek, 4 crouch or vault, about 8 walk; breaks studs, #10; Ubisoft's Y11S1 designer's notes gave Skopós
Aruni's punch), Maverick's torch (peek holes until a line is closed, #4; the replay has its cut points as
`B2168A7A` effects, 1,891 in 33 rounds, and 239 damage records on reinforcements, so a closed-line test is
possible later), Noor's lance (smaller than Kali's, #15).

Hatches: floors are never passable, hatches are. Opened by: X-KAIROS (4 pellets reinforced, 2 soft) and
S.E.L.M.A. (2 reinforced, 1 soft) from online guides; Hard Breach, Thermite always; on an unreinforced hatch
the soft breach, impact grenade, KS79, Nitro Cell, frag, Ash's round, Kali's lance, Flores's drone and the
hammer; hits: shotguns from within 4 m, DMRs in 3 shots, LMGs in 12 (author #8: "about 3 or 4", "many
more"). A hatch is reinforced when a reinforcement lies on it when the gadget goes off.

**Studs** (author #7–#9, replacing the earlier model): all shotguns, slugs included, break wall studs from
close enough; DMRs and LMGs never break wall studs (so the DP27 rule is gone); the knife never. The author
gave no distance; the crossings put it at 4 m for pellets and slugs alike (crossing rates fall from 47 and
33 % at 2–3 m to 5 and 21 % at 4–5 m; see "Studs" above). The XK23 is an assault rifle (Y11S2 designer's
notes: Medium destruction, does not destroy studs); those notes rate no other weapon, so no per-weapon
stud flag exists to use.

Counts the replay gives for the rules (748 rounds): X-KAIROS volleys of 2 (96), 4 (155), 6 (43), 8 (21)
pellets, 171 of 350 on reinforced walls; S.E.L.M.A. charges with 1 (354) or 2 (187) blasts, charges on one
wall a median 0.53 m apart.

### Geometric classes

`geometry` per wall hole, from the opening alone (the union of discs at the calibrated 0.8 scale,
rastered at 5 cm, heights above `floorZ`), whether anyone used it:

| Class | Rule |
| --- | --- |
| `walkable` | open from at most 0.3 m above the floor to 1.75 m (standing body: eye 1.6 m), 0.45 m wide |
| `crouchWalkable` | the same to 1.25 m only (eye 1.1 m) |
| `vaultable` | a sill 0.3–1.35 m above the floor with 0.75 m open above it, 0.45 m wide |
| `head`, `crouch`, `foot` | none of those; a 10 cm opening at 1.25–1.75 m, else 0.6–1.25 m, else 0.05–0.6 m |
| `none` | nothing a body or a sightline fits through |

`fits` is the class of the opening; `class` drops a passable fit to its sightline band when the stud
model keeps the studs. The thresholds come from the crossings (`destruction_geometry.py`, 952 rounds):
walking through, the opening's bottom at the crossing is a median 0.0 m over the floor (p90 0.17); vault
sills 0.83–1.27 m (p5–p90), a median 1.24 m open above the sill (p10 0.52).

Validation (`destruction_classify_check.py`), against the usage evidence that stays separate
(`class`/`basis`/`evidence` from holeclass.go):

750 pro rounds, 180,759 holes (stud rule as above):

| Check | Result |
| --- | --- |
| holes walked through (2,125): `fits` walkable or crouch-walkable | 71.5 % (any passable fit 88.0 %) |
| the same after the stud model (`class`) | 68.4 % (84.5 %) |
| holes vaulted through (366): `fits` passable | 82.8 %; `class` 79.2 % |
| passable `class` (4,065 holes): crossed | 2,085 (51 %) |
| passable, never crossed although players spent 10 s or more within 1.5 m on its floor | 316 (7.8 %: upper bound on false passable) |
| opening fits a body but the stud model keeps the studs (10,589): crossed anyway | 89 (0.8 %) |
| used as head holes (5,726): no opening in the head band (`fits` crouch, foot or none) | 184 (3.2 %) |

Walked-through holes by `fits`: walkable 921, crouch-walkable 598, vaultable 352, head 223, crouch 31;
vaulted: vaultable 283, head 63, walkable 16, crouch-walkable 4.

The reconstructed openings are often smaller than the real ones: walked-through holes whose opening reads
as `vaultable` or `head` are ones whose lower part was opened by something without hits (a knife, Aruni's arm,
a hammer or a charge), which the replay does not record. The false-passable bound counts holes nobody
crossed although players stood next to them; unused is not wrong, so it is an upper bound.

### VOD checks

Rounds by match folder, file and in-game timer (prep counts down from 0:45, action from 3:00):

- Melee leaves no hits: Skopós in prep, `Asia-Pacific-League-Stage-2-APAC-N\Group-Stage\2026-09-05_Can-You-Be-My-Enemy-vs-SCARZ_8154\Game 1 - Can You Be My Enemy v SCARZ\Match-2026-09-05_19-01-32-5608`, R07 (Clubhouse, YANAGI.BME), and
  `…\Stage-Finals\2026-10-17_BNK-FEARX-vs-SCARZ_8839\Series 2 - BNK FearX v SCARZ\Map 1 - Clubhouse\Match-2026-10-17_22-20-31-34324`, R04 (Woogiman.BFX):
  does she open walls with melee, and does the replay show those holes?
- Sledge's hammer impacts with no hit within 1 m: `Asia-Pacific-League-Stage-2-ASIA\Group-Stage\2026-09-09_Elevate-vs-FURY_8187\Game 2 - Elevate v FURY\Match-2026-09-09_21-10-11-15288`
  R05 (Nighthaven Labs), Darkk.FURY at action 2:08 (48.4, −11.6, 38.0), 1:40 and 1:12: what did each swing open?
- Studs and the DP27: `Asia-Pacific-League-Stage-2-APAC-N\Stage-Finals\2026-10-01_Dplus-Kia-vs-SCARZ_8837\Series 2 - Dplus Kia v SCARZ\Map 3 - Border\Match-2026-10-01_23-55-08-24148`
  R02 (Border): holes at (98.4, −69.7, 1.0) opened prep 0:28 and (81.7, −64.4, 0.3) opened prep 0:20,
  crossed at action 2:30 and 1:42: were they opened by the DP27 alone, and are the studs gone?
- Bullets only, crossed: `Asia-Pacific-League-Stage-2-ASIA\Group-Stage\2026-09-23_999-vs-FURY_8203\Game 2 - 999 v Fury\Match-2026-09-23_21-02-59-25216`
  R06 (Lair): hole at (53.9, 4.1, 36.1), SMG-11 69 hits from 2 m (action 2:17), vaulted at 1:52: does
  the SMG-11 break studs, or did something else open it?
- Walked through an opening read as head-height only: `Asia-Pacific-League-Stage-2-OCE\Group-Stage\2026-09-15_Circular-Spheres-vs-Man-LFO_8228\Game 3 - Circular Spheres v Man LFO\Match-2026-09-15_20-22-40-17008`
  R06 (Nighthaven Labs): hole at (37.6, −8.8, 33.0) opened prep 0:41, crossed by Huntr.- at prep 0:37: what
  opened the lower part?

`research/destruction/destruction_vod_cases.py` lists more of each kind.

## Melee (2026-10-29)

Code: `dissect/animgraph.go` (the graph), `dissect/melee.go` (swings, hammer impacts, spots),
`dissect/meleetarget.go` (what a swing hit); research: `research/melee/` (`melee_truth.py`, `melee_corpus.py`,
`melee_signals.py`, `melee_check.py`, `melee_reach.py`, `melee_targets.py`, `melee_handcheck.py`,
`melee_round.py`, `melee_surface.py`), `research/lib/melee_lib.py`, `research/lib/melee_rooms.py`. Export:
`melee`, one entry per swing; holes get `melee` (swings on them). `R6_TRACE_ANIM=1` adds each character
update's graph to the trace (`anim`).

Melee swings (the knife, Aruni's and Skopós's punches, Azami's kunai) write no event, no destruction hit and
no property: the earlier search among the events (see "Destruction sources") was in the wrong place. The
in-game replay animates them from the **character's animation graph**, which every full character update
carries after the two animation bones (`headMarker`, `02` + 2 × 41 bytes, then two lead bytes):

```
groups:  [u16 a][u8 b][u8 n] then n nodes, then 00 00
node:    0B [u32 type][u16 id][u64 graph handle][f32 × 3]           blend node (weights)
         07 [u32 type][u16 id][u64 graph handle][u32 0][i32 slot]   state node
         04 [u32 type][36 bytes]
```

The type hash is the node class, the id the node in the operator's graph (ids differ between operators, so
ids alone name nothing), and a state node's slot (`FF FF FF xx`) is the layer it plays in. The bone marker
can also occur earlier in an update (another bone list); the graph follows the occurrence after which the
groups parse (reading only the first one hid every swing of some players).

A swing adds, for a fixed time (median 0.84 s, p10–p90 0.62–0.95), one or both of

| Layer | Nodes |
| --- | --- |
| `arms` | state `75F94D30` in slot `0x0B` (`07 30 4D F9 75 01 00 … 0B FF FF FF`), with `B675F36C` in slot `0x0A`, group header `1.0` |
| `body` | state `B675F36C` in slot `0x02` (id per graph, e.g. Solis `0x120`, Ram `0x13D`) and a group `02 00 01 02` of two blend nodes `75FC5A8B` (`0B 8B 5A FC 75 …`) |

Where both appear they start on the same update (572 of 572). Example: 999 v Elevate R10 (Clubhouse),
JayDog999's melee kill at tick 4449: update 4440 has neither, 4441–4465 hold the body group
(`00 00 03 00 00 01 07 6C F3 75 B6 20 01 … 02 FF FF FF 00 00 02 00 01 02 0B 8B 5A FC 75 E0 00 … 0B 8B 5A FC 75 B2 00 …`).
Found by aligning the graph on knife damage and melee kills against random ticks of the same players
(`melee_signals.py`, 260 rounds): the arms group is active within 0.6 s before 58 % of knife damage and 57 %
of melee kills and at 0.7 % of random ticks; the body pair at 29 %, 79 % and 0.4 %; every other node is
either always there or no more frequent at swings. A single `75FC5A8B` with the slot-2 state, or `75FC5A8B` as
a state node, is something else (drone and gadget handling, weapon draw: none of 1,757 such stretches had a
confirmed melee hit).

`melee` entry: `tick` (first swing update), `hit` (+ 0.23 s, the median delay from the first update to the
knife damage, p10–p90 0.17–0.27 s over 375 hits), `end`, phase and clock at `hit`, `player`, `operator`,
`kind` (`knife`, `punch` for Aruni, `skopos`, `kunai` for Azami: the swing is the same animation, the kind is
the operator's), `layers`, the view at `hit` (feet `position`, `eye`, `yaw`, `pitch`, `stance`), `confirmed`
(`kill`, or `damage:<object>` for knife damage on a barricade or panel up to 1 s after the swing start), and
`target`.

**Sledge's hammer** is not this mechanism: none of 328 hammer impacts had a swing in the graph. Its impacts
are the carried hammer's event (`blasts`, "Destruction sources") with the exact point; they are added to
`melee` as `kind: hammer`, `layers: event`. The event's orientation is always upright, so the surface comes
from the point's height over the feet (up to 0.1 m: floor, else wall).

### Recall and precision (`melee_check.py`: 82 rounds with a melee kill, 150 random rounds, seed 3)

| Check | Result |
| --- | --- |
| melee kills with a swing of the killer starting up to 1 s before | 72 of 80; misses: 3 Caveira interrogations (credited as melee, no swing), 2 prone Smoke kills (a single `75FC5A8B` only), 3 with no graph change |
| knife damage on barricades and panels, non-shield operators | 538 of 605 (89 %) |
| the same, Montagne and Blitz | 4 of 155: a shield bash is not in the graph |
| swings during which the swinger's loaded ammo drops (a shot) | 2 of 1,066 |
| swings with a gadget thrown (gadget ammo drop) | 2 of 655 |
| hand check, 40 unconfirmed swings (`melee_handcheck.py`) | 27 face a barricade, wall, floor, gadget or player within reach; 13 meet nothing within 1.6 m, 7 of them looking 30–57° down with the floor just beyond reach; none while aiming and firing |

Open: knife damage with no graph change at all (Deimos: 13 cases, 4 of them in one round; Ram GRUBY.Geekay in
Villa `Match-2026-10-13_20-17-57-22220` R08; Ying), all on barricades with the player within 2 m: either
another mechanism or a wrong `sourceOwner`. The shield bash (Montagne, Blitz, Clash) needs another field.

### Target

`target` is the first thing along the view ray from the eye at `hit` (2 cm steps): a player (vertical
capsule, radius 0.4 m, height by stance) or a placed object (barricade, Armor Panel and reinforcement as
boxes in the entity's axes; hatch covers; drones and gadgets 0.35 m) within reach + 0.3 m, else the floor
(feet height), ceiling (2.7 m over the feet) or a wall within reach. Walls come from the calibrated floor
plan (`R6_MAP_CALIBRATION` = `research/data/map_calibration.json`: dark pixels of the floor's siegemaps
image, `by: plan`) or from bullet impacts of the round on that plane (`by: hits`). Doorways are drawn closed
on the plans, so an object up to 0.5 m behind a plan wall wins. `destroyed`: the object was removed within
1 s; `hole`: a hole whose discs lie within 0.5 m (opened up to 10 s later); `spot`/`spotSwings`: wall or
floor swings within 0.6 m of each other, chained (a melee-opened section). Without `R6_MAP_CALIBRATION`
only bullet-hit walls are found.

Reach (`melee_reach.py`): eye to the knife-damage point on barricades a median 0.92 m (p90 1.52, 531 hits),
eye to the victim's chest at melee kills 1.13 m (p90 1.58, 72 kills): 1.6 m. The view at `hit` is a median
14° off the contact point; over the swing it is closest at +0.2–0.3 s.

On 270 rounds (`melee_targets.py`: the kill, random and Aruni sets), 3,218 swings and hammer impacts: walls
739 (plan 624, hits 86, hammer 29), barricades 708, air 376, floors 173, players 122, gadgets, drones,
reinforcements and panels 100. Against the replay:

| Confirmed | Target |
| --- | --- |
| knife damage on a barricade (601) | barricade 507 (84 %), wall 66 (doorway frames), air 25 |
| melee kill (74) | player 57 (77 %), wall 8, air 6 |
| hammer impact, exact point (117 within reach) | the ray's surface agrees for 103 (88 %) |

Rooms (`research/lib/melee_rooms.py` with `areas.py`): for 398 of 708 knife and punch wall swings the area
0.4 m behind the wall is another area, 384 of them one the area model links to the swinger's (a wall or door
between the rooms); the rest hit walls inside one area. Wall and floor swings on a hole: 169 of 782 (melee
opens walls that bullets never touched). Spots: 120 with several swings, extent median 0.46 m, p90 1.23 m,
at most 4 m.

### VOD checks

Prep counts down from 0:45, action from 3:00; `research/melee/melee_round.py <match folder> <file>` lists a
round with rooms.

- Skopós, `Asia-Pacific-League-Stage-2-APAC-N\Group-Stage\2026-09-05_Can-You-Be-My-Enemy-vs-SCARZ_8154\Game 1 - Can You Be My Enemy v SCARZ\Match-2026-09-05_19-01-32-5608`
  R07 (Clubhouse), YANAGI.BME: one swing in prep (0:05), one at action 1:48 on a wall; the author saw no
  punches for about 70 % of prep.
- Sledge, `Asia-Pacific-League-Stage-2-ASIA\Group-Stage\2026-09-09_Elevate-vs-FURY_8187\Game 2 - Elevate v FURY\Match-2026-09-09_21-10-11-15288`
  R05 (Nighthaven Labs), Darkk.FURY: hammer 2:08 wall (48.4, −11.6, 38.0), 1:39 floor, 1:12 floor (the
  author: 1:12 hit the floor), then floor at 1:10, 1:08, 1:05, 1:01, 0:51 and a wall at 0:41.
- Aruni, `Esports-World-Cup\StreamB-Day-3-20260814T102728Z-1-001\Day 3\Match 3 - Virtus.pro vs Edward Gaming\1. Bank\Match-2026-08-06_18-50-53-13268`
  R01, dan-_-: 11 punches at prep 0:42–0:31 on one wall (x −62.1, y 17.8–18.9) between 2F Exec Hallway W room
  and 2F Exec Hallway, 5 more at 0:30–0:26; 10 punches at action 2:56–2:46 on the wall between 2F Meeting SW
  room and 2F Front Desk. Does each wall open there?
- Knife kill, `Asia-Pacific-League-Stage-2-ASIA\Group-Stage\2026-09-16_999-vs-Elevate_8194\Game 1 - 999 v Elevate\Match-2026-09-16_19-59-22-13868`
  R10 (Clubhouse), JayDog999 (Solis) on Scatman.Elevate at action 1:14.
- Castle knifing an Armor Panel, Elevate v FURY R05 above, MrPuncH.Elevate: prep 0:00 and action 2:59–2:52,
  one swing a second, every second swing damages the panel.

## Property channel

Also column-oriented, with 16-bit counts: `[u8 sections][u8 0]`, then for each set bit in ascending order
`[u16 count][count entries]`, each entry starting with a u64 id (entity IDs like `0xF0xxxxxx` or a second
ID space like `0x01EB4E8Cxxxx`):

| Bit | Entry size | Contents |
| --- | --- | --- |
| `0x01` | 58 + extra | an entity record with two entity refs and a hash; some carry a typed sub-list (e.g. `7C8E4E31` = 100.0, not live health; live health is in the game-events channel, see "Health, damage and downs") |
| `0x02` | 24 | `[u64 id][f32 x, y, z][4]` positions |
| `0x04` | 24 | `[u64 id][f32 x, y, z][4]` unit vectors |
| `0x08` | 16 | `[u64 id][u32][u32]` |
| `0x10` | 16 | `[u64 id][f32][f32]` |
| `0x20` | 11 | |
| `0x40` | 8 | |
| `0x80` | 12 | `[u64 id][u16][u16]` |

97% of R01's 6,192 blocks parse with these sizes (`research/format/props_channel.py`); the rest have `0x01`
entries with a sub-list whose layout is not solved yet. What the positions and vectors belong to (the
second ID space) is not identified.

The game-events channel (timer, kill feed, defuser) is a different, tag-led layout. Kill feed rows and
scoreboard rows are mapped (see "Deaths, kill feed and scoreboard"); the rest is read by the original
marker-based code.

## Operator bans (2026-10-30)

`dissect/bans.go` reads the ban list from each round: entries with the operator-entry layout (role byte,
portrait id, role image id) followed by the group property `2e61a2a9`, which player entries and attacker swaps
lack; the first list after the player records is used. Portrait ids resolve through `operatorByPortrait`, the
role image, or a player of the round with the same ids.

The file does not say which team banned an operator. `teamIndex` is set by rule: the team on the other side
of the banned operator's role in the round (attackers ban defenders, defenders ban attackers). Ubisoft's ban
rule says the same: each team bans from the opposition's operator pool, and bans reset at half time
([siege.gg, "Ubisoft to change operator ban phase in Rainbow Six Siege X"](https://siege.gg/news/ubisoft-to-change-operator-ban-phase-in-rainbow-six-siege-x)).
The rule is confirmed operator by operator below.

How the list behaves in pro play (2026-10-29 corpus, 602 match folders; 499 games once rehost folders are
merged and 13 recordings copied into two EWC folders are dropped):

- 4 bans in a half's first three rounds, 6 from its 4th round: 2 per team before round 1 and 1 per team before
  round 4 (phase 2), the same before rounds 7 and 10. Every addition in the corpus happens at round 4 or 10
  (472 and 321 halves; the rest start mid-half in a rehost folder).
- At the side swap the list is replaced by the second half's bans. Overtime adds no bans: each overtime round
  carries the 6-ban set of the regulation half with the same attacker (214 of 214 overtime rounds).
- In an original folder each team's bans form one block (team 0 first) and its phase-2 ban is the third of its
  block (829 of 829 halves). A rehosted game's new folder keeps the set but reorders the list, so
  `research/scout/bans.py` takes phase 1 from a half's 4-ban rounds and phase 2 from what its 6-ban rounds add.
- Rounds without bans: 2 of 5,404 (a one-round rehost folder and one CNL round). Unknown operators: 0.
  Conflicting sets within a half (rehost folders included): 0.

**Validation against Ubisoft's official match data.** The match page on ubisoft.com
(`/esports/rainbow-six/siege/match/<matchId>`, `matchId` from `test-files/esports/manifest.json`) lists, per game
and team, each banned operator with the round it was banned before, and the attacker of every round.
`research/validate/bans_check.py` maps each corpus game to its Ubisoft game by map and the attacker of every
round (team tags map to Ubisoft team ids through the round roles, never by name) and compares operator by
operator:

| Check (2026-10-30, 344 Ubisoft match pages) | Result |
| --- | --- |
| Corpus games matched to exactly one Ubisoft game (map, attacker and winner of every round; 6+ rounds) | 465 of 499 |
| Ubisoft bans found in the corpus with the same banning team | 5,280 / 5,280 |
| … first listed in the round Ubisoft gives (1, 4, 7 or 10) | 5,276; the other 4 are in halves the corpus picks up mid-half |
| Corpus bans Ubisoft does not list | 0 |
| Ubisoft bans after the corpus's last round of their half (not checkable) | 2 |

Not matched: 4 games under 6 rounds (rehost fragments) and 30 whose round sequence fits no Ubisoft game of
their manifest match: misfiled folders (an EWC Bank fragment of CAG v Fnatic under "SR vs ALULA", 13 recordings
copied into two EWC folders, SAL FaZe Clan v Black Dragons Fortress games whose two series folders hold each
other's game) and EWC stream days. `teamIndex` is therefore the banning team, and the phase-2 bans are made
before rounds 4 and 10 by each team for the other side, as the round labels show.

Example, APAC North 2026-09-05 BNK FEARX v KINOTROPE Gaming, Fortress (Ubisoft match 8155): Ubisoft lists
KINOTROPE banning Blitz, Montagne (round 1), Ace (round 4), Bandit, Kaid (round 7), Mira (round 10) and BNK
FEARX banning Clash, Mira (1), Thorn (4), Deimos, Solid Snake (7), Blackbeard (10). The corpus gives KINOTROPE
(defending rounds 1–6) Blitz and Montagne from round 1 and Ace from round 4, then (attacking) Kaid and Bandit
from round 7 and Mira from round 10; BNK FEARX Mira, Clash (1), Thorn (4), Solid Snake, Deimos (7), Blackbeard
(10): 12 of 12, rounds included. siege.gg match pages carry no operator bans (checked on a 2026 match page) and
Liquipedia answered 429, so Ubisoft's data is the only per-game source used.

## Pro replays and site names

5,404 tier-1 rounds (Aug–Oct 2026: CNL, EML, NAL, SAL, three APAC leagues, Esports World Cup; Y11S2 and
Y11S3) export with no failures (`research/corpus/pro_corpus.py` builds a compact corpus; some paths exceed 260
characters, see `research/lib/esports_rounds.py`). 99.3% of players tracked (53,617/54,005), 98.9% of killed
players have a matching track (30,441/30,766), 98.8–99.5% per league.

The header's site name is in the recording client's language (CNL rounds are Chinese). No numeric site ID
was found (the bytes after the name are the same for every site). `research/generate/site_names.py` maps every
localized name to the English one by where plants happen per site name, with the floor prefix as a
tiebreak; `research/data/site_names.json` holds the table.

## Validation (2026-10-27)

`research/corpus/batch_check.py` over 134 local rounds (Y11S3 ranked: Chalet, Villa, Nighthaven Labs, Kafe,
Consulate, Bank, Lair and one unnamed map; Y11S2 custom: Calypso Casino):

- 1,275 of 1,348 header players tracked. Untracked: rounds under 700 KB (aborted/remade, no movement),
  rounds listing an 11th player (substitute or reconnect), and one Villa round where the header's
  usernames do not resolve.
- 711 of 748 killed players have a track ending within 12 s after the kill-feed time. Most misses are
  kills the feed reports at 0 s (feed timing, not movement). Open: Lair `Match-2026-09-26_14-31-41`
  R02 (two tracks end ~60 s off, probably wrong entities; that match ticks ~30 per second).

## Not yet decoded

- Melee: the shield bash (Montagne, Blitz, Clash), knife damage with no swing in the graph, and what a swing opens (the replay has the swing and its point, not the opening); see "Melee".
- Exact hole shapes: need the map's destructible wall data; holes are reconstructed and calibrated, see "Hole shapes and classes".
- The size of gadget holes: blasts give where, when and what, not the opening.
- The property channel's `0x01` sub-lists and its second ID space; the game-events channel field by field; the small channels.
- The `0x0330`-style layouts beyond their interaction target (they carry no position; see "Vaults").
- The millisecond timer property drives the round clock (`dissect/clock.go`); whole-second markers are the fallback.

## Map calibration

Fitted 2026-10-27 on 114 local Y11S3 rounds and extended 2026-10-28 with 120 tier-1 pro rounds per
map (fewer for Consulate); result in `research/data/map_calibration.json`, fitting code
`research/maps/calibrate_map.py` (method and usage in its docstring), renderer `research/maps/overlay.py`.
Blueprints are the Sternab/Project Athena images in `siegemaps/maps` (5000×3750): the BW variant
where one exists, using the file the siegemaps app records where it records one, else the current
layout (`Coastline`). Villa and Fortress use the siegemaps monochrome redraws in `siegemaps/assets/map-sources`
(4800×3600; Villa B and Fortress 1F/2F from Stratbook SVGs, Villa 1F/2F byte-identical copies of the Sternab BW files).
`blueprintRoot` is joined to `file` with `os.path.join`, so those maps use root `siegemaps`. Lair uses the renders of the
siegemaps SVGs. Their drawing is anisotropic, which an isotropic scale scan cannot find: an isotropic
58 px/m fit put stairwells on their flights but left walls up to 3 m off. The per-axis fit minimises
defender samples on drawn hard walls, and stair transitions
then still land on the drawn flights.

Coordinate system: on every calibrated map world +x points right on the blueprint and world +y points
up (the image is y-down, so the transform is a y flip, no rotation or mirror). The transform is
`px = sx·x + ox`, `py = −sy·y + oy`, per floor image. Floor images are not reliably on one canvas or
even one scale: Kafe and Nighthaven Labs floors still differ in scale and offset, while Chalet's and Consulate's floors share one
canvas. Fortress, Lair, Border, Bank, Villa and Clubhouse now share one
transform per map because siegemaps corrected their images (see "Shared-frame fix" below). Floors are separated by z bands taken from valleys between z peaks of defender samples.

Method: per floor, an "inside" mask (flood fill of the outside after closing walls) and a floor mask
(light pixels inside). For each of the 8 rotations/mirrors and a scale grid, an FFT cross-correlation
over translation scores defender samples (+1 floor, −0.2 elsewhere inside, −1 outside, −2 walls).
The scale comes from the scale bar where its label agrees with the data, else from the score peak;
the translation is then refined by minimising interpolated defender tracks on wall pixels. A floor
with little data inherits the transform of a calibrated floor of the same map by registering the two
images' wall pixels (`calibrate_map.py register`). Every floor was checked by eye: tracks must pass
through doorways and over drawn stairs, attackers must enter through doors and windows.

| Map | Scale px/m | Status | Notes |
| --- | --- | --- | --- |
| ChaletY10 | 63 (all floors) | verified by author | author's hand alignment (2026-10-29): floors near-isotropic at 59–63 px/m, not the 58.2 × 54.8 fit; siegemaps resampled all floors into one frame; B fits the data worse (prep inside 0.92) but the author overrode |
| VillaY10 | 55.5 (B 53.28 on its 4800-px canvas) | verified by author | B on the Y11S3 basement redraw (garage opening, NE stair corrected); author's hand alignment (2026-10-29), all floors resampled / rewrapped into one isotropic frame |
| NighthavenLabsY10 | 60 (all floors) | verified by author | author's hand alignment (2026-10-29): the basement drawing is ~22 % larger than the other floors; under it both B stairs carry the stair loops (prep on walls 2.1 → 0.6 %); all floors resampled into one frame |
| KafeDostoyevskyY10 | 89 (all floors) | verified by author | the "17.1 m" bar label is wrong; author's hand alignment (2026-10-29), all floors resampled into one isotropic frame (data neutral to slightly worse) |
| BankY10 | 55 (all floors) | verified by author | Sternab floors were at 63.2 on different offsets (B 11 m off); 1F rescaled 2026-10-29 (~9 % too large); B and 2F to the author's hand alignment the same day |
| ConsulateY10 | 78 | verified | refit on pro data; 1F shares the 2F canvas (old 1F offset was 2 m off) |
| BorderY10 | 77 (both floors) | verified by author | author's hand alignment (2026-10-29): both floors drawn ~12 % short north-south (72.2 × 80.6, 72.6 × 81.8), as an earlier per-axis refit had proposed; resampled into one isotropic frame (prep on walls 1F 1.4 → 0.3 %, 2F 1.4 → 0.7 %) |
| ClubHouseY10 | 54 (all floors) | verified | Sternab floors were at B 58, 1F 66.7, 2F 70 on different offsets; siegemaps resampled them into one frame (2026-10-28), tunnel end redrawn; 1F nudged to the author's hand alignment (2026-10-29) |
| FortressY10 | 54 (both floors) | verified | Stratbook redraws were compressed N–S (x/y 1.42), 2F at 0.90× 1F; siegemaps rescaled both SVGs into one isotropic frame and added the 2F SE stairs (2026-10-28) |
| LairY10 | 54.57 | verified | siegemaps' hand-built SVGs (`assets/map-sources/lair`); drawn 19 % wider than tall until siegemaps scaled their drawings 0.843× east-west (2026-10-28); one transform for all floors |
| CoastlineY10 | 73.2 | uncertain | not in the pro pool; 2F good, 1F south half unconfirmed |

Prep-phase check (2026-10-28): defenders in prep should be inside the building, so every floor was
scored on prep defenders and refitted with separate x and y scales, once on all defender samples and
once on prep only (walls still intact). Only Nighthaven 1F and Kafe 1F improved consistently in both
fits and visually (stair loops on the flights, corridor traffic off the walls); they were changed. The
fit also proposed 10–14 % narrower Chalet 1F/2F and a stretched Border, which looked worse or no better
on inspection: the wall cost rewards tracks hugging walls. Clubhouse B/1F keep 3–6 % of "defenders"
outside at any transform, which is not a role error (roles were checked against spawns, see "Team roles").

Wall-gap fit (2026-10-28, `research/maps/wallgap_fit.py`). Players cannot stand in a wall, so a straight hard wall
with traffic on both sides leaves an empty band in the samples centred on the wall. For each straight dark wall segment
the fit finds that band next to the wall's predicted position and regresses drawn pixel centre on world centre, per
axis, with outlier trimming. It does not reward tracks hugging walls, and each wall's residual locates drawing errors.
Run it repeatedly from the current transform until it stops moving; its search radius (±0.8–1.2 m) means a start more
than about 1 % off in scale can lock onto neighbouring walls, so confirm with a scale scan of wall hits (all players and
prep defenders): on Villa B the defender-only scan preferred x 50.5–51 while all-player scans and the direct wall gaps
(walls at x 60.08, 70.50, 74.95, 85.9 m, pairwise slopes 52.1–52.2) gave 52.15.

Villa basement and Fortress redraws (2026-10-28). The old Villa basement image is pre-rework: tracks cross its walls
across the new bomb site, its NE stairwell is missing, and plants land on its walls; the redraw matches (doorways,
three stair U-loops, furniture voids, all 45 Y11S3 B-site plants inside B Art Storage / B Old Office). The Stratbook
Fortress drawings are compressed north–south by a factor 1.42 and 2F is drawn at 0.90× the 1F scale on its own
offset, but the distortion is linear (wall-gap rms 0.15–0.2 m), so a per-axis transform fits. Prep-defender hits on
hard walls (pixels < 45, which excludes the dark-grey soft walls and hatches of the redraws) fell from 2.07 % to
0.78 % (Villa B), 2.53 % to 0.20 % (Fortress 1F) and 1.99 % to 0.17 % (Fortress 2F). `onFloorPixels` is lower on the
redraws (0.85–0.90 against 0.93–0.97) because they paint furniture and stairs grey and is not comparable across
drawings; `fitProOldDrawing` in the JSON keeps the old numbers. Remaining disagreements: Villa B garage east wall,
tracks cross at px (3320, 1600–1675) where a hard segment is drawn; Villa B has no exterior stair at the NE corner
(B to ground level at px 3215–3290, 995–1250); Fortress 2F draws no stairs in the SE stairwell (px 3300–3530,
2230–2430). Floor splits re-derived from defender z: Villa B 6.0–6.6, 1F 10.0–10.6, 2F 14.5 with landings at 8.1
and 12.6, so 8.0 and 12.3 stay; Fortress 1F 22.6, 2F 26.7–27.0, valley 24.4–25.2, so 24.75 stays.

Author alignment (2026-10-29). The author aligned the 2 Hz heat layers of all rounds by hand on the map-check page for 16 floors. All were accepted on his game knowledge, including those the wall cost scored neutral or slightly worse (Chalet B and 1F, Kafe, Villa 2F). siegemaps resampled each changed floor once from its original into one isotropic frame per map (Bank 55, Border 77, Chalet 63, Clubhouse 54, Kafe 89, Nighthaven Labs 60, Villa 55.5 px/m); `previousTransform.founderOnPreviousImage` keeps his transform on the previous image and `fitFullExport` the scores on all rounds. The same review found that `pro_corpus.py` wrote planted-phase samples as "p" like prep, so post-plant samples were read as prep (a Chalet defender who left the building after the plant and died there looked like a prep-phase defender outside); planted is now "d" and prep in older corpora is "p" with time < 0.

Shared-frame fix (2026-10-28). siegemaps serves the same image files as `file` (all maps listed here except Chalet, Kafe,
Nighthaven, Clubhouse and Consulate now point into `siegemaps/assets/map-sources`), and it corrected the drawings
where two independent checks showed them wrong, so that every floor of a map shares one transform. Each warp is the
axis-aligned map from a floor's own calibrated transform into the shared one, so the fit numbers stay the same up to
resampling; `previousTransform` keeps the old file, transform and `fitPro`. Fortress: Stratbook SVGs compressed N–S 1.42×
(wall gaps 1.42/1.41 per floor; registration of 2F onto 1F 1.11), wrapped to 54 px/m, 2F SE U-stair added from the stair
loop. Lair: 1.19× wider than tall (wall-gap centres 1.13–1.19 per floor; wall-hit ratio scan minimum at 1.19 on 1F and 2F),
drawings scaled 0.843× E–W to 54.57 px/m. Border: 1F resampled into the 2F frame (74 px/m). Bank: three floors on offsets up
to 11 m apart, all resampled to 55 px/m; stair transitions land on the drawn stairs of both joined floors. Villa: B SVG and
2F resampled into the 1F frame; B garage east opening moved 0.9 m north and NE exterior stair added. Evidence images
and the scripts are in `tmp/cal/fix/`. Left alone: Kafe (1F aligned to 2F by its walls and 17.1 m bar scores clearly worse on
the data, insideBuilding 0.997 → 0.92, so the drawings disagree with each other and the game; 3F is drawn 2.4 % wider than 2F
by image and wall gaps, which the current isotropic 91 px/m 3F transform ignores), Nighthaven Labs (B–1F stair transitions miss
B's drawn stairs under any single shift, so B is wrong in a way a frame change cannot fix; 1F does not fit the canvas at the
2F scale), Chalet (the 1.06 anisotropy is not supported by wall gaps or wall-hit scans, which prefer 0.98–1.00; floors
already share one canvas). Clubhouse followed on the re-exported data: B, 1F and 2F (58, 66.7, 70 px/m) resampled into one
54 px/m frame; 1F insideBuilding 0.969 → 0.957 at unchanged prep hard-wall hits (0.17 → 0.14 %), a mask effect of the smaller scale. Note: `calibrate_map.masks` removes walls within
~0.03·W + 4 m of the image edge so the Sternab frame does not block the flood fill; content that close to the edge
(Villa B's NW yard after the fix) leaks to "outside" and lowers insideBuilding (Villa B 0.96, 1.00 on a padded copy).

Pro-data re-check of Chalet, Villa, Nighthaven Labs, Kafe and Bank (scale ±4 % and offset
re-fit, numbers in `fitPro`): no change was clearly better on visual inspection, so they are
unchanged. Not calibrated: the unnamed `Map(…)` ids; Skyscraper and Oregon are
not in the replay pool. What failed or misleads: an unconstrained scale fit prefers too-small scales
(more samples land inside a smaller building); the wall-crossing cost alone is flat across scales and
can prefer offsets that look worse (interior walls get destroyed mid-round, so tracks legitimately
cross them); only-exterior-wall refinement was tried and rejected for the same reason; Kafe's and
Bank's bar labels cannot be trusted; fitting a floor image with its own bar-derived scale fails when
that floor has its own drawing scale (Border 1F), which image registration fixes.

# Objects and ownership

Spawned entities other than characters: gadgets, drones, barricades, reinforcements, effects, carried and
dropped items. Their records are on [Entity records](entities.md); this page covers what the asset hashes mean
and how an object is tied to the player who placed it.

Code: `dissect/entities.go`, `dissect/assets.go`, `dissect/assets_generated.go`, `dissect/gadgets.go`,
`dissect/hatches_generated.go`.

## Assets

The spawn record's u32 `asset` names the type. `dissect/assets.go` holds the hand-named table and
`assets_generated.go` 176 more, each attributed to an operator when 90 %+ of its owned instances (5 or more)
belong to that operator's players. Over 5,404 pro rounds every hand-named asset matched the operator of the
players who placed it.

Shared types:

| Asset | Kind | Type |
| --- | --- | --- |
| `9933C177` | | defuser (see [Defuser](defuser.md#carrier)) |
| `8C0910xx` | 130 | barricades |
| `8C09105A` | 130 | hatch reinforcement (the only kind-130 asset placed flat); exported as `hatch cover` |
| `4D70xxxx` | 130 | wall reinforcements |
| `206C5Fxx` | 130 | Castle's Armor Panels (placed at the positions of barricades removed seconds earlier) |
| `FC174xxx` and others | 154 | drone skins |
| `2312A2FC` / `23121FFD` | 126 / 122 | rappel rope and hook ([Rappel](rappel.md)) |
| `2472B3A5` | 482 | Skopos's shells |
| `5B61C856` | | death marker where each player dies, only in rounds with Solid Snake |
| `F8AE4EE0` | | map gas pipe ([below](#gas-pipes)) |
| `D76AE941` | 122 | Y11S4 Healing Patch (Doc): four objects created at the start of prep by the defenders' spawn, one per teammate (one round seen) |
| `C17C147F` | 102 | Y11S4 MBZ-19, carried |

**Wall reinforcements.** A panel's position is its bottom-centre on the defenders' face, about 0.2 m off the
wall's centre. Its local X runs along the wall, Y up and Z through it. All 490 checked stand upright.

What stays unnamed is mostly ownerless effects (smoke clouds and fire lasting 12–20 s, projectiles lasting about
0.2 s).

### Effect assets

A gas, fire or spike effect starts at its gadget: a Fenrir gas cloud's centre cell has the x, y float bits of the
F-NATT mine, Tachanka's fire appears within 1 mm of where the canister landed. These effects are named after the
operator:

| Asset | Effect |
| --- | --- |
| `3DD052F0` | Fenrir gas |
| `50FB7BA8` | Gridlock spikes |
| `E0382770` | Sens |
| `A6BEE65B` | Grim |
| `0FF3F201` | Goyo fire |
| `3D84699E` | Tachanka fire |
| `CB4038CF` | Mira |
| `160A8450` | Smoke gas |
| `3D8472E8` | Capitão |
| `3DE66209` | Dokkaebi |
| `4ADB4F87`, `8DB0C343` | Rauora |
| `E7D38DF9`, `4AE7772E`, `1DE0BEB4` | Lion, Skopos, Buck (by association only) |

Kind-134 `0C1194AE` ("breach") appears bit-exactly at defenders' gadgets (Fenrir, Jäger, Goyo, Castle) and takes
their owner.

## Hatch reinforcements

The entity exported as `hatch cover` (asset `8C09105A`, kind 130) is a defender's hatch reinforcement. `owner`
is who reinforced it, `placed` when.

- `removed` is rarely written: a Hard Breach on it leaves it empty, so take the opening blast or the hatch's
  `hatchOpen` hole as the end.
- Soft hatches have no entity.
- The owner stands on the hatch's floor, about 0.8 m from it, when placing it: hatches are reinforced from above.
- Defenders' wall panels plus hatch reinforcements are at most 10 (the team's reinforcements) in 91 % of rounds.
  Rounds over 10 are mostly wall panels listed twice.
- A round lists a hatch reinforcement only when it changes, so the map's hatch positions come from a table built
  over many rounds (`mapHatches`, `dissect/hatches_generated.go`).

Confidence: high, from replays only.

## Ownership

`WorldEntity.ownerBy` says how the replay names the object's owner:

| `ownerBy` | Source in the replay |
| --- | --- |
| `record` | the player ID in an update of the entity: the placement update (`0x03C0`, `0x03A0`, …) holds the quaternion, a byte and `[u64 player ID]` |
| `holder` | a carried item: its updates hold `[u64 character entity][u64 own entity]` (shields, hammers, weapons, Warden's glasses, …) |
| `operator` | an operator's asset (including the effect assets above), and exactly one player plays that operator |
| `playerList` | the `0xF9` / `0xE1` player-list entries (drones) |
| `weapon` | a dropped weapon (kind 250): every player's weapons exist twice from the opening snapshot, the carried one (kind 266) and a dropped twin with the same asset, which falls where the player dies |
| `twin` | an object whose asset only one player holds (kind-90 drops of carried kind-94 gadgets, …); when several hold it, the one whose carried object updates within 2 ticks of the drop (the carried gadget changes in the tick it is thrown: `[flags 0x04C0][..][u64 character]`) |
| `source` | an effect whose first position equals, bit for bit, a position of an owned gadget, or lies within 5 cm in x, y (z within 1.5 m) of where an owned gadget rests |
| `cloud` | a cell of a cloud (same asset, placed within 64 ticks and 2.1 m of another cell; clouds grow on a 1.4 m grid) whose other cells have one `source` owner |
| `rappel` | a rope or hook: the attacker who hung on it ([Rappel](rappel.md)) |

When no source names the owner, `owner` stays empty. `ownerGuess` may hold a candidate with its method in
`ownerGuessBy`, never presented as the owner:

| `ownerGuessBy` | Rule |
| --- | --- |
| `nearest` | the closest player within 3 m at placement (right 82 % of the time when tested against named owners, much worse for thrown objects) |
| `impact` | destruction hits within 0.6 m in the 40 ticks before, in ticks where exactly one player's carried item has an event (a weapon firing) |
| `kill` | gas pipes: the player the feed credits with a Gas Pipe kill within 60 ticks |

### Why some objects have no placer

- **Map objects.** Unowned barricades sit at 16–26 fixed positions per map in every round; player-placed
  barricades carry a `record`. The defuser's updates name whoever carries it, but it gets no owner (the planter
  is in `defuserActions`). Solid Snake's death markers with a record name the player who died there.
- **Carried equipment and weapons** never get a placement update. They are attached to the character
  (`holder`) or have a carried twin (`weapon`, `twin`).
- **Effects** (clouds, fire, spikes, kinds 122/126) contain no player ID, no character entity and no instigator
  in the events channel. They are owned through the gadget they start at.
- **Thrown or projected gadgets** of some operators (Kiba Barrier, Gu mine clouds, Dokkaebi, Solis, Sens, Nomad)
  often lack the placement update; the asset's operator owns them.
- Skopos's carried weapons hang on her shells, which count as her bodies.

After all rules, 0.05 % of player-related entities in 433 rounds lacked an exact owner.

## Gas pipes

`F8AE4EE0` (type `gas pipe`, a map object) is a map gas pipe bursting, added to the refreshed maps with Siege X.

- A pool of five is created in the opening snapshot. Each is placed at one of a few fixed spots per map 6–11
  ticks after shotgun pellets, bullets or melee hit that spot, and removed 100–400 ticks later.
- The kill feed weapon `1050EF458E` is "Gas Pipe": the explosion and fire, credited to the player who set it off.
- No record names a player; `ownerGuess` carries the shooter (`impact`) or the credited killer (`kill`).

Fire extinguishers do not appear among the placed entities (static map objects, archetype `62`, are not
exported).

## Damage on placed objects

Damage to barricades, panels and reinforcements is in their own state updates. See
[Destruction](destruction.md#damage-on-placed-objects) for the layout and the damage types.

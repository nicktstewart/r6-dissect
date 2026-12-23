# Visual effects

`FXChannel` (CRC32 hash `3D6AEEF5`) is the [events channel](events-channel.md): each entry is one column-oriented
block of visual effect instances. The destruction hits, surface effects and blasts already come from it; `effects`
lists every effect the channel creates, named where a catalog knows its class.

Code: `dissect/effects.go` (the block parser is `dissect/events_channel.go`). JSON: `effects` (with `--movement`).

The end record, the class names and the kinds come from
[SorrowXXX/r6-rec-reverse](https://github.com/SorrowXXX/r6-rec-reverse) (MIT, `format/effects.go` `Effects`,
`format/catalogs.go` `GadgetVFXHashes`, `EventVFXHashes` and the standalone VFX hashes, `cmd/recexport/world.go`
`effectKinds`; its hypotheses H-311 and H-338, pull requests #2 and #5). This parser reimplements them. Names
measured here (blasts, hit targets, the classes on the events channel page) replace the reference's.

## Records

| Bit | Use |
| --- | --- |
| `0x01` | create: `[u64 asset][u64 entity][u32 instance][u32][u64 instigator][u32]`; the class is the asset's low 32 bits |
| `0x10` | property `31B59556`: the position |
| `0x02` | `[u32 instance][3 bytes]`: the end of the instance (no property follows it) |

The other bits are on the [events channel](events-channel.md#block-layout) page. Before Y11S1 the create record is
24 bytes, and before Y8S2 the block has no mask byte (seven lists in a fixed order); the parser reads only the Y11
layout, so older rounds have no effects.

## JSON

```json
{"tick": 848, "end": 4950, "class": "BE17FE2A", "name": "Pest Launcher", "kind": "gadget", "operator": "Mozzie", "player": "Alpha", "position": {"x": 1.5, "y": -2, "z": 3}}
```

| Field | Meaning |
| --- | --- |
| `class` | hex class |
| `name`, `kind`, `operator` | from the catalogs; absent for unnamed classes |
| `end` | tick of the end record; absent when not in the recording |
| `player` | the player whose character, carried item or gadget is the entity or the instigator |
| `position` | from property `31B59556`; absent without one |
| `points` | the points of a cloud (gas, fire, a Kawan swarm) as it spreads: `{tick, position}`, each point once with the tick it first appeared. From the `0x40` point lists, which every update sends whole (after r6-rec-reverse `effect_points`) |

Kinds: `explosion`, `breach`, `barricade`, `smoke`, `flash`, `gadget`, `reinforcement`, `weapon`, `debris`, `hit`
(a hit on a character, shield or panel, as on [Destruction](destruction.md)) and `impact` (an unnamed class with a
size: a destruction hit). About 2,000 effects per round add 0.2 MB to the export.

## Validation

On 167 local Y11S4 rounds (345,086 effects):

| Check | Result |
| --- | --- |
| non-empty entries that parse exactly | 389,443 / 389,443 |
| effects with a name | 8.5 % |
| with a name or a kind (`impact` included) | 65.7 % |
| with an end | 96.1 % |
| with a position | 70.7 % |
| with a player | 28.6 % |
| `blasts` with an effect of the same class at the same tick | 1,637 / 1,637 |
| explosive `blasts` (not stun, smoke, Candela, Airjab, EMP, crossbow) with an `explosion` or `breach` effect within 5 ticks and 0.5 m | 981 / 981 |
| `explosion` or `breach` effects that are a blast | 34 %; the rest are mostly `Structural Breach` (2,069) and second classes of one gadget |

`8C5FE994` (fire extinguisher) and `D909CD59` (gas pipe) burst at fixed places of each map when shot (r6-rec-reverse
H-1907); earlier versions called the first "Camera destroyed".

The most frequent unnamed classes: `6A34BA1B` (6.2 % of effects), `6A351582` (4.5 %), `A13E1386`, `F44E75BD` /
`F44E75BC`, `6A3571B9`, `34E411D9` / `34E411DC`, `6A3518E2`. The `6A35xxxx` family shares its prefix with the weapon
recoil class `6A351732`.

## Not decoded

- Most effect classes, and the `0x80` life-cycle records (create, destroy and set parameter of effect instances).
- Effects before Y11S1.

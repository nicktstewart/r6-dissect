# Events channel

The events channel follows the entity channel (it starts after the last entity state update). Its blocks are
column-oriented: instead of one record per event, a block lists all event headers, then all integer properties,
then all float properties, and so on, joined by a sequence number. Destruction hits, blasts and surface effects
come from here.

Code: `dissect/events_channel.go`. What the events mean: [Destruction](destruction.md).

## Block layout

A block body (inside a `[u32 tick][u32 size][u32 0]` tick block) is:

```
[u8 sections]
for each set bit, in the order 0x01 0x04 0x08 0x10 0x20 0x02 0x40 0x80:
    [u32 count][count entries]
```

Note the order: `0x02` comes after `0x20`, not after `0x01`.

| Bit | Entry size | Entry |
| --- | --- | --- |
| `0x01` | 36 | header `[u32 class][u32 flags][u64 entity][u32 seq][u32][u64 instigator][u32]` |
| `0x04` | 12 | `[u32 seq][u32 property][u32 value]` |
| `0x08` | 12 | `[u32 seq][u32 property][f32 value]` |
| `0x10` | 24 | `[u32 seq][u32 property][4 × f32]` |
| `0x20` | 24 | `[u32 seq][u32 property][4 × f32]` (quaternions) |
| `0x02` | 7 | `[u32 seq][3 bytes]` |
| `0x40` | variable | `[u32 seq][u32 property][u32 n][n × (f32 x, y, z, w)]`: point lists (paths that grow tick by tick) |
| `0x80` | variable | `[u8 tag][u32 seq][payload]`: tag 1 = 29 bytes, tag 2 = 1, tag 3 = 36; tags 1 and 3 start with a property hash |

- Properties attach to the header with the same sequence number.
- The instigator is at offset 24 of the header, after a u32 at offset 20. Reading it at offset 20 never matches
  an entity.
- A block with an unknown `0x80` tag cannot be parsed and is skipped whole. Blocks parse exactly otherwise: all of
  one full round and 99.996 % of blocks over 40 random pro rounds.
- Use the innermost block header before a block for its tick (`tickBefore`).

## Event classes

The header's `class` (u32) names the event type. Classes named so far:

### Destruction hits

Events carrying these properties are projectile impacts on surfaces:

| Property | Type | Meaning |
| --- | --- | --- |
| `31B59556` | vec | position |
| `4AB8E3F1` | vec | size; the first value is the radius |
| `87174651` | f32 | strength: 1.0, 0.8 or 0.5 (follows the material) |
| `5EE5E952` | quaternion | its +Z axis is the surface normal; the sign tells which face |
| `B20CBA99`, `D096B6C7` | quaternion | two direction quaternions |

The class and size name the **surface material, not the weapon** ([Destruction](destruction.md#materials)).

### Hits on things that are not walls

| Class | Target |
| --- | --- |
| `58416DD5`, `58416DB5`, `A79268B0` | a character; the instigator is the character hit (a median 0.38 m from its centre), not the shooter |
| `069992C1` | a character (entity field; floors, strength 0) |
| `9F6C89FE` | carried shields |
| `9B309C6A` | Kiba Barrier foam |
| `C528937A` | Mira's Black Mirror |
| `0364833E` | Castle's Armor Panel |
| `3DA77D01` | Rauora's panel |

Other classes without a size are effects (debris, splinters, sparks). Effects `E30131DB` and `B2168A7A` occur
almost only on reinforced panels (95 % and 82 %), so they mark metal. `B2168A7A` is also what Maverick's torch
leaves at its cut points.

### Blasts

Explosives and breaching tools write no hits. They write a blast event at the spot:

```
[class] [31B59556 position] [3318D90A 3 or 4] [66B0F313 team colour]
```

often with an orientation. The colour is the team (orange or blue), not the side. Sledge's hammer writes an event
of the carried hammer (kind 142, class `A8399847`) with the impact point and surface (`A8399847`, `D548767F`,
`FE319967`). The blast classes are listed on [Destruction](destruction.md#blasts).

### Other

| Class | Meaning |
| --- | --- |
| `6A351732` | weapon recoil |
| `EBE56382` | hit effect on barricades (knife swings) |

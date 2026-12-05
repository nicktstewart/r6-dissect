# Property channel

A column-oriented channel of property state (ammo, inventory counts and more) keyed by entity or by a second ID
space. Most of it is not identified. Live health, loadouts and the kill feed are not read from here but from the
game-events channel.

## Layout

Like the [events channel](events-channel.md), but with 16-bit counts:

```
[u8 sections][u8 0]
for each set bit in ascending order:
    [u16 count][count entries]
```

Each entry starts with a u64 ID: an entity ID like `0xF0xxxxxx`, or an ID from a second space like
`0x01EB4E8Cxxxx`.

| Bit | Entry size | Contents |
| --- | --- | --- |
| `0x01` | 58 + extra | an entity record with two entity refs and a hash; some carry a typed sub-list (e.g. `7C8E4E31` = 100.0, not live health) |
| `0x02` | 24 | `[u64 id][f32 x, y, z][4 bytes]` positions |
| `0x04` | 24 | `[u64 id][f32 x, y, z][4 bytes]` unit vectors |
| `0x08` | 16 | `[u64 id][u32][u32]` |
| `0x10` | 16 | `[u64 id][f32][f32]` |
| `0x20` | 11 | not decoded |
| `0x40` | 8 | not decoded |
| `0x80` | 12 | `[u64 id][u16][u16]` |

97 % of one round's 6,192 blocks parse with these sizes. The rest have `0x01` entries with a sub-list whose layout is
not solved. What the positions and vectors of the second ID space belong to is not known.

This is `SoundChannel`: its decoded layout, starts, ends and switches are on [Sounds](sounds.md) (`dissect/sounds.go`).

## Related: game-events channel

The game-events channel (timer, kill feed, defuser, scoreboard, loadouts, health) has a different, tag-led layout:
the `23` / `22` / `26` / `1B` / `1A` records described on
[File layout](overview.md#replicated-objects-in-the-game-events-channel).
